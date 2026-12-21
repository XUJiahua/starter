import {fail} from './core.mjs'

// Two reviewed dependencies, never an arbitrary topology/auth override.
const core=['browser','starter-control','starter-a','starter-b','pg-control','pg-a','pg-b','agent-a','agent-b','front','edge-tls-a','edge-tls-b','echo-a','echo-b']
const profiles=Object.freeze({
 tunnel:Object.freeze({fixture:'tunnel-local/v1',authentication:'local',images:Object.freeze(['postgres','browser']),components:Object.freeze(core)}),
 'tunnel-shared':Object.freeze({fixture:'tunnel-shared/v1',authentication:'local',shared:true,images:Object.freeze(['postgres','browser']),components:Object.freeze([...core,'issues-a','issues-b'])}),
 'tunnel-oidc':Object.freeze({fixture:'tunnel/v1',authentication:'oidc',images:Object.freeze(['postgres','keycloak','browser']),components:Object.freeze([...core,'idp'])}),
 'tunnel-shared-oidc':Object.freeze({fixture:'tunnel-shared-oidc/v1',authentication:'oidc',shared:true,nativeOIDC:true,images:Object.freeze(['postgres','keycloak','browser']),components:Object.freeze([...core,'idp','issues-a','issues-b'])})
})
export function tunnelProfile(suite){const profile=Object.hasOwn(profiles,suite)?profiles[suite]:null;if(!profile)fail('explicit core or OIDC tunnel suite required');return profile}
export function tunnelFixtureProfile(fixture){
 const profile=Object.values(profiles).find(p=>p.fixture===fixture)
 if(!profile)fail('unknown finite tunnel fixture')
 return profile
}
export function isTunnelSuite(suite){return Object.hasOwn(profiles,suite)}
