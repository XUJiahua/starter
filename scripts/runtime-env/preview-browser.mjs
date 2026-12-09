// Real embedded UI + actual manager refresh. No mocked metadata or forced navigation.
import {createRequire} from 'node:module'
import * as fs from 'node:fs/promises'
import assert from 'node:assert/strict'
import {dirname,join} from 'node:path'
import {hash} from './core.mjs'
const c=JSON.parse(await fs.readFile(process.argv[2],'utf8')),require=createRequire(c.package),{chromium,expect}=require('@playwright/test')
const browser=await chromium.launch({headless:true,...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE?{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE}:{})})
let context,result={format:'starter-preview-browser-control/v1',status:'failed',source:c.source,oldBuildId:c.oldBuildId,instanceId:c.instanceId,datasetId:c.datasetId},writes=0,phase='launch'
try{
 result.browserVersion=browser.version()
 context=await browser.newContext({locale:'zh-CN'});await context.tracing.start({screenshots:true,snapshots:true,sources:true});const page=await context.newPage();await page.clock.install()
 page.on('request',request=>{if(!['GET','HEAD','OPTIONS'].includes(request.method())&&request.url().includes('/starter/tenants/'))writes++})
 phase='login'
 await page.goto(c.origin+'/#/starter/projects');await page.getByPlaceholder('请输入用户名').fill(c.username);await page.getByPlaceholder('请输入密码',{exact:true}).fill(c.password);await page.getByRole('button',{name:/登\s*录/}).click();await expect(page.getByRole('heading',{name:'项目管理'})).toBeVisible()
 phase='draft'
 const badge=page.locator('.preview-version');await expect(badge).toHaveAttribute('role','status');await expect(badge).toHaveAccessibleName(new RegExp(c.oldBuildId.slice(0,8)));await expect(badge).toHaveText('预览')
 await page.getByRole('button',{name:'新建项目'}).click();const dialog=page.getByRole('dialog'),input=dialog.getByRole('textbox');await input.fill('Unsaved actual refresh draft');await input.focus()
 const documentBuild=await page.locator('meta[name="starter-build"]').getAttribute('content');assert.equal(documentBuild,c.oldBuildId)
 await fs.writeFile(c.ready,JSON.stringify({status:'draft-ready',documentBuild,writes})+'\n',{mode:0o600,flag:'wx'})
 phase='await-manager-refresh'
 let next
 for(let n=0;n<6000;n++){try{next=JSON.parse(await fs.readFile(c.continue,'utf8'));break}catch{}await new Promise(r=>setTimeout(r,50))}
 assert.ok(next?.newBuildId&&next.newBuildId!==c.oldBuildId,'actual different build must become ready')
 phase='verify-draft-and-update'
 await page.clock.runFor(31000);await expect(input).toHaveValue('Unsaved actual refresh draft');await expect(input).toBeFocused();await expect(badge).toHaveAccessibleName(new RegExp(c.oldBuildId.slice(0,8)));assert.equal(writes,0);assert.equal(await page.locator('meta[name="starter-build"]').getAttribute('content'),documentBuild)
 await page.screenshot({path:c.screenshot,fullPage:true})
 await dialog.getByRole('button',{name:/Cancel|取消/}).click();await page.getByRole('dialog').filter({has:page.getByRole('button',{name:/继续编辑|Continue editing/})}).getByRole('button',{name:/^(离开|Leave)$/}).click();await expect(dialog).not.toBeVisible();await expect(badge).toHaveAccessibleName(/已有新版本/)
 assert.equal(await page.locator('meta[name="starter-build"]').getAttribute('content'),documentBuild);assert.equal(writes,0)
 result={...result,status:'passed',newBuildId:next.newBuildId,checks:['actual old embedded Vue and same instance refreshed to different artifact','dirty focused draft retained; polite status paused','no auto reload, focus change or mutation replay','clean editor reports new version; user retains refresh choice'],humanReview:'not performed'}
}catch(error){const raw=String(error.stack||error);await fs.writeFile(join(dirname(c.result),'failure.log'),raw,{mode:0o600,flag:'wx'});Object.assign(result,{errorCode:'browser_control_failed',phase,rawLogSHA256:hash(raw)});process.exitCode=1}
finally{if(context)await context.tracing.stop({path:c.trace});await browser.close();for(const file of [c.trace,c.screenshot])try{await fs.chmod(file,0o600)}catch(error){if(error.code!=='ENOENT')throw error}await fs.writeFile(c.result,JSON.stringify(result,null,2)+'\n',{mode:0o600})}
