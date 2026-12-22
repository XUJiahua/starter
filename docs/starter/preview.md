# Owned local preview

Preview runs the real embedded Vue/starterd release with an exclusive PostgreSQL
Dataset and the existing application roles. It never deploys or changes public DNS.
The manager requires Linux, Node24, Go1.27.2+, pnpm10.34.8, Docker, flock,
Python3, tar, OpenSSL, curl and the normal frontend/build toolchain.

Use an isolated linked Git worktree. Create an owned0700 persistent state directory
outside source and set `STARTER_PREVIEW_HOME` to it. Registry, exact source bytes,
final artifacts, Dataset data and evidence persist there. Separately provision an
owned0700 dedicated tmpfs (at most8GiB, at least5GiB free) and set
`STARTER_PREVIEW_BUILD_HOME`. Build dependencies/dist/embed live only in that scratch.
An operator with CAP_SYS_ADMIN or explicit sudo rights mounts it; the CLI never
mounts or elevates. The root README includes exact commands. Run
`node scripts/preview-setup.mjs --json` before allocation: missing paths/mount,
low free space, wrong owner/mode and toolchain mismatch fail without installing,
mounting, writing registry, or changing trust. Ordinary state-disk space must also
remain at least5GiB free. A lost scratch mount does not reset or rebootstrap data.

For explicitly authorized local disk builds, set `STARTER_PREVIEW_BUILD_MODE=disk`
and point `STARTER_PREVIEW_BUILD_HOME` at a new dedicated owned0700 disk directory,
separate from `STARTER_PREVIEW_HOME`. Disk mode rejects memory filesystems and
symlinks, checks the task scratch against an8GiB software budget and requires
at least5GiB available at command/stage boundaries. It is not a filesystem quota:
transient usage between checks can grow. Stop on a capacity failure; never prune
shared caches or another task's resources. The default CI tmpfs mode is unchanged.
Use the same mode/configuration for both sides of a local timing comparison.

```bash
make preview ARGS='up --fixture roles-basic'
make preview ARGS='status --json'
make preview ARGS='refresh'
make preview ARGS='stop'
# Narrow owned-runtime retirement is a separate preview-tunnel verb; it never runs implicitly.
node scripts/preview-tunnel.mjs retire-stop --instance INSTANCE_UUID --allocation ALLOCATION_UUID
make preview ARGS='routes'
make preview ARGS='gc --dry-run'
# Copy both UUIDs from status. Destroy checks exact allocation and owned resource identities.
make preview ARGS='destroy --instance INSTANCE_UUID --expected-allocation ALLOCATION_UUID'
```

New `up` always requires explicit `roles-basic` or `none`. `none` installs schema
and minimum runtime grants without creating accounts or assigning permissions.
Fixture credentials are private in the Dataset's `personas.json`, never in CLI
output or the app's environment. Owner/operator credentials stay out of app.

A build uses tracked and unignored new files plus dirty changes. `.env*`, ignored
files, private key files, `.local.*` and all symlinks are excluded/refused. The
source inventory lists path/mode/size/hash and exclusions. Concurrent edits fail
snapshot creation. No dependencies/dist/embed are generated in the source worktree.
A dirty preview is never a clean-commit gate result.

`refresh` builds a candidate while the old service runs, checks the existing
Dataset, then switches the same port. It keeps accounts, data, passwords and
revocations. Migration/grants/fixture changes require a separate offline action.
Failed build/check leaves the old service serving; a failed switch may restore the
old binary only after its read-only ledger check succeeds. Stop keeps the Dataset.

`/__starter/preview` exists only when explicit preview instance UUID and valid
immutable build metadata are supplied. It returns bounded build identity, with
no secret/host path. Normal production startup leaves that endpoint absent.
Readiness validates process identity, health, database readiness, build/instance,
HTML and same-origin executable asset hashes. Public status remains
`not-configured` without a separately configured verified route. HTTP200 is not
an identity proof or a business test pass.

Keep private build/runtime logs and evidence for diagnosis. Failed attempts remain
separate. `gc --dry-run` also lists per-instance build payloads outside the current,
previous and all registered candidate/reset/shared references. Execution holds the
instance and registry locks, checks exact image labels and container use, and never
forces an image removal. Failed build/runtime payloads stay at least seven days.
Collection removes only owned source/release payloads; source inventories, original
raw logs, failure records and a hashed collection journal remain. Imported global
artifacts and shared caches are retained. Stopped registered allocations older than
seven days are rechecked under the instance lock before exact ownership cleanup.
An unknown live listener blocks instance cleanup.
Completed destroyed allocations remain eligible for build-payload collection;
an incomplete or unknown retirement journal is retained for explicit diagnosis.
A completed `retire-stop` allocation remains registered (slot/data retained, not
destroyed) and its exact build references stay protected; only explicit review
may decide future recovery or disposal. See operations.md for its provenance,
non-escalating stop/pending resume and non-restore receipt contract.

Offline Dataset actions print a bounded plan and require its exact SHA on execution:

```bash
node scripts/preview.mjs migrate-plan --instance INSTANCE_UUID # optional --build REVIEWED_COMPATIBLE_BUILD_UUID
node scripts/preview.mjs migrate --instance INSTANCE_UUID --plan-sha REVIEWED_SHA256
node scripts/preview.mjs fixture-plan --instance INSTANCE_UUID
node scripts/preview.mjs fixture-accept --instance INSTANCE_UUID --plan-sha REVIEWED_SHA256
node scripts/preview.mjs refresh --instance INSTANCE_UUID --build CANDIDATE_BUILD_UUID
node scripts/preview.mjs reset-plan --instance INSTANCE_UUID --fixture roles-basic
node scripts/preview.mjs reset --instance INSTANCE_UUID --fixture roles-basic --plan-sha REVIEWED_SHA256
node scripts/preview.mjs purge-dataset --instance INSTANCE_UUID --dataset RETIRED_DATASET_UUID --expected-allocation ALLOCATION_UUID
```

Fixture compatibility acceptance records a reviewed code hash; it performs no
SQL seed, password reset or grants replay. A reset creates a new Dataset and
rotates runtime keys at the same origin. The old Dataset stays private and intact;
one retained Dataset is allowed until an explicit exact-identity purge. Interrupted
reset recovery requires `reset-recover --instance ... --plan-sha ORIGINAL_SHA256`,
checks the old ledger, restores the old runtime, and retains the interrupted new
Dataset for diagnosis. Ordinary recover never guesses which Dataset to use.

Diagnostic logs live outside `private/`. Destroy first records exact resource
removal, then removes live credentials, then writes the public tombstone. A
failure at any step is retained and retried by exact allocation; it does not turn
into a successful cleanup. Raw logs, browser traces, raw results and failed
attempts remain private0700/0600. Ordinary CI artifacts include only structured
results and service logs checked for secrets, never credentials, DB dumps or raw
browser traces. A dedicated deliberate-failure control verifies those diagnostics
still exist and hash correctly after successful cleanup; its internally failed
case remains failed.

CI setup and tests require no diagnostic public/private keys or repository variables.
`ci-step.sh` publishes a bounded `starter-ci-stage/v1` summary to the job log and
GitHub step summary: exit status, command-file line, command kind, finite error
classifications and available TAP counts. Command arguments, assertion values and
raw text are never copied to that summary. The enclosing Actions step names the
phase; its line number refers to the retained `stage.sh` command file. Classification
is best effort over the last256KiB; no match is reported as `unclassified`.
Existing structured suite reports remain the detailed case/receipt evidence.

On job failure, the existing cleanup action also prints one
`starter-ci-failure/v1` JSON line per failed browser case from the existing
hash-matched result JSON (suite, title, structured first error, `case-execution`
phase). Known secret values from the strict inventory (credential variable names
plus URL credentials, Bearer, JWT, `password=` and Cookie shapes in any variable)
are replaced first. The message then keeps only a recognized header (Playwright
`expect(...)` matcher, `Timeout`/`Test timeout ... exceeded.`, Node
`AssertionError` first line) and the first assertion block's
`Locator`/`Expected`/`Received`/`Timeout`/`Error` lines, at most 400 characters.
Each value that looks like a token, JWT, long random string, URL, DSN, Cookie,
host or IP:port, e-mail or absolute path is replaced by `[redacted]`;
unrecognized messages are `[redacted]` as a whole. Titles and suites use the same
detectors, additionally refuse any dotted name or `:digit`, and are capped at 300
Unicode characters. Lines are single-line JSON starting with `{"format":`; `::`
inside values is `\u`-escaped and any other line is replaced by a fixed notice,
so no published line can form a workflow command.
Passed cases and successful deliberate retention controls are excluded. Missing
or unsafe results cannot supply case details; setup, Go and TAP failures still
use the existing bounded stage classifications. Summary failures never block
resource cleanup. No raw log, trace, credential or encrypted artifact is read
by this summary; artifact publication and retention remain unchanged.

Raw command output, browser results, traces, screenshots and dumps remain private
on the runner; they are not exported. Runner destruction makes those bytes
unavailable. Reproduce a failure in a new task-owned environment when deeper
forensics are needed. Existing encrypted artifacts and external operator keys are
untouched; decrypt older artifacts using the tooling from their historical commit.

Suite IDs stay logical identifiers such as `module:stocktasks`. Disk directories
use `suite-` plus lowercase UTF-8 hex; `runs/RUN/suites.json` records the reversible
map. This avoids NTFS-invalid characters and case-insensitive collisions without
changing case IDs, titles or projects. Unknown/conflicting selections still fail.

Python delivery creates both the `oracles/` family and its per-attempt directory
explicitly as0700. Its bridge creates one child only under an existing private
owned parent; it never relies on `mkdir(parents=True)` applying a leaf mode to
implicit parents. Existing wrong-mode/owner/symlink paths fail without repair.
Operators must review exact task ownership before any manual correction of an
older directory; the ordinary manager never repairs a rejected root.

An explicit `up --tls --fixture roles-basic` provisions per-instance local TLS,
a private CA and a dedicated HTTPS IdP; it uses production Secure Cookies and
PostgreSQL verify-full. The CA is never installed on the host. Strict automation
uses a dedicated container browser with ordinary CA/NSS trust. Result metadata
records the exact browser image ID/reference and actual browser version; a local
image override does not prove the default CI image was downloaded or verified.
Before creating strict-TLS test identities, explicitly prepare its browser dependencies
once for the task:

```bash
export STARTER_PREVIEW_TASK=starter-my-task
node scripts/preview-setup.mjs --suite oidc-embedded --prepare-images --json
```

The existing setup boundary builds `runtime-env/browser-dependencies.Dockerfile`
from the fixed Playwright base, installing only libnss3-tools/util-linux. It sends
the Dockerfile through stdin with an empty filesystem context: no source, CA,
account or credential enters the image. Public package/build output is readable
on stderr; normal `--json` stdout remains structured. There is no implicit build,
pull or package installation in probes or case startup. Missing dependencies fail
with the explicit preparation command, including for an existing image override.

The private task `browser-image.json` records the independent manager/allocation/task
labels, base reference and actual base image ID, recipe SHA256 and derived image ID.
Each case selects that immutable derived ID, creates a fresh container and imports
only its own CA into a fresh NSS database. Runtime evidence reports the derived ID
and recipe/base metadata separately from its actual RepoDigests; it never presents
the derived image as the official base. `STARTER_PREVIEW_BROWSER_IMAGE` remains an
explicit pre-existing-image override; unrecorded overrides do not claim a recipe
or base provenance. This is traceability for a task image, not a claim that evolving
public apt repositories produce identical image bytes across tasks.

Existing `preview-cleanup.mjs` removes only the recorded task tag after owned test
cleanup, checking the exact image ID and independent labels. It never uses force,
prunes shared caches or removes the official base. A foreign identity fails
cleanup; Docker retains shared/referenced content rather than forcing removal.
Interrupted preparation retains its intent for exact cleanup.

Trusted-browser startup emits only a fixed `starter-browser-startup/v1` diagnostic:
last observed CA/NSS/Chrome/CDP phase (historical apt markers remain readable), container running/exit
state and a finite CDP failure category. On failure it rechecks container ownership
and reads at most80 log lines into memory; only the final16KiB is inspected for the
fixed phase marker. Raw bytes and error details are never printed or uploaded by
this diagnostic. Missing/truncated markers report `unknown`; log capture failure
reports `unavailable` without replacing the original startup failure. Successful
CDP readiness reports `none` with `logStatus: not-read`. Phase observations narrow
where startup stopped; they do not establish why a command stalled. The existing
readiness budget, CA/NSS verification and per-case resource cleanup still apply.

The default CA certificate for the generic local preview TLS fixture is a seven-day
local fixture, not a public certificate. Public route configuration remains an
external operator action. Separate tunnel-preview certificate lifetime is documented
in [operations.md](operations.md#有限-tunnel-preview-维护): default 12 hours, optional
creation-only `--certificate-validity-hours` strict integer 1..168 (7 days max for a
human-retained preview), fixed lifetime without automatic renewal.

New Dataset credentials and fixture plans live in `datasets/ID/private/`; their
public `dataset.json` contains identity/hash metadata. PostgreSQL raw logs live
in `datasets/ID/runtime/` and survive deletion of the credential directory. A
cleanup failure also gets a unique private raw log plus SHA under
`cleanup-failures/`; retries never overwrite it. Explicit cleanup requires task
and state configuration, exact allocation/container/database identities, and
refuses unknown daemon, permission or network errors. Only an exact Docker
absent-selector response can establish that the allocated resource is absent.

Successful build scratch is removed after commands finish; exact source bytes,
release and logs remain in persistent state. A failed build also retains its
source and raw log outside scratch. Resume never rebuilds an already accepted
immutable Build. Reproduction of a registered Build uses `preview replay` with
the original source snapshot and build metadata; exported artifacts can be
loaded from an arbitrary release directory after hash and executable-mode checks.

TLS `none` creates no local users and no IdP; it is a real TLS/PG environment
without implicit account fixtures. Explicit reset changes the Dataset and, when
configured, its dedicated realm/client while preserving the instance CA/origin.
The old realm/container stays stopped and owned with a verified stop proof until
exact purge. Offline migration/reset refuses outstanding test replica leases.
The replica helper is the finite local opaque-session delivery revocation control, not
a shared TLS/OIDC service.

README development replay also uses Environment/Process ownership: the documented
offline install/init and local login/password-rotation flow run in a private snapshot, SQLite data/credentials
stay outside build scratch, and readiness checks the actual owned process group
that holds each listening socket plus real API/HTML/JS. It reports documentation
development evidence separately from embedded production acceptance.
