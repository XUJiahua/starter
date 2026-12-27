// Finite acceptance dependency. Cache contents are DATA, never executable hooks.
const fs=require('node:fs'),path=require('node:path'),cp=require('node:child_process'),crypto=require('node:crypto'),assert=require('node:assert/strict')
// This verifier is also mounted alone in the prepared browser. Resolve the
// profile from that process, never from an untrusted package bundle.
const arch=({x64:'amd64',arm64:'arm64'})[process.arch]
assert.ok(arch,'unsupported browser architecture')
const registry='mcr.microsoft.com/playwright@sha256:'
const profiles={
 amd64:{
  image:registry+'cf0daee9b994042e011bc29f20cdff1a9f682a039b43fcd738f7d8a9d3bcd9d6',
  packages:{
   libnss3:{file:'libnss3_3.98-1ubuntu0.3_amd64.deb',size:1444912,sha256:'e11fdf8c09a068d0f0c3fd90ed971253dfed7227cc20d3d487fd615d4771f1bb'},
   'libnss3-tools':{file:'libnss3-tools_3.98-1ubuntu0.3_amd64.deb',size:615126,sha256:'0bb7919188cb21d3bfba5d45b5aa45848aa61b92ced34ff3f8ecda7b92d788c0'}
  }
 },
 arm64:{
  image:registry+'824f1a789072e648c62541c2cfa4479c4061a290d5c27766d67dc1dcbc19b321',
  packages:{
   libnss3:{file:'libnss3_3.98-1ubuntu0.3_arm64.deb',size:1407408,sha256:'dbdcb63bf349baea2c8dcbd28166ca2b659bed428e5712dbd667dfc068abfe1a'},
   'libnss3-tools':{file:'libnss3-tools_3.98-1ubuntu0.3_arm64.deb',size:597572,sha256:'f6f1f244dcf90322f2c8733589c35ee0c66f647ea065b1ac9f5452afe110c4dd'}
  }
 }
}
const pins=Object.freeze({...profiles[arch],keyring:'80a36b0a6de2f69f49d2df75ef473ccde121e9e190b9ea01d20a4f63778d5c31',version:'2:3.98-1ubuntu0.3'})
const origin=suite=>arch==='arm64'?'https://ports.ubuntu.com/ubuntu-ports':suite==='noble-security'?'https://security.ubuntu.com/ubuntu':'https://archive.ubuntu.com/ubuntu'
const suites=['noble-updates','noble-security'],sha=b=>crypto.createHash('sha256').update(b).digest('hex')
const requiredFiles=['manifest.json','ubuntu-archive-keyring.gpg',...suites.flatMap(s=>['metadata/'+s+'/InRelease','metadata/'+s+'/Packages.xz']),...Object.values(pins.packages).map(p=>'packages/'+p.file)].sort()
const optionalFiles=['verify.cjs',...suites.flatMap(s=>['metadata/'+s+'/Release','metadata/'+s+'/signature-status.txt'])]
function keys(value,expected){assert.ok(value&&typeof value==='object'&&!Array.isArray(value));assert.deepEqual(Object.keys(value).sort(),[...expected].sort())}
function inventory(root,allowOperatorExtras=false){
 assert.ok(path.isAbsolute(root)&&fs.realpathSync(root)===root)
 const files={},allowed=new Set([...requiredFiles,...(allowOperatorExtras?optionalFiles:[])])
 function walk(dir){const stat=fs.lstatSync(dir);assert.ok(stat.isDirectory()&&!stat.isSymbolicLink());for(const name of fs.readdirSync(dir)){const p=path.join(dir,name),s=fs.lstatSync(p);assert.ok(!s.isSymbolicLink());if(s.isDirectory()){const relative=path.relative(root,p);assert.ok([...allowed].some(name=>name.startsWith(relative+'/'))||allowOperatorExtras&&relative==='proof');walk(p);continue}const relative=path.relative(root,p);assert.ok(s.isFile()&&allowed.has(relative)&&s.size<=2*1024**2);files[relative]={sha256:sha(fs.readFileSync(p)),size:s.size}}}
 walk(root);for(const name of requiredFiles)assert.ok(files[name]);assert.ok(Object.values(files).reduce((sum,x)=>sum+x.size,0)<=6*1024**2);return files
}
function command(name,args,options={}){const r=cp.spawnSync(name,args,{timeout:10000,maxBuffer:16*1024**2,...options});assert.equal(r.error,undefined);assert.equal(r.status,0);return r.stdout}
function verify(root,keyring='/usr/share/keyrings/ubuntu-archive-keyring.gpg',{allowOperatorExtras=false}={}){
 const files=inventory(root,allowOperatorExtras),read=name=>fs.readFileSync(path.join(root,name)),manifest=JSON.parse(read('manifest.json'))
 keys(manifest,['format','task','createdAt','baseImage','keyringSHA256','metadata','packages']);assert.equal(manifest.format,'starter-task-public-apt-bundle/v1');assert.equal(manifest.baseImage,pins.image);assert.equal(manifest.keyringSHA256,pins.keyring)
 assert.ok(/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,100}$/.test(manifest.task));assert.ok(Number.isFinite(Date.parse(manifest.createdAt)))
 assert.equal(sha(fs.readFileSync(keyring)),pins.keyring);assert.equal(files['ubuntu-archive-keyring.gpg'].sha256,pins.keyring)
 assert.ok(Array.isArray(manifest.metadata));assert.deepEqual(manifest.metadata.map(m=>m.suite).sort(),[...suites].sort())
 const scratch=fs.mkdtempSync('/tmp/starter-apt-verify-');fs.chmodSync(scratch,0o700);const records=[]
 try{
  for(const m of manifest.metadata){
   keys(m,['suite','origin','inReleaseSHA256','signedIndex','uncompressedIndex','packages']);assert.equal(m.origin,origin(m.suite))
   const directory='metadata/'+m.suite,signed=path.join(root,directory,'InRelease'),releaseFile=path.join(scratch,m.suite+'.Release');assert.equal(sha(read(directory+'/InRelease')),m.inReleaseSHA256)
   const output=command('gpgv',['--homedir',scratch,'--status-fd','1','--keyring',keyring,'--output',releaseFile,signed],{encoding:'utf8'});assert.ok(output.includes('[GNUPG:] VALIDSIG '))
   const release=fs.readFileSync(releaseFile,'utf8'),field=name=>release.match(new RegExp('^'+name+': (.+)$','m'))?.[1]
   assert.equal(field('Codename'),'noble');assert.equal(field('Suite'),m.suite);const issued=Date.parse(field('Date'));assert.ok(Number.isFinite(issued)&&issued<=Date.now()+86400000);if(field('Valid-Until'))assert.ok(Date.parse(field('Valid-Until'))>Date.now())
   const sums={};let inside=false;for(const line of release.split('\n')){if(line==='SHA256:'){inside=true;continue}if(inside){if(!line.startsWith(' '))break;const [digest,size,name]=line.trim().split(/\s+/);assert.match(digest,/^[a-f0-9]{64}$/);assert.ok(Number.isSafeInteger(Number(size)));sums[name]={sha256:digest,size:Number(size)}}}
   for(const name of ['signedIndex','uncompressedIndex'])keys(m[name],['sha256','size'])
   const compressed=sums['main/binary-'+arch+'/Packages.xz'],plain=sums['main/binary-'+arch+'/Packages'];assert.ok(compressed&&plain&&compressed.size<=2*1024**2&&plain.size<=16*1024**2)
   assert.deepEqual(m.signedIndex,compressed);assert.deepEqual(m.uncompressedIndex,plain)
   const index=path.join(root,directory,'Packages.xz'),data=fs.readFileSync(index);assert.equal(data.length,compressed.size);assert.equal(sha(data),compressed.sha256)
   const decoded=command('/usr/lib/apt/apt-helper',['cat-file',index]);assert.equal(decoded.length,plain.size);assert.equal(sha(decoded),plain.sha256)
   const selected={}
   for(const block of decoded.toString().split('\n\n')){const fields={};for(const line of block.split('\n')){const match=line.match(/^([A-Za-z0-9-]+): (.*)$/);if(match)fields[match[1]]=match[2]}if(['libnss3','libnss3-tools','util-linux'].includes(fields.Package))selected[fields.Package]=fields}
   keys(m.packages,['libnss3','libnss3-tools','util-linux'])
   for(const name of Object.keys(m.packages)){const record=m.packages[name],signedRecord=selected[name];keys(record,['Package','Version','Architecture','Filename','Size','SHA256','Depends']);assert.ok(signedRecord);for(const key of Object.keys(record))assert.equal(record[key],signedRecord[key]??null);records.push({suite:m.suite,fields:signedRecord})}
  }
  assert.ok(Array.isArray(manifest.packages));assert.deepEqual(manifest.packages.map(x=>x.package.Package).sort(),Object.keys(pins.packages).sort())
  for(const item of manifest.packages){
   keys(item,['package','origin','suite','localPath','verifiedSHA256']);const p=item.package,pin=pins.packages[p.Package];assert.ok(pin);assert.equal(p.Version,pins.version);assert.equal(p.Architecture,arch);assert.equal(p.Filename,'pool/main/n/nss/'+pin.file);assert.equal(Number(p.Size),pin.size);assert.equal(p.SHA256,pin.sha256);assert.equal(item.verifiedSHA256,pin.sha256);assert.equal(item.localPath,'packages/'+pin.file)
   assert.equal(item.origin,origin(item.suite));const record=records.find(x=>x.suite===item.suite&&x.fields.Package===p.Package&&x.fields.Version===p.Version);assert.ok(record);keys(p,['Package','Version','Architecture','Filename','Size','SHA256','Depends']);for(const key of Object.keys(p))assert.equal(p[key],record.fields[key]??null)
   assert.equal(files[item.localPath].size,pin.size);assert.equal(files[item.localPath].sha256,pin.sha256)
  }
  return {format:'starter-browser-apt-verification/v1',status:'verified',baseImage:pins.image,keyringSHA256:pins.keyring,files:Object.fromEntries(requiredFiles.map(name=>[name,files[name]])),packages:Object.entries(pins.packages).map(([name,p])=>({name,version:pins.version,sha256:p.sha256}))}
 }finally{fs.rmSync(scratch,{recursive:true,force:true})}
}
function install(root){
 assert.equal(command('dpkg',['--print-architecture'],{encoding:'utf8'}).trim(),arch)
 const sourceFiles=()=>{const files={};for(const name of ['/etc/apt/sources.list',...fs.readdirSync('/etc/apt/sources.list.d').map(name=>'/etc/apt/sources.list.d/'+name)]){if(fs.existsSync(name)&&fs.lstatSync(name).isFile())files[name]=sha(fs.readFileSync(name))}return files}
 const sourcesBefore=sourceFiles(),result=verify(root),args=['-o','APT::Sandbox::User=root','-o','Acquire::Retries=0','-o','Acquire::http::Timeout=10','-o','Acquire::https::Timeout=10','-o','Acquire::http::Proxy=false','-o','Acquire::https::Proxy=false','--no-install-recommends','install','-y',...Object.values(pins.packages).map(p=>path.join(root,'packages',p.file)),'util-linux']
 const environment={...process.env,DEBIAN_FRONTEND:'noninteractive'}
 const plan=command('apt-get',['--print-uris',...args],{env:environment,encoding:'utf8',timeout:30000});assert.ok(!/https?:\/\/|ftp:\/\//i.test(plan))
 for(const line of plan.split('\n')){const match=line.match(/^'([^']+)'/);if(match){const value=new URL(match[1]);assert.equal(value.protocol,'file:');assert.ok(Object.values(pins.packages).some(p=>decodeURIComponent(value.pathname)===path.join(root,'packages',p.file)))}}
 const originalKey=sha(fs.readFileSync('/usr/share/keyrings/ubuntu-archive-keyring.gpg'))
 command('apt-get',args,{env:environment,timeout:30000});assert.equal(sha(fs.readFileSync('/usr/share/keyrings/ubuntu-archive-keyring.gpg')),originalKey)
 for(const name of Object.keys(pins.packages))assert.equal(command('dpkg-query',['-W','-f','${Version}',name],{encoding:'utf8'}),pins.version)
 assert.deepEqual(sourceFiles(),sourcesBefore);command('setpriv',['--version']);fs.accessSync('/usr/bin/certutil',fs.constants.X_OK)
 return {...result,installation:'normal APT local files; URI plan has zero external fetches'}
}
module.exports={pins,requiredFiles,inventory,verify,install}
if(require.main===module){try{assert.ok(process.argv.length===3||process.argv.length===4&&process.argv[3]==='--install');console.log(JSON.stringify(process.argv[3]?install(process.argv[2]):verify(process.argv[2])))}catch{console.error(JSON.stringify({format:'starter-browser-apt-verification/v1',status:'failed',code:'public_package_verification_failed'}));process.exitCode=1}}
