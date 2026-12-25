#!/usr/bin/env bash
# 演示用：starterd + SQLite（由环境变量选择驱动）。每次启动是全新数据库。
# 首位管理员密码来自演示面板所选项目凭证中的 STARTER_DEMO_PASSWORD，不写入仓库或日志。
set -euo pipefail
: "${STARTER_DEMO_PASSWORD:?missing STARTER_DEMO_PASSWORD: select a project credential containing it in the demo panel}"
len=$(printf %s "$STARTER_DEMO_PASSWORD" | wc -c)
if (( len < 12 || len > 72 )); then
  echo "STARTER_DEMO_PASSWORD must be 12..72 UTF-8 bytes" >&2
  exit 1
fi
root=$(mktemp -d /tmp/starter-demo.XXXXXX)
export STARTER_DATABASE_DRIVER="${STARTER_DATABASE_DRIVER:-sqlite}"
export STARTER_DATABASE_DSN="${STARTER_DATABASE_DSN:-$root/starter.sqlite}"
export STARTER_LISTEN="0.0.0.0:${STARTER_PORT:-8080}"
if [[ -n "${STARTER_TUNNEL_APP_HOSTS:-}" ]]; then
  # Prepared tunnel only: nothing starts until a platform administrator enables it.
  node -e 'const h=process.env.STARTER_TUNNEL_APP_HOSTS.split(",").map(s=>s.trim()).filter(Boolean);process.stdout.write(JSON.stringify({applicationHosts:h}))' > "$root/tunnel.json"
  export STARTER_TUNNEL_CONFIG="$root/tunnel.json"
fi
export STARTER_OBSERVE_TOKEN="$(head -c 48 /dev/urandom | base64 | tr -d '/+=\n' | head -c 48)"
starterctl install -driver "$STARTER_DATABASE_DRIVER"
STARTER_INIT_PASSWORD="$STARTER_DEMO_PASSWORD" starterctl init -driver "$STARTER_DATABASE_DRIVER" -username firstuser -display-name '首位平台管理员' -password-env STARTER_INIT_PASSWORD
unset STARTER_DEMO_PASSWORD
echo "demo ready: login as firstuser with the password from the selected credential (change on first login)"
exec starterd
