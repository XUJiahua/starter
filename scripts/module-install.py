#!/usr/bin/env python3
"""Offline installation plan/patch and read-only doctor. Never connects to a database."""
import argparse
import difflib
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

CHECK_NAMES = ['01_anonymous_list', '02_anonymous_create', '03_server_ownership', '04_persisted_fields', '05_owner_list', '06_tenant_list', '07_foreign_tenant_get', '08_foreign_tenant_update', '09_foreign_tenant_delete', '10_peer_get', '11_peer_update', '12_peer_delete', '13_tenant_reader', '14_readonly_create', '15_readonly_update', '16_readonly_delete', '17_no_admin_bypass', '18_live_revocation', '19_mass_assignment', '20_version_conflicts', '21_atomic_audit', '22_audit_failure_rollback', '23_strict_field_validation', '24_bounded_pagination', '25_scope_before_pagination', '26_disabled_account', '27_deleted_account', '28_invalid_resource_input']
ROLE_CHECK_NAMES = ['01_member_without_role_read', '02_member_without_role_create', '03_member_without_role_update', '04_member_without_role_delete', '05_mutation_without_read', '06_read_own_write_tenant', '07_read_tenant_write_own', '08_readonly_role', '09_binding_revocation', '10_role_disable', '11_service_direct_scope', '12_service_direct_missing_read', '13_role_store_failure', '14_other_module_range']
QUERY_CHECK_NAMES = ['01_anonymous_query', '02_own_has_more_ceiling', '03_cross_page_authorized_data', '04_sort_and_id_tie', '05_strict_query_parameters', '06_literal_search_or_disabled', '07_declared_filter_or_rejection', '08_tenant_reader_metadata', '09_query_after_revocation', '10_query_authorization_failure', '11_service_direct_query', '12_query_versions_and_audit_rollback']


def decode(data):
    def pairs(items):
        result = {}
        for key, value in items:
            if key in result: raise ValueError('duplicate JSON key: ' + key)
            result[key] = value
        return result
    return json.loads(data, object_pairs_hook=pairs)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def regular(path):
    path = Path(os.path.abspath(path))
    for parent in [path, *path.parents]:
        if parent.is_symlink():
            raise ValueError(f'symbolic link refused: {parent}')
    if not path.is_file() or path.stat().st_size > 32 * 1024 * 1024:
        raise ValueError(f'bounded regular file required: {path}')
    return path.read_bytes()


def run(repo, *args):
    return subprocess.check_output(args, cwd=repo)


def source(repo):
    if run(repo, 'git', 'status', '--porcelain', '--untracked-files=all').strip():
        raise ValueError('source must be clean, including untracked files')
    files = {}
    for raw in run(repo, 'git', 'ls-files', '-z').split(b'\0'):
        if raw:
            name = raw.decode()
            safe(name)
            files[name] = digest(regular(repo / name))
    return files


def safe(path):
    if not isinstance(path, str) or not path or '\\' in path or Path(path).is_absolute() or any(p in ('', '.', '..') for p in path.split('/')):
        raise ValueError('illegal path')


def candidate(root, report):
    raw = regular(root / 'manifest.json')
    manifest = decode(raw)
    name = manifest['name']
    migration = manifest['migration']
    if not re.fullmatch('[a-z][a-z0-9]{2,31}', name) or not re.fullmatch('[0-9]{4}_' + name, migration):
        raise ValueError('illegal module/migration')
    paths = [f'server/internal/starter/modules/{name}/{file}.go' for file in ('service', 'http', 'permissions')]
    paths += [f'server/internal/starter/migrate/sql/{migration}.sql', f'web/src/api/starter/generated/{name}.js', f'web/src/view/starter/generated/{name}.vue', f'web/src/starter/modules/{name}/index.js', f'contracts/modules/{name}.json', f'contracts/seeds/{name}.json']
    receipt = decode(regular(root / 'bundle.json'))
    if receipt['format'] != 'starter-bundle/v5' or receipt['generator'] != 'startergen/v5' or receipt['manifestSha256'] != digest(raw) or set(receipt['files']) != set(paths):
        raise ValueError('receipt mismatch')
    files = {path: regular(root / 'files' / path) for path in paths}
    state = bytearray(raw)
    for path in sorted(files):
        h = digest(files[path])
        if receipt['files'][path] != h:
            raise ValueError('candidate hash mismatch: ' + path)
        state.extend(path.encode() + b'\0' + h.encode() + b'\0')
    actual = set()
    for directory, dirs, names in os.walk(root, followlinks=False):
        for namepart in dirs + names:
            path = Path(directory) / namepart
            if path.is_symlink():
                raise ValueError('candidate symlink refused')
        actual.update(str((Path(directory) / f).relative_to(root)) for f in names)
    if actual != {'manifest.json', 'bundle.json'} | {'files/' + p for p in paths}:
        raise ValueError('candidate has unexpected files')
    verified = decode(regular(report))
    allowed_report = {'format','moduleContract','generator','bundleFormat','module','candidateSha256','baselineCommit','toolchain','status','expected','passed','roleExpected','rolePassed','queryExpected','queryPassed','checks','roleChecks','queryChecks','error'}
    if not re.fullmatch('[a-f0-9]{40}', str(verified.get('baselineCommit', ''))) or verified.get('error'):
        raise ValueError('invalid or failed verification source')
    if set(verified) - allowed_report or verified.get('format') != 'starter-verification/v2' or verified.get('moduleContract') != 'starter-crud/v2' or verified.get('generator') != 'startergen/v5' or verified.get('bundleFormat') != 'starter-bundle/v5' or manifest.get('contract') != 'starter-crud/v2' or verified.get('module') != manifest['name']:
        raise ValueError('unknown or inconsistent verification format')
    if verified.get('status') != 'passed' or verified.get('expected') != 28 or verified.get('passed') != 28 or verified.get('roleExpected') != 14 or verified.get('rolePassed') != 14 or verified.get('queryExpected') != 12 or verified.get('queryPassed') != 12 or verified.get('candidateSha256') != digest(state):
        raise ValueError('matching independent 28+14 plus query12 verification required')
    for key, names in [('checks', CHECK_NAMES), ('roleChecks', ROLE_CHECK_NAMES), ('queryChecks', QUERY_CHECK_NAMES)]:
        checks = verified.get(key)
        if not isinstance(checks, list) or len(checks) != len(names) or any(not isinstance(item, dict) or set(item) != {'name','status'} or item['name'] != name or item['status'] != 'pass' for item, name in zip(checks, names)):
            raise ValueError('verification must include every original and query check, without skip')
    return manifest, files, digest(state), verified


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise ValueError('unknown public wiring structure; manual review required: ' + old)
    return text.replace(old, new, 1)


SUPPORTED_WIRING = {'server/internal/starter/modules/registry.go': 'bc065bf59edef84c90d1d27c7c56144da5de8639f08c7712fc84d1484b08d12e', 'server/config/starter.go': '7ed184944ac90f98b599f476dd0ead7c8602e596aeb96f6697fd0bfe31cf1d23', 'server/cmd/starterd/config.go': '1c587297158cb1088c5826a10d218cf79db83a36381c3be1b6f548ffd86b90cf', 'web/src/starter/modules/index.js': '3d1c544a6e80a49be6d769d663ce914770a2cf27e009fd92744f5959d433a985', 'deploy/starter/runtime-grants.sql': 'eac98e30f5e25b8616bef0eea5b936f861c65507d67aae53d2c671a6cad88a2b'}


def wiring(repo, name, base=None):
    read = lambda path: base[path] if base is not None else regular(repo / path)
    for path, expected in SUPPORTED_WIRING.items():
        if digest(read(path)) != expected:
            raise ValueError("unknown public wiring structure; manual review required: " + path)
    # Only these finite current integration points are supported. No arbitrary code editor.
    edits = {}
    path = 'server/internal/starter/modules/registry.go'
    text = read(path).decode()
    text = replace_once(text, '"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules/workorders"', '"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules/workorders"\n"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules/' + name + '"')
    text = replace_once(text, 'name != "workorders" || seen[name]', f'(name != "workorders" && name != "{name}") || seen[name]')
    text = replace_once(text, 'case "workorders":', f'case "{name}":\nroutes = append(routes, {name}.Routes({name}.New(db))...)\ncase "workorders":')
    text = replace_once(text, 'catalog.Modules = append(catalog.Modules, workorders.Spec, tunnel.Spec)', f'catalog.Modules = append(catalog.Modules, workorders.Spec, tunnel.Spec, {name}.Spec)')
    edits[path] = subprocess.check_output(['gofmt'], input=text.encode())
    path = 'server/config/starter.go'
    text = replace_once(read(path).decode(), 'name != "workorders" || seen[name]', f'(name != "workorders" && name != "{name}") || seen[name]')
    edits[path] = subprocess.check_output(['gofmt'], input=text.encode())
    path = 'server/cmd/starterd/config.go'
    edits[path] = replace_once(read(path).decode(), 'Modules: []string{"workorders"}', f'Modules: []string{{"workorders", "{name}"}}').encode()
    path = 'web/src/starter/modules/index.js'
    text = replace_once(read(path).decode(), 'collectPages([', f'collectPages([\n  {name},')
    edits[path] = (f"import {name} from './{name}'\n" + text).encode()
    path = 'deploy/starter/runtime-grants.sql'
    edits[path] = replace_once(read(path).decode(), 'COMMIT;', f'GRANT SELECT,INSERT,UPDATE,DELETE ON starter_{name} TO :"app_role";\nCOMMIT;').encode()
    return edits


def plan(args):
    repo, root, out = Path(args.repo).absolute(), Path(args.candidate).absolute(), Path(args.out).absolute()
    hashes = source(repo)
    m, files, candidate_hash, verified = candidate(root, Path(args.verification))
    head = run(repo, 'git', 'rev-parse', 'HEAD').decode().strip()
    if verified['baselineCommit'] != head:
        raise ValueError('verification source mismatch')
    name = m['name']
    if any((repo / path).exists() or (repo / path).is_symlink() for path in files):
        raise ValueError('candidate collides with installed files; regeneration never overwrites modules')
    last = max(int(Path(p).name[:4]) for p in hashes if p.startswith('server/internal/starter/migrate/sql/') and p.endswith('.sql'))
    if int(m['migration'][:4]) <= last:
        raise ValueError('migration must append after installed sequence')
    edits = wiring(repo, name)
    patch = []
    changes = []
    for path, data in sorted({**files, **edits}.items()):
        before = regular(repo / path) if path in edits else b''
        changes.append({'path': path, 'before': digest(before) if path in edits else None, 'after': digest(data), 'kind': 'wiring' if path in edits else 'generated'})
        patch.extend(difflib.unified_diff(before.decode().splitlines(True), data.decode().splitlines(True), fromfile='a/' + path if path in edits else '/dev/null', tofile='b/' + path))
    patch = ''.join(patch).encode()
    result = {'format': 'starter-install-plan/v2', 'moduleContract': 'starter-crud/v2', 'generator': 'startergen/v5', 'bundleFormat': 'starter-bundle/v5', 'verificationFormat': 'starter-verification/v2', 'module': name, 'migration': m['migration'], 'sourceCommit': head, 'sourceFiles': hashes, 'sourceSha256': digest(json.dumps(hashes, sort_keys=True).encode()), 'candidateSha256': candidate_hash, 'verificationSha256': digest(regular(Path(args.verification))), 'changes': changes, 'patchSha256': digest(patch), 'database': 'unknown: offline tool never connects', 'authorization': 'unknown: explicit role and range review required; installation grants no application permissions', 'permissionKeysPendingApproval': [name + '.' + action for action in ('read', 'create', 'update', 'delete')], 'unfinished': ['review and explicitly apply patch', 'offline migration', 'review and execute minimum PG grant', 'explicit bounded role assignment', 'live authorization and embedded UI verification']}
    # Output is new, outside inputs; plan generation itself never mutates source/candidate.
    for base in (repo, root):
        if out == base or base in out.parents:
            raise ValueError('output must be outside source/candidate')
    for parent in out.parents:
        if parent.is_symlink():
            raise ValueError('output symlink ancestor')
    out.mkdir(mode=0o700)
    (out / 'plan.json').write_text(json.dumps(result, ensure_ascii=False, sort_keys=True, indent=2) + '\n')
    (out / 'installation.patch').write_bytes(patch)
    (out / 'pg-grant-review.sql').write_text(f'-- Review only; never executed by plan/doctor.\nGRANT SELECT,INSERT,UPDATE,DELETE ON starter_{name} TO :"app_role";\n')
    print('plan generated; installed=false; database/authorization=unknown')


def doctor(args):
    repo, path = Path(args.repo).absolute(), Path(args.plan).absolute()
    p = decode(regular(path))
    if p.get('format') != 'starter-install-plan/v2' or p.get('moduleContract') != 'starter-crud/v2' or p.get('generator') != 'startergen/v5' or p.get('bundleFormat') != 'starter-bundle/v5' or p.get('verificationFormat') != 'starter-verification/v2':
        raise ValueError('unsupported plan')
    name = p['module']
    migration = p['migration']
    if not re.fullmatch('[a-z][a-z0-9]{2,31}', name) or not re.fullmatch('[0-9]{4}_' + name, migration) or not re.fullmatch('[a-f0-9]{40}', p['sourceCommit']):
        raise ValueError('invalid plan module/migration/source')
    if not p['sourceFiles'] or digest(json.dumps(p['sourceFiles'], sort_keys=True).encode()) != p['sourceSha256']:
        raise ValueError('plan source hash mismatch')
    generated = {f'server/internal/starter/modules/{name}/{file}.go' for file in ('service', 'http', 'permissions')}
    generated.update([f'server/internal/starter/migrate/sql/{migration}.sql', f'web/src/api/starter/generated/{name}.js', f'web/src/view/starter/generated/{name}.vue', f'web/src/starter/modules/{name}/index.js', f'contracts/modules/{name}.json', f'contracts/seeds/{name}.json'])
    changes = p['changes']
    if len(changes) != len(generated) + len(SUPPORTED_WIRING) or {c['path'] for c in changes} != generated | set(SUPPORTED_WIRING):
        raise ValueError('plan changes differ from exact installation allowlist')
    base = {name: run(repo, 'git', 'show', p['sourceCommit'] + ':' + name) for name in SUPPORTED_WIRING}
    expected_wiring = wiring(repo, p['module'], base)
    for change in changes:
        if not re.fullmatch('[a-f0-9]{64}', change['after']):
            raise ValueError('invalid planned hash')
        if change['path'] in SUPPORTED_WIRING:
            if change['before'] != digest(base[change['path']]) or change['after'] != digest(expected_wiring[change['path']]) or p['sourceFiles'].get(change['path']) != change['before']:
                raise ValueError('plan wiring hash mismatch: ' + change['path'])
        elif change['before'] is not None or change['path'] in p['sourceFiles']:
            raise ValueError('plan overwrites an installed module')
    if digest(regular(path.parent / 'installation.patch')) != p['patchSha256']:
        raise ValueError('plan patch hash mismatch')
    errors = []
    if getattr(args, 'stage', 'installed') == 'source':
        if source(repo) != p['sourceFiles'] or run(repo, 'git', 'rev-parse', 'HEAD').decode().strip() != p['sourceCommit']:
            raise ValueError('stale plan: exact source commit/files required before explicit git apply')
        print('source preflight passed; installation/database/authorization pending')
        return 0
    for change in p['changes']:
        safe(change['path'])
        try:
            if digest(regular(repo / change['path'])) != change['after']:
                errors.append('missing/drifted installation: ' + change['path'])
        except (ValueError, OSError) as error:
            errors.append(str(error))
    for name, before in p['sourceFiles'].items():
        safe(name)
        if name not in {c['path'] for c in p['changes']} and digest(regular(repo / name)) != before:
            errors.append('unrelated source drift: ' + name)
    result = {'format': 'starter-install-doctor/v1', 'installation': 'failed' if errors else 'passed', 'diagnostics': errors, 'database': 'unknown', 'authorization': 'unknown; new keys require explicit approval and live verification'}
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 1 if errors else 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='command', required=True)
    command = commands.add_parser('plan')
    for arg in ('repo', 'candidate', 'verification', 'out'):
        command.add_argument('--' + arg, required=True)
    command = commands.add_parser('doctor')
    for arg in ('repo', 'plan'):
        command.add_argument('--' + arg, required=True)
    command.add_argument('--stage', choices=('source', 'installed'), default='installed')
    args = parser.parse_args()
    try:
        return plan(args) if args.command == 'plan' else doctor(args)
    except (ValueError, OSError, KeyError, subprocess.CalledProcessError) as error:
        print('installation refused: ' + str(error), file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
