#!/usr/bin/env node
import {parseArgs} from 'node:util'
import {prepareDemo} from './runtime-env/tunnel-http-demo.mjs'

try{
 const args=process.argv.slice(2),seen=new Set()
 for(let i=0;i<args.length;i+=2){if(!['--config','--artifact','--out'].includes(args[i])||seen.has(args[i])||!args[i+1]||args[i+1].startsWith('--'))throw new Error('closed single options required');seen.add(args[i])}
 const {values,positionals}=parseArgs({args,allowPositionals:false,options:{config:{type:'string'},artifact:{type:'string'},out:{type:'string'}}})
 if(positionals.length||Object.values(values).some(v=>!v)||!values.config||!values.artifact||!values.out)throw new Error('required demo input missing')
 console.log(JSON.stringify(await prepareDemo({configFile:values.config,artifactFile:values.artifact,output:values.out})))
}catch{
 console.error(JSON.stringify({format:'starter-http-demo-prepared/v1',status:'failed',reason:'configuration, verified release or fresh private output refused; no runtime started'}));process.exitCode=1
}
