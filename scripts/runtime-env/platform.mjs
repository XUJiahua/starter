import {openSync,readSync,closeSync} from 'node:fs'
import {machine} from 'node:os'

// The execution platform is observed. An environment variable can constrain
// it but cannot select a different CPU or enable emulated acceptance.
const targets = Object.freeze({
 x64:   Object.freeze({arch:'amd64', machine:'x86_64', elf:62, runner:'X64'}),
 arm64: Object.freeze({arch:'arm64', machine:'aarch64', elf:183, runner:'ARM64'})
})
export const native = targets[process.arch]
if (!native) throw Error('unsupported CPU, expected amd64 or arm64')
export const linuxTarget = 'linux/' + native.arch

function matchesELF(bytes,allowPIE=false) {
 // ET_EXEC or a PIE host executable, ELF64, little endian, current version.
 return bytes.length>=64&&bytes.readUInt32BE(0)===0x7f454c46&&
  bytes[4]===2&&bytes[5]===1&&bytes[6]===1&&
  (bytes.readUInt16LE(16)===2||allowPIE&&bytes.readUInt16LE(16)===3)&&
  bytes.readUInt16LE(18)===native.elf
}

// Check what the kernel is actually running. With a binfmt interpreter,
// the process executable can belong to a different CPU from user space.
function runningNative() {
 const bytes=Buffer.alloc(64)
 const file=openSync('/proc/self/exe','r')
 try{return readSync(file,bytes,0,bytes.length,0)===bytes.length&&matchesELF(bytes,true)}
 finally{closeSync(file)}
}

export function requireNativeLinux() {
 if (process.platform !== 'linux' || machine() !== native.machine || !runningNative() ||
     (process.env.GOOS && process.env.GOOS !== 'linux') ||
     (process.env.GOARCH && process.env.GOARCH !== native.arch) ||
     (process.env.DOCKER_DEFAULT_PLATFORM && process.env.DOCKER_DEFAULT_PLATFORM !== linuxTarget) ||
     (process.env.GITHUB_ACTIONS === 'true' && process.env.RUNNER_ARCH !== native.runner)) {
  throw Error('requires native '+linuxTarget+' with matching Node, Go, Docker and runner architecture')
 }
 return native.arch
}

export async function requireNativeDocker(execute, {signal}={}) {
 requireNativeLinux()
 const timeout = AbortSignal.timeout(15000)
 const actual = await execute('docker', ['version','--format','{{.Server.Os}}/{{.Server.Arch}}'],
  {signal:signal ? AbortSignal.any([signal,timeout]) : timeout})
 if (actual.toString().trim() !== linuxTarget) throw Error('Docker must match native '+linuxTarget)
}

export function requireNativeExecutable(bytes, name) {
 if (!matchesELF(bytes)) {
  throw Error('release executable requires native '+linuxTarget+': '+name)
 }
}
