#!/usr/bin/env bash
# 演示用：全新临时 SQLite，首位管理员密码随机生成，仅在本容器日志中输出一次。
set -euo pipefail
cd /app
root=$(mktemp -d /tmp/starter-demo.XXXXXX)
export STARTER_DATABASE_DSN="$root/starter.sqlite"
export STARTER_LISTEN="127.0.0.1:${STARTER_BACKEND_PORT:-18891}"
export STARTER_PUBLIC_BASE_URL="http://127.0.0.1:${STARTER_WEB_PORT:-28187}/api"
starterctl install -driver sqlite
STARTER_INIT_PASSWORD="$(head -c 24 /dev/urandom | base64 | tr -d '/+=' | head -c 20)"
export STARTER_INIT_PASSWORD
starterctl init -driver sqlite -username firstuser -display-name '首位平台管理员' -password-env STARTER_INIT_PASSWORD
echo "DEMO LOGIN: username=firstuser password=$STARTER_INIT_PASSWORD (首次登录需改密)"
unset STARTER_INIT_PASSWORD
starterdev &
cd web
export VITE_BASE_API=/api VITE_BASE_PATH=http://127.0.0.1 VITE_SERVER_PORT="${STARTER_BACKEND_PORT:-18891}" VITE_CLI_PORT="${STARTER_WEB_PORT:-28187}"
exec corepack pnpm exec vite --config ../.loopool/preview/vite.config.mjs --host 0.0.0.0 --strictPort
