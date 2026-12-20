// Bounded owned operator request directly to an edge RP's real TLS front.
// The canonical owned hostname supplies SNI/Host verification while only the
// verified owned edge interface supplies lookup; old RP cookie stays in memory
// and is never journaled, logged, or returned as evidence.
import * as https from 'node:https'
import * as fs from 'node:fs/promises'
import {join} from 'node:path'

export async function operatorRPRequest(resources, { key, path, cookie, origins } = {}) {
  if (key !== 'b' || path !== '/api/starter/me') return { reachedRp: false, ownedTlsPeer: false, status: null, error: 'unreviewed_rp_request' }
  if (typeof cookie !== 'string' || !/^__Host-starter_oidc=[A-Za-z0-9_-]{43}$/.test(cookie)) return { reachedRp: false, ownedTlsPeer: false, status: null, error: 'invalid_rp_cookie' }
  const d = resources.d
  const ref = d.tunnel.containers.find(item => item.key === 'edge-tls-' + key)
  const network = d.tunnel.networks.find(item => item.key === 'edge-' + key)
  if (!ref || !network || !origins?.[key]) return { reachedRp: false, ownedTlsPeer: false, status: null, error: 'owned_rp_missing' }
  const actual = await resources.inspectContainer(ref)
  if (!actual.State.Running) return { reachedRp: false, ownedTlsPeer: false, status: null, error: 'rp_front_stopped' }
  const endpoint = (await resources.endpoints(ref)).find(item => item.networkId === network.id)
  if (!endpoint) return { reachedRp: false, ownedTlsPeer: false, status: null, error: 'rp_endpoint_missing' }
  const ca = await fs.readFile(join(d.root, 'private/tunnel/operator/certificates/edge-' + key + '/ca.crt'))
  const host = new URL(origins[key]).host
  const sni = 'app-' + key + '.internal'
  const lookup = (hostname, settings, callback) => {
    if (hostname !== sni) return callback(new Error('RP hostname mismatch'))
    callback(null, settings.all ? [{ address: endpoint.ipv4, family: 4 }] : endpoint.ipv4, settings.all ? undefined : 4)
  }
  const agent = new https.Agent({ ca, lookup, keepAlive: false, rejectUnauthorized: true, servername: sni })
  try {
    return await new Promise(resolve => {
      let settled = false
      const finish = value => { if (!settled) { settled = true; resolve(value) } }
      const request = https.request('https://' + sni + ':8444' + path, {
        method: 'GET',
        headers: { Host: host, Cookie: cookie },
        agent, lookup, servername: sni, signal: AbortSignal.timeout(5000)
      }, response => {
        if (!response.socket.authorized || response.socket.remoteAddress !== endpoint.ipv4) {
          request.destroy()
          finish({ reachedRp: false, ownedTlsPeer: false, status: null, error: 'rp_peer_mismatch' })
          return
        }
        const parts = []
        let size = 0
        response.on('data', part => {
          size += part.length
          if (size > 2 * 1024 * 1024) {
            request.destroy()
            finish({ reachedRp: false, ownedTlsPeer: false, status: null, error: 'rp_response_limit' })
          } else parts.push(part)
        })
        response.on('error', () => finish({ reachedRp: false, ownedTlsPeer: false, status: null, error: 'rp_response_failed' }))
        response.on('end', () => {
          let body = null
          try { const raw = Buffer.concat(parts); body = raw.length ? JSON.parse(raw.toString()) : null } catch { body = null }
          finish({ reachedRp: true, ownedTlsPeer: true, status: response.statusCode, body })
        })
      })
      request.on('error', () => finish({ reachedRp: false, ownedTlsPeer: false, status: null, error: 'rp_transport_or_tls_failed' }))
      request.end()
    })
  } finally { agent.destroy() }
}
