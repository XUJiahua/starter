#!/usr/bin/env python3
"""Disposable GitHub Actions only: real release + least privilege + restore drill."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time
import socket
import urllib.error
import urllib.request
import uuid
import secrets
import io
import tarfile
from starter_environment import Environment, private_directory
from starter_fixture import CORE_MODULES, IdentityFixture, MANAGEMENT_KEYS, business_permissions, role_id

ROOT = Path(__file__).resolve().parents[1]
OUT = Path(os.environ.get('STARTER_RELEASE_DIR', str(ROOT / 'starter-release')))
if not OUT.is_absolute(): OUT = ROOT / OUT
# Both levels are explicit private producers. Path.mkdir(parents=True, mode=0700)
# applies that mode only to the leaf, so the family previously inherited0755/0775.
ORACLES = private_directory(Path(os.environ['STARTER_PREVIEW_HOME']) / 'oracles')
REPORT = ORACLES / ('delivery-'+str(uuid.uuid4()))
PG = os.environ.get('STARTER_DELIVERY_POSTGRES_CONTAINER', '')
PASSWORD = secrets.token_hex(24)
JWT = 'ci-jwt-independent-4f7866d6ff294f50a1f5d9e4'
OBSERVE = 'ci-observe-independent-fdf13c4a1eea4438ba21343c'
OWNER = 'starter_owner'
APP = 'starter_app'
PG_PORT = int(os.environ.get('STARTER_DELIVERY_POSTGRES_PORT', '5432'))
BASE_PORT = int(os.environ.get('STARTER_DELIVERY_BASE_PORT', '18081'))
NAME_PREFIX = os.environ.get('STARTER_DELIVERY_NAME_PREFIX', 'starter-delivery')
IMAGE = NAME_PREFIX + ':ci'
BASE = f'http://127.0.0.1:{BASE_PORT}'
checks = []
containers = []
manager = Environment(REPORT)
targets = {}
datasets = {}

def run(args, *, data=None, env=None, check=True):
    result = subprocess.run(args, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env, cwd=ROOT)
    if check and result.returncode:
        # All inputs here are synthetic CI fixtures. Keep SQL/user values out of reports.
        raise RuntimeError(f'{args[0]} failed: {result.stderr.decode()[-4000:]}')
    return result

def sql(query, *, db='starter_delivery', role=OWNER, password=None, check=True):
    d=datasets[db];role=d['app'] if role==APP else d['owner']
    # Existing oracle SQL names denote the two exact roles in its exclusive Dataset.
    query=query.replace('starter_app',d['app']).replace('starter_owner',d['owner'])
    password=d['passwords']['app' if role==d['app'] else 'owner']
    return run(['docker','exec','-i','-e','PGPASSWORD='+password,d['containerId'],'psql','-h','127.0.0.1','-U',role,'-d',d['database'],'-v','ON_ERROR_STOP=1','-A','-t','-c',query],check=check)

def scalar(query, db='starter_delivery'):
    return sql(query, db=db).stdout.decode().strip()

def owner_env(db='starter_delivery'):
    return {**os.environ,'STARTER_DATABASE_DSN':datasets[db]['ownerDSN'],'DELIVERY_CI_PASSWORD':PASSWORD}

def ctl(*args, db='starter_delivery'):
    return run([str(OUT/'starterctl'),*args],env=owner_env(db)).stdout

def http(path, method='GET', data=None, token='', headers=None, base=None, expected=200):
    base=base or BASE
    hdr = dict(headers or {})
    if token:
        hdr['x-token'] = token
    if isinstance(data, dict):
        data = json.dumps(data).encode()
        hdr['Content-Type'] = 'application/json'
    request = urllib.request.Request(base + path, data=data, method=method, headers=hdr)
    try:
        response = urllib.request.urlopen(request, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    raw = response.read()
    assert response.status == expected, (path, response.status, raw.decode(errors='replace')[:400])
    return raw, response.headers

def login(username='delivery.alice', base=None):
    raw, hdr = http('/api/base/login', 'POST', {'username': username, 'password': PASSWORD}, base=base)
    value = json.loads(raw)
    assert value['code'] == 0, value
    assert not any('x-token=' in cookie for cookie in hdr.get_all('Set-Cookie', []))
    return value['data']['token']

def data(path, method='GET', body=None, token='', base=None, headers=None):
    raw, hdr = http(path, method, body, token, headers, base=base)
    value = json.loads(raw)
    assert value['code'] == 0, value
    return value.get('data'), hdr

def grants(db='starter_delivery'):
    d=datasets[db]
    run(['docker','exec','-i','-e','PGPASSWORD='+d['passwords']['owner'],d['containerId'],'psql','-X','-h','127.0.0.1','-U',d['owner'],'-d',d['database'],'-v','app_role='+d['app'],'-v','ON_ERROR_STOP=1'],data=(OUT/'runtime-grants.sql').read_bytes())

def start(name, port, db):
    global BASE, OBSERVE
    target=manager.call('start',targets[db]) if db=='starter_delivery' else targets[db]
    targets[db]=target;d=manager.control(target);datasets[db]=d['dataset']
    inspected=json.loads(run(['docker','inspect',d['artifactContainer']['id']]).stdout)[0]
    assert inspected['HostConfig']['ReadonlyRootfs'] and inspected['Config']['User']=='65532:65532'
    # Read, never extract, the two retained license artifacts from this exact
    # manager-owned running container and compare with the release directory.
    archive=run(['docker','cp',d['artifactContainer']['id']+':/usr/share/licenses/starter/.','-']).stdout
    with tarfile.open(fileobj=io.BytesIO(archive)) as license_tar:
        for name in ['THIRD-PARTY-GO-LICENSES.txt','go-dependencies.json']:
            entries=[entry for entry in license_tar.getmembers() if Path(entry.name).name==name]
            assert len(entries)==1 and entries[0].isfile(), 'missing/ambiguous image license artifact'
            assert license_tar.extractfile(entries[0]).read()==(OUT/name).read_bytes(), 'image license artifact differs from release'
    runtime=json.loads(Path(d['privateEnvironmentFile']).read_text());OBSERVE=runtime['STARTER_OBSERVE_TOKEN']
    containers.append(d['artifactContainer']['id'])
    if db=='starter_delivery':BASE=d['origins']['local']
    return d['origins']['local']

def browser(base, suffix):
    target=next(t for t in targets.values() if t['origins']['local']==base)
    manager.call('browser',target,worktree=target['worktree'],suite='embedded',personas=str(REPORT/'personas.json'),evidence=str(REPORT/('browser-'+suffix)),expected=3)
    checks.append('built frontend browser: '+suffix+' (3 tests)')

def snapshot(db):
    tables = ['starter_v2_schema_migrations', 'starter_identity_settings', 'starter_platform_modules', 'starter_accounts', 'starter_password_credentials', 'starter_oidc_providers', 'starter_oidc_provider_checks', 'starter_tenants', 'starter_tenant_members', 'starter_roles', 'starter_role_permissions', 'starter_platform_assignments', 'starter_tenant_assignments', 'starter_external_identities', 'starter_sessions', 'starter_oidc_flows', 'starter_oidc_logout_states', 'starter_identity_audit_events', 'starter_projects', 'starter_workorders', 'starter_customers', 'starter_customer_imports', 'starter_attachments', 'starter_attachment_blobs', 'starter_attachment_imports', 'starter_audit_events']
    tables += ['starter_tunnel_agent_catalog','starter_tunnel_agent_approvals','starter_tunnel_sites','starter_tunnel_agents','starter_tunnel_applications','starter_tunnel_enrollments','starter_tunnel_tickets','starter_tunnel_sessions','starter_tunnel_logout_pending','starter_tunnel_entries','starter_tunnel_setups','starter_tunnel_health_profiles','starter_tunnel_health_delegations','starter_tunnel_health_samples','starter_tunnel_health_capacity']
    actual=scalar("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename",db).splitlines()
    assert set(actual)==set(tables), ('snapshot inventory drift',actual)

    result = {}
    for table in tables:
        # Digest all rows (not just counts), deterministic row order, never publish payloads.
        raw = sql(f"SELECT coalesce(json_agg(r ORDER BY row_to_json(r)::text)::text,'[]') FROM (SELECT * FROM {table}) r", db=db).stdout
        result[table] = hashlib.sha256(raw).hexdigest()
    return result

def main():
    private_directory(REPORT)
    artifact=json.loads((OUT/'manifest.json').read_text());source=artifact['revision']
    worktree=manager.linked(ROOT,source,OUT/'manifest.json')
    target=manager.call('allocate',artifact=str(OUT/'manifest.json'),worktree=worktree,fixture='none',runId=manager.run_id)
    targets['starter_delivery']=target;datasets['starter_delivery']=manager.control(target)['dataset']
    # Existing-role collision setup is replaced by exact registered cluster/role/database OID ownership.
    assert datasets['starter_delivery']['objectIdentity'] and datasets['starter_delivery']['clusterSystemIdentifier']
    initialized=json.loads(ctl('init','-username','delivery.operator','-display-name','operator','-password-env','DELIVERY_CI_PASSWORD'))
    fixture=IdentityFixture(lambda query:sql(query),initialized['accountId'])
    subjects={'operator':'gva:'+initialized['accountId']}
    for name in ['alice','reader','ungranted','delegate']:subjects[name]=fixture.account('delivery.'+name,name)
    owner=fixture.account('delivery.owner','owner');fixture.tenant('alpha',owner,CORE_MODULES)
    alice_role=fixture.role('alpha',subjects['alice'],{**business_permissions(CORE_MODULES,'own','own'),**dict.fromkeys(MANAGEMENT_KEYS,'tenant')})
    reader_role=fixture.role('alpha',subjects['reader'],business_permissions(CORE_MODULES,'tenant','none'))
    fixture.member('alpha',subjects['alice'],[alice_role]);fixture.member('alpha',subjects['reader'],[reader_role]);fixture.member('alpha',subjects['delegate'])
    (REPORT/'personas.json').write_text(json.dumps({'password':PASSWORD}));(REPORT/'personas.json').chmod(0o600)
    grants()
    denied = ["CREATE TABLE should_deny (id int)", "CREATE TEMP TABLE should_deny (id int)", "UPDATE starter_v2_schema_migrations SET checksum='x' WHERE false", "TRUNCATE starter_projects", "DELETE FROM starter_accounts WHERE false", "DELETE FROM starter_tenants WHERE false", "DELETE FROM starter_oidc_providers WHERE false", "DELETE FROM starter_customer_imports WHERE false", "DELETE FROM starter_attachment_imports WHERE false", "UPDATE starter_audit_events SET actor='x' WHERE false", "DELETE FROM starter_audit_events WHERE false", "UPDATE starter_identity_audit_events SET actor='x' WHERE false", "DELETE FROM starter_identity_audit_events WHERE false"]
    # Activation is online. Protect operator catalogues, retained history and
    # the single lock row while allowing the same runtime role on either state.
    for table in ['starter_platform_modules','starter_tunnel_agent_approvals','starter_tunnel_sites','starter_tunnel_agents','starter_tunnel_applications','starter_tunnel_setups','starter_tunnel_health_profiles','starter_tunnel_health_delegations']:
        denied += [f'DELETE FROM {table} WHERE false']
    for query in ['SELECT * FROM starter_tunnel_entries LIMIT 0','SELECT * FROM starter_tunnel_agent_catalog LIMIT 0',
                  'SELECT * FROM starter_tunnel_health_capacity LIMIT 0','UPDATE starter_tunnel_health_capacity SET id=id WHERE FALSE']:
        sql(query, role=APP, password='app-ci-only')
    denied += ['INSERT INTO starter_tunnel_entries DEFAULT VALUES','UPDATE starter_tunnel_entries SET enabled=enabled WHERE FALSE','DELETE FROM starter_tunnel_entries WHERE FALSE']
    denied += ['INSERT INTO starter_tunnel_agent_catalog(id) VALUES(1)','UPDATE starter_tunnel_agent_catalog SET id=id WHERE FALSE','DELETE FROM starter_tunnel_agent_catalog WHERE FALSE']
    denied += ['INSERT INTO starter_tunnel_health_capacity(id) VALUES(1)','DELETE FROM starter_tunnel_health_capacity WHERE FALSE','UPDATE starter_tunnel_health_samples SET id=id WHERE FALSE']
    for query in denied:
        result = sql(query, role=APP, password='app-ci-only', check=False)
        assert result.returncode != 0 and b'permission denied' in result.stderr, (query, result.stderr)
    checks.append(str(len(denied))+' least-privilege SQL denials; no DDL/ledger/account-tenant-provider hard delete/import proof mutation/audit mutation')
    start(NAME_PREFIX+'-source', BASE_PORT, 'starter_delivery')
    token = login()
    http('/api/starter/me', token='', expected=401)
    http('/api/starter/me', headers={'Cookie': 'x-token=' + token}, expected=401)
    for path in ['/api/autoCode/getDB', '/api/customer/getExaCustomerList', '/api/sysExportTemplate/exportExcel', '/api/swagger/index.html', '/not-a-build-asset', '/api/user/getUserInfo']:
        http(path, token=token, expected=404)
    checks.append('production HTTP surface and ambient cookie rejection')
    # Actual role/binding writes under the unprivileged embedded process, not owner SQL.
    delegate_token=login('delivery.delegate')
    http('/api/starter/tenants/alpha/projects',token=delegate_token,expected=403)
    access='/api/starter/tenants/alpha'
    change={'name':'Runtime-created readers','description':'Low-privilege administration proof','enabled':True,'version':0,'permissions':{'projects.read':'own'},'reason':'explicit HTTP acceptance'}
    data(access+'/role-preview','POST',{**change,'id':''},token)
    created_role=data(access+'/roles','POST',change,token)[0]['after']
    def binding_change(auth, enabled, base=None):
        members,_=data(access+'/members',token=auth,base=base)
        member=next(m for m in members if m['accountId']==subjects['delegate'][4:])
        assignment,_=data(access+'/members/'+member['id']+'/assignments',token=auth,base=base)
        ids=[rid for rid in assignment['roleIds'] if rid!=created_role['id']]
        if enabled:ids.append(created_role['id'])
        return data(access+'/members/'+member['id']+'/assignments','PUT',{'roleIds':ids,'memberVersion':member['version'],'assignmentVersion':member['assignmentVersion'],'reason':'explicit HTTP assignment acceptance'},auth,base=base)[0]
    binding_change(token,True)
    http('/api/starter/tenants/alpha/projects',token=delegate_token)
    http('/api/starter/tenants/alpha/projects','POST',{'title':'missing create key'},delegate_token,expected=403)
    http('/api/starter/tenants/alpha/customers',token=delegate_token,expected=403)
    http('/api/starter/tenants/alpha/members',token=delegate_token,expected=403)
    checks.append('unprivileged embedded HTTP role CRUD/preview/binding/audit and explicit-key default-deny')

    trace = '00-12345678901234567890123456789012-1234567890123456-01'
    customer, corr = data('/api/starter/tenants/alpha/customers', 'POST', {'name': 'Restore customer', 'phone': 'private-contact-ci'}, token, headers={'traceparent': trace, 'X-Request-ID': 'forged'})
    assert corr['X-Request-ID'] != 'forged'
    assert scalar("SELECT trace_id FROM starter_audit_events WHERE resource_id='" + customer['id'] + "'") == '12345678901234567890123456789012'
    data('/api/starter/tenants/alpha/projects', 'POST', {'title': 'Delivery project'}, token)
    order, order_headers = data('/api/starter/tenants/alpha/workorders', 'POST', {'title': 'Delivery order', 'status': 'open', 'priority': 1, 'urgent': False}, token)
    assert scalar("SELECT request_id FROM starter_audit_events WHERE resource_id='" + order['id'] + "'") == order_headers['X-Request-ID']
    boundary = 'starter-ci-boundary'
    payload = b'private-attachment-ci\n'
    multipart = ('--' + boundary + '\r\nContent-Disposition: form-data; name="file"; filename="restore-ci.txt"\r\nContent-Type: application/octet-stream\r\n\r\n').encode() + payload + ('\r\n--' + boundary + '--\r\n').encode()
    attachment = json.loads(http('/api/starter/tenants/alpha/attachments', 'POST', multipart, token, {'Content-Type': 'multipart/form-data; boundary=' + boundary})[0])['data']
    assert http('/api/starter/tenants/alpha/attachments/' + attachment['id'] + '/content', token=token)[0] == payload
    checks.append('low-privilege real CRUD projects/workorders/customers/blob + request/trace audit')
    http('/metrics', token=token, expected=401)
    metrics = http('/metrics', headers={'X-Starter-Observe-Token': OBSERVE})[0].decode()
    assert 'starter_http_duration_seconds_bucket' in metrics and 'private-contact-ci' not in metrics and customer['id'] not in metrics
    sql('REVOKE INSERT ON starter_audit_events FROM starter_app')
    http('/readyz', expected=503)
    http('/api/health')
    http('/api/starter/tenants/alpha/customers', 'POST', {'name': 'Must rollback', 'phone': ''}, token, expected=500)
    assert scalar("SELECT count(*) FROM starter_customers WHERE name='Must rollback'") == '0'
    sql('GRANT INSERT ON starter_audit_events TO starter_app')
    http('/readyz')
    sql('ALTER TABLE starter_password_credentials RENAME TO hidden_password_credentials')
    http('/readyz', expected=503)
    http('/api/health')
    sql('ALTER TABLE hidden_password_credentials RENAME TO starter_password_credentials')
    http('/readyz')
    checks.append('audit permission fault rollback; physical store failure readiness503/liveness200')
    browser(BASE, 'source')
    ctl('audit-read', '-tenant', 'alpha', '-limit', '100')
    ctl('audit-read', '-global-audit', '-limit', '100')
    before = snapshot('starter_delivery')
    backup=manager.call('backup',targets['starter_delivery'])
    backup_manifest=json.loads(Path(backup['manifestPath']).read_text());dump=Path(backup_manifest['path']).read_bytes()
    restored_target=manager.call('restore',targets['starter_delivery'],backup=backup['manifestPath'],worktree=manager.linked(ROOT,source,OUT/'manifest.json'))
    targets['starter_restored']=restored_target;datasets['starter_restored']=manager.control(restored_target)['dataset']
    after=snapshot('starter_restored')
    assert before==after,'restored data digests differ'
    ctl('check',db='starter_restored')
    restored=start(NAME_PREFIX+'-restored',BASE_PORT+1,'starter_restored')
    restored_token = login(base=restored)
    assert http('/api/starter/tenants/alpha/attachments/' + attachment['id'] + '/content', token=restored_token, base=restored)[0] == payload
    restored_customer, _ = data('/api/starter/tenants/alpha/customers/' + customer['id'], token=restored_token, base=restored)
    assert restored_customer['phone'] == 'private-contact-ci'
    restored_delegate=login('delivery.delegate',restored)
    http('/api/starter/tenants/alpha/projects',token=restored_delegate,base=restored)
    restored_roles,_=data(access+'/roles',token=restored_token,base=restored)
    assert any(r['id']==created_role['id'] and r['permissions']==created_role['permissions'] for r in restored_roles)
    binding_change(restored_token,False,restored)
    http('/api/starter/tenants/alpha/projects',token=restored_delegate,base=restored,expected=403)
    browser(restored, 'restored')
    checks.append('pg_dump/restore full-row digests for '+str(len(before))+' stores including accounts/tenants/members/roles/assignments/sessions/identity audits, offline checks, original credentials, local role revocation and exact blob download')
    # A positive control proves shared issuer/key acceptance BEFORE logout, so401 is not an issuer mismatch.
    manager.call('destroy',targets['starter_restored'])
    replica=manager.call('replica',targets['starter_delivery'],worktree=manager.linked(ROOT,source,OUT/'manifest.json'))
    second=replica['origins']['local'];containers.append(manager.control(replica)['artifactContainer']['id'])
    revoked_token=login()
    http('/api/starter/me',token=revoked_token,base=second)
    data('/api/starter/auth/logout','POST',token=revoked_token)
    http('/api/starter/me',token=revoked_token,expected=401)
    http('/api/starter/me',token=revoked_token,base=second,expected=401)
    checks.append('database logout revocation visible to fresh replica')
    logs = b''
    for target in manager.targets:
        public=json.loads((Path(os.environ['STARTER_PREVIEW_HOME'])/'instances'/target['instanceId']/'environment.json').read_text())
        for record in public.get('runtimeLogEvidence',[]):
            raw=Path(record['file']).read_bytes();assert hashlib.sha256(raw).hexdigest()==record['sha256'];logs+=raw
    for name in containers:
        result = run(['docker', 'logs', name],check=False)
        logs += result.stdout + result.stderr
    for secret in [JWT, OBSERVE, PASSWORD, token, revoked_token, 'private-contact-ci', 'private-attachment-ci']:
        assert secret.encode() not in logs, 'runtime log redaction failed'
    (REPORT / 'runtime.jsonl').write_bytes(logs)
    (REPORT / 'runtime.jsonl').chmod(0o600)
    report = {'format': 'starter-delivery-verification/v1', 'status': 'passed', 'checks': checks,'runId':manager.run_id,'sourceCommit':source,'sourceHash':artifact['sourceHash'],'buildId':artifact['buildId'],'artifactSHA256':artifact['files']['starterd'],'instanceIds':[t['instanceId'] for t in manager.targets], 'readiness':{'command':'starterd in read-only container, user 65532:65532, host network','host':'127.0.0.1','origins':[BASE,restored,second],'probeURLs':[origin+'/readyz' for origin in [BASE,restored,second]],'expectedStatus':200},'sourceSnapshot': before, 'restoredSnapshot': after, 'backupSha256': hashlib.sha256(dump).hexdigest(), 'releaseManifestSha256': hashlib.sha256((OUT / 'manifest.json').read_bytes()).hexdigest(), 'limitations': ['synthetic isolated CI only', 'no real staging/production target', 'no capacity/availability guarantee']}
    (REPORT / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
    (REPORT / 'report.json').chmod(0o600)
    print(json.dumps({'status': 'passed', 'checks': checks}, indent=2))

if __name__ == '__main__':
    try:
        main()
    finally:
        try:manager.close()
        finally:(REPORT/'personas.json').unlink(missing_ok=True)
