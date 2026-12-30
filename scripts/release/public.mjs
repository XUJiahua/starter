// The GitHub website and an empty Docker config exercise the anonymous consumer path.
// Never obtain the trusted checksum digest from the same anonymous download.
import assert from 'node:assert/strict'
import {execFileSync} from 'node:child_process'
import {mkdtempSync,readFileSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {pathToFileURL} from 'node:url'
import {architectures,checksum,names,read} from './bundle.mjs'
import {version} from './policy.mjs'
import {checkIndex,inspect} from './registry.mjs'

export function parseChecksums(text,expected) {
  const lines=text.trimEnd().split('\n')
  assert.equal(lines.length,expected.length)
  const files=new Map()
  for (const line of lines) {
    const match=/^([a-f0-9]{64})  ([A-Za-z0-9][A-Za-z0-9._-]*)$/.exec(line)
    assert(match && expected.includes(match[2]) && !files.has(match[2]),'unexpected download inventory')
    files.set(match[2],match[1])
  }
  return files
}

function download(dir,url,name,sha) {
  const file=join(dir,name)
  execFileSync('curl',['-q','--proto','=https','--proto-redir','=https','-fsSL','--retry','2',
    '--max-time','240','--output',file,url+'/'+name],{stdio:'inherit'})
  assert.equal(checksum(file),sha,'public asset mismatch: '+name)
}

function verify(dir,arch) {
  const {GITHUB_REPOSITORY:repo,GITHUB_SHA:revision,GITHUB_REF_NAME:tag,CHECKSUM_SHA256:pin}=process.env
  version(tag)
  assert(architectures.includes(arch))
  assert.match(pin,/^[a-f0-9]{64}$/)
  const base='https://github.com/'+repo+'/releases/download/'+tag
  download(dir,base,'checksums.txt',pin)
  const expected=['CHANGELOG.md','release-manifest.json',...architectures.flatMap(a=>names(tag,a))]
  const files=parseChecksums(readFileSync(join(dir,'checksums.txt'),'utf8'),expected)
  for (const name of ['CHANGELOG.md','release-manifest.json',...names(tag,arch)]) {
    download(dir,base,name,files.get(name))
  }
  const manifest=read(join(dir,'release-manifest.json'))
  assert.equal(manifest.revision,revision)
  assert.equal(manifest.tag,tag)
  assert.deepEqual(manifest.images.map(i=>i.name),['','edge'].map(s=>'ghcr.io/'+repo.toLowerCase()+s))
  for (const {name,digest,children} of manifest.images) {
    const ref=name+':'+tag
    const index=inspect(ref)
    assert.equal(index.digest,digest)
    checkIndex(index.manifest,children)
    const target='linux/'+arch
    execFileSync('docker',['pull','--platform',target,name+'@'+digest],{stdio:'inherit'})
    console.log('Verified anonymous pull',target,ref,digest)
  }
}

if (process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href) {
  const dir=mkdtempSync(join(tmpdir(),'starter-public-'))
  process.env.DOCKER_CONFIG=dir
  try {verify(dir,process.argv[2])}
  finally {rmSync(dir,{recursive:true,force:true})}
}
