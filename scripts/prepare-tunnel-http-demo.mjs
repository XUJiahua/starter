#!/usr/bin/env node
import {requireNativeLinux} from './runtime-env/platform.mjs'
import {parseArgs} from 'node:util'
import {prepareDemo} from './runtime-env/tunnel-http-demo.mjs'
import {prepareSharedDemo} from './runtime-env/tunnel-http-demo-shared.mjs'

try{
 const args=process.argv.slice(2),seen=new Set()
 for(let i=0;i<args.length;i+=2){if(!['--config','--artifact','--out','--deployment','--shared'].includes(args[i])||seen.has(args[i])||!args[i+1]||args[i+1].startsWith('--'))throw new Error('closed single options required');seen.add(args[i])}
 const {values,positionals}=parseArgs({args,allowPositionals:false,options:Object.fromEntries(['config','artifact','out','deployment','shared'].map(k=>[k,{type:'string'}]))})
 if(positionals.length||Object.values(values).some(v=>!v)||!values.out)throw new Error('required demo input missing')
 requireNativeLinux()
 let result
 if(values.deployment||values.shared){
  if(!values.deployment||!values.shared||values.config||values.artifact)throw new Error('exclusive shared binding options required')
  result=await prepareSharedDemo({deployment:values.deployment,inputFile:values.shared,output:values.out})
 }else{
  if(!values.config||!values.artifact)throw new Error('required demo input missing')
  result=await prepareDemo({configFile:values.config,artifactFile:values.artifact,output:values.out})
 }
 console.log(JSON.stringify(result))
}catch{
 console.error(JSON.stringify({format:'starter-http-demo-prepared/v1',status:'failed',reason:'configuration, verified release or fresh private output refused; no runtime started'}));process.exitCode=1
}
