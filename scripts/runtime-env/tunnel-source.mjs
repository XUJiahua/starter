// Finite fixture inputs from the exact artifact's existing suite checkout.
// No source-path option, release-adjacent guess, current-cwd fallback or hook.
import * as fs from 'node:fs/promises'
import {isAbsolute} from 'node:path'
import {run,fail} from './core.mjs'
import {verifyFrozen} from './source.mjs'
export const tunnelFixtureFiles=Object.freeze([
 ...['postgres17','keycloak26','playwright161'].flatMap(name=>['index','amd64-manifest','config','arm64-manifest','arm64-config'].map(file=>'contracts/advanced/'+name+'/'+file+'.json')),
 'scripts/runtime-env/platform.mjs','scripts/runtime-env/fetch-trusted.mjs','scripts/runtime-env/browser-apt-verify.cjs',
 'server/internal/starter/e2e/keycloak/realm.json','server/internal/starter/e2e/keycloak/clients.json'
])
export async function verifyTunnelSource(root,source){
 if(!isAbsolute(root)||await fs.realpath(root)!==root)fail('tunnel fixture source must be an exact ordinary checkout')
 if(!/^[a-f0-9]{40}$/.test(source.commit)||(await run('git',['rev-parse','HEAD'],{cwd:root})).toString().trim()!==source.commit||(await run('git',['status','--porcelain'],{cwd:root})).length)fail('tunnel fixture Source commit or clean state differs from artifact')
 for(const path of tunnelFixtureFiles)if(source.files.filter(file=>file.path===path).length!==1)fail('artifact lacks required finite tunnel source file')
 // Includes every consumed file's exact SHA and mode, before any Docker action.
 await verifyFrozen(root,source)
 return {commit:source.commit,sourceHash:source.sourceHash,classification:'verified artifact suite checkout',files:tunnelFixtureFiles}
}
