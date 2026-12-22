#!/usr/bin/env bash
# 演示用：starterd + SQLite（由环境变量选择驱动）。每次启动是全新数据库，
# 首位管理员密码随机生成，仅在容器日志中输出一次。
set -euo pipefail
root=$(mktemp -d /tmp/starter-demo.XXXXXX)
export STARTER_DATABASE_DRIVER="${STARTER_DATABASE_DRIVER:-sqlite}"
export STARTER_DATABASE_DSN="${STARTER_DATABASE_DSN:-$root/starter.sqlite}"
export STARTER_LISTEN="0.0.0.0:${STARTER_PORT:-8080}"
export STARTER_OBSERVE_TOKEN="$(head -c 48 /dev/urandom | base64 | tr -d '/+=\n' | head -c 48)"
starterctl install -driver "$STARTER_DATABASE_DRIVER"
STARTER_INIT_PASSWORD="$(head -c 24 /dev/urandom | base64 | tr -d '/+=' | head -c 20)"
export STARTER_INIT_PASSWORD
starterctl init -driver "$STARTER_DATABASE_DRIVER" -username firstuser -display-name '首位平台管理员' -password-env STARTER_INIT_PASSWORD
echo "DEMO LOGIN: username=firstuser password=$STARTER_INIT_PASSWORD (首次登录需改密)"
unset STARTER_INIT_PASSWORD
exec starterd
