import { validRecordId } from '../records.js'

// Framework-independent authority for JavaScript credential and response effects.
export function createSessionController({ readToken, writeToken, changed = () => {} }) {
  const state = { sessionEpoch: 0, viewEpoch: 0, mode: readToken() ? 'local' : 'cookie', status: 'unconfirmed', accountChanged: false }
  let authentication = null
  let confirmedAccount = ''
  let logoutAccount = ''
  let observedToken = readToken()
  const saveToken = (token) => { writeToken(token); observedToken = readToken() }
  const capture = () => ({ sessionEpoch: state.sessionEpoch, viewEpoch: state.viewEpoch })
  // Another tab can replace the local credential before its storage event is
  // delivered. Never adopt that credential (or rotate/clear it) on an old view.
  const credentialsCurrent = (token = readToken()) => token === observedToken
  const sameSession = (stamp) => stamp.sessionEpoch === state.sessionEpoch && credentialsCurrent()
  const current = (stamp) => sameSession(stamp) && stamp.viewEpoch === state.viewEpoch
  const allowsRequests = () => ['unconfirmed', 'ready', 'unavailable'].includes(state.status)
  const accountChanged = () => Object.assign(new Error('当前账号已变化，请刷新后重试'), { code: 'account_changed' })
  function isolate(status, changedAccount = false) {
    if (status !== 'auth-changing') logoutAccount = ''
    confirmedAccount = ''
    state.accountChanged = changedAccount
    state.sessionEpoch++
    state.viewEpoch++
    state.status = status
    changed(state)
  }
  function invalidate(stamp) {
    if (!sameSession(stamp)) return false
    saveToken('')
    isolate('expired')
    return true
  }
  // A mismatch belongs to this tab's old view. The new credentials can
  // already be in use elsewhere, so do not clear them or send a logout.
  function rejectAccount(stamp) {
    if (!sameSession(stamp)) return false
    isolate('expired', true)
    return true
  }
  function accountCondition() {
    if (!['ready', 'unavailable'].includes(state.status) || !confirmedAccount || !credentialsCurrent()) throw accountChanged()
    return confirmedAccount
  }
  function rotate(stamp, token) {
    if (!sameSession(stamp) || state.mode !== 'local' || !token) return false
    if (token !== readToken()) {
      saveToken(token)
      state.sessionEpoch++
      changed(state)
    }
    return true
  }
  // A failed/timeout Cookie mutation may have executed remotely. Keep auth locked
  // until an explicit retry resolves it; never queue a replacement login behind it.
  async function runAuthentication(operation, action = 'authenticate') {
    if (authentication || state.status === 'redirecting' || (state.status === 'auth-unknown' && action !== 'recoverLogout')) throw new Error('认证变更结果未知或仍在进行，请先重试退出')
    if (!credentialsCurrent()) throw accountChanged()
    // Logout recovery still refers to the original account, even after the
    // view is isolated. A timeout must never turn it into a blind logout.
    logoutAccount = confirmedAccount || logoutAccount
    isolate('auth-changing')
    let stamp = capture()
    authentication = Promise.resolve().then(() => operation({
      accountMatch: logoutAccount,
      logoutConfirmed() {
        if (!sameSession(stamp)) throw new Error('认证操作已过时')
        logoutAccount = ''
        saveToken(''); state.mode = 'cookie'; state.sessionEpoch++; stamp = capture(); changed(state)
      }
    }))
    try {
      const result = await authentication
      if (!sameSession(stamp)) throw new Error('认证操作已过时')
      logoutAccount = ''
      if (result?.token) {
        saveToken(result.token); state.mode = 'local'
        if (validRecordId(result.accountId)) confirmedAccount = 'local:gva:' + result.accountId
      }
      else { saveToken(''); state.mode = 'cookie' }
      state.sessionEpoch++
      state.status = result?.external ? 'redirecting' : result?.nextAction === 'changePassword' ? 'password-change' : 'unconfirmed'
      return result
    } catch (err) {
      if (stamp.sessionEpoch === state.sessionEpoch) {
        state.status = action === 'authenticate' && !logoutAccount && err.response && credentialsCurrent() ? 'unconfirmed' : 'auth-unknown'
        if (!credentialsCurrent()) throw accountChanged()
      }
      throw err
    }
    finally { authentication = null; changed(state) }
  }
  // The server already revoked the password session. A failed cleanup, including
  // a gateway response, must lead to the same explicit logout recovery as a timeout.
  function endRevokedSession(operation) {
    return runAuthentication(async signal => { await operation(signal) }, 'endRevokedSession')
  }
  // Recovery can only end the uncertain session. It cannot accept credentials or
  // start SSO, and even a known server refusal must leave authentication locked.
  async function recoverLogout(operation) {
    if (state.status !== 'auth-unknown') throw new Error('当前没有需要恢复的未知会话')
    return runAuthentication(async signal => { await operation(signal); signal.logoutConfirmed() }, 'recoverLogout')
  }
  return { state, capture, credentialsCurrent, sameSession, current, invalidate, rejectAccount, accountCondition, rotate, authenticate: (operation) => runAuthentication(operation), endRevokedSession, recoverLogout,
    firstPasswordCondition() {
      return state.status === 'password-change' && state.mode === 'local' && credentialsCurrent() ? confirmedAccount : ''
    },
    loginCondition() {
      return ['unconfirmed', 'password-change'].includes(state.status) && credentialsCurrent() ? confirmedAccount : ''
    },
    suspend() {
      if (state.status === 'ready') { state.status = 'unavailable'; changed(state) }
    },
    changeView() { state.viewEpoch++; changed(state) },
    reconcile() {
      // A storage or focus event is never confirmation of a failed logout.
      if (authentication || !allowsRequests()) return false
      const token = readToken()
      if (credentialsCurrent(token)) return false
      observedToken = token; state.mode = token ? 'local' : 'cookie'; isolate('unconfirmed'); return true
    },
    allowsRequests,
    token: readToken,
    confirm({ authentication, principal }) {
      confirmedAccount = authentication + ':' + principal.subject
      state.status = 'ready'; changed(state)
    }
  }
}
