#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
repo="$PWD"
PYTHONDONTWRITEBYTECODE=1 python3 scripts/verification-context.py
task_tmp=$(mktemp -d)
trap 'rm -rf "$task_tmp"' EXIT
report_dir="${STARTER_VERIFICATION_REPORT_DIR:-$task_tmp/reports}"
mkdir -p "$report_dir"
report_dir=$(cd "$report_dir" && pwd)
(cd server && go build -o "$task_tmp/startergen" ./cmd/startergen && go build -o "$task_tmp/starterverify" ./cmd/starterverify)
"$task_tmp/startergen" -manifest contracts/modules/workorders.json -out "$task_tmp/workorders"
"$task_tmp/startergen" -manifest contracts/modules/workorders.json -out "$task_tmp/replay"
diff -r "$task_tmp/workorders" "$task_tmp/replay"
python3 - "$task_tmp/workorders/files" "$repo" <<'PY'
import pathlib, sys
candidate, repo = map(pathlib.Path, sys.argv[1:])
for path in candidate.rglob('*'):
    if path.is_file():
        target = repo / path.relative_to(candidate)
        if not target.is_file() or path.read_bytes() != target.read_bytes():
            raise SystemExit(f'generated file differs from committed source: {target}')
print('complete generated manifest replays exactly; manual edits: 0')
PY
"$task_tmp/starterverify" -repo "$repo" -candidate "$task_tmp/workorders" -report "$report_dir/workorders.json"
# Second uninstalled shape proves overlay/append behavior and zero/false DTO values.
# Allocate only this uninstalled disposable candidate after the installed inventory.
# Never renumber an installed migration or edit the canonical manifest.
python3 - "$task_tmp/inventory.json" <<'PYALLOC'
import json, pathlib, sys
m=json.loads(pathlib.Path('contracts/examples/inventory.json').read_text())
n=max(int(p.name[:4]) for p in pathlib.Path('server/internal/starter/migrate/sql').glob('*.sql'))+1
m['migration']=f'{n:04d}_inventory'
pathlib.Path(sys.argv[1]).write_text(json.dumps(m))
PYALLOC
"$task_tmp/startergen" -manifest "$task_tmp/inventory.json" -out "$task_tmp/inventory"
"$task_tmp/starterverify" -repo "$repo" -candidate "$task_tmp/inventory" -report "$report_dir/inventory.json"
# Ten-field, three-group shape stresses the shared CRUD view: long text, negative bounds, enums and booleans.
python3 - "$task_tmp/fieldmatrix.json" <<'PYALLOC'
import json, pathlib, sys
m=json.loads(pathlib.Path('contracts/examples/fieldmatrix.json').read_text())
n=max(int(p.name[:4]) for p in pathlib.Path('server/internal/starter/migrate/sql').glob('*.sql'))+1
m['migration']=f'{n:04d}_fieldmatrix'
pathlib.Path(sys.argv[1]).write_text(json.dumps(m, ensure_ascii=False))
PYALLOC
"$task_tmp/startergen" -manifest "$task_tmp/fieldmatrix.json" -out "$task_tmp/fieldmatrix"
"$task_tmp/starterverify" -repo "$repo" -candidate "$task_tmp/fieldmatrix" -report "$report_dir/fieldmatrix.json"
# Valid transport hashes never certify policy. Keep 28 fixed hard-floor checks
# and independently reject missing role/read-dependency/owner safeguards.
python3 scripts/verify-policy-mutants.py --candidate "$task_tmp/inventory" --verifier "$task_tmp/starterverify" --repo "$repo" --out "$report_dir/mutants"
git diff --exit-code
