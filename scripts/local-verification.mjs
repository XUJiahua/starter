// Local advice never sets a GitHub output. Only the complete branch diff can
// select a smaller acceptance scope. A work-in-progress diff is useful for diagnostics.
import {execFileSync} from 'node:child_process'
import {fileURLToPath,pathToFileURL} from 'node:url'
import {realpathSync} from 'node:fs'
import {posix} from 'node:path'
import {requireNativeLinux} from './runtime-env/platform.mjs'
import {classify, docsPaths, parseLaneDirective, resolveJobs} from './ci-lanes.mjs'

const revision=/^[a-f0-9]{40}$/
const utf8=bytes=>new TextDecoder('utf-8',{fatal:true}).decode(bytes)
const git=(...args)=>utf8(execFileSync('git',['--no-replace-objects',...args],{
  stdio:['ignore','pipe','pipe'],maxBuffer:16*1024*1024
}))
const fields=data=>{
  if(!data)return []
  if(!data.endsWith('\0'))throw Error('truncated Git output')
  return data.slice(0,-1).split('\0')
}
const pages=new Map([
  ['web/src/view/starter/projects.vue','app'],
  ['web/src/view/starter/customers.vue','customers']
])
const presentation=new Set([
  'web/src/style/starter-application.scss','web/src/starter/format.js',
  'web/src/starter/page-title.js','web/src/starter/viewport.js','web/tests/unit/format.test.js',
  ...['ChangedMark','EmptyState','RecordTime','StatusBadge'].map(n=>'web/src/components/starter/'+n+'.vue')
])
const unitTests=new Set(['server/internal/starter/display/display_test.go','server/internal/starter/listquery/query_test.go'])
const full=reason=>({profile:'full',reason})
// The page allowlist covers text, spacing and values of static class names.
// Preserve bindings, directives, fields, script and event handlers byte for byte.
function pageShape(body){
  const [template,...scripts]=body.split(/(?=<script\b)/i)
  if(scripts.length!==1||!scripts[0].startsWith('<script setup>'))return null
  const tokens=/\{\{[\s\S]*?\}\}| class="[\w -]+"|"[^"]*"|'[^']*'|>[\s\p{L}\p{N}.,!?，。！？、-]+</gu
  return template.replace(tokens,token=>{
    if(token.startsWith(' class='))return ' class=""'
    return token.startsWith('>')?'><':token
  })+scripts[0]
}

function localImpact(base,head,paths){
  if(!paths.length)return full('empty-diff')
  if(paths.every(p=>docsPaths.includes(p))&&classify(base,head).lane==='docs')return {profile:'docs',reason:'ordinary-guides'}
  const ui=paths.every(p=>pages.has(p)||presentation.has(p))
  const unit=paths.every(p=>unitTests.has(p))
  if(!ui&&!unit)return full('mixed-high-risk-or-unknown')
  // Only modifications of existing, non-executable regular text files qualify.
  // Refuse new, renamed, deleted, symlinked or binary inputs on either side.
  const raw=fields(git('diff','--raw','--no-renames','--no-ext-diff','--ignore-submodules=none','-z',base,head))
  if(raw.length!==paths.length*2)return full('unexpected-diff')
  for(const [i,path] of paths.entries()){
    if(!/^:100644 100644 [a-f0-9]+ [a-f0-9]+ M$/.test(raw[i*2])||raw[i*2+1]!==path)
      return full('unexpected-change-type')
    const text=[base,head].map(rev=>git('show',rev+':'+path))
    if(text.some(body=>body.includes('\0')))return full('binary')
    if(pages.has(path)){
      const [before,after]=text.map(pageShape)
      if(!before||before!==after)return full('page-contract')
    }
  }
  if(unit)return {profile:'go-unit',reason:'isolated-unit-tests'}
  if(paths.some(p=>presentation.has(p)))return {profile:'web',reason:'shared-presentation'}
  const suites=['app','frontend-integration','presentation','product-experience','roles']
  if(paths.some(p=>pages.get(p)==='customers'))suites.push('customers')
  return {profile:'pages',reason:'business-pages',suites}
}

// Hints are deliberately independent of the acceptance allowlist. A PR diagnostic
// can be useful even for a change that needs the strictest local verification.
export function feedback(paths){
  const checks=new Set(['diff']),jobs=new Set()
  const add=(check,...ids)=>{checks.add(check);for(const id of ids)jobs.add(id)}
  for(const path of paths){
    if(docsPaths.includes(path))continue
    if(path.startsWith('web/')){
      add('web','frontend')
      if(/customers|attachments|members|provisioning|admin-boundary/.test(path)){
        for(const name of ['customers','attachments','members','provisioning','admin-boundary'])
          if(path.includes(name))jobs.add(name)
      }
      if(/identity|oidc|session|login/.test(path))jobs.add('keycloak')
    }else if(path.startsWith('server/')||path.startsWith('examples/')){
      add('go','backend')
      if(unitTests.has(path))add('unit')
      if(/identity|oidc|providers/.test(path))jobs.add('keycloak')
      if(/access|migrate|identity|projects|customers/.test(path))jobs.add('postgres')
      if(/generator|verifier/.test(path))jobs.add('generated')
    }else if(path.startsWith('scripts/')||path.startsWith('.github/')||/^AGENTS?\.md$/i.test(path)){
      add('wiring')
      if(/local-verification|verify\.sh|ci-lanes|ci-inventory|ci-stage-summary|require-starter-gates|preview-setup|workflows/.test(path))
        add('verification','fresh-verify')
      if(/preview|runtime-env|browser-apt/.test(path))add('preview','preview-manager')
      if(/fresh|ci-stage-summary/.test(path))add('transport','fresh-runtime')
    }else if(!path.endsWith('.md'))add('wiring')
    if(/tunnel|browser-apt|starteredge/.test(path))add('tunnel','tunnel','tunnel-oidc')
    if(/agent-native|edgeservice/.test(path))add('preview','agent-native')
    if(/delivery|artifact|release|^deploy\//.test(path))add('preview','delivery')
    if(/go\.(mod|sum)$|pnpm-lock|package\.json$/.test(path))jobs.add('dependencies')
  }
  const requested=[...jobs].sort()
  return {checks:[...checks].sort(),requested,jobs:resolveJobs(requested),
    directive:requested.length?'ci-lanes: '+requested.join(','):null,
    event:'pull_request',mergeEvidence:false}
}

function plan(){
  const head=git('rev-parse','--verify','HEAD^{commit}').trim()
  if(!revision.test(head))throw Error('a checked out commit is required')
  const dirty=fields(git('status','--porcelain=v1','--no-renames','--ignore-submodules=none','-z','--untracked-files=all'))
  // git status does not report paths hidden by skip-worktree or assume-unchanged.
  const hidden=fields(git('ls-files','-v','-z')).some(row=>/^[a-zS] /.test(row))
  const clean=!dirty.length&&!hidden
  let base=null,paths=[],impact=full('base-unavailable')
  try{
    const merge=git('merge-base','--all','refs/remotes/origin/main',head).trim()
    if(revision.test(merge)&&git('rev-parse','--is-shallow-repository').trim()==='false'){
      base=merge
      paths=fields(git('diff','--name-only','--no-renames','--no-ext-diff','--ignore-submodules=none','-z',base,head))
      impact=localImpact(base,head,paths)
    }
  }catch{impact=full('classification-unavailable')}
  const changes=dirty.length?dirty.map(row=>row.slice(3)):paths
  const quick=feedback(changes)
  if(!changes.length)quick.checks.push('wiring')
  const directive=parseLaneDirective(git('log','-1','--format=%B',head))
  return {format:'starter-local-plan/v1',head,base,clean,changedFiles:paths.length,
    local:clean?impact:full(hidden?'hidden-worktree-paths':'dirty-worktree'),quick:{...quick,scope:dirty.length?'working-tree':'branch'},
    headDiagnosticJobs:directive?resolveJobs(directive):[],requiresFinalCI:true,mergeEvidence:false}
}

function checkGuides({base,head}){
  const docs=classify(base,head)
  if(docs.lane!=='docs')throw Error('guide classification changed')
  for(const file of docs.files){
    const text=git('show',head+':'+file)
    for(const [,link]of text.matchAll(/\]\(([^)\s]+)\)/g)){
      if(/^(?:[a-z]+:|\/|#)/i.test(link))continue
      const relative=decodeURIComponent(link.split(/[?#]/)[0])
      const target=posix.normalize(posix.join(posix.dirname(file),relative))
      if(target.startsWith('../')||target==='..'||target.includes('\0'))throw Error('invalid guide link')
      try{git('cat-file','-e',head+':'+target)}catch{throw Error('missing link target in '+file)}
    }
  }
}

function main(){
  // Git hooks and parent commands may set an alternate worktree or index.
  // Never plan against one checkout and execute against another.
  for(const key of git('rev-parse','--local-env-vars').trim().split('\n')){
    if(key!=='GIT_NO_REPLACE_OBJECTS'&&Object.hasOwn(process.env,key))throw Error('remove Git repository overrides before local verification')
  }
  const root=realpathSync(fileURLToPath(new URL('../',import.meta.url)))
  if(realpathSync('.')!==root||realpathSync(git('rev-parse','--show-toplevel').trimEnd())!==root)
    throw Error('local verification requires the checked-out repository root')
  // Use the same object graph for classify() and all local commands.
  process.env.GIT_NO_REPLACE_OBJECTS='1'
  const [mode,...args]=process.argv.slice(2)
  const p=plan()
  if(mode==='--check-pin'){
    if(args.length!==3||!p.clean||args[0]!==p.head||args[1]!==String(p.base)||args[2]!==p.local.profile)
      throw Error('local verification source changed')
    return
  }
  const explicitCandidate=mode==='--local'&&args.length===2&&args[0]==='--candidate'
  if((args.length&&!explicitCandidate)||!['--plan','--quick','--local'].includes(mode))
    throw Error('invalid verification mode')
  if(mode==='--plan'){console.log(JSON.stringify(p,null,2));return}
  console.error(JSON.stringify(p))
  if(mode==='--local'){
    if(!p.clean||p.headDiagnosticJobs.length)throw Error('pin a clean final HEAD without ci-lanes first')
    // A confirmed SHA prevents accidental full runs, not premature freeze decisions.
    // The task owner records candidate readiness outside this checkout.
    if(p.local.profile==='full'||explicitCandidate){
      if(!explicitCandidate||!revision.test(args[1])||args[1]!==p.head)
        throw Error('use --quick and focused reproduction until ready; record the final candidate and run --local --candidate FULL_HEAD_SHA (must match current HEAD)')
    }
    if(p.local.profile==='docs')checkGuides(p)
    if(p.local.profile==='go-unit')requireNativeLinux()
  }
  // Only enums and Git object IDs cross the shell boundary. Never pass file
  // names or user-provided shell commands, and never source or eval the output.
  console.log([p.head,p.base??'null',p.local.profile,p.local.suites?.join(',')??'-',p.quick.checks.join(',')].join(' '))
}
if(process.argv[1]&&import.meta.url===pathToFileURL(process.argv[1]).href){
  try{main()}catch(error){
    console.error(error.cmd||error instanceof TypeError?'local verification could not read the checkout':error.message)
    process.exitCode=1
  }
}
