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
if [[ ${1:-} == --check ]]; then
  password=$(node -p 'require("node:crypto").randomBytes(24).toString("hex")')
else
  IFS= read -r password
fi
starterctl install -driver sqlite
STARTER_INIT_PASSWORD="$password" starterctl init -driver sqlite -username firstuser -display-name '首位平台管理员' -password-env STARTER_INIT_PASSWORD
if [[ ${1:-} != --check ]]; then unset password; fi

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
# Only the container which owns the database may submit its first login.
# An occupied host port must never cause a request to the existing listener.
if [[ ${1:-} == --check ]]; then
  printf '%s' "$password" | node --input-type=module -e '
    import {readFileSync} from "node:fs"
    import {setTimeout as pause} from "node:timers/promises"
    const origin="http://127.0.0.1:"+process.env.VITE_CLI_PORT
    const deadline=Date.now()+60000
    for(;;){
      try{
        const response=await fetch(origin,{redirect:"error",signal:AbortSignal.timeout(2000)})
        if(response.ok && (await response.text()).includes("/@vite/client"))break
      }catch{}
      if(Date.now()>=deadline)throw Error("Vite did not become ready")
      await pause(400)
    }
    const login=await fetch(origin+"/api/base/login",{method:"POST",redirect:"error",signal:AbortSignal.timeout(10000),
      headers:{"Content-Type":"application/json"},
      body:JSON.stringify({username:"firstuser",password:readFileSync(0,"utf8")})})
    if(!login.ok||(await login.json()).data?.nextAction!=="changePassword")throw Error("First login failed")
    console.log("Native development environment passed")
  '
else
  echo "Starter development at http://127.0.0.1:$VITE_CLI_PORT/ (firstuser). Press Ctrl+C to stop and discard the SQLite database."
  wait -n "$api" "$web"
fi
