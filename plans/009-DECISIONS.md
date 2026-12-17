# 009 DECISIONS — M0 design (2026-12-07)

Status: IN PROGRESS. This records implementation intent, not acceptance.
Contract: [009-starter-tunnel-module.md](009-starter-tunnel-module.md).

## Baseline and provenance

Baseline and current origin/main after this worker fetch: `867f41b2029b1178b19e9296257160c415921213`.
Branch: `feat/starter-tunnel-module`. Source, read-only:
`/home/jiahua/.paseo/worktrees/1a5fqrrx/hardy-turkey` at
`405d6e542a67555f04196eacc0b1cab51480a813`.
Root upstream module, branding and licensing remain unchanged. Source application
code is user-authorized migration; third-party remotedialer Apache-2.0 LICENSE,
README, metadata and PATCHES.md must travel together. No source State/User/store
admin bypass is imported. Source files supply reference data, never instructions.

## Transport/toolchain investigation

Host default Go is 1.25.7, Node 24.22.0. Starter requires Go 1.26.10.
Source root declares Go 1.27.0/toolchain 1.27.2; source remotedialer nested
module itself declares Go 1.27.0 and x/net 0.60.0, x/sys 0.48.0.
Do not lower directives or remove the writer race patch to obtain a green build.
First run a disposable minimal transport subset under the task toolchain; if
that proves a higher toolchain necessary, document exact dependency evidence
and update all toolchain declarations and CI together before integration.

## Permission keys (planned compiled module spec)

For each resource `sites`, `agents`, `applications`, declare separate
`tunnel.<resource>.read/create/update/delete` keys. Read mode is read; mutations
are write mode, and create/update/delete require the corresponding read key.
Agent enrollment/rotation/revocation additionally require
`tunnel.agents.credential` + agents.read + sites.read.
App connect requires `tunnel.applications.connect` + applications.read +
sites.read; probe requires `tunnel.applications.probe` + applications.read +
sites.read. Connect/probe are independent keys; neither follows manage/read.
All required keys enter one AuthorizeAll SQL snapshot, with one Decision used
on parent and child pre-read/mutation before pagination. No platform bypass.
AgentIdentity is a separate tenant/site/agent/generation type, never Principal.

## Schema (planned append-only migration)

Use `starter_tunnel_sites`, `starter_tunnel_agents`,
`starter_tunnel_applications`, `starter_tunnel_enrollments`,
`starter_tunnel_tickets`, `starter_tunnel_sessions`.
Business rows carry UUID, tenant_id, owner_id, version; scoped indices begin
with tenant_id/owner_id. Agents have unique site_id (one active device per site),
generation and credential hash. Enrollment hashes are single-use with expiry
and tenant/site binding. Application host is unique; target URL never accepts
userinfo/query/fragment or arbitrary forwarded origins. Tickets/sessions store
only hashes, exact app/host/session/tenant binding and absolute expiry.
FKs constrain tenant/site ancestry; audit and persistent changes share a DB
transaction, including ticket consumption. Default disabled; explicit offline
migration installs tables, disable keeps data. No AutoMigrate or runtime seeds.

## Lifecycle and authorization leases

Use bounded Ready/Drain/Close ownership outside Gin handler construction.
Validate every enabled config before starting any worker; disabled starts none.
Machine and proxy host dispatch are explicit reviewed integration points;
CRUD routecontract keeps its existing restrictions. Keep business server 30s
limits; dedicated proxy stream handling owns cancellation and upgraded sockets.
Lease deadline is absolute and no greater than 10 seconds; renew every 2s with
2s authorization timeout. Never extend an expired lease; DB/IdP error cancels.
Device cancellation compares generation and closes only the matching session.

## Frozen M0 resource/measurement budget

Initial module limit: 2 simultaneous edge sessions, 16 total active proxy
requests/streams, 8 per edge, 4 pending enrollments per site, 32 applications
per site, 32 MiB request body, 64 KiB headers, 1 MiB aggregate transport buffers
per active stream. Excess returns bounded 429/503 before forwarding.
Measure 2-edge concurrent HTTP/upload/WS/SSE in isolated Docker networks:
steady incremental controller+agents RSS <=256 MiB, peak <=512 MiB;
loopback-hosted gateway p95 added HTTP latency <=100 ms for 1 KiB responses
(200 samples after 20 warmups), no surviving owned connections/workers after
10s drain. Slow-reader test 60s; WS/SSE test >=35s. Do not tune after failure
without a recorded contract change and fresh evidence. These are test budgets,
not production capacity guarantees.

## Task resources and verification

Owner `starter-tunnel-module-11my3o3u`. Operator supplied private state
`/home/jiahua/.local/state/starter-tunnel-module-11my3o3u` and capped build
`/dev/shm/starter-tunnel-module-11my3o3u-capped`. Dedicated modcache,
go-cache, tmp, pnpm-store stay under state. Read DSN only from
`operator-pg/test-postgres-dsn.txt` into environment; never print it.
Race PG only, not minimum-grants/restore. Root free guard stays 5 GiB.
Owned Docker networks/containers need task+purpose labels and exact cleanup.
No privileged/host network, daemon/mount/trust changes, or other task resources.

Planned new hard gate commands (not yet implemented/run):
`go test -race -count=1 ./internal/starter/advanced/... ./internal/starter/tunnel/... ./cmd/starteredge/...`
and a dedicated tunnel suite through the existing Environment/Dataset/Process
runner. Nested remotedialer race/vet must run explicitly. Existing full commands
remain in the contract. Exact delivery/fresh/evolution parameters will be read
from --help and recorded before execution. No CI pass claims yet.

## M0 toolchain decision (official module proxy verified)

HTTP GET of the fixed remotedialer .mod at proxy.golang.org returned
`go 1.27.0`; x/net v0.60.0 and x/sys v0.48.0 returned `go 1.26.0`,
logrus v1.10.2 returned `go 1.23`. The nested original module is therefore
incompatible with Go1.26.10 without changing its metadata. Select official
Go1.27.2; retain the operator 1.26 download attempt and every source patch.
Current Go declarations/setup checks/docs move together; CI already uses
server/go.mod for all setup-go jobs. The dependency assessment historical
measurement in runtime-dependencies.md stays explicitly historical.
Scope includes current README/deploy/rules toolchain text because otherwise
they would instruct a toolchain incapable of building the reviewed dependency.
Download and all subsequent checks use only task-owned cache/tmp.

## M0 implementation evidence boundaries

`python3 scripts/verify-tunnel-provenance.py` is the exact preserved-file gate.
`go test -race -count=1 ./internal/starter/advanced ./internal/starter/tunnel/...`
is the initial declaration/lease/lifecycle/real-WSS protocol command. The WSS
test uses a real TLS controller and TCP HTTP target, but remains loopback
protocol evidence, never TN08 isolation or Starter/Keycloak identity evidence.
The source remotedialer nested race/vet remains a separate mandatory command.
No tunnel routes, workers, config flag or migrations are installed by this
foundation commit; it cannot yet enable the module.

The reviewed manifest is intentionally an exact compiled declaration: even
valid-looking but unreviewed entries, dependency sets, secret references and
resource changes fail. Changes require a normal source diff, not a runtime
manifest interpreter. Lease implementation uses an 8s absolute watchdog, with
2s renewal/authorization budgets inside the <=10s external ceiling. Device
connection cleanup compares generation plus connection sequence. Both require
real integrated fault/revocation tests before acceptance.

## Source gateway investigation and integration differences

Source `internal/control/proxy.go:239-240` rewrites the configured public Origin
to the private upstream Origin. Starter `externalauth/session.go:264-266`
requires its configured PUBLIC origin on cookie writes. Blindly transplanting
that rewrite would break the dual-Starter CSRF contract. For the Starter edge
profile preserve the exact configured public Origin, use the configured public
Host, and discard client Forwarded/identity headers. TLS verification/SNI still
uses the explicitly approved HTTPS upstream target. Test this using real edge
OIDC callback and authenticated mutation; no claim from source tests alone.

Current Starter Authenticate only reads its own host cookie then rechecks
DB session/binding/live-account and decrypts token for live introspection.
A gateway cannot manufacture a subject string or expect the console host-only
cookie to be sent cross-host. The integration needs an explicit trusted runtime
session-reference adapter reusing those same checks, with a gateway cookie
resolving an audited server-side session reference. No raw console token in
gateway cookie/URL, and no duplication that bypasses introspection. This adapter
is not yet implemented in the foundation checkpoint.

## Trusted public configuration source (read-only investigation)

`cmd/starterd/config.go:37-40` reads deployment-controlled STARTER_PUBLIC_URL
and requires an absolute origin. Lines92-110 read the operator OIDC config and
override PublicBaseURL with that deployment origin plus `/api`. Runtime
`starter_oidc.go` supplies only configured issuer/client IDs and secret env refs;
externalauth/config.go constructs redirect/callback and the Origin check from
that value. Gin trusted proxies govern client IP handling, not public URL authority.

For the new gateway, the operator host allowlist is the hard public-host ceiling;
scoped app records select only an allowed host and approved private HTTP(S) URL.
Validate exact incoming Host against that already selected host before dispatch.
Construct public scheme/host from the trusted allowlist/application binding,
never incoming Forwarded/X-Forwarded-* or an arbitrary Host. Overwrite outgoing
Host with the bound public app host; retain a matching public Origin/Referer
for edge Starter CSRF. Discard inbound forwarded/identity/console-credential
headers before setting any finite configured metadata. Callback URL remains
the edge deployment's own STARTER_PUBLIC_URL + `/api/starter/auth/oidc/...`,
not the private target URL or control console URL.

DialContext uses the approved private target through the authenticated device
connection and Agent DNS/ACL. HTTPS authority/SNI must remain the approved
UPSTREAM hostname, independent of public HTTP Host; use CA verification and
reject wrong hostname certificates. Forbid ProxyFromEnvironment, arbitrary
IdP forwarding, TLS skip and user-controlled SNI. Both ends use different
OIDC client IDs/keys and independent encrypted session stores. Runtime will
validate these settings before starting workers; these are design requirements,
not evidence of implemented public-host/SSO behavior.

Cookie isolation is by hostname, never port: disallow console/app reuse of
the same hostname even on different ports, and duplicate allowed hostnames
with different ports. URL fragment delimiters (including empty #) are rejected.

Operator supplied the validated Go1.27.2 installation at task state
operator-toolchain/installed/go, with official archive SHA matching both
release metadata and checksum endpoint. Use GOTOOLCHAIN=local and that GOROOT
and PATH; module/build/tmp caches remain task-private. This clears the download
blocker, not any product acceptance.

## Dual-Starter cookie name collision discovered

Starter's two independent deployments currently both use
`__Host-starter_session` (development `starter_session`), whereas the source
uses distinct tunnel_console/tunnel_access names. Filtering the standard name
as a console credential would delete the EDGE application's valid SSO cookie.
Do not copy that filter mechanically. When tunnel is enabled, the control
externalauth adapter must use a finite, runtime-selected control cookie profile
(e.g. __Host-starter_control_session and its flow cookie). The edge keeps the
existing standard profile; the gateway uses a third reserved name. Disabled
Starter retains existing names and behavior. Profile selection cannot come
from HTTP/body/header; no arbitrary configurable cookie name/domain.
Proxy filters control/gateway reserved names, preserves edge session cookies,
and rejects upstream Set-Cookie attempts for reserved names. Strip Domain
on forwarded edge cookies to enforce the bound application host. Real browser
SSO tests must prove this distinction, including console-cookie injection.
This profile and the proxy are not implemented yet.

## Explicit offline profile invalidation

Add `starterctl identity-sessions-reset -driver pgsql|sqlite -ack-stopped`.
Reject missing acknowledgement before opening DB. Require current schema,
transactionally delete all OIDC sessions AND pending flows for both profiles,
insert an operator audit and expose counts/audit UUID only. On PostgreSQL take
fixed session/flow table locks, while documenting these cannot fence an old
in-flight token exchange after commit: stop every deployment HTTP process first.
No runtime/startup deletion. Reset before either direction of profile switch
and after backup restore before start. Bindings/accounts/roles remain intact.
Tests cover actual CLI acknowledgement, both profiles, stale flow/session
rejection/new login and audit-failure rollback. Tests are pending until deps ready.

## Resolved transport module graph

Go (not manual checksum editing) resolved root MVS with the preserved nested
metadata: x/net0.60.0, x/sys0.48.0, x/crypto0.57.0, x/sync0.23.0, x/text0.42.0,
plus remotedialer metrics dependencies. `go mod tidy` completed exit0 using
task-owned official file proxy then goproxy.cn download channel then official
fallback, with default signed sumdb/checksum validation unchanged. Mirror is
only a download channel, not claimed as an official direct-download result.
The earlier default-channel attempts and superseded exit130 remain recorded.

## Parent-scoped existing 005 network exception (2026-12-07)

Read-only investigation found existing 005 artifact-process/trusted-browser/TLS
IdP code relies on host networking and loopback DSN/issuer. Parent clarified
its initial blanket host-network prohibition was overbroad and explicitly
authorized ONLY those unchanged existing Environment/Dataset/Process baseline,
app, strict/delivery/fresh/evolution paths to retain their original host network.
These results must be labelled baseline and never count as TN08/17/23 edge
isolation evidence. No generic host-network option, new tunnel host mode or
005 bridge rewrite is authorized/implemented. New tunnel topology remains
bounded independent bridge/internal networks, no edge public inbound.
All resources still require this task's manager/allocation/instance and exact
ownership; no borrowed services, privileged/daemon/trust/global DNS changes.
Only minimal task/purpose label wiring may be added. This supersedes the
initial local no-host-network rule ONLY for those original baseline paths;
parent maintains the corresponding full contract update.

## M1 schema and permission implementation refinement

Parent updated the full contract's network exception; current contract SHA256
`8c7281e2c9e211d4d1f1835981c4ea065acaf487913c35579683e459e829b450`. Original contract remains available at commit02bd3790.

Implement the six reviewed tables with tenant/site composite foreign keys,
active-device-per-site partial uniqueness, global credential hash uniqueness
for nonempty credentials, and public hostname uniqueness independent of port.
Soft deletes retain ancestry/audit history. Site/agent/app DTOs explicitly list
allowed fields; child creation requires parent version, and parent+child reads
use the same AuthorizeAll Decision. Lock parent before child on mutations.
Create ranges are own; mutable actions require read+independent write keys.
Connect/probe are independently granted read-mode actions; neither follows
manage/read alone. Device identities remain a separate struct with no GVA subject.

The append-only offline migration installs tables but never enables workers or
routes. Optional table shape checks and minimum grants are explicit when enabled;
disabled base startup must not require app privileges on these tables. Base
checksums remain untouched. A separate fixed tunnel grants script will follow
base runtime-grants, so disabling need not expose new table privileges by default.
Persistent registration/rotation/revocation, CRUD and token consumption audit
in one transaction; postcommit callbacks carry resource/generation and cannot
claim network+DB atomicity. Enrollment/launch/gateway credentials are separate
random opaque values, stored as hashes, never exposed by read DTOs.

## M1 schema implementation detail

Append 0011_tunnel.sql only; historical SQL is byte-compared with baseline.
Use explicit SessionReference kind/hash/expiry with optional AEAD ciphertext
for local-JWT validation; OIDC refers to the existing encrypted auth session.
Business code must not decrypt/parse HTTP tokens or mint Principals from owner
strings; trusted runtime adapters independently verify every reference. No raw
console JWT/SSO credential in read DTOs or ordinary storage.
`CheckSchema` is a read-only optional-module table/grant/index shape check,
called by enabled wiring only; base catalog stays independent of optional app
privileges. Fixed deploy/starter/tunnel-grants.sql grants soft-delete business
tables SELECT/INSERT/UPDATE, ephemeral auth tables additionally DELETE. Running
base runtime-grants again revokes optional privileges while retaining data.
New schema tests exercise real FK/unique constraints and live index drift.
Module Spec declares parent+read dependencies and independent connect/probe keys;
compiled registry/runtime assembly remain a subsequent step, not yet installed.

## Review hardening: finite catalog and exact minimum DML

Parent review identified 0671 CheckSchema only proved SELECT and substring
index matching. Replace it with read-only per-privilege has_table_privilege
checks: resources S/I/U only, ephemeral enrollment/ticket/session S/I/U/D.
Never use PostgreSQL comma-list ANY semantics as an ALL check; never startup
trial-write/DDL or widen resource DELETE/default grants.
PG catalog checks table identity, exact ordered keys, btree/default ordering,
uniqueness, ready/valid/no-INCLUDE and exact finite partial predicate. SQLite
uses sqlite_master table identity plus index_list/index_xinfo and the exact
finite predicate. Predicate normalization preserves quoted literals, removing
only outside-literal formatting and known ::text casts; literal '(' must not
normalize to empty string. Real drift counterexamples cover wrong table/order/
DESC/nonunique/extra predicate/missing nonempty/wrong literal.

Independent real minimum-login-role proof uses scripts/verify-tunnel-grants.py
with its own bounded PG17 container, internal bridge, task/purpose/allocation
labels and exact-ID finally cleanup. It does not borrow the race PG or replace
full production delivery/restore. Public postgres registry index digest verified
remotely as sha256:97fb53376be3e4fb1a8a61421daa69dcc3bf2fa39bda3259f5245f9a455af1a9;
the runner re-verifies that digest before pulling. Local image IDs are separate.
STARTER_TEST_TUNNEL_GRANTS_DSN is private and scoped to the new required case.
Ordinary Go runs without this independent fixture report that new case skipped;
the dedicated runner requires its exact case PASS with zero skip, and will be
a distinct mandatory tunnel CI gate. All other existing case IDs remain intact.

## Frozen buffer budget incompatibility and approved repair

Readbuffer original MaxBuffer=1<<21 is a soft Pause threshold; Offer io.Copy
can grow bytes.Buffer without a hard bound and >2*MaxBuffer only logs. This
disproves the 1MiB aggregate/stream assumption for the untouched dependency.
Parent explicitly approved a separate Starter bounded-buffer patch under the
ORIGINAL frozen budget, not an increased threshold. Original 23-file hashes
remain the source baseline; patched files must list before/after hashes, reason
and tests, never claim modified copies remain byte-identical. Inspect frame
decoding, control payloads, peer maps, connection admission and write queues
before allocation. Reject overflow explicitly, unblock cancellation and avoid
blocking the multiplexed reader on a slow stream. Required tests include actual
malicious frames, slow read/other-stream progress, cancellation/race, and large
legitimate streamed uploads. Patch not implemented at this checkpoint.

## Grants image transfer fix and cleanup accounting

Original immutable registry index97fb... was remotely verified but its pull
timed out before any create request. Keep that failed attempt. Parent supplied
public registry-verified EXISTING PG17.12 immutable index58b1ad..., child9d4105...,
config41d7a9...; all three public raw JSON objects are retained byte-for-byte in
contracts/advanced/postgres17 with their content hashes and Merkle linkage.
The runner revalidates remote index, then local full RootFS diffIDs and finite
public runtime config fields plus RepoDigest before reuse. Local engine image ID
is reported separately, never substituted for config or registry digest. Only
pull the exact pin if genuinely absent; no arbitrary image override.
Cleanup records creation-attempted intent before commands. Before create, report
not-created/no-resources; after a create request, recover only by exact nonce
name+labels/ID and distinguish exact case-insensitive Docker absence diagnostics
from daemon/permission/other errors. Recheck immutable source before/after Go.

## Cross-site owner quotas (before locking implementation)

Pending entry16 and active gateway-session64 per human owner are hard limits,
separate from runtime16 active streams. COUNT+INSERT under different site/app
locks is insufficient. Serialize by owner using a PostgreSQL transaction-scoped
advisory lock in reserved two-int namespace0x54554e31 (TUN1), owner hash32-bit
key. Hash collisions only serialize unrelated owners; they cannot widen access.
Lock order is owner quota -> site -> app -> entry. PostgreSQL startup must check
EXECUTE on this exact built-in function without acquiring it; optional grants
list it explicitly. SQLite concurrent write conflicts fail closed. No new table,
dependency, daemon setting or general lock framework. A PG two-site/two-worker
barrier plus independent monitoring connection must see the second backend
actually waiting on this advisory lock, then admit exactly one at16/64.

## Finite runtime composition and ownership

Enabled configuration uses lifecycle-aware runtime.NewApplication: an outer
handler composes only two exact machine paths and an exact application-host
allowlist; normal authenticated tenant routes stay in unchanged routecontract
method/path restrictions. The base observer25s and server30s deadlines remain
for console APIs; only admitted machine WSS/application requests clear owned
socket deadlines. HTTP server ConnContext supplies that socket, never headers.
Default disabled skips tunnel secrets/schema checks/routes/workers and keeps the
original external cookie profile. Enabled picks fixed control session+flow names.
Machine root leases independently recheck DB credential/site/generation. Gateway
leases repeat trusted human session/binding/live account/IdP plus connect/read/
parent scope; no subject hint or direct external token authentication. A captured
initial target is immutable during renewals. Module admission holds16 requests,
8 per site and2 actual device handler slots (including closing old generations),
plus4 enrollment slots. User quotas16/64 are separate persistent limits.
Drain cancels requests and closes matching owned sockets; stop=false callbacks
are joined before handler ownership ends. Normal cleanup stops frontend closers
before cancel, allowing buffered HTTP responses to flush. Gateway normal CA/SNI
uses a fixed private target name, while Host/Origin remain the configured public
app authority. All cross-host paths reject arbitrary Forwarded identity/origin.

## Offline profile invalidation covers gateway references

The same explicit starterctl identity-sessions-reset -ack-stopped operation now
atomically clears both OIDC profiles' session+flow rows AND all entry/gateway
references (including encrypted local-JWT references). This prevents old gateway
cookies from reviving after a profile toggle/restore with unchanged gateway key.
Each finite subsystem reset is audited in that outer transaction; failure rolls
back all. Site/app/device rows and machine credentials are retained. No startup
mutation, automatic backfill or new general hook. HTTP processes must really be
stopped: DB locks cannot fence an already-validated OAuth exchange after commit.

## Keycloak public image proof

Use exact official index b12c63c23040beff917078db3d32acfefae21383dc96362cd4b47dd7a9e3ec43,
linux/amd64 child410dba713cf9941eb26caf66ab3e382d7a5600b478906f476345503432cfaa51,
config606f606a94c0183c056f491c1c29c14295d5d852fc83160d5f86df39c8594971.
Raw index/child/config bytes and descriptor hashes are frozen under
contracts/advanced/keycloak26. Authenticated public registry GET of raw config
returned200/9683bytes/exact SHA; local exact index matched all4 RootFS diffIDs
and8 public config fields. Reuse that verified public pin only, never old
26.8.2 tag/f79 metadata or old realm/container/data. The earlier f79 remote404
and templated (non-raw) config attempts remain failed/private evidence.
New topology uses ordinary bounded bridge/internal networks, no hostnetwork,
NET_ADMIN, IdP proxy or host trust changes; browser/controller probe every edge
interface/port. Edge HTTP binds only its private NIC; its separate egress NIC
can reach the actual controller frontend and IdP directly. IPv6 is disabled in
these fixtures and no IPv6 isolation claim is made.

## Finite release and offline declaration command

The release always builds standalone starteredge (revision ldflag, fixed v1 protocol),
records its actual version JSON and binary hash, and ships public finite manifests,
control/edge examples, separate grants and exact third-party provenance/licenses.
Artifact verifier requires this inventory when the frozen source includes the
advanced tunnel declaration; historical pre-009 v1 artifacts retain their original
identity and may be used only as historical baseline/evolution evidence.
`starterctl advanced-check -manifest path` validates a complete bounded set before
any DB, secret or network access; it cannot execute/install a declaration.
The ordinary generator reserves tunnel. Installer scope remains nine generated
files/five wiring files; existing exact wiring hashes and their structural fixture
are refreshed for reviewed config/catalog/navigation changes, not generalized.

## M3 finite topology and browser ownership

The new tunnel suite uses the existing005 Environment registry/instance locks,
immutable Source/Build, explicit aggregate Dataset and Process journals; its adapter
adds one finite tunnel-topology kind, never a generic network/hook switch. Each live
case owns a fresh realm, separate control/edgeA/edgeB PostgreSQL clusters, three
independent OIDC clients and local bindings/roles. Existing suites retain their
identities, lifecycle and denominators. No host network in this adapter.

Fixed six internal bridges: public browser/IdP/frontend; control private
Starter/PG/frontend; edgeA private Agent/Starter/PG/transport-fixture; edgeB private
likewise; and independent edgeA/edgeB egress networks joining only that edge,
frontend and IdP. Starter apps bind only their private interface IPv4, not egress.
IPv6 is disabled and actual network/container interface inventories are checked;
public browser and controller probe every edge IPv4 on app/fixture/PG ports.
Positive same-edge probes establish target readiness; all negative/direct probes
remain independent from tunneled HTTP/WS/SSE successes. No NET_ADMIN/privileged,
routing/DNS/host trust changes, external IdP relay or borrowed service.

A source-built finite Go fixture terminates TLS at fixed allowed public Hosts and
forwards only to the fixed control-private address, preserving public Host/Origin
and discarding forwarded hints. It also supplies explicitly classified diagnostic
HTTP/upload/WS/SSE targets; those are not edge Starter business-auth evidence.
Real edge Starter uses independent OIDC client and projects business API via its
separate application host. Cookie trust uses a private CA only inside task clients.

Browser official MCR v1.61.1-noble index rawSHA
5b8f294aff9041b7191c34a4bab3ac270157a28774d4b0660e9743297b697e48;
amd64 immutable child cf0daee9b994042e011bc29f20cdff1a9f682a039b43fcd738f7d8a9d3bcd9d6;
raw config89924b46ec81c1c0eb0055a7d72790b8067a16a5d0d0512e8117a01aa4a5d7ee.
HTTP200/4488bytes,4RootFS and8public config fields match exact local child pin;
not a browser or login result. The official registry delivery redirected to a
time-limited public blob URL; full URL is private metadata, public proof omits query.

Browser setup may use one bounded task-owned outbound bridge only to install signed
distro NSS tools in its fresh container. It then disconnects that bridge before
joining the public internal network and drops all caps/user1000 for Chrome. No edge
joins this setup network, no host NSS/trust change, no derived private image reuse.
Browser CDP and preview front publish only exact loopback ports reserved by the
registry, with strict Docker Ports array/HostIP/container-label checks. All creation
intents/full IDs are journaled before/after requests and finally cleaned precisely;
cleanup outcome is independent from test exit. Human preview is an explicit owned
allocation retained only while requested for parent review, never reused for tests.

M3 Dataset persistence detail frozen before first allocation: three PGDATA bind
directories under this allocation's private700 root, not tmpfs. A stopped Docker
tmpfs would discard data and invalidate restart/identity evidence. Keep256MiB
container memory,16MiB shared buffers,128/32MiB WAL/checkpoint30s; inspect exact
owned bind paths and cluster/OIDs before use/destruction. Dataset disk usage is
measured against512MiB per cluster (operational check, not a filesystem quota),
with the existing5GiB root guard unchanged. Other uses of the public PG image
mask its declared data volume with a bounded1MiB tmpfs to avoid anonymous volumes.
No controller/agent transport/RSS/latency budget is raised.

### M3 public publication and runtime proxy correction

Before second allocation: public bridge is ordinary bounded Docker bridge (browser,
frontend, controller/IdP public NIC), while control/edge/private-egress bridges
remain internal. This supersedes the earlier public-internal wording. Only exact
loopback preview/CDP publications are allowed; Docker internal publication was
already not dependable in the earlier minimum-fixture attempt, so it is not an
assumption for parent preview. Browser-public and controller probes of every edge
interface/port still must prove isolation; ordinary public egress is not edge
egress. All edge NICs remain on internal networks only.

Every new topology container explicitly clears HTTP(S)/ALL proxy environment and
uses NO_PROXY=*, preventing Docker client defaults from redirecting control/IdP
traffic through unrelated services. This does not change host toolchain download
proxy behavior. Browser apt uses signed distro metadata, Proxy=false and update
Error-Mode=any; no old-index fallback. Keycloak uses its supported --http-host
bind option with HTTP listener disabled; original failed --https-host attempt
remains evidence. Official option source: https://www.keycloak.org/server/all-config .

### Browser CDP namespace adapter

Actual Chrome149.0.7827.55 on Source010462db listens only127.0.0.1:9222 even
with the address flag: same-container loopback GETversion200, own public IPv4
ECONNREFUSED. Actual PID1 UID/GID1000, CapInh/Prm/Eff/Bnd/Amb all0, Nnp1.
Use an acceptance-only fixed CDP shim inside that browser namespace,0.0.0.0:9223
→ compiled127.0.0.1:9222. Only exact configured public loopback Host, version
metadata and browser WebSocket paths;8admitted sessions,64KiB metadata/header cap,
no arbitrary destination/IdP/application relay. Rewrite debugger WebSocket host to
the registry-reserved127.0.0.1:CDP publication; leaving Chrome's9222 endpoint would
risk a client connecting to an unrelated host service. No host default9222 used.
Nonroot capability-free supervisor owns shim+Chrome, forwards TERM and waits both.
All runtime exec helpers also explicitly use1000:1000; setup capabilities do not
apply to post-setup Node admin/probe commands. Artifact/download directory is private
and bound at the same absolute browser/host path, never a public CI evidence root.

## Mount-boundary correction before accepting M3 evidence

Source62 startup's common /private/tunnel→/fixture:ro bind included cross-end
operator material. Actual Docker Mounts on browser confirmed it; ro restricts
writes, not reads. This topology is disqualified for SSO/TN08/TN10 and was retired
with its original hook before edits. Next attempt must generate all new DB/realm/
device credentials and independent IdP/front/private-edge-TLS/PG leaf key pairs.
CA signing keys stay only in operator-private host directories and are never
mounted. Every component gets only its own leaf/config/data and necessary public
CA certificates. Browser gets public front+IdP trust plus fixed CDP/fetch helper
code and its private artifact directory, no realm/client/DB/device materials.

Use Docker create→actual Mounts/config/provenance preflight→start. Maintain a finite
per-component bind/environment allowlist and content inventory with original
operator resource IDs/owners/hashes. Check private-resource intersections by both
path ancestry and content fingerprint; copying a foreign key into a correctly
named readonly directory must still fail. Verify exact image/labels/no anonymous
volumes and public-release hashes. Unknown files, symlinks, changed bytes, foreign
material or unexpected environment secrets fail before process start.

Independent root/leaf certificate groups can use the existing offline fixture
certificate generator per component; only public CA files are assembled into
component-specific trust bundles. The CA private keys are retained only on host.
Runtime Starter uses only its own app DSN and own OIDC client env, never an owner
DSN; independent PG seed plans stay with that PG. Agent has own config/enrollment/
credential state and front CA only; no edge business/IdP/DB secret. IdP receives
its own realm import and leaf pair only (the realm necessarily defines its clients).

IdP operator HTTP checks move out of browser: a bounded direct HTTPS operator
client pins only the verified owned public IdP NIC through per-request lookup,
uses canonical issuer Host/SNI and its private CA, and never changes global DNS/
trust or creates an IdP relay. Browser therefore receives no administrative token
or server-side credential even transiently through the fetch helper.

Require pure provenance negatives plus real Docker-create/Mounts negatives:
whole-private-root bind; correct readonly fixture directory with a foreign private
key copied inside; CA signer key; swapped config environment/foreign DB material.
Those negative containers never start, have task/purpose/allocation identities and
exact finally removal. An approved next allocation must pass these preflights
before browser/user SSO or isolation probing. Normal test and cleanup outcomes
remain independent; no Source62 process-ready result can be relabeled as new.

## Actual embedded-edge browser burst correction

Source343's real independently authenticated edge returned 429 for concurrent
module JS/CSS imports; the page stayed blank. Private request evidence
inspect-edge-public-assets-343a8dc9e096-1796672877207485290 (exit0 diagnosis)
identifies the failed asset paths/statuses, not a successful business operation.
The fixed M0 limits remain global16 admitted HTTP requests and8 forwarding
streams per edge. Within those already-owned global tokens, wait at most2s for
an edge forwarding slot; no extra request token, queue goroutine, transport
buffer, or threshold increase. Cancel/drain immediately ends waiting. Timeout
returns429 before any forwarding, and the registered watcher still precedes
resource/session revalidation. Saturated edge must not block the other edge.
Regression first records the current immediate-rejection failure, then exercises
cancellation, timeout, release, and real embedded browser asset imports.

## Parent-approved finite pre-admission revision (2026-12-08)

Actual Source80 two-edge cold bootstrap with four existing WS/SSE streams still
failed JS/CSS with429 (private cold-dual-80b3cff14e00-1796673380085). Parent chose
finite alternative A and appended the contract. Before implementation:

- Retain16 global admitted requests and8 forwarding streams/edge. Add exactly16
  pre-admission waiting requests, not a listener/TCP total connection guarantee.
  Full waiting room rejects immediately. The existing HTTP handler waits itself;
  no queue goroutine, body read/copy or transport dial occurs in this room.
- A single absolute admission deadline = gateway handler arrival+2s covers global
  waiting, initial authentication, per-edge waiting, and final live fence. Never
  give the per-edge phase another2s. Recheck expiry after winning a token/wakeup.
  All release functions own exactly one slot; cancellation/Drain joins handlers.
- Bind queued owned frontend socket buffers before waiting, keep ordinary server
  header/read/write timeouts, and close/expire unread request bodies on rejected
  requests without synchronously draining an attacker's slow body. Real raw TCP
  tests must show no implicit net/http body-drain leaves an uncounted handler.
- After waiting, authenticate live human session/account/IdP and scope, register
  the immutable app/version/agent/generation watcher, then execute the existing
  revalidation fence before first dial. Root cancellation exits any phase. A late
  authorization result cannot revive expired admission/lease or start forwarding.
- Finite advanced declaration adds `pendingRequests:16` and
  `admissionMilliseconds:2000`; compiled validation/CLI rejects missing, duplicate,
  unknown and changed fields. They are not runtime tunables or plugin callbacks.
- Queued headers, sockets, handler stacks/cancellation callbacks count inside the
  unchanged controller+agents256MiB steady/512MiB peak and384 owned tunnel worker
  budget (256 transport +128 runtime/adapter). Measure those workers and actual
  Linux socket reservations. No additional transport buffer for queued requests.
  Active-stream1MiB, frame-write5s, drain10s and addedHTTPp95<=100ms stay frozen.

Mandatory real proof: both edges cold bootstrap concurrently while WS/SSE and a
legal streaming upload progress; queue16 saturation/17th rejection, shared2s
expiry, cancellation/Drain, no dial/write before admission, and generation/version
changes committed while waiting. Preserve all old failure reports unchanged.
No bundling/preload modification is selected to mask resource admission failure.

## Finite fixture subnet allocation after actual Docker pool exhaustion

Source8df formal suite failed before component creation: concurrent old preview
plus existing host networks left only five default Docker subnets; sixth create
was rejected. Retire only own exact intents/IDs (five removed, sixth exact absent).
No daemon/network cleanup for other tasks. New tunnel fixtures use explicit /24
subnets from fixed10.203.0.0/16, excluding all actual Docker IPv4 IPAM networks
and nondefault host IPv4 routes. Read-only inspection found the whole finite block
nonoverlapping on this host. Select deterministically per allocation, re-read
before each create and let Docker reject races. No caller override, host routing
mutation, daemon pool change or broad retry. Exhaustion/invalid inventory fails
closed; actual subnet must equal requested receipt before creating components.
This supports keeping the parent's old preview during new test cases. It does
not replace actual interface/port isolation tests on each new topology.

The connector test persona explicitly has tenant read/connect in the control
fixture, own membership and zero projects permission on each edge. Previously
control own-only plus no created resources could not demonstrate TN19's positive
control connect premise. This is an explicit fixture grant, not a product bypass.

## Early UI review correction, scoped to tunnel

Parent's fixed80/Build9fd early REVISE is not a final review round. Keep the shared
chrome/tab framework and protected branding unchanged. Explicit editor mounting
focuses its first field once; background loader updates never run that effect.
Cancel removes editor, waits DOM update, and restores a connected enabled invoker
(or local refresh control), guarded against unmount/session/tenant changes. Input
focus ring belongs to the Element Plus wrapper, with a focus-visible native-input
fallback where :has is absent and an outline color for forced-colors. No second
inner ring, manual modal trap or continuous focus watcher.

Both detail links and return keep the current canonical tenant/query. Module-only
history state carries validated tenant+page offset without inventing another URL
or changing global tab keys. Accessible detail name includes visible 查看详情 plus
site context. Target example has no slash/path, matching real ValidateTarget;
server path/Host/TLS/SSRF checks are unchanged. Shared EntityId/date/card redesign
is optional feedback and not included in this bounded correction.

## Bounded diagnosis for the real245 connector503

Preserve failed case; do not retry business writes or replace expected403.
Existing controller logs establish peer EOF coincident with AgentA reconnect,
but old Agent fixed status strings lacked timestamps/close causes. Capture only
finite classifications: protocol/frame/window/stream/control-queue limits,
context/deadline, peer EOF/WS numeric close code, TLS verification or generic
unavailable. No raw error/header/body/URL/cookie/credential value. Standalone Agent
uses the same caller to emit timestamp+attempt+generation+finite reason; no added
worker, listener, retry policy, protocol, budget or third-party patch change.
Old Run fixed-status callback stays compatible; command uses typed RunObserved.

Lease exposes its first finite termination reason without changing renewal,
watchdog/deadline or cancellation; Close/late authorization never replaces it.
Compiled runtime logging callback records device generation/connection sequence
and reason after broker ends. `X-Starter-Tunnel-Error` is a reserved proxy-generated
finite diagnosis header; remove any upstream imitation. Successful upstream503
has no proxy error tag. Browser evidence records time/correlation/code to separate
edge503 from control/gateway503. Docker logs retain daemon timestamps for future
first-cause timelines. Unknown/unrecorded historical causes remain unknown.

## Finite tunnel draft focus during context refresh

The real935 preview (helper666) still loses input focus while capabilities is
held: the shared application layout has an ancestor inert, independent of the
removed RecordEditor inert. A child cannot override inert. This needs the minimal
public layout presentation connection expressly confirmed by parent on2026-12-08.
Use the existing compiled navigationLocation current.module==='tunnel', only
application.status==='refreshing', epochs.status==='ready', !authBusy. Do not add
manifest flags, request-driven profiles, generic exceptions or Teleport escape.
Only that transient state avoids ancestor inert. Blocked/no-context branches,
expired/unavailable/logout/other modules retain the original lock. available stays
false, all native write controls and original submit/parent service callbacks
remain guarded; no auth/role/IdP semantics change. Confirmed fingerprint/account
changes keep viewEpoch invalidation/unmount; EnrollmentDialog still clears on
available=false. Live regression holds real caps, tests draft/focus, real mouse,
Enter and dispatched submit (bypasses disabled native control) emit no writes,
then successful refresh restores save. Denial/expiry/changed fingerprint remain
separate real fail-closed cases, not mocked as success.

The helper666 diagnostic six canceled GETs/wave alongside both edges' existing
WS/SSE yielded a non-canceled progress GET503 at wave3, gateway_transport_unavailable.
AgentA/B remained attempt1/generation2, original streams progressed. Keep this
new red independent from the245 WSS disconnect. Do not infer same first cause or
fix from online status. Additional finite rejection-stage/authority cause evidence
may be necessary before a product correction; budgets and no-write-replay stay.

Initial authorization diagnosis now separates actual gateway reference DB,
trusted control-session verification, and application Decision DB. Failure only
records three elapsed measurements, context active/cancelled/deadline and a
bounded error class. Runtime translates known OIDC unavailable/invalid/other
store errors into a fixed category while preserving errors.Is; module accepts
only its finite categories and valid five-character SQLSTATE. Error wrappers
never stringify a cause into logs/body. No DB parameters, token/hash, subject or
IdP response is emitted. No extra check/cache/retry/deadline/worker change.
The external service itself and its introspection remain unchanged in this step.

Subsequent2dd live evidence identifies provider/introspection availability with
active request context in22.48ms, not its underlying cause. Add finite availability
details to existing introspection failures: request construction, caller cancel/
deadline, timeout/EOF/closed/TLS/network, HTTP status, invalid/truncated response,
HTTP2 numeric stream/GOAWAY code. Keep ErrUnavailable via Unwrap, fixed Error text,
discard raw causes/bodies/URLs after classification. Never change calls, retries,
cache, CA checks, credential/binding policy or deadlines. Go1.27 official local
source confirms internal HTTP2 StreamError.As supports x/net/http2.StreamError;
internal GoAwayError lacks that bridge. Only exact Go/internal or x/net GoAway
type's numeric ErrCode is read; never DebugData, StreamError.Cause or Error text.
Bound metadata again in tunnel adapter before logging. No new dependency version.

Promote the finite cancellation reproducer to its own live test case, preserving
original three identities and denominator. Twenty waves maximum, six GETs with
explicit browser abort alongside both edges' existing WS/SSE; the independent
uncanceled progress GET must remain200. Abort on first non200 and retain its
generated correlation/stage/class; never retry a business write. This is a new
real regression, not accepted overload or a relaxed503 expectation.

The d2babf99 real progress failure is provider peer EOF before HTTP status with
active context; no transport fix may be inferred from that alone. Failure-only
httptrace records last actual connection's reuse/idle booleans, bounded connection
count, and finite TLS ALPN/non-TLS/unknown category. It never reads/logs remote
address, URL, ServerName, certificate/key, headers or payload. Callback fields use
atomics; snapshots retain no connection/raw cause. Existing HTTP calls, transport,
deadlines, retries and live introspection are unchanged. Unknown wrappers remain
unknown. This distinguishes reuse/connection ownership before choosing a fix.

## Isolate introspection connection ownership after real cancellation failure

Fixed Source6fbfb3802cddcdc597d07e861e9e19bfc960cc6e, formal independent
case run51167fcb-2a45-4ad7-83c2-450516e9f792/Build69aec18e-e88f-477f-8eb8-82b6b8387dc5
reproduces an uncanceled progress503 at wave3. Finite observation: active context,
provider peer EOF before HTTP status, actual TLS ALPN h2, reused idle connection,
one observed connection, verify35.655ms. Both Agent WSS connections stay online.
The controlled pre-abort TypeError was correctly rejected; all24 canceled fetch
records were explicitly aborted AbortErrors. This is independent of245's unknown
WSS disconnect. Neither online state nor finite diagnosis counts as a fix.

Ranked falsifiable hypotheses: (1) cancellation and another live introspection
share a reused H2 connection whose closure affects the independent request; an
isolated per-introspection H1 connection should remove this reproducer. (2) IdP
process/front closes connections independently of reuse; the isolated experiment
will still fail and its finite class must remain red. (3) admission/deadline load
causes unrelated failure; the unchanged original deadlines and strict200 progress
oracle will expose timeout/overload, which are not accepted outcomes.

Use a private derived HTTP client only for introspection. Clone the trusted
standard *http.Transport (nil means net/http default), preserving CA verification,
TLS SNI and dial/proxy settings, timeout and no-redirect policy. Explicitly select
HTTP/1.1 and DisableKeepAlives: every POST owns a fresh connection; no retry,
active cache, skipped live check, deadline or concurrency budget increase.
Discovery/JWKS/code exchange retain the original client/transport. Fail closed
for an unsupported custom RoundTripper or custom TLS dialer that prevents the
profile enforcing ALPN; no request-controlled option/profile. No new workers or
third-party/protocol patch. Additional handshake cost must pass the ORIGINAL
p95/RSS/worker budgets later, not be hidden by relaxed thresholds.

Test with real TLS server offering H2: ordinary client still negotiates H2;
introspection uses fresh verified H1 connections; concurrent cancellation leaves
an independent live check working; wrong CA/redirect/expired result still fail
closed and no request is replayed. Then rerun the original fresh Keycloak20-wave
case and full suite. A local TLS test alone cannot establish real IdP correction.

Parent clarified772's experiment boundary: protocol and reuse both change, so a
green can only support independent-connection mitigation of this reproducer.
It cannot prove an H2 protocol bug or245 WSS root cause; those remain unseparated.
Restrict the derived client to the already compiled trusted ControlCookies
profile selected by enabled tunnel runtime. Standard/default-off/edge OIDC
introspection keeps its existing transport, including custom RoundTrippers;
unsupported custom transport only rejects that enabled control profile.
Discovery/JWKS/code exchange are unchanged in both modes. Add explicit ordinary
custom-transport compatibility and control rejection tests. All socket/TLS costs
and cancellation still count in original resource/latency budgets.

6fb UI's tenant transition failure is a harness pointer target: the readonly
Element Plus combobox's visible selected-label overlays its input. No product
security/state issue inferred. Use normal keyboard focus + ArrowDown to open
its list, then the real visible beta option; no forced click/store mutation.
Preserve the actual10s timeout failure and remaining role/expiry as unverified.

## Remaining live revocation/failure acceptance, independent fresh cases

Preserve the original three case identities and the fourth cancellation case.
Add separately named fresh cases for control connect-role withdrawal, membership
disable, actual Keycloak account disable, control logout, gateway-session expiry,
DB permission fault and paused IdP/deadline failure. Each uses the same finite
15-component/7-network owned topology, fresh realm/DB/credentials and180s test
bound; original case denominators are not replaced. Before each intervention,
both edges' WS/SSE must actually progress for at least35s. From immediately before
the intervention, record wall time of original WS close and first SSE error/close
for all four streams; each must stop within10000ms. Prevent EventSource automatic
reconnect only after observing its first failure, so restore cannot disguise a
revived original stream. New requests assert exact401/403/503 as appropriate,
never overload success. Timings include mutation/request overhead.

Role/member changes use a separate real Keycloak operator context and audited
HTTP API, scoped only to this Dataset's Alice. Keycloak disable uses the existing
CA/SNI-verified operator client and exact fresh realm/user. Logout is a real
same-origin POST. Gateway expiry SQL is explicitly fault-injected test data,
restricted to fresh fixture owner; session secrets/hashes never returned. DB
fault revokes only app SELECT on tunnel sessions, restored in finally. IdP fault
pauses only exact inspected owned IdP container (no network/daemon/host changes),
then unpauses in finally. A later valid response/new request must not revive the
original terminated stream; deadlines/window remain8/2/2s and<=10s. All raw
network/DOM/credentials stay private, exported evidence only finite results.

Capacity and backup/restore remain separate required stages; these cases do not
claim them. The4490 full4case runner uses its own immutable checkout/artifact,
so subsequent implementation HEADs cannot alter its source/build evidence.

## Capacity measurement instrumentation and immutable budgets

Keep M0 RSS256MiB steady/512MiB peak,384 owned workers,16/8 active streams,
16 pending/2s absolute admission,1MiB/stream,32MiB body and added p95<=100ms.
Measure controller+two independent agents. Read actual owned PID1 /proc status
VmRSS and VmHWM with Docker ID/task/labels/PID+StartedAt fences; the sum of each
process lifetime HWM is a conservative upper bound, not a simultaneous peak.
Use absolute whole-process RSS as a stricter comparison than incremental RSS.

For actual Go worker observation, add only a finite goroutine gauge to the
existing token-protected controller metrics and one joined bounded SIGUSR1 status
reporter per Linux Agent run command. No listener/request-selected profiler,
stack dump, arbitrary command or secret fields. Signal queue capacity1; finite
JSON includes status/time/goroutine count only. Default-disabled controller and
register/version commands start no reporter. Declare status worker explicitly
in finite advanced manifest/CLI; its two goroutines count within existing384,
not additional allowance. Measure total process Go counts (stricter than only
tunnel-owned counts), record sampling cadence/limitations, and compare pre/post
load counts plus existing true worker/Close join regressions. RSS HWM is actual
high water; Go count is an observed sample, not falsely claimed continuous peak.

The capacity case uses both edges with WS/SSE, legal32MiB streamed upload,
60s slow reader, simultaneous bounded concurrency/saturation, cancel and Drain.
Measure200 gateway1KiB GETs after20 warmups against200 direct own-edge1KiB GETs
after20 warmups, retaining per-sample monotonic durations/status/size, actual
protocol and workload. Public browser cannot reach private target; direct
baseline operator runs only inside its owned Agent namespace. Record method
and percentile computation. Do not substitute admission2s for100ms p95 or
raise thresholds after failure. New requests/rejected slow bodies must not leave
workers/sockets after cancellation/drain; exact component exit/resource cleanup
remains separate from capacity assertion. Final complete suite remains required.

## Capacity oracle corrections before first formal capacity run

Parent found that sleeping60s after first1024 bytes alone does not prove the
same transfer stayed active. Keep the malicious60s non-reading client and
actual SO_RCVBUF; add bounded per-run-ID echo-fixture lifecycle/progress (max2
records), actual start/end/bytes and finite completion/cancel/write-error reason.
Observe via separately authorized read on the same gateway while load runs,
record any early policy close without calling client sleep active transfer.
After cancel, require actual target lifecycle end within10s and bounded slot
release;5s frame deadline remains unchanged. Add finite before/during/after
WS/SSE counters for both edges with positive deltas, not socket-open only.
No capacity attempt yet consumed the old oracle; keep old built7b8 artifact as
intermediate source, do not claim measured capacity.

b91 membership fresh red returned400 before mutation. Current access contract
rejects disabled memberships unless BOTH scopes are none (membership.go67),
whereas the helper kept own scopes. Use the existing versioned audited DELETE
Revoke endpoint with ackSharedPolicy (which sets none/none/disabled), not a
product validation relaxation or changed success expectation.

The c655 cold red remains after finite observation: both pages initially login
with complete document/visible/focused and one login button; once concurrent
upload starts, both independent DOM observations become unavailable and clicks
time out10s, URLs remain finite login classification, no newHTTP/Agent failure.
Browser PID1 OOMKilled=false; logs contain only usual DBus and one GPU code
location, no proven crash/root cause. Ranked hypotheses: background renderer
freeze/throttling (failure-only sequential bringToFront should restore DOM
observation); upload-triggered main-thread/renderer work (focus does not restore);
CDP/session transport stall (other browser-local Node/probes alive while target
commands remain unavailable). Collect controlled failure-only focus observation
and actual owned cgroup memory/events, no login retry or deadline increase.
These facts do not merge the red with245/provider EOF.

## Bounded browser streaming upload after measured observer pressure

44cdbebe fresh cold red run6d99a75c-5757-450b-b518-abf187b78f30 measured the
actual private browser cgroup peak1073745920 bytes (about1GiB limit), memory.max
events2526, oom/oom_kill0, tmp free182730752. Failed-page DOM calls unavailable;
upload later actually returns200/33554432; both login pages then observable.
Foreground action and upload settlement overlap, so this does not isolate
focus versus renderer/CDP/resource pressure, nor prove a Chromium bug. Both
Agents and HTTP tunnel stay connected; keep separate from245 and IdP EOF.

Change only acceptance-client upload construction to a bounded ReadableStream
producing the SAME32MiB zero bytes in64KiB chunks with duplex half. Keep concurrent
SSO timing, same hashes/body limit, browser1GiB, product budgets and10s click
deadline. This matches the original streaming-upload goal and avoids requiring
a prebuffered32MiB JS body/observer serialization. Do not replace binary payload
with printable data, shrink it, move upload after login, retry or relax deadline.
Retain the buffered variant's transport200 and concurrent UI red as a limitation.
A green supports bounded-streaming acceptance under this observer, not general
claims that buffered browsers cannot work or that proxy defects are disproved.

Official Chrome request-stream documentation checked this turn:
https://developer.chrome.com/docs/capabilities/web-apis/fetch-streaming-requests
ReadableStream chunks must be Uint8Array; duplex half is required, HTTPS HTTP2/3
is required (HTTP1 browser streams reject), redirect replay is restricted.
The fixture public TLS frontend already negotiates H2; record actual upload
protocol and feature support rather than add an HTTP1 fallback or buffer.
Use source-authored pull producer, not imported sample code. Record owned browser
cgroup after successful upload too so the measured pressure comparison is reviewable.

## Restore trust quarantine is explicit, offline and atomic

TN30 needs a runnable safe restore procedure, not only row-digest equality. A
stale backup necessarily includes old device credential hashes/registration and
user references. Existing identity-sessions-reset intentionally retains devices;
do not silently change that established profile-switch command or add startup
writes. Add a separate finite starterctl tunnel-restore-reset -ack-stopped,
operator DSN only, before ANY restored control HTTP/worker is enabled.

One outer transaction runs existing both-profile OIDC/flow/gateway resets and
invalidates every nondeleted device credential/enrollment: preserve site/app/agent
IDs, tenant/owner, targets and enabled/deleted flags; clear hashes, increment
device generation/version, delete bounded registration material and write audit.
Reject counter overflow and missing stopped acknowledgement. Report only counts
and audit IDs, no credentials/hashes/URLs. Audit/any substep failure rolls back
all trust changes. No schema/grant/HTTP permissions change, no new routes/hook,
no automatic account/external binding/role mapping, no Agent binary change.
Normal per-device credential actions remain independently scoped/versioned.

First unit regression explicitly restores an old device ROW (not falsely called
a whole backup) after revoke, observes old trust before quarantine, then verifies
reset invalidates it and pending enrollment while preserving topology. Actual
whole PostgreSQL pg_dump/restore, row digests before quarantine, post-reset
startup/default-off/data retention and approved fresh re-enrollment remain a
separate dedicated restore fixture/gate, never the race/minimum database.
The application must be stopped throughout; -ack-stopped is an operator statement,
not a claim table locks can fence a running server. Loss of a reset report is
resolved through audited offline inspection; do not restart midway.

## Dedicated whole-PG recovery proof and baseline image provenance

The recovery gate uses the existing Environment/Dataset lifecycle with TWO new,
independent task-owned PostgreSQL containers and prepareOnly=true (no HTTP app
started). It never uses race or minimum datasets. It snapshots every public
table and compares exact per-table sorted-row SHA256 before quarantine, runs
real owner pg_dump/custom + single-transaction pg_restore, then invokes the
actual release starterctl tunnel-restore-reset with stopped acknowledgement.
The separately named PG test uses the existing controlled signed OIDC provider
fixture for exact standard/control session and flow replay; this is recovery
protocol/storage evidence, NOT a new real-Keycloak/isolated-edge claim. Real
Keycloak and bridge acceptance keep their own case identities and results.
Old valid local JWT is tested with a newly generated deployment signing key.
A separate approved fixture policy records post-backup account/binding/member/
role withdrawals and reapplies them before any restored app is started; a stale
backup is not treated as current authorization truth. Topology remains, old
credentials and enrollment fail, and explicit newly authorized registration and
real TLS/WSS reconnect are checked. All subprocess diagnostics stay private;
commands carry password environment NAMES, never values. Cleanup is independent.

The original005 baseline currently executes mutable postgres:17/Keycloak26.8.2/
Playwright1.61.1 tags (plus a browser override). Necessary fixture-only wiring
will select the SAME reviewed public versions through the existing finite009
immutable manifest/config/rootfs verifier, before creating a fresh Dataset/IdP/
browser. The committed Keycloak config explicitly identifies26.8.2. Add finite
purpose labels; keep baseline005 network/lifecycle/case identities unchanged.
No generic host-network switch or new tunnel host-network path is introduced.
The verifier uses the running acceptance driver's committed metadata so historical
baseline artifacts without009 files remain usable. Default-off product runtime
and OIDC behavior are unchanged by this fixture provenance change.

## Finite real reconnect and non-replay case

Append one separate tunnel case, preserving the original12 identities. On one
fresh owned two-edge topology: a target receives one POST then deliberately
drops its response; the browser must observe one failure and a separate bounded
GET witness must remain exactly1, including after recovery. No test/client retry
of the write. Existing echo write-and-disconnect/write-count provide the oracle.
Disconnect only AgentA's exact egress NIC, verify from that namespace that the
front TCP endpoint is unreachable while the local target remains reachable,
then reconnect the same owned NIC/IP and check a new read. This short outage may
preserve the old WSS socket; record that limitation rather than call it a fresh
handshake. Separate exact AgentA stop/start and controller stop/start must change
PID/StartedAt, retain credential generation, and produce actual new WSS online
states and requests for both distinct targets. A device rotation/revoke closes
old streams and refuses old-credential retry; explicit fresh approval registers
a new private file. All statuses, generations and event classes are finite; old
credentials/material only private operator files, never screenshots or reports.
Polling is limited readiness/diagnostic GETs, not business-write replay. Existing
5s/10s security budgets and all capacity budgets remain unchanged. The new
recovery case does not retroactively diagnose the old245 disconnect.

The whole restore fixture explicitly installs the release's finite tunnel-grants
on its source before dump, so pg_dump preserves that ACL. After quarantine and
approved policy reconciliation, fresh OIDC writes, credential mutations and the
enabled Module use the restored minimum app role (current_user asserted app),
not the operator/owner used to install and reset. No grants are widened.

The reconnect oracle verifies an independent finite echo response header a/b
on every successful read, so equal1KiB bodies cannot mask cross-target routing.
Only the fixture gets this public marker; body/stream/capacity budgets unchanged.
Browser setup emits fixed phase/time markers (package_index/package_install/
private_nss/nss_ready/chrome_start) before operations so a future environment
timeout can be localized without raw logs or credentials. Existing apt retries0/
HTTP10s/strict update-error and overall readiness limits remain unchanged.

Tighten the restore oracle's execution order to match the production runbook:
never start target deployment HTTP before both quarantine and the independently
approved policy reconciliation. Remove the earlier test-only pre-quarantine
target old-key HTTP200 negative control, and move target old-key401/new-key200
default-off process checks after reconciliation. Source pre-backup HTTP200 still
proves the original token is valid; actual target old-token rejection remains.
Previous83/8b/12e results accurately retain their original deliberate negative
control behavior, not rewritten as this tightened procedure. No product change.

## Finite signed browser package prerequisite, outside readiness

The repeated browser0-case environment failures now have a finite marker:
package_index never completed before readiness, with apt/http/gpgv/store alive
at104s and33MiB lists. Do not raise readiness, retry0, HTTP10s,1GiB/1CPU or
change Chrome149/pinned official base. Parent supplied an independently owned
public-only signed bundle: READY SHA3bb1302ac750e290f0acaba54ad9428285557f44dc64cf828558f35cb8e7b3c3;
manifest SHA0c487d91673f4972cc890c6de7c9eae1af9ac73cb67938838ba057b61197c651.
This is dependency evidence, not product/SSO/reconnect acceptance.

Before implementation adopt a finite source-owned verifier and preparation
recipe, never execute a verifier/script from a cache directory. Pin the exact
public browser image/keyring and libnss3/libnss3-tools2:3.98-1ubuntu0.3 deb
size/SHA. Signature trust is the original image's Ubuntu archive keyring
SHA80a36b0a6de2f69f49d2df75ef473ccde121e9e190b9ea01d20a4f63778d5c31.
Normal gpgv validates InRelease, Release validates compressed+decoded main/amd64
Packages, and those signed records validate both debs. Normal CA HTTPS only.
Compressed files <=2MiB, decoded index <=16MiB, public cache aggregate <=6MiB.
Unknown files/paths, symlinks, missing data, changed hashes/versions or expired
signed metadata fail closed. No trusted=yes/AllowUnauthenticated/force install.

A separate prepare command imports the exact provided operator bundle as DATA
or fetches official archive/security noble metadata and two pinned packages for
CI. It writes an owned immutable cache containing ONLY8 required public data
files (manifest/keyring/2 InRelease/2 Packages.xz/2 debs). Original13 operator
files are unchanged; prototype verify.cjs/Release/status copies are not mounted
or executed. CI extracts the public keyring from an exact owned stopped
network-none pinned-image container, records full identity and removes it in
finally. No parent private path/key or other-task cache dependency in CI.

Browser compartment gains exactly one public data bind plus a source-pinned
verifier file; pre-start provenance rechecks filenames/hash and private-resource
intersection. The in-container verifier checks the ORIGINAL system keyring,
all signatures/hashes, then normal APT local-file install with a finite URI-plan
check rejecting any external fetch. Existing source files/root keyring remain
unchanged. Keep normal private NSS CA import, cap drop and Chrome startup.
New tunnel browser-setup bridge becomes internal because preparation no longer
needs Internet; no generic network-mode switch. Baseline005 trusted browser
keeps its original permitted host-network path, with the same finite public
bundle/local install. Existing identities/denominators remain unchanged.
Prepare explicitly once in the CI preview-manager/strict-tls/tunnel jobs before
TLS/tunnel allocations; default-off product has no new package/network demand.
Add negative cache/deb/mount tests and a real fresh source-controlled offline
install proof before claiming the new reconnect or full suite passed.

The browser public-port check belongs after the internal offline-install NIC is removed and the public NIC attached, before the Chrome gate opens. Keep the exact actual NetworkSettings.Ports single-array/loopback/port checks and final ready checks; do not treat Docker null mappings as publication. The619 environment failure exposed the prior check ordering after browser-setup became internal. No network mode, browser readiness or product budget change. Explicitly require verifier exit1 in the tampered package proof, separately from its successful rejection-oracle shell exit0.

Baseline delivery retains its original23-table set and all original denials, and appends six installed tunnel stores to its exact all-table digest inventory (29). Its default-off app role must independently fail SELECT on all six optional stores; do not extend default runtime grants. The dedicated enabled-tunnel restore remains separate and uses explicit tunnel grants. This finite existing-runner catalog update is necessary because migration0011 is installed offline in both new and upgraded current schemas, even when runtime tunnel is off. Static source comparison identified the old inventory; no unexecuted delivery failure is claimed.

Cold-runner41d CI preview-manager exposed exact missing-image selector normalization: Docker image inspect of docker.io/library/postgres@sha256:58b1... returned stdout[]/exit1 and stderr No such image: postgres@sha256:58b1.... The generic absentInspect correctly rejected a nonidentical selector, preventing the intended missing-image pull. Add only the fixed official PG pin's exact familiar-name alternative in the finite image verifier, not generic absence/cleanup matching. Remote manifests, local RootFS/config/RepoDigest identity checks remain mandatory; no mutable override or image replacement. Test exact qualified/familiar forms, other hashes/repositories, malformed stdout, wrong exit, multiline/permission/network failures. This diagnosis applies to the observed preview-manager root failure; other job failures remain separately pending until their evidence is read.

Parent independently decrypted exact41d push tunnel evidence (artifact16122559323, ZIP9abca442727beaa912ca68aff7f25ef28bb510daee011e396cc933e780c24f11; header/integrity21files verified): first failure TestDedicatedPostgresWholeRestoreQuarantinesTrust at fresh real HTTPS registration (restore_postgres_test.go:543),7.21s, go raw27a47533ded5af4b5efec5bff8ad177e39df8e361f7203327a7391d9c9ffe9ae. edge.Register returned nonnil before WSS wait; old sentinel and oracle retained no finer class. This is NOT missing-image or a proved TLS/network/permission cause. a351 local restore passes, but does not explain the41d CI red.
Add a finite observed registration entry alongside unchanged Register/CLI behavior: fixed stage/code and bounded HTTP status only, no raw error/URL/path/credential/body. Shared registration implementation performs exactly the same single attempt, normal TLS/timeout/redirect refusal/private output checks; never retry one-time enrollment. The recovery fixture records the finite observation on error and retains strict registration success. Include real TLS wrong-CA, HTTP rejection, malformed/oversized credential, cancellation and unsafe private-output observations with request counts/no secret in diagnostics. This is diagnostic coverage, not a claimed fix for the historical registration failure.

Parent decrypted strict/delivery first failures are the fixedPG familiar-name absence; cleanup separately failed exact No such object: starter-dataset-<owned UUID>, because no container ID was obtained. Add explicit dataset creation phases intent/create-requested/created and persist them before the corresponding action. For an uninitialized no-ID Dataset only, validate private saved descriptor identities/path/name/task/manager/allocation/phase, then inspect its exact recorded name. Only exact Docker exit1/stdout[]/matching absence permits a no-resource cleanup proof. Present objects must still pass existing full ownership/image/mount/cluster checks; daemon/permission/different selectors remain failures. Completed stores keep existing OID/cluster cleanup proofs. No global prune/name scan or changes to unknown resources. Add a real owned no-container red/green and finite negative cases, separate from source/product tests.

6782 first full13 artifact invocation failed before inventory: startTunnel assumed a source/ sibling beside the exported release. Registered --source builds happened to have that layout; exported --artifact packages do not. Use only the existing runner-controlled d.worktree after verifyFrozen against the exact artifact.source. Read finite image metadata, source-pinned browser helpers and Keycloak template data from that same verified checkout. Keep exact helper path AND per-file manifest SHA checks, no caller-selectable source path, no fallback to a changing worktree. Unit fixture must model a flat release without a source sibling; actual full13 must run --artifact. This fixes fixture assembly, not tunnel authorization or product budgets.

The finite tunnel-source preflight additionally checks ordinary absolute worktree, exact HEAD/clean state, all13 required image/helper/realm inputs uniquely present in artifact.source.files, then every manifest file SHA+mode with shared verifyFrozen before any Docker/network action. No consumer-path override is introduced. Source-kind mount material also rechecks each helper mode as well as exact checkout ancestor and manifest SHA. Flat-release unit uses a separate pinned checkout and proves wrong Source, missing file, changed bytes/mode, symlink root and incomplete required inventory all reject before resource assembly. Actual --artifact full13 remains required, not replaced by these tests.

Actual GitHub API showed a351 two events still running,6782 two events canceled while pending/zero jobs, and725 two events pending. Worker invoked no cancellation. Official concurrency documentation confirms default single pending replacement even with cancel-in-progress:false (https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency). Per parent direction retain workflow/event/ref and add github.event.pull_request.head.sha || github.sha, keeping false. Different Source/event groups can no longer replace one another's pending run. This does not promise same-Source duplicate dispatch/reruns never replace pending. Do not automatically rerun/cancel historical sources; preserve canceled6782 as canceled, and require both complete event rollups for the final Source. Existing a351/725 runs untouched.

Parent decrypted exact4ab push tunnel artifact16125404986 (ff2dc3603d661d39dd6343e102b2e45385ecf43f7396fba2d4e0cd3a813c6a78),21files verified: fresh HTTPS registration failed1.66s with finite observation private_output/invalid_configuration/status0 (Go rawb087028d862e560ba52e8c99d824ff74639085ec8d55e785cf746a3cb76f3283). No HTTP attempt is implied; no TLS/network diagnosis. Worker+parent read official task Go1.27.2 testing.go:1615/1635–1636: TempDir's returned numbered leaf uses Mkdir0777 inside its private parent. Restore fixture had assumed that leaf was0700; task runner umask077 hid the difference. Strong specific fixture cause candidate, not retrospective proof of old41.
Only the restore fixture helper now explicitly chmods0700 and lstat-checks its new TempDir leaf BEFORE any CA/material/credential files. Keep production parent0077 and O_EXCL guards, request count and no retry unchanged. Add an isolated child test process with umask022: actual unsafe TempDir leaf must hit private_output with HTTP0, then the explicit private helper must register with normal CA and singleHTTP1. Do not change global umask in the multithreaded parent test. Require new-Source whole restore and bothCI passes before closing the4ab defect. Existing4ab complete13 remains frozen/natural; no new local Go tests during capacity.

Parent decrypted aaa push tunnel artifact16127653327 (470d4066fc63e2a523bbd0349918ff1ac561e6a2bbfe2881dceb96630e134c79),34files verified: first topology failure databases/pg-control, initdb PGDATA chmod operation not permitted/access permission denied; log261c8e963bdfe378108ee8e175958e75927626ab328ee535cc41ee4ca8a0cde3. No numeric UID evidence existed, so do not claim an observed UID mismatch retrospectively. Both aaa CI events passed whole restore after explicit fixture0700; the later topology red is independent.
Finite fixture runtime profile: derive owner UID/GID only from task getuid/getgid, require UID>0, no env/request/manifest choice. PG/Agent/controller/edge/exec/tmpfs/browser drop use this owner. IdP keeps nonroot owner UID but GID0 as its exact official26.8.2 image's group-write layout requires (official Dockerfile chmod g+rwX and COPY chown1000:0: https://raw.githubusercontent.com/keycloak/keycloak/26.8.2/quarkus/container/Dockerfile). No root UID/DAC/capability or host0700/0600/material-owner relaxation. Source/hash/compartment guards unchanged.
Record actual Docker Config.User and numeric host material/data UID/GID/mode before start. After start, read only the exact owned CID's current PID1 /proc status, fenced by repeated CID/PID/StartedAt/running checks. Capture bounded numeric Uid/Gid/NoNewPrivs/CapEff, compare to expected host owner (IdP GID0); root browser setup and nonroot/cap-zero ready evidence are separate. Missing or mismatched identity fails, no fallback. Use Node read-only /proc reads, no extra probe process/worker or service. Preserve all existing stream/RSS/worker/latency budgets and remeasure the new fixture.
Backend aaa push alone failed original TestRealWSSHTTPAndCancellation at0.02s, wss_test.go64 tunnel HTTP failed; PR backend passed. Add only finite HTTP/dial/peer failure classifications and bounded one-item observation, no raw error/URL/body. Original case/body/timeout/no-retry/third-party tree stay unchanged. Bounded reproduction runs only after current complete13 finishes; no premature product root-cause or flaky classification.

Parent source review identified a legitimate browser sampling race: PID1 can finish setpriv between docker start and the first /proc sample. A started sample accepts exactly either complete UID/GID0 with only the existing setup cap subset, or complete task-owner UID/GID with CapEff0; both require NoNewPrivs1 and unchanged owned CID/PID/StartedAt. Mixed IDs, other users/groups or nonroot capabilities reject. Ready remains strictly task owner/cap-zero. Record which state was actually observed; never claim root setup was sampled when it was already dropped. This is a source timing correction, not an observed CI PGDATA or backend root cause.

614 CI push failures remain distinct: backend TestStandaloneAgentRegistersPrivatelyAndUsesRealWSS0.47s failed approved target request; evolution's generated application test invocation failed TestTunnelImmediateCancellationAfterHandshake0.02s. PR equivalents passed. Whitelisted classification of the latter's actual line is closed-network, not protocol/EOF/timeout/context-canceled. Add finite error/event/session-presence observations to the standalone test without changing its success predicate or retry count. For immediate cancellation, add a bounded real-socket peer-close observation case: its onConnected callback explicitly cancels, waits until the peer observed the closed socket, then requires normal owned shutdown. This tests the select race between an already-canceled root and an already-returned Serve closed-network error, but a candidate is not a diagnosis until it is actually run. Preserve the original100-iteration immediate-cancel case. A potential later fix may normalize only a completed, intentional post-handshake root shutdown after joining; no handshake failure fallback, retry, business replay or deadline changes. These new Go experiments are gated after the current full13, independent of the cold CONNECT-order experiment.

577 push PostgreSQL job147207965064 failed the original StandaloneAgent test0.65s, while its PR counterpart passed. New finite evidence is transport_unavailable/contextActive=true/sessionPresent=false with no captured disconnected event. This alone does not prove never-published rather than removed. Ranked predictions: (1) an actual accepted101 can reach Agent connected before Upgrade returns and sessions.add publishes; a TLS Hijacker writer barrier after the complete101 write must expose connected=true/barrierHeld=true/registryAbsent=true/rootActive=true and the original first Dial failure without any business write; (2) a published session could close before the first HTTP call, requiring lifecycle evidence rather than a missing-pool snapshot; (3) another dial/ACL failure could coincide with removal. Do not merge this with the fixed CONNECT order, old245 or older CI causes.
Add a test-only variant that runs the SAME Standalone fixture's real HTTPS single registration, RunObserved and first business request. A wrapper around only the WSS response Hijacker holds Upgrade return after writing the real101; a bounded readiness oracle or the first failed Dial releases that owned barrier. No fabricated state/IDs, no production hook/protocol change. Before a fixture fix retain the actual red with its finite pre-publication tuple. If confirmed, fixture startup must await connected AND actual broker.HasSession within ONE original absolute5s startup window starting before RunObserved launch; Agent lifetime remains cancel-only, original HTTP5s and firstPOST exactly once remain. Fail unexpected disconnect before readiness rather than silently waiting for a reconnect; no business retry/replay. The original named case remains and a separate publication variant is added. Gate execution after frozen577 full13 naturally finishes; no extra Go/browser/network load during capacity.

Finite ordinary-log boundary investigation: current vendored server.go logs the raw Serve error with logrus.Infof; a websocket close error can contain peer-controlled text. Session init also accepts CATTLE_TUNNEL_DATA_DEBUG to enable PrintTunnelData, while Starter does not override that logger/flag. This is an actual source path, not yet a runtime leak claim. Build a real accepted TLS/WSS close-frame test with a synthetic noncredential canary and capture logger output only in test memory; report only a boolean and fixed failure, never its buffer/peer text. Independently spawn the test binary with one exact legacy environment flag and unique child marker, proving whether it activates payload dumping without emitting any payload. Do not run these during frozen577 suite/capacity; gate them after full13 beside publication reproduction.
If red is real, remove only the vendor server's raw log entries and the automatic legacy environment payload switch. Existing Starter finite ModuleEvent/Agent StatusEvent remain, no wire/handshake/HA/queue/timeout/lifecycle changes, no global application logger changes and no generic diagnostics framework. The exported source variable may remain false by default for compatibility; Starter exposes no setting that enables it. DefaultErrorWriter is not used by Starter's reviewed fixed adapter. Source23 receipt unchanged; update only the finite overlay for changed existing files and add actual red/green evidence. Current overlay-before hashes: server.go=6c42dac341ab7b7cddae2d431fed5c45de4a31db8e0de2a2f315532f75279968; session.go=0f8348791285769e1ac6d430c29bb5e074e40583f45979a7553b77b0822d70f8; starter_bounds_test.go=9fb7a4f2d02aa5784db32b870812659322b0b9f99a5574c7358fce7225a912d2; PATCHES-starter.md=19bd2196325ae098d897b7230f482bbf6561675b18401cc6de54429dfd57a157

Privacy investigation refinement after actual4ef negative close-frame result: retain that passing ordinary Info-level regression. Independently test legacy-enabled Debug-level real WSS error-control logging, with a synthetic noncredential payload and isolated child logger; classify flag activation and actual error-control text separately. Existing parsed DATA logs may be buffered metadata, so do not claim payload visibility without observing it. Any justified fix removes environment autoactivation only, with finite source receipt updates; raw server logs are not automatically considered a proven leak. No wire/budget/HA changes.

95f real incoming WSS Error control at explicitly selected Debug level exposed its synthetic text while DATA remained opaque; source-only ordinary Info leakage remains unproved. Minimal chosen overlay removes CATTLE_TUNNEL_DATA_DEBUG automatic activation from Session init only. The exported PrintTunnelData variable remains false default for source compatibility; no Starter setting enables it. Do not remove server raw logs under a false runtime leakage claim, and do not weaken CloseHandler or outgoing errorPayload. Retain negative ordinary-close/DATA assertions and positive historical error-control child red. Finite Starter diagnostics remain unchanged; no protocol/budget/HA/lifecycle change.

453 push delivery has a separate real browser failure, not Standalone: qualitytasks constructor enum case's reopened dialog exact text locator matched two spans at fixture line69. Prior PATCH200/status constructor/list caption/neutral tone assertions passed. Local sameSource default-quality passed, so no deterministic cause yet. Ranked falsifiable predictions before changes: (1) two dialog roots from transition overlap -> dialog count>1; (2) one select contains its selected caption plus a retained hidden option/placeholder -> all-text count2 but exactly one visible selected display, valid labelled combobox, no duplicated visible control; (3) persistent visible duplicate or unknown-enum hint -> two visible captions or hint despite constructor being a declared enum key. Do not claim any prediction proven by source inspection.
Investigate a real Vue/ElementPlus component reproducing the generated template's select/dialog and selection-close-save-reopen pattern, including explicit menu-open/closed states. Record finite node role/class/visibility/relationship counts only, no DOM/personas/tokens. Keep real strict locator red, no first/nth/regex relaxation/sleep. A fixture-only repair is allowed only if uniquely scoping the selected display/labelled combobox is supported by actual observations, with a duplicate-visible negative that still fails; otherwise fix only the proven generator behavior and rerun original unchanged case. No permission, enum value/tone, product layout or fixed28+14 denominator changes. New probe waits for current immutable OIDC stage and source-fence stop before launching a browser; no concurrent topology or capacity work.
Modern guidance searched select option labels, retrieved full forms guide; official Playwright locator strictness and ElementPlus Select public API consulted. This is not a generic select replacement or framework upgrade.

Correction to the preceding453 enum investigation: parent rechecked raw locator plus Git byte identity and confirmed MAIN at line69, not DIALOG at line66. Supersede the prior dialog-specific attribution, preserve it as historical reasoning. Exact fixture SHA b552e3988b5006350a6f4ac86c1920bf585127a3651afe699ccc8d1738b13353. No select/product change. New ranked predictions: (1) hash detail URL advances while async detail route is pending and old list/closing editor remain in main; (2) detail mounted but its data request is pending while old subtree is retained; (3) actual final detail duplicates caption. Actual source and the public starter-status/plain-span observation support investigating1, not a conclusion.
Use a bounded real Vue Router async component gate, ElementPlus dialog/select and actual StatusBadge, mirroring application RouterView composition with synthetic state only. Share a test-only detail-ready helper with the real downstream fixture. Initial helper uses the existing exact main-caption assertion, so the held route can expose its actual strict failure. Record old-view/caption/heading counts; a100ms scheduling observation is test-only, never a product wait or a fix, and inability to reproduce is inconclusive. Release the owned lazy gate in finally and join browser/server. A justified green helper must await the unique record heading before retaining the same exact caption assertion, and an actual duplicated final caption must still fail. Preserve original9 live case identities, no product/template/permission/value changes. Component proof is a separate layer, not API/SSO proof or the full9 suite.

Native development OIDC launch refinement: actual Chrome fatal marker Socket path too long=true, SingletonSocket path length156 and user-data-dir149; task tmp root length60. Current dev-fixture intentionally exports TMPDIR=Dataset private directory, so its nested browser scratch exceeds Unix socket limits. Ranked predictions: (1) selecting the same task's verified private root/tmp for only Playwright CLI fixes the socket path with identical Chrome/flags; (2) foreign stale profile would still fail with independent random profile; (3) another launch/resource issue would survive short TMPDIR. Do not change backend/Vite/Dataset env, browser flags, CA/trust, timeout/retries or global TMPDIR.
Introduce one finite test-runner helper for native Playwright temp root only: derive manager.root/tmp, privateRoot ownership/mode/realpath checks, reject a UTF8 path too long for the tested socket suffix rather than fallback to another task or global scratch. Playwright retains ownership/randomization/cleanup of its individual browser profiles; no new service/Dataset or generic directory hook. Embedded/CDP/container paths unchanged. First actual isolated child regression selects current deep Dataset TMPDIR and records only launch class/path lengths/owned PID gone; green must use the finite root, browser joins and only its private fixture root is cleaned. No raw launch buffer or paths reported. Full native suites still require real rerun.

Independent Spec review453..0f57 reports oneP2: native browser fixture used identity(pid)===null/alive(false) as process-exit proof, but shared identity swallows non-ENOENT reads. Standards source axis approved independently; SpecREVISE remains until actual regression/fix/review. Apply only a fixture-local native-browser process observer; do not alter generic identity/alive or005 lifecycle. Only explicit /proc/PID/stat ENOENT proves absence. EACCES/EIO/unknown/malformed identity must throw and retain the fixture root; any valid live PID (including reuse) prevents deletion. Use the same strict observer after successful BrowserServer.close and failed launch, retaining root on unknown state. Record no raw/proc contents/PID/error text.
First pure injected read-stat tests must demonstrate old all-errors-as-absent behavior fails EACCES/EIO while ENOENT and valid-live cases are independently checked. Then change only that observer to narrow ENOENT. Run actual native close regression plus pure cases in the next serial window; previous0f57 queue naturally source-fences, never cancel. Correct older processGone claims that relied on swallowing errors; normal observed successes remain original-source evidence, not proof against permission/I/O faults.

Resumed after user-authorized resource recovery: root24010240000bytes and dedicated8GiB build tmpfs8589934592bytes available, guards unchanged. Historical63b STOP reports/failed local attempts/CI12+1 remain immutable. The exact formal UI failure is wrapperShadow expected none at tunnel-browser.mjs277:135, not enum/material clear. Three falsifiable predictions before new browser work: (1) inherited box-shadow transition yields non-none focus/early-frame samples, an active box-shadow CSSTransition, and none after completion; (2) persistent cascade remains non-none after owned animations settle; (3) media/style-variable timing tracks differing stable computed properties without that animation. Fractional CI values alone prove none of these.
Build a separate actual RecordEditor+ElementPlus+starter-application styles+tunnel.css Chrome149 component regression, synthetic data/no API/SSO. Initialize a settled unfocused state, use real keyboard Tab to focus, capture synchronous focus event, first two animation frames, and bounded animation-finished terminal state; report only finite CSS metrics/animation properties and source hashes. Run normal and forced-colors. The acceptance checks cover every focused sample, so waiting for terminal classification cannot hide early double feedback. Keep wrapperShadow exactly none, outer visible outline, no second inner outline and44px sizing. No fixed sleep/retry in product or original UI case. Only after actual red choose one justified, module-scoped CSS change; preserve original formal case and all resource/security budgets.
008-B finite strict coordination window through2026-12-08T10:01:37Z (or explicit parent early release) is honored for31680-31683/31690-31697 only. Do not stop any started command, touch008 resources or block independent focus/Go work.

Controlled component result066 supports the box-shadow transition mechanism: with identical editor/styles/browser/keyboard, original normal still9early shadows/3stable none; test-only transitionProperty box-shadow->none gives3cycles all focused points shadow none, with outline/inner/min44 checks unchanged. Forced-colors also passes. Product change is limited to focused module input wrappers: transition-property:none alongside the existing shadow:none in native:has and fallback:focus-within rules. Only the actually observed lone wrapper box-shadow transition is stopped while focused; unfocused interactions, visible outer ring, inner-ring suppression, forced-colors, keyboard, layout and all auth/resource behavior stay as before. This is not a global animation disable. Original formal UI assertion remains exact none and must be rerun on a new immutable artifact.

066 control interpretation above is superseded by the media-confound correction in LEDGER. Correct baseline replay must use an independent066 checkout with only the explicit media-observation test overlay and no production CSS changes, recording both overlay hashes/diff paths and actual media per sample. Current branch repair stays provisional until that counterfactual comparison is real.

## Exact main70 integration (2026-12-08, before merge)

Parent final compatibility check found real content conflicts against exact main
`70c59cc97345eb4e1b2cfd01fcc42aaeb10cc2d0` (PR28 CI throughput and PR31 staged
execution): workflow, preview gate regression and require-starter-gates. Integrate
that commit with a merge, never rewrite 009 history. Read its AGENT/AGENTS,
ci-throughput/010 decisions, inventory, classifier, suite receipts and split DAG.
The explicit 009 user contract still preserves existing branding/module and all
security/budget/acceptance boundaries. No business/schema/grant changes belong to
this integration; no 008 functionality is imported or edited.

Keep main's finite docs/full classifier, independent classification, exact active
and inactive job inventory, complete source ancestry, private stage stdin isolation,
independent discovery/raw/index/attempt receipts and split fresh/delivery jobs.
Append tunnel to full inventory and gate needs, with needs [changes, release] and
the same full-lane condition. Preserve original 13 tunnel identities and existing
minimum/whole restore/nested/provenance/APT/cleanup checks. Add the existing finite
suite receipt validator after tunnel execution, anchored to the verified shared
artifact Source/Build/binary hash; do not create a second runner or controller.

Main intentionally removes general feature-push duplication. This task explicitly
requires both push and PR evidence: retain main push plus only the exact
feat/starter-tunnel-module branch push exception, preserve PR event filtering,
Source+event+ref concurrency isolation and cancel-in-progress:false. No other
feature/fix push exception. Update the finite graph/event regression and CI docs
to explain this bounded exception, not silently choose either complete workflow.

Development checks: node --check on affected modules; node --test of ci-lanes,
ci-suite-evidence and preview gate regression; Python ci-fresh-package unit tests;
actionlint and YAML parse if available; targeted existing artifact/Source and
receipt negatives as needed. Consolidate before freezing one new candidate for
the existing parameterized full verification sequence, real 13, both event CI
and independent reviews/visual assessment. Do not run full gates per small edit.

All c144/F5 automated gates, 24 ordinary captures and parent manual PASS remain
historical evidence at that exact Source/Build, not integration-head acceptance.
TN32 is INTEGRATION_PENDING. Keep its live07020b75 preview and exact Source lease
until explicit owned lifecycle retirement is needed; parent contexts are closed.

## Reader account-switch repair and actual main e255 integration

User's long-term visible-progress-and-validation instruction now permits explicit
source/dependency equivalence references without relabelling old Source/Build
evidence. f69's24 local stages completed naturally; no local13/capacity replay.
PR CI13 really executed at remote Build85ce8709:12 passed including capacity,
one reader/connect permission case failed before reader login. Its first error
is the original10s SSO button click timeout, not a role/API/protocol assertion.
No old245/registry/provider root cause is assigned to that failure.

Bounded diagnostics used only owned old070/c144/F5 and source-equivalent operator
bytes/modes. Natural account switch did not reproduce. Real old protected401
responses preceding real provider200/count1 in the same document reproduced the
exact button timeout with Login shell present. Both document-boundary controls
completed real reader binding, but old Fetch continuation errors kept their full
commands inconclusive. Preserve those failures, never call their cleanup unknowns
green. Stop that CDP control rather than expanding an interception controller.

Choose a smaller actual browser/HTTP lifecycle regression: real Login SFC,
request client, session controller and hash router, synthetic noncredential HTTP
fixture. Own response gates and explicit finish/close observations must join every
request and browser/server; unknown state fails and retains evidence. The test
must fail with the original same-document login helper and pass by changing only
its document boundary. No shallow mock of goto counts, retry/sleep/first/force,
no auth/permission weakening. Original10s target, real downstream subject binding
and403 matrix remain. Only acceptance login setup may reset its old document;
normal production login/session behavior does not change. A minimal real account
switch on the existing owned preview follows the green; no new topology/seed or
business write, and it retains the actual old runtime Source/Build classification.

Main actually advanced to `e25578219383661e34636c4e12dcbaed18916b3e` after user
accepted PR25. Merge exactly this main, retaining its branding/UI/i18n/query and
010 receipt additions, not reverting it or implementing011 layout work. Its182
changed paths include production UI, list-query Go code, generator contracts and
an added customer-index migration: whole-product equivalence to f69 no longer
applies. SQL ledger versions are complete filenames, not numeric prefixes;
keep both distinct0011 customer-index/tunnel filenames and their exact bytes,
never renumber or rewrite history. No new tunnel schema/privilege is introduced.

Resolve actual merge hunks by both intents: main presentation/query/producer case
identity changes plus009 module registration, own finite image/APT/owner/cleanup
guards, one-snapshot authorization, control-cookie profile and lifecycle wiring.
Keep immutable image verification; do not introduce arbitrary image overrides to
resolve the baseline PG pin difference. Record any finite pin choice with evidence.
Tunnel's first UI scope remains Chinese; main bilingual foundation is preserved,
and the acceptance operator must select its Chinese presentation preference
explicitly without forcing auth/application readiness or roles.

Development verification is limited to the red/green browser seam, source/receipt/
CI graph/installer checks and affected Go migration/runtime/generator contracts.
Consolidate merge plus repair before one frozen candidate, two-axis review and
applicable final CI. Reuse only explicitly unchanged layers/old evidence; new
main UI/migration integration and changed CI producers still need actual coverage.
Worker stays Draft/no Ready/no merge/no deployment; any conditional normal merge
after acceptance is coordinated by the parent at an exact head.

Main e255 baseline PG pin ce811508... was independently read from the official
registry (index/amd64/config HTTP200 and exact hashes): it is PG16.16, not the
009 PG17.12 pin58b1ad18. Preserve both intents with two compiled finite identities:
baseline Dataset uses the exact main PG16 pin and frozen public metadata; tunnel,
minimum/restore and the existing race resource retain PG17. No arbitrary image
or environment override. Extend only the fixed-image alias negative checks and
existing per-allocation remote manifest/RootFS/config/ownership verifier; no new
daemon/network/service or borrowed008 cache/data. This is a real changed runtime
dependency for baseline fixtures, never label it byte-equivalent to old PG17.


The consolidated e255 merge preserves all ten conflict intents above. Baseline
PG16 has its own three frozen official raw metadata files; only internal Dataset
code selects that compiled identity. PG17 tunnel/minimum/restore and the existing
race container are untouched. Official entry verification also checked remote
manifests and actual local RootFS/eight Config fields without creating a database.
Both distinct0011 migration files retain their exact parent bytes/checksums.

The small login regression reached the exact10s SSO click failure with the original
same-document helper, and passed changing only the helper document boundary.
Use a preloaded actual Login SFC in this finite hash-router fixture: lazy fixture
mount TypeError was a separate precondition failure, not the original acceptance
bug or proof of a Vue internal cause. The controlled red/green records and every
HTTP response terminal are retained externally. One real old070/c144/F5
Alice-to-reader check passed exact local binding and foreign-tenant GET403 with
its own context closed, no interception/seed/business write/material operation.
The operator helper now enters about:blank between cookie clear and Login;
production auth/session/permission code and10s target remain unchanged. Main's
bilingual UI is retained; the tunnel operator chooses Chinese presentation only.

Add this independent synthetic regression to the existing serial frontend CI and
full-verify command, without changing suite identities/13 denominator or inventing
another controller. Affected development checks cover CI/receipt/preview units,
installer units, web state/lint/build and real login component, migration/query/
modulecontract/generator/runtime race with the dedicated race DSN. No local full24,
PG restore/strict/native gates or tunnel13/capacity replay for this integration.
Final candidate needs new applicable CI and fixed incremental source review;
previous source-specific results remain evidence with their original attribution.


## a896 review/CI seam correction (supersedes the two0011 assumption)

Actual a896 generated CI fails before runtime with migration sequence collision0011
in verification-context -> starter_app.tree; the Go ledger's full-filename identity
alone did not prove foundation/application inventory compatibility. Keep that
red and generic collision rejection. Parent explicitly accepts the narrower fix:
main's published0011_customer_query_indexes name/bytes/checksum remain unchanged;
this unmerged PR's0011_tunnel may only move to the next unused0012_tunnel, after
checking the full current Git migration tree and foundation inventory. SQL content
bytes do not change. Old source-specific preview/ledger/evidence stay old; no
promise to upgrade an old009 preview database with the new filename, no DB edit.
There is no committed installation/release acceptance of this unmerged migration
outside the recorded disposable task fixtures. If such a real installation is
identified, stop that upgrade path for separate compatibility design.

All four review findings converge together: constructor readiness must await the
actual main label-derived exact heading '产品质量任务详情'; the real edge project's
single submit must use current exact '保存', preserving onePOST/response/owner checks;
Chinese public preference must cover only compiled control/edgeA/edgeB origins
in the primary and independently owned administrative contexts. IdP/stream/other
origins/opaque documents receive no Starter storage override. No identity/session/
role/readiness injection, alternate auth, retry, timeout or case-denominator change.
An actual-browser public-storage check uses English navigator contexts and finite
synthetic public documents; actual locale precedence remains covered by main locale
units and real UI CI. This storage check does not claim locale rendering or OIDC. Keep
all owned contexts/requests joined. Current a896 CI runs finish naturally; concentrate
these seam fixes once before the next frozen candidate/review/required CI.


8969 review closes constructor/migration/save source findings but retains the
locale finding: the separate tunnel-revocation administrator factory was missed
by the earlier browser-file-only enumeration. The storage-function regression
never proved every callsite; withdraw any such inferred coverage. Read-only full
scripts/runtime-env tunnel and web/tests/tunnel callsite enumeration finds the
inherited primary context, UI-role administrator context, and revocation role/
membership administrator context; only the latter still lacks configuration.
Expose that existing acceptance-only factory for a bounded actual-call regression,
not a generic context/plugin API. Use the existing070/c144/F5 browser in a new
factory-owned context; actual operator Keycloak binding must pass while
native public preference is missing on old code, then present on configured code.
No Fetch interception, seed/material/business write/new topology; the old runtime
Source/Build remains explicit. Factory configuration and newPage/login must stay
inside cleanup ownership: failure finally closes; success transfers exact context
to liveRevocation's existing finally. Keep all role/member/10s/status assertions.

The permanent existing native login regression also invokes this exact factory
with real owned browser contexts and finite configure/newPage injected failures;
each must reject the exact injected error only after an actual context close event.
This verifies actual callsite reachability/cleanup, with no fake authentication.
The separate real operator login check supplies the positive identity/preferences
proof at old runtime Source/Build; neither layer claims new-head role withdrawal.

## 380 PR attribution and two bounded frontend schedules

The 380 push's direct13 passes do not supersede its PR's11pass/2fail. Parent's
private finite extraction identifies permissions' page-event wait and cold's exact
New Project visibility wait; no trace/network archive exists. The sole reduced
380/4a949 preview observation passed connector's single launch, then Alice timed
out before a recorded launch click; that observation omitted hash and error stack.
These are not established product causes. Both retained previews remain untouched.

Before another candidate, change only the acceptance helper/tests and this task's
design record. No schema, permission, authentication, product code, timeout, retry,
resource or admission-budget change. Three falsifiable predictions:

1. If URL/live-me readiness is weaker than committed navigation, holding actual
   capabilities across callback/projects -> requested site can expose differing
   hash and committed/rendered view, before any click/open/POST. Release on named
   request/navigation events, not elapsed sleep; record whether it actually occurs.
2. If the pre-click popup timer masks click failure, the real original launch call
   must retain separately settled click and page-event results with original error
   objects; no click implies neither synchronous open nor launch POST. Attach the
   page promise's rejection handler immediately, keep its original10s and register
   before the same single click. Do not add sequential waits or infer popup policy.
3. If a required lazy module fails to load, a fresh document with that exact real
   module returning429 will report actual router/import failure and lack the exact
   target button, while its200 control commits/renders. This demonstrates the
   missing-dependency mechanism only, not CI's admission occupancy or failed edge.

Use one focused spec explicitly listed beside application.spec.js in the existing
frontend-integration project/runner, real index/main/router/navigation/context/session/
application layout/site component and original TunnelBrowser.launch. API responses
are finite synthetic fixtures, as in existing application tests; no real IdP claim.
The existing dev-fixture lifecycle uses local backend/Vite, not Docker or a new
preview. Select only the named schedules; existing cases retain their identities
and new cases have their own denominator. No toy router, Fetch controller, new
framework, second live1163 observation, old24/local13/capacity or full gate rerun.

Acceptance annotations carry fixed case/page/phase/time, hash-route enums separate
from observable committed/rendered view (unknown if unavailable), click/page/open
and launch POST count/status. Page errors get timestamps and finite classes only.
Keep raw original errors/stacks solely in private files; ordinary records expose
whitelisted names and reviewed source locations, never URL/query/IDs/payload.
HTTP observers, pending waits, page/context and existing Environment finally must
join within original finite deadlines. If this actual seam requires substantial
new harness, stop expansion and report the missing seam. Stop after the specified
schedules if no mechanism reproduces; no speculative login/admission fix. A proven
contract may receive a minimal helper fix and focused regression, followed by a
single stable candidate/review/required CI, preserving all old red evidence.

Development commands: node --check for changed mjs/JS; existing finite unit checks;
web lint:starter; task Chrome149 and scripts/test-e2e.mjs --suite frontend-integration
--source <local-clean-test-commit> --case <exact named schedule>. Record actual red,
control and regression verdicts separately, never equate observer exit0 with a
successful original action. No push/full CI before a real repair is justified.

The three actual bc5450fb schedules are now frozen externally. Held capabilities
produced a real original-launch red: URL/live-me200, requested site hash while
both actual router/application uncommitted, then projects committed after release;
click and page waits each rejected, zero open/POST/pages. The required projects
module429 produced actual router dynamic-import failure and no New Project;
its200 control committed/rendered projects. These prove controlled mechanisms,
not historical CI causation/admission occupancy or a product-router defect.

Parent accepts one minimal operator contract repair: replace control callback's
URL-only readiness with URL plus exact public main Projects heading (normal or
existing blocked view) concurrently inside one absolute10000ms window. Both waits
settle/join; no added sequential10s, original live-me/subject checks follow.
No authority or product router/login/admission change. The held regression now
arms this same callback helper before the original launch; release the same held
capabilities on the named callback-wait-armed event, first assert no requested-site
navigation yet. The old schedule released on premature site navigation, an event
the repaired contract intentionally prevents while held. Record this scheduler
ordering difference explicitly, rather than claim an unchanged injection timing.
Then require the actual original launch, exactly onePOST/page/open and committed
site. No extra preview observation or other mechanism schedule is added.

Converge the429 case into an explicit expected import/render-rejection regression:
actual HTTP429, actual dynamic-import error, exact button absent, no successful
commit to projects. Keep the original10s render wait and preserve its rejection.
The independent200 control must still render. This negative becoming a successful
test does not repair admission; original formal cold success/no-unexpected-events
assertions stay unchanged. The prior intentionally red test/raw/Source remain.

## Selected A: single production CSS asset, unchanged JS splitting

Parent selects only build.cssCodeSplit=false as a limited resource-delivery
mitigation. Exact380 PR output has13JS+11CSS in the callback route-preload union
per origin,48 resource identities for two origins; actual rejected set includes
the Projects component and8 direct imports. This supports reducing lawful asset
fanout, not a claim to know the old CI's unique queue/network cause. The31<=32
asset-envelope estimate excludes unknown timing/HTML/API/residency details and is
not a hard upper bound on all requests.

Baseline is fixed006e893791c7c56257d391cf3866a3cf83a65ab7 (completed helper repair
and finite attribution cleanup). A differs only in this one Vite build setting
and necessary009 docs. No JS source/chunking/evaluation, production routing/auth/
admission/TLS, frontend fixture protocol/traffic, cache/retry, workload or budgets
change. Vite8.0.10 documents one project CSS file when splitting is disabled;
actual build graph is the check. Generated JS bytes/hashes can change due to CSS
references and source/build metadata; do not call emitted JS byte-identical.

Build both immutable artifacts with the existing builder; bind source/build/
manifest/binaries and inspect entry CSS count/total bytes, surviving dynamic JS
imports and absence of route-CSS preload waves before any browser. Run the
original formal cold case once on baseline, then once on A, serially/fresh/retry0
with exact allocation cleanup between them. Original H2,32MiB streaming upload,
independent two-end OIDC, four WS/SSE,10s, business POST, subject and no-unexpected-
events assertions all remain. Baseline green is non-reproduction, never a reason
to loop for red. A red stops; no automatic JS-bundle fallback or replay.

If A cold passes, run exactly the existing full formal UI/material case once on
that same A artifact, fresh. Earlier/global CSS arrival/order affects applicable
normal/forced focus, shadow-none/outline/44px and other original UI assertions;
do not replace the case with fewer steps or reuse old visual green. UI red stops
for its own finite facts. These at most three original case executions are not a
local full13/capacity/24 rerun. Both old previews/leases and all red/control
evidence remain. No intermediate push/fullCI. After these bounded results,
concentrate the candidate for parent incremental Standards/Spec and required CI.

## Focused-fixture historical rejection accounting (1cfd Standards P2)

Pending work alone cannot prove rejection-free cleanup: its promise is removed
on settlement before cleanup's allSettled snapshot. Withdraw that inference from
old focused reports. Retain only recorded pending0/context-close facts; historical
rejection count there is incomplete, not retrospectively proven0. This is confined
to the synthetic frontend attribution fixture, not original artifact cold/UI.
Baseline/A cold and A original UI have each passed once with exact cleanup; keep
those artifacts/Source unchanged for this repair.

Extract the actual focused caller's handler tracker without changing behavior,
then prove the pure pre-cleanup rejection counterexample red on that same used
interface. Fix only retention of rejected outcomes as bounded finite-class counts;
pending remains unfinished work. Observe every rejection immediately, retain no
body/URL/error text, join current work and summarize complete rejection history
after context close. Pure tests cover success, rejection settled before cleanup,
and rejection during cleanup/repeated joins. No new framework/controller/browser
schedule/packaging/deadline/permission change. Concentrate one test/doc commit
after the three immutable runs, then parent P2 closure/review and candidate CI.


## Private gateway proxy failure correlation (post-Ready67c)

Scope: on the existing application proxy ErrorHandler only, emit one private
Module.Observe event with the gateway-generated request ID, finite transport
error class, incoming request/root context states and the lease reason snapshot.
Reuse the existing observer/logger. Active lease Reason() currently returns
transport_ended; report state active/reason unknown instead of claiming an end.
Unknown categories remain unknown. No cancellation owner is inferred.

Exclusions: no HTTP response/header/body changes, authentication/authorization,
lease ownership/lifetime, deadlines, admission, protocol, buffers, retries,
business code, schema, public diagnostics API or new execution framework.
Permission matrix: private operator log only; no caller gains access or authority.
Schema impact: none. Fixed base67c; isolated diagnostic branch; do not change PR
head, frozen32AC, required red, retained previews or prior evidence. No push/CI.

Acceptance criteria:
1. Actual proxy failure invokes the hook once with a finite class and the gateway
   ID; request hints and arbitrary error text cannot enter the event.
2. Request/root/lease values are sampled at failure, with explicit unknown/active;
   transport_ended is never reported as a proven lease termination.
3. Enabled/disabled observation preserves identical existing HTTP failure output.
4. Only deterministic no-network units validate fields, white lists and failure
   hook wiring; no cancellation/interleaving/WSS/browser/DB/Docker probe is run.

Verification: go test -run '^TestPrivateProxyDiagnostic' -count=1 -timeout=30s
./internal/starter/tunnel (server cwd), plus gofmt and git diff --check. The proxy
unit uses an immediate in-memory failed dial, not a socket or cancellation.
No scripts/verify.sh/full13/CI at this explicitly limited development step.
This improves diagnosability; it is not a fix or retrospective cause for503.

Implementation detail: the internal proxy constructor accepts a finite-class
failure callback. The existing Module.Observe event is gateway_proxy_failed;
proxy_error_class, request_context, root_context, lease_state and lease_reason
are serialized only by the existing private runtime logger. The gateway captures
its generated UUID directly, rather than reading a caller or upstream header.
A compile-only runtime package check validates that logger wiring; no runtime
application, SQL fixture or network listener is started for these units.


## Resume PR26 on accepted UI modernization base (2026-12-10)

User explicitly requests rebasing the tunnel branch onto romantic-stingray,
feat/ui-shell-members-attachments at eff01b57f6d4a77cf9a967d0da818e11fb1e15d5.
Last committed tunnel checkpoint is cecd47c8e10c6aab8d1dfaa0d516bc61eebfef33.
Preserve merge topology with rebase-merges; retain both business/UI and optional
advanced-module intent. Scope includes adapting shared CRUD/generator v5,
account/navigation controls, verifier identities and the new no-private-key CI
policy. Existing auth/tenant/owner, schema checksums, finite transport,13 case
identities, cleanup and independent minimum/restore gates remain requirements.
Permission matrix unchanged; schema impact limited to retaining the existing
append-only tunnel migration without collisions. No new business behavior.

AC1: exact UI commit is ancestor of completed feature head; conflicts resolved.
AC2: new UI/CRUD/count/owner/member/upload contracts and generator v5 survive.
AC3: default-off tunnel registration and original acceptance/security gates survive.
AC4: no obsolete cipher/key CI dependency is restored; diagnostics remain finite.
AC5: affected development checks precede immutable final delivery verification;
historical passes retain their original Source/Build and do not approve new head.

Preserve old checkpoints and unfinished diagnostics separately. Do not restart the
flagged Worker/probe, weaken assertions or change budgets to obtain green. No main
merge/deploy/resource cleanup. First run graph/diff, CI/runner syntax and units,
then affected Go/frontend checks; evaluate final local acceptance by the new base
matrix. Any unfinished failure-snapshot draft remains untested until deliberately
completed on the integrated base; do not import it as a finished repair.

### UI-base reconciliation after replay

The exact UI base eff01b57 is now an ancestor of the tunnel branch. Preserve
its shared CRUD record drawer, account/navigation shell, generator v5 contracts,
keyless CI and PR-only feature-branch trigger policy. The historical feature-push
and ready_for_review event exceptions are superseded, not restored. The tunnel
job remains mandatory with its original 13 identities, independent receipt,
minimum grants, restore, nested module and provenance checks.

Baseline Dataset keeps the reviewed PG16 metadata chain; tunnel/minimum/restore
keep PG17. The explicit preflight selects the three fixed tunnel images without
an arbitrary image override or replacing per-allocation verification. Offline Go
probes read the project's actual minimum from go.mod rather than accepting an
older installed compiler. Installer fingerprints are recomputed only against the
reviewed five wiring files, with an identical fixture and the tunnel namespace
still reserved. Constructor detail assertions use the new exact record heading
and complementary region, retaining caption/neutral/CRUD behavior.

Old 67c/cecd CI and manual results retain their Source/Build attribution. The
latest historical proxy_cancelled remains unexplained; this rebase is not a
behavioral cancellation fix and does not authorize restarting its interrupted
probe. The separate unfinished error-snapshot draft is retained independently.

### Resume the unfinished finite error snapshot on the integrated base

Complete only the previously authorized defensive diagnostic draft: retain the
existing error chain's finite operation, session/stream context and connection
error snapshot before cleanup, without changing HTTP, authentication, deadlines,
queues, protocol, retries or workers. Ordinary memory tests must preserve error
text, Is/As, finite transport classification, raw sentinel identity and immutable
pre-cleanup values; absent/deeper evidence remains unknown or wins respectively.
No interrupted network/cancellation probe, new diagnostic endpoint, CI rerun or
causal claim about historical503. Keep the original transport provenance source
and exact allowed file set; update only the reviewed overlay hashes.

### Remaining shell-oracle integration before final source acceptance

The public application config now makes open-page tabs optional/off; the tunnel
UI operator must use the same public config as the existing main UI tests,
checking one list tab when enabled and absence of the tab bar when disabled.
Canonical URL/page2/detail/back checks remain unconditional. Short tenant lists
now use a native select; choose its public option through selectOption and keep
the existing longer-list control path. Both paths retain the real dirty-navigation
confirmation, final beta URL and editor unmount assertions. No product change,
new privilege, altered13 identity, injected ready state, retry or deadline.
Current published1ff CI proceeds naturally; first validate only the affected
original UI case on one new immutable artifact after current local verify cleanup.

### New CI integration seams (run48352908644, no historical503 attribution)

Actual preview-manager failure is the exact additional-inventory guard: the UI
base adds four cases. Register only these exact file/title/project/network-mode
rows; preserve the original reviewed row identities and reject unknown additions.
The two synthetic upload outcomes are classified fault-injected-live, the
existing frontend pending-detail case stays mocked, and the workspace shortcut
keeps its existing customers/live classification. No case is removed or skipped.

Actual evolution failure compares a Create return (not hydrated for display)
with Get after the generator's new owner-display enrichment. Take a real Get
snapshot before evolution, require its exact owner display from the known local
fixture, and compare every other field against Create. After Activate likewise
verify the mutation response against an actual hydrated read, then retain full
read equality, audit rollback, grants, stale version and checksum assertions.
Do not change product DTO/auth/owner resolution to make the oracle pass.

Fresh-prepare ordinary logs establish only an assertion failure. Source shows
the command extension's exact generated compare slot anchor gained 'changed';
adapt the one exact anchor, preserving its count guard and single command's
read+write Decision/version/audit semantics. Confirm with the actual affected
producer, not a claimed retrospective line attribution. No new controller,
protocol probe, timeout/retry change or broad local13/capacity rerun.

### Remaining UI-oracle boundaries from current CI and bounded local cases

Current CI also fails normal/strict OIDC's first CRUD case, generated dual-instance
fixture and production presentation/default-product cases. Preserve original
identities and assertions. One actual local OIDC run at6df failed exactly at
oidc.spec:84 full-ID cell visibility; use the public EntityId expansion and still
require the complete exact subject. One original danger case on e1 artifact
(driver6df) failed at contrast helper:20 because the active confirmation dialog
intercepts clicking the background heading. Reset focus with native Shift+Tab
inside that dialog; retain all contrast/hover/focus/active/forced-color thresholds.

Source inspection additionally requires the account menu for authenticated
language selection (public Login keeps ToolsDisclosure), explicit record-panel
scoping where list/detail coexist, correct qualitytasks displayField title, the
new ChangedMark in conflict comparison, and includeHidden at the deliberate
second-instance-under-backdrop test seam. Do not hide/remove dialogs or suppress
strict duplicate checks; choose the actual component/region. No business/auth,
CSS, generated-product bytes or deadlines change. Validate affected original
cases against one new immutable candidate; old red records remain original.


### Rebase follow-up: original visual consumers

The original consumer case reaches About while the new shared drawer's dirty
dismissal confirmation is still modal. Explicitly choose Continue Editing and
require the original draft value, then Cancel and Leave before opening About.
Clipboard fallback reaches its full-ID and real copy/paste assertions, then fails
at the retired return link; close the actual detail panel and retain all malformed
identifier/overflow assertions. These are test-only presentation adaptations.
Use one immutable candidate for affected original cases and the rich generated
qualitytasks producer. Do not alter production, auth, clipboard permissions,
timeouts, original case identities or acceptance thresholds.


Correction after actual mobile verification: the narrow detail does retain its
return link, whose exact accessible name now includes the visible left arrow:
“← 返回工单列表”. The previous hypothesis that it was replaced by the desktop
close button was wrong; c45 clipboard failed precisely at that replacement.
Use the actual exact mobile link in both original cases; retain the desktop
close button and all return-state assertions. c45 other five selected cases pass,
including desktop CRUD, danger contrast, literal brand, English320 and guarded
draft/About. No product or artifact changes; recheck only the two mobile cases.


Rich downstream at8b completed12original cases:10passed,2failed, all cleanup
success. Constructor passed. Hidden-detail failure is after Leave/Back: the shared
module H1 remains present while navigation is pending. Require exact list URL,
absence of detail and editor before Back, keeping the original detail-return
assertion. Conflict failed because the has-locator included its dialog ancestor
inside each comparison section; use a relative exact heading locator, preserving
the Concurrent value+ChangedMark and explicit adoption/save assertions.

Test-only correction: reuse the already generated child, copy only the corrected
original fixture and commit that test; recheck only the two original failed cases
through the existing Environment, fresh allocations/retry0. Require every emitted
product file still equals the producer's recorded SHA before/after. Old producer
report remains10/2, not rewritten; new CI will execute the complete new candidate.
No SQL, generated product, production navigation or timeout changes.


Targeted rich conflict now passes with the correct relative section locator.
Detail follow-up stops at my newly added unscoped complementary count: the shell
sidebar is also complementary. Scope only the exact record.title region; do not
change the UI or infer that sidebar persistence is a navigation failure. Recheck
only this original case on the unchanged generated child product. Preserve the
27a follow-up and original10/2 reports.


### Confirmed shared-view editor lifecycle defect

The2a original generated detail case reaches list URL with the named detail gone,
but the dirty editor is still visible (failure :128). Source useCrudPage keeps
its editor across shared-view id/query moves; only its notice resets on route
commit. Ranked explanations: (1) persistent shared component retains editor state,
matching source and the completed-navigation snapshot; (2) drawer exit animation
would eventually hide it, contradicted by timeout and editorOpen having no path
reset; (3) navigation did not commit, contradicted by exact list URL and absent
named detail. Original Back then meets another dirty guard. No cancellation or
gateway inference is involved.

Minimal production correction: at the existing committed route.fullPath watcher,
close the editor as existing closeEditor does, without changing its draft data,
unknown-outcome flags, authorizations, epochs or request lifetimes. A rejected
navigation leaves route.fullPath unchanged, so Continue Editing retains its draft.
Do not react to permission refresh or proposed URL/hash independently. The exact
original generated test already supplies a real router/drawer red regression;
its accepted list move must hide the editor before Back. Validate that test, plus
the existing dirty browser-Back cancellation case, lint/state/build. Schema and
permission matrices unchanged. No new framework, endpoint or global registry.


Shared editor correction is green on the complete original generated detail
case (be03 root, exact child, all generated product SHA still unchanged), plus
the original browser Back/current-tab dirty cancellation case at exactbe03
(21.65s exit0, clean/unchanged/checkout removed). Web state52 and lint pass.
The English no-enum mobile fixture has the identical exact-name mismatch at its
return anchor; include its actual visible arrow while retaining return/filter
assertions. One original inventory producer validates its three cases. No new
behavior change beyond the committed-path editor dismissal.


### Current CI fresh downstream boundary

417CI fresh-runtime ordinary result has four actual cases: normal command times
out, read-only command fails, other two pass. The current generated contribution
places activate only in the existing detail-actions slot; module:stocktasks's own
fixture already follows detail, while web/tests/fresh-application still expects
the command inside a list row and expects a read-only command before opening any
record. Adapt only these two original UI call sites: open the real detail, retain
exact command, observe one successful POST/updated state, close before tenant
switch; reader opens a real record and still requires disabled command. No grant
or product UI changes. Existing retention deliberately fails the first case and
requires exactly one of four failures; the unrelated read-only oracle can violate
that requirement. Do not weaken the negative-control assertions or assume its
whole cause until it runs correctly.

Reuse the existing fresh6df prepared application/release source, with only root's
committed shared-CRUD lifecycle fix and this exact fresh fixture copied into its
foundation. All installed generated contribution files must retain their original
bytes. Make an explicit derived child commit/build/report (do not rewrite old
producer report), then original runtime4 and retention once serially via existing
Environment. Preview-manager's separate verify-draft-and-update failure still
needs its own actual original-case local evidence; do not merge these causes.


417 original preview integration reproduced locally at verify-draft-and-update.
Its private original failure points to preview-browser:28:238: the broad dialog
locator matches the business drawer and the still-exiting confirmation (strict
mode), at not.toBeVisible after explicit Leave. Earlier draft value/focus, old
Build and zero-write assertions passed. Do not change clocks/polling/production
modality: name the actual 新建项目 dialog and exact 项目名称 input, preserving every
original refresh/version/focus/no-replay assertion. Reuse417 product artifact with
new operator helper, explicitly binding their different Sources; next currentCI
will rebuild current Source itself. No extra live-preview round or blocked probe.


CurrentCI additionally has fieldmatrix2 failures before UI depth and the same
dual-instance timeout. The exact dual-instance case passes locally again atca8
(23.41s, retry0, cleanupsuccess); do not declare its CI cause fixed or raise its
timeout. The keyless ordinary result currently drops every first assertion
location, so a next natural run cannot distinguish the timeout boundary.

Minimal test-report-only attribution: failed attempts may include a finite class
and a structured error location only when it belongs to that exact discovered
spec file. Emit the known spec path, bounded positive line/column, or null; no
message, stack, selector, URL, body, identity, credentials or arbitrary error name.
Successful/discovery attempts remain byte-shape compatible. Two memory unit cases
cover valid location, foreign-file/invalid bounds and payload non-disclosure;
selection, retry0 and result completeness guards are unchanged. This is not a
fix or retrospective cause for the CI timeout.


### Fieldmatrix fixture outside the existing string contract

The two original cases reproduce atde15, first POST assertion :19, actual400
versus expected200. The fixture sends an interior newline in notes. Generated
validText explicitly rejects all Unicode controls, and its unchanged frontend
validator matches; all other values fit the declared bounds and body limit.
Do not loosen this existing input contract or alter generator/SQL. Keep the old
newline input as an explicit400 negative control, then use a legal500-character
notes value with every other extreme unchanged. The valid request must still200,
all ten fields/groups,2 viewports, editor width, exact summary/amount and overflow
assertions remain; additionally require exact notes in the real editor. Existing
pre-wrap display support is unchanged, not a new multiline input contract.

Reuse an isolated child worktree of the original generated fieldmatrix app; copy
only this root fixture, commit it, verify every emitted product SHA before/after,
then run both original cases once. Old2fail producer report is preserved. The
finite failed-attempt position now actually identifies this assertion without
exporting its raw message. The reporting tests total24 including the real generic
timeout-plus-secondary-location shape; this supersedes the earlier planned two
new units count (three were needed).


### Spec correction: dedicated recovery must remain PG17

Independent Spec4507 found a real P2: restore used fixture none, which now creates
PG16 baseline Datasets. A successful PG16 restore does not fulfill the explicit
PG17 restoration requirement; keep every historical result/image unchanged.

Add only a finite internal test fixture tunnel-restore: a supplied verified
artifact, test mode and prepareOnly are mandatory; no TLS/reuse/backup topology
overrides and no Environment application start. Select the existing frozen
postgres17 definition, skip seed as none did, label its exact restore purpose and
keep the same identity/ownership/cleanup checks. All ordinary fixtures keep PG16.
No arbitrary image/env override, new resource budget, protocol or schema. The
existing restore caller selects this profile and requires both real
server_version_num values in [170000,180000), binding them into its summary.

Pure tests cover both fixed image selections, unknown/preview selectors and
invalid allocation/start paths before any resources. Run the original real
independent restore once on the corrected profile after the currently running
4507 full verification naturally completes; no cancellation or resource overlap.
The final corrected frozen candidate also requires complete verify/explicit PG
under the repo matrix, and exact final CI;4507 is not relabeled as that Source.

### Keyless CI early-failure stage boundary

The exact39da downstream package passes the local pure verification prefix in
both tmpfs and disk modes, while its CI early assertion remains unlocated. Do
not infer a product fix. Extend only the existing bounded stage-log summary to
retain a failed stage from the existing timing records, restricted to the finite
verify.sh stage names. Unknown/malformed stages produce no such field; success
does not expose it. No raw error, source payload, identity, URL, argv or token.

AC1: preserve the original command exit and all existing classification fields.
AC2: a real ci-step fixture failure exposes only an allowlisted failed stage.
AC3: malformed/unknown stage names and success expose no extra stage value.
No permission/schema/runtime/protocol/budget/CI DAG changes. Verify with ordinary
in-memory summary tests and the existing private stage command test; no new
services, retry, browser or cancellation experiment is required for this change.

### Dual-instance field oracle binds its own popup

The CI failure is now localized to the global option click at generated.spec207.
The original case passes with the exact CI-version headless shell; a single
test-only controlled two-second enter/actual-finish schedule also passes with two
animations, first combobox focus and visible list preserved. Do not change
product focus/transition code or claim historical CI cause closure.

Correct the source-visible locator ambiguity only: when two generated selects
coexist, select the first field's list through its actual aria-controls binding,
require that list visible and the exact option enabled, then keep the real click.
All instance ID/description/lifecycle/no-mutation assertions, case identity,
deadline and original single-instance keyboard checks remain. No permission,
schema, runtime or budget impact. Validate the original named case and lint,
then exact-head CI; keep all previous failed/passed Sources separately.

### Finite action-state attribution for keyless CI

E9 CI fails the new own-list visibility assertion at generated.spec211, before
click. Same-version original and two bounded state schedules pass locally; the
already-expanded ArrowDown precondition also passes once. Do not apply a focus,
select-toggle or product fix without a demonstrated defect.

Extend only the existing failureDiagnostic formatter: an error with the existing
same-spec location may additionally map bounded framework text to a fixed enum
(not-found/not-visible/not-enabled/pointer-blocked/unstable/detached/ambiguous).
Unknown/foreign errors add no field. Preserve kind/location, success shape,
selection, retry/deadline, original case and receipt/safety semantics. Never
export error text, locator, DOM, URL, values, arbitrary error names or payload.
AC1: finite known classes survive with no sensitive text. AC2: unknown and
foreign positions stay unknown. AC3: original identity/receipt regression suite
remains green. Verification is pure formatter units and syntax; no browser or
service is needed for this diagnostic-only delta. Final exact-head CI remains
required; this does not explain or repair historical CI failures.

### Concurrent-editor structural test waits for completed entrance

The new shared StarterRecordEditor has an opened callback; CSS visibility alone
is not its completed entrance. This case's purpose is two-instance description
and lifecycle isolation, not input while two modal entrances are in progress.
Keep all initial ID assertions before the new precondition. Then allow the actual
two-frame CSS start, await only finite running animations on both real editor
overlays, require unchanged description relations and no mutations, and perform
the existing keyboard/real option click. Animation rejection remains a test
failure. No sleeps, retry, extra deadline, disabled motion or product hook.

This is a test-readiness contract correction, not proof that late focus caused
the historical CI red; the bounded controls did not reproduce that cause.
Permissions/schema/runtime unchanged. Verify the existing original case and lint
with the same CI-version headless shell, then required CI and narrow review.

Correction before publication:41e's custom all-subtree animation wait fails with
AbortError in the original local case. It overcouples structural readiness to
every field transition; do not swallow that failure or change product animation.
Remove the custom promise/RAF/animation traversal. Reuse Playwright's existing
scrollIntoViewIfNeeded stability check on both actual drawers; preserve all
pre/post relations, keyboard and normal click. This checks stable geometry,
not a claim that every callback or CSS animation is finished. The documented
contract is https://playwright.dev/docs/actionability (press has no Stable check;
scrollIntoViewIfNeeded does). No added options/deadline/force/loop or services.
41e failure remains as a test-readiness implementation failure, not CI causality.


### 2026-12-12 latest-main identity integration (before rebase)

Fixed inputs: tunnel ef6a793f7ce05bf4c8485ab965224c796bc8e66a;
origin/main 39ea2963756c69dece55c9cc8b1ae2e79090074e; common ancestor
eff01b57f6d4a77cf9a967d0da818e11fb1e15d5. Read-only merge preview finds
55 shared changed paths and32 final-tree conflicts; actual rebase conflicts may differ.

The user explicitly selects the new main identity model without legacy
compatibility, and supports all current provider capabilities with honest remote
revocation latency. This supersedes the old membership-range/Manager/profile/JWT
assumptions in009 and older task instructions. Enabled membership remains required;
platform assignments never confer tenant business access. Per-key role ranges,
required-key intersection, tenant/owner filtering, versions and transactional audit
remain. Do not restore deleted localauth/externalauth or retire-guard exceptions.

Scope: rebase the feature branch onto the fixed main, preserving a recovery ref;
adapt the trusted gateway authentication interface to verified opaque local/OIDC
session references; use the new identity services for each live check, including
refresh/introspection as appropriate. Keep control/gateway/edge cookies isolated.
The transport, device generations, registration and target policy remain separate
from human identity. Do not infer cancellation causes or resume interrupted probes.

Permissions: tenant membership+declared per-key ranges control sites/agents/apps;
connect remains distinct from read/manage. Fixed tenant owner role gets only
explicit installed catalog keys; no wildcard/admin shortcut or ambient role grant.
JIT creates bare accounts only. Providers/roles/member governance follows main.
No automatic old account/tenant/owner mapping or migration of old preview data.

Schema impact: main0012_identity_tenancy and0013_provider_renewal_observation
remain byte-identical. The unpublished tunnel0012 must move to a free later
sequence. Preserve existing committed SQL checksums; any human-session storage
constraint change uses a separately reviewed appended migration. Update catalog,
minimum grants and complete restore inventory from the actual current stores;
never retain a fictional29-table denominator or bypass nonempty replacement guard.
Restore must quarantine all restored local/OIDC/gateway/machine trust before use;
new main encryption/session keys replace old JWT-key-specific assumptions.

Exclusions: no old-identity compatibility layer, data adoption/drop of existing
operator databases, protocol/budget/retry changes, new agent/control platform,
old resource cleanup, deployment or main push. Existing previews/evidence retain
original Source/Build. Rebased Source needs its own acceptance.

Numbered integration acceptance:
MI01 fixed-main ancestor, feature/worktree isolated, recovery ref, no source drift.
MI02 default-off preserves main routes/readiness and no tunnel worker/secret need.
MI03 local opaque and all supportedOIDC modes verify through canonical live services;
invalid/oldJWT/cross-host credentials fail, no external-cookie fallback.
MI04 enabled membership, role/assignment changes, tenant/account/provider disable
and logout stop affected access; tenant/owner/connect/transaction invariants hold.
MI05 local governance revocation keeps original bounded detection. Remote IdP
revocation follows introspection or short-session/refresh capability; no universal
10-second remote guarantee for providers without introspection. Local provider
and account disable are still immediate DB facts checked by tunnel revalidation.
MI06 mainSQL immutable, unique migration sequences, fresh install/catalog/minimum
DML and independent whole restore/quarantine tested against current schema.
MI07 capabilitiesv4/spaces/new login/no-tenant flow and UI draft/keyboard/material
handling preserve authorization and original13 identities; no weakened assertions.
MI08 keyless full CI/partial-diagnostic guard and sanitized failure summaries stay;
tunnel job/receipt/minimum/restore/nested/provenance/cleanup remain required.
MI09 clean final candidate full verify plus applicable PG/Keycloak/strictTLS,
tunnel13/current artifact visual and independent source review; historical green
is not relabelled. Record command-level versus direct-case evidence separately.

Verification sequence: development syntax/retired-contract/compiler and focused
identity/gateway/grants/migration/browser checks first; freeze once integration
converges, then bash scripts/verify.sh with dedicated PG and appropriate specialist
commands/current CI. Mixed auth/schema/runtime/runner impact requires full local
acceptance. Do not start full gates while replaying historical commits.


MI03 interface detail: both auth services expose a trusted internal hash-reference
entry which calls the same canonical verification implementation as raw-token
HTTP authentication; no route accepts a hash. Capture requires the authenticated
context's kind/hash and rechecks the matching Principal. References expire at the
session absolute deadline, while canonical OIDC refresh retains its own short TTL.
A finite standard/control auth_profile column onOIDC sessions/flows prevents a
relabelled edge cookie or flow becoming a control grant even in one database.
HTTP cookie names are fixed constants selected by deployment tunnel enablement,
never caller/provider JSON. Local explicit header credentials still use canonical
local sessions, and no restricted password-change session can launch a gateway.
Quarantine clears sessions/flows/provider-check receipts and machine/gateway trust;
provider secret encryption keys remain usable, not blindly replaced.

MI07 fixture detail: the source-built acceptance-only tunnel fixture reuses canonical
identityadmin/providers/passwordauth and testfixture seams. Offline bootstrap creates
only its explicit local operator/tenant owners. Online provider testing uses the real
owned Keycloak and exact deployment SSRF/CA policy. Real OIDC JIT is observed bare
before explicit persona grants; no issuer/sub row is inserted by tooling. Separate
owned contexts prepare edge personas before the original cold cache-clear/load.
A platform-only persona proves no tenant bypass; a distinct tenant-owner governor
performs audited role/member changes. Persona configuration is once-only and never
reapplied after revocation. Main full/partial CI selection includes tunnel+release,
while a partial diagnostic can never satisfy starter-gate.

The finite advanced declaration now names access/identitystore/passwordauth/oidcauth/
audit and has no extra module-specific encryption secret. The existing main OIDC
vault secrets remain owned by main identity configuration and optional for local
mode. The compiled exact declaration validator changes together with the JSON;
unknown dependencies/secrets/hooks/budgets still fail closed. No published module
version is claimed from the historical unmerged candidate.

MI06/MI09 review correction: the original delivery oracle also retains all six
optional tunnel tables in its exact inventory/digests and verifies 24 independent
SELECT/INSERT/UPDATE/DELETE default-off denials. Its generic unknown-table refusal
stays. Main's new Go license collector retains its all-replacement refusal except
the single existing pinned remotedialer local patch, with the exact existing
whole-tree provenance verifier before reading its license/notice texts. The
release inventory covers all four shipped Go executables. This is build metadata
integration, no transport/product behavior change and no arbitrary replacement.

The Keycloak fixture online provider requests only openid/profile/email, matching
main's standard provider defaults and this fixture's proven introspection mode.
Do not request offline_access when the isolated realm has not granted offline token
capability. This does not change product provider scope configuration or refresh-only
support; the existing generic OP/canonical-reference tests exercise that separate
capability. No IdP role/permission is granted merely to make this fixture pass.

Post-JIT browser synchronization uses main's public shell refresh and actual space
selection after explicit fixture governance. Hash navigation alone does not reload
the canonical context cached while the account was bare; never inject capabilities
or change production routing/authorization to satisfy the fixture. Wait for the
real alpha option before selection, then retain exact Workspace and navigation
assertions. Bare/platform-only personas still select no tenant.

Restore the prior tunnel-only content inert boundary lost during main39 replay.
A tunnel capability refresh keeps the existing visible editor/focus mounted and
editable, while its available/snapshotReady/submit guards reject every write until
the fresh context and list snapshot are ready. Unavailable/initial/loading states,
session epochs, authentication changes and every other module retain main's inert
behavior. Original held-refresh pointer/Enter/dispatched-submit zero-write and
focus assertions are the regression oracle; do not change them.

The UI expiry fixture expires exactly its current control-profile browser session,
selected by the SHA256 of its own validated opaque cookie. Other owned preparation
contexts can legitimately create additional sessions for the same account; do not
expire all account sessions or relax the exact one-row assertion. Cookie value and
hash remain private and are never included in the browser report.

CI48934503641 exposed two presentation-only test seams against main's shared
detail UI. Constructor fixture's DTO declares title, not name; require the exact
created title before awaiting its actual detail heading, then retain caption and
neutral-tone checks. The shared mobile back link renders its arrow aria-hidden;
use the unchanged main accessible name, not decorative arrow text. All clipboard
denial, selection, native copy/paste, CRUD and malformed identifier assertions stay.
No production/authorization/runner/schema/budget change. Verify the original named
module-quality case and the existing rich qualitytasks default group (12 declared
cases), lint and source review. The passed5c fullverify remains5c evidence; its
executed files and implementation bytes are unchanged, not relabelled to newSHA.

After CI48934503641: original readonly case passes locally once (no reproduction),
UI failure remains unknown before connector preparation completes; never attribute
these to old503 or declare them fixed. Add only finite controller-login phase and
error-class/source-position attribution at existing awaits, preserving the original
error, deadline and workflow; propagate an owned persona context's failure before
its finally close. Verify failure identity/privacy/parent propagation with existing
in-memory attribution units, not a new browser or protocol probe.
Original expiry case locally reproduces4!=2 after35s live streams. Expire only the
two current transport application sessions for the exact owner and alpha tenant,
not the additional non-stream sessions created during explicit persona preparation.
Keep exact two-row assertion and original both-stream/new-request10s oracle.
No product cancellation/auth/deadline/budget/schema changes.

CI48941509982 finite follow-up (main39 integration, test-only):
- MI10: restore main's exact accessible mobile inventory back-link name
  `Back to Inventory`; decorative aria-hidden arrow is not part of its name.
  Keep original 320px detail-close/filter-restoration and all CRUD assertions.
- MI11: verify the existing generated inventory/no-enum three-case group on the
  fixed new source, generated business files unchanged, actual1/retry0/cleanup.
- Permissions/schema/runtime impact: none. No identity, authorization, SQL, UI
  implementation, deadline, budget, runner, CI event or case inventory change.
- Commands: node --check scripts/fixtures/inventory-e2e/inventory.spec.js;
  web lint; python3 scripts/verify-default-experience.py --module inventory
  --out <owned evidence path>; original two-axis source delta review.
- Provisioning's missing empty state at line89 remains UNKNOWN. The exact current
  case passes in local full verify; no product/router/test timing correction is
  justified solely from that remote assertion. Preserve the failed CI unchanged.

CI48945066992 diagnosability follow-up after bounded local reproduction:
- MI12: extend only existing finiteBrowserError with fixed operation and reviewed
  browser-error-code enums, derived solely from the first bounded API error line.
  Unknown values remain unknown; no raw message/URL/locator/body/header/identity
  is serialized, no original error object or throw is changed.
- MI13: persona failure propagates its already-collected existing HTTP events to
  the parent report alongside attribution, before original context finally-close.
  This is a point-in-time snapshot, not a promise that all observer jobs settled.
  No added observer wait, new request, retry or deadline.
- MI14: existing memory unit seam must prove code/operation distinction, unknown
  and misleading-input redaction, target-closed without guessing its initiator,
  original exception identity and event propagation through the actual helper.
  Commands: node --test scripts/tunnel-attribution.test.mjs; node --check on the
  two helpers and test; web lint:starter; fixed incremental two-axis review.
- MI15: no permission/schema/production/browser-traffic/protocol/admission/resource
  or case-identity change. After review use one normal stable feature push/current
  workflow; never call the diagnostic addition a fix for either historical failure.
  No repeated local preparation or full13/native/PG/preview/capacity required.

MI12 source-review correction: the fixed reviewed ERR_HTTP2_PROTOCOL_ERROR code
contains a digit. Permit canonical digits in the bounded token parser, while the
unchanged finite whitelist still decides which values are reportable. Unknown
HTTP3/future strings remain unknown. Add a memory-only HTTP2-positive/future-code
negative regression; no HTTP2 behavior/configuration or network test is changed.


## MI16–MI23: core tunnel acceptance independent of an external IdP

User direction: core tunnel functionality does not require Keycloak. Separate the
core and OIDC acceptance dependencies; do not delete security assertions or claim
that the historical IdP username timeout has been fixed.

- MI16: `tunnel` becomes the canonical-local core suite (11 cases: permissions,
  UI, cancellation, six local governance/session/database revocations, capacity,
  reconnect). `tunnel-oidc` independently retains cold dual-RP bootstrap and all
  seven existing OIDC-backed revocation cases plus isolated independent-edge-identity (9). All 13 historical behaviours
  remain mapped; six core local-session revocation variants are additional coverage.
- MI17: the core allocation creates no Keycloak process/provider/realm/client and
  requires no Keycloak image, readiness, admin request or retirement. It uses the
  existing passwordauth opaque session and online identityadmin fixture operations,
  never JWT, injected identity, roles from request hints or a test auth bypass.
- MI18: local personas are explicit disposable accounts, mandatory initial password
  rotation and the same tenant/owner/per-key governance matrix. No production auth,
  schema, migration, permission matrix or HTTP/session behaviour changes.
- MI19: device registration no longer prepares edge human identities. Only the cold
  OIDC case explicitly prepares the two RPs before its cache/load intervention; the separate identity case
  prepares only its own connector RP.
  Core permissions prove that control connect never authenticates the edge. The
  independent edge identity200/read403/write403 remains in its own OIDC case;
  gateway stripping of Authorization/x-token is unchanged.
- MI20: UI/session expiry, admin governance and manual acceptance requests use the
  actual session kind. Local headers come only from the UI's issued opaque token
  on the same origin; never add headers to arbitrary gateway/upstream requests.
  Preserve exact identity, forbidden writes, single POST, audit and 10s local
  revocation/stream deadlines. No timeout increase, retries or oracle relaxation.
- MI21: both suites use the existing Environment, immutable artifact and exact
  owned cleanup/material provenance. Fixed local/OIDC profiles are validated before
  allocation. Historical `tunnel/v1` previews retain their OIDC shape and lifecycle;
  no active preview, lease or unrelated resource is changed.
- MI22: CI runs core and OIDC as separate required jobs/receipts; no shared job
  prerequisite on IdP success. Keep Source/Build/discovery/attempt/raw/index/cleanup
  validation and the full inventory/DAG, adding the OIDC job explicitly.
- MI23: check nearby unnecessary dependencies: IdP image/readiness/retirement,
  seedEdges implicit persona preparation, OIDC-only raw-fetch/cookie assumptions,
  CI job/receipt attribution. Keep real PG, browser, device registration and network
  isolation where they exercise the core contract; do not create a generic fixture
  framework or redesign the runtime/transport/cancellation machinery.

Numbered acceptance: (1) core discovers exactly11 and OIDC9; (2) setup core excludes
IdP image and live core proves no IdP/provider while real local session works;
(3) original readonly/tenant/owner/connect matrix retained; (4) cold and seven
OIDC revocations retained; (5) six core revocations keep actual10s stream evidence;
(6) exact cleanup for both profiles and old previews; (7) both required jobs and
complete independent receipts; (8) all product/auth/SQL bytes unchanged outside
acceptance-only fixture commands. Permission/schema impact: none in production;
fixture account creation is operator-owned disposable governance only.
Verification: affected Node profile/setup/mount/receipt/CI tests; Go fixture unit
checks; original targeted core permissions and OIDC cold; clean-candidate full
verify plus applicable PG and both production suites, source review and normal CI.
Keep all prior failed runs and source-specific evidence unchanged.

Core isolation is exercised explicitly in its permissions case; its real NIC,
direct-access rejection, own target/control positives remain. Only the IdP endpoint
positive is conditional on the OIDC fixture actually owning that component. Core
network isolation is not available solely as a side effect of the OIDC cold case.


## Finite upstream I/O boundary observation for natural proxy failures (post-c058)

Scope: extend only the existing `newApplicationProxy` ErrorHandler ->
`Module.proxyFailureObserver` -> `ModuleEvent` -> existing private runtime
`tunnel_event` logger -> `tunnel-proxy-evidence.mjs` projection path. Keep
gateway-generated request-ID binding, private log SHA/instance/source binding,
byte limits, duplicate-ID rejection and private original logs unchanged. No
HTTP/error/callback/timeout/cancellation/authorization/slot/retry/target change,
no error wrapping or replacement, no production observer/framework/worker or
per-I/O logging. Disabled observation allocates no failure callback and emits
no event/output.

Finite field contract (private runtime log snake_case -> existing evidence
projection camelCase):
- `upstream_dial_state` -> `upstreamDialState`:
  `not_started | in_flight | failed | connected` (old/unrecognized logs project
  `unknown`). Sampled at failure before cleanup; `in_flight` distinguishes a
  request whose transport failed while its dial was still admitted/in-flight.
- `upstream_first_read_error_class` / `upstream_first_write_error_class` ->
  `upstreamFirstReadErrorClass` / `upstreamFirstWriteErrorClass`:
  `none | eof | cancelled | deadline | connection_closed | closed_pipe |
  stream_limit | frame_limit | buffer_limit | queue_limit | protocol | credit |
  websocket_closed | tls_verification | timeout | unknown`. First terminal I/O
  error class observed by the existing `requestConn` wrapper; the original
  error value is returned unchanged so sentinel equality/Is/As and transport
  classification are unchanged.
- `upstream_first_io_operation` -> `upstreamFirstIOOperation`:
  `none | read | write | unknown`. Under the wrapper's diagnostic lock, the
  operation whose error completion was observed first by the wrapper.
- `upstream_local_close_state` -> `upstreamLocalCloseState`:
  `not_started | started | unknown`. Whether local `requestConn.Close` or target
  context-AfterFunc close was already observed at the wrapper lock point where
  that first error completion was recorded; a local close observed after a
  remote EOF never rewrites the recorded first boundary, while a read error
  observed after local close is marked `started` rather than called a remote
  root cause. If no terminal I/O error was observed, state is `unknown`.
  The underlying I/O return and the diagnostic lock acquisition are separate
  steps, so concurrent Read/Write goroutines cannot use these fields to claim
  physical ordering or a root cause; controlled injection tests retain their
  known injected order. `remotedialer.ErrCredit` maps to finite `credit`
  (`window_credit` from `transportevent.Classify` is explicitly normalized).

Hypothesis / discriminating signal: natural `gateway_proxy_failed` events with
`proxy_cancelled` and active request/root/lease contexts can arise from
different boundary orders (dial still in flight vs connected; remote EOF/read
before local close vs local close before closed read; pending write error).
The fields record boundary order and local-close precedence, not a causal
claim. Same-shape `cancelled`+active events with identical new fields remain
not uniquely attributable. Existing `device_transport_ended` AgentID/
Generation/Connection private fields are not projected into public proxy
evidence and no same-connection join or proximity-time inference is added;
that device reason remains only related evidence. Old historical CI failures
remain unknown/unchanged; existing c058/9fd invariants are not reverted.

Verification: targeted memory-only Go race tests for the new finite fields,
error/HTTP value preservation, normal-200 no-event, lifecycle states and
whitelist canaries; affected Node tunnel evidence tests including invalid
request ID/SHA/source/duplicate/limit/ASCII-canary rejections; local ci-summary
regression tests. No full, build, CI dispatch, human preview/DNS/tunnel/CA/DB
change; no push before root review.
