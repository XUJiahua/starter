# Starter CI lanes and independent verification

PR opened/synchronize/reopened/ready_for_review/converted_to_draft events and main
push run Starter CI. Draft runs only classification, `draft-fast` (local plan and
quick checks), and the gate; an explicit `ci-lanes:` directive instead runs the
requested diagnostic jobs. Neither can pass starter-gate. Marking the same SHA
Ready starts formal verification; converting back to Draft cancels the superseded
PR run. Editing PR text alone does not start verification. Feature pushes rely on
their PR check; manual runs always require full verification. Main pushes and
manual runs do not cancel one another.

Formal PR verification tests the exact head that contains freshly fetched
`origin/main`, not an older branch or an untested synthetic merge. The changes
job pins the candidate commit/tree and latest base, validates the migration
history against that base, and emits a candidate receipt. The final gate fetches
main again and independently reproduces the receipt. A stale candidate or
changed baseline fails closed: update from main, resolve conflicts and rerun.
Main push uses its event's before/head pair; manual full runs must include the
current main. Draft/partial use the common ancestor for diagnostic checks only.
These checks do not install branch protection or merge queues; the reviewer
must still confirm the final green candidate is current immediately before merge.

The `changes` job validates event base/head and classifies their real Git diff.
Only added/modified ordinary UTF8 files in this finite list can select docs:
root `README.md`; and `docs/starter/{README,architecture,operations,production-delivery,advanced-modules,tunnel,ci-throughput}.md`.
This includes ordinary user/deployment guides; it is not a wildcard for Markdown
or the docs directory. Everything else, including workflow, scripts, contracts,
locks, source, `AGENTS.md` or any newly introduced Agent rules, contribution/security rules, task `plans/`,
unknown paths, rename/delete/mode changes, missing base or classifier errors requires
full verification. Mixing any such change with a guide still selects full.
Record scope/results for an ordinary documentation task in its PR description;
changing task contracts or execution ledgers in `plans/` is a separate full-lane change.
The classifier itself is outside the list and requires full verification.
The docs job independently repeats classification
and checks whitespace. Its gate reports business verification as not executed.

## Main merge evidence

After full classification, only a non-forced main push can select `reuse`.
The first parent must equal the event's previous main. The second must contain
that base and have exactly the merge tree. The merged PR, repository, base,
head and merge commit must all agree. The latest Starter CI PR run for the head
must have succeeded on attempt one before merge. Both classification and the
final gate verify the complete job matrix and the digest and contents of the
seven-day `starter-full-pr-1` receipt. It binds the PR, run, candidate,
migration check and gate environment (runner image, Node, Go, pnpm and Python).
Any missing or mismatched proof at classification selects full CI. A change
detected at the final gate blocks success.

On reuse, both architectures rebuild and replay release artifacts at the actual
merge SHA, then run delivery and native Agent checks. The gate rechecks distribution
scope and lists the other jobs as covered by the linked PR run. Before tagging
such a commit, dispatch full Starter CI on main and verify the resulting SHA.

Full DAG: backend, PostgreSQL, frontend, Keycloak, generator, access boundaries,
members, attachments, provisioning, customers, evolution and dependencies retain
their original checks. The [workflow](../../.github/workflows/ci.yaml) builds and replays the release
separately on native Linux AMD64 and ARM64. Preview, delivery, tunnel, tunnel OIDC
and native Agent jobs consume the matching architecture's artifact. Root module
quality uses the AMD64 artifact. See [native checks](testing.md#双架构原生验证)
for the other matrix jobs. Default generated shape
and fresh preparation run independently. Fresh preparation generates/independently
verifies/installs/tests/builds stocktasks once. Runtime+module, complete verify.sh,
PostgreSQL, OIDC, dependencies and expected-failure retention consume the preparation
on separate runners. Their Environment, Dataset, accounts, PG, realm, CA, ports,
state and logs remain job-private. Root and generated downstream Sources differ.
Evolution runs one job per application with its original migration offset.
Fresh verification schedules E2E first in its matrix. Only that slice installs
Chromium. The generated slice still installs downstream Vue and lint dependencies.

For distribution changes and manual full CI the native release jobs also run
`make release-dry-run` without write credentials. The existing embedded artifact
and consumers keep their separate verification path. The [tag workflow](../../.github/workflows/release.yaml)
requires full main CI for that exact commit and verifies production archives and
registry digests before publication. See [publishing and recovery](production-delivery.md#发布新版本).

The public preparation contains only a Git source bundle, finite release files and
a hash receipt. It excludes private fixture state, logs, databases, credentials,
profiles, CAs and node_modules. Consumers validate inventory, foundation/application
commits, Build, source/binary hashes and modes before using their own checkout.
Release mode restoration follows existing manifest checks; unknown paths/modes or
mismatch fail closed. Go dependency caches retain the setup-go OS/architecture/
actual Go version/go.sum key. pnpm caches are currently disabled; no mutable app
state is cached. Browser dependencies are installed per runner.

[The CI inventory](../../scripts/ci-inventory.json) declares exact full/docs/draft job lists. Starter-gate depends on every
job and requires classification success/report plus every active job success.
Missing/failure/cancelled/skipped active jobs fail. Inactive jobs must be skipped
because their verified lane does not apply and appear as not executed. Adding a
job requires updating inventory, workflow needs and graph regression tests.
A successful draft-fast appears as `draftPassed=true` in the report, but the
aggregate gate intentionally fails; it is not a merge authorization.
Its `requires` mirrors workflow needs for diagnostic `ci-lanes:` partial runs, which
always fail starter-gate; see [testing](testing.md#诊断用部分-cici-lanes).

Use `bash scripts/verify.sh --plan` for the local impact estimate and diagnostic
PR jobs including dependencies. In Draft, use `--quick` plus focused tests for
the current slice; diagnostic success is feedback, not acceptance. Consolidate fixes
and blocking review findings, then follow the [candidate freeze](development-workflow.md#4-冻结候选与最终本地验收)
and [impact matrix](operations.md#验证时机); a full local selection requires the
recorded final SHA via `--local --candidate FULL_HEAD_SHA`. Ready CI and local
final acceptance can run in parallel against the same frozen candidate.
The full entry and applicable specialist checks remain unchanged; no local stage
is replaced by CI without a reviewed coverage study and delivery-contract change.
Keep final-HEAD CI, independent source review and applicable UX acceptance.
Compare first feedback, preparation, execution, cleanup and waits separately.
Use elapsed wall time for overlapping runs. See [timing](testing.md#诊断与反馈效率).

No test denominator is replaced by job count. Original69,
fixed CRUD 28, role 14 and query 12, live/mock/fault, root/generated and retention's expected inner
failure remain separate. Native text/Orca are separate manual evidence, as before.

CI stage output for split delivery stays in an owned private oracles family.
Existing cleanup runs with always(). Raw logs/traces, account files and dump data
stay on the runner and are never exported; only sanitized failure summaries and
structured results are published (see preview.md). A failed attempt remains
failed; a later repair uses a new source/run. For incident recovery retain the
run/head/event/artifact ID and inspect exact cleanup receipts before rerunning. Preview chaos reports the failed phase as well as cleanup status, without exporting private Docker logs. Never restore a live
Dataset or CA into a different consumer.

[The throughput plan](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/010-ci-throughput.md), [decisions](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/010-DECISIONS.md) and [ledger](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/010-LEDGER.md) preserve baseline identity, command/case mapping,
measured execution and queue separately, control PRs and final source/proof links.
Performance targets (full >=20% improvement, reference20–25min; docs1–3min execution)
are measured goals rather than SLA or p95 claims. A green gate still requires
independent review before merge.
