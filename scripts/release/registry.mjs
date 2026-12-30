import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { architectures, images, names, checksum, read, sha256, verifyBundle, write } from './bundle.mjs'
import { version } from './policy.mjs'

const { GITHUB_REPOSITORY:repo, GITHUB_REF_NAME:tag, GITHUB_SHA:revision,
  GITHUB_RUN_ID:run, GITHUB_RUN_ATTEMPT:attempt } = process.env
export function packageName(repo,image) {
  assert(images.includes(image))
  return repo.split('/')[1].toLowerCase() + (image === 'starter' ? '' : 'edge')
}
export const repository = image => 'ghcr.io/' + repo.split('/')[0].toLowerCase() + '/' + packageName(repo,image)
const docker = (...args) => execFileSync('docker',args,{encoding:'utf8',maxBuffer:16*1024*1024}).trim()
const staging = 'run-' + run + '-' + attempt

// Use the bytes from the registry, never a local image ID as a manifest digest.
export function inspect(ref, optional = false) {
  const result = spawnSync('docker',['buildx','imagetools','inspect','--raw',ref])
  if (result.status !== 0) {
    if (optional && result.status === 1 && /manifest unknown|: not found\s*$/i.test(String(result.stderr))) return null
    throw Error('registry lookup failed for ' + ref + ': ' + result.stderr)
  }
  return {digest:'sha256:' + sha256(result.stdout),manifest:JSON.parse(result.stdout)}
}

function push(arch) {
  const record = verifyBundle('starter-dist/input',tag,arch,revision)
  docker('image','load','--input','starter-dist/input/'+names(tag,arch)[1])
  const digests = {}
  for (const image of images) {
    const local = image + ':' + tag + '-' + arch
    const info = JSON.parse(docker('image','inspect',local))[0]
    assert.equal(info.Id,record.imageIDs[image])
    assert.equal(info.Config.Labels['org.opencontainers.image.revision'],revision)
    assert.equal(info.Os+'/'+info.Architecture,record.target)
    const target = repository(image) + ':' + staging + '-' + arch
    docker('tag',local,target)
    const response = docker('push','--platform',record.target,target)
    const {digest,manifest} = inspect(target)
    assert(response.includes(digest) && manifest.config?.digest, 'registry image digest mismatch')
    digests[image] = digest
  }
  write('pushed-'+arch+'.json',{record,digests})
}

export function checkIndex(index,children) {
  assert.equal(index.schemaVersion,2)
  assert.equal(index.manifests.length,architectures.length)
  for (const arch of architectures) {
    const item = index.manifests.find(m => m.platform?.os === 'linux' && m.platform.architecture === arch)
    assert.match(children[arch],/^sha256:[a-f0-9]{64}$/)
    assert.equal(item?.digest,children[arch],'unexpected image for linux/'+arch)
  }
}

function assemble() {
  const pushed = architectures.map(arch => read('starter-dist/input/pushed-'+arch+'.json'))
  const artifacts = pushed.map(({record},i) => {
    assert.equal(record.revision,revision)
    assert.equal(record.tag,tag)
    assert.equal(record.sourceHash,pushed[0].record.sourceHash)
    assert.equal(record.target,'linux/'+architectures[i])
    return record
  })
  const indexes = images.map(image => {
    const name = repository(image)
    const children = Object.fromEntries(architectures.map((arch,i) => [arch,pushed[i].digests[image]]))
    const ref = name + ':' + staging
    docker('buildx','imagetools','create','--tag',ref,...Object.values(children).map(d => name+'@'+d))
    const {manifest,digest} = inspect(ref)
    checkIndex(manifest,children)
    return {name,digest,children}
  })
  write('starter-dist/release-manifest.json',{format:'starter-distribution/v1',tag,version:tag.slice(1),revision,
    ciRun:process.env.CI_RUN,releaseRun:run,artifacts,images:indexes})
}

export function loadIndexes() {
  const manifest = read('starter-dist/release-manifest.json')
  assert.equal(manifest.revision,revision)
  assert.equal(manifest.tag,tag)
  assert.equal(manifest.releaseRun,run)
  assert.deepEqual(manifest.images.map(i => i.name),images.map(repository))
  for (const {name,digest,children} of manifest.images) {
    assert.match(digest,/^sha256:[a-f0-9]{64}$/)
    const actual = inspect(name+'@'+digest)
    assert.equal(actual.digest,digest)
    checkIndex(actual.manifest,children)
  }
  return manifest
}

function verify(arch) {
  process.umask(0o022)
  const manifest = loadIndexes()
  const record = verifyBundle('starter-dist/input',tag,arch,revision)
  assert.deepEqual(record,manifest.artifacts.find(a => a.target === record.target))
  const archive = names(tag,arch)[0]
  const dir = 'checked/' + archive.slice(0,-7)
  mkdirSync('checked')
  execFileSync('tar',['-xzf','starter-dist/input/'+archive,'-C','checked'])
  assert.equal(checksum(dir+'/manifest.json'),record.manifestSHA256)
  execFileSync('node',['scripts/verify-artifact.mjs','--production','--source',revision,
    process.cwd()+'/'+dir+'/manifest.json'],{stdio:'inherit'})
  const refs = manifest.images.map(({name,digest}) => {
    const ref = name+'@'+digest
    docker('pull','--platform',record.target,ref)
    return ref
  })
  execFileSync('python3',['scripts/release/smoke.py',dir,tag.slice(1),...refs],{stdio:'inherit'})
}

// Check both immutable names before the first write. A repeated promotion may only
// reuse the exact index. Moving aliases are computed from published versions.
export function promote(indexes,tags,immutable) {
  const pending = []
  for (const {name,digest} of indexes) {
    for (const suffix of tags) {
      const target = name + ':' + suffix
      const existing = inspect(target,true)
      if (existing?.digest === digest) continue
      if (existing && immutable) {
        // More than one release (e.g. RC and stable) can point to the same commit.
        // Keep the first immutable SHA alias, never change its version labels.
        if (suffix === 'sha-'+revision) continue
        throw Error('refusing to replace '+target)
      }
      pending.push({target,source:name+'@'+digest,digest})
    }
  }
  for (const {target,source,digest} of pending) {
    docker('buildx','imagetools','create','--tag',target,source)
    assert.equal(inspect(target).digest,digest)
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  assert.equal(process.env.GITHUB_EVENT_NAME,'push')
  version(tag)
  const [action,arch] = process.argv.slice(2)
  if (action === 'push') push(arch)
  else if (action === 'index') assemble()
  else if (action === 'verify') verify(arch)
  else throw Error('unknown registry action')
}
