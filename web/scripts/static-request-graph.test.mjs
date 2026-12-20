import test from 'node:test'
import assert from 'node:assert/strict'
import { gzipSync } from 'node:zlib'
import { build, createLogger } from 'vite'

test('production route imports stay within the bounded gateway request budget', { timeout: 120000 }, async () => {
  const warnings = []
  const logger = createLogger('warn')
  for (const method of ['warn', 'warnOnce']) {
    const original = logger[method].bind(logger)
    logger[method] = (message, options) => { warnings.push(message); original(message, options) }
  }
  const built = await build({ mode: 'production', customLogger: logger, build: { write: false } })
  assert.ok(!warnings.some(message => /circular|cycle|execution order/i.test(message)), 'chunking must not introduce execution-order warnings')
  const output = (Array.isArray(built) ? built : [built]).flatMap(result => result.output)
  const chunks = new Map(output.filter(item => item.type === 'chunk').map(item => [item.fileName, item]))
  const entries = [...chunks.values()].filter(chunk => chunk.isEntry)
  assert.equal(entries.length, 1, 'one reviewed application entry required')
  const dynamic = new Set([...chunks.values()].flatMap(chunk => chunk.dynamicImports))
  assert.ok(dynamic.size >= 3, 'business routes must retain lazy entry points')

  function required(root) {
    const seen = new Set()
    function visit(name) {
      if (seen.has(name)) return
      const chunk = chunks.get(name)
      assert.ok(chunk, 'route dependency must be a local emitted chunk')
      seen.add(name)
      for (const imported of chunk.imports) visit(imported)
    }
    visit(root)
    return seen
  }
  const roots = [...new Set([...entries.map(chunk => chunk.fileName), ...dynamic])]
  const graphs = roots.map(root => ({
    root,
    requests: required(root).size,
    gzipBytes: [...required(root)].reduce((sum, name) => sum + gzipSync(chunks.get(name).code).length, 0)
  }))
  const maximum = Math.max(...graphs.map(graph => graph.requests))
  const entry = graphs.find(graph => graph.root === entries[0].fileName)
  console.log(JSON.stringify({
    kind: 'static-request-graph',
    emittedJS: chunks.size,
    lazyEntries: dynamic.size,
    maximumRequiredJS: maximum,
    entryRequiredJS: entry.requests,
    entryGzipBytes: entry.gzipBytes,
    totalEmittedGzipBytes: [...chunks.values()].reduce((sum, chunk) => sum + gzipSync(chunk.code).length, 0),
    maximumRouteGzipBytes: Math.max(...graphs.map(graph => graph.gzipBytes)),
    largestGzipChunk: Math.max(...[...chunks.values()].map(chunk => gzipSync(chunk.code).length))
  }))
  assert.ok(maximum <= 4, `route requires ${maximum} JS requests; leave room for CSS and live bootstrap APIs within eight gateway slots`)

  const eager = [...required(entries[0].fileName)].flatMap(name => chunks.get(name).moduleIds)
  assert.ok(!eager.some(id => id.replaceAll('\\', '/').includes('/src/view/starter/')), 'business pages must remain outside the initial login graph')
})
