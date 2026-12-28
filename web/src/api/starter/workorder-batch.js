const batch = (tenant, action) => '/starter/tenants/' + encodeURIComponent(tenant) + '/workorders/batch/' + action

// The static installation catalog can be validated without a browser session.
export const statusCommands = request => ({
  preview: (tenant, items) => request({ url: batch(tenant, 'preview'), method: 'post', data: { items } }),
  submit: (tenant, items, status) => request({ url: batch(tenant, 'status'), method: 'post', data: { items, status } })
})
