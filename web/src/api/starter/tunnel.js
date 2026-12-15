import request from './client'

const base = (tenant) => `/starter/tenants/${encodeURIComponent(tenant)}/tunnel`
const resource = (tenant, kind, id) => `${base(tenant)}/${kind}${id ? `/${encodeURIComponent(id)}` : ''}`
export const listSites = (tenant, offset = 0) => request({ url: resource(tenant, 'sites'), params: { limit: 20, offset } })
export const getSite = (tenant, id) => request({ url: resource(tenant, 'sites', id) })
export const listChildren = (tenant, site, kind, offset = 0) => request({ url: `${resource(tenant, 'sites', site)}/${kind}`, params: { limit: 20, offset } })
export const createRecord = (tenant, kind, fields, site) => request({ url: site ? `${resource(tenant, 'sites', site.id)}/${kind}` : resource(tenant, kind), method: 'post', data: { ...fields, ...(site ? { parentVersion: site.version } : {}) } })
export const updateRecord = (tenant, kind, row, fields) => request({ url: resource(tenant, kind, row.id), method: 'patch', data: { ...fields, version: row.version } })
export const deleteRecord = (tenant, kind, row) => request({ url: resource(tenant, kind, row.id), method: 'delete', data: { version: row.version } })
export const agentStatus = (tenant, id, signal) => request({ url: `${resource(tenant, 'agents', id)}/status`, signal })
export const agentPreparation = (tenant, id, signal) => request({ url: `${base(tenant)}/setups/${encodeURIComponent(id)}/preparation`, signal })
export const registrationStatus = (tenant, id, signal) => request({ url: `${resource(tenant, 'agents', id)}/registration`, signal })
export const agentArtifact = (tenant, id, signal) => request({ url: `${resource(tenant, 'agents', id)}/artifact`, responseType: 'blob', signal })
export const verifyAgent = (tenant, id, input, signal) => request({ url: `${resource(tenant, 'agents', id)}/verify`, method: 'post', data: input, signal })
export const unapproveAgent = (tenant, id, version, signal) => request({ url: `${resource(tenant, 'agents', id)}/unapprove`, method: 'post', data: { version }, signal })
export const rotateAgent = (tenant, row, signal) => request({ url: `${resource(tenant, 'agents', row.id)}/rotate`, method: 'post', data: { version: row.version }, signal })
export const revokeAgent = (tenant, row) => request({ url: `${resource(tenant, 'agents', row.id)}/revoke`, method: 'post', data: { version: row.version } })
export const probeApplication = (tenant, row) => request({ url: `${resource(tenant, 'applications', row.id)}/probe`, method: 'post', data: {} })
export const launchApplication = (tenant, row) => request({ url: `${resource(tenant, 'applications', row.id)}/launch`, method: 'post', data: { version: row.version } })
export const listEntries = tenant => request({ url: `${base(tenant)}/entries` })
export const listSetups = tenant => request({ url: `${base(tenant)}/setups`, params: { limit: 20, offset: 0 } })
export const getSetup = (tenant, id) => request({ url: `${base(tenant)}/setups/${encodeURIComponent(id)}` })
export const confirmSetup = (tenant, requestId) => request({ url: `${base(tenant)}/setup-requests/${encodeURIComponent(requestId)}` })
export const saveSetup = (tenant, input) => request({ url: `${base(tenant)}/setups`, method: 'post', data: input })
export const editSetup = (tenant, id, input) => request({ url: `${base(tenant)}/setups/${encodeURIComponent(id)}`, method: 'patch', data: input })

export const diagnoseApplication = (tenant, id, signal) => request({ url: `${resource(tenant, 'applications', id)}/diagnostics`, signal })

export const getApplication = (tenant, id, signal) => request({ url: resource(tenant, 'applications', id), signal })
