import { test } from 'node:test'
import assert from 'node:assert/strict'
import { defineModule, collectPages, canEnter, navigationPages } from '../../src/starter/modules/registry.js'
const page = { name: 'StarterWidgets', path: 'widgets', title: '组件', icon: 'Box', entry: 'dataAccessible', component: () => {} }
const module = { id: 'widgets', pages: [page] }
test('reject duplicate registrations and unsafe declarations', () => {
  assert.throws(() => collectPages([module, module]))
  for (const value of [{ path: '../x' }, { entry: 'admin' }, { icon: 'Unknown' }, { component: '/remote.vue' }]) assert.throws(() => defineModule({ ...module, pages: [{ ...page, ...value }] }))
})
test('navigation uses final effective actions, never membership or manager hints', () => {
  for (const readScope of ['none', 'own', 'tenant']) for (const createScope of ['none', 'own']) {
    const actions = { ...(readScope === 'none' ? {} : { read: readScope }), ...(createScope === 'none' ? {} : { create: createScope }) }
    const context = { memberships: [{ tenantId: 'a', readScope: 'tenant', writeScope: 'tenant' }], capabilities: { enabledModules: ['widgets'], managedTenants: ['a'], namespaces: [{ namespace: { id: 'tenant:a', kind: 'tenant', tenantId: 'a' }, actions: { widgets: actions } }] } }
    assert.equal(canEnter({ ...page, module: 'widgets' }, context, 'a'), readScope !== 'none' || createScope !== 'none')
    assert.equal(canEnter({ ...page, module: 'widgets', entry: 'dataReadable' }, context, 'a'), readScope !== 'none')
    assert.equal(canEnter({ ...page, module: 'widgets', entry: 'dataCreatable' }, context, 'a'), createScope !== 'none')
    assert.equal(canEnter({ ...page, module: 'widgets' }, context, 'b'), false)
    context.capabilities.enabledModules = []; assert.equal(canEnter({ ...page, module: 'widgets' }, context, 'a'), false)
  }
})
test('zero-data manager and platform without tenant retain independent management navigation', () => {
  const context = { memberships: [{ tenantId: 'a', readScope: 'none', writeScope: 'none' }], capabilities: { enabledModules: ['members', 'widgets', 'access'], namespaces: [{ namespace: { id: 'tenant:a', kind: 'tenant' }, actions: { members: { read: 'tenant' } } }, { namespace: { id: 'platform', kind: 'platform' }, actions: { accessplatform: { 'roles.read': 'platform' } } }] } }
  assert.equal(canEnter({ ...page, module: 'members', entry: 'manager' }, context, 'a'), true)
  assert.equal(canEnter({ ...page, module: 'widgets' }, context, 'a'), false)
  context.memberships = []
  assert.equal(canEnter({ ...page, module: 'access', entry: 'accessAdministration' }, context, ''), true)
  assert.equal(canEnter({ ...page, module: 'members', entry: 'manager' }, context, ''), false)
})

test('hidden detail routes retain explicit entry checks without becoming navigation links', () => {
 const details={...page,name:'StarterWidgetDetails',path:'widgets/:id',hidden:true,entry:'dataReadable'}
 const registered=collectPages([{...module,pages:[page,details]}])
 const context={memberships:[{tenantId:'a',readScope:'own',writeScope:'none'}],capabilities:{enabledModules:['widgets'],namespaces:[{namespace:{id:'tenant:a'},actions:{widgets:{read:'own'}}}]}}
 assert.equal(registered.length,2);assert.equal(navigationPages(registered,context,'a').length,1)
 assert.equal(canEnter(registered[1],context,'a'),true);assert.equal(canEnter(registered[1],context,'foreign'),false)
 assert.throws(()=>collectPages([{...module,pages:[details,{...details,name:'StarterOtherDetails',path:'widgets/:otherId'}]}]))
})

test('navigation ownership rejects unsafe graphs and preserves independent entry checks', async () => {
 const { navigationLocation } = await import('../../src/starter/modules/registry.js')
 const detail = { ...page, name: 'StarterWidgetDetails', path: 'widgets/:id', hidden: true, navOwner: page.name, entry: 'dataReadable' }
 for (const pages of [
   [page, { ...detail, navOwner: detail.name }],
   [page, { ...detail, navOwner: 'StarterMissing' }],
   [{ ...page, navOwner: detail.name }, detail],
   [{ ...page, hidden: true, navOwner: detail.name }, detail],
   [{ ...page, path: 'widgets/:id' }, { ...detail, path: 'other/:id' }]
 ]) assert.throws(() => collectPages([{ ...module, pages }]))
 const registered = collectPages([{ ...module, pages: [page, detail] }])
 const context = { capabilities: { enabledModules: ['widgets'], namespaces: [{ namespace: { id: 'tenant:a' }, actions: { widgets: { create: 'own' } } }] } }
 assert.equal(navigationLocation(registered, detail.name, context, 'a').activeName, '')
 context.capabilities.namespaces[0].actions.widgets.read = 'own'
 assert.equal(navigationLocation(registered, detail.name, context, 'a').activeName, page.name)
 assert.equal(navigationPages(registered, context, 'a').length, 1)
 assert.throws(() => collectPages([{ ...module, pages: [detail] }, { id: 'other', pages: [page] }]))
})
test('compiled page titles require both supported languages with bounded text', () => {
  defineModule({ ...module, pages: [{ ...page, titles: { 'zh-CN': '组件', 'en-US': 'Widgets' } }] })
  for (const titles of [{ 'zh-CN': '组件' }, { 'zh-CN': '组件', 'en-US': '' }, { 'zh-CN': '组件', 'en-US': 'Widgets', 'fr-FR': 'Widgets' }]) assert.throws(() => defineModule({ ...module, pages: [{ ...page, titles }] }))
})

test('shared view is opt-in on a visible entry and covers its hidden details', () => {
  const list = { ...page, name: 'StarterWidgets', sharedView: true }
  const detail = { ...page, name: 'StarterWidgetDetail', path: 'widgets/:id', hidden: true, navOwner: 'StarterWidgets' }
  const other = { ...page, name: 'StarterGadgets', path: 'gadgets' }
  const views = Object.fromEntries(collectPages([{ id: 'widgets', pages: [list, detail] }, { id: 'gadgets', pages: [other] }]).map((item) => [item.name, item.view]))
  assert.deepEqual(views, { StarterWidgets: 'StarterWidgets', StarterWidgetDetail: 'StarterWidgets', StarterGadgets: '' })
  for (const bad of [{ sharedView: false }, { sharedView: 'yes' }]) assert.throws(() => defineModule({ id: 'widgets', pages: [{ ...list, ...bad }] }))
  assert.throws(() => defineModule({ id: 'widgets', pages: [list, { ...detail, sharedView: true }] }))
})

test('view epoch: shared-view query and detail moves keep the view; other views and tenants change it', async () => {
  const { nextView } = await import('../../src/starter/modules/registry.js')
  const list = { fullPath: '/starter/projects?tenant=a&q=x', meta: { view: 'StarterProjects' } }
  const detail = { fullPath: '/starter/projects/1?tenant=a', meta: { view: 'StarterProjects' } }
  const members = { fullPath: '/starter/members?tenant=a', meta: { view: '' } }
  const current = { view: 'StarterProjects', tenant: 'a' }
  assert.equal(nextView(current, list, 'a').changed, false)
  assert.equal(nextView(current, detail, 'a').changed, false)
  assert.equal(nextView(current, list, 'b').changed, true)
  assert.equal(nextView(current, members, 'a').changed, true)
  // Pages without a shared view are keyed by full URL, so their own query changes remount them.
  const m1 = nextView({ view: '', tenant: 'a' }, members, 'a')
  assert.equal(nextView({ view: m1.view, tenant: 'a' }, { ...members, fullPath: members.fullPath + '&offset=20' }, 'a').changed, true)
})
