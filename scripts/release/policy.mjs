import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { appendFileSync, readFileSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { fullJobNames } from '../ci-reuse.mjs'

const pattern = /^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(alpha|beta|rc)\.(0|[1-9]\d*))?$/
export function version(tag) {
  const match = pattern.exec(tag)
  assert(match && tag.length <= 110, 'expected vX.Y.Z or vX.Y.Z-{alpha,beta,rc}.N')
  const [,major,minor,patch,kind,serial] = match
  return { tag, major, minor, patch, kind, serial }
}

export function compare(a,b) {
  for (const key of ['major','minor','patch']) {
    const difference = BigInt(a[key]) - BigInt(b[key])
    if (difference) return Math.sign(Number(difference))
  }
  const order = ['alpha','beta','rc',undefined]
  return order.indexOf(a.kind) - order.indexOf(b.kind) || Number(BigInt(a.serial || 0) - BigInt(b.serial || 0))
}

export function previous(current, history) {
  return history.filter(v => (current.kind || !v.kind) && compare(v,current) < 0).sort(compare).at(-1)
}

// Evaluate each moving alias separately. Backports must never undo a newer publication.
export function aliases(current, history) {
  if (current.kind) return []
  const newer = history.filter(v => !v.kind && compare(v,current) > 0)
  const major = newer.filter(v => v.major === current.major)
  const result = []
  if (!major.some(v => v.minor === current.minor)) result.push(`v${current.major}.${current.minor}`)
  if (!major.length) result.push('v' + current.major)
  if (!newer.length) result.push('latest')
  return result
}

export const git = (...args) => execFileSync('git',args,{encoding:'utf8',maxBuffer:16*1024*1024}).trim()
export function api(path, ...args) {
  return JSON.parse(execFileSync('gh',['api','repos/' + process.env.GITHUB_REPOSITORY + '/' + path,...args],
    { encoding:'utf8', maxBuffer:16*1024*1024 }))
}

export function releases() {
  const rows = []
  for (let page=1; ; page++) {
    const batch = api('releases?per_page=100&page=' + page)
    rows.push(...batch)
    if (batch.length < 100) return rows
  }
}

export function history(rows) {
  return rows.filter(r => !r.draft && pattern.test(r.tag_name)
    && r.assets.some(a => a.name === 'release-manifest.json')).map(r => version(r.tag_name))
}

export function checkRef() {
  const {GITHUB_EVENT_NAME:event,GITHUB_REF:ref,GITHUB_REF_NAME:tag,GITHUB_SHA:sha} = process.env
  const current = version(tag)
  assert(event === 'push' && ref === 'refs/tags/' + tag, 'release requires a tag push')
  assert.equal(git('rev-parse','HEAD'),sha)
  assert.equal(git('rev-parse',ref+'^{commit}'),sha)
  const remote = api('git/ref/tags/' + tag)
  assert.equal(remote.object.sha,git('rev-parse',ref),'remote tag moved')
  git('merge-base','--is-ancestor',sha,'origin/main')
  return current
}

export function checkRun(run, jobs, sha, repository) {
  assert(run.path === '.github/workflows/ci.yaml' && run.head_repository?.full_name === repository
    && run.head_sha === sha && run.head_branch === 'main' && ['push','workflow_dispatch'].includes(run.event)
    && run.status === 'completed' && run.conclusion === 'success','expected successful main CI on the tagged SHA')
  // The merge lane verifies PR evidence. Publishing still needs actual
  // successful executions of the entire matrix on the tagged commit.
  for (const name of fullJobNames()) {
    assert(jobs.some(j => j.name === name && j.conclusion === 'success' && j.head_sha === sha),
      'missing main CI job ' + name)
  }
}

function validate() {
  const {GITHUB_EVENT_NAME:event,GITHUB_SHA:sha,GITHUB_REPOSITORY:repo,GITHUB_OUTPUT:output} = process.env
  if (event === 'workflow_dispatch') {
    appendFileSync(output,'version=0.0.0-rc.0\n')
    return
  }
  const payload = JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH,'utf8'))
  assert(payload.created && !payload.deleted && !payload.forced,'only newly created tags may publish')
  const current = checkRef()
  const {workflow_runs:runs} = api(`actions/workflows/ci.yaml/runs?head_sha=${sha}&branch=main&per_page=100`)
  for (const run of runs) {
    if (!['push','workflow_dispatch'].includes(run.event) || run.conclusion !== 'success') continue
    const {jobs} = api('actions/runs/' + run.id + '/jobs?per_page=100')
    if (jobs.some(j => j.name === 'docs' && j.conclusion === 'success' ||
      j.name === 'generated' && j.conclusion === 'skipped')) continue
    checkRun(run,jobs,sha,repo)
    appendFileSync(output,'version=' + current.tag.slice(1) + '\nci=' + run.id + '\n')
    console.log(`Validated ${current.tag} at ${sha} with https://github.com/${repo}/actions/runs/${run.id}`)
    return
  }
  throw Error('Full main CI required. Wait for success or dispatch Starter CI on this main SHA, then rerun the failed release jobs.')
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) validate()
