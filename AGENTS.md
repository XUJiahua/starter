# Agent-native Enterprise Starter

`AGENT.MD` defines repository-wide Starter rules. This file
adds the Starter delivery and security contract; see also
`aiDoc/modules/starter-boundary.md` and `aiDoc/frontend-backend/starter-contract.md`.

Read `docs/starter/README.md`, `architecture.md` and `operations.md` before changing this fork.
Keep the repository Go module name (`github.com/XUJiahua/starter/server`). The stack is
Go/Gin/GORM + Vue 3/Element Plus; do not introduce a replacement frontend framework.
License text, attribution, branding and persistent copyright banners are
editable task content, not immutable project-protected items. Follow the user's
explicit scope and `aiDoc/relations/licensing-and-branding.md` for these changes.

## Delivery contract

Read and follow [Starter development and delivery workflow](docs/starter/development-workflow.md)
for every task. It is the canonical lifecycle and execution policy; this file remains
the Agent entry point and business/security contract. Use the linked specialist
manuals for exact commands and acceptance criteria rather than maintaining duplicate
rules here.

Non-negotiable entry checks: work from an isolated branch of current `origin/main`,
never directly push main or point development tooling at production; keep task scope,
numbered AC, permissions and schema impacts in the existing task/PR. Before merge,
require the exact final HEAD's applicable formal `starter-gate`, final local acceptance,
independent source review and applicable experience acceptance; recheck the current
main baseline. Draft/partial feedback is not merge evidence.

Business reference: `server/internal/starter/projects` and `web/src/view/starter`.
Only the [offline generator and independent verifier](docs/starter/generator.md)
are supported; retired legacy online templates are not a development path.

## Default execution workflow

Follow [the workflow](docs/starter/development-workflow.md) for isolation, early
preview, quick feedback, candidate freezing, diagnostic recovery, review, integration
and release. Start with the existing `bash scripts/verify.sh --plan` entry point.
Explicit task instructions take precedence over defaults, not over unwaived safety
and evidence requirements.

### Final local acceptance

The sole detailed [local acceptance matrix](docs/starter/operations.md#验证时机)
defines the conservative minimum for `--local`, full verification and applicable
specialist checks. Apply it using the actual semantics and affected consumers.
Toolchain and macOS limits, commands and evidence handling are maintained in
[operations](docs/starter/operations.md) and [testing](docs/starter/testing.md);
do not duplicate the matrix or pin tool versions in this file.

## Business invariants

- A business service accepts context and obtains identity with `identity.FromContext`.
  Identity is attached only after token validation and a live enabled-account lookup.
  Never derive identity, tenant membership or scopes from query/body/header hints.
- Tenant identifiers select a resource; membership is verified independently from the database.
  No implicit admin bypass. Apply tenant + owner scope to list/get/update/delete, before pagination.
  Runtime roles supply per-key ranges; enabled membership is the tenant boundary.
  AuthorizeAll reads every dependency in one SQL snapshot and one Decision scopes pre-read and mutation.
- DTOs explicitly list allowed fields. Tenant and owner are assigned by the service.
- Mutations and audit writes share a transaction. Require version checks for update/delete.
- Migrations are append-only and checksummed. Use the offline migrator, never AutoMigrate,
  schema creation or seed mutation in production HTTP handlers or startup.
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
Complete changed-role permissions must fit the actor's own ranges; no own assignment changes.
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
all SDK traffic uses the SSRF-protected HTTP client. See identity-design.md for confirmed rules.
