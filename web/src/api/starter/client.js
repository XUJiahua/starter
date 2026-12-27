import axios from 'axios'
import { session } from '@/starter/session'
export const clientEvents = new EventTarget()
const transport = axios.create({ baseURL: import.meta.env.VITE_BASE_API, timeout: 30000 })
// Both the hand-written customer API and the generated work order API use
// this transport. Bind collection, detail and mutation requests alike.
const workspacePath = /^\/starter\/tenants\/[^/]+\/(?:customers|workorders)(?:[/?]|$)/
export class StaleResponse extends Error { constructor() { super('响应所属视图已离开'); this.stale = true } }
// Deliberately never imports the legacy request singleton: no toast, redirect,
// credential writes or global error callbacks can run before epoch adjudication.
export default async function request(config) {
  if (!config.publicRequest && (!session.allowsRequests() || (!config.sessionOnly && session.state.status !== 'ready'))) throw new Error('会话正在变更或结果未知，请先重试退出或登录')
  const stamp = session.capture()
  const token = session.token()
  if (!session.credentialsCurrent(token)) throw new StaleResponse()
  const headers = { 'x-token': token, ...config.headers }
  const workspace = workspacePath.test(config.url)
  if (workspace) headers['If-Account-Match'] = session.accountCondition()
  try {
    const response = await transport({ ...config, headers })
    if (!session.sameSession(stamp) || (!config.sessionOnly && !session.current(stamp))) throw new StaleResponse()
    if (!config.publicRequest && !config.sessionOnly) session.rotate(stamp, response.headers['new-token'])
    if (config.responseType === 'blob') return response
    if (response.data.code !== 0) throw Object.assign(new Error(response.data.msg || '请求失败'), { response })
    return response.data
  } catch (err) {
    if (!session.sameSession(stamp)) throw new StaleResponse()
    // A 401 belongs to the session even when its tenant/view was left.
    if (err.response?.status === 401 && !config.publicRequest) session.invalidate(stamp)
    else if (!session.sameSession(stamp) || (!config.sessionOnly && !session.current(stamp))) throw new StaleResponse()
    if (!config.publicRequest && session.current(stamp)) {
      if (workspace && err.response?.status === 412 && err.response.data?.error?.key === 'account_changed') {
        session.rejectAccount(stamp)
        err.code = 'account_changed'
      } else if (err.response?.status === 403) clientEvents.dispatchEvent(new Event('forbidden'))
      else if (!err.response || err.response.status === 503) clientEvents.dispatchEvent(new Event('unavailable'))
    }
    throw err
  }
}
