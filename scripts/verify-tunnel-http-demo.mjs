#!/usr/bin/env node
// Real disposable deployment consumer. Never selects or mutates a legacy
// Environment allocation. Raw command/HTTP diagnostics remain private.
import * as fs from 'node:fs/promises'
import {join,resolve,dirname,isAbsolute} from 'node:path'
import {parseArgs} from 'node:util'
import {createServer} from 'node:net'
import {request as httpRequest} from 'node:http'
import {randomUUID,randomBytes} from 'node:crypto'
import {prepareDemo,demoFormat} from './runtime-env/tunnel-http-demo.mjs'
import {loadArtifact} from './runtime-env/artifact.mjs'
import {verifyFixtureImage} from './runtime-env/tunnel-images.mjs'
import {run,installCancellation,withCleanup,write} from './runtime-env/core.mjs'

const taskSignal=installCancellation(),pause=ms=>new Promise(r=>setTimeout(r,ms))
const requireThat=(value,message)=>{if(!value)throw new Error(message)}
async function localHTTP(url,{method='GET',headers={},body,timeout=5000}={}){
 return new Promise((yes,no)=>{
  const signal=AbortSignal.any([taskSignal,AbortSignal.timeout(timeout)])
  const req=httpRequest(url,{method,headers,signal},res=>{
   const chunks=[];let size=0
   res.on('data',b=>{size+=b.length;if(size>2*1024**2)res.destroy(new Error('bounded local HTTP response exceeded'));else chunks.push(b)})
   res.on('error',no);res.on('end',()=>yes({status:res.statusCode,text:Buffer.concat(chunks).toString(),headers:res.headers}))
  })
  req.on('error',no);req.end(body)
 })
}
async function freePort(){return new Promise((yes,no)=>{const s=createServer();s.on('error',no);s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>yes(p))})})}
const ipv4=s=>s.split('.').reduce((n,x)=>n*256+Number(x),0)
function overlaps(a,b){const [ah,ab]=a.split('/'),[bh,bb]=b.split('/');if(!a.includes('.')||!b.includes('.'))return false;const bits=Math.min(Number(ab),Number(bb));return Math.floor(ipv4(ah)/2**(32-bits))===Math.floor(ipv4(bh)/2**(32-bits))}
async function freshSubnet(){
 const ids=(await run('docker',['network','ls','-q','--no-trunc'])).toString().trim().split(/\s+/).filter(Boolean)
 const networks=ids.length?JSON.parse(await run('docker',['network','inspect',...ids])):[]
 const existing=networks.flatMap(n=>n.IPAM?.Config||[]).map(n=>n.Subnet).filter(Boolean)
 for(let i=160;i<250;i++){const block='10.243.'+i+'.0/27';if(!existing.some(c=>overlaps(block,c)))return '10.243.'+i+'.0/29'}
 throw new Error('no isolated demo verification network block available')
}

async function verify({artifactFile,out}){
 requireThat(isAbsolute(out)&&resolve(out)===out&&await fs.realpath(dirname(out))===dirname(out),'fresh canonical external report root required')
 await fs.mkdir(out,{mode:0o700})
 const result={format:'starter-http-demo-verification/v1',status:'failed',stage:'artifact',publicCloudflare:'not-run',realThreeRPOIDC:'not-run',cleanup:'not-created',checks:{}}
 const log=await fs.open(join(out,'commands.log'),'wx',0o600),deployment=join(out,'deployment')
 let project,artifact,primaryError
 const compose=async args=>{
  await log.write(JSON.stringify({command:'docker compose',args})+'\n')
  try{return await run('docker',['compose','-f',join(deployment,'compose.json'),...args],{signal:AbortSignal.timeout(180000)})}
  catch(e){await log.write(String(e.cause||e.stack)+'\n');if(e.stdout)await log.write(e.stdout);throw e}
 }
 async function inspectOwned(){
  const ids=(await compose(['ps','--all','--quiet'])).toString().trim().split(/\s+/).filter(Boolean)
  const actual=ids.length?JSON.parse(await run('docker',['inspect',...ids])):[]
  for(const c of actual){
   requireThat(c.Config.Labels?.['starter.demo.project']===project&&c.Config.Labels['com.docker.compose.project']===project&&c.Config.Labels['starter.demo.source']===artifact.source.commit&&c.Config.Labels['starter.demo.build']===artifact.buildId,'exact disposable container owner mismatch')
   const releaseMounts=[artifact.releaseDirectory,join(artifact.releaseDirectory,'starteredge'),join(artifact.releaseDirectory,'starteredge-artifact.json')]
   for(const m of c.Mounts)requireThat(m.Type==='bind'?(m.Source.startsWith(deployment+'/')||releaseMounts.includes(m.Source)):m.Type==='tmpfs','unexpected disposable deployment mount')
  }
  return actual
 }
 try{
  artifact=await loadArtifact(artifactFile)
  Object.assign(result,{sourceCommit:artifact.source.commit,sourceHash:artifact.source.sourceHash,buildId:artifact.buildId,artifactSHA256:artifact.artifactSHA256})
  result.stage='image'
  for(const key of ['postgres16','keycloak'])await verifyFixtureImage(process.cwd(),key)
  result.stage='prepare'
  project='starter-demo-'+randomUUID().slice(0,12)
  const ports={control:await freePort(),idp:await freePort()};while(ports.idp===ports.control)ports.idp=await freePort()
  const input={format:demoFormat,project,origins:{control:'https://control.demo.example',a:'https://a.demo.example',b:'https://b.demo.example',idp:'https://idp.demo.example'},ports,tunnelId:randomUUID(),credentialsFile:join(out,'not-started-cloudflared.json'),idpIngressSubnet:await freshSubnet()}
  await write(join(out,'input.json'),input)
  await prepareDemo({configFile:join(out,'input.json'),artifactFile,output:deployment})
  result.project=project;result.stage='postgres'
  await compose(['config','--quiet'])
  result.cleanup='pending'
  await compose(['up','--detach','--wait','pg-control','pg-a'])
  result.stage='offline-install'
  for(const key of ['control','a']){
   await compose(['run','--rm','install-'+key])
   await compose(['run','--rm','ctl-'+key,'init','-username','demo-admin','-display-name','Demo','-password-env','STARTER_DEMO_BOOTSTRAP_PASSWORD'])
  }
  const plan=JSON.parse(await compose(['run','--rm','ctl-control','tunnel-entry-plan','-plan','/config/entry-catalog.json']))
  requireThat(/^[a-f0-9]{64}$/.test(plan.sha256||''),'offline entry plan lacks reviewed hash')
  await compose(['run','--rm','ctl-control','tunnel-entry-apply','-plan','/config/entry-catalog.json','-plan-sha256',plan.sha256,'-ack-stopped'])
  // psql stdin is passed directly to docker, never interpolated in shell text.
  const query=async text=>(await run('docker',['compose','-f',join(deployment,'compose.json'),'exec','-T','pg-control','sh','-c','PGPASSWORD="$POSTGRES_PASSWORD" exec psql -X -h /var/run/postgresql -U operator -d business -At -v ON_ERROR_STOP=1'],{input:text,signal:AbortSignal.timeout(30000)})).toString().trim()
  const cluster=await query('SELECT system_identifier FROM pg_control_system();'),accounts=await query('SELECT count(*) FROM starter_accounts;')
  requireThat(accounts==='1','fresh bootstrap account count mismatch')
  let rejected=false
  try{await compose(['exec','-T','--env','PGPASSWORD=deliberately-wrong-synthetic-password','pg-control','psql','-X','-h','/var/run/postgresql','-U','operator','-d','business','-c','SELECT 1'])}catch{rejected=true}
  requireThat(rejected,'socket did not enforce SCRAM password')
  result.checks.socketSCRAMRejectsWrongPassword=true
  result.stage='runtime'
  await compose(['up','--detach','app-control','app-a','idp'])
  const request=async(path,body,token)=>{
   const r=await localHTTP('http://127.0.0.1:'+ports.control+path,{method:body===undefined?'GET':'POST',headers:{Host:new URL(input.origins.control).host,...(body===undefined?{}:{'Content-Type':'application/json'}),...(token?{'x-token':token}:{})},...(body===undefined?{}:{body:JSON.stringify(body)})})
   return {...r,body:(r.headers['content-type']||'').includes('application/json')?JSON.parse(r.text):null}
  }
  async function waitFor(fn,attempts=120){let last;for(let i=0;i<attempts;i++){if(taskSignal.aborted)throw taskSignal.reason;try{last=await fn();if(last)return}catch{};await pause(500)}throw new Error('owned demo readiness deadline')}
  await waitFor(async()=>{const r=await request('/api/health');return r.status===200})
  // The only host boundary: an application host reaches the gateway, never the console.
  const appHealth=await localHTTP('http://127.0.0.1:'+ports.control+'/api/health',{headers:{Host:new URL(input.origins.a).host}})
  requireThat(appHealth.status!==200,'application host reached the console')
  result.checks.applicationHostNotConsole=true
  const html=await request('/');requireThat(html.status===200&&html.text.includes(artifact.buildId),'embedded UI build identity mismatch')
  requireThat((await request('/api/starter/me')).status===401,'anonymous request reached protected account')
  const credentials=JSON.parse(await fs.readFile(join(deployment,'credentials.json'),'utf8'))
  const login=await request('/api/base/login',{username:'demo-admin',password:credentials.applications.control.temporaryPassword})
  requireThat(login.status===200&&login.body?.data?.token,'actual bootstrap login failed')
  const token=login.body.data.token
  const newPassword='D3mo!'+randomBytes(24).toString('hex')
  const changed=await request('/api/starter/auth/change-password',{currentPassword:credentials.applications.control.temporaryPassword,newPassword},token)
  requireThat(changed.status===200,'actual password rotation failed')
  // Password rotation intentionally revokes existing local sessions. Perform a
  // new explicit login, rather than weakening or reusing the restricted token.
  const fresh=await request('/api/base/login',{username:'demo-admin',password:newPassword})
  requireThat(fresh.status===200&&fresh.body?.data?.token,'new login after password rotation failed')
  const me=await request('/api/starter/me',undefined,fresh.body.data.token)
  requireThat(me.status===200,'authenticated socket-backed account unavailable')
  result.checks.embeddedLoginAndPasswordRotation=true
  requireThat(Number(await query("SELECT count(*) FROM pg_stat_activity WHERE usename='app' AND client_addr IS NULL;"))>0,'runtime did not connect over Unix socket')
  result.checks.runtimeUnixSocket=true
  const actual=await inspectOwned(),appA=actual.find(c=>c.Config.Labels['starter.demo.component']==='app-a')
  const idp=actual.find(c=>c.Config.Labels['starter.demo.component']==='idp'),idpBindings=idp?.NetworkSettings.Ports?.['8080/tcp']
  requireThat(idpBindings?.length===1&&idpBindings[0].HostIp==='127.0.0.1'&&Number(idpBindings[0].HostPort)===ports.idp,'actual IdP loopback publication missing or changed')
  result.checks.idpLoopbackPublication=true
  requireThat(actual.filter(c=>c.Config.Labels['starter.demo.component'].startsWith('pg-')).every(c=>c.HostConfig.NetworkMode==='none'&&Object.keys(c.HostConfig.PortBindings||{}).length===0),'PG network isolation mismatch')
  result.checks.pgHasNoTCPNetwork=true
  const address=Object.values(appA.NetworkSettings.Networks)[0].IPAddress
  await waitFor(async()=>{const r=await localHTTP('http://'+address+':8080/api/health',{headers:{Host:new URL(input.origins.a).host},timeout:1000});return r.status===200})
  result.checks.targetHTTP=true
  result.stage='keycloak'
  await waitFor(async()=>{
   const r=await localHTTP('http://127.0.0.1:'+ports.idp+'/realms/'+credentials.realm+'/.well-known/openid-configuration',{headers:{Host:new URL(input.origins.idp).host,'X-Forwarded-Proto':'https','X-Forwarded-Host':new URL(input.origins.idp).host},timeout:2000})
   if(r.status!==200)return false
   const m=JSON.parse(r.text);return m.issuer===input.origins.idp+'/realms/'+credentials.realm&&m.end_session_endpoint?.startsWith(m.issuer+'/')
  },240)
  result.checks.keycloakFixedPublicIssuerBehindHTTP=true
  result.stage='retention'
  await compose(['stop','app-control','pg-control'])
  await compose(['up','--detach','--wait','pg-control'])
  requireThat(await query('SELECT system_identifier FROM pg_control_system();')===cluster&&await query('SELECT count(*) FROM starter_accounts;')===accounts,'restart changed existing cluster or accounts')
  await compose(['up','--detach','app-control'])
  await waitFor(async()=>{const r=await request('/api/health');return r.status===200})
  result.checks.clusterAndAccountsRetainedAfterRestart=true
  result.status='passed';result.stage='complete'
 }catch(error){primaryError=error;await log.write(String(error.stack||error)+'\n')}
 finally{
  try{
   await withCleanup(async()=>{
    if(result.cleanup==='pending'){
     const actual=await inspectOwned()
     for(const c of actual){
      const component=c.Config.Labels['starter.demo.component']
      requireThat(['pg-control','pg-a','app-control','app-a','idp'].includes(component),'unexpected disposable component')
      try{const raw=await run('docker',['logs',c.Id],{combined:true});await fs.writeFile(join(out,'service-'+component+'.log'),raw,{mode:0o600,flag:'wx'})}catch{await log.write('private service log unavailable: '+component+'\n')}
     }
     const stopOrder=[...actual].sort((a,b)=>Number(a.Config.Labels['starter.demo.component'].startsWith('pg-'))-Number(b.Config.Labels['starter.demo.component'].startsWith('pg-')))
     for(const c of stopOrder)if(c.State.Running)await run('docker',['stop','--time','-1',c.Id],{signal:AbortSignal.timeout(120000)})
     for(const c of actual){const [now]=JSON.parse(await run('docker',['inspect',c.Id]));requireThat(!now.State.Running,'disposable stop incomplete');await run('docker',['rm',c.Id])}
     const ids=(await run('docker',['network','ls','--quiet','--no-trunc','--filter','label=starter.demo.project='+project])).toString().trim().split(/\s+/).filter(Boolean)
     for(const id of ids){const [n]=JSON.parse(await run('docker',['network','inspect',id]));requireThat(n.Labels?.['starter.demo.source']===artifact.source.commit&&n.Labels?.['com.docker.compose.project']===project&&Object.keys(n.Containers||{}).length===0,'disposable network owner or consumers changed');await run('docker',['network','rm',id])}
     result.cleanup='success'
    }
   })
  }catch(error){result.cleanup='failed-retained';result.status='failed';primaryError||=error;await log.write(String(error.stack||error)+'\n')}
  await write(join(out,'result.json'),result);await log.close()
 }
 console.log(JSON.stringify(result));if(primaryError)process.exitCode=1
}

try{
 const {values}=parseArgs({options:{artifact:{type:'string'},out:{type:'string'}}})
 if(!values.artifact||!values.out)throw new Error('artifact and fresh private output required')
 await verify({artifactFile:resolve(values.artifact),out:values.out})
}catch{console.error(JSON.stringify({format:'starter-http-demo-verification/v1',status:'failed',stage:'preparation',cleanup:'inspect-private-report'}));process.exitCode=1}
