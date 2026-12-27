#!/usr/bin/env python3
"""Independent real-PG grants proof; exact owned bridge resources, private raw logs."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
import time
import uuid

ROOT = Path(__file__).resolve().parents[1]
ARCH = {'aarch64': 'arm64', 'arm64': 'arm64', 'x86_64': 'amd64'}.get(os.uname().machine)
if not ARCH:
    raise SystemExit('unsupported native architecture')
INDEX = '58b1ad1807d86ca43d0e37fded9f0a899a7ab8763fa9576a63059a52de223e1b'
CHILD, CONFIG = {
    'amd64': ('9d4105e2fcb1308961d4ee01f0ebc14fdd0497b11243982a4a0935fdb1a8f8dc',
              '41d7a92bda0ef66b5d0bb6b8d0f5b253976a9e538173596bcdb813c209faa3b5'),
    'arm64': ('a4230815d0ed0963b4273796bd1b271c1c73db36f846c5f29d97fef63eba811e',
              'a90b2b787a20047f3f8168b5e8629320da7983336c3e94f7111892feb543c893'),
}[ARCH]
REPO = 'docker.io/library/postgres@sha256:'
IMAGE = REPO + CHILD
TASK = os.environ.get('STARTER_PREVIEW_TASK', 'starter-tunnel-module-11my3o3u')
PURPOSE = 'tunnel-schema-grants'


def matches_config_field(observed, declared, key):
    # API 1.48 emits an empty string for these absent image properties.
    if key in ('User', 'WorkingDir') and key not in declared and observed.get(key) == '':
        return True
    return observed.get(key) == declared.get(key)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--out', required=True)
    args = parser.parse_args()
    os.umask(0o077)
    home = Path(os.environ['STARTER_PREVIEW_HOME'])
    out = Path(args.out)
    if not home.is_absolute() or home.is_symlink() or home.stat().st_uid != os.getuid() or home.stat().st_mode & 0o077:
        raise SystemExit('private task home required')
    if not out.is_absolute() or out == home or not out.is_relative_to(home) or out.exists() or '..' in out.parts:
        raise SystemExit('new private task output required')
    parent = home
    for part in out.relative_to(home).parts[:-1]:
        parent = parent / part
        if not parent.exists():
            parent.mkdir(mode=0o700)
        if parent.is_symlink() or parent.stat().st_uid != os.getuid() or parent.stat().st_mode & 0o077:
            raise SystemExit('unsafe output ancestor')
    out.mkdir(mode=0o700)
    if not re.fullmatch('[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}', TASK):
        raise SystemExit('invalid task owner')
    allocation = uuid.uuid4().hex
    network_name = 'tunnel-grants-net-' + allocation[:12]
    container_name = 'tunnel-grants-pg-' + allocation[:12]
    summary = {'classification': 'independent real PG minimum grants; not full delivery/restore',
               'task': TASK, 'purpose': PURPOSE, 'allocation': allocation, 'image': IMAGE,
               'testExit': None, 'cleanup': [], 'status': 'running'}
    resources = {'network': None, 'container': None}
    attempted = {'network': False, 'container': False}
    phase = 'source'
    sequence = 0
    commands = []

    def save():
        (out / 'commands.json').write_text(json.dumps(commands, indent=2) + '\n')
        (out / 'summary.json').write_text(json.dumps(summary, indent=2) + '\n')
        (out / 'resources.json').write_text(json.dumps({'task': TASK, 'purpose': PURPOSE, 'allocation': allocation,
                                                       'networkName': network_name, 'containerName': container_name,
                                                       'creationAttempted':attempted, **resources}, indent=2) + '\n')

    def run(command, env=None, timeout=120, check=True):
        nonlocal sequence
        sequence += 1
        started = time.monotonic()
        try:
            result = subprocess.run(command, cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
        except subprocess.TimeoutExpired:
            commands.append({'command':command, 'exit':None, 'timeout':True, 'phase':phase})
            save()
            raise
        commands.append({'command':command, 'exit':result.returncode, 'seconds':round(time.monotonic()-started, 3), 'phase':phase})
        save()
        raw = result.stdout + result.stderr
        (out / ('command-%03d.log' % sequence)).write_bytes(raw)
        if result.returncode and check:
            raise RuntimeError('command-exit-' + str(result.returncode))
        return result.stdout if check else result

    def inspect(kind, reference):
        command = ['docker', 'inspect' if kind == 'container' else 'network', 'inspect']
        if kind == 'container':
            command = ['docker', 'inspect']
        return json.loads(run(command + [reference]))[0]

    def check_owned(kind, reference):
        # Never serialize Config.Env from docker inspect into public output.
        value = inspect(kind, reference)
        labels = value['Config']['Labels'] if kind == 'container' else value['Labels']
        if labels.get('task') != TASK or labels.get('purpose') != PURPOSE or labels.get('starter.allocation') != allocation:
            raise RuntimeError('resource-ownership-mismatch')
        return value

    save()
    try:
        source = run(['git', 'rev-parse', 'HEAD']).decode().strip()
        if run(['git', 'status', '--porcelain']).strip():
            raise RuntimeError('source-dirty')
        summary['source'] = source
        phase = 'registry-manifest'
        if run(['docker', 'version', '--format', '{{.Server.Os}}/{{.Server.Arch}}']).decode().strip() != 'linux/'+ARCH:
            raise RuntimeError('native-docker-required')
        receipt_dir = ROOT/'contracts/advanced/postgres17'
        manifest_file = ARCH+'-manifest'
        config_file = 'config' if ARCH=='amd64' else 'arm64-config'
        receipt = {}
        for kind, sha in [('index',INDEX), (manifest_file,CHILD), (config_file,CONFIG)]:
            raw = (receipt_dir/(kind+'.json')).read_bytes()
            if hashlib.sha256(raw).hexdigest() != sha:
                raise RuntimeError('public-image-receipt-changed')
            if kind != config_file and run(['docker','buildx','imagetools','inspect',REPO+sha,'--raw']) != raw:
                raise RuntimeError('remote-digest-mismatch')
            receipt[kind] = json.loads(raw)
        platform = {'os':'linux','architecture':ARCH}
        if ARCH=='arm64':
            platform['variant']='v8'
        matched = [m for m in receipt['index']['manifests'] if m.get('platform')==platform]
        public_config = receipt[config_file]
        if (len(matched)!=1 or matched[0]['digest']!='sha256:'+CHILD or
                receipt[manifest_file]['config']['digest']!='sha256:'+CONFIG or
                public_config['os']!='linux' or public_config['architecture']!=ARCH):
            raise RuntimeError('public-image-receipt-chain-invalid')
        summary['verifiedRegistryDigest'] = 'sha256:'+INDEX
        phase = 'image'
        local = run(['docker', 'image', 'inspect', IMAGE], check=False)
        if local.returncode:
            message = local.stderr.decode(errors='replace').lower()
            references = [IMAGE, IMAGE.removeprefix('docker.io/library/')]
            if not any(('no such image: '+reference.lower()) in message or ('no such object: '+reference.lower()) in message for reference in references):
                raise RuntimeError('image-inspect-unavailable')
            run(['docker', 'pull', '--platform', 'linux/'+ARCH, IMAGE], timeout=180)
            local = run(['docker', 'image', 'inspect', IMAGE], check=False)
            if local.returncode:
                raise RuntimeError('pulled-image-unavailable')
            summary['imageChannel'] = 'pulled-pinned-registry-image'
        else:
            summary['imageChannel'] = 'existing-pinned-registry-image'
        image = json.loads(local.stdout)[0]
        if image['Architecture']!=ARCH or image['Os']!='linux' or image['Id'] not in ('sha256:'+CHILD, 'sha256:'+CONFIG):
            raise RuntimeError('local-platform-or-image-mismatch')
        if image['RootFS']['Layers'] != public_config['rootfs']['diff_ids']:
            raise RuntimeError('image-rootfs-diffids-mismatch')
        fields = ['Env','Entrypoint','Cmd','WorkingDir','User','ExposedPorts','Labels','StopSignal']
        if not all(matches_config_field(image['Config'], public_config['config'], k) for k in fields):
            raise RuntimeError('image-public-config-mismatch')
        if not any(reference.endswith('@sha256:'+CHILD) and reference.split('@')[0] in ('postgres','library/postgres','docker.io/library/postgres') for reference in image.get('RepoDigests',[])):
            raise RuntimeError('image-registry-reference-mismatch')
        summary['imageIdentity'] = {'engineImageId':image['Id'], 'remoteIndexDigest':'sha256:'+INDEX, 'platform':'linux/'+ARCH,
                                    ARCH+'ManifestDigest':'sha256:'+CHILD,
                                    'configDigest':'sha256:'+CONFIG, 'rootfsDiffIDsMatched':len(image['RootFS']['Layers']),
                                    'publicConfigFieldsMatched':fields}

        phase = 'network'
        attempted['network'] = True
        save()
        resources['network'] = run(['docker', 'network', 'create', '--driver', 'bridge', '--label', 'task='+TASK,
                                    '--label', 'purpose='+PURPOSE, '--label', 'starter.allocation='+allocation, network_name]).decode().strip()
        save()
        network = check_owned('network', resources['network'])
        summary['networkKind'] = {'driver':network['Driver'], 'internal':network['Internal'], 'purpose':'loopback PG grants proof, not edge topology'}
        if network['Internal'] or network['Driver'] != 'bridge':
            raise RuntimeError('network-policy-mismatch')
        phase = 'postgres'
        env = os.environ.copy()
        env['POSTGRES_PASSWORD'] = secrets.token_hex(32)
        command = ['docker', 'run', '-d', '--name', container_name, '--network', resources['network'],
                   '--label', 'task='+TASK, '--label', 'purpose='+PURPOSE, '--label', 'starter.allocation='+allocation,
                   '--memory=512m', '--cpus=1', '--pids-limit=128', '--tmpfs', '/var/lib/postgresql/data:rw,size=1g,mode=0700',
                   '-p', '127.0.0.1::5432', '-e', 'POSTGRES_PASSWORD', IMAGE, 'postgres',
                   '-c', 'max_wal_size=128MB', '-c', 'min_wal_size=32MB', '-c', 'checkpoint_timeout=30s']
        attempted['container'] = True
        save()
        resources['container'] = run(command, env=env).decode().strip()
        save()
        value = check_owned('container', resources['container'])
        ports = value['NetworkSettings']['Ports'].get('5432/tcp')
        if not isinstance(ports, list):
            raise RuntimeError('loopback-postgres-port-not-published')
        attached = list(value['NetworkSettings']['Networks'].values())
        if len(ports) != 1 or ports[0]['HostIp'] != '127.0.0.1' or value['HostConfig']['NetworkMode'] == 'host' or value['HostConfig']['Privileged'] or len(attached) != 1 or attached[0]['NetworkID'] != resources['network']:
            raise RuntimeError('postgres-network-policy-mismatch')
        port = int(ports[0]['HostPort'])
        summary['loopbackPort'] = port
        deadline = time.monotonic() + 60
        while True:
            try:
                # The image's temporary init postmaster accepts Unix sockets,
                # while Docker's published listener can already accept TCP. Only
                # authenticated SQL against the final TCP postmaster is readiness.
                ready = run(['docker', 'exec', '-e', 'PGPASSWORD', resources['container'],
                             'psql', '-X', '-h', '127.0.0.1', '-U', 'postgres', '-d', 'postgres',
                             '-Atc', "SELECT current_user||':'||current_database()||':'||current_setting('server_version_num')"],
                            env={**os.environ, 'PGPASSWORD': env['POSTGRES_PASSWORD']}, timeout=5)
                identity = ready.decode().strip().split(':')
                if len(identity) != 3 or identity[:2] != ['postgres', 'postgres'] or not identity[2].isdigit():
                    raise RuntimeError('postgres-final-TCP-identity-mismatch')
                version = identity[2]
                with socket.create_connection(('127.0.0.1', port), timeout=1):
                    pass
                break
            except (RuntimeError, OSError):
                if time.monotonic() >= deadline:
                    raise RuntimeError('postgres-not-ready')
                time.sleep(0.5)
        if not version.isdigit() or int(version)//10000 != 17:
            raise RuntimeError('unexpected-postgres-version')
        summary['postgresVersionNum'] = int(version)
        phase = 'go-test'
        if run(['git', 'rev-parse', 'HEAD']).decode().strip() != source or run(['git', 'status', '--porcelain']).strip():
            raise RuntimeError('source-changed-before-test')
        go_env = os.environ.copy()
        go_env.pop('STARTER_TEST_POSTGRES_DSN', None)
        go_env['STARTER_TEST_TUNNEL_GRANTS_DSN'] = 'postgres://postgres:'+env['POSTGRES_PASSWORD']+'@127.0.0.1:'+str(port)+'/postgres?sslmode=disable'
        command = ['go', 'test', '-json', '-race', '-count=1', '-run', '^TestPostgresRequiredDMLGrants$', './internal/starter/tunnel']
        with (out / 'go-raw.jsonl').open('wb') as log:
            result = subprocess.run(command, cwd=ROOT/'server', env=go_env, stdout=log, stderr=subprocess.STDOUT, timeout=180)
        raw = (out / 'go-raw.jsonl').read_bytes()
        events = []
        for line in raw.decode(errors='replace').splitlines():
            try:
                events.append(json.loads(line))
            except json.JSONDecodeError:
                pass
        top = [e for e in events if e.get('Test') == 'TestPostgresRequiredDMLGrants' and e.get('Action') in ('pass', 'fail', 'skip')]
        summary.update(testExit=result.returncode, command=command, rawSHA256=hashlib.sha256(raw).hexdigest(),
                       cases=[{'name':e['Test'], 'result':e['Action']} for e in events if 'Test' in e and e.get('Action') in ('pass', 'fail', 'skip')])
        if run(['git', 'rev-parse', 'HEAD']).decode().strip() != source or run(['git', 'status', '--porcelain']).strip():
            raise RuntimeError('source-changed-during-test')
        if result.returncode or len(top) != 1 or top[0]['Action'] != 'pass':
            raise RuntimeError('required-grants-case-not-passed')
        summary['status'] = 'passed'
    except Exception as error:
        summary.update(status='failed', failedPhase=phase, errorType=type(error).__name__)
    finally:
        for kind, name in [('container', container_name), ('network', network_name)]:
            reference = resources[kind]
            try:
                if reference is None and not attempted[kind]:
                    summary['cleanup'].append({'kind':kind, 'result':'not-created', 'reason':'creation-not-attempted'})
                    continue
                if reference is None:
                    # Intent recovery uses exact unique name + all ownership labels.
                    result = subprocess.run(['docker', 'inspect' if kind == 'container' else 'network', *([] if kind == 'container' else ['inspect']), name],
                                            stdout=subprocess.PIPE, stderr=subprocess.PIPE)
                    if result.returncode:
                        message = result.stderr.decode(errors='replace').lower()
                        absent = (('no such object: '+name.lower()) in message or ('no such container: '+name.lower()) in message) if kind == 'container' else ('network '+name.lower()+' not found') in message
                        if not absent:
                            raise RuntimeError('cleanup-inspect-unavailable')
                        summary['cleanup'].append({'kind':kind, 'result':'not-created'})
                        continue
                    reference = json.loads(result.stdout)[0]['Id']
                value = check_owned(kind, reference)
                if value['Id'] != reference:
                    raise RuntimeError('resource-ID-mismatch')
                if kind == 'container':
                    run(['docker', 'logs', reference])
                    run(['docker', 'rm', '-f', reference])
                else:
                    run(['docker', 'network', 'rm', reference])
                summary['cleanup'].append({'kind':kind, 'id':reference, 'result':'removed'})
            except Exception as error:
                summary['cleanup'].append({'kind':kind, 'id':reference, 'result':'failed', 'errorType':type(error).__name__})
        save()
        print(json.dumps(summary))
    return 0 if summary['status'] == 'passed' and all(c['result'] != 'failed' for c in summary['cleanup']) else 1


if __name__ == '__main__':
    raise SystemExit(main())
