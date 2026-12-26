// Synthetic ELF headers for inventory tests only. No payload here is executable.
export const arch = process.arch === 'arm64' ? 'arm64' : 'amd64'
export const foreign = arch === 'arm64' ? 'amd64' : 'arm64'
export const platform = {target:'linux/'+arch,toolchain:{go:'go version go1.27.2 linux/'+arch}}

export function fixtureBytes(name, payload, cpu = arch) {
 if (!['starterd','starterctl','starteredge','tunnel-fixture','tunnel-issues'].includes(name)) return payload
 const header = Buffer.alloc(64)
 header.set([0x7f,0x45,0x4c,0x46,2,1,1])
 header.writeUInt16LE(2,16)
 header.writeUInt16LE(cpu==='arm64'?183:62,18)
 return Buffer.concat([header,Buffer.from(payload)])
}
