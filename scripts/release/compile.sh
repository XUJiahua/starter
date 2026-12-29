#!/usr/bin/env bash
# GoReleaser before hook. Both executions use new directories and the same clean checkout.
set -euo pipefail
cd "$RELEASE_ROOT"
out=${STARTER_RELEASE_DIR:?}
head=$(git rev-parse HEAD)
[[ "$head" == "$RELEASE_SHA" ]]
(cd web && corepack pnpm install --frozen-lockfile)
(cd server && go mod download && go mod verify)
for dir in "$out" "$out/../replay"; do
  STARTER_RELEASE_DIR="$dir" bash scripts/build-starter-release.sh --production
  node scripts/verify-artifact.mjs --production --source "$head" "$(realpath "$dir")/manifest.json"
done
diff -qr "$out" "$out/../replay"
