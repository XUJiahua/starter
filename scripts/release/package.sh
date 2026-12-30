#!/usr/bin/env bash
# No write credentials. GoReleaser snapshot mode loads the two images into native Docker.
set -euo pipefail
cd "$(dirname "$0")/../.."
umask 022
export RELEASE_ROOT="$PWD" RELEASE_REPO="${GITHUB_REPOSITORY:-XUJiahua/starter}"
RELEASE_SHA=$(git rev-parse HEAD)
RELEASE_ARCH=$(node --input-type=module -e '
  import {requireNativeDocker,native} from "./scripts/runtime-env/platform.mjs"
  import {run} from "./scripts/runtime-env/core.mjs"
  await requireNativeDocker(run)
  console.log(native.arch)')
export RELEASE_SHA RELEASE_ARCH
export RELEASE_VERSION="${1:-0.0.0-rc.0}"
node --input-type=module -e 'import {version} from "./scripts/release/policy.mjs"; version("v"+process.env.RELEASE_VERSION)'
[[ -z "$(git status --porcelain)" ]] || { echo 'clean release checkout required' >&2; exit 1; }
[[ ! -L starter-dist ]]
mkdir -p starter-dist
attempt=$(mktemp -d "$PWD/starter-dist/run.XXXXXXXX")
export STARTER_RELEASE_DIR="$attempt/package"
mkdir "$STARTER_RELEASE_DIR"
export RELEASE_LOCAL_TAG="snapshot-${attempt##*.}"
if [[ "${GITHUB_ACTIONS:-}" == true ]]; then export RELEASE_LOCAL_TAG="v$RELEASE_VERSION"; fi
(
  cd "$STARTER_RELEASE_DIR"
  goreleaser release --snapshot -f "$RELEASE_ROOT/.goreleaser.yaml"
)
name="starter_${RELEASE_VERSION}_linux_${RELEASE_ARCH}"
tag="$RELEASE_LOCAL_TAG-$RELEASE_ARCH"
mkdir "$attempt/checked"
(cd "$attempt/dist" && sha256sum -c checksums.txt)
tar -xzf "$attempt/dist/$name.tar.gz" -C "$attempt/checked"
node scripts/verify-artifact.mjs --production --source "$RELEASE_SHA" "$attempt/checked/$name/manifest.json"
diff -qr "$attempt/checked/$name" "$STARTER_RELEASE_DIR"
docker image save "starter:$tag" "starteredge:$tag" | gzip -n -1 > "$attempt/dist/${name}_images.tar.gz"
export SYFT_CHECK_FOR_APP_UPDATE=false SYFT_GOLANG_SEARCH_REMOTE_LICENSES=false
syft scan "dir:$attempt/checked/$name" --source-name "$name" --source-version "$RELEASE_VERSION" -o "spdx-json=$attempt/dist/$name.spdx.json"
for image in starter starteredge; do
  syft scan "docker:$image:$tag" --source-name "$image" --source-version "$RELEASE_VERSION" -o "spdx-json=$attempt/dist/${name}_${image}.spdx.json"
done
node scripts/release/bundle.mjs "$attempt" "$tag"
(cd "$attempt/dist" && sha256sum "$name.tar.gz" "${name}_images.tar.gz" *.spdx.json > checksums.txt)
if [[ "${2:-}" == --smoke ]]; then
  STARTER_TEST_DISTRIBUTION="$attempt/checked/$name" node --test --test-name-pattern="production inventory" scripts/release.test.mjs
  python3 scripts/release/smoke.py "$attempt/checked/$name" "$RELEASE_VERSION" "starter:$tag" "starteredge:$tag"
fi
echo "Native package and images in $attempt/dist (local tag $tag)"
if [[ -n "${GITHUB_OUTPUT:-}" ]]; then echo "attempt=$attempt" >> "$GITHUB_OUTPUT"; fi
