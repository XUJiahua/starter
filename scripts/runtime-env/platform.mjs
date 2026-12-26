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

export function requireNativeLinux() {
 if (process.platform !== 'linux' || machine() !== native.machine ||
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
 // ET_EXEC, ELF64, little endian, current ELF version and exact e_machine.
 if (bytes.length < 64 || bytes.readUInt32BE(0) !== 0x7f454c46 ||
     bytes[4] !== 2 || bytes[5] !== 1 || bytes[6] !== 1 ||
     bytes.readUInt16LE(16) !== 2 || bytes.readUInt16LE(18) !== native.elf) {
  throw Error('release executable requires native '+linuxTarget+': '+name)
 }
}
