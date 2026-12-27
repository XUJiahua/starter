// Tiny offline test programs carry real build information. They are never
// launched or used as release evidence. Compile each command once per worker.
import {execFileSync} from 'node:child_process'
import {mkdtempSync,writeFileSync,readFileSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'

export const arch = process.arch === 'arm64' ? 'arm64' : 'amd64'
export const foreign = arch === 'arm64' ? 'amd64' : 'arm64'
// These bytes model the declared Linux package even on a non-Linux test host.
const env = {...process.env,GOOS:'linux',GOARCH:arch,CGO_ENABLED:'0',GOTOOLCHAIN:'local',GOPROXY:'off',GOSUMDB:'off',GOWORK:'off',GOFLAGS:''}
let version
export const platform = {target:'linux/'+arch,get toolchain(){
 version ??= execFileSync('go',['env','GOVERSION'],{env,encoding:'utf8'}).trim()
 return {go:'go version '+version+' linux/'+arch}
}}
const binaries = new Map()
export function fixtureBytes(name, payload, cpu = arch) {
 if (!['starterd','starterctl','starteredge','tunnel-fixture','tunnel-issues'].includes(name)) return payload
 if (!binaries.has(name)) {
  const cwd=mkdtempSync(join(tmpdir(),'starter-program-'))
  try {
   const server='github.com/XUJiahua/starter/server'
   const module=name==='tunnel-issues'?'example.org/tunnel-issues':server+(name==='tunnel-fixture'?'/internal/starter/e2e/tunnel':'/cmd/'+name)
   writeFileSync(join(cwd,'go.mod'),'module '+module+'\n\ngo 1.27.2\n')
   writeFileSync(join(cwd,'main.go'),'package main\nfunc main(){}\n')
   execFileSync('go',['build','-mod=readonly','-trimpath','-buildvcs=false','-ldflags=-s -w -buildid=','-o','fixture','.'],{cwd,env})
   binaries.set(name,readFileSync(join(cwd,'fixture')))
  } finally { rmSync(cwd,{recursive:true,force:true}) }
 }
 const bytes=Buffer.concat([binaries.get(name),Buffer.from(payload)])
 if (cpu!==arch) bytes.writeUInt16LE(cpu==='arm64'?183:62,18)
 return bytes
}
