#!/usr/bin/env python3
"""Installation tooling structural tests. Synthetic verifier report is NOT live policy evidence."""
import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[1]
FIXTURE = ROOT / 'scripts/fixtures/module-install/source'
spec = importlib.util.spec_from_file_location('installer', ROOT / 'scripts/module-install.py')
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)


class InstallationTest(unittest.TestCase):
    def test_valid_module_names_do_not_shadow_the_registry_or_javascript_keywords(self):
        for name in ('crud', 'strings', 'installed', 'resolve', 'declaration', 'class', 'index', 'registry'):
            with self.subTest(name=name):
                edits = installer.wiring(FIXTURE, name)
                alias = 'module' + name.capitalize()
                registry = edits['server/internal/starter/modules/registry.go'].decode()
                self.assertIn(f'{alias} "github.com/XUJiahua/starter/server/internal/starter/modules/{name}"', registry)
                self.assertIn(f'crud({alias}.Spec, {alias}.Record{{}}, {alias}.New, {alias}.Routes)', registry)
                frontend = edits['web/src/starter/modules/index.js'].decode()
                self.assertIn(f"import {alias} from './{name}/index.js'", frontend)
                self.assertIn(f'const installedModules = [\n  {alias},', frontend)

    def test_supported_wiring_matches_this_repository(self):
        # A downstream's installed wiring changes intentionally. Its pins still
        # describe the locked foundation, never the application's mutable files.
        context_spec = importlib.util.spec_from_file_location('verification_context', ROOT / 'scripts/verification-context.py')
        context = importlib.util.module_from_spec(context_spec)
        context_spec.loader.exec_module(context)
        identity = context.context(ROOT)
        for name, expected in installer.SUPPORTED_WIRING.items():
            data = ((ROOT / name).read_bytes() if identity['mode'] == 'foundation' else
                    subprocess.check_output(['git', 'show', identity['foundationCommit'] + ':' + name], cwd=ROOT))
            self.assertEqual(installer.digest(data), expected, name)

    def test_plan_patch_doctor_and_refusals(self):
        with tempfile.TemporaryDirectory(prefix='starter-install-test-') as temporary:
            base = Path(temporary)
            repo, candidate = base / 'repo', base / 'candidate'
            repo.mkdir()
            for name in installer.SUPPORTED_WIRING:
                path = repo / name
                path.parent.mkdir(parents=True, exist_ok=True)
                data = (FIXTURE / name).read_bytes()
                self.assertEqual(installer.digest(data), installer.SUPPORTED_WIRING[name])
                path.write_bytes(data)
            migration = repo / 'server/internal/starter/migrate/sql/0010_fixture.sql'
            migration.parent.mkdir(parents=True)
            migration.write_text('-- fixture only\n')
            subprocess.run(['git', 'init', '-q', str(repo)], check=True)
            def git(*args):
                return subprocess.check_output(['git', '-C', str(repo), *args])
            git('add', '.')
            git('-c', 'user.name=fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-qm', 'fixture')
            manifest = json.loads((ROOT / 'contracts/modules/workorders.json').read_text())
            manifest.update(name='qualitytasks', migration='0011_qualitytasks')
            input_path = base / 'manifest.json'
            input_path.write_text(json.dumps(manifest))
            subprocess.run(['go', 'run', './cmd/startergen', '-manifest', str(input_path), '-out', str(candidate)], cwd=ROOT / 'server', check=True)
            raw = (candidate / 'manifest.json').read_bytes()
            receipt = json.loads((candidate / 'bundle.json').read_text())
            state = bytearray(raw)
            for name, h in sorted(receipt['files'].items()):
                state.extend(name.encode() + b'\0' + h.encode() + b'\0')
            report = base / 'synthetic-report.json'
            report.write_text(json.dumps(dict(format='starter-verification/v2', moduleContract='starter-crud/v2', generator='startergen/v5', bundleFormat='starter-bundle/v5', module='qualitytasks', status='passed', expected=28, passed=28, roleExpected=14, rolePassed=14, queryExpected=12, queryPassed=12, checks=[dict(name=name,status='pass') for name in installer.CHECK_NAMES], roleChecks=[dict(name=name,status='pass') for name in installer.ROLE_CHECK_NAMES], queryChecks=[dict(name=name,status='pass') for name in installer.QUERY_CHECK_NAMES], candidateSha256=installer.digest(state), baselineCommit=git('rev-parse', 'HEAD').decode().strip())))
            valid_report = report.read_bytes()
            for mutation in ('old format', 'unknown field', 'missing check', 'skipped query', 'wrong module'):
                invalid = json.loads(valid_report)
                if mutation == 'old format': invalid['format'] = 'starter-verification/v1'
                if mutation == 'unknown field': invalid['grantEverything'] = True
                if mutation == 'missing check': invalid['checks'].pop()
                if mutation == 'skipped query': invalid['queryChecks'][0]['status'] = 'skip'
                if mutation == 'wrong module': invalid['module'] = 'other'
                report.write_text(json.dumps(invalid))
                with self.assertRaises(ValueError, msg=mutation): installer.candidate(candidate, report)
            report.write_bytes(valid_report)
            args = SimpleNamespace(repo=str(repo), candidate=str(candidate), verification=str(report), out=str(base / 'plan-a'))
            before = installer.source(repo)
            installer.plan(args)
            self.assertEqual(before, installer.source(repo))
            args.out = str(base / 'plan-b')
            installer.plan(args)
            for name in ('plan.json', 'installation.patch', 'pg-grant-review.sql'):
                self.assertEqual((base / 'plan-a' / name).read_bytes(), (base / 'plan-b' / name).read_bytes())
            doctor = SimpleNamespace(repo=str(repo), plan=str(base / 'plan-a/plan.json'))
            self.assertEqual(installer.doctor(doctor), 1)
            git('apply', '--check', str(base / 'plan-a/installation.patch'))
            git('apply', str(base / 'plan-a/installation.patch'))
            self.assertEqual(installer.doctor(doctor), 0)
            p = json.loads(Path(doctor.plan).read_text())
            valid_plan = Path(doctor.plan).read_bytes()
            for mutation in ('empty changes', 'foreign module', 'source hash', 'wiring hash'):
                invalid = json.loads(valid_plan)
                if mutation == 'empty changes': invalid['changes'] = []
                if mutation == 'foreign module': invalid['changes'][0]['path'] = 'server/internal/starter/modules/other/service.go'
                if mutation == 'source hash': invalid['sourceSha256'] = '0' * 64
                if mutation == 'wiring hash':
                    next(c for c in invalid['changes'] if c['kind'] == 'wiring')['after'] = '0' * 64
                Path(doctor.plan).write_text(json.dumps(invalid))
                with self.assertRaises(ValueError, msg=mutation): installer.doctor(doctor)
                Path(doctor.plan).write_bytes(valid_plan)
            # Every generated and wiring omission must fail, including SQL grant/config/frontend.
            for change in p['changes']:
                path = repo / change['path']
                data = path.read_bytes()
                path.write_bytes(b'')
                self.assertEqual(installer.doctor(doctor), 1, change['path'])
                path.write_bytes(data)
            # Routes and Catalog omissions independently cause diagnostic failure.
            path = repo / 'server/internal/starter/modules/registry.go'
            data = path.read_bytes()
            for fragment in (b'moduleQualitytasks.Routes', b'moduleQualitytasks.Spec', b'moduleQualitytasks.Record{}'):
                self.assertIn(fragment, data)
                path.write_bytes(data.replace(fragment, b''))
                self.assertEqual(installer.doctor(doctor), 1)
            path.write_bytes(data)
            git('add', '.')
            git('-c', 'user.name=fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-qm', 'install')
            # A report for another source and installed collisions are separately refused.
            with self.assertRaisesRegex(ValueError, 'source mismatch'):
                installer.plan(args)
            reported = json.loads(report.read_text())
            reported['baselineCommit'] = git('rev-parse', 'HEAD').decode().strip()
            report.write_text(json.dumps(reported))
            with self.assertRaisesRegex(ValueError, 'collides'):
                installer.plan(args)
            # Candidate byte tampering, extra path and symlink cannot be certified by old report.
            target = candidate / 'files' / next(iter(receipt['files']))
            data = target.read_bytes()
            target.write_bytes(data + b'\n')
            with self.assertRaises(ValueError):
                installer.candidate(candidate, report)
            target.write_bytes(data)
            extra = candidate / 'files/other-module.txt'
            extra.write_text('unsafe')
            with self.assertRaises(ValueError):
                installer.candidate(candidate, report)
            extra.unlink()
            target.unlink()
            target.symlink_to(report)
            with self.assertRaises(ValueError):
                installer.candidate(candidate, report)
            for path in ('../escape', '/etc/passwd', 'a/../b', 'a\\b', 'a//b'):
                with self.assertRaises(ValueError):
                    installer.safe(path)
            # Recognized anchors in an otherwise unknown source file are insufficient.
            path = repo / 'web/src/starter/modules/index.js'
            path.write_bytes((FIXTURE / path.relative_to(repo)).read_bytes() + b'\n// handwritten evolution\n')
            with self.assertRaisesRegex(ValueError, 'unknown public wiring'):
                installer.wiring(repo, 'newmodule')


if __name__ == '__main__':
    unittest.main()
