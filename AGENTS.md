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

- Branch from `origin/main` in an isolated Git worktree. Never push directly to `main`.
- Before implementation, record scope, exclusions, numbered acceptance criteria, permission
  matrix, schema impact and verification commands in the task/PR. Update them if scope changes.
- Generate only in that worktree, with a disposable development database. Commit generated
  sources, migration files and explicit seed commands. Never point development tooling at production.
- Use `server/internal/starter/projects` and `web/src/view/starter` as the business example.
  The offline startergen templates and fixed verifier implement the Starter contract;
  retired legacy online templates are not a supported development path.
- Select final local acceptance using the matrix below and in `docs/starter/operations.md`.
  Full local acceptance uses `bash scripts/verify.sh` (Go 1.27.2+ per server/go.mod, Node 24, pnpm 10.34.8 per web/package.json,
  Playwright Chromium installed), plus applicable specialist checks, including PostgreSQL
  via `STARTER_TEST_POSTGRES_DSN` as described in operations.md.
- Report commit SHA, commands/results, CI links, uncovered criteria and risks. A green
  `starter-gate` is necessary; a reviewer must still inspect the diff before merge.

## Default execution workflow

These defaults apply to every task; the user does not need to repeat them.
Explicit task instructions take precedence. Use the existing task/PR for scope,
acceptance criteria and a concise status record; do not create extra process documents.

- Start with `bash scripts/verify.sh --plan`. Run `--quick` during development alongside
  the smallest relevant reproduction. Use the suggested PR-only `ci-lanes:` jobs when
  remote feedback will change a decision. Group fixes before freezing the next candidate.
  Show a usable preview early and continue authorized work without repeated confirmation.
- Prefer native Linux on the host CPU (ARM64 on Apple Silicon). Use the existing
  `preview-setup.mjs` probe before expensive work. Explicit `--warm` and suite-specific
  `--prepare-images` may reuse verified public dependencies in an owned environment.
  Keep databases, browser profiles, credentials, test results and allocations separate.
  Match concurrency to available CPU, memory, disk and service slots. Prefer completion
  notifications. Record preparation, execution, cleanup and waiting times separately.
  Investigate over-budget stages before repeating work. Timing never changes a gate.
- For user-facing work, record the primary user task, applicable states and next actions
  before implementation; follow the existing visual system. Establish an early interactive
  preview and one complete user journey before expanding the UI, alongside necessary
  technical risk checks. Label mocked behavior explicitly.
- Name the experience owner in the existing task/PR. The implementing agent self-checks,
  the task lead actually walks the journey and inspects rendered pages, and an independent
  reviewer checks the resulting experience against the agreed journey and visual system.
  Screenshot existence, accessibility assertions and passing CI do not establish UX quality.
  Unclear next actions, incorrect state presentation or a broken primary journey block a
  product-ready claim. Record experience and technical acceptance separately; both are needed.
- Prove one minimal end-to-end path in the actual target environment early for platform,
  privilege, network or packaging changes. Mocks and containers do not prove native service
  behavior. Use an owned isolated target; never alter a shared host to obtain that evidence.
- Before reusing a semaphore, lock, connection or slot, trace its actual acquisition and
  release through every caller. Check the primary operation with the supported steady-state
  consumers active; an unchanged capacity limit does not establish availability.
- Check complete operational journeys, not only individual endpoints. Every displayed
  recovery or cancellation action must have a legal state transition and permission path,
  including after stopping the old process and before publishing its replacement.
- For repeatable operations, include the next use in the first working slice: after upgrade
  and rollback, prove that retained resources can be retired and another candidate prepared
  or cancelled. Define supported recovery states early; keep unknown states fail-closed
  rather than expanding the task into a general recovery system.
- Start delivery verification when implementation and feedback have converged on a clean,
  pinned candidate SHA, or when an explicit task requirement calls for it earlier. State
  the SHA and trigger before a full run; do not launch full gates for every intermediate edit.
- Keep the candidate immutable during verification. If changes are needed, return to
  development and safely stop obsolete owned runs. Consolidate fixes before starting
  the next candidate; never stop another task's processes.
- After a failure, diagnose it and pass the smallest relevant reproduction before
  repeating full verification. Do not use repeated full runs as a substitute for diagnosis.
  Diagnostic `ci-lanes:` partial CI is never merge evidence; see `docs/starter/testing.md`.
- For an environment preparation failure on an unchanged candidate, a justified, explicitly
  bounded failed-job recovery may retain successful jobs and local acceptance. Record the
  same SHA, attempts and actual executions; preserve the original failure and require the
  complete final gate. Do not automatically retry product cases or replay business writes.
- Before a diagnostic run, state the hypothesis, distinguishing signal and next decision
  in the existing task/PR. Inspect permitted existing private evidence before adding observers;
  each added field or experiment must resolve a specific evidence gap. A controlled repeat
  may investigate an intermittent failure, but a later pass alone does not establish its cause.
- When changing a contract, check its consumers: migrations and restore inventories,
  minimum grants, generated downstreams, artifact validators and failure-injection fixtures.
  A passing new feature test does not prove those consumers still agree.
  Trace the real fixture permissions, DTOs, migration lineage, Host headers and installed
  tools before the first expensive integration run; do not infer them from names or examples.
- Prefer existing verification entry points and parameterized commands. Avoid per-SHA
  copies of controllers, polling loops, duplicate reports or new orchestration layers
  unless an acceptance criterion requires them. Use completion notifications when available.
- Reuse development artifacts/evidence only when source, configuration, toolchain and
  relevant dependency/image identities match. Reuse never substitutes for required
  final-HEAD verification; all applicable safety checks and pre-merge review remain required.
- Consolidate review feedback and fixes. Consult reviewers early for consequential design
  decisions, then review the final candidate; do not repeat cumulative reviews per small edit.
  Close findings against the affected fix; reopen design review only for changed assumptions
  or a new consequential seam. A passed review is not another user-permission checkpoint.
- The task lead owns handoff latency. Review a complete risk slice with its verification
  path and consolidate findings before assigning repairs. Directly review ordinary test
  consumers and presentation fixes that preserve security contracts; reserve specialist
  review for changed trust, authorization or privileged operations. Continue independent
  authorized work during review; keep final independent review and required checks.
- Separate temporary builds, active previews and retained evidence. Use existing exact-owner
  cleanup and retention commands at task close; do not add archival infrastructure to an
  unrelated task or delete shared caches, live previews or required failure evidence.
- Reuse established environment preparation, check prerequisites before expensive stages,
  and distinguish preparation failures with zero tests from actual test failures. Cleanup
  must cover absent, partially created and complete resources; confirmed absence is not a
  lookup failure. Keep execution, cleanup and environment restoration results separate.
  Existing failure output must retain a bounded stage and exit category across cleanup;
  keep raw errors private. Report the completed user task, blocker and next decision, with
  version and evidence details in the existing task/PR rather than another reporting system.

Practical diagnosis and verification guidance: [testing.md](docs/starter/testing.md#诊断与反馈效率).
Operational path checks: [testing.md](docs/starter/testing.md#运行流程与资源寿命).
User-facing delivery checks: [testing.md](docs/starter/testing.md#用户体验交付检查).

### Final local acceptance

On a clean candidate without a diagnostic directive, `bash scripts/verify.sh --local`
selects a conservative minimum from the entire branch against the merge base with
`origin/main`. Refresh the tracking ref first. Verify the actual semantics and affected
consumers. Escalate to the stricter row whenever a path understates risk. No file
extension, plan, previous run or quick check authorizes skipping a required check.

| Impact | Required local evidence on the final HEAD |
| --- | --- |
| Documentation only | Diff, links and consistency. Report runtime checks as unexecuted. |
| Limited CI event/command wiring or explanatory policy | Affected Node regressions, available syntax and wiring checks, diff, links and consistency. Only if verification execution and safety behavior are unchanged. |
| Isolated tests in the display/listquery allowlist | Format, vet and uncached race tests for both packages. |
| Static Projects or Customers template edits | Frozen install, state, lint, build, browser launch and the selected complete dev suites. |
| Allowlisted shared presentation only | Same frontend checks, component tests and all eleven dev suites. |
| Business logic, auth, schema, runtime, dependencies, build identity, isolation, cleanup, case or receipt safety, runner behavior, mixed or unclear impact | Full `bash scripts/verify.sh` and applicable PostgreSQL, OIDC, generated, delivery/evolution and other specialist checks. Tool scripts have no blanket exemption. |

See [operations](docs/starter/operations.md#验证时机) for exact limits, manual exceptions
and outputs. Avoid rerunning a completed local stage for the same pinned verification.
Record selection, commands, results, elapsed times, omissions and risks in the existing
task/PR. Local selection never selects CI. Every PR needs complete applicable CI and
`starter-gate` on the exact final HEAD, independent source review, and separate experience
acceptance for user-facing changes. Partial CI never qualifies.

macOS 本地限制与已批准的适配见 [testing.md](docs/starter/testing.md#macos-本地说明)。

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
