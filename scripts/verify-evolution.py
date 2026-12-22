#!/usr/bin/env python3
"""Generate two CURRENT downstreams, evolve business code/permissions/schema, review a Git update.
No historical generator, old receipt reader, legacy schema adoption or zero-diff promise.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import tempfile
import uuid
import sys
sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
from starter_fixture import CORE_MODULES, IdentityFixture, business_permissions, role_id
ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('starter_app', ROOT / 'scripts/starter-app.py')
app = importlib.util.module_from_spec(spec);spec.loader.exec_module(app)

def run(args, cwd=ROOT, env=None):
    result = subprocess.run(args, cwd=cwd, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if result.returncode: raise RuntimeError(' '.join(map(str,args[:3])) + ':\n' + result.stdout.decode()[-10000:])
    return result.stdout

def commit(repo, message):
    app.git(repo, 'add', '.')
    app.git(repo, '-c', 'user.name=Starter CI', '-c', 'user.email=starter-ci@example.invalid', 'commit', '-m', message)
    return app.text(repo, 'rev-parse', 'HEAD')

def write(path, text):
    path.parent.mkdir(parents=True, exist_ok=True);path.write_text(text)

def frontend_lock(repo):
    web=repo/'web';path=web/'pnpm-lock.yaml'
    if not path.is_file() or (web/'package-lock.json').exists(): raise RuntimeError('one current pnpm lockfile required')
    return {'manager':'pnpm','file':path.name,'sha256':hashlib.sha256(path.read_bytes()).hexdigest()}

def install_frontend(repo, lock):
    if lock!=frontend_lock(repo): raise RuntimeError('reviewed current lock changed')
    run(['corepack','pnpm','install','--frozen-lockfile'],cwd=repo/'web')

def integrate(repo, name):
    registry=repo/'server/internal/starter/modules/registry.go'
    source=registry.read_text().replace('"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"','"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"\n"github.com/XUJiahua/starter/server/internal/starter/modules/'+name+'"')
    source=source.replace('name != "workorders" || seen[name]','(name != "workorders" && name != "'+name+'") || seen[name]')
    source=source.replace('case "workorders":','case "'+name+'":\nroutes=append(routes,'+name+'.Routes('+name+'.New(db))...)\ncase "workorders":')
    source=source.replace('catalog.Modules = append(catalog.Modules, workorders.Spec, tunnel.Spec)','catalog.Modules = append(catalog.Modules, workorders.Spec, tunnel.Spec, '+name+'.Spec)')
    registry.write_text(source)
    for path in ['server/config/starter.go','server/cmd/starterd/config.go']:
        p=repo/path;s=p.read_text().replace('name != "workorders" || seen[name]','(name != "workorders" && name != "'+name+'") || seen[name]').replace('Modules: []string{"workorders"}','Modules: []string{"workorders", "'+name+'"}');p.write_text(s)
    p=repo/'web/src/starter/modules/index.js';p.write_text("import installedModule from './"+name+"'\n"+p.read_text().replace('collectPages([','collectPages([\n installedModule,'))
    p=repo/'deploy/starter/runtime-grants.sql';p.write_text(p.read_text()+'\nGRANT SELECT,INSERT,UPDATE,DELETE ON starter_'+name+' TO :"app_role";\n')
    run(['gofmt','-w','internal/starter/modules/registry.go','config/starter.go','cmd/starterd/config.go'],cwd=repo/'server')

def harness(name):
    return '''package main
import("context";"encoding/json";"os";"errors";"github.com/XUJiahua/starter/server/internal/starter/dbopen";"gorm.io/gorm";"gorm.io/gorm/logger";"github.com/XUJiahua/starter/server/internal/starter/access";"github.com/XUJiahua/starter/server/internal/starter/identity";candidate "github.com/XUJiahua/starter/server/internal/starter/modules/'''+name+'''")
func main(){db,e:=gorm.Open(dbopen.SQLite(os.Getenv("STARTER_DATABASE_DSN")),&gorm.Config{Logger:logger.Discard});if e!=nil{panic(e)};ctx:=identity.WithPrincipal(context.Background(),identity.Principal{Subject:os.Getenv("STARTER_FIXTURE_SUBJECT")});s:=candidate.New(db);var row candidate.Record
switch os.Getenv("STARTER_FIXTURE_MODE"){
case "get":row,e=s.Get(ctx,"alpha",os.Getenv("STARTER_FIXTURE_ID"))
case "activate":
 if os.Getenv("STARTER_FIXTURE_AUDIT_FAULT")=="1"{db.Callback().Create().Before("gorm:create").Register("fixture:audit",func(tx *gorm.DB){if tx.Statement.Table=="starter_audit_events"{tx.AddError(errors.New("disposable audit failure"))}})}
 cmd:=any(s).(interface{Activate(context.Context,string,string,int64)(candidate.Record,error)})
 row,e=cmd.Activate(ctx,"alpha",os.Getenv("STARTER_FIXTURE_ID"),1)
default:var in candidate.Input;if e=json.Unmarshal([]byte(os.Getenv("STARTER_FIXTURE_INPUT")),&in);e!=nil{panic(e)};row,e=s.Create(ctx,"alpha",in)
}
if e!=nil{code:="storage";if errors.Is(e,access.ErrForbidden){code="forbidden"};if errors.Is(e,candidate.ErrNotFound){code="not-found"};if errors.Is(e,candidate.ErrConflict){code="conflict"};json.NewEncoder(os.Stdout).Encode(map[string]string{"error":code});return};if e=json.NewEncoder(os.Stdout).Encode(row);e!=nil{panic(e)}}
'''

def evolve_business(repo, module, boolean_field, boolean_json, sequence):
    p=repo/f'server/internal/starter/modules/{module}/permissions.go'
    p.write_text(p.read_text().replace(f'var Spec = authz.CRUDSpec("{module}")',f'''var Spec=func()authz.ModuleSpec{{
 spec:=authz.CRUDSpec("{module}")
 spec.Permissions=append(spec.Permissions,authz.Permission{{Key:"{module}.activate",Mode:"write",Ranges:[]string{{"own","tenant"}}}})
 spec.Actions=append(spec.Actions,authz.Action{{Name:"activate",Required:[]string{{"{module}.read","{module}.activate"}}}})
 return spec
}}()'''))
    command='''package MODULE
import("context";"errors";"time";authz "github.com/XUJiahua/starter/server/internal/starter/access";"gorm.io/gorm";"gorm.io/gorm/clause")
func(s *Service)Activate(ctx context.Context,tenant,id string,version int64)(Record,error){
 var row Record
 err:=s.db.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
  d,e:=authz.NewGuard(tx,Spec).AuthorizeAll(ctx,tenant,[]string{"MODULE.read","MODULE.activate"});if e!=nil{return e};if version<1{return ErrInvalid}
  e=d.Constrain(tx).Clauses(clause.Locking{Strength:"UPDATE"}).Where("id=?",id).Take(&row).Error
  if errors.Is(e,gorm.ErrRecordNotFound){return ErrNotFound};if e!=nil{return e};if row.Version!=version{return ErrConflict}
  now:=time.Now().UTC();r:=d.Constrain(tx).Model(&Record{}).Where("id=? AND version=?",id,version).Updates(map[string]any{"BOOLEAN_JSON":true,"version":version+1,"updated_at":now})
  if r.Error!=nil{return r.Error};if r.RowsAffected!=1{return ErrConflict};row.BOOLEAN_FIELD=true;row.Version++;row.UpdatedAt=now
  return audit(tx,tenant,d.Principal().Subject,"MODULE.activate",id)
 })
 // Downstream commands return the same representation as reads, owner display included.
 if err==nil{err=ownerOf(ctx,s.db,tenant,&row)};return row,err
}
'''.replace('MODULE',module).replace('BOOLEAN_JSON',boolean_json).replace('BOOLEAN_FIELD',boolean_field)
    write(repo/f'server/internal/starter/modules/{module}/activate.go',command)
    write(repo/f'server/internal/starter/migrate/sql/{sequence:04d}_{module}_note.sql',f"ALTER TABLE starter_{module} ADD COLUMN evolution_note TEXT NOT NULL DEFAULT '';\n")
    run(['gofmt','-w',f'internal/starter/modules/{module}'],cwd=repo/'server')

def application(tmp, reports, generator, verifier, source_sha, foundation, target_sha, setup, ordinal):
    name,module=setup['name'],setup['module'];repo=tmp/name
    app.create(ROOT,source_sha,name,repo)
    manifest=json.loads((ROOT/('contracts/examples/inventory.json' if setup['shape']=='inventory' else 'contracts/modules/workorders.json')).read_text())
    seq=max(int(p.name[:4]) for p in (repo/'server/internal/starter/migrate/sql').glob('*.sql'))+ordinal*2+1
    manifest.update(name=module,label=name,migration=f'{seq:04d}_{module}')
    manifest['locales']['zh-CN']['label']=name
    manifest['locales']['en-US']['label']=name
    path=tmp/(name+'-manifest.json');path.write_text(json.dumps(manifest));candidate=tmp/(name+'-candidate')
    run([str(generator),'-manifest',str(path),'-out',str(candidate)])
    for file in (candidate/'files').rglob('*'):
        if file.is_file():dest=repo/file.relative_to(candidate/'files');dest.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(file,dest)
    integrate(repo,module)
    write(repo/'server/cmd/evolutionfixture/main.go',harness(module));run(['gofmt','-w','cmd/evolutionfixture'],cwd=repo/'server')
    initial=commit(repo,'Install CURRENT generated module, explicit Catalog and static application wiring')
    install_frontend(repo,frontend_lock(repo))
    report_path=reports/(name+'-generated.json')
    run([str(verifier),'-repo',str(repo),'-candidate',str(candidate),'-report',str(report_path)])
    verified=json.loads(report_path.read_text());assert verified['status']=='passed' and verified['passed']==28 and verified['rolePassed']==verified['roleExpected']==14 and verified['queryPassed']==verified['queryExpected']==12,verified
    db=tmp/(name+'.sqlite');env={**os.environ,'STARTER_DATABASE_DSN':str(db)};ctl=tmp/(name+'-ctl')
    def build_ctl():run(['go','build','-o',str(ctl),'./cmd/starterctl'],cwd=repo/'server')
    def op(*args):return run([str(ctl),*args,'-driver','sqlite'],env=env)
    build_ctl();op('install')
    initialized=json.loads(run([str(ctl),'init','-driver','sqlite','-username','fixture.administrator','-display-name','administrator','-password-env','EVOLUTION_PASSWORD'],env={**env,'EVOLUTION_PASSWORD':'disposable-evolution-password'}))
    def fixture_sql(query):
        with sqlite3.connect(db) as connection:
            connection.execute('PRAGMA foreign_keys=ON');connection.executescript(query)
    fixture=IdentityFixture(fixture_sql,initialized['accountId'])
    subjects={'administrator':'gva:'+initialized['accountId']}
    for who in ['actor','peer']:subjects[who]=fixture.account('fixture.'+who,who)
    owner=fixture.account('fixture.owner','owner')
    fixture.tenant('alpha',owner,CORE_MODULES+[module])
    for who in ['actor','peer']:
        role=fixture.role('alpha',subjects[who],business_permissions(CORE_MODULES+[module],'own','own'))
        fixture.member('alpha',subjects[who],[role])
    def domain(who='actor',**extra):
        fixture={**env,'STARTER_FIXTURE_SUBJECT':subjects[who],'STARTER_FIXTURE_INPUT':json.dumps(manifest['acceptance']['create']),**extra}
        return json.loads(run(['go','run','./cmd/evolutionfixture'],cwd=repo/'server',env=fixture))
    created=domain();peer=domain('peer');assert created['ownerId']==subjects['actor'] and peer['ownerId']==subjects['peer']
    row=domain(STARTER_FIXTURE_MODE='get',STARTER_FIXTURE_ID=created['id'])
    assert row=={**created,'owner':{'name':'actor','former':False}}
    with sqlite3.connect(db) as conn:
        ledger=conn.execute('SELECT version,checksum FROM starter_v2_schema_migrations ORDER BY version').fetchall();audits=conn.execute('SELECT * FROM starter_audit_events ORDER BY id').fetchall()
    evolve_business(repo,module,'Enabled' if setup['shape']=='inventory' else 'Urgent','enabled' if setup['shape']=='inventory' else 'urgent',seq+1)
    iteration=commit(repo,'Add reviewed command permission and append-only business migration')
    build_ctl();op('migrate');op('check')
    assert domain(STARTER_FIXTURE_MODE='get',STARTER_FIXTURE_ID=row['id'])==row
    assert domain(STARTER_FIXTURE_MODE='activate',STARTER_FIXTURE_ID=row['id'])=={'error':'forbidden'}
    fixture.permissions(role_id('alpha',subjects['actor']),{**business_permissions(CORE_MODULES+[module],'own','own'),module+'.activate':'tenant'})
    assert domain(STARTER_FIXTURE_MODE='activate',STARTER_FIXTURE_ID=peer['id'])=={'error':'not-found'}
    assert domain(STARTER_FIXTURE_MODE='activate',STARTER_FIXTURE_ID=row['id'],STARTER_FIXTURE_AUDIT_FAULT='1')=={'error':'storage'}
    assert domain(STARTER_FIXTURE_MODE='get',STARTER_FIXTURE_ID=row['id'])==row
    active_write=domain(STARTER_FIXTURE_MODE='activate',STARTER_FIXTURE_ID=row['id']);assert active_write['version']==2
    active=domain(STARTER_FIXTURE_MODE='get',STARTER_FIXTURE_ID=row['id'])
    assert active=={**active_write,'owner':row['owner']}
    assert domain(STARTER_FIXTURE_MODE='activate',STARTER_FIXTURE_ID=row['id'])=={'error':'conflict'}
    app.git(repo,'fetch',str(foundation),target_sha);review=app.check_upgrade(repo,target_sha)
    app.git(repo,'-c','user.name=Starter CI','-c','user.email=starter-ci@example.invalid','merge','--no-edit',target_sha)
    merged=app.text(repo,'rev-parse','HEAD');op('check')
    assert domain(STARTER_FIXTURE_MODE='get',STARTER_FIXTURE_ID=row['id'])==active
    with sqlite3.connect(db) as conn:
        for version,checksum in ledger:assert conn.execute('SELECT checksum FROM starter_v2_schema_migrations WHERE version=?',(version,)).fetchone()==(checksum,)
        for old in audits:assert conn.execute('SELECT * FROM starter_audit_events WHERE id=?',(old[0],)).fetchone()==old
        assert conn.execute(f'SELECT evolution_note FROM starter_{module} WHERE id=?',(row['id'],)).fetchone()==('',)
        assert conn.execute('SELECT count(*) FROM starter_audit_events WHERE action=? AND resource_id=?',(module+'.activate',row['id'])).fetchone()==(1,)
    run(['go','vet','./...'],cwd=repo/'server');run(['go','test','-race','-count=1','./...'],cwd=repo/'server');run(['go','build','./...'],cwd=repo/'server')
    install_frontend(repo,frontend_lock(repo));run(['corepack','pnpm','run','build'],cwd=repo/'web')
    app.record(repo,target_sha);locked=commit(repo,'Record reviewed CURRENT foundation update after business checks');app.clean(repo)
    return {'application':name,'module':module,'foundationCommit':source_sha,'generatedCommit':initial,'businessIterationCommit':iteration,'targetCommit':target_sha,'mergeCommit':merged,'lockCommit':locked,'generatedAcceptance':{'passed':28,'expected':28,'rolePassed':14,'roleExpected':14},'upgradeReview':review,'businessChecks':['current schema install and explicit bootstrap','existing row/audits/checksums preserved through append migration','new compiled key default deny; explicit reviewed role grant','read-own/activate-tenant cannot touch foreign owner','audit fault full rollback; success exactly one audit; stale409','reviewed Git update and base record','full Go vet/race/build; pinned pnpm Vue build'],'limits':['two disposable CURRENT applications; no historical compatibility or zero-business-diff promise','synthetic foundation update changes documentation; actual business evolution adds code/key/schema']}

def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('--target-commit');args=parser.parse_args()
    sha=args.target_commit or app.text(ROOT,'rev-parse','HEAD');app.clean(ROOT);app.exact(ROOT,sha);app.compatibility(ROOT,sha)
    config=json.loads((ROOT/'contracts/upgrade-fixture.json').read_text());assert config['format']=='starter-current-evolution/v1'
    reports=Path(os.environ.get('STARTER_EVOLUTION_REPORT_DIR',str(ROOT/'starter-evolution-reports'))).absolute();reports.mkdir(parents=True,exist_ok=False)
    with tempfile.TemporaryDirectory(prefix='starter-current-evolution-') as directory:
        tmp=Path(directory);foundation=tmp/'foundation'
        run(['git','clone','--no-hardlinks','--quiet',str(ROOT),str(foundation)]);app.git(foundation,'checkout','--detach',sha)
        write(foundation/'docs/starter/evolution-fixture-note.md','Disposable CURRENT foundation update: reviewed independently from application business evolution.\n')
        target=commit(foundation,'Reviewed fixture foundation update')
        generator=tmp/'startergen';verifier=tmp/'starterverify'
        for binary,package in [(generator,'startergen'),(verifier,'starterverify')]:run(['go','build','-o',str(binary),'./cmd/'+package],cwd=ROOT/'server')
        apps=[application(tmp,reports,generator,verifier,sha,foundation,target,setup,n) for n,setup in enumerate(config['applications'])]
    (reports/'report.json').write_text(json.dumps({'format':'starter-current-evolution/v1','status':'passed','foundationCommit':sha,'applications':apps,'acceptanceChecks':{'passed':84,'expected':84},'limits':['current receipt/policy/schema only; old unused fixture databases are rebuilt','no production deployment, remote writes or automatic merge']},indent=2)+'\n');print(reports/'report.json')
if __name__=='__main__':main()
