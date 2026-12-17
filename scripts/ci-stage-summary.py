"""Bounded classification, never a raw-log redactor or credential exporter."""
import json, os, re, sys
from pathlib import Path

VERIFY_STAGES=frozenset(['environment','backend-format','ci-wiring-tests','verification-tests',
    'preview-tests','module-install','frontend-install','test-state','lint-starter',
    'browser-check','backend','build','tunnel-components','e2e-dev-suites','generated'])
GO_IDENTIFIER=re.compile(r'^[A-Za-z0-9_./-]{1,200}$')
GO_TEST_FAIL=re.compile(r'^--- FAIL:\s+([^\s]+)\s+\(')
GO_PACKAGE_FAIL=re.compile(r'^FAIL[ \t]+([^\s]+)')
GO_BUILD_PACKAGE=re.compile(r'^# ([A-Za-z0-9_./-]+)(?: |$)')

def go_failure_identifiers(scan):
    tests,packages=[],[]
    def add(values,value):
        if isinstance(value,str) and GO_IDENTIFIER.fullmatch(value) and '..' not in value and value not in values and len(values)<8:
            values.append(value)
    for line in scan.splitlines():
        match=GO_TEST_FAIL.match(line)
        if match:add(tests,match.group(1))
        match=GO_PACKAGE_FAIL.match(line)
        if match:add(packages,match.group(1))
        match=GO_BUILD_PACKAGE.match(line)
        if match:add(packages,match.group(1))
        if line.startswith('{'):
            try:event=json.loads(line)
            except (ValueError,RecursionError):continue
            if isinstance(event,dict) and event.get('Action')=='fail':
                add(packages,event.get('Package'))
                add(tests,event.get('Test'))
    return tests,packages

def summary(directory, code):
    with (directory/'stage.log').open('rb') as log:
        log.seek(0, 2)
        size=log.tell()
        tail_limit=256*1024
        if size<=tail_limit:
            log.seek(0)
            scan=log.read(size).decode('utf-8',errors='replace')
        else:
            log.seek(0)
            head=log.read(tail_limit).decode('utf-8',errors='replace')
            log.seek(max(0,size-tail_limit))
            tail=log.read(tail_limit).decode('utf-8',errors='replace')
            # Keep the first failure/panic and the final result within bounded memory.
            scan=head+'\n'+tail
        tail=scan[-tail_limit:]
    classes=[name for name, pattern in [
        ('go-race',r'WARNING: DATA RACE|race detected during execution of test'),
        ('go-timeout',r'panic: test timed out after|timeout: test timed out|test timed out'),
        ('go-panic',r'^panic:'),
        ('go-test-fail',r'^--- FAIL:|^FAIL[ \t]|"Action"\s*:\s*"fail"'),
        ('go-build-fail',r'^# [A-Za-z0-9_./-]+\n[^\n]*\.go:\d+:\d+:|^FAIL[ \t][^\n]*\[build failed\]|^build failed'),
        ('assertion',r'AssertionError|ERR_ASSERTION|expect\('),
        ('timeout',r'TimeoutError|timed out|timeout exceeded'),
        ('missing-dependency',r'command not found|ModuleNotFoundError|ERR_MODULE_NOT_FOUND'),
        ('permission',r'Permission denied|EACCES'),
        ('syntax',r'SyntaxError|syntax error'),
    ] if re.search(pattern,scan,re.M)] if code else []
    location={}
    marker=directory/'failure.tsv'
    if marker.exists():
        line,kind=marker.read_text().strip().split('\t')
        if line.isdecimal() and kind in ['node','python3','bash','go','corepack','pnpm','git','other']:
            location={'commandLine':int(line),'commandKind':kind}
    counts={name:int(value) for name,value in re.findall(r'^# (tests|pass|fail|cancelled|skipped) ([0-9]{1,9})$',tail,re.M)}
    failed_stage={}
    if code:
        for line in tail.splitlines():
            try: event=json.loads(line)
            except (ValueError,RecursionError): continue
            if (isinstance(event,dict) and event.get('format')=='starter-stage/v1'
                and event.get('event')=='end' and event.get('status')=='failed'
                and type(event.get('exitCode')) is int and event['exitCode']!=0
                and isinstance(event.get('stage'),str) and event['stage'] in VERIFY_STAGES):
                failed_stage={'failedStage':event['stage']}
    result={'format':'starter-ci-stage/v1','status':'failed' if code else 'passed','exitCode':code,
            **location,**failed_stage,'errorClasses':classes or (['unclassified'] if code else []),
            'tapCounts':counts,'logTailTruncated':size>256*1024}
    if code and any(name.startswith('go-') for name in classes):
        tests,packages=go_failure_identifiers(scan)
        result.update(goFailedTests=tests,goFailedPackages=packages)
    return result

if __name__=='__main__':
    result=summary(Path(sys.argv[1]),int(sys.argv[2]))
    text=json.dumps(result,sort_keys=True)
    print(text)
    print('Raw diagnostics remain private on the runner; unavailable after runner destruction. Reproduce in a new owned environment for details.')
    if os.environ.get('GITHUB_STEP_SUMMARY'):
        with open(os.environ['GITHUB_STEP_SUMMARY'],'a') as output:
            output.write('\n```json\n'+text+'\n```\nRaw diagnostics remain runner-local and are lost when the runner is destroyed.\n')
