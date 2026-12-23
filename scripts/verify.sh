#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Optional --part core|e2e|generated runs one independent slice so CI can run the
# slices in parallel. No argument runs every stage in order (local acceptance).
verify_part=all
if [[ $# -gt 0 ]]; then
  [[ $# -eq 2 && $1 == --part && $2 =~ ^(core|e2e|generated)$ ]] || { echo 'usage: verify.sh [--part core|e2e|generated]' >&2; exit 2; }
  verify_part=$2
fi
stage_part() {
  case $1 in
    environment|frontend-install) echo shared ;;
    browser-check|build|tunnel-components|e2e-dev-suites) echo e2e ;;
    generated) echo generated ;;
    *) echo core ;;
  esac
}
setup_script="$PWD/scripts/preview-setup.mjs"
# Absence of a disposable PG DSN is not PostgreSQL acceptance evidence.
if [[ -z "${STARTER_TEST_POSTGRES_DSN:-}" ]]; then
  printf '%s\n' '{"format":"starter-check/v1","status":"NOT RUN","database":"PostgreSQL","reason":"STARTER_TEST_POSTGRES_DSN unset","checks":["compound authorization snapshot/barrier","concurrent last-owner protection","runtime-role grants/readiness"],"next":"Run the PostgreSQL job and verify-snapshot-mutant.py with a disposable DSN"}' >&2
fi
# EXIT observes the original status; commands remain under errexit (no if/|| wrapper).
active_stage=''
stage_end() {
  local status=$1
  if [[ -n "$active_stage" ]]; then
    local ended=$EPOCHREALTIME
    awk -v stage="$active_stage" -v category="$active_category" -v start="$stage_started" -v end="$ended" -v code="$status" \
      'BEGIN { printf "{\"format\":\"starter-stage/v1\",\"event\":\"end\",\"stage\":\"%s\",\"category\":\"%s\",\"startedAtEpoch\":%s,\"endedAtEpoch\":%s,\"durationMs\":%.3f,\"status\":\"%s\",\"exitCode\":%d}\n",stage,category,start,end,(end-start)*1000,code==0?"passed":"failed",code }' >&2
    active_stage=''
  fi
}
trap 'stage_end "$?"' EXIT
stage() {
  local part
  part=$(stage_part "$1")
  if [[ $verify_part != all && $part != shared && $part != "$verify_part" ]]; then return 0; fi
  if [[ $verify_part == generated && $1 == frontend-install ]]; then return 0; fi
  active_stage=$1 active_category=$2 stage_started=$EPOCHREALTIME
  shift 2
  printf '{"format":"starter-stage/v1","event":"start","stage":"%s","category":"%s","startedAtEpoch":%s}\n' "$active_stage" "$active_category" "$stage_started" >&2
  if [[ "${STARTER_PREVIEW_BUILD_MODE:-}" == disk ]]; then node "$setup_script" --budget-only >/dev/null; fi
  "$@"
  if [[ "${STARTER_PREVIEW_BUILD_MODE:-}" == disk ]]; then node "$setup_script" --budget-only >/dev/null; fi
  stage_end 0
}
stage environment preparation node "$setup_script" --suite app,frontend-integration,presentation,product-experience,roles,workorders,admin-boundary,members,attachments,provisioning,customers
stage backend-format test bash scripts/verify-backend.sh --format-only
stage ci-wiring-tests test node --test scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs
stage verification-tests test node --test scripts/local-verification.test.mjs
stage preview-tests test node --test scripts/preview.test.mjs scripts/tunnel-images.test.mjs scripts/tunnel-auth-contract.test.mjs scripts/tunnel-lifecycle.test.mjs
stage tunnel-http-demo test node --test scripts/tunnel-http-demo.test.mjs scripts/tunnel-http-demo-shared.test.mjs
stage module-install test python3 scripts/module-install.test.py
stage release-licenses test python3 -m unittest discover -s scripts/tests -p test_release_licenses.py
(
  trap 'stage_end "$?"' EXIT
  cd web
  stage frontend-install preparation corepack pnpm install --frozen-lockfile
  stage test-state test corepack pnpm run test:state
  stage lint-starter test corepack pnpm run lint:starter
  stage browser-check preparation corepack pnpm exec node --input-type=module -e 'import {chromium} from "@playwright/test"; const browser=await chromium.launch(); await browser.close()'
  stage backend test bash ../scripts/verify-backend.sh
  stage build preparation corepack pnpm run build
  stage tunnel-components test node --test --test-concurrency=1 scripts/test-tunnel-material.mjs scripts/test-quality-navigation.mjs scripts/test-native-browser-temp.mjs scripts/native-browser-process.test.mjs scripts/test-tunnel-focus.mjs scripts/test-tunnel-login.mjs scripts/test-shared-native-redirect.mjs
  stage e2e-dev-suites test corepack pnpm run test:e2e --suite app,frontend-integration,presentation,product-experience,roles,workorders,admin-boundary,members,attachments,provisioning,customers
)
stage generated test bash scripts/verify-generated.sh
