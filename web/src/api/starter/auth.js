import request from '@/api/starter/client'
import { session } from '@/starter/session'
export const getStarterProviders = () => request({ url: '/starter/auth/providers', method: 'get', publicRequest: true, sessionOnly: true })
export const endStarterSession = ({ accountMatch } = {}) => request({ url: '/starter/auth/logout', accountMatch, method: 'post', sessionOnly: true, publicRequest: true })
export const beginUnifiedLogout = () => request({ url: '/starter/auth/logout/unified', method: 'post', sessionOnly: true })
export const passwordLogin = (data) => session.authenticate(async signal => {
  await endStarterSession(signal)
  signal.logoutConfirmed()
  const result = await request({ url: '/base/login', method: 'post', data, publicRequest: true, sessionOnly: true })
  return result.data
})
