# Starter CI lanes and independent verification

PR opened/synchronize/reopened events and main push run Starter CI. Draft opened
already runs CI; marking the same SHA Ready does not rerun it. Editing
PR text does not start verification. Feature pushes rely on their PR check; manual
runs always require full verification. There is no paths-ignore required-check gap.

The `changes` job validates event base/head and classifies their real Git diff.
Only added/modified ordinary UTF8 files in this finite list can select docs:
root `README.md`; and `docs/starter/{README,architecture,operations,production-delivery,advanced-modules,tunnel,handoff,ci-throughput}.md`.
This includes ordinary user/deployment guides; it is not a wildcard for Markdown
or the docs directory. Everything else, including workflow, scripts, contracts,
locks, source, `AGENT.MD`/`AGENTS.md`, contribution/security rules, task `plans/`,
unknown paths, rename/delete/mode changes, missing base or classifier errors requires
full verification. Mixing any such change with a guide still selects full.
Record scope/results for an ordinary documentation task in its PR description;
changing task contracts or execution ledgers in `plans/` is a separate full-lane change.
The classifier itself is outside the list and always requires full verification.
The docs job independently repeats classification
and checks whitespace. Its gate reports business verification as not executed.

Full DAG: backend, PostgreSQL, frontend, Keycloak, generator, access boundaries,
members, attachments, provisioning, customers, evolution and dependencies retain
their original checks. Release builds the root embedded artifact once (plus its
existing reproducibility replay); manager, root quality and production
restore consume that exact validated source/build/binary. Default generated shape
and fresh preparation run independently. Fresh preparation generates/independently
verifies/installs/tests/builds stocktasks once. Runtime+module, complete verify.sh,
PostgreSQL, OIDC, dependencies and expected-failure retention consume the preparation
on separate runners. Their Environment, Dataset, accounts, PG, realm, CA, ports,
state and logs remain job-private. Root and generated downstream Sources differ.

The public preparation contains only a Git source bundle, finite release files and
a hash receipt. It excludes private fixture state, logs, databases, credentials,
profiles, CAs and node_modules. Consumers validate inventory, foundation/application
commits, Build, source/binary hashes and modes before using their own checkout.
Release mode restoration follows existing manifest checks; unknown paths/modes or
mismatch fail closed. Go dependency caches retain the setup-go OS/architecture/
actual Go version/go.sum key. pnpm caches are currently disabled; no mutable app
state is cached. Browser dependencies are installed per runner.

`ci-inventory.json` declares exact full/docs job lists. Starter-gate depends on every
job and requires classification success/report plus every active job success.
Missing/failure/cancelled/skipped active jobs fail. Inactive jobs must be skipped
because their verified lane does not apply and appear as not executed. Adding a
job requires updating inventory, workflow needs and graph regression tests.
Its `requires` mirrors workflow needs for diagnostic `ci-lanes:` partial runs, which
always fail starter-gate; see [testing](testing.md#诊断用部分-cici-lanes).

Final local acceptance follows the conservative impact matrix in [operations](operations.md)
and root `AGENTS.md`; limited event/wiring and policy changes use affected checks only
when verification execution and safety behavior are unchanged. Mixed or uncertain
impact uses the stricter requirement. Exact final-HEAD applicable complete CI and
independent review remain required. Local complete verification remains `bash scripts/verify.sh`, plus the PostgreSQL,
OIDC, production restore, downstream/evolution and dependencies commands documented
in operations/testing. No test denominator is replaced by job count. Original69,
fixed28+role14, live/mock/fault, root/generated and retention's expected inner
failure remain separate. Native text/Orca are separate manual evidence, as before.

CI stage output for split delivery stays in an owned private oracles family.
Existing cleanup runs with always(), followed by public-key-only encrypted export
named per job. Do not publish raw logs/traces, account files or dump data. See
preview.md for operator decryption and per-file hashes. A failed attempt remains
failed; a later repair uses a new source/run. For incident recovery retain the
run/head/event/artifact ID and ZIP SHA, ask the operator to verify encrypted file
hashes, and inspect exact cleanup receipts before rerunning. Never restore a live
Dataset or CA into a different consumer.

010-BASELINE/DECISIONS/LEDGER preserve baseline identity, command/case mapping,
measured execution and queue separately, control PRs and final source/proof links.
Performance targets (full >=20% improvement, reference20–25min; docs1–3min execution)
are measured goals rather than SLA or p95 claims. A green gate still requires
independent human/parent review before merge; delivery remains Draft.
