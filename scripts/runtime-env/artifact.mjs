import * as fs from 'node:fs/promises'
import { dirname,basename,join,resolve } from 'node:path'
import {isDeepStrictEqual} from 'node:util'
import { hash,json,fail,run } from './core.mjs'
import {native,linuxTarget,requireNativeExecutable} from './platform.mjs'

const server = 'github.com/XUJiahua/starter/server'
const programs = new Map([
 ['starterd',server+'/cmd/starterd'],['starterctl',server+'/cmd/starterctl'],
 ['starteredge',server+'/cmd/starteredge'],['tunnel-fixture',server+'/internal/starter/e2e/tunnel'],
 ['tunnel-issues','example.org/tunnel-issues']
])

// Read embedded Go build info without executing any code from the release.
// Both the program path and the target are required, even for a rehashed file.
async function checkProgram(file,name,version){
 const env={...process.env,GOTOOLCHAIN:'local',GOPROXY:'off',GOSUMDB:'off',GOWORK:'off'}
 let info
 try{info=JSON.parse(await run('go',['version','-m','-json',file],{env,signal:AbortSignal.timeout(15000)}))}
 catch(cause){throw Error('unreadable Go build information: '+name,{cause})}
 const required={GOOS:'linux',GOARCH:native.arch,CGO_ENABLED:'0','-buildmode':'exe','-trimpath':'true'}
 const settings=info?.Settings
 if(info?.Path!==programs.get(name)||info.GoVersion!==version||!Array.isArray(settings)||
    Object.entries(required).some(([key,value])=>{
     const matches=settings.filter(s=>s.Key===key)
     return matches.length!==1||matches[0].Value!==value
    }))fail('release Go program or platform mismatch: '+name)
}

const productionFiles=[
 'starterd','starterctl','starteredge','tunnel-issues','starteredge-artifact.json','starteredge-version.json',
 'Dockerfile','Dockerfile.edge','assets.json','source.json','ca-certificates.crt','runtime-grants.sql',
 'tunnel-edge.example.json','tunnel.json','advanced-check.json','README.md','TUNNEL.md','ADVANCED-MODULES.md',
 'LICENSE','THIRD-PARTY-GO-LICENSES.txt','go-dependencies.json','remotedialer-LICENSE',
 'remotedialer-PATCHES-starter.md','remotedialer-provenance.json','remotedialer-starter-patches.json'
].sort()

async function checkProductionFiles(release,manifest){
 const digests={...manifest.files,'manifest.json':hash(await fs.readFile(join(release,'manifest.json')))}
 if(!manifest.modes||!isDeepStrictEqual(Object.keys(manifest.files).sort(),productionFiles)||
    !isDeepStrictEqual((await fs.readdir(release)).sort(),[...productionFiles,'manifest.json','SHA256SUMS'].sort()))
  fail('unexpected production file inventory')
 for(const name of ['manifest.json','SHA256SUMS']){
  const stat=await fs.lstat(join(release,name))
  if(!stat.isFile()||(stat.mode&0o7777)!==0o644)fail('invalid production metadata file')
 }
 const expected=Object.keys(digests).sort().map(name=>digests[name]+'  '+name+'\n').join('')
 if(await fs.readFile(join(release,'SHA256SUMS'),'utf8')!==expected)fail('production checksums mismatch')
}

export async function loadArtifact(path,{sourceCommit,allowDirty=false,ignoreModes=false,production=false}={}){
 path=resolve(path)
 if(await fs.realpath(path)!==path)fail('artifact symlink path refused')
 const manifest=await json(path),release=dirname(path),source=await json(join(release,'source.json'))
 if(manifest.modes&&JSON.stringify(Object.keys(manifest.modes).sort())!==JSON.stringify(Object.keys(manifest.files||{}).sort()))fail('artifact mode inventory must exactly match files')
 if(manifest.format!==(production?'starter-production/v1':'starter-release/v1')||source.format!=='starter-source/v1')fail('unknown artifact/source format')
 if(production){
  if(source.dirty!==false||((await fs.stat(release)).mode&0o7022))fail("unsafe production release directory or source")
  await checkProductionFiles(release,manifest)
 }
 if(manifest.target!==linuxTarget||!/^go version go\d+\.\d+\.\d+ linux\/(?:amd64|arm64)$/.test(manifest.toolchain?.go)||manifest.toolchain.go.split(' ')[3]!==linuxTarget)fail('release target and Go toolchain must match native '+linuxTarget)
 if(!/^[a-f0-9-]{36}$/.test(manifest.buildId)||!/^[a-f0-9]{64}$/.test(manifest.sourceHash))fail('artifact requires immutable build identity')
 if(hash(JSON.stringify(source.files))!==source.sourceHash||source.sourceDateEpoch!==manifest.sourceDateEpoch)fail('artifact source inventory hash/epoch mismatch')
 if(source.sourceHash!==manifest.sourceHash||source.commit!==manifest.revision||(sourceCommit&&source.commit!==sourceCommit)||(!allowDirty&&source.dirty))fail('artifact source mismatch or dirty gate source')
 const required=['starterd','starterctl','assets.json','runtime-grants.sql','source.json']
 if(!production)required.push('e2e-fixture.py','starter_fixture.py')
 // Historical baseline artifacts keep their v1 identity. A source that includes
 // this reviewed advanced module must deliver its independent executable too.
 const tunnel=source.files.some(file=>file.path==='contracts/advanced/tunnel.json')
 const admission=source.files.some(file=>file.path==='server/internal/starter/tunnel/agentartifact/bundle.go')
 const shared=source.files.some(file=>file.path==='server/internal/starter/tunnel/shared_assets.go')
 if(shared){
  required.push('tunnel-issues')
  const script=source.files.filter(file=>file.path==='server/internal/starter/tunnel/issues.js')
  const example=manifest.sharedExample
  if(!manifest.modes||!example||example.adapter!=='example-shared-v1'||example.sha256!==manifest.files['tunnel-issues']||script.length!==1||example.scriptSHA256!==script[0].sha256||!source.files.some(file=>file.path==='examples/tunnel-issues/main.go'))fail('shared example build mismatch')
 }
 if(production&&(!tunnel||!admission||!shared))fail('incomplete production source inventory')
 if(tunnel)required.push('starteredge','starteredge-version.json','tunnel.json','tunnel-edge.example.json')
 if(tunnel&&!production)required.push('tunnel-fixture')
 if(admission)required.push('starteredge-artifact.json')
 for(const name of required)if(!manifest.files[name])fail('artifact inventory missing '+name)
 for(const [name,digest] of Object.entries(manifest.files)){
  if(name!==basename(name)||!/^[a-f0-9]{64}$/.test(digest))fail('unsafe artifact inventory')
  const stat=await fs.lstat(join(release,name));if(!stat.isFile()||stat.isSymbolicLink())fail('artifact must contain ordinary files')
  const bytes=await fs.readFile(join(release,name))
  if(hash(bytes)!==digest)fail('artifact hash mismatch')
  if(programs.has(name)){
   requireNativeExecutable(bytes,name)
   await checkProgram(join(release,name),name,manifest.toolchain.go.split(' ')[2])
  }
  if(manifest.modes){const expected=programs.has(name)?0o755:0o644;if(manifest.modes[name]!==expected||!ignoreModes&&(stat.mode&0o7777)!==expected)fail('artifact file mode mismatch')}
 }
 if(tunnel){const edge=await json(join(release,'starteredge-version.json'));if(edge.command!=='starteredge'||edge.revision!==source.commit||edge.protocol!=='starter-tunnel/2')fail('edge binary metadata does not match release source/protocol')}
 if(admission){
  const descriptor=await json(join(release,'starteredge-artifact.json')),edge=await json(join(release,'starteredge-version.json'))
  const info={revision:source.commit,sourceHash:source.sourceHash,buildId:manifest.buildId,goos:'linux',goarch:native.arch,protocol:'starter-tunnel/2',capability:'starter-edge-admission/2'}
  const keys=['format','filename','info','goVersion','size','sha256'].sort()
  if(JSON.stringify(Object.keys(descriptor).sort())!==JSON.stringify(keys)||!descriptor.info||JSON.stringify(Object.keys(descriptor.info).sort())!==JSON.stringify(Object.keys(info).sort())||Object.entries(info).some(([key,value])=>descriptor.info[key]!==value||edge[key]!==value))fail('agent artifact descriptor does not match exact release identity')
  const size=(await fs.stat(join(release,'starteredge'))).size,go=manifest.toolchain?.go?.split(' ')[2]
  if(descriptor.format!=='starter-edge-artifact/v1'||descriptor.filename!=='starteredge'||!Number.isSafeInteger(descriptor.size)||descriptor.size<1||descriptor.size>16*1024**2||descriptor.size!==size||descriptor.sha256!==manifest.files.starteredge||!/^go\d+\.\d+\.\d+$/.test(go||'')||descriptor.goVersion!==go)fail('agent artifact descriptor bounds or manifest binding mismatch')
 }
 return {buildId:manifest.buildId,source,manifest,artifactSHA256:manifest.files.starterd,directory:dirname(release),releaseDirectory:release}
}

export const releasePath=(build,name='')=>join(build.releaseDirectory||join(build.directory,'release'),name)


// A retained descriptor is an identity commitment. A different manifest at the
// same path requires an explicit candidate, even if starterd itself is unchanged.
export const releaseIdentitySHA256=({source,manifest})=>hash(JSON.stringify({source,manifest}))
export function assertArtifactIdentity(stored,actual){
 if(actual.buildId!==stored.buildId||actual.artifactSHA256!==stored.artifactSHA256||
    !isDeepStrictEqual(actual.manifest,stored.manifest)||!isDeepStrictEqual(actual.source,stored.source)){
  fail('retained build identity mismatch')
 }
}
export async function recheckArtifact(stored,options){
 const actual=await loadArtifact(releasePath(stored,'manifest.json'),options)
 assertArtifactIdentity(stored,actual)
 return {...stored,...actual}
}
