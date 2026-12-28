"""Exercise real git transport and real release verifier; no services or build mounts."""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

SOURCE=Path(__file__).resolve().parents[2]
spec=importlib.util.spec_from_file_location('ci_package',SOURCE/'scripts/ci-fresh-package.py')
package=importlib.util.module_from_spec(spec);spec.loader.exec_module(package)
class Preparation(unittest.TestCase):
 @classmethod
 def setUpClass(cls):
  # Use the same offline, non-executed Go programs as the release verifier tests.
  programs=tempfile.TemporaryDirectory(prefix='ci-transport-programs-');cls.addClassCleanup(programs.cleanup)
  cls.programs=Path(programs.name)
  cls.platform=json.loads(subprocess.check_output(['node','--input-type=module','-e',"""
   import {writeFileSync} from 'node:fs'
   import {join} from 'node:path'
   import {fixtureBytes,platform,foreign} from './scripts/tests/release-fixture.mjs'
   for(const name of ['starterd','starterctl'])writeFileSync(join(process.argv[1],name),fixtureBytes(name,'transport'))
   writeFileSync(join(process.argv[1],'foreign'),fixtureBytes('starterctl','transport',foreign))
   console.log(JSON.stringify(platform))
  """,str(cls.programs)],cwd=SOURCE))
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory(prefix='ci-preparation-');self.addCleanup(self.tmp.cleanup);self.dir=Path(self.tmp.name)
  self.root=self.dir/'root';self.root.mkdir();self.git('init','-q');self.git('config','user.name','CI fixture');self.git('config','user.email','fixture@example.invalid')
  (self.root/'base').write_text('public predecessor');self.git('add','.');self.git('commit','-qm','predecessor')
  (self.root/'base').write_text('public foundation');self.git('add','.');self.git('commit','-qm','foundation');self.base=self.git('rev-parse','HEAD')
  self.fixture=self.dir/'fixture';self.fixture.mkdir();self.repo=self.fixture/'application'
  subprocess.run(['git','clone','-q',str(self.root),str(self.repo)],check=True)
  (self.repo/'starter.base.json').write_text(json.dumps({'baseCommit':self.base}))
  (self.repo/'scripts').mkdir();(self.repo/'scripts/verification-context.py').write_text('print("fixture context")')
  self.git('add','.',cwd=self.repo);self.git('-c','user.name=CI','-c','user.email=ci@example.invalid','commit','-qm','application',cwd=self.repo)
  for path in self.repo.rglob('*'):
   if path.is_file() and '.git' not in path.relative_to(self.repo).parts:path.chmod(0o644)
  self.head=self.git('rev-parse','HEAD',cwd=self.repo);self.release=self.fixture/'release';self.release.mkdir()
  fingerprint=json.loads(subprocess.check_output(['node','--input-type=module','-e',f"import {{fingerprint}} from '{SOURCE}/scripts/runtime-env/source.mjs';console.log(JSON.stringify(await fingerprint(process.argv[1])))",str(self.repo)]))
  source={'format':'starter-source/v1','commit':self.head,'files':fingerprint['files'],'sourceHash':fingerprint['sourceHash'],'sourceDateEpoch':1,'dirty':False}
  names=['starterd','starterctl','assets.json','runtime-grants.sql','source.json','e2e-fixture.py','starter_fixture.py']
  for name in names:
   if name in ('starterd','starterctl'):shutil.copyfile(self.programs/name,self.release/name)
   else:(self.release/name).write_text(json.dumps(source) if name=='source.json' else 'public test fixture')
  self.manifest={'format':'starter-release/v1',**self.platform,'revision':self.head,'sourceDateEpoch':1,'sourceHash':source['sourceHash'],'buildId':'12345678-1234-1234-1234-123456789012','files':{n:package.digest(self.release/n) for n in names},'modes':{n:0o755 if n in ['starterd','starterctl'] else 0o644 for n in names}}
  (self.release/'manifest.json').write_text(json.dumps(self.manifest))
  report={'foundationCommit':self.base,'applicationCommit':self.head,'sourceHash':source['sourceHash'],'buildId':self.manifest['buildId'],'artifactSHA256':self.manifest['files']['starterd'],'installationPaths':[],'application':str(self.repo),'release':str(self.release)}
  (self.fixture/'report.json').write_text(json.dumps(report));(self.fixture/'private-key').write_text('MUST NOT CROSS')
  # Real verifier is copied as source tooling; transport root remains a tiny real Git repository.
  shutil.copytree(SOURCE/'scripts/runtime-env',self.root/'scripts/runtime-env');shutil.copyfile(SOURCE/'scripts/verify-artifact.mjs',self.root/'scripts/verify-artifact.mjs')
  self.out=self.dir/'package';self.invoke('pack',self.fixture)
 def git(self,*args,cwd=None):return subprocess.check_output(['git',*args],cwd=cwd or self.root,stderr=subprocess.PIPE).decode().strip()
 def invoke(self,command,fixture):
  with patch.object(package,'ROOT',self.root),patch.object(sys,'argv',['ci-fresh-package.py',command,'--fixture',str(fixture),'--out',str(self.out)]):package.main()
 def test_real_transport_roundtrip_and_no_private_state(self):
  self.assertFalse((self.out/'private-key').exists());target=self.dir/'restored';self.invoke('unpack',target)
  self.assertEqual(self.git('rev-parse','HEAD',cwd=target/'application'),self.head)
  self.assertEqual(self.git('rev-list','HEAD',cwd=target/'application'),self.git('rev-list','HEAD',cwd=self.repo))
  self.assertEqual((target/'release/starterd').stat().st_mode&0o777,0o755)
  self.assertEqual(json.loads((target/'report.json').read_text())['foundationCommit'],self.base)
 def test_foreign_program_rejected_even_with_updated_checksum(self):
  shutil.rmtree(self.out)
  control=self.release/'starterctl';shutil.copyfile(self.programs/'foreign',control)
  self.manifest['files']['starterctl']=package.digest(control)
  (self.release/'manifest.json').write_text(json.dumps(self.manifest))
  with tempfile.TemporaryFile(mode='w+') as errors,patch.object(sys,'stderr',errors):
   with self.assertRaises(subprocess.CalledProcessError) as rejected:self.invoke('pack',self.fixture)
  self.assertIn(b'release executable requires native',rejected.exception.stderr)
  self.assertFalse(self.out.exists())
 def test_shallow_preparation_rejected_before_publication(self):
  (self.repo/'.git/shallow').write_text(self.base+'\n');shutil.rmtree(self.out)
  unsafe=self.dir/'shallow.bundle';self.git('bundle','create',str(unsafe),'HEAD',cwd=self.repo)
  target=self.dir/'unsafe-clone';subprocess.run(['git','clone','--no-checkout',str(unsafe),str(target)],check=True,capture_output=True)
  self.git('checkout','--detach',self.head,cwd=target)
  # Depending on commit times, merge-base can stop at the foundation
  # without visiting its missing parent. Check that object directly.
  self.assertEqual(self.git('rev-parse','HEAD^',cwd=target),self.base)
  parent=self.git('rev-parse',self.base+'^')
  missing=subprocess.run(['git','cat-file','-e',parent],cwd=target,capture_output=True)
  self.assertNotEqual(missing.returncode,0,'shallow bundle must omit the foundation parent')
  with self.assertRaisesRegex(ValueError,'complete Git ancestry'):self.invoke('pack',self.fixture)
  self.assertFalse(self.out.exists())
 def test_corrupt_missing_extra_symlink_source_and_mode_rejected(self):
  original=(self.out/'release/starterd').read_bytes()
  (self.out/'release/starterd').write_bytes(b'corrupt')
  with self.assertRaises(AssertionError):self.invoke('unpack',self.dir/'bad1')
  (self.out/'release/starterd').unlink()
  with self.assertRaises(AssertionError):self.invoke('unpack',self.dir/'missing')
  (self.out/'release/starterd').write_bytes(original);(self.out/'unexpected').write_text('secret')
  with self.assertRaises(AssertionError):self.invoke('unpack',self.dir/'bad2')
  (self.out/'unexpected').unlink();(self.out/'release/starterd').unlink();(self.out/'release/starterd').symlink_to(self.release/'starterd')
  with self.assertRaises(ValueError):self.invoke('unpack',self.dir/'bad3')
  (self.out/'release/starterd').unlink();(self.out/'release/starterd').write_bytes(original);(self.out/'release/starterd').chmod(0o777)
  with self.assertRaises(AssertionError):self.invoke('unpack',self.dir/'bad4')
  (self.out/'release/starterd').chmod(0o644);p=self.out/'receipt.json';r=json.loads(p.read_text());r['foundationCommit']='0'*40;p.write_text(json.dumps(r))
  with self.assertRaises(AssertionError):self.invoke('unpack',self.dir/'bad5')
class StageLogging(unittest.TestCase):
 def test_stdin_reader_cannot_swallow_following_acceptance_command(self):
  with tempfile.TemporaryDirectory(prefix='ci-stage-stdin-') as directory:
   state=Path(directory);state.chmod(0o700)
   script=b"python3 -c 'import sys; sys.stdin.read()'\nprintf 'FOLLOWING_COMMAND_EXECUTED\\n'\n"
   result=subprocess.run(['bash','scripts/ci-step.sh'],input=script,cwd=SOURCE,env={**os.environ,'STARTER_PREVIEW_HOME':directory},capture_output=True)
   self.assertEqual(result.returncode,0)
   logs=list(state.glob('oracles/ci-stage-*/stage.log'));self.assertEqual(len(logs),1)
   self.assertIn(b'FOLLOWING_COMMAND_EXECUTED',logs[0].read_bytes())
   self.assertEqual((logs[0].parent/'stage.sh').stat().st_mode&0o777,0o600)
   self.assertEqual(hashlib.sha256((logs[0].parent/'stage.sh').read_bytes()).hexdigest(),hashlib.sha256(script).hexdigest())
   self.assertEqual(logs[0].stat().st_mode&0o777,0o600)

 def test_nonzero_stage_keeps_owned_private_log_without_disclosure(self):
  with tempfile.TemporaryDirectory(prefix='ci-stage-') as directory:
   state=Path(directory);state.chmod(0o700)
   result=subprocess.run(['bash','scripts/ci-step.sh'],input=b'echo PRIVATE_FIXTURE_VALUE; exit 7\n',cwd=SOURCE,env={**os.environ,'STARTER_PREVIEW_HOME':directory},capture_output=True)
   self.assertEqual(result.returncode,7);self.assertNotIn(b'PRIVATE_FIXTURE_VALUE',result.stdout+result.stderr)
   logs=list(state.glob('oracles/ci-stage-*/stage.log'));self.assertEqual(len(logs),1)
   self.assertIn(b'PRIVATE_FIXTURE_VALUE',logs[0].read_bytes());self.assertEqual(logs[0].stat().st_mode&0o777,0o600)
   stopped=subprocess.run(['bash','scripts/ci-step.sh'],input=b'false; echo MUST_NOT_EXECUTE\n',cwd=SOURCE,env={**os.environ,'STARTER_PREVIEW_HOME':directory},capture_output=True)
   self.assertEqual(stopped.returncode,1)
   self.assertTrue(all(b'MUST_NOT_EXECUTE' not in p.read_bytes() for p in state.glob('oracles/ci-stage-*/stage.log')))
class PublicStageSummary(unittest.TestCase):
 def test_failed_timing_stage_survives_private_command_wrapper(self):
  with tempfile.TemporaryDirectory(prefix='ci-summary-stage-') as directory:
   Path(directory).chmod(0o700)
   event={'format':'starter-stage/v1','event':'end','stage':'preview-tests','status':'failed','exitCode':7,'private':'DO_NOT_EXPORT'}
   command=('printf \'%s\\n\' \''+json.dumps(event)+'\'\nexit 7\n').encode()
   result=subprocess.run(['bash','scripts/ci-step.sh'],input=command,cwd=SOURCE,env={**os.environ,'STARTER_PREVIEW_HOME':directory},capture_output=True)
   self.assertEqual(result.returncode,7)
   self.assertEqual(json.loads(result.stdout.splitlines()[0]).get('failedStage'),'preview-tests')
   self.assertNotIn(b'DO_NOT_EXPORT',result.stdout+result.stderr)
 def test_failed_stage_rejects_unknown_names_malformed_records_and_success(self):
  spec=importlib.util.spec_from_file_location('stage_summary',SOURCE/'scripts/ci-stage-summary.py')
  stage=importlib.util.module_from_spec(spec);spec.loader.exec_module(stage)
  with tempfile.TemporaryDirectory(prefix='ci-summary-finite-') as directory:
   path=Path(directory)
   base={'format':'starter-stage/v1','event':'end','stage':'preview-tests','status':'failed','exitCode':1}
   for label in ['release-licenses','tunnel-http-demo']:
    (path/'stage.log').write_text(json.dumps({**base,'stage':label})+'\n')
    self.assertEqual(stage.summary(path,1).get('failedStage'),label)
   for change in [{'stage':'PRIVATE_TARGET'},{'event':'start'},{'status':'passed'},{'exitCode':0},{'format':'foreign'},{'stage':['preview-tests']}]:
    (path/'stage.log').write_text(json.dumps({**base,**change})+'\n')
    self.assertNotIn('failedStage',stage.summary(path,1))
   (path/'stage.log').write_text('not JSON\n'+json.dumps(base)+'\n'+json.dumps([])+'\n')
   self.assertEqual(stage.summary(path,1).get('failedStage'),'preview-tests')
   self.assertNotIn('failedStage',stage.summary(path,0))
 def test_real_assertion_failure_is_useful_bounded_and_private(self):
  with tempfile.TemporaryDirectory(prefix='ci-summary-') as directory:
   state=Path(directory);state.chmod(0o700)
   fixture=state/'failure.test.cjs'
   fixture.write_text("const test=require('node:test');const assert=require('node:assert/strict');test('private-password-cookie',()=>assert.equal('password-secret','cookie-secret'))")
   summary=state/'github-summary'
   command=f'node --test --test-reporter=tap {fixture}\nprintf MUST_NOT_EXECUTE\n'.encode()
   result=subprocess.run(['bash','scripts/ci-step.sh'],input=command,cwd=SOURCE,env={**os.environ,'STARTER_PREVIEW_HOME':directory,'GITHUB_STEP_SUMMARY':str(summary)},capture_output=True)
   self.assertEqual(result.returncode,1)
   public=result.stdout+result.stderr+summary.read_bytes()
   for secret in [b'password-secret',b'cookie-secret',b'private-password-cookie',b'MUST_NOT_EXECUTE']:
    self.assertNotIn(secret,public)
   report=json.loads(result.stdout.splitlines()[0])
   self.assertEqual(report['commandLine'],1);self.assertEqual(report['commandKind'],'node')
   self.assertIn('assertion',report['errorClasses']);self.assertEqual(report['tapCounts']['fail'],1)
   self.assertLess(len(public),2048)
   log=next(state.glob('oracles/ci-stage-*/stage.log'))
   self.assertIn(b'password-secret',log.read_bytes());self.assertNotIn(b'MUST_NOT_EXECUTE',log.read_bytes())
   self.assertEqual(log.stat().st_mode&0o777,0o600)
 def test_summary_failure_preserves_original_exit_and_unknown_command_does_not_leak(self):
  with tempfile.TemporaryDirectory(prefix='ci-summary-') as directory:
   Path(directory).chmod(0o700)
   result=subprocess.run(['bash','scripts/ci-step.sh'],input=b'PRIVATE_COOKIE_COMMAND\n',cwd=SOURCE,env={**os.environ,'STARTER_PREVIEW_HOME':directory,'GITHUB_STEP_SUMMARY':directory},capture_output=True)
   self.assertEqual(result.returncode,127);self.assertNotIn(b'PRIVATE_COOKIE_COMMAND',result.stdout+result.stderr)
   report=json.loads(result.stdout.splitlines()[0]);self.assertEqual(report['commandKind'],'other')
   self.assertIn('missing-dependency',report['errorClasses'])
 def _go_summary(self, output, summary_failure=False):
  directory=tempfile.TemporaryDirectory(prefix='ci-go-summary-');self.addCleanup(directory.cleanup)
  state=Path(directory.name);state.chmod(0o700)
  fixture=state/'raw-go-output.txt';fixture.write_bytes(output);fixture.chmod(0o600)
  summary=state/'github-summary'
  if summary_failure:summary.mkdir()
  command=('cat '+str(fixture)+'\nexit 1\n').encode()
  env={**os.environ,'STARTER_PREVIEW_HOME':str(state),'GITHUB_STEP_SUMMARY':str(summary)}
  result=subprocess.run(['bash','scripts/ci-step.sh'],input=command,cwd=SOURCE,env=env,capture_output=True)
  public=result.stdout+result.stderr+(b'' if summary_failure else summary.read_bytes())
  report=json.loads(result.stdout.splitlines()[0]) if result.stdout.splitlines() else None
  logs=list(state.glob('oracles/ci-stage-*/stage.log'))
  return result,report,public,fixture,logs
 def test_synthetic_go_failures_are_finite_classified_without_dynamic_identifiers(self):
  cases=[
   ('go-test-fail',b'=== RUN   TestKnown/SYNTHETIC_DYNAMIC_VALUE\n--- FAIL: TestKnown/SYNTHETIC_DYNAMIC_VALUE (0.01s)\n    secret_test.go:12: RAW_SECRET_OUTPUT DSN=postgres://starter:password-secret@127.0.0.1:5432/starter cookie=secret-cookie\nFAIL\tgithub.com/example/SYNTHETIC_PACKAGE_VALUE\t0.01s\n',[b'SYNTHETIC_DYNAMIC_VALUE',b'SYNTHETIC_PACKAGE_VALUE']),
   ('go-panic',b'panic: PRIVATE_PANIC_VALUE\n\ngoroutine 1 [running]:\nmain.SensitiveStack(/home/runner/private.go:9)\n',[b'PRIVATE_PANIC_VALUE']),
   ('go-race',b'WARNING: DATA RACE\nWrite at 0x00 by goroutine 7:\n  PRIVATE_RACE_STACK\n',[b'PRIVATE_RACE_STACK']),
   ('go-timeout',b'panic: test timed out after 10m0s\n\ngoroutine 1 [running]:\n',[b'goroutine 1']),
   ('go-build-fail',b'# github.com/example/SYNTHETIC_BUILD_PACKAGE\n./main.go:3:2: undefined: PRIVATE_BUILD_SYMBOL\nFAIL\tgithub.com/example/SYNTHETIC_BUILD_PACKAGE [build failed]\n',[b'SYNTHETIC_BUILD_PACKAGE',b'PRIVATE_BUILD_SYMBOL']),
  ]
  for expected,tail,identifiers in cases:
   with self.subTest(expected):
    result,report,public,fixture,logs=self._go_summary(tail)
    self.assertEqual(result.returncode,1)
    self.assertIsNotNone(report)
    self.assertIn(expected,report['errorClasses'])
    self.assertNotIn('goFailedTests',report);self.assertNotIn('goFailedPackages',report)
    for canary in [b'RAW_SECRET_OUTPUT',b'password-secret',b'secret-cookie',b'PRIVATE_PANIC_VALUE',b'PRIVATE_RACE_STACK',b'PRIVATE_BUILD_SYMBOL',b'/home/runner',b'secret_test.go',*identifiers]:
     self.assertNotIn(canary,public)
    self.assertEqual(len(logs),1);self.assertEqual(logs[0].stat().st_mode&0o777,0o600)
    self.assertIn(tail.splitlines()[0],logs[0].read_bytes())
  json_output=b'{"Action":"fail","Package":"github.com/example/SYNTHETIC_JSON_PACKAGE","Test":"TestKnown/SYNTHETIC_JSON_DYNAMIC_VALUE","Output":"PRIVATE_JSON_OUTPUT\\n"}\n{"Action":"fail","Package":"github.com/example/SYNTHETIC_JSON_PACKAGE"}\n'
  result,report,public,fixture,logs=self._go_summary(json_output)
  self.assertEqual(result.returncode,1)
  self.assertIn('go-test-fail',report['errorClasses'])
  self.assertNotIn('goFailedTests',report);self.assertNotIn('goFailedPackages',report)
  for canary in [b'PRIVATE_JSON_OUTPUT',b'SYNTHETIC_JSON_PACKAGE',b'SYNTHETIC_JSON_DYNAMIC_VALUE',b'TestKnown']:
   self.assertNotIn(canary,public)
 def test_truncated_go_output_keeps_head_failure_and_summary_failure_preserves_exit(self):
  head=b'--- FAIL: TestKnown/SYNTHETIC_HEAD_VALUE (0.01s)\nFAIL\tgithub.com/example/SYNTHETIC_HEAD_PACKAGE\t0.01s\n'
  tail=b'WARNING: DATA RACE\n' + (b'PRIVATE_TAIL_FILLER\n'*16000)
  result,report,public,fixture,logs=self._go_summary(head+tail)
  self.assertEqual(result.returncode,1)
  self.assertTrue(report['logTailTruncated'])
  self.assertIn('go-test-fail',report['errorClasses'])
  self.assertIn('go-race',report['errorClasses'])
  self.assertNotIn('goFailedTests',report);self.assertNotIn('goFailedPackages',report)
  self.assertNotIn(b'PRIVATE_TAIL_FILLER',public)
  self.assertNotIn(b'SYNTHETIC_HEAD_VALUE',public)
  self.assertLess(len(public),8192)
  failed,report,public,fixture,logs=self._go_summary(b'--- FAIL: TestKnown/SYNTHETIC_SUMMARY_VALUE (0.01s)\nFAIL\tgithub.com/example/SYNTHETIC_SUMMARY_PACKAGE\t0.01s\n',summary_failure=True)
  self.assertEqual(failed.returncode,1)
  self.assertIn('go-test-fail',report['errorClasses'])
  self.assertNotIn('goFailedTests',report);self.assertNotIn('goFailedPackages',report)
  self.assertNotIn(b'SYNTHETIC_SUMMARY_VALUE',failed.stdout+failed.stderr)
  self.assertIn(b'CI summary unavailable',failed.stdout+failed.stderr)
  self.assertFalse((Path(fixture.parent)/'github-summary').is_file())
 def test_passed_go_output_has_no_failure_classes_or_dynamic_identifiers(self):
  spec=importlib.util.spec_from_file_location('stage_summary_success',SOURCE/'scripts/ci-stage-summary.py')
  stage=importlib.util.module_from_spec(spec);spec.loader.exec_module(stage)
  with tempfile.TemporaryDirectory(prefix='ci-go-success-') as directory:
   path=Path(directory)
   (path/'stage.log').write_bytes(b'=== RUN   TestKnown/SYNTHETIC_SUCCESS_VALUE\n--- PASS: TestKnown/SYNTHETIC_SUCCESS_VALUE (0.01s)\nPASS\nok  \tgithub.com/example/SYNTHETIC_SUCCESS_PACKAGE\t0.01s\n')
   report=stage.summary(path,0)
   self.assertEqual(report['status'],'passed');self.assertEqual(report['errorClasses'],[])
   self.assertNotIn('goFailedTests',report);self.assertNotIn('goFailedPackages',report)
   public=json.dumps(report,sort_keys=True)
   self.assertNotIn('SYNTHETIC_SUCCESS_VALUE',public);self.assertNotIn('SYNTHETIC_SUCCESS_PACKAGE',public)

if __name__=='__main__':unittest.main()
