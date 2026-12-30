import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { lstatSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { version } from './policy.mjs'

export const architectures = ['amd64','arm64']
export const images = ['starter','starteredge']
export const sha256 = bytes => createHash('sha256').update(bytes).digest('hex')
export const read = file => JSON.parse(readFileSync(file,'utf8'))
export const write = (file,data) => writeFileSync(file,JSON.stringify(data,null,2)+'\n',{flag:'wx'})
export function checksum(file) {
  assert(lstatSync(file).isFile(), 'expected ordinary distribution file')
  return sha256(readFileSync(file))
}

export function names(tag,arch) {
  assert(architectures.includes(arch))
  const stem = 'starter_' + version(tag).tag.slice(1) + '_linux_' + arch
  return [stem+'.tar.gz',stem+'_images.tar.gz',stem+'.spdx.json',...images.map(i=>stem+'_'+i+'.spdx.json')]
}

export function checkSBOM(document) {
  assert.match(document.spdxVersion,/^SPDX-2\.[23]$/)
  assert(document.packages.some(p=>p.externalRefs?.some(ref=>ref.referenceType==='purl'
    && ref.referenceLocator.startsWith('pkg:golang/'))),'missing packaged Go dependencies')
}

export function verifyBundle(dir,tag,arch,revision) {
  const record = read(join(dir,arch+'.json'))
  assert.equal(record.revision,revision)
  assert.equal(record.tag,tag)
  assert.equal(record.target,'linux/'+arch)
  assert.match(record.buildId,/^[a-f0-9-]{36}$/)
  for (const digest of [record.sourceHash,record.manifestSHA256]) assert.match(digest,/^[a-f0-9]{64}$/)
  assert.deepEqual(Object.keys(record.files),names(tag,arch))
  for (const file of names(tag,arch)) {
    assert.equal(checksum(join(dir,file)),record.files[file])
    if(file.endsWith('.spdx.json'))checkSBOM(read(join(dir,file)))
  }
  return record
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [dir,localTag] = process.argv.slice(2)
  const {RELEASE_SHA:revision,RELEASE_ARCH:arch,RELEASE_VERSION:v} = process.env
  const tag = 'v'+v
  const manifest = join(dir,'package','manifest.json')
  const {target,buildId,sourceHash} = read(manifest)
  const files = Object.fromEntries(names(tag,arch).map(file => [file,checksum(join(dir,'dist',file))]))
  const imageIDs = Object.fromEntries(images.map(image => [image,execFileSync('docker',
    ['image','inspect',image+':'+localTag,'--format','{{.Id}}'],{encoding:'utf8'}).trim()]))
  write(join(dir,'dist',arch+'.json'),{tag,revision,target,buildId,sourceHash,
    manifestSHA256:checksum(manifest),files,imageIDs})
  verifyBundle(join(dir,'dist'),tag,arch,revision)
}
