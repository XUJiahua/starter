#!/usr/bin/env bash
set -euo pipefail
# Bind every relative cd, including subprocesses, to the invoked checkout.
unset CDPATH
cd "$(dirname "$0")/.."
# Optional --part core|e2e|generated runs one independent slice so CI can run the
# slices in parallel. No argument runs every stage in order (local acceptance).
verify_part=all mode=full profile=full checks=- suites=-
if [[ $# -eq 1 && $1 == --plan ]]; then
  exec node scripts/local-verification.mjs --plan
elif [[ $# -eq 1 && $1 =~ ^--(quick|local)$ ]] || [[ $# -eq 3 && $1 == --local && $2 == --candidate ]]; then
  mode=${1#--}
  export GIT_NO_REPLACE_OBJECTS=1
  selection=$(node scripts/local-verification.mjs "$@")
  read -r head base profile suites checks <<< "$selection"
  [[ $head =~ ^[a-f0-9]{40}$ && $base =~ ^([a-f0-9]{40}|null)$ && $profile =~ ^(full|docs|pages|web|go-unit)$ && -n $checks ]] || exit 2
elif [[ $# -eq 2 && $1 == --part && $2 =~ ^(core|e2e|generated)$ ]]; then
  verify_part=$2
elif [[ $# -ne 0 ]]; then
  echo 'usage: verify.sh [--plan | --quick | --local [--candidate FULL_HEAD_SHA] | --part core|e2e|generated]' >&2
  exit 2
fi
stage_budget=${STARTER_STAGE_BUDGET_SECONDS:-900}
[[ $stage_budget =~ ^[1-9][0-9]{0,4}$ ]] || { echo 'expected a positive stage budget in seconds (1-99999)' >&2; exit 2; }
stage_part() {
  case $1 in
    environment|frontend-install) echo shared ;;
    browser-check|build|tunnel-components|e2e-dev-suites) echo e2e ;;
    generated) echo generated ;;
    *) echo core ;;
  esac
}
# Keep the default and CI slices independent of Git history and local planning.
selected() {
  if [[ $mode == quick ]]; then
    local check
    case $1 in
      local-diff|quick-transport|quick-tunnel) return 0 ;;
      ci-wiring-tests) check=wiring ;;
      verification-tests) check=verification ;;
      preview-tests) check=preview ;;
      backend-format) check=go ;;
      unit-vet|unit-race) check=unit ;;
      frontend-install|test-state|lint-starter) check=web ;;
      *) return 1 ;;
    esac
    [[ ,$checks, == *,"$check",* ]]
    return
  fi
  case $profile in
    full) return 0 ;;
    web|pages)
      case $1 in
        environment|frontend-install|test-state|lint-starter|browser-check|build|e2e-dev-suites|suite-evidence) return 0 ;;
        tunnel-components) [[ $profile == web ]]; return ;;
      esac ;;
    go-unit) [[ $1 == backend-format || $1 == unit-* ]]; return ;;
  esac
  return 1
}
project_root=$PWD
setup_script="$project_root/scripts/preview-setup.mjs"
# Absence of a disposable PG DSN is not PostgreSQL acceptance evidence.
if [[ -z "${STARTER_TEST_POSTGRES_DSN:-}" ]]; then
  printf '%s\n' '{"format":"starter-check/v1","status":"NOT RUN","database":"PostgreSQL","reason":"STARTER_TEST_POSTGRES_DSN unset","checks":["compound authorization snapshot/barrier","concurrent last-owner protection","runtime-role grants/readiness"],"next":"Run the PostgreSQL job and verify-snapshot-mutant.py with a disposable DSN"}' >&2
fi
# EXIT observes the original status; commands remain under errexit (no if/|| wrapper).
active_stage=''
parallel_guard=''
stage_end() {
  local status=$1
  if [[ -n "$active_stage" ]]; then
    local ended=${EPOCHREALTIME:-$(date +%s)}
    LC_ALL=C awk -v budget="$stage_budget" -v stage="$active_stage" -v category="$active_category" -v start="$stage_started" -v end="$ended" -v code="$status" \
      'BEGIN { printf "{\"format\":\"starter-stage/v1\",\"event\":\"end\",\"stage\":\"%s\",\"category\":\"%s\",\"startedAtEpoch\":%s,\"endedAtEpoch\":%s,\"durationMs\":%.3f,\"status\":\"%s\",\"exitCode\":%d,\"budgetSeconds\":%d,\"overBudget\":%s}\n",stage,category,start,end,(end-start)*1000,(code==0?"passed":"failed"),code,budget,(end-start>budget?"true":"false")
        if(end-start>budget)printf "{\"format\":\"starter-budget/v1\",\"stage\":\"%s\",\"next\":\"inspect stage timings and resource contention before another run\"}\n",stage
      }' >&2
    active_stage=''
  fi
}
trap 'stage_end "$?"' EXIT
stage() {
  selected "$1" || return 0
  local part
  part=$(stage_part "$1")
  if [[ $verify_part != all && $part != shared && $part != "$verify_part" ]]; then return 0; fi
  if [[ $verify_part == generated && $1 == frontend-install ]]; then return 0; fi
  if [[ -n $parallel_guard && ! -d $parallel_guard ]]; then return 1; fi
  active_stage=$1 active_category=$2 stage_started=${EPOCHREALTIME:-$(date +%s)}
  shift 2
  printf '{"format":"starter-stage/v1","event":"start","stage":"%s","category":"%s","startedAtEpoch":%s}\n' "$active_stage" "$active_category" "$stage_started" >&2
  if [[ "${STARTER_PREVIEW_BUILD_MODE:-}" == disk ]]; then node "$setup_script" --budget-only >/dev/null; fi
  if [[ $active_stage == frontend-install && ( -L "$project_root/web" || -L "$project_root/web/node_modules" || -L "$project_root/web/node_modules/.pnpm" || -L "$project_root/node_modules" ) ]]; then
    echo 'frontend installation requires private dependency directories, remove shared symlinks first' >&2
    return 1
  fi
  "$@"
  if [[ "${STARTER_PREVIEW_BUILD_MODE:-}" == disk ]]; then node "$setup_script" --budget-only >/dev/null; fi
  stage_end 0
}
if [[ $mode != full ]]; then
  if [[ $mode == quick ]]; then
    stage local-diff test git diff --check --no-ext-diff HEAD
    if [[ ,$checks, == *,transport,* ]]; then stage quick-transport test python3 -m unittest discover -s scripts/tests -p test_ci_fresh_package.py; fi
    if [[ ,$checks, == *,tunnel,* ]]; then
      focused=(scripts/tunnel-capacity.test.mjs scripts/tunnel-attribution.test.mjs)
      if [[ ,$checks, != *,preview,* ]]; then focused+=(scripts/tunnel-images.test.mjs); fi
      stage quick-tunnel test node --test "${focused[@]}"
    fi
  fi
  if [[ $base != null ]]; then git diff --check --no-ext-diff "$base" "$head"; fi
fi
if [[ $profile != pages ]]; then
  suites=app,frontend-integration,presentation,product-experience,roles,workorders,admin-boundary,members,attachments,provisioning,customers
fi
setup_args=()
if [[ $verify_part == all || $verify_part == e2e ]]; then setup_args=(--suite "$suites"); fi
stage environment preparation node "$setup_script" "${setup_args[@]}"
stage backend-format test bash scripts/verify-backend.sh --format-only
if [[ ( $mode == local && $profile == go-unit ) || ( $mode == quick && ,$checks, == *,unit,* ) ]]; then
  (
    trap 'stage_end "$?"' EXIT
    cd server
    packages=(./internal/starter/display ./internal/starter/listquery)
    stage unit-vet test go vet "${packages[@]}"
    stage unit-race test go test -race -count=1 -timeout=15m "${packages[@]}"
  )
fi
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
)
verify_browser_stages() (
  trap 'stage_end "$?"' EXIT
  cd web
  stage build preparation corepack pnpm run build
  stage tunnel-components test node --test --test-concurrency=1 scripts/test-tunnel-material.mjs scripts/test-quality-navigation.mjs scripts/test-native-browser-temp.mjs scripts/native-browser-process.test.mjs scripts/test-tunnel-focus.mjs scripts/test-tunnel-login.mjs scripts/test-shared-native-redirect.mjs
  local workers=()
  if [[ $parallel == 1 || $verify_part == e2e ]]; then workers=(--parallel-dev); fi
  if [[ $profile == pages ]]; then
    stage e2e-dev-suites test corepack pnpm run test:e2e --suite "$suites"
  else
    stage e2e-dev-suites test corepack pnpm run test:e2e --suite app,frontend-integration,presentation,product-experience,roles,workorders,admin-boundary,members,attachments,provisioning,customers "${workers[@]}"
  fi
)
# Only full, pinned local verification can overlap the three independent
# branches. Shared installation and component preconditions have already run.
parallel=0
if [[ $mode == local && $profile == full ]]; then
  case ${STARTER_VERIFY_PARALLEL:-auto} in
    auto) parallel=$(node -p 'Number(require("os").availableParallelism() >= 8 && process.availableMemory() >= 12 * 2**30)') ;;
    0|1) parallel=$STARTER_VERIFY_PARALLEL ;;
    *) echo 'expected STARTER_VERIFY_PARALLEL=auto, 0 or 1' >&2; exit 2 ;;
  esac
fi
if [[ $parallel == 1 ]]; then
  # Start each branch under errexit. Waiting in a conditional must not
  # suppress a failure inside a stage. Join all owners before checking HEAD.
  pids=()
  status=0
  # Isolate workers from terminal signals. Revoke permission for new stages,
  # but let active owners drain their own children and cleanup before returning.
  parallel_guard=$(mktemp -d)
  cancel_verification() {
    status=$1
    trap '' INT TERM
    rmdir "$parallel_guard"
  }
  trap 'cancel_verification 130' INT
  trap 'cancel_verification 143' TERM
  set -m
  (trap 'stage_end "$?"' EXIT; stage backend test bash scripts/verify-backend.sh) &
  pids+=("$!")
  (trap 'stage_end "$?"' EXIT; stage generated test bash scripts/verify-generated.sh) &
  pids+=("$!")
  verify_browser_stages &
  pids+=("$!")
  set +m
  for pid in "${pids[@]}"; do
    code=0
    wait "$pid" || code=$?
    if [[ $status == 130 || $status == 143 ]]; then wait "$pid" 2>/dev/null || true; fi
    if [[ $status == 0 && $code != 0 ]]; then status=$code; fi
  done
  trap - INT TERM
  if [[ -d $parallel_guard ]]; then rmdir "$parallel_guard"; fi
  parallel_guard=''
  if [[ $status != 0 ]]; then exit "$status"; fi
else
  stage backend test bash scripts/verify-backend.sh
  verify_browser_stages
  stage generated test bash scripts/verify-generated.sh
fi
if [[ $mode == local ]]; then
  if [[ $profile == pages || $profile == web || $parallel == 1 ]]; then
    stage suite-evidence test node scripts/ci-suite-evidence.mjs --source "$head" --suite "$suites"
  fi
  node scripts/local-verification.mjs --check-pin "$head" "$base" "$profile"
fi
