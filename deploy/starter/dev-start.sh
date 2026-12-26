#!/usr/bin/env bash
set -euo pipefail
umask 077
case "$(uname -sm)/$(node -p process.arch)/$(dpkg --print-architecture)" in
  'Linux aarch64/arm64/arm64'|'Linux x86_64/x64/amd64') ;;
  *) echo 'Native Linux runtime required' >&2; exit 1 ;;
esac
export STARTER_DATABASE_DSN="$(mktemp -d /tmp/starter-dev.XXXXXXXX)/starter.sqlite"
export GIN_MODE=release
export STARTER_LISTEN=127.0.0.1:18891
export STARTER_PUBLIC_BASE_URL="http://127.0.0.1:${VITE_CLI_PORT:?}/api"
IFS= read -r password
starterctl install -driver sqlite
STARTER_INIT_PASSWORD="$password" starterctl init -driver sqlite -username firstuser -display-name '首位平台管理员' -password-env STARTER_INIT_PASSWORD
unset password

starterdev &
api=$!
VITE_BASE_API=/api VITE_FILE_API=/api VITE_BASE_PATH=http://127.0.0.1 VITE_SERVER_PORT=18891 VITE_POSITION=close \
  corepack pnpm exec vite --host 0.0.0.0 --strictPort &
web=$!
stop_children() {
  kill -TERM "$api" "$web" 2>/dev/null || true
  wait "$api" "$web" 2>/dev/null || true
}
trap stop_children EXIT
trap 'exit 0' INT TERM
wait -n "$api" "$web"
