#!/usr/bin/env python3
"""Exercise an explicitly labelled disposable PG cluster and real embedded downstream binary."""
import argparse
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
from starter_environment import Environment
from starter_fixture import CORE_MODULES, IdentityFixture, business_permissions, role_id

def run(args, *, env=None, data=None, cwd=None, check=True):
    r=subprocess.run(args,input=data,env=env,cwd=cwd,stdout=subprocess.PIPE,stderr=subprocess.STDOUT)
    if check and r.returncode:raise RuntimeError(str(args[:3])+': '+r.stdout.decode()[-4000:])
    return r.stdout.decode().strip()
def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('--fixture',required=True);parser.add_argument('--pg-container');parser.add_argument('--pg-port',type=int);parser.add_argument('--web-port',type=int);args=parser.parse_args()
    if args.pg_container or args.pg_port or args.web_port:raise RuntimeError('external PG/port overrides retired; shared Environment owns Dataset and slot')
    out=Path(args.fixture).absolute();report=json.loads((out/'report.json').read_text());repo=Path(report['application']);release=Path(report['release'])
    manager=Environment.owned('fresh-runtime');target=None
    personas=None
    try:
        artifact=json.loads((release/'manifest.json').read_text())
        worktree=manager.linked(repo,artifact['revision'],release/'manifest.json')
        target=manager.call('allocate',artifact=str(release/'manifest.json'),worktree=worktree,fixture='none',runId=manager.run_id)
        dataset=manager.control(target)['dataset'];owner=dataset['owner'];app=dataset['app'];db=dataset['database']
        password=secrets.token_hex(24);personas=manager.directory/'personas.json';personas.write_text(json.dumps({'password':password}));personas.chmod(0o600)
        def sql(query,role=owner,database=db):
            assert role in [owner,app] and database==db
            return run(['docker','exec','-i',dataset['containerId'],'psql','-U',role,'-d',database,'-v','ON_ERROR_STOP=1','-A','-t','-c',query])
        operator={**os.environ,'STARTER_DATABASE_DSN':dataset['ownerDSN'],'SHELL_FIXTURE_PASSWORD':password}
        def ctl(*flags):return run([str(release/'starterctl'),*flags],env=operator)
        initialized=json.loads(ctl('init','-username','shell.operator','-display-name','operator','-password-env','SHELL_FIXTURE_PASSWORD'))
        fixture=IdentityFixture(sql,initialized['accountId'])
        subjects={'operator':'gva:'+initialized['accountId']}
        accounts=[('alice','own','own'),('reader','tenant','none'),('writer','none','own')]
        for username,read,write in accounts:subjects[username]=fixture.account('shell.'+username,username)
        for tenant in ['alpha','beta']:
            owner_subject=fixture.account('shell.'+tenant+'.owner',tenant+' owner')
            fixture.tenant(tenant,owner_subject,CORE_MODULES+['stocktasks'])
            for name,read,write in accounts:
                role=fixture.role(tenant,subjects[name],business_permissions(CORE_MODULES+['stocktasks'],read,write))
                fixture.member(tenant,subjects[name],[role])
        base=target['origins']['local']
        def http(path,method='GET',body=None,token='',expected=200):
            headers={'Content-Type':'application/json','x-token':token}
            request=urllib.request.Request(base+path,data=None if body is None else json.dumps(body).encode(),headers=headers,method=method)
            try:r=urllib.request.urlopen(request,timeout=10)
            except urllib.error.HTTPError as error:r=error
            raw=r.read();assert r.status==expected,(path,r.status,raw[:300])
            return json.loads(raw) if 'json' in r.headers.get('Content-Type','') else raw
        target=manager.call('start',target)
        token=http('/api/base/login','POST',{'username':'shell.alice','password':password})['data']['token']
        capabilities=http('/api/starter/capabilities',token=token)['data'];assert 'stocktasks' in capabilities['enabledModules']
        path='/api/starter/tenants/alpha/stocktasks'
        row=http(path,'POST',{'stock':0,'enabled':False},token)['data']
        # A newly compiled permission key grants nothing until an explicit reviewed role edit.
        http(path+'/'+row['id']+'/activate','POST',{'version':row['version']},token,403)
        assert http(path+'/'+row['id'],token=token)['data']['version']==row['version']
        fixture.permissions(role_id('alpha',subjects['alice']),{**business_permissions(CORE_MODULES+['stocktasks'],'own','own'),'stocktasks.activate':'own'})
        # Reader sees the command but its write ceiling still denies it; writer has no read dependency.
        active=http(path+'/'+row['id']+'/activate','POST',{'version':row['version']},token)['data'];assert active['enabled'] is True
        http(path+'/'+row['id']+'/activate','POST',{'version':row['version']},token,409)
        assert sql("SELECT count(*) FROM starter_audit_events WHERE resource_id='"+row['id']+"' AND tenant_id='alpha'",role=owner,database=db)=='2'
        sql(f'REVOKE INSERT ON starter_audit_events FROM {app}',role=owner,database=db)
        http(path+'/'+row['id']+'/activate','POST',{'version':active['version']},token,500)
        assert http(path+'/'+row['id'],token=token)['data']['version']==active['version']
        assert sql("SELECT count(*) FROM starter_audit_events WHERE resource_id='"+row['id']+"'",role=owner,database=db)=='2'
        sql(f'GRANT INSERT ON starter_audit_events TO {app}',role=owner,database=db)

        http('/api/starter/tenants/beta/stocktasks/'+row['id'],token=token,expected=404)
        http(path+'/'+row['id']+'/undeclared','POST',{},token,404)
        http(path,'HEAD',token=token,expected=404)
        sql(f'REVOKE SELECT,INSERT,UPDATE,DELETE ON starter_stocktasks FROM {app}',role=owner,database=db)
        http(path,token=token,expected=500)
        http('/readyz',expected=503)
        http('/api/health')
        sql(f'GRANT SELECT,INSERT,UPDATE,DELETE ON starter_stocktasks TO {app}',role=owner,database=db)
        http('/readyz')
        manager.call('browser',target,worktree=worktree,suite='downstream',personas=str(personas),evidence=str(manager.directory/'browser'),expected=4)
        # Separate committed variant Sources use the same immutable Build and Process lifecycle.
        # Compilation must succeed; only an actual launched nonzero exit proves missing-registry rejection.
        def variant(name,relative,transform):
            directory=Path(manager.linked(repo,artifact['revision'],release/'manifest.json'));path=directory/relative;original=path.read_text();changed=transform(original)
            assert changed!=original,'variant insertion point changed'
            path.write_text(changed);patch=run(['git','diff','--',relative],cwd=directory)
            (manager.directory/(name+'.patch')).write_text(patch)
            run(['git','add',relative],cwd=directory);run(['git','-c','user.name=Starter fixture','-c','user.email=starter-fixture@example.invalid','commit','-m','fixture: '+name],cwd=directory)
            return manager.call('build',worktree=str(directory))
        disabled=variant('disabled-module','server/cmd/starterd/config.go',lambda text:text.replace('"workorders", "stocktasks"','"workorders"'))
        target=manager.call('switch',target,artifact=disabled['manifestPath'])
        assert 'stocktasks' not in http('/api/starter/capabilities',token=token)['data']['enabledModules']
        http(path,token=token,expected=404)
        missing=variant('missing-registry','server/internal/starter/modules/registry.go',lambda text:text.replace('moduleStocktasks.New, moduleStocktasks.Routes)', 'moduleStocktasks.New, nil)'))
        rejected=manager.call('reject-startup',target,artifact=missing['manifestPath'])
        assert rejected['status']=='passed' and rejected['failure']['exitCode']!=0
        report.pop('runtimeChecks',None)
        report.update(status='runtime-passed',runtime={'readiness':{'command':'shared Environment artifact container','host':'127.0.0.1','origin':base,'probeURL':base+'/readyz','status':200},'embeddedUI':True,'sourceHash':artifact['sourceHash'],'buildId':artifact['buildId'],'artifactSHA256':artifact['files']['starterd'],'datasetId':dataset['datasetId'],'variants':{'disabled':disabled,'missingRegistry':missing,'startupRejection':rejected},'databaseRole':app,'ownsSchema':False,'commands':['offline install/init; explicit disposable owner SQL fixtures; runtime-grants','starterd embedded release','new key default-deny then reviewed local role grant; read+activate one Decision, stale409, transactional audit and rollback','foreign tenant404; undeclared404; HEAD404','missing runtime grant500, readiness503, health200 and restored readiness200; missing config404/not advertised; missing registry startup rejection','embedded browser navigation/CRUD/tenant/read-only/write-only']})
        (out/'report.json').write_text(json.dumps(report,indent=2)+'\n');print(out/'report.json')
    finally:
        try:
            try:manager.close()
            finally:
                if personas:personas.unlink(missing_ok=True)
        finally:
            manager.publish_summaries(out/'runtime-lifecycle')
if __name__=='__main__':main()
