# Agent-native Enterprise Starter

This is the sole repository-wide Agent instruction file. Humans and Agents share
the [maintained documentation](docs/starter/README.md); read the
[architecture](docs/starter/architecture.md), [operations](docs/starter/operations.md)
and [development workflow](docs/starter/development-workflow.md) before making changes.
Use the [module index](docs/starter/module-index.md) and [API contract](docs/starter/starter-contract.md)
for task-specific context.
Keep the repository Go module name (`github.com/XUJiahua/starter/server`). The stack is
Go/Gin/GORM + Vue 3/Element Plus; do not introduce a replacement frontend framework.
License text, attribution, branding and persistent copyright banners are
editable task content, not immutable project-protected items. Follow the user's
explicit scope and [branding and licensing maintenance](docs/starter/application-branding.md#许可证署名与品牌维护规则) for these changes.

## Delivery contract

Read and follow [Starter development and delivery workflow](docs/starter/development-workflow.md)
for every task. It is the canonical lifecycle and execution policy; this file remains
the Agent entry point and business/security contract. Use the linked specialist
manuals for exact commands and acceptance criteria rather than maintaining duplicate
rules here.

Use the workflow's isolation, verification, acceptance, independent review and
merge requirements. Start with `bash scripts/verify.sh --plan`; during development use
quick feedback and focused verification, and record a stable candidate before starting
full acceptance (see the workflow's [candidate freeze](docs/starter/development-workflow.md#4-冻结候选与最终本地验收)).
Explicit task instructions take precedence over defaults, not over unwaived safety
and evidence requirements. Do not create per-tool policy copies or a second task
status/Agent-memory system; maintain active requirements in the existing Issue/PR.

Business reference: `server/internal/starter/projects` and `web/src/view/starter`.
Only the [offline generator and independent verifier](docs/starter/generator.md)
are supported; preserve exact replay and fixed independent acceptance.
Retired legacy online templates are not a development path. Do not directly read
implementation files in `node_modules/`; consult official documentation, lockfiles
and repository usage instead.

## Business invariants

- A business service accepts context and obtains identity with `identity.FromContext`;
  database access is constructor-injected.
  Identity is attached only after token validation and a live enabled-account lookup.
  Never derive identity, tenant membership or scopes from query/body/header hints.
- Tenant identifiers select a resource; membership is verified independently from the database.
  No implicit admin bypass. Apply tenant + owner scope to list/get/update/delete, before pagination.
  Runtime roles supply per-key ranges; enabled membership is the tenant boundary.
  AuthorizeAll reads every dependency in one SQL snapshot and one Decision scopes pre-read and mutation.
- DTOs explicitly list allowed fields. Tenant and owner are assigned by the service.
  Follow the [API contract](docs/starter/starter-contract.md), including data arrays
  and limit/offset for business lists.
- Navigation, modules, permission keys and action dependencies are declared in code.
  Only the current installation model and forward migrations are supported.
- Mutations and audit writes share a transaction. Require version checks for update/delete.
- Migrations are append-only and checksummed. Use the offline migrator, never AutoMigrate,
  schema creation or seed mutation in production HTTP handlers or startup. Never
  forge a migration ledger, rewrite historical SQL or automatically drop existing data.
- New business code must not import global configuration/database handles, HTTP auth claims,
  or generator/MCP packages. HTTP adapters and startup wiring are the integration boundary.
- Legacy data imports require explicit tenant/owner mapping and data-backfill acceptance criteria; platform roles never imply tenant access.

## Review evidence

Check success, unauthenticated access, foreign tenant IDs, same-tenant foreign owners,
read-only writes, revocation, forged owner/tenant inputs, stale versions and audit rollback.
Keep verification fixtures disposable and local. No external credentials are needed by CI.
Retired legacy platform, plugin and online tool routes must remain unregistered for every identity.
Identity has accounts, tenants, members, roles (permission to range), and assignments.
Online governance uses fixed platform administrators/tenant owners and custom tenant roles.
For role create/edit and assignment/revocation, the complete affected role permissions
must fit the actor's own per-key ranges; no own assignment changes. Built-in roles
are immutable; the actor cannot edit the matrix or enabled state of, or delete,
a role they hold (including paused assignments). Explicit platform assignments record reason and source;
platform governance does not grant implicit entry to a tenant.
The governance singleton lock, versions and transactional audits protect the last enabled
owner in every tenant and the last enabled platform administrator with a usable login path.
Only empty-store first administrator initialization is offline; no Manager/profile/generation.
Password and OIDC identities use the same local DB roles; platform roles never bypass membership.
For identity changes, also read docs/starter/oidc.md and run the disposable Keycloak job.
Never automatically bind on email/username, trust external roles, accept direct external tokens
on business APIs, or fall back to local credentials when an external cookie is invalid.
Providers with introspection require it on every protected request. Providers without it use
verified ID tokens, short sessions and refresh; renewal failure ends the session.
Exact issuer/sub JIT creates only bare accounts; mixed self-link needs both credential proofs.
Providers are online DB records, secrets encrypted/write-only, issuer immutable, disable-only;
all SDK traffic uses the SSRF-protected HTTP client. See [identity design](docs/starter/identity-design.md) for confirmed rules.
