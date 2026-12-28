const entries = new Set(['dataReadable', 'dataCreatable', 'dataAccessible', 'manager', 'accessAdministration', 'account', 'platformAccounts', 'platformTenants', 'platformProviders', 'platformModules', 'platformAudit', 'tenantSettings', 'tenantAudit'])
const validPath = (path) => typeof path === 'string' && /^[a-z][a-z0-9-]*$/.test(path.split('/')[0]) && path.split('/').every((part) => /^[a-z][a-z0-9-]*$/.test(part) || /^:[a-z][A-Za-z0-9]*$/.test(part))
const icons = new Set(['Folder', 'Tickets', 'User', 'Paperclip', 'UserFilled', 'Box', 'Setting', 'OfficeBuilding', 'Key', 'Connection', 'Notebook'])
export function defineModule(module) {
  if (!/^[a-z][a-z0-9]*$/.test(module.id) || !Array.isArray(module.pages)) throw Error('非法模块声明')
  // Navigation group: business data pages or administration. Generated modules default to business.
  if (module.group !== undefined && !['business', 'admin'].includes(module.group)) throw Error('非法导航分组')
  for (const page of module.pages) {
    if (page.titles !== undefined && (!page.titles || typeof page.titles !== 'object' || Object.keys(page.titles).sort().join(',') !== 'en-US,zh-CN' || Object.values(page.titles).some(value => typeof value !== 'string' || !value.trim() || value.length > 120))) throw Error('页面标题翻译不完整')
    // Optional one-line workspace description in both languages.
    if (page.descriptions !== undefined && (!page.descriptions || typeof page.descriptions !== 'object' || Object.keys(page.descriptions).sort().join(',') !== 'en-US,zh-CN' || Object.values(page.descriptions).some(value => typeof value !== 'string' || !value.trim() || [...value].length > 120))) throw Error('非法页面说明')
    if (page.createShortcut !== undefined && page.createShortcut !== false) throw Error('createShortcut 只能为 false')
    if (page.sharedView !== undefined && (page.sharedView !== true || page.hidden || page.navOwner !== undefined)) throw Error('sharedView 只能声明在可见入口页')
    if (!validPath(page.path) || (page.hidden !== undefined && typeof page.hidden !== 'boolean') || !/^Starter[A-Za-z][A-Za-z0-9]*$/.test(page.name) || !page.title || !entries.has(page.entry) || !icons.has(page.icon) || typeof page.component !== 'function') throw Error('非法页面声明')
  }
  const names = new Set(); const paths = new Set()
  for (const page of module.pages) {
    const pathKey = page.path.replace(/:[a-z][A-Za-z0-9]*/g, ':param')
    if (names.has(page.name) || paths.has(pathKey)) throw Error('重复页面 name/path')
    names.add(page.name); paths.add(pathKey)
    if (page.navOwner !== undefined) {
      const owner = module.pages.find((item) => item.name === page.navOwner)
      if (!page.hidden || typeof page.navOwner !== 'string' || !owner || owner === page || owner.hidden || owner.navOwner !== undefined || owner.path.includes(':')) throw Error('非法导航归属：隐藏页只能属于同模块可见静态入口')
    }
  }
  return module
}
export function collectPages(modules) {
  const ids = new Set(); const names = new Set(); const paths = new Set()
  return modules.flatMap((m) => {
    defineModule(m)
    if (ids.has(m.id)) throw Error('重复模块 ID'); ids.add(m.id)
    return m.pages.map((p) => {
      const pathKey = p.path.replace(/:[a-z][A-Za-z0-9]*/g, ':param')
      if (names.has(p.name) || paths.has(pathKey)) throw Error('重复页面 name/path')
      names.add(p.name); paths.add(pathKey)
      // Opt-in shared view: an entry with sharedView and its hidden detail pages form one view, so
      // query changes and list <-> detail moves keep the view epoch. Such pages must reload on route
      // changes and discard stale reads themselves. Everything else starts a new view per URL.
      const owner = p.navOwner ? m.pages.find((item) => item.name === p.navOwner) : p
      return { ...p, module: m.id, group: m.group || 'business', view: owner.sharedView ? owner.name : '' }
    })
  }).sort((a, b) => a.order - b.order)
}
export function canEnter(page, context, tenant) {
  if (!context?.capabilities.enabledModules.includes(page.module)) return false
  if (page.entry === 'account') return true
  const scope = context.capabilities.spaces.find(space => tenant ? space.kind === 'tenant' && space.tenantId === tenant : space.kind === 'platform')
  if (page.entry.startsWith('platform')) return !tenant && !!scope?.actions.platform?.[page.entry.slice(8).toLowerCase() + '.read']
  const actions = scope?.actions[page.module] || {}
  if (page.entry === 'accessAdministration') return !!scope?.actions.roles?.read
  if (page.entry === 'tenantSettings') return !!scope?.actions.tenant?.read
  if (page.entry === 'tenantAudit') return !!scope?.actions.audit?.read
  return ({ dataReadable: !!actions.read, dataCreatable: !!actions.create, dataAccessible: !!(actions.read || actions.create), manager: !!actions.read })[page.entry] === true
}

export const navigationPages = (pages, context, tenant) => pages.filter((page) => !page.hidden && canEnter(page, context, tenant))

// Ownership affects location only; the routed page still passes its own entry check.
export function navigationLocation(pages, routeName, context, tenant) {
  const current = pages.find((page) => page.name === routeName)
  if (!current || !canEnter(current, context, tenant)) return { current, owner: null, activeName: '' }
  const owner = current.navOwner ? pages.find((page) => page.name === current.navOwner && page.module === current.module && !page.hidden && canEnter(page, context, tenant)) : null
  return { current, owner, activeName: owner?.name || (!current.hidden ? current.name : '') }
}

// Tenant or view changes start a new view epoch. Shared-view modules keep one view across query
// changes and list <-> detail moves; every other page is its own view per URL.
export function nextView(current, route, tenant) {
  const view = route.meta?.view || route.fullPath
  return { view, changed: current.view !== view || current.tenant !== tenant }
}

// Open-page tabs the context still allows; resolve maps a tab path to its route name.
export function allowedTabs(tabs, pages, context, resolve) {
  return tabs.filter((tab) => {
    const tenant = tab.key.slice(tab.key.lastIndexOf(':') + 1)
    const page = pages.find((item) => item.name === resolve(tab.fullPath))
    return !!page && canEnter(page, context, tenant)
  })
}

// Layout, local reconciliation and transfer are separate opt-ins. Adding a
// generated page or a column called "status" never grants a batch operation.
export function workspaceResolver(modules) {
  const byId = new Map()
  const fallback = Object.freeze({})
  const internal = new Set(['id', 'tenantId', 'ownerId', 'owner', 'version', 'createdAt', 'updatedAt'])
  for (const { id, workspace } of modules) {
    if (!workspace) continue
    const { transferFields, statusChange } = workspace
    if (transferFields !== undefined && (!Array.isArray(transferFields) || !transferFields.length ||
        transferFields.some(field => typeof field !== 'string' || !field || internal.has(field)) ||
        new Set(transferFields).size !== transferFields.length)) throw Error('请明确可导出的业务字段')
    if (statusChange !== undefined && (!transferFields?.includes('status') ||
        !Number.isSafeInteger(statusChange.limit) || statusChange.limit < 1 ||
        ['preview', 'plan', 'apply', 'label'].some(method => typeof statusChange[method] !== 'function'))) throw Error('批量状态操作声明不完整')
    byId.set(id, Object.freeze(workspace))
  }
  return module => byId.get(module) || fallback
}
