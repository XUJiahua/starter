#!/usr/bin/env python3
"""Retain license and notice texts for the actual Go release dependency closure."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys



def module_root(server, module):
    replacement = module.get('Replace')
    if not replacement:
        return Path(module['Dir']), None
    expected = Path(server).absolute() / 'third_party/remotedialer'
    if (module.get('Path') != 'github.com/rancher/remotedialer'
            or module.get('Version') != 'v0.6.2-0.20261014155149-1e594259f9fc'
            or replacement.get('Path') != './third_party/remotedialer'
            or replacement.get('Version') or replacement.get('Replace')
            or Path(replacement.get('Dir', '')).absolute() != expected
            or Path(module.get('Dir', '')).absolute() != expected
            or expected.is_symlink() or expected.parent.is_symlink()
            or expected.resolve() != expected):
        raise RuntimeError('unreviewed release module replacement')
    # Reuse the existing exact whole-tree provenance check; no replacement path,
    # mutable revision or extra file is accepted merely for carrying a license.
    subprocess.check_output([sys.executable, str(Path(server).parent / 'scripts/verify-tunnel-provenance.py')])
    provenance = Path(server).parent / 'contracts/advanced/remotedialer-provenance.json'
    patches = Path(server).parent / 'contracts/advanced/remotedialer-starter-patches.json'
    return expected, {'sourceReceiptSHA256': hashlib.sha256(provenance.read_bytes()).hexdigest(),
                      'patchReceiptSHA256': hashlib.sha256(patches.read_bytes()).hexdigest()}


def collect(server):
    raw = subprocess.check_output([
        'go', 'list', '-mod=readonly', '-deps', '-json',
        './cmd/starterd', './cmd/starterctl', './cmd/starteredge', './internal/starter/e2e/tunnel',
    ], cwd=server, text=True)
    decoder = json.JSONDecoder()
    modules = {}
    while raw.strip():
        value, end = decoder.raw_decode(raw.lstrip())
        raw = raw.lstrip()[end:]
        module = value.get('Module')
        if module and not module.get('Main'):
            modules[module['Path']] = module
    inventory, sections = [], []
    for name, module in sorted(modules.items()):
        root, patch_proof = module_root(server, module)
        texts = sorted(p for p in root.iterdir() if p.is_file() and not p.is_symlink()
                       and p.name.upper().startswith(('LICENSE', 'COPYING', 'NOTICE', 'COPYRIGHT')))
        if not any(p.name.upper().startswith(('LICENSE', 'COPYING')) for p in texts):
            raise RuntimeError('missing release dependency license: ' + name)
        item = {'module': name, 'version': module['Version'], 'texts': {}}
        if patch_proof is not None: item['reviewedLocalPatch'] = patch_proof
        for path in texts:
            data = path.read_bytes()
            item['texts'][path.name] = hashlib.sha256(data).hexdigest()
            sections.append('\n===== ' + name + '@' + module['Version'] + ' / ' + path.name + ' =====\n' + data.decode('utf-8'))
        inventory.append(item)
    return inventory, ''.join(sections)


def require_example_inventory(info, inventory):
    # The standalone example is built in another module. Check the linked
    # versions, including transitive dependencies, against retained texts.
    if info['Path'] != 'example.org/tunnel-issues':
        raise RuntimeError('unexpected shared example binary')
    covered = {(m['module'], m['version']) for m in inventory
               if m['texts'] and 'reviewedLocalPatch' not in m}
    for dep in info['Deps']:
        if dep.get('Replace') or (dep['Path'], dep['Version']) not in covered:
            raise RuntimeError('uncovered shared example dependency: ' + dep['Path'])


def main():
    out = Path(os.environ['STARTER_RELEASE_DIR'])
    server = Path(__file__).resolve().parents[1] / 'server'
    inventory, texts = collect(server)
    binary = (out / 'tunnel-issues').absolute()
    info = json.loads(subprocess.check_output(['go', 'version', '-m', '-json', str(binary)], cwd=server))
    require_example_inventory(info, inventory)
    # Fail rather than overwrite retained release evidence on repeated invocation.
    with (out / 'go-dependencies.json').open('x') as target:
        target.write(json.dumps({'format': 'starter-go-licenses/v1', 'dependencies': inventory}, indent=2) + '\n')
    with (out / 'THIRD-PARTY-GO-LICENSES.txt').open('x') as target:
        target.write(texts)
    print('retained Go release licenses and notices: ' + str(len(inventory)) + ' modules')


if __name__ == '__main__':
    main()
