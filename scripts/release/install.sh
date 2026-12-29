#!/usr/bin/env bash
# Install only into a new task-owned directory. Digests of upstream v2.20.7 archives.
set -euo pipefail
case "$(uname -sm)" in
  'Linux x86_64') arch=x86_64; digest=64e922d54505a8ac65e01b8d494833092c28310c49f4601a41a9d5bc7cda8553 ;;
  'Linux aarch64') arch=arm64; digest=afd3adc9721a82a754d79bb0f5e9c985dd763e76b08fa055fcca4e3630585672 ;;
  *) echo 'requires native Linux AMD64 or ARM64' >&2; exit 1 ;;
esac
dest=${1:?supply a new installation directory}
mkdir -m 700 "$dest"
curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location --retry 2 \
  "https://github.com/goreleaser/goreleaser/releases/download/v2.20.7/goreleaser_Linux_$arch.tar.gz" -o "$dest/release.tgz"
echo "$digest  $dest/release.tgz" | sha256sum -c -
tar -xzf "$dest/release.tgz" -C "$dest" goreleaser
if [[ -n "${GITHUB_PATH:-}" ]]; then realpath "$dest" >> "$GITHUB_PATH"; fi
