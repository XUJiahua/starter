"""Exercise the exact shipped images and CLI with a new loopback-only PostgreSQL database."""
import hashlib
import http.client
import io
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tarfile
import time
from contextlib import ExitStack


def run(*args, env=None, data=None):
    return subprocess.run(args, env={**os.environ, **(env or {})}, input=data,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=True, timeout=90).stdout


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def create(stack, image, env, *options):
    flags = [flag for key in env for flag in ('-e', key)]
    cid = run('docker', 'create', '--pull=never', *options, *flags, image, env=env).decode().strip()
    stack.callback(run, 'docker', 'rm', '-fv', cid)
    return cid


def start(stack, image, env, *options):
    cid = create(stack, image, env, *options)
    run('docker', 'start', cid)
    return cid


def wait_until(check, service):
    for _ in range(120):
        if check():
            return
        time.sleep(0.25)
    raise RuntimeError(service + ' did not become ready')


def check_image(image, program, manifest, version):
    info = json.loads(run('docker', 'image', 'inspect', image))[0]
    config = info['Config']
    labels = config['Labels']
    require(info['Os'] + '/' + info['Architecture'] == manifest['target']
            and config['User'] == '65532:65532' and config['Entrypoint'] == ['/' + program]
            and labels['org.opencontainers.image.revision'] == manifest['revision']
            and labels['org.opencontainers.image.version'] == version, 'image identity mismatch')


def check_contents(cid, manifest, paths):
    for path, filename in paths.items():
        stream = run('docker', 'cp', cid + ':' + path, '-')
        with tarfile.open(fileobj=io.BytesIO(stream)) as archive:
            entry, = archive.getmembers()
            require(entry.isfile() and hashlib.sha256(archive.extractfile(entry).read()).hexdigest()
                    == manifest['files'][filename], 'image file differs from package: ' + path)


COMMON = {'/etc/ssl/certs/ca-certificates.crt': 'ca-certificates.crt',
          '/usr/share/licenses/starter/LICENSE': 'LICENSE'}


def database(stack, package):
    pg_image = run('node', '--input-type=module', '-e', """
      import {checkLocalFixtureImage,fixtureImageReference,verifyFixtureImage} from './scripts/runtime-env/tunnel-images.mjs'
      import {execFileSync} from 'node:child_process'
      const ref=fixtureImageReference('postgres16')
      if(process.env.GITHUB_ACTIONS==='true')await verifyFixtureImage(process.cwd(),'postgres16')
      else await checkLocalFixtureImage(ref,JSON.parse(execFileSync('docker',['image','inspect',ref]))[0])
      console.log(ref)
    """).decode().strip()
    owner, app, password = (secrets.token_hex(24) for _ in range(3))
    pg = start(stack, pg_image, {'POSTGRES_PASSWORD': secrets.token_hex(24)},
                   '-p', '127.0.0.1::5432', '--tmpfs', '/var/lib/postgresql/data')
    wait_until(lambda: subprocess.run(['docker', 'exec', pg, 'pg_isready', '-q', '-h', '127.0.0.1',
                                       '-U', 'postgres'], timeout=5).returncode == 0, 'postgres')
    pg_addr = run('docker', 'port', pg, '5432/tcp').decode().strip()
    require(pg_addr.startswith('127.0.0.1:'), 'database is not isolated')
    sql = ['docker', 'exec', '-i', pg, 'psql', '-X', '-v', 'ON_ERROR_STOP=1']
    run(*sql, '-U', 'postgres', data=f"""
        CREATE ROLE release_owner LOGIN PASSWORD '{owner}';
        CREATE ROLE release_app LOGIN NOINHERIT PASSWORD '{app}';
        CREATE DATABASE release OWNER release_owner;
    """.encode())
    ctl = package / 'starterctl'
    dsn = f'@{pg_addr}/release?sslmode=disable'
    operator = {'STARTER_DATABASE_DSN': f'postgres://release_owner:{owner}' + dsn}
    run(ctl, 'install', '-driver', 'pgsql', env=operator)
    run(ctl, 'init', '-driver', 'pgsql', '-username', 'release.operator', '-display-name', 'Operator',
        '-password-env', 'INITIAL_PASSWORD', env={**operator, 'INITIAL_PASSWORD': password})
    run(*sql, '-U', 'release_owner', '-d', 'release', '-v', 'app_role=release_app',
        data=(package / 'runtime-grants.sql').read_bytes())

    return f'postgres://release_app:{app}' + dsn, password


def smoke(stack, package, version, server, edge):
    manifest = json.loads((package / 'manifest.json').read_bytes())
    check_image(server, 'starterd', manifest, version)
    check_image(edge, 'starteredge', manifest, version)
    hardened = ['--read-only', '--cap-drop=ALL', '--security-opt=no-new-privileges']
    edge_id = create(stack, edge, {}, '--network=none', *hardened)
    check_contents(edge_id, manifest, {**COMMON, '/starteredge': 'starteredge',
                   '/usr/share/licenses/remotedialer/LICENSE': 'remotedialer-LICENSE'})
    actual = run('docker', 'run', '--rm', '--pull=never', '--network=none', *hardened, edge, 'version')
    require(json.loads(actual) == json.loads((package / 'starteredge-version.json').read_bytes()),
            'edge version mismatch')
    app_dsn, password = database(stack, package)
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        address = '127.0.0.1:' + str(sock.getsockname()[1])
    env = {'STARTER_LISTEN': address, 'STARTER_PUBLIC_URL': 'http://' + address,
           'STARTER_LOOPBACK_TEST': '1', 'STARTER_OBSERVE_TOKEN': secrets.token_hex(32),
           'STARTER_DATABASE_DSN': app_dsn}
    cid = start(stack, server, env, '--network=host', *hardened)

    def request(path, body=None):
        client = http.client.HTTPConnection(address, timeout=5)
        try:
            client.request('POST' if body else 'GET', path, body, {'Content-Type': 'application/json'})
            response = client.getresponse()
            return response.status, response.read()
        finally:
            client.close()

    def alive():
        try:
            return request('/api/health')[0] == 200
        except ConnectionRefusedError:
            return False

    wait_until(alive, 'starterd')
    check_contents(cid, manifest, {**COMMON, '/starterd': 'starterd',
                   '/usr/share/starter/agent/starteredge': 'starteredge',
                   '/usr/share/starter/agent/starteredge-artifact.json': 'starteredge-artifact.json',
                   '/usr/share/licenses/starter/THIRD-PARTY-GO-LICENSES.txt': 'THIRD-PARTY-GO-LICENSES.txt',
                   '/usr/share/licenses/starter/go-dependencies.json': 'go-dependencies.json'})
    require(request('/readyz')[0] == 200, 'runtime role not ready')
    status, html = request('/')
    require(status == 200 and manifest['buildId'].encode() in html, 'embedded UI mismatch')
    for path, digest in json.loads((package / 'assets.json').read_bytes()).items():
        if path.endswith('.js'):
            status, js = request('/' + path)
            require(status == 200 and hashlib.sha256(js).hexdigest() == digest
                    and b'/__starter/preview' not in js, 'unexpected JS in production: ' + path)
    status, login = request('/api/base/login', json.dumps({'username': 'release.operator', 'password': password}))
    require(status == 200 and json.loads(login)['data']['token'], 'login failed')


if __name__ == '__main__':
    directory, release_version, controller, agent = sys.argv[1:]
    with ExitStack() as cleanup:
        smoke(cleanup, Path(directory).resolve(), release_version, controller, agent)
    print('Passed image identity, native Agent, offline install, embedded UI, health, readiness, login and cleanup')
