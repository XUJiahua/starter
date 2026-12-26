#!/usr/bin/env bash
# Disposable native Linux development on Docker Desktop or local Docker Engine.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
fail() { echo "$*" >&2; exit 1; }
[[ $# == 0 || ( $# == 1 && $1 == --check ) ]] || fail 'usage: bash scripts/dev-linux.sh [--check]'
port=${STARTER_WEB_PORT:-28187}
[[ $port =~ ^[1-9][0-9]{3,4}$ ]] && ((port >= 1025 && port <= 65535 && port != 18891)) || fail 'Invalid STARTER_WEB_PORT'
case "$(uname -sm)" in
  'Darwin arm64'|'Linux aarch64')
    target=linux/arm64
    go_digest=sha256:2bcff0c6ad6e8c5353e8c0d5c7f17bfcc87d667d0169615e34db1acc0db985b9
    node_digest=sha256:e4f49ad0dd127a272ed5999706cfe7ce502759c27bae6eb4d9e18e748368ea21 ;;
  'Darwin x86_64'|'Linux x86_64')
    [[ $(uname -s) != Darwin || $(sysctl -in sysctl.proc_translated) != 1 ]] || fail 'Use a native Apple Silicon shell'
    target=linux/amd64
    go_digest=sha256:55395706e9703db746cc507abfc4eb2aea75918f8a8024e4848e2cb81004f5ad
    node_digest=sha256:6d0f2491e51b4048eed896495be5b492622e469ccfd8f232ca01304ad639c40c ;;
  *) fail 'A native ARM64 or AMD64 host is required' ;;
esac
[[ ${DOCKER_HOST:-unix://} == unix://* && $(docker context inspect --format '{{.Endpoints.docker.Host}}') == unix://* ]] || fail 'Local Docker socket required'
[[ ${DOCKER_DEFAULT_PLATFORM:-$target} == "$target" && $(docker version --format '{{.Server.Os}}/{{.Server.Arch}}') == "$target" ]] || fail "Docker must run native $target"
[[ $PWD != *,* && -d web/src && ! -L web/src ]] || fail 'Ordinary web/src and a project path without commas required'

state=$(mktemp -d "${TMPDIR:-/tmp}/starter-linux.XXXXXXXX")
owner="starter-dev-${state##*.}"
network=
cleanup() {
  local result=$? cid found
  trap - EXIT INT TERM
  if [[ -s $state/container ]]; then
    cid=$(cat "$state/container")
    if [[ ! $cid =~ ^[0-9a-f]{64}$ ]] || ! found=$(docker ps -aq --no-trunc --filter "id=$cid" --filter "label=starter.dev=$owner"); then
      echo 'Development container identity check failed' >&2
      result=1
    elif [[ $found == "$cid" ]]; then
      docker stop --time 10 "$cid" >/dev/null || result=1
    fi
  fi
  if [[ $network =~ ^[0-9a-f]{64}$ ]]; then
    docker network rm "$network" >/dev/null || result=1
  fi
  rm -f "$state"/{image,container}
  rmdir "$state"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
echo "Building native $target development environment"
docker build --platform "$target" --build-arg "GO_DIGEST=$go_digest" --build-arg "NODE_DIGEST=$node_digest" \
  --iidfile "$state/image" --file deploy/starter/Dockerfile.dev . </dev/null
image=$(cat "$state/image")
[[ $(docker image inspect "$image" --format '{{.Os}}/{{.Architecture}}') == "$target" ]] || fail 'Unexpected development image architecture'
if [[ ${1:-} == --check ]]; then
  password=$(openssl rand -hex 24)
else
  IFS= read -r -s -p 'Temporary firstuser password (12..72 UTF-8 bytes): ' password
  echo
fi
network=$(docker network create --label "starter.dev=$owner" "$owner")
[[ $network =~ ^[0-9a-f]{64}$ ]] || fail 'Missing private network identity'
docker run --rm --init --interactive --cidfile "$state/container" --platform "$target" \
  --network "$network" --label "starter.dev=$owner" --cap-drop=ALL --security-opt no-new-privileges \
  --tmpfs /tmp:rw,nosuid,nodev,noexec,mode=1777,size=512m \
  --mount "type=bind,source=$PWD/web/src,target=/app/web/src,readonly" \
  --env "VITE_CLI_PORT=$port" --publish "127.0.0.1:$port:$port" "$image" <<<"$password" &
container=$!
url="http://127.0.0.1:$port"
if [[ ${1:-} == --check ]]; then
  for ((attempt=0;attempt<60;attempt++)); do
    kill -0 "$container" 2>/dev/null || fail 'Development container exited before readiness'
    if curl -fs --noproxy '*' --max-time 2 "$url/" | grep -q '/@vite/client'; then break; fi
    sleep 1
  done
  ((attempt<60)) || fail 'Vite did not become ready'
  printf '{"username":"firstuser","password":"%s"}' "$password" | \
    curl --noproxy '*' --max-time 10 -fsS -H 'Content-Type: application/json' --data-binary @- "$url/api/base/login" | \
    grep -q '"nextAction":"changePassword"' || fail 'First login failed'
  echo "$target development environment passed"
else
  unset password
  echo "Starter development at $url/ (firstuser). Press Ctrl+C to stop and discard the SQLite database."
  wait "$container"
fi
