// Every value below is copied into a shell on the Agent host.
export function validAgentId(id) {
  return typeof id === 'string' && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(id) && id !== '00000000-0000-0000-0000-000000000000'
}

export function installAgentCommands(id, preparation) {
  const arch = preparation?.build?.goarch, sha = preparation?.artifact?.sha256
  if (!validAgentId(id) || preparation?.build?.goos !== 'linux' || !['amd64', 'arm64'].includes(arch) ||
      typeof sha !== 'string' || !/^[a-f0-9]{64}$/.test(sha)) return ''
  const machine = arch === 'arm64' ? 'aarch64' : 'x86_64'
  return `# 在受信的私有目录执行，先核对配置中的全部 ACL
(
  set -eu
  test "$(uname -sm)" = "Linux ${machine}"
  test "$(dpkg --print-architecture)" = "${arch}"
  printf '%s  %s\\n' '${sha}' './starteredge' | sha256sum --check -
  chmod 0755 ./starteredge
  sudo ./starteredge service-install -instance ${id} -version 0 -config "$(pwd)/starteredge-config-${id}.json" -binary-sha256 ${sha} -approve-local-acl
  sudo ./starteredge service-status -instance ${id}
)`
}
