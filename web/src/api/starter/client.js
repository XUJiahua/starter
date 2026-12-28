import axios from 'axios'
import { session } from '@/starter/session'
export const clientEvents = new EventTarget()
const transport = axios.create({ baseURL: import.meta.env.VITE_BASE_API, timeout: 30000 })
// Axios preserves responseType on failures. Decode only the small JSON
// refusal, never a file response or unbounded intermediary body.
async function accountRefused(data) {
  if (data instanceof Blob && data.size <= 4096) {
    try { data = JSON.parse(await data.text()) } catch { return false }
  }
  return data?.error?.key === 'account_changed'
}
export class StaleResponse extends Error { constructor() { super('响应所属视图已离开'); this.stale = true } }
// Deliberately never imports the legacy request singleton: no toast, redirect,
// credential writes or global error callbacks can run before epoch adjudication.
export default async function request(config) {
  // A temporary local session can perform exactly this protected operation
  // before the normal /me bootstrap, and only with its own account condition.
  const restricted = config.url === '/starter/auth/change-password' && config.method === 'post' && session.firstPasswordCondition()
  if (!config.publicRequest && !restricted && (!session.allowsRequests() || (!config.sessionOnly && session.state.status !== 'ready'))) throw new Error('会话正在变更或结果未知，请先重试退出或登录')
  const stamp = session.capture()
  const token = session.token()
  if (!session.credentialsCurrent(token)) throw new StaleResponse()
  const headers = { 'x-token': token, ...config.headers }
  // Bind all protected APIs by default. Initial context bootstrap and logout
  // can supply a condition before confirmation or after isolating the view.
  const match = restricted || (!config.publicRequest && session.state.status !== 'unconfirmed'
    ? session.accountCondition()
    : config.accountMatch)
  if (match) headers['If-Account-Match'] = match
  try {
    const response = await transport({ ...config, headers })
    if (!session.sameSession(stamp) || (!config.sessionOnly && !session.current(stamp))) throw new StaleResponse()
    if (!config.publicRequest && !config.sessionOnly) session.rotate(stamp, response.headers['new-token'])
    if (config.responseType === 'blob') return response
    if (response.data.code !== 0) throw Object.assign(new Error(response.data.msg || '请求失败'), { response })
    return response.data
  } catch (err) {
    const mismatch = match && err.response?.status === 412 && await accountRefused(err.response.data)
    if (!session.sameSession(stamp)) throw new StaleResponse()
    // A 401 belongs to the session even when its tenant/view was left.
    if (err.response?.status === 401 && !config.publicRequest) session.invalidate(stamp)
    else if (!session.sameSession(stamp) || (!config.sessionOnly && !session.current(stamp))) throw new StaleResponse()
    else if (mismatch) {
      session.rejectAccount(stamp)
      err.code = 'account_changed'
    } else if (!config.publicRequest && session.current(stamp)) {
      if (err.response?.status === 403) clientEvents.dispatchEvent(new Event('forbidden'))
      else if (!err.response || err.response.status === 503) clientEvents.dispatchEvent(new Event('unavailable'))
    }
    throw err
  }
}
