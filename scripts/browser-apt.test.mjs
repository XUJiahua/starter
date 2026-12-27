import {test} from 'node:test'
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'
import {tmpdir} from 'node:os'
import verifier from './runtime-env/browser-apt-verify.cjs'
import {home} from './runtime-env/core.mjs'
import {checkedBrowserAPT} from './runtime-env/browser-apt.mjs'

async function cache(t){
 const original=await checkedBrowserAPT(home()),root=await fs.mkdtemp(join(tmpdir(),'starter-public-apt-test-'));await fs.chmod(root,0o700);t.after(()=>fs.rm(root,{recursive:true,force:true}))
 for(const name of verifier.requiredFiles){await fs.mkdir(join(root,name,'..'),{recursive:true,mode:0o700});await fs.copyFile(join(original.directory,name),join(root,name))}
 return root
}
const verify=root=>verifier.verify(root,join(root,'ubuntu-archive-keyring.gpg'))
test('finite public cache verifies original Ubuntu signatures and exact two pinned debs',async t=>{const root=await cache(t),result=verify(root);assert.equal(result.status,'verified');assert.equal(Object.keys(result.files).length,8);assert.equal(result.packages.length,2)})
for(const kind of ['deb','keyring','signature','unknown-file','symlink','wrong-origin'])test('public package cache rejects '+kind+' before installation',async t=>{
 const root=await cache(t)
 if(['deb','keyring','signature'].includes(kind)){
  const name=kind==='deb'?'packages/'+verifier.pins.packages['libnss3-tools'].file:kind==='keyring'?'ubuntu-archive-keyring.gpg':'metadata/noble-updates/InRelease',file=join(root,name),bytes=await fs.readFile(file);bytes[bytes.length-1]^=1;await fs.writeFile(file,bytes)
 }
 if(kind==='unknown-file')await fs.writeFile(join(root,'credential.json'),'untrusted foreign fixture data')
 if(kind==='symlink'){const file=join(root,'ubuntu-archive-keyring.gpg');await fs.unlink(file);await fs.symlink(join(root,'manifest.json'),file)}
 if(kind==='wrong-origin'){const file=join(root,'manifest.json'),m=JSON.parse(await fs.readFile(file));m.metadata[0].origin='https://unapproved.invalid';await fs.writeFile(file,JSON.stringify(m))}
 assert.throws(()=>verify(root))
})
test('operator prototype script is ignored as import data and cannot execute',async t=>{
 const root=await cache(t),marker=join(root,'must-not-exist')
 await fs.writeFile(join(root,'verify.cjs'),"require('fs').writeFileSync("+JSON.stringify(marker)+",'unexpected')")
 assert.throws(()=>verify(root))
 assert.equal(verifier.verify(root,join(root,'ubuntu-archive-keyring.gpg'),{allowOperatorExtras:true}).status,'verified')
 assert.equal(await fs.stat(marker).then(()=>true,()=>false),false)
})

// Exercise the real prepare -> Python -> gpgv chain with the signed test cache.
// The child has no real Docker or HTTP operations. Only the fake CLI sees fault.
const fakeCLI=String.raw`#!/usr/bin/env python3
import json,os,sys,shutil,hashlib
from pathlib import Path
command=Path(sys.argv[0]).name
args=sys.argv[1:]
root=Path(os.environ['STARTER_PREVIEW_HOME'])
cache=Path(os.environ['TEST_APT_CACHE'])
fault=os.environ['TEST_APT_FAULT']
arch={'x86_64':'amd64','aarch64':'arm64'}[os.uname().machine]
config_name='config.json' if arch=='amd64' else 'arm64-config.json'
private='PRIVATE_SECRET https://invalid.example/?token=secret'
if command=='docker':
 d=Path('contracts/advanced/playwright161')
 image_id='sha256:'+hashlib.sha256((d/config_name).read_bytes()).hexdigest()
 if args[0]=='version': print('linux/'+arch)
 elif args[0]=='buildx':
  name=arch+'-manifest' if args[3]==json.loads((cache/'manifest.json').read_text())['baseImage'] else 'index'
  sys.stdout.buffer.write((d/(name+'.json')).read_bytes())
 elif args[0]=='image':
  config=json.loads((d/config_name).read_bytes())
  if fault=='image-config': config['config']['User']=private
  print(json.dumps([dict(Id=image_id,Os='linux',Architecture=arch,Config=config['config'],RepoDigests=[args[2]],RootFS=dict(Layers=config['rootfs']['diff_ids']))]))
 elif args[0]=='create':
  labels=dict(args[i+1].split('=',1) for i,v in enumerate(args) if v=='--label')
  (root/'labels').write_text(json.dumps(labels))
  print('a'*64)
 elif args[0]=='inspect':
  print(json.dumps([dict(Id='a'*64,Image=image_id,Config=dict(Labels=json.loads((root/'labels').read_text())),State=dict(Running=False),Mounts=[],HostConfig=dict(NetworkMode='none',Privileged=False))]))
 elif args[0]=='cp': shutil.copyfile(cache/'ubuntu-archive-keyring.gpg',args[2])
 elif args[0]=='rm':
  if 'cleanup' in fault: sys.exit(private)
 else: sys.exit('unexpected docker action')
elif command=='curl':
 assert args[args.index('--write-out')+1]=='%{http_code}' and args[args.index('--retry')+1]=='0'
 assert args[args.index('--connect-timeout')+1]=='10' and args[args.index('--max-time')+1]=='60'
 dest=Path(args[args.index('-o')+1])
 path=Path(str(dest).removesuffix('.partial')).relative_to(next(parent for parent in dest.parents if parent.name=='bundle'))
 print(private,dest.parent.name,file=sys.stderr)
 data=(cache/path).read_bytes()
 if path.name in ['Packages.xz','InRelease']:
  suite=dest.parent.name
  meta=next(m for m in json.loads((cache/'manifest.json').read_bytes())['metadata'] if m['suite']==suite)
  prefix=meta['origin']+'/dists/'+suite+'/'
  url=args[args.index('-o')-1]
  if path.name=='InRelease':
   assert url==prefix+'InRelease'
   phase='release'
  else:
   prefix+='main/binary-'+arch+'/'
   phase='index' if url==prefix+'by-hash/SHA256/'+meta['signedIndex']['sha256'] else 'index-named'
   if phase=='index-named': assert url==prefix+'Packages.xz'
   assert args[0]=='-q' and '--location' not in args and '--insecure' not in args
  with (root/(suite+'.calls')).open('a') as log: print(phase,file=log)
  if phase=='index' and (fault.startswith('named-') or fault=='download-cleanup' and suite=='noble-updates'):
   print('404',end='');sys.exit(22)
  if phase=='index' and fault=='download-cleanup':
   print(private,end='');sys.exit(28)
  if phase=='index' and fault.startswith('error-'):
   _,code,http=fault.split('-')
   print(http,end='');sys.exit(int(code))
  if phase=='index-named':
   if fault=='named-404': print('404',end='');sys.exit(22)
   if fault=='named-redirect': print('302',end='');sys.exit(0)
   if fault=='named-hash': data=bytes([data[0]^1])+data[1:]
   if fault=='named-length': data=data[:-1]
 if (fault=='signature' and path.name=='InRelease' and dest.parent.name=='noble-security') or (fault=='index' and path.name=='Packages.xz' and dest.parent.name=='noble-updates') or (fault=='package' and path.name.endswith('.deb')):
  data=bytes([data[0]^1])+data[1:]
 dest.write_bytes(data)
 print('200',end='')
else: sys.exit('unexpected command')
`
async function prepare(t,fault){
 const cache=await checkedBrowserAPT(home()),root=await fs.mkdtemp(join(home(),'apt-case-'))
 t.after(()=>fs.rm(root,{recursive:true,force:true}))
 // No PATH fallback to the host Docker daemon or a network download.
 for(const cli of ['flock','git','python3','gpgv','dpkg'])await fs.symlink('/usr/bin/'+cli,join(root,cli))
 for(const cli of ['docker','curl'])await fs.writeFile(join(root,cli),fakeCLI,{mode:0o700})
 const env={...process.env,STARTER_PREVIEW_HOME:root,STARTER_PREVIEW_TASK:'synthetic-apt',TEST_APT_CACHE:cache.directory,TEST_APT_FAULT:fault,PATH:root}
 if(fault==='named-decode'){
  // Fail the decoder after the real signed compressed bytes have matched.
  await fs.writeFile(join(root,'lzma.py'),"def decompress(data):\n raise ValueError('PRIVATE_SECRET')\n")
  env.PYTHONPATH=root
 }
 const result=spawnSync(process.execPath,['scripts/prepare-browser-apt.mjs'],{env,encoding:'utf8',timeout:30000})
 assert.equal(result.status,!fault||fault==='named-ok'?0:1)
 assert.equal(result.stderr,'')
 assert.doesNotMatch(result.stdout+result.stderr,/PRIVATE_SECRET|invalid\.example|token=secret/)
 const receipt=JSON.parse(result.stdout)
 assert.deepEqual(Object.keys(receipt).sort(),['cleanup','events','format','phase','preparedSource','status'])
 assert.deepEqual(receipt,JSON.parse(await fs.readFile(join(root,'browser-apt-prepare-result.json'))))
 assert.equal(receipt.preparedSource,spawnSync('git',['rev-parse','HEAD'],{encoding:'utf8'}).stdout.trim())
 const family=join(root,'public-apt'),attempt=join(family,(await fs.readdir(family)).find(x=>x.startsWith('prepare-')))
 const manifest=JSON.parse(await fs.readFile(join(cache.directory,'manifest.json')))
 const calls=async source=>(await fs.readFile(join(root,'noble-'+source+'.calls'),'utf8')).trim().split('\n')
 return {receipt,attempt,calls,packageSource:manifest.packages.find(x=>x.package.Package==='libnss3').suite.slice(6)}
}
test('NSS preparation identifies image configuration drift without publishing inspected values',async t=>{
 const {receipt}=await prepare(t,'image-config')
 assert.equal(receipt.status,'failed')
 assert.equal(receipt.phase,'image-config')
 assert.deepEqual(receipt.events,[])
 assert.deepEqual(receipt.cleanup,[])
})
test('NSS parallel downloads retain both sources and failures independently of cleanup',async t=>{
 const {receipt,attempt}=await prepare(t,'download-cleanup')
 assert.equal(receipt.status,'failed')
 assert.equal(receipt.phase,'fetch')
 assert.deepEqual(receipt.cleanup,[{status:'failed'}])
 for(const source of ['updates','security']){
  for(const phase of ['release','index'])assert.match(await fs.readFile(join(attempt,'noble-'+source+'.'+phase+'.download.log'),'utf8'),new RegExp('PRIVATE_SECRET .* noble-'+source))
  const events=receipt.events.filter(x=>x.source===source)
  assert.deepEqual(events.map(x=>x.phase),['release','signature','index-metadata','index',...(source==='updates'?['index-named','index-verify']:[])])
  assert.deepEqual(events[3],{phase:'index',source,status:'failed',curlExit:source==='updates'?22:28,httpStatus:source==='updates'?404:null,curlCategory:source==='updates'?'http':'timeout'})
 }
})
for(const fault of ['signature','index','package','cleanup',''])test('NSS real prepare receipt '+(fault||'success'),async t=>{
 const {receipt,packageSource}=await prepare(t,fault)
 assert.deepEqual(receipt.cleanup,[{status:fault==='cleanup'?'failed':'removed'}])
 const failed=receipt.events.filter(x=>x.status==='failed')
 if(!fault||fault==='cleanup'){
  assert.equal(receipt.status,'prepared')
  assert.deepEqual(failed,[])
  assert.equal(receipt.events.length,16)
  assert.equal(receipt.events.at(-1).phase,'libnss3-tools-verify')
 }else{
  assert.equal(receipt.status,'failed')
  assert.equal(failed.length,1)
  assert.equal(failed[0].phase,{signature:'signature',index:'index-verify',package:'libnss3-verify'}[fault])
  assert.equal(failed[0].source,fault==='signature'?'security':fault==='index'?'updates':packageSource)
 }
})

for(const fault of ['named-ok','named-hash','named-length','named-decode','named-404','named-redirect'])test('NSS signed index addressing '+fault,async t=>{
 const {receipt,attempt,calls}=await prepare(t,fault)
 const downloadFailed=['named-404','named-redirect'].includes(fault)
 assert.equal(receipt.status,fault==='named-ok'?'prepared':'failed')
 assert.deepEqual(receipt.cleanup,[{status:'removed'}])
 for(const source of ['updates','security']){
  assert.deepEqual(await calls(source),['release','index','index-named'])
  const events=receipt.events.filter(e=>e.source===source)
  assert.deepEqual(events[3],{phase:'index',source,status:'failed',curlExit:22,httpStatus:404,curlCategory:'http'})
  assert.deepEqual(events[4],{phase:'index-named',source,status:downloadFailed?'failed':'passed',curlExit:fault==='named-404'?22:0,httpStatus:fault==='named-404'?404:fault==='named-redirect'?302:200,curlCategory:fault==='named-404'?'http':'ok'})
  for(const phase of ['index','index-named'])assert.match(await fs.readFile(join(attempt,'noble-'+source+'.'+phase+'.download.log'),'utf8'),new RegExp('PRIVATE_SECRET .* noble-'+source))
  if(downloadFailed)assert.equal(events.length,5)
  else assert.deepEqual(events[5],{source,phase:'index-verify',status:fault==='named-ok'?'passed':'failed'})
 }
 if(fault==='named-ok'){
  assert.equal(receipt.events.length,18)
  assert.equal(receipt.events.at(-1).phase,'libnss3-tools-verify')
 }else assert.equal(receipt.events.some(e=>e.phase.startsWith('libnss3')),false)
})
for(const [code,http] of [[22,403],[22,500],[28,404],[6,'000'],[60,'000']])test('NSS no named request after curl '+code+' HTTP '+http,async t=>{
 const {receipt,calls}=await prepare(t,'error-'+code+'-'+http)
 for(const source of ['updates','security']){
  assert.deepEqual(await calls(source),['release','index'])
  const event=receipt.events.filter(e=>e.source===source).at(-1)
  assert.equal(event.phase,'index')
  assert.equal(event.curlExit,code)
  assert.equal(event.status,'failed')
 }
})
