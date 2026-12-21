import {run,fail} from './core.mjs'
export const suites = Object.freeze({
 tunnel:{file:'tunnel',layer:'isolated-tunnel-e2e',kind:'artifact'},
 'tunnel-shared':{file:'tunnel-shared',layer:'isolated-tunnel-shared-e2e',kind:'artifact'},
 'tunnel-oidc':{file:'tunnel-oidc',layer:'isolated-tunnel-oidc-e2e',kind:'artifact'},
 'tunnel-shared-oidc':{file:'tunnel-shared-oidc',layer:'isolated-tunnel-shared-oidc-e2e',kind:'artifact'},
 app:{file:'starter',layer:'live-e2e',kind:'dev-fixture'},
 'frontend-integration':{file:'application',layer:'frontend-integration',kind:'dev-fixture'},
 presentation:{file:'presentation',layer:'frontend-integration',kind:'dev-fixture'},
 roles:{file:'roles',layer:'live-e2e',kind:'dev-fixture'},
 members:{file:'members',layer:'live-e2e',kind:'dev-fixture'},
 attachments:{file:'attachments',layer:'live-e2e',kind:'dev-fixture'},
 'product-experience':{file:'product-experience',layer:'live-e2e',kind:'dev-fixture'},
 customers:{file:'customers',layer:'live-e2e',kind:'dev-fixture'},
 provisioning:{file:'provisioning',layer:'live-e2e',kind:'dev-fixture'},
 workorders:{file:'generated',layer:'live-e2e',kind:'dev-fixture'},
 'admin-boundary':{file:'admin-boundary',layer:'live-e2e',kind:'dev-fixture'},
 oidc:{file:'oidc',layer:'oidc-e2e',kind:'dev-fixture'},
 'oidc-embedded':{file:'oidc',layer:'embedded-strict-tls-e2e',kind:'artifact'},
 'module-quality':{file:'module-quality',layer:'embedded-e2e',kind:'artifact'},
 embedded:{file:'delivery',layer:'embedded-e2e',kind:'artifact'},
 downstream:{file:'fresh-application',layer:'downstream-e2e',kind:'artifact'},
 smoke:{file:null,layer:'probe',kind:'artifact'}
})
export function selectSuites(raw) {
 if(typeof raw!=='string'||!raw.length)throw new Error('explicit nonempty --suite required')
 const result=raw.split(',')
 if(new Set(result).size!==result.length||result.some(s=>!Object.hasOwn(suites,s)&&!/^module:[a-z][a-z0-9]{1,30}$/.test(s)))throw new Error('unknown, empty or duplicate suite')
 return result
}

export async function moduleSuite(repository,commit,suite){
 const module=suite.slice(7),path='web/tests/modules/'+module+'/suite.json'
 let raw;try{raw=await run('git',['show',commit+':'+path],{cwd:repository})}catch{fail('unknown module suite at pinned source: '+suite)}
 if(raw.length>65536)fail('module suite too large')
 const declaration=JSON.parse(raw)
 if(declaration.format!=='starter-module-suite/v1'||declaration.module!==module||!Array.isArray(declaration.files)||!declaration.files.length||new Set(declaration.files).size!==declaration.files.length||declaration.files.some(name=>!/^[-a-z0-9]+\.spec\.js$/.test(name))||Object.keys(declaration).some(key=>!['format','module','files'].includes(key)))fail('invalid finite module suite declaration')
 const files=declaration.files.map(name=>'modules/'+module+'/'+name)
 for(const file of [...files,'modules/'+module+'/fixture.json']){const entry=(await run('git',['ls-tree',commit,'--','web/tests/'+file],{cwd:repository})).toString();if(!/^100644 blob /.test(entry))fail('module suite files must be committed ordinary files')}
 return {module,files,layer:'embedded-e2e',kind:'artifact'}
}

// Lowercase hex is reversible and collision-safe even on case-insensitive/NTFS artifact stores.
export function suiteDirectory(suite){
 const names=selectSuites(suite);if(names.length!==1)fail('one suite required for an evidence directory')
 return 'suite-'+Buffer.from(suite,'utf8').toString('hex')
}
export function suiteFromDirectory(directory){
 if(typeof directory!=='string'||!/^suite-(?:[a-f0-9]{2}){1,128}$/.test(directory))fail('invalid encoded suite directory')
 const suite=Buffer.from(directory.slice(6),'hex').toString('utf8')
 if(suiteDirectory(suite)!==directory)fail('noncanonical suite directory')
 return suite
}
