"""License retention must not make arbitrary Go replacements acceptable."""
import hashlib
import importlib.util
import json
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
import unittest
from unittest import mock

ROOT=Path(__file__).resolve().parents[2]
spec=importlib.util.spec_from_file_location('licenses',ROOT/'scripts/go-release-licenses.py')
licenses=importlib.util.module_from_spec(spec);spec.loader.exec_module(licenses)

class ReplacementBoundary(unittest.TestCase):
    def test_standalone_example_requires_exact_linked_versions_and_texts(self):
        dep = {'Path': 'example.org/library', 'Version': 'v1.0.0'}
        info = {'Path': 'example.org/tunnel-issues', 'Deps': [dep]}
        row = {'module': dep['Path'], 'version': dep['Version'], 'texts': {'LICENSE': 'digest'}}
        licenses.require_example_inventory(info, [row])
        for change in [{'version': 'v2.0.0'}, {'texts': {}}, {'reviewedLocalPatch': {}}]:
            with self.assertRaises(RuntimeError):
                licenses.require_example_inventory(info, [{**row, **change}])
        dep['Replace'] = {'Path': '../other'}
        with self.assertRaises(RuntimeError):
            licenses.require_example_inventory(info, [row])

    def reviewed(self):
        return {'Path':'github.com/rancher/remotedialer','Version':'v0.6.2-0.20261014155149-1e594259f9fc','Dir':str(ROOT/'server/third_party/remotedialer'),'Replace':{'Path':'./third_party/remotedialer','Dir':str(ROOT/'server/third_party/remotedialer')}}
    def test_exact_local_patch_reuses_real_whole_tree_verification(self):
        root,proof=licenses.module_root(ROOT/'server',self.reviewed())
        self.assertEqual(root,ROOT/'server/third_party/remotedialer')
        self.assertEqual(proof['sourceReceiptSHA256'],'2587f7d5fcf1248ee7449fe441e87aa7a3593e4dd2d86d8a84867dcf91653464')
        self.assertEqual(len(proof['patchReceiptSHA256']),64)
    def test_foreign_replacements_and_other_versions_are_refused(self):
        for field,value in [('Path','example.invalid/arbitrary'),('Version','v1.0.0')]:
            item=self.reviewed();item[field]=value
            with self.assertRaisesRegex(RuntimeError,'unreviewed'):licenses.module_root(ROOT/'server',item)
        for field,value in [('Path','../unreviewed'),('Dir',str(ROOT/'server/internal')),('Version','v1.0.0'),('Replace',{'Path':'nested'})]:
            item=self.reviewed();item['Replace'][field]=value
            with self.assertRaisesRegex(RuntimeError,'unreviewed'):licenses.module_root(ROOT/'server',item)
    def test_changed_reviewed_tree_is_not_accepted_for_its_license(self):
        with mock.patch.object(licenses.subprocess,'check_output',side_effect=licenses.subprocess.CalledProcessError(1,['provenance'])):
            with self.assertRaises(licenses.subprocess.CalledProcessError):licenses.module_root(ROOT/'server',self.reviewed())
    def test_exact_reviewed_handshake_and_closed_tree_survive_license_verification(self):
        with tempfile.TemporaryDirectory(prefix='starter-license-proof-') as directory:
            root=Path(directory)
            for name in ['scripts/verify-tunnel-provenance.py',
                         'contracts/advanced/remotedialer-provenance.json',
                         'contracts/advanced/remotedialer-starter-patches.json']:
                target=root/name;target.parent.mkdir(parents=True,exist_ok=True)
                shutil.copy2(ROOT/name,target)
            base=root/'server/third_party/remotedialer'
            shutil.copytree(ROOT/'server/third_party/remotedialer',base)
            def verify():
                return subprocess.run([sys.executable,str(root/'scripts/verify-tunnel-provenance.py')],capture_output=True,text=True)
            self.assertEqual(verify().returncode,0)
            handshake=base/'starter_handshake_test.go';original=handshake.read_bytes()
            handshake.write_bytes(original+b'\n// synthetic tamper\n')
            result=verify();self.assertNotEqual(result.returncode,0)
            self.assertIn('transport differs from exact reviewed source+patch hashes',result.stderr)
            handshake.write_bytes(original)
            extra=base/'unreviewed_test.go';extra.write_text('// synthetic unknown file\n')
            result=verify();self.assertNotEqual(result.returncode,0)
            self.assertIn('transport differs from exact reviewed source+patch hashes',result.stderr)
            patch=root/'contracts/advanced/remotedialer-starter-patches.json'
            value=json.loads(patch.read_text())
            value['files'].append({'path':extra.name,'beforeSHA256':None,
                                  'afterSHA256':hashlib.sha256(extra.read_bytes()).hexdigest(),
                                  'reason':'synthetic self-declaration must not approve a new path'})
            patch.write_text(json.dumps(value))
            result=verify();self.assertNotEqual(result.returncode,0)
            self.assertIn('unreviewed patch file or source-before hash',result.stderr)

    def test_unreplaced_modules_keep_the_standard_inventory_path(self):
        path,proof=licenses.module_root(ROOT/'server',{'Path':'example.invalid/module','Dir':'/bounded/cache/module'})
        self.assertEqual(path,Path('/bounded/cache/module'));self.assertIsNone(proof)

if __name__=='__main__':unittest.main()
