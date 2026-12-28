#!/usr/bin/env python3
"""Create a real downstream with starter-app, install a static command module and build it.
Disposable output only. Runtime PG/browser checks use the generated reviewable fixture.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from starter_environment import Environment

ROOT = Path(__file__).resolve().parents[1]
def run(args, cwd=ROOT, env=None):
    result = subprocess.run(args, cwd=cwd, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if result.returncode:
        raise RuntimeError(' '.join(map(str, args[:3])) + ':\n' + result.stdout.decode()[-6000:])
    return result.stdout.decode().strip()

def install(repo, candidate):
    # Verify the untouched generated candidate before any domain customization.
    run(['corepack','pnpm','install','--frozen-lockfile'],cwd=repo/'web')
    verification=candidate.parent/'independent-verification.json'
    run(['go','run','./cmd/starterverify','-repo',str(repo),'-candidate',str(candidate),'-report',str(verification)],cwd=ROOT/'server')
    installation=candidate.parent/'installation-plan'
    tool=[sys.executable,str(ROOT/'scripts/module-install.py')]
    run(tool+['plan','--repo',str(repo),'--candidate',str(candidate),'--verification',str(verification),'--out',str(installation)])
    run(tool+['doctor','--repo',str(repo),'--plan',str(installation/'plan.json'),'--stage','source'])
    run(['git','apply','--check',str(installation/'installation.patch')],cwd=repo)
    run(['git','apply',str(installation/'installation.patch')],cwd=repo)
    run(tool+['doctor','--repo',str(repo),'--plan',str(installation/'plan.json')])
    # The explicitly installed domain command needs read + conditional write.
    p=repo/'server/internal/starter/modules/stocktasks/http.go'
    p.write_text(p.read_text().replace('return group.Routes()', '''resources.POST("/:id/activate",func(c *gin.Context){
 var body struct {Version int64 `json:"version"`}
 if !validID(c.Param("id")) || decode(c,&body)!=nil {send(c,nil,ErrInvalid);return}
 row,err:=service.Activate(c.Request.Context(),c.Param("tenantID"),c.Param("id"),body.Version)
 send(c,row,err)
 })
 return group.Routes()'''))
    p=repo/'server/internal/starter/modules/stocktasks/service.go'
    p.write_text(p.read_text()+'''
// Activate obtains read+command in ONE snapshot; one Decision scopes both pre-read and write.
func(s *Service) Activate(ctx context.Context,tenant,id string,version int64)(Record,error){
 var row Record
 err:=s.db.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
  decision,err:=authz.NewGuard(tx,Spec).AuthorizeAll(ctx,tenant,[]string{"stocktasks.read","stocktasks.activate"});if err!=nil{return err}
  if version<1{return ErrInvalid}
  err=decision.Constrain(tx).Clauses(clause.Locking{Strength:"UPDATE"}).Where("id=?",id).Take(&row).Error
  if errors.Is(err,gorm.ErrRecordNotFound){return ErrNotFound};if err!=nil{return err};if row.Version!=version{return ErrConflict}
  now:=time.Now().UTC().Truncate(time.Microsecond)
  result:=decision.Constrain(tx).Model(&Record{}).Where("id=? AND version=?",id,version).Updates(map[string]any{"enabled":true,"version":version+1,"updated_at":now})
  if result.Error!=nil{return result.Error};if result.RowsAffected!=1{return ErrConflict}
  row.Enabled=true;row.Version++;row.UpdatedAt=now
  return audit(tx,tenant,decision.Principal().Subject,"stocktasks.activate",id)
 });return row,err
}
''')
    p=repo/'server/internal/starter/modules/stocktasks/permissions.go'
    p.write_text(p.read_text().replace('var Spec = authz.CRUDSpec("stocktasks")','''var Spec = func() authz.ModuleSpec {
 spec:=authz.CRUDSpec("stocktasks")
 spec.Permissions=append(spec.Permissions,authz.Permission{Key:"stocktasks.activate",Mode:"write",Ranges:[]string{"own","tenant"}})
 spec.Actions=append(spec.Actions,authz.Action{Name:"activate",Required:[]string{"stocktasks.read","stocktasks.activate"}})
 return spec
}()'''))
    p=repo/'web/src/api/starter/generated/stocktasks.js';p.write_text(p.read_text()+"\nexport const activate = (tenant, row) => request({ url: path(tenant, row.id) + '/activate', method: 'post', data: { version: row.version } })\n")
    p=repo/'web/src/view/starter/generated/stocktasks.vue'
    # Downstream commands extend the thin generated page through the shared detail-actions slot.
    anchor='    <template #compare="{ record, changed }">'
    importline="import { invalidResponse } from '@/starter/records'\n"
    text=p.read_text()
    assert text.count(anchor)==1 and text.count(importline)==1, 'generated command insertion point changed'
    command='    <template #detail-actions="{ record }"><el-button :disabled="crud.busy.value || !canAct(\'stocktasks\', \'activate\', record)" @click="crud.mutate(() => api.activate(crud.tenant.value, record), crud.tenant.value)">启用库存任务</el-button></template>\n'
    p.write_text(text.replace(anchor,command+anchor).replace(importline,importline+"import { canAct } from '@/starter/permissions'\n"))
    p=repo/'web/src/starter/modules/stocktasks/index.js';p.write_text(p.read_text().replace("entry: 'dataAccessible'", "entry: 'dataReadable'"))
    # The module contributes its own tests and finite fixture, discovered without shared runner/auth/Layout edits.
    shutil.copytree(ROOT/'scripts/fixtures/stocktasks-e2e',repo/'web/tests/modules/stocktasks')
    run(['gofmt','-w','internal/starter/modules','config/starter.go','cmd/starterd/config.go'],cwd=repo/'server')

def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('--out',required=True);args=parser.parse_args()
    out=Path(args.out).absolute();out.mkdir(parents=True,exist_ok=False,mode=0o700)
    sha=run(['git','rev-parse','HEAD'])
    repo=out/'application';candidate=out/'candidate'
    run([sys.executable,'scripts/starter-app.py','create','--source',str(ROOT),'--commit',sha,'--name','starter-current-acceptance','--out',str(repo)])
    # starter-app emits explicit untracked foundation metadata; establish the clean
    # downstream baseline before independent verification and installation planning.
    run(['git', 'add', 'starter.base.json'], cwd=repo)
    run(['git', '-c', 'user.name=Starter fixture', '-c', 'user.email=starter-fixture@example.invalid', 'commit', '-m', 'Record downstream foundation metadata'], cwd=repo)
    manifest=json.loads((ROOT/'contracts/examples/inventory.json').read_text())
    next_seq=max(int(p.name[:4]) for p in (repo/'server/internal/starter/migrate/sql').glob('*.sql'))+1
    manifest.update(name='stocktasks',label='库存任务',migration=f'{next_seq:04d}_stocktasks')
    manifest['locales']['zh-CN']['label']='库存任务'
    manifest['locales']['en-US']['label']='Stock tasks'
    plan=out/'stocktasks.json';plan.write_text(json.dumps(manifest))
    run(['go','run','./cmd/startergen','-manifest',str(plan),'-out',str(candidate)],cwd=ROOT/'server')
    install(repo,candidate)
    # Reviewable, finite installation diff. No Layout/guard/boundary exceptions.
    run(['git','add','.'],cwd=repo)
    paths=run(['git','diff','--cached','--name-only'],cwd=repo).splitlines()
    allowed={'server/internal/starter/modules/registry.go','server/cmd/starterd/config.go','web/src/starter/modules/index.js','deploy/starter/runtime-grants.sql'}
    generated={str(p.relative_to(candidate/'files')) for p in (candidate/'files').rglob('*') if p.is_file()}
    contributions={'web/tests/modules/stocktasks/'+name for name in ['suite.json','fixture.json','stocktasks.spec.js']}
    assert set(paths)==allowed|generated|contributions, paths
    run(['git','-c','user.name=Starter fixture','-c','user.email=starter-fixture@example.invalid','commit','-m','Install explicit stocktasks command module'],cwd=repo)
    install_sha=run(['git','rev-parse','HEAD'],cwd=repo)
    run(['go','test','./internal/starter/runtime','./internal/starter/identityhttp','./internal/starter/oidcauth','./internal/starter/modules/...','./cmd/starterd','./config'],cwd=repo/'server')
    manager=Environment(out/'lifecycle')
    built=manager.call('build',worktree=str(repo))
    changed=run(['git','diff','--name-only'],cwd=repo).splitlines()
    assert changed == [], changed
    (out/'report.json').write_text(json.dumps({'status':'build-passed-runtime-pending','foundationCommit':sha,'applicationCommit':install_sha,'installationPaths':paths,'application':str(repo),'release':str(Path(built['manifestPath']).parent),'sourceHash':built['source']['sourceHash'],'buildId':built['buildId'],'artifactSHA256':built['artifactSHA256'],'runtimeChecks':'pending PostgreSQL least privilege, embedded browser, command, missing configuration/grant negatives'},indent=2)+'\n')
    print(out/'report.json')
if __name__=='__main__':main()
