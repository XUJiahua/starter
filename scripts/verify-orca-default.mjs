#!/usr/bin/env node
// Runs only against an Environment-owned test artifact; real Orca speech is the oracle.
import {parseArgs} from 'node:util'
import {createRequire} from 'node:module'
import {spawn} from 'node:child_process'
import * as fs from 'node:fs/promises'
import {join,resolve} from 'node:path'
process.umask(0o077)
const {values}=parseArgs({options:{target:{type:'string'},personas:{type:'string'},out:{type:'string'}}})
const target=JSON.parse(await fs.readFile(values.target)),personas=JSON.parse(await fs.readFile(values.personas))
if(target.mode!=='test'||target.state!=='ready'||target.targetKind!=='artifact'||!target.origins.local.startsWith('http://127.0.0.1:'))throw Error('owned artifact test target required')
const application=JSON.parse(await fs.readFile(join(target.worktree,'web/application.json'),'utf8')),applicationName=application.name['zh-CN']
const displayNumber=Number(process.env.STARTER_ORCA_DISPLAY||192)
if(!Number.isInteger(displayNumber)||displayNumber<1||displayNumber>65535)throw Error('invalid owned Orca display')
const display=':'+displayNumber
const out=resolve(values.out);await fs.mkdir(out,{mode:0o700})
const runtime=process.env.STARTER_NATIVE_RUNTIME;if(!runtime)throw Error('isolated runtime required')
if(!process.env.PULSE_SERVER?.startsWith('unix:')||!process.env.PULSE_SOURCE)throw Error('explicit task-private Pulse server and monitor required')
if(await fs.lstat('/tmp/.X11-unix/X'+displayNumber).then(()=>true,()=>false))throw Error('Orca display already occupied')
const env={...process.env,DISPLAY:display,GDK_BACKEND:'x11',GTK_USE_PORTAL:'0',SPEECHD_ADDRESS:'unix_socket:'+join(runtime,'speech.sock')};delete env.WAYLAND_DISPLAY;delete env.GTK_MODULES;delete env.NO_AT_BRIDGE;delete env.AT_SPI_BUS_ADDRESS;delete env.DBUS_STARTER_ADDRESS;delete env.DBUS_STARTER_BUS_TYPE;env.XDG_SESSION_TYPE='x11'
const require=createRequire(resolve('web/package.json')), {chromium,expect}=require('@playwright/test')
const processes=[],handles=[]
function launch(command,args){const logfile=join(out,'process-'+processes.length+'.log');const handle=fs.open(logfile,'wx',0o600);return handle.then(h=>{handles.push(h);const child=spawn(command,args,{env,stdio:['ignore',h.fd,h.fd]});processes.push(child);return child})}
const debug=join(out,'orca-debug.log')
async function speech(text,start=0){for(let n=0;n<150;n++){const log=await fs.readFile(debug,'utf8').catch(()=> '');if(log.slice(start).split('\n').some(line=>line.includes('SPEECH OUTPUT:')&&line.includes(text)))return;await new Promise(r=>setTimeout(r,200))}throw Error('Orca did not announce '+text)}
// Wait on the task-private PCM monitor, not a guessed utterance duration.
async function capturedSpeechEnd(path, startOffset) {
 const file=await fs.open(path,'r')
 try{
  const header=Buffer.alloc(1024);await file.read(header,0,header.length,0)
  let rate,align,dataOffset
  if(header.toString('ascii',0,4)!=='RIFF'||header.toString('ascii',8,12)!=='WAVE')throw Error('expected owned WAV capture')
  for(let at=12;at+8<header.length;){const size=header.readUInt32LE(at+4),kind=header.toString('ascii',at,at+4);if(kind==='fmt '){if(header.readUInt16LE(at+8)!==1||header.readUInt16LE(at+22)!==16)throw Error('expected PCM16 capture');rate=header.readUInt32LE(at+16);align=header.readUInt16LE(at+20)}if(kind==='data'){dataOffset=at+8;break}at+=8+size+(size%2)}
  if(!rate||!align||!dataOffset)throw Error('incomplete WAV capture header')
  let position=Math.max(startOffset,dataOffset),heard=false,quiet=0,observed=0
  position-=((position-dataOffset)%align)
  for(let attempt=0;attempt<240;attempt++){
   const size=(await file.stat()).size,count=Math.min(size-position,256*1024)
   if(count>0){const bytes=Buffer.alloc(count-count%align);const {bytesRead}=await file.read(bytes,0,bytes.length,position);position+=bytesRead;observed+=bytesRead;let audible=false;for(let at=0;at+1<bytesRead;at+=2)if(Math.abs(bytes.readInt16LE(at))>16){audible=true;break}if(audible){heard=true;quiet=0}else if(heard)quiet+=bytesRead;if(heard&&quiet>=rate*1.5)return {heard:true,quietMilliseconds:quiet/rate*1000,bytesObserved:observed,startOffset,endOffset:position,oracle:'new PCM activity after brand focus followed by at least1.5s quiet on the dedicated null-sink monitor'}}
   await new Promise(resolve=>setTimeout(resolve,500))
  }
  throw Error('application-name capture did not reach audible completion')
 }finally{await file.close()}
}

let browser,status='failed'
try{
 await launch('Xvfb',[display,'-screen','0','1400x1100x24','-nolisten','tcp']);await new Promise(r=>setTimeout(r,500))
 await fs.mkdir(join(out,'speech'),{mode:0o700})
 await launch('parec',['--server='+env.PULSE_SERVER,'--device='+env.PULSE_SOURCE,'--format=s16le','--rate=44100','--channels=2','--file-format=wav',join(out,'orca-speech.wav')])
 await launch('speech-dispatcher',['--run-single','--communication-method','unix_socket','--socket-path',join(runtime,'speech.sock'),'--pid-file',join(runtime,'speech.pid'),'--log-dir',join(out,'speech'),'--timeout','0'])
 browser=await chromium.launchPersistentContext(join(out,'profile'),{headless:false,locale:'zh-CN',executablePath:'/usr/bin/google-chrome',chromiumSandbox:true,env,viewport:{width:1280,height:900},args:['--force-renderer-accessibility','--ozone-platform=x11']})
 await browser.grantPermissions(['clipboard-read','clipboard-write'],{origin:target.origins.local})
 const page=browser.pages()[0]
 await page.goto(target.origins.local+'/#/starter/qualitytasks?tenant=alpha')
 await page.getByPlaceholder('请输入用户名').fill(personas.usernames.alice)
 await page.getByPlaceholder('请输入密码',{exact:true}).fill(personas.password)
 await page.getByRole('button',{name:/登\s*录/}).click()
 await page.getByRole('button',{name:'新建产品质量任务'}).waitFor()
 await page.goto('data:text/html,<html lang="en"><title>Orca calibration</title><label for="reference">Orca reference field</label><input id="reference"><button>Reference action</button></html>')
 const voice={established:true,family:{name:'Chinese (Mandarin, latin as English)',lang:'cmn',dialect:'',variant:''}}
 await fs.mkdir(join(out,'orca'),{mode:0o700})
 await fs.writeFile(join(out,'orca/user-settings.conf'),JSON.stringify({general:{enableSpeech:true,enableBraille:false,speechServerFactory:'speechdispatcherfactory',voices:{default:voice,system:voice,hyperlink:voice,uppercase:voice},startingProfile:['Default','default'],activeProfile:['Default','default']},profiles:{default:{profile:['Default','default'],pronunciations:{},keybindings:{}}},pronunciations:{},keybindings:{}}),{mode:0o600})
 await launch('orca',['--user-prefs',join(out,'orca'),'--enable','speech','--debug-file',debug]);await speech('Screen reader on.')
 await speech('Orca calibration')
 await page.locator('input').click();await page.keyboard.press('Tab');await page.keyboard.press('Shift+Tab');await speech('Orca reference field');await page.waitForTimeout(3000)
 await fs.writeFile(join(out,'native-label-calibration.json'),JSON.stringify({status:'passed',oracle:'real Orca SPEECH OUTPUT for native HTML label/input'}),{mode:0o600})
 await page.goto(target.origins.local+'/#/starter/qualitytasks?tenant=alpha')
 await page.getByRole('heading',{name:'产品质量任务管理'}).waitFor()

 const create=page.getByRole('button',{name:'新建产品质量任务'})
 await create.focus();await page.keyboard.press('Enter')
 const dialog=page.getByRole('dialog'),field=dialog.getByRole('textbox',{name:'任务的完整业务名称与编号说明（必填）'})
 await field.click();await expect(field).toBeFocused();await page.keyboard.press('Tab');await page.keyboard.press('Shift+Tab');await expect(field).toBeFocused();await speech('任务的完整业务名称与编号说明');await page.waitForTimeout(6000)
 await dialog.getByRole('button',{name:'取消',exact:true}).focus();await page.keyboard.press('Enter')
 await dialog.waitFor({state:'hidden'});if(!await create.evaluate(el=>el===document.activeElement))throw Error('dialog focus did not return to its native keyboard invoker')
 await page.keyboard.press('Enter');await field.fill('真实读屏任务 O-006')
 const created=page.waitForResponse(r=>r.request().method()==='POST'&&r.url().endsWith('/qualitytasks'))
 await dialog.getByRole('button',{name:'保存',exact:true}).focus();await page.keyboard.press('Enter')
 const response=await created;if(response.status()!==200)throw Error('real create failed');const record=(await response.json()).data
 await page.goto(target.origins.local+'/#/starter/qualitytasks/'+record.id+'?tenant=alpha')
 await page.getByRole('heading',{name:'真实读屏任务 O-006',exact:true}).waitFor()
 const owner=page.getByRole('navigation',{name:'业务导航'}).getByRole('link',{name:'产品质量任务管理',exact:true})
 if(await owner.getAttribute('aria-current')!=='location')throw Error('hidden detail navigation ownership missing')
 const navigationStart=(await fs.readFile(debug,'utf8')).length;await owner.focus();await speech('产品质量任务管理',navigationStart);await page.waitForTimeout(3500)
 const info=page.getByRole('main').locator('summary',{hasText:'记录信息'});await info.focus();await page.keyboard.press('Enter')
 await page.locator('.starter-detail-info .entity-id details').last().locator('summary').focus();await page.keyboard.press('Enter')
 const copy=page.getByRole('button',{name:'复制标识 '+record.id});await copy.focus();await page.keyboard.press('Enter')
 await expect(page.getByRole('status').filter({hasText:'已复制完整标识'})).toBeVisible()
 await page.waitForTimeout(3500)
 if(await page.evaluate(()=>navigator.clipboard.readText())!==record.id)throw Error('clipboard bytes changed')
 await page.screenshot({path:join(out,'detail-orca.png'),fullPage:true})
 const about=page.getByRole('button',{name:'关于应用',exact:true})
 await about.focus();await page.keyboard.press('Enter')
 const licenseDialog=page.getByRole('dialog',{name:'关于应用',exact:true})
 await expect(licenseDialog).toBeVisible()
 await expect(licenseDialog.getByRole('button',{name:'关闭关于应用'})).toBeFocused()
 await page.waitForTimeout(3500)
 await page.keyboard.press('Escape');await expect(about).toBeFocused()
 await page.screenshot({path:join(out,'about-focus-return-orca.png'),fullPage:true})
 const brandAudioStart=(await fs.stat(join(out,'orca-speech.wav'))).size
 const brandSpeechStart=(await fs.readFile(debug,'utf8')).length
 await page.getByRole('link',{name:applicationName,exact:true}).focus();await speech(applicationName,brandSpeechStart)
 const completedAudio=await capturedSpeechEnd(join(out,'orca-speech.wav'),brandAudioStart)
 await fs.writeFile(join(out,'application-name-audio-end.json'),JSON.stringify(completedAudio,null,2),{mode:0o600})
 status='passed'
 await fs.writeFile(join(out,'assertions.json'),JSON.stringify({status:'ui-tasks-completed-speech-proof-pending',source:target.source,build:target.build,checks:['real Orca form label speech','native keyboard cancel returns focus','real CRUD','hidden owner location and detail return traversal','real Orca copy status speech','exact original clipboard bytes','real application-name speech followed by captured PCM completion']},null,2),{mode:0o600})
}finally{
 if(browser)try{await browser.close()}catch(e){status='failed';await fs.writeFile(join(out,'browser-cleanup-failure.log'),String(e.stack),{mode:0o600})}
 for(const p of processes.reverse())if(p.exitCode===null&&p.signalCode===null){p.kill('SIGTERM');await Promise.race([new Promise(r=>p.once('exit',r)),new Promise(r=>setTimeout(r,3000))]);if(p.exitCode===null&&p.signalCode===null){p.kill('SIGKILL');await new Promise(r=>p.once('exit',r))}}
 for(const h of handles)await h.close()
 const utterances=(await fs.readFile(debug,'utf8').catch(()=> '')).split('\n').filter(line=>line.includes('SPEECH OUTPUT:'))
 const required=[applicationName,'Orca reference field','任务的完整业务名称与编号说明','产品质量任务管理','已复制完整标识','关闭关于应用']
 const spoken=Object.fromEntries(required.map(text=>[text,utterances.some(line=>line.includes(text))]))
 const mandarinVoice=utterances.some(line=>line.includes("'lang': 'cmn'")&&line.includes('SPEECH OUTPUT:'))
 if(Object.values(spoken).some(value=>!value)||!mandarinVoice)status='failed'
 await fs.writeFile(join(out,'speech-proof.json'),JSON.stringify({status,spoken,mandarinVoice,voice:'Chinese (Mandarin, latin as English)',oracle:'real Orca SPEECH OUTPUT after graceful reader shutdown and debug flush'}),{mode:0o600})
 const audio=await fs.readFile(join(out,'orca-speech.wav')).catch(()=>Buffer.alloc(0));let pcm=Buffer.alloc(0)
 if(audio.toString('ascii',0,4)==='RIFF'&&audio.toString('ascii',8,12)==='WAVE')for(let offset=12;offset+8<=audio.length;){const size=audio.readUInt32LE(offset+4);if(audio.toString('ascii',offset,offset+4)==='data'){pcm=audio.subarray(offset+8,Math.min(offset+8+size,audio.length));break}offset+=8+size+(size%2)}
 const audioProof={bytes:audio.length,pcmBytes:pcm.length,nonSilent:pcm.some(b=>b!==0)};if(!audioProof.nonSilent)status='failed'
 await fs.writeFile(join(out,'audio-proof.json'),JSON.stringify(audioProof),{mode:0o600})
 const assertionsFile=join(out,'assertions.json');const assertions=JSON.parse(await fs.readFile(assertionsFile,'utf8').catch(()=> '{}'));assertions.status=status;assertions.spoken=spoken;assertions.audio=audioProof;await fs.writeFile(assertionsFile,JSON.stringify(assertions,null,2),{mode:0o600})
 await fs.writeFile(join(out,'status.json'),JSON.stringify({status,kind:'real-chrome-orca',browser:'/usr/bin/google-chrome'}),{mode:0o600})
}

if(status!=='passed')process.exitCode=1
