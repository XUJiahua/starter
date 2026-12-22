#!/usr/bin/env python3
"""Local Git copy/upgrade metadata; never fetch, push, merge or modify a database."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

FORMAT = 'starter-base-lock/v3'
MODULE = 'starter-crud/v2'
POLICY = 'tenant-permissions-v2'
REPOSITORY = 'https://github.com/XUJiahua/starter.git'
UPSTREAM = 'dcac232afb56d17c167840f69864d2765c2ca512'
LOCK = 'starter.base.json'
MIGRATIONS = 'server/internal/starter/migrate/sql/'
SHARED = ['server/config/starter.go', 'server/internal/starter/modules/registry.go', 'server/internal/starter/runtime/starter.go', 'server/cmd/starterd/config.go', 'web/src/router/index.js', 'web/src/starter/modules/index.js', 'deploy/starter/runtime-grants.sql', '.github/workflows/ci.yaml']

class Invalid(ValueError):
    pass

def git(repo, *args, check=True):
    result = subprocess.run(['git', '-c', 'core.hooksPath=/dev/null', '-C', str(repo), *args], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and result.returncode:
        raise Invalid('Git operation failed: ' + ' '.join(args[:2]))
    return result

def text(repo, *args):
    return git(repo, *args).stdout.decode().strip()

def clean(repo):
    if text(repo, 'status', '--porcelain', '--untracked-files=normal'):
        raise Invalid('source must be clean, including untracked files; commit reviewed work first')

def exact(repo, sha):
    if not re.fullmatch('[0-9a-f]{40}', sha or '') or text(repo, 'rev-parse', '--verify', sha + '^{commit}') != sha:
        raise Invalid('a reviewed full 40-character commit SHA is required')
    return sha

def ancestor(repo, base, head):
    if git(repo, 'merge-base', '--is-ancestor', base, head, check=False).returncode:
        raise Invalid('target/base must retain the common Starter ancestor chain')

def tree(repo, sha, prefix=MIGRATIONS):
    names = git(repo, 'ls-tree', '-r', '-z', sha, '--', prefix).stdout.split(b'\0')
    result = {}
    sequences = {}
    for row in names:
        if not row:
            continue
        meta, raw_path = row.split(b'\t', 1)
        path = raw_path.decode()
        mode, kind, blob = meta.decode().split()
        if mode != '100644' or kind != 'blob' or not re.fullmatch(re.escape(prefix) + r'(?:[0-9]{4}_[a-z][a-z0-9_]*|v2/[0-9]{4}_[a-z][a-z0-9_]*_(?:sqlite|postgres))\.sql', path):
            raise Invalid('invalid migration tree entry')
        seq = path if "/v2/" in path else path[len(prefix):len(prefix)+4]
        if seq in sequences:
            raise Invalid('migration sequence collision: ' + seq)
        sequences[seq] = path
        result[path] = hashlib.sha256(git(repo, 'cat-file', 'blob', blob).stdout).hexdigest()
    if not result:
        raise Invalid('Starter migration inventory is missing')
    return result

def compatibility(repo, sha):
    source = git(repo, 'show', sha + ':server/internal/starter/modulecontract/manifest.go').stdout.decode()
    if f'const Version = "{MODULE}"' not in source or f'const Policy = "{POLICY}"' not in source:
        raise Invalid('unsupported module or authorization policy contract')
    contract = git(repo, 'show', sha + ':contracts/starter.json', check=False)
    if contract.returncode != 0: raise Invalid('current foundation contract is required')
    if contract.returncode == 0:
        value = decode(contract.stdout)
        if not isinstance(value,dict) or value.get('format') != 'starter-foundation/v3' or type(value.get('compatibilityMajor')) is not int or value.get('compatibilityMajor') != 5 or value.get('moduleContract') != MODULE or value.get('authorizationPolicy') != POLICY or value.get('automaticGrant') is not False:
            raise Invalid('unsupported foundation compatibility contract')

def decode(data):
    def pairs(items):
        out = {}
        for k, v in items:
            if k in out:
                raise Invalid('duplicate JSON key')
            out[k] = v
        return out
    if len(data) > 65536:
        raise Invalid('metadata exceeds 64 KiB')
    try:
        return json.loads(data, object_pairs_hook=pairs)
    except (json.JSONDecodeError, UnicodeError) as error:
        raise Invalid('invalid metadata JSON') from error

def lock(repo, sha, name):
    compatibility(repo, sha)
    migrations=tree(repo,sha)
    return {'format': FORMAT, 'application': name, 'repository': REPOSITORY, 'upstreamCommit': UPSTREAM, 'baseCommit': sha, 'compatibilityMajor': 5, 'moduleContract': MODULE, 'authorizationPolicy': POLICY, 'coreMigrations': migrations}


def read_lock(repo):
    path = Path(repo) / LOCK
    if path.is_symlink() or not path.is_file():
        raise Invalid('ordinary tracked base lock required')
    value = decode(path.read_bytes())
    if not isinstance(value, dict) or set(value) != {'format','application','repository','upstreamCommit','baseCommit','compatibilityMajor','moduleContract','authorizationPolicy','coreMigrations'} or not re.fullmatch('[a-z][a-z0-9-]{2,49}', str(value.get('application',''))):
        raise Invalid('invalid base lock fields')
    if type(value.get('compatibilityMajor')) is not int:
        raise Invalid('compatibilityMajor must be an integer')
    base = exact(repo, value['baseCommit'])
    if value != lock(repo, base, value['application']):
        raise Invalid('base lock differs from the actual pinned tree or contract')
    ancestor(repo, base, text(repo, 'rev-parse', 'HEAD'))
    if text(repo, 'ls-files', '--', LOCK) != LOCK:
        raise Invalid('base lock must be committed')
    return value

def no_symlinks(path):
    for item in [path, *path.parents]:
        if item.is_symlink():
            raise Invalid('symbolic link paths are not accepted')

def create(source, commit, name, out):
    source = Path(os.path.abspath(source)); out = Path(os.path.abspath(out))
    no_symlinks(source); no_symlinks(out)
    if not re.fullmatch('[a-z][a-z0-9-]{2,49}', name):
        raise Invalid('application name must be 3..50 lowercase ASCII letters/digits/hyphens')
    if text(source,"rev-parse","--show-toplevel") != str(source):
        raise Invalid("source must be the repository root")
    clean(source); exact(source, commit)
    if out.exists() or not out.parent.is_dir():
        raise Invalid('output must be a new directory under an existing ordinary parent')
    metadata = lock(source, commit, name)
    if LOCK in text(source, 'ls-tree', '-r', '--name-only', commit).splitlines():
        raise Invalid('use a foundation commit, not another downstream application')
    result = subprocess.run(['git', '-c', 'core.hooksPath=/dev/null', 'clone', '--no-hardlinks', '--no-checkout', '--origin', 'starter', '--', str(source), str(out)], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if result.returncode:
        raise Invalid('local clone failed; inspect the newly requested output directory')
    git(out, 'switch', '-c', 'app/main', commit)
    git(out, 'remote', 'set-url', 'starter', REPOSITORY)
    (out / LOCK).write_text(json.dumps(metadata, indent=2, sort_keys=True) + '\n')
    return {'format':'starter-create-report/v1','application':name,'baseCommit':commit,'directory':str(out),'next':'Review and commit starter.base.json; configure your application remote separately. No account or grant was created.'}

def changed(repo, base, head):
    return set(text(repo, 'diff', '--name-only', base, head).splitlines())

def check_upgrade(repo, target):
    repo = Path(os.path.abspath(repo))
    no_symlinks(repo)
    if text(repo,"rev-parse","--show-toplevel") != str(repo):
        raise Invalid("repo must be the repository root")
    clean(repo); metadata = read_lock(repo); base = metadata['baseCommit']
    exact(repo, target); ancestor(repo, base, target); compatibility(repo, target)
    head = text(repo, 'rev-parse', 'HEAD')
    old, new, app = metadata['coreMigrations'], tree(repo, target), tree(repo, head)
    for path, sha in old.items():
        if new.get(path) != sha or app.get(path) != sha:
            raise Invalid('existing migration changed or removed: ' + path)
    downstream_new = {p:s for p,s in app.items() if p not in old and new.get(p) != s}
    for path in new.keys() - old.keys():
        seq = path[len(MIGRATIONS):len(MIGRATIONS)+4]
        if any(p[len(MIGRATIONS):len(MIGRATIONS)+4] == seq for p in downstream_new):
            raise Invalid('new foundation/downstream migration collision: ' + seq)
    target_changes = changed(repo, base, target); app_changes = changed(repo, base, head)
    overlap = sorted(target_changes & app_changes)
    return {'format':'starter-upgrade-plan/v1','application':metadata['application'],'baseCommit':base,'applicationCommit':head,'targetCommit':target,'status':'review_required','compatibilityChange':{'from':metadata['compatibilityMajor'],'to':lock(repo,target,metadata['application'])['compatibilityMajor'],'automaticUpgrade':False},'foundationChangedFiles':sorted(target_changes),'downstreamChangedFiles':sorted(app_changes),'overlapCandidates':overlap,'sharedIntegrationChanges':sorted(set(SHARED) & (target_changes | app_changes)),'newCoreMigrations':{p:new[p] for p in sorted(new.keys()-old.keys())},'instructions':'Review diff and migration plan, merge the explicit SHA in a worktree, resolve conflicts explicitly, run all gates, then record-base. This command modified no files.'}

def record(repo, target):
    plan = check_upgrade(repo, target)
    ancestor(repo, target, text(repo, 'rev-parse', 'HEAD'))
    metadata = lock(repo, target, plan['application'])
    # An ancestor can have been merged and then reverted, or a migration dropped
    # during conflict resolution. Check the actual app tree before writing its lock.
    current = tree(repo, 'HEAD')
    for path, sha in metadata['coreMigrations'].items():
        if current.get(path) != sha:
            raise Invalid('target migration changed or removed: ' + path)
    (Path(repo) / LOCK).write_text(json.dumps(metadata, indent=2, sort_keys=True) + '\n')
    return {'format':'starter-record-report/v1','baseCommit':target,'next':'Review and commit the lock update after passing verification; nothing was committed or pushed automatically.'}

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    commands=parser.add_subparsers(dest='command',required=True)
    p=commands.add_parser('create');p.add_argument('--source',required=True);p.add_argument('--commit',required=True);p.add_argument('--name',required=True);p.add_argument('--out',required=True)
    for name in ['upgrade-check','record-base']:
        p=commands.add_parser(name);p.add_argument('--repo',required=True);p.add_argument('--target',required=True)
    args=parser.parse_args()
    try:
        if args.command=='create': result=create(args.source,args.commit,args.name,args.out)
        elif args.command=='upgrade-check': result=check_upgrade(args.repo,args.target)
        else: result=record(args.repo,args.target)
        print(json.dumps(result,indent=2,sort_keys=True))
    except (Invalid,OSError,TypeError,KeyError) as error:
        print(str(error),file=sys.stderr);sys.exit(1)
if __name__=='__main__':main()
