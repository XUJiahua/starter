#!/usr/bin/env bash
# Run pnpm install --frozen-lockfile separately. Build contains no runtime credentials or environment secrets.
set -euo pipefail
production=0
if [[ $# == 1 && $1 == --production ]]; then
  production=1
  umask 022
  [[ -z "${STARTER_SOURCE_METADATA:-}" && -z "${STARTER_BUILD_ID:-}" && -z "${SOURCE_DATE_EPOCH:-}" ]] || {
    echo 'production requires the clean checkout and its own build identity' >&2; exit 1;
  }
elif [[ $# != 0 ]]; then
  echo 'usage: build-starter-release.sh [--production]' >&2; exit 2
fi
source "$(dirname "$0")/release-phases.sh"
cd "$(dirname "$0")/.."
if (( production )); then
  [[ -z "$(git status --porcelain)" ]] || { echo 'clean production source required' >&2; exit 1; }
fi
if [[ -n "${STARTER_SOURCE_METADATA:-}" ]]; then
  # Metadata comes from the private frozen snapshot, never a parent checkout's .git.
  source_values=$(python3 scripts/runtime-env/validate-source.py "$STARTER_SOURCE_METADATA")
  IFS=$'\t' read -r revision SOURCE_DATE_EPOCH STARTER_SOURCE_HASH <<< "$source_values"
  [[ "$revision" =~ ^[0-9a-f]{40}$ && "$SOURCE_DATE_EPOCH" =~ ^[0-9]{1,10}$ && "$STARTER_SOURCE_HASH" =~ ^[0-9a-f]{64}$ ]] || exit 1
  export SOURCE_DATE_EPOCH STARTER_SOURCE_HASH
fi
arch=$(node --input-type=module -e 'import {requireNativeLinux} from "./scripts/runtime-env/platform.mjs"; console.log(requireNativeLinux())')
[[ "$(cd server && go env GOHOSTOS GOHOSTARCH)" == $'linux\n'"$arch" ]] || { echo 'native Linux Go toolchain required' >&2; exit 1; }
export GOOS=linux GOARCH="$arch" CGO_ENABLED=0
out=${STARTER_RELEASE_DIR:-$PWD/starter-release}
# Both Go builds run from server/, so anchor relative output paths first.
case "$out" in /*) ;; *) out="$PWD/$out" ;; esac
if [[ -e "$out" ]]; then
  [[ -d "$out" && ! -L "$out" && -z "$(find "$out" -mindepth 1 -maxdepth 1 -print -quit)" ]] || { echo 'release output must be a new or empty ordinary directory; preserve old attempts and select a new output' >&2; exit 1; }
fi
mkdir -p "$out"
export STARTER_RELEASE_DIR="$out"
if [[ -z "${STARTER_SOURCE_METADATA:-}" ]]; then
  # Direct builds record the same finite inventory as the snapshot manager.
  # Keep the production UI mode and preserve dirty-source rejection at admission.
  node --input-type=module <<'JS'
import {sourceMetadata} from './scripts/runtime-env/source.mjs'
import {writeFile} from 'node:fs/promises'
import {join} from 'node:path'
const source=await sourceMetadata(process.cwd())
if(process.env.SOURCE_DATE_EPOCH)source.sourceDateEpoch=Number(process.env.SOURCE_DATE_EPOCH)
await writeFile(join(process.env.STARTER_RELEASE_DIR,'source.json'),JSON.stringify(source,null,2)+'\n',{flag:'wx',mode:0o600})
JS
  source_values=$(python3 scripts/runtime-env/validate-source.py "$out/source.json")
  IFS=$'\t' read -r revision SOURCE_DATE_EPOCH STARTER_SOURCE_HASH <<< "$source_values"
  export SOURCE_DATE_EPOCH STARTER_SOURCE_HASH
fi
export STARTER_BUILD_ID=${STARTER_BUILD_ID:-$(REVISION="$revision" python3 -c 'import os,uuid;print(uuid.uuid5(uuid.NAMESPACE_URL,"starter-release:"+os.environ["REVISION"]+":"+os.environ["GOARCH"]+":"+os.environ["STARTER_SOURCE_HASH"]))')}
[[ "$STARTER_BUILD_ID" =~ ^[0-9a-f-]{36}$ ]] || exit 1
release_phase vite
(cd web && VITE_STARTER_ENTRY=1 VITE_STARTER_BUILD_ID="$STARTER_BUILD_ID" VITE_STARTER_PREVIEW="${STARTER_SOURCE_METADATA:+1}" VITE_BASE_API=/api VITE_FILE_API=/api corepack pnpm run build)
release_phase embed-assets
python3 - <<'PY'
from pathlib import Path
import shutil
source=Path('web/dist');target=Path('server/internal/starter/webui/assets')
for p in target.iterdir():
    if p.name=='README.txt':continue
    if p.is_dir():shutil.rmtree(p)
    else:p.unlink()
# Bind HTML and the executable entry module to the same immutable identity.
import os,re,json
build=os.environ['STARTER_BUILD_ID']
index=source/'index.html'
html=index.read_text()
html=html.replace('</head>', '<meta name="starter-build" content="'+build+'"></head>')
index.write_text(html)
entries=re.findall(r'<script[^>]+src="([^"?#]+\.js)"',html)
assert entries, 'real Vue JS entry required'
for entry in entries:
    asset=source/entry.lstrip('/')
    asset.write_text('/* starter-build:'+build+' */\n'+asset.read_text())
assets={str(p.relative_to(source)):__import__('hashlib').sha256(p.read_bytes()).hexdigest() for p in sorted(source.rglob('*')) if p.is_file()}
Path(os.environ['STARTER_RELEASE_DIR'],'assets.json').write_text(json.dumps(assets,sort_keys=True,separators=(',',':'))+'\n')
for p in source.iterdir():
    if p.is_dir():shutil.copytree(p,target/p.name)
    else:shutil.copy2(p,target/p.name)
PY
release_phase ctl-formatter
asset_hash=$(sha256sum "$out/assets.json" | cut -d' ' -f1)
meta_package=github.com/XUJiahua/starter/server/internal/starter/buildmeta
edge_package=github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta
# Build the formatter from this frozen source; no generated source is written.
(cd server && go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o "$out/starterctl" ./cmd/starterctl)
release_phase agent-stamp
edge_stamp=$("$out/starterctl" agent-build-stamp -revision "$revision" -source-hash "$STARTER_SOURCE_HASH" -build-id "$STARTER_BUILD_ID")
edge_flags="-X $edge_package.Revision=$revision -X $edge_package.BuildID=$STARTER_BUILD_ID -X $edge_package.SourceHash=$STARTER_SOURCE_HASH -X $edge_package.ReleaseStamp=$edge_stamp"
release_phase go-control
# Separate disposable application, never installed in the controller or Agent.
(cd examples/tunnel-issues && go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o "$out/tunnel-issues" .)
issues_hash=$(sha256sum "$out/tunnel-issues" | cut -d' ' -f1)
(cd server && go build -trimpath -buildvcs=false -ldflags="-s -w -buildid= -X main.revision=$revision $edge_flags -X $meta_package.Revision=$revision -X $meta_package.BuildID=$STARTER_BUILD_ID -X $meta_package.SourceHash=$STARTER_SOURCE_HASH -X $meta_package.AssetManifestHash=$asset_hash -X $meta_package.SharedExampleHash=$issues_hash" -o "$out/starterd" ./cmd/starterd)
release_phase go-edge
(cd server && go build -trimpath -buildvcs=false -ldflags="-s -w -buildid= -X main.revision=$revision $edge_flags" -o "$out/starteredge" ./cmd/starteredge)
release_phase go-fixture
# Acceptance-only fixture is never copied into the production runtime image.
if (( ! production )); then
  (cd server && go build -trimpath -buildvcs=false -ldflags="-s -w -buildid= $edge_flags" -o "$out/tunnel-fixture" ./internal/starter/e2e/tunnel)
fi
release_phase agent-descriptor
"$out/starteredge" version > "$out/starteredge-version.json"
GO_RELEASE_VERSION=$(cd server && go env GOVERSION) RELEASE_REVISION="$revision" OUT="$out" python3 - <<'PYAGENT'
from pathlib import Path
import hashlib,json,os
out=Path(os.environ['OUT'])
version=json.loads((out/'starteredge-version.json').read_text())
keys=['revision','sourceHash','buildId','goos','goarch','protocol','capability']
info={k:version[k] for k in keys}
assert info==dict(zip(keys,[os.environ['RELEASE_REVISION'],os.environ['STARTER_SOURCE_HASH'],os.environ['STARTER_BUILD_ID'],'linux',os.environ['GOARCH'],'starter-tunnel/2','starter-edge-admission/2']))
assert len(info['revision'])==40 and len(info['sourceHash'])==64 and len(info['buildId'])==36
binary=out/'starteredge';size=binary.stat().st_size
assert 0<size<=16*1024*1024,'native agent exceeds unchanged artifact snapshot bound'
descriptor={'format':'starter-edge-artifact/v1','filename':'starteredge','info':info,'goVersion':os.environ['GO_RELEASE_VERSION'],'size':size,'sha256':hashlib.sha256(binary.read_bytes()).hexdigest()}
(out/'starteredge-artifact.json').write_text(json.dumps(descriptor,separators=(',',':'))+'\n')
PYAGENT

release_phase advanced-check
"$out/starterctl" advanced-check -manifest "$PWD/contracts/advanced/tunnel.json" > "$out/advanced-check.json"
release_phase package
cp contracts/advanced/tunnel.json "$out/tunnel.json"
cp deploy/starter/tunnel-edge.example.json deploy/starter/Dockerfile.edge "$out/"
cp docs/starter/tunnel.md "$out/TUNNEL.md"
cp docs/starter/advanced-modules.md "$out/ADVANCED-MODULES.md"
cp server/third_party/remotedialer/LICENSE "$out/remotedialer-LICENSE"
cp server/third_party/remotedialer/PATCHES-starter.md "$out/remotedialer-PATCHES-starter.md"
cp contracts/advanced/remotedialer-provenance.json "$out/remotedialer-provenance.json"
cp contracts/advanced/remotedialer-starter-patches.json "$out/remotedialer-starter-patches.json"
cp LICENSE "$out/LICENSE"
release_phase licenses
python3 scripts/go-release-licenses.py
release_phase fixtures
if (( ! production )); then
  cp scripts/e2e-fixture.py "$out/e2e-fixture.py"
  cp scripts/starter_fixture.py "$out/starter_fixture.py"
  python3 - <<'PYMODULES'
from pathlib import Path
import json,os,re
recipes={}
for path in sorted(Path('web/tests/modules').glob('*/fixture.json')):
    value=json.loads(path.read_text());name=path.parent.name
    assert re.fullmatch('[a-z][a-z0-9]{1,30}',name)
    assert value['format']=='starter-module-fixture/v1' and value['module']==name and value['recipe']=='crud-role-matrix/v1'
    assert set(value)<={'format','module','recipe','delegation'}
    assert all(re.fullmatch(re.escape(name)+r'\.[a-z][a-z0-9.]*',key) and scope in ['own','tenant'] for key,scope in value.get('delegation',{}).items())
    recipes[name]=value
Path(os.environ['STARTER_RELEASE_DIR'],'module-fixtures.json').write_text(json.dumps(recipes,sort_keys=True,indent=2)+'\n')
PYMODULES
fi
if [[ -n "${STARTER_SOURCE_METADATA:-}" ]]; then
  cp "$STARTER_SOURCE_METADATA" "$out/source.json"
else
  [[ "$(git rev-parse HEAD)" == "$revision" && "$(python3 scripts/runtime-env/validate-source.py "$out/source.json")" == "$source_values" ]] || { echo 'source changed during direct build' >&2; exit 1; }
fi
cp /etc/ssl/certs/ca-certificates.crt "$out/ca-certificates.crt"
cp deploy/starter/Dockerfile "$out/Dockerfile"
cp deploy/starter/runtime-grants.sql "$out/runtime-grants.sql"
cp docs/starter/production-delivery.md "$out/README.md"
release_phase manifest-hash
PRODUCTION="$production" REVISION="$revision" OUT="$out" python3 - <<'PY'
from pathlib import Path
import hashlib,json,os
out=Path(os.environ['OUT'])
manifest={'format':'starter-release/v1','fixtureStorage':'private-dataset/v1','revision':os.environ['REVISION'],'sourceDateEpoch':int(os.environ['SOURCE_DATE_EPOCH']),'buildId':os.environ['STARTER_BUILD_ID'],'sourceHash':os.environ['STARTER_SOURCE_HASH'],'toolchain':{k:__import__('subprocess').check_output(cmd,cwd=wd,text=True).strip() for k,cmd,wd in [('go',['go','version'],'server'),('node',['node','--version'],'web'),('pnpm',['corepack','pnpm','--version'],'web')]},'lockSHA256':hashlib.sha256(Path('web/pnpm-lock.yaml').read_bytes()).hexdigest(),'target':'linux/'+os.environ['GOARCH'],'files':{},'modes':{},'migrations':{}}
if os.environ['PRODUCTION']=='1':
    manifest['format']='starter-production/v1'
    del manifest['fixtureStorage']
for p in sorted(out.iterdir()):
    if p.is_file() and p.name not in ('manifest.json','SHA256SUMS'):
        mode=0o755 if p.name in ['starterd','starterctl','starteredge','tunnel-fixture','tunnel-issues'] else 0o644
        p.chmod(mode);manifest['modes'][p.name]=mode;manifest['files'][p.name]=hashlib.sha256(p.read_bytes()).hexdigest()
manifest['sharedExample']={'adapter':'example-shared-v1','sha256':manifest['files']['tunnel-issues'],'scriptSHA256':hashlib.sha256(Path('server/internal/starter/tunnel/issues.js').read_bytes()).hexdigest()}
for p in sorted(Path('server/internal/starter/migrate/sql').rglob('*.sql')):manifest['migrations'][str(p.relative_to('server/internal/starter/migrate/sql'))]=hashlib.sha256(p.read_bytes()).hexdigest()
(out/'manifest.json').write_text(json.dumps(manifest,indent=2)+'\n')
files=[p for p in sorted(out.iterdir()) if p.is_file() and p.name!='SHA256SUMS']
(out/'SHA256SUMS').write_text(''.join(hashlib.sha256(p.read_bytes()).hexdigest()+'  '+p.name+'\n' for p in files))
PY
# Deliberately leave dist and embedded outputs for container/HTTP checks.
(cd "$out" && sha256sum -c SHA256SUMS)
