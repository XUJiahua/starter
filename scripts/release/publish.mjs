import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { appendFileSync, copyFileSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { architectures, checksum, names, sha256, verifyBundle } from './bundle.mjs'
import { mergedPulls, notes } from './changelog.mjs'
import { aliases, api, checkRef, history, releases } from './policy.mjs'
import { loadIndexes, promote } from './registry.mjs'

const { GITHUB_REPOSITORY:repo, GITHUB_REF_NAME:tag, GITHUB_SHA:revision } = process.env
const assets = 'starter-dist/assets'
const sums = 'starter-dist/publish/checksums.txt'
const changelog = join(assets,'CHANGELOG.md')

function prepare(manifest, versions) {
  mkdirSync(assets,{recursive:true})
  const expected = ['CHANGELOG.md','release-manifest.json']
  for (const [i,arch] of architectures.entries()) {
    const record = verifyBundle('starter-dist/input',tag,arch,revision)
    assert.deepEqual(record,manifest.artifacts[i])
    for (const file of names(tag,arch)) {
      copyFileSync(join('starter-dist/input',file),join(assets,file))
      expected.push(file)
    }
  }
  copyFileSync('starter-dist/release-manifest.json',join(assets,'release-manifest.json'))
  const body = notes(manifest,versions,repo,mergedPulls(manifest,versions))
  writeFileSync(changelog,body,{flag:'wx'})
  assert.deepEqual(readdirSync(assets).sort(),expected.sort())
  return body
}

export function checkRelease(release, current, body, checksums) {
  assert.equal(release.tag_name,current.tag)
  assert.equal(release.name,'Starter '+current.tag)
  assert.equal(release.prerelease,Boolean(current.kind))
  // The notes include this release run's URL and the exact source SHA.
  assert.equal(release.body.replaceAll('\r\n','\n').trim(),body.trim(),'release belongs to another run or was edited')
  const missing = new Set(Object.keys(checksums))
  for (const item of release.assets) {
    assert(missing.delete(item.name),'unexpected or duplicate release asset')
    assert.equal(item.state,'uploaded')
    assert.equal(item.digest,'sha256:'+checksums[item.name],'refusing to overwrite '+item.name)
  }
  assert(release.draft || !missing.size,'incomplete published release')
  return [...missing]
}

function findRelease(rows) {
  const matches = rows.filter(r => r.tag_name === tag)
  assert(matches.length <= 1,'ambiguous release')
  return matches[0]
}

function draft(current, body, existing, files, expected) {
  // Never ask GoReleaser to replace a draft or published asset. A resumed job
  // calculates the same checksums locally and fills only missing draft files.
  execFileSync('goreleaser',['release','--config','.goreleaser.publish.yaml','--release-notes',changelog,
    ...(existing ? ['--snapshot'] : [])],{stdio:'inherit',env:{...process.env,GORELEASER_CURRENT_TAG:tag}})
  assert.equal(readFileSync(sums,'utf8'),expected,'incomplete GoReleaser checksums')
  files['checksums.txt'] = sums
  const checksums = Object.fromEntries(Object.entries(files).map(([file,path]) => [file,checksum(path)]))
  let release = findRelease(releases())
  assert(release && (existing ? existing.id === release.id : release.draft),'expected the staged release')
  const missing = checkRelease(release,current,body,checksums)
  if (missing.length) {
    assert(existing && release.draft,'unexpected missing uploads')
    execFileSync('gh',['release','upload',tag,'--repo',repo,...missing.map(name => files[name])],{stdio:'inherit'})
    release = api('releases/'+release.id)
    assert.deepEqual(checkRelease(release,current,body,checksums),[])
  }
  for (const item of release.assets) {
    const bytes = execFileSync('gh',['api','repos/'+repo+'/releases/assets/'+item.id,
      '-H','Accept: application/octet-stream'],{maxBuffer:256*1024*1024})
    assert.equal(sha256(bytes),checksums[item.name],'download differs: '+item.name)
  }
  return {release,checksums}
}

export function checksumList(files) {
  return Object.keys(files).sort().map(file => checksum(files[file])+'  '+file+'\n').join('')
}

export function requireSignedChecksum(expected, signed) {
  assert.equal(sha256(expected),signed,'release inputs changed since signing')
}

function publish() {
  const current = checkRef()
  const manifest = loadIndexes()
  const rows = releases()
  const body = prepare(manifest,history(rows))
  const files = Object.fromEntries(readdirSync(assets).map(file => [file,join(assets,file)]))
  const expected = checksumList(files)
  if (process.argv[2]==='prepare') {
    writeFileSync('starter-dist/checksums.txt',expected,{flag:'wx'})
    const outputs=['checksum='+sha256(expected)]
    for(const {name,digest} of manifest.images) {
      const key=name===manifest.images[0].name?'starter':'starteredge'
      outputs.push(key+'='+name,key+'_digest='+digest)
    }
    appendFileSync(process.env.GITHUB_OUTPUT,outputs.join('\n')+'\n')
    return
  }
  requireSignedChecksum(expected,process.env.SIGNED_CHECKSUM)
  const {release,checksums} = draft(current,body,findRelease(rows),files,expected)
  checkRef()
  const staged = api('releases/'+release.id)
  assert.deepEqual(checkRelease(staged,current,body,checksums),[])
  const moving = aliases(current,history(releases()))
  promote(manifest.images,[tag,'sha-'+revision],true)
  if (staged.draft) {
    api('releases/'+release.id,'--method','PATCH','-F','draft=false','-F','prerelease='+Boolean(current.kind),
      '-f','make_latest='+moving.includes('latest'))
  }
  const published = api('releases/tags/'+tag)
  assert.equal(published.id,release.id)
  assert.equal(published.draft,false)
  assert.deepEqual(checkRelease(published,current,body,checksums),[])
  promote(manifest.images,moving,false)
  appendFileSync(process.env.GITHUB_OUTPUT,'checksum='+checksums['checksums.txt']+'\n')
  appendFileSync(process.env.GITHUB_STEP_SUMMARY,
    `## [Starter ${tag}](${published.html_url})\n\n${revision} · ${published.assets.length} verified assets\n\n` +
    manifest.images.map(({name,digest}) => '- `' + name + '@' + digest + '`').join('\n')+'\n')
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) publish()
