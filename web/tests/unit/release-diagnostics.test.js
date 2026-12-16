import test from 'node:test'
import assert from 'node:assert/strict'
import * as fs from 'node:fs/promises'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {createHash} from 'node:crypto'
import {build} from 'vite'
import {releaseCompilerObservation,readViteDiagnostics} from '../../../scripts/runtime-env/vite-diagnostics.mjs'
const sha=value=>createHash('sha256').update(value).digest('hex')
test('real Vite parse failure reaches the passive hook and remains a failure with disabled or unwritable observation',async t=>{
 const root=await fs.mkdtemp(join(tmpdir(),'starter-vite-observer-'));t.after(()=>fs.rm(root,{recursive:true,force:true}))
 const web=join(root,'web'),src=join(web,'src');await fs.mkdir(src,{recursive:true,mode:0o700})
 const entry=join(src,'broken.js'),text='export const value = ;\n';await fs.writeFile(entry,text,{mode:0o644})
 const files=[{path:'web/src/broken.js',mode:0o644,size:Buffer.byteLength(text),sha256:sha(text)}]
 const source={format:'starter-source/v1',commit:'a'.repeat(40),files,sourceHash:sha(JSON.stringify(files))},buildId='11111111-2222-4333-8444-555555555555',metadata=join(root,'source.json'),output=join(root,'vite-diagnostic-'+buildId+'.json')
 await fs.writeFile(metadata,JSON.stringify(source),{mode:0o600})
 const environment={STARTER_SOURCE_METADATA:metadata,STARTER_RELEASE_VITE_DIAGNOSTIC:output,STARTER_BUILD_ID:buildId}
 for(const mode of ['disabled','observed','unwritable']){
  if(mode==='unwritable'){await fs.unlink(output);await fs.mkdir(output,{mode:0o700})}
  let passed=false
  try {
   await build({configFile:false,envFile:false,root:web,publicDir:false,logLevel:'silent',mode:'production',plugins:[releaseCompilerObservation({root,environment:mode==='disabled'?{}:environment})],build:{write:false,emptyOutDir:false,copyPublicDir:false,target:'es2015',rolldownOptions:{input:entry}}})
   passed=true
  }catch(error){assert.ok(error instanceof Error)}
  assert.equal(passed,false,'observation must not swallow actual compiler failure')
  if(mode==='disabled')assert.equal(await fs.lstat(output).then(()=>true,()=>false),false)
  if(mode==='observed'){
   const value=await readViteDiagnostics(output,{source,buildId})
   assert.equal(value.state,'recorded');assert.equal(value.records[0].hook,'build-end')
   console.log(JSON.stringify({format:'starter-vite-observer-fixture/v1',status:'failed-as-injected',compiler:value}))
   assert.ok(['parse','unclassified'].includes(value.records[0].category))
   assert.equal((await fs.stat(output)).mode&0o777,0o600)
   assert.doesNotMatch(await fs.readFile(output,'utf8'),/message|stack|export const|\/tmp\//)
  }
  if(mode==='unwritable')assert.equal((await fs.lstat(output)).isDirectory(),true)
 }
 assert.equal(await fs.lstat(join(web,'dist')).then(()=>true,()=>false),false)
})
