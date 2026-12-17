import { run, fail, write } from './core.mjs'
// Accept only Docker's exact absent-selector response, never daemon/network/permission failures.
export function absentInspect(error,selector,kind='container'){
 if(error.exitCode!==1||error.stdout?.toString().trim()!=='[]'||typeof selector!=='string')return false
 const message=String(error.cause).trim(),names=kind==='image'?[selector,...(!selector.includes(':')?[selector+':latest']:[])]:[selector]
 return names.some(name=>[...(kind==='image'?['image']:['object','container'])].some(type=>['error: ','error response from daemon: '].some(prefix=>message.slice(0,(prefix+'no such '+type+': ').length).toLowerCase()===prefix+'no such '+type+': '&&message.slice((prefix+'no such '+type+': ').length)===name)))
}
// All container mutations re-check full ID + independent manager/allocation labels.
export async function inspectOwned(resource,{allowAbsent=false,signal}={}) {
 let raw;try{raw=await run('docker',['inspect',resource.id||resource.name],{signal})}catch(e){if(allowAbsent&&absentInspect(e,resource.id||resource.name))return null;throw e}
 const c=JSON.parse(raw)[0]
 if(!resource.id){if(c.Name!=='/'+resource.name)fail('container allocation intent mismatch');resource.id=c.Id}
 if(c.Id!==resource.id||c.Config.Labels['starter.allocation']!==resource.allocationId||c.Config.Labels['starter.manager']!==resource.managerId)fail('owned container identity mismatch')
 return c
}
export async function removeOwned(resource){if(!await inspectOwned(resource,{allowAbsent:true}))return {status:'already-absent'};await run('docker',['rm','-f',resource.id])}
export async function startOwned({name,allocationId,managerId,args,env,record,task='starter-preview'}) {
 const resource={name,allocationId,managerId,task}
 await record(resource)
 resource.id=(await run('docker',['run','-d','--name',name,'--label','task='+task,'--label','purpose=baseline-process','--label','starter.allocation='+allocationId,'--label','starter.manager='+managerId,...args],{env})).toString().trim()
 await record(resource);await inspectOwned(resource);return resource
}

// Task-prepared browser images use the same independent ownership labels as containers.
export async function inspectOwnedImage(resource,{allowAbsent=false,execute=run}={}){
 let raw;try{raw=await execute('docker',['image','inspect',resource.name])}catch(error){if(allowAbsent&&absentInspect(error,resource.name,'image'))return null;throw error}
 const image=JSON.parse(raw)[0],labels=image.Config?.Labels||{},tag=resource.name.includes(':')?resource.name:resource.name+':latest'
 if(resource.id&&image.Id!==resource.id||labels['starter.manager']!==resource.managerId||labels['starter.allocation']!==resource.allocationId||labels.task!==resource.task||!image.RepoTags?.includes(tag))fail('owned browser image identity mismatch')
 resource.id||=image.Id
 return image
}
export async function removeOwnedImage(resource,{execute=run}={}){
 if(!await inspectOwnedImage(resource,{allowAbsent:true,execute}))return {status:'already-absent'}
 // No force or pruning: remove only this tag; Docker retains shared/referenced content.
 await execute('docker',['image','rm',resource.name]);return {status:'removed'}
}
