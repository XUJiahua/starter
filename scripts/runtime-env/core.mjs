import {fileURLToPath} from 'node:url'
import { AsyncLocalStorage } from 'node:async_hooks'
import { spawn } from 'node:child_process'
import { createHash, randomUUID } from 'node:crypto'
import * as fs from 'node:fs/promises'
import { constants } from 'node:fs'
import { join, resolve, dirname, isAbsolute } from 'node:path'
import { homedir } from 'node:os'

const operationContext=new AsyncLocalStorage()
let taskSignal
export const withCleanup=fn=>operationContext.run({cleanup:true},fn)
export function throwIfCancelled(){if(!operationContext.getStore()?.cleanup&&taskSignal?.aborted)fail('task cancelled; owned state retained for cleanup/recovery')}
// Compose the existing task signal with a narrower operation deadline. Cleanup
// ignores task cancellation, while an explicitly supplied local signal remains.
export function cancellationSignal(local){const task=operationContext.getStore()?.cleanup?undefined:taskSignal;return local&&task?AbortSignal.any([local,task]):local||task}
export function installCancellation(){const controller=new AbortController();for(const signal of ['SIGINT','SIGTERM'])process.once(signal,()=>controller.abort(new Error('task cancelled')));taskSignal=controller.signal;return taskSignal}
export const hash = b => createHash('sha256').update(b).digest('hex')
export const uuid = randomUUID
export function fail(message) { throw new Error(message) }
export async function run(command, args = [], options = {}) {
  const signal=cancellationSignal(options.signal)
  if(signal?.aborted)fail('task cancelled; no new process started')
  const guard=process.env.STARTER_PREVIEW_BUILD_MODE==='disk'&&!operationContext.getStore()?.cleanup&&['go','corepack','pnpm','bash'].includes(command)
  const check=async()=>{const {budget,stateBudget}=await import('./build.mjs');const stateRoot=options.stateRoot||home();await budget(buildHome(),{stateRoot});await stateBudget(stateRoot)}
  if(guard)await check()
  let primaryError
  try{return await new Promise((yes, no) => {
    const {input,log,combined,privateFiles,stateRoot,...spawnOptions}=options
    // Cancellation is handled by the owned group below; spawn's native signal
    // rejects on 'error' before the child/its stdio has actually closed.
    delete spawnOptions.signal
    const launcher=['go','corepack','bash'].includes(command)
    if(privateFiles&&!launcher){no(new Error('private files require the existing owned command host'));return}
    const child = spawn(launcher?process.execPath:command,launcher?[fileURLToPath(new URL('./process-host.mjs',import.meta.url)),...(privateFiles?['--private-files']:[]),command,...args]:args, {detached:true,...spawnOptions, stdio: ['pipe', log??'pipe', log??'pipe'] })
    const owned=identity(child.pid)
    let cancellation,cancelError,childError
    const cancel=()=>{cancellation||=(async()=>{const id=await owned;if(id&&await alive(id))try{process.kill(-id.pid,'SIGTERM')}catch(error){if(error.code!=='ESRCH')throw error}})().catch(error=>{cancelError=error})}
    if(signal?.aborted)void cancel();else signal?.addEventListener('abort',cancel,{once:true})
    child.once('close',()=>signal?.removeEventListener('abort',cancel))
    const out = [], err = [], merged = []
    child.stdout?.on('data', b => {out.push(b);merged.push(b)}); child.stderr?.on('data', b => {err.push(b);merged.push(b)})
    child.on('error', error=>{childError||=error})
    child.on('close', async code => {
      await cancellation
      if(childError){no(childError);return}
      if(cancelError){no(cancelError);return}
      if(signal?.aborted){no(signal.reason);return}
      if(code===0)yes(Buffer.concat(combined?merged:out))
      else {const error=new Error(`${command} failed (${code}); private log required`,{cause:Buffer.concat(err).toString()});error.stdout=Buffer.concat(out);error.exitCode=code;no(error)}
    })
    child.stdin.end(options.input)
  })}catch(error){primaryError=error;throw error}finally{if(guard)try{await check()}catch(error){if(!primaryError)throw error}}
}
export async function json(file) { const handle=await fs.open(file,constants.O_RDONLY|constants.O_NOFOLLOW);try{const stat=await handle.stat();if(!stat.isFile()||stat.size>32*1024**2)fail('invalid or oversized JSON file');return JSON.parse(await handle.readFile('utf8'))}finally{await handle.close()} }
export async function write(file, data) {
  await fs.mkdir(dirname(file), { recursive: true, mode: 0o700 })
  const tmp = `${file}.${uuid()}.tmp`
  await fs.writeFile(tmp, JSON.stringify(data, null, 2) + '\n', { mode: 0o600, flag: 'wx' })
  await fs.rename(tmp, file)
}
export async function exists(file) { try { await fs.access(file); return true } catch { return false } }
export const home = () => {
  const root = process.env.STARTER_PREVIEW_HOME || join(homedir(), '.local/state/starter-preview')
  if (!isAbsolute(root)) fail('STARTER_PREVIEW_HOME must be absolute')
  return root
}
export function buildHome(){const root=process.env.STARTER_PREVIEW_BUILD_HOME;if(!root||!isAbsolute(root))fail('STARTER_PREVIEW_BUILD_HOME must name a private build directory (default bounded tmpfs, explicit disk mode); manager never mounts');return resolve(root)}
export async function privateRoot(root) {
  await fs.mkdir(root, { recursive: true, mode: 0o700 })
  const s = await fs.lstat(root)
  if (!s.isDirectory() || s.isSymbolicLink() || s.uid !== process.getuid() || (s.mode & 0o077)) fail('private root ownership/mode mismatch')
  if (resolve(root) !== await fs.realpath(root)) fail('symlink root refused')
}
export async function lock(file, fn, {waitSeconds=0}={}) {
  await fs.mkdir(dirname(file), { recursive: true, mode: 0o700 })
  const child = spawn('flock', [...(waitSeconds?['-w',String(waitSeconds)]:['-n']), file, process.execPath, '-e', "process.stdout.write('locked\\n');process.stdin.resume()"], { detached:true, stdio: ['pipe', 'pipe', 'pipe'] })
  await new Promise((yes, no) => { child.once('error', no); child.stdout.once('data', yes); child.once('exit', code => no(new Error(`lock unavailable (${code})`))) })
  try { return await fn() } finally { child.stdin.end(); await new Promise(r => child.once('close', r)) }
}
export async function identity(pid) {
  try {
    const stat = await fs.readFile(`/proc/${pid}/stat`, 'utf8')
    const fields=stat.slice(stat.lastIndexOf(')')+2).split(' ')
    return { pid, group:Number(fields[2]),session:Number(fields[3]), boot: (await fs.readFile('/proc/sys/kernel/random/boot_id', 'utf8')).trim(), start: stat.slice(stat.lastIndexOf(')') + 2).split(' ')[19], executable: await fs.readlink(`/proc/${pid}/exe`) }
  } catch { return null }
}
export async function alive(expected) { if(!expected||!Number.isInteger(expected.pid)||!expected.boot||!expected.start||!expected.executable)return false;const actual=await identity(expected.pid);return Boolean(actual&&Object.entries(expected).every(([key,value])=>actual[key]===value)) }
export async function stopProcess(expected) {
  if (!expected) return
  if (!await alive(expected)) fail('process identity mismatch; refusing signal')
  process.kill(expected.group===expected.pid&&expected.session===expected.pid?-expected.pid:expected.pid, 'SIGTERM')
  for (let i = 0; i < 100; i++) { if (!await alive(expected)) return; await new Promise(r => setTimeout(r, 100)) }
  fail('owned process did not stop; no blind SIGKILL')
}
