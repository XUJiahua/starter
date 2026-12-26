import * as fs from 'node:fs/promises'
import { constants } from 'node:fs'
import { join, resolve, dirname } from 'node:path'
import { run, hash, fail, write, throwIfCancelled } from './core.mjs'

export const exclusions = ['.git', 'ignored files', '.env*', '*.pem', '*.key', '*.p12', '*.local.*', 'runtime secrets']
const excluded = name => name.split('/').some(p => /^\.env(?:\.|$)/.test(p) || /\.(?:pem|key|p12)$/.test(p) || /\.local\./.test(p))
async function sourceFile(root,name){
 const parts=name.split('/');let parent=root
 for(const part of parts.slice(0,-1)){parent=join(parent,part);const s=await fs.lstat(parent);if(!s.isDirectory()||s.isSymbolicLink())fail('source directory symlink refused')}
 const path=join(root,name);if(await fs.realpath(path)!==path)fail('source symlink refused')
 const file=await fs.open(path,constants.O_RDONLY|constants.O_NOFOLLOW)
 try{const stat=await file.stat();if(!stat.isFile())fail('unsupported source type');const data=await file.readFile();if(await fs.realpath(path)!==path)fail('source path changed during read');return {stat,data}}
 finally{await file.close()}
}
export async function fingerprint(root) {
  const names = [...new Set((await run('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard'], { cwd: root })).toString().split('\0').filter(Boolean))].sort()
  const files = []
  for (const name of names) {
    throwIfCancelled()
    if (excluded(name)) continue
    if (name.split('/').includes('..')) fail('unsafe source path')
    const path = join(root, name)
    let stat; try { stat = await fs.lstat(path) } catch (e) { if (e.code === 'ENOENT') continue; throw e }
    if (!stat.isFile() && !stat.isSymbolicLink()) fail('unsupported source type')
    if (stat.isSymbolicLink()) fail('source symlinks refused; materialize reviewed files explicitly')
    const {data}=await sourceFile(root,name)
    files.push({ path: name, mode: stat.mode & 0o777, size: data.length, sha256: hash(data) })
  }
  return { files, sourceHash: hash(JSON.stringify(files)), exclusions }
}
export async function sourceMetadata(root, { clean = false } = {}) {
  root = await fs.realpath(root)
  const commit = (await run('git', ['rev-parse', 'HEAD'], { cwd: root })).toString().trim()
  const dirty = Boolean((await run('git', ['status', '--porcelain', '--untracked-files=normal'], { cwd: root })).length)
  if (clean && dirty) fail('gate source must be clean')
  const before = await fingerprint(root)
  const sourceDateEpoch = Number((await run('git', ['show', '-s', '--format=%ct', commit], { cwd: root })).toString())
  const tracked=(await run('git',['diff','--name-only','-z','HEAD'],{cwd:root})).toString().split('\0').filter(Boolean)
  const added=(await run('git',['ls-files','--others','--exclude-standard','-z'],{cwd:root})).toString().split('\0').filter(Boolean)
  const included=new Set(before.files.map(f=>f.path))
  const scope={trackedChanges:tracked.map(path=>({path,included:included.has(path)})),newFiles:added.map(path=>({path,included:included.has(path)}))}
  return { format: 'starter-source/v1', commit, dirty, sourceDateEpoch, scope, ...before }
}

export async function snapshot(root, destination, { clean = false } = {}) {
  root = await fs.realpath(root)
  const metadata = await sourceMetadata(root,{clean})
  await fs.mkdir(destination, { recursive: false, mode: 0o700 })
  for (const f of metadata.files) {
    throwIfCancelled()
    const {data}=await sourceFile(root,f.path)
    if (hash(data) !== f.sha256) fail('source changed during snapshot')
    await fs.mkdir(dirname(join(destination, f.path)), { recursive: true, mode: 0o700 })
    await fs.writeFile(join(destination, f.path), data, { mode: f.mode, flag: 'wx' })
    await fs.chmod(join(destination,f.path),f.mode)
  }
  if ((await fingerprint(root)).sourceHash !== metadata.sourceHash || (await run('git', ['rev-parse', 'HEAD'], { cwd: root })).toString().trim() !== metadata.commit) fail('source changed during snapshot')
  await write(resolve(destination, '../source.json'), metadata)
  return metadata
}

export async function verifyFrozen(root,source){
 if(source.format!=='starter-source/v1'||hash(JSON.stringify(source.files))!==source.sourceHash)fail('frozen source manifest mismatch')
 for(const file of source.files){const {data,stat}=await sourceFile(root,file.path);if(hash(data)!==file.sha256||(stat.mode&0o777)!==file.mode)fail('frozen source bytes changed')}
}

// New private test checkout only: Git source modes are independent of the caller's secret umask.
export async function checkoutSource(repository,destination,commit,source){
 if(!/^[a-f0-9]{40}$/.test(commit)||await fs.lstat(destination).then(()=>true,()=>false))fail('new exact-commit checkout required')
 const parent=dirname(resolve(destination));await fs.realpath(parent).then(actual=>{if(actual!==parent)fail('checkout parent symlink refused')})
 const script="process.umask(0o022);const r=require('node:child_process').spawnSync('git',process.argv.slice(1),{stdio:'inherit'});process.exit(r.status??1)"
 await run(process.execPath,['-e',script,'--','-c','core.hooksPath=/dev/null','worktree','add','--detach',destination,commit],{cwd:repository});await fs.chmod(destination,0o700)
 if(source){
  const actual=await fingerprint(destination)
  const bytes=files=>files.map(({mode,...file})=>file)
  if(source.commit!==commit||source.dirty||JSON.stringify(bytes(actual.files))!==JSON.stringify(bytes(source.files)))fail('case checkout differs from artifact source bytes')
  for(const file of source.files){await sourceFile(destination,file.path);await fs.chmod(join(destination,file.path),file.mode)}
  if((await fingerprint(destination)).sourceHash!==source.sourceHash)fail('case checkout modes differ from artifact source')
 }
}
