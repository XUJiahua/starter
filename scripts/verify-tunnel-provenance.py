#!/usr/bin/env python3
"""Verify immutable source receipt and the finite reviewed Starter patch overlay."""
import hashlib
import json
from pathlib import Path


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise SystemExit('duplicate provenance JSON key')
        result[key] = value
    return result


root = Path(__file__).resolve().parents[1]
receipt_path = root / 'contracts/advanced/remotedialer-provenance.json'
source_receipt_sha = '2587f7d5fcf1248ee7449fe441e87aa7a3593e4dd2d86d8a84867dcf91653464'
if hashlib.sha256(receipt_path.read_bytes()).hexdigest() != source_receipt_sha:
    raise SystemExit('immutable source receipt changed')
receipt = json.loads(receipt_path.read_text(), object_pairs_hook=unique)
commit = '405d6e542a67555f04196eacc0b1cab51480a813'
version = 'v0.6.2-0.20261014155149-1e594259f9fc'
if receipt['sourceCommit'] != commit or receipt['upstreamVersion'] != version:
    raise SystemExit('unreviewed transport source')
expected = {entry['path']: entry['sha256'] for entry in receipt['files']}
if len(expected) != 23:
    raise SystemExit('source receipt inventory changed')
patch = json.loads((root / 'contracts/advanced/remotedialer-starter-patches.json').read_text(), object_pairs_hook=unique)
if set(patch) != {'format', 'sourceCommit', 'sourceReceiptSHA256', 'protocol', 'files', 'testCommands', 'evidenceLedger'}:
    raise SystemExit('unknown patch declaration fields')
if patch['format'] != 'starter-remotedialer-patches/v1' or patch['sourceCommit'] != commit or patch['sourceReceiptSHA256'] != source_receipt_sha or patch['protocol'] != 'starter-tunnel/2':
    raise SystemExit('unreviewed patch baseline/protocol')
allowed = {'client_dialer.go', 'connection.go', 'message.go', 'readbuffer.go', 'server.go',
           'session.go', 'session_serve.go', 'session_sync.go', 'wsconn.go', 'wsconn_patch_test.go',
           'starter_limits.go', 'window.go', 'starter_bounds_test.go', 'starter_socket_linux_test.go',
           'starter_handshake_test.go', 'starter_sync_causal_test.go', 'PATCHES-starter.md'}
seen = set()
modified = added = 0
for entry in patch['files']:
    if set(entry) != {'path', 'beforeSHA256', 'afterSHA256', 'reason'}:
        raise SystemExit('unknown patch file fields')
    name = entry['path']
    if name not in allowed or name in seen or entry['beforeSHA256'] != expected.get(name) or not entry['reason']:
        raise SystemExit('unreviewed patch file or source-before hash')
    seen.add(name)
    modified += name in expected
    added += name not in expected
    expected[name] = entry['afterSHA256']
if seen != allowed:
    raise SystemExit('missing reviewed patch inventory')
base = root / 'server/third_party/remotedialer'
if base.is_symlink():
    raise SystemExit('symlink transport root')
actual = {}
for path in base.rglob('*'):
    if path.is_symlink():
        raise SystemExit('symlink in transport')
    if path.is_file():
        actual[path.relative_to(base).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
if actual != expected:
    raise SystemExit('transport differs from exact reviewed source+patch hashes')
print(json.dumps({'sourceCommit': commit, 'upstreamVersion': version, 'baselineFiles': 23,
                  'unchangedBaselineFiles': 23-modified, 'patchedBaselineFiles': modified,
                  'newPatchFiles': added, 'protocol': patch['protocol'],
                  'sourceReceiptVerified': True, 'installedTreeSHA256Verified': True}))
