# Owned local preview

## 本机 Linux 开发环境

在仓库根目录执行 `bash scripts/dev-linux.sh`。需要本机 Docker Desktop 或支持
BuildKit 的 Docker Engine，首次构建需要联网下载已固定的基础镜像和依赖。
本地启动选择 `.loopool/preview/Dockerfile` 的 `development` 阶段。托管演示默认构建
`demo` 阶段，继续使用嵌入式 UI 和 `starterd`。两者共享固定摘要的 Go、Node 和锁文件。
输入 12 到 72 个 UTF-8 字节的临时密码，访问 http://127.0.0.1:28187/。
账号为 `firstuser`，改密并重新登录后，在平台的租户页创建空间并为自己分配所有者。
切到该空间即可使用项目等业务页面。需要体验隧道管理时，再按下方的泛域名流程配置入口。输入的密码通过标准输入交给初始化进程。

| 本机 | Docker Server 与开发容器 | Agent 主机的内核与软件包架构 |
| --- | --- | --- |
| Apple Silicon 或 Linux aarch64 | `linux/arm64` | `aarch64`、`arm64` |
| Intel Mac 或 Linux x86-64 | `linux/amd64` | `x86_64`、`amd64` |

只向本机回环地址发布 Vite。每次启动创建独立的网络、非特权容器和临时 SQLite。
`starterdev` 在容器内监听 `127.0.0.1:18891`，Vite 将 `/api` 转给它。
只读挂载 `web/src` 支持热更新。修改 Go、依赖或构建设置后，请重启以重建镜像。
Ctrl+C 会停止本次容器、移除网络并丢弃数据，保留 Docker 构建缓存。
需要保留本地临时库跨进程使用时，请按[根 README](../../README.md#本地启动)的双终端步骤启动。

- Web 端口冲突时指定空闲端口，例如 `STARTER_WEB_PORT=28189 bash scripts/dev-linux.sh`。
- 运行 `bash scripts/dev-linux.sh --check` 可用随机临时口令验证首页、API 和首次登录，随后自动清理。
- 架构不符时对照 `uname -sm` 与 `docker version --format '{{.Server.Os}}/{{.Server.Arch}}'`，
  检查终端是否原生启动，清除冲突的 `DOCKER_DEFAULT_PLATFORM` 并选择本地 Docker。
  不要强行指定另一种 CPU，或用 Rosetta、QEMU 的进程路径替代身份校验。
- 这个容器不挂载 Docker 套接字，不启动嵌套拓扑或 systemd。正式验证使用
  [独占原生 Linux 环境](testing.md#双架构原生验证)。

开发容器使用本机 Docker 构建缓存。验收环境按[原生预检与依赖预热](operations.md#原生预检与依赖预热)
复用已验证的公开依赖。已有预览的状态、数据库和浏览器会话保持独立。

## 应用泛域名预览

本地 Vite 和 `starterdev` 使用回环 HTTP，可在“平台 → 模块”保存后缀并选择“仅启用管理”。
随后切到租户空间创建站点、设备和应用。页面明确显示入口未验证，不能打开应用、注册设备或探测目标。
`.loopool/preview` 的 SQLite 数据库在重建时重置。单域名演示不自动提供泛解析、证书或注册制品。

只有部署平台能把额外的泛域名指向同一个服务时，才可验证公网入口。以控制台
`console.example.com` 为例，在平台入口配置 `*.apps.example.net` 的 DNS、受信证书和 HTTPS
443 路由，保留 Host 和 `/.well-known/starter-tunnel-check`，支持 WebSocket 和 SSE。
使用内置同批 Agent 的[正式发布镜像](production-delivery.md)，在向导中填写
`apps.example.net` 并检查四项结果。未确认平台提供上述能力时只演示管理流程。
固定入口目录须通过正式镜像和 HTTPS 控制台启用。本地 HTTP 不提供该开关。
原有的受管测试拓扑使用受审入口目录，有独立的证书、资源和清理流程。

## 独立预览管理器

Preview runs the real embedded Vue/starterd release with an exclusive PostgreSQL
Dataset and the existing application roles. It never deploys or changes public DNS.
The manager requires Linux, Node24, Go1.27.2+, pnpm10.34.8, Docker, flock,
Python3, tar, OpenSSL, curl and the normal frontend/build toolchain.

Use an isolated linked Git worktree. Create an owned 0700 persistent state directory
outside source and set `STARTER_PREVIEW_HOME` to it. Registry, exact source bytes,
final artifacts, Dataset data and evidence persist there. Separately provision an
owned 0700 dedicated tmpfs (at most 8 GiB, at least 5 GiB free) and set
`STARTER_PREVIEW_BUILD_HOME`. Build dependencies/dist/embed live only in that scratch.
An operator with CAP_SYS_ADMIN or explicit sudo rights mounts it; the CLI never
mounts or elevates. The root README includes exact commands. Run
`node scripts/preview-setup.mjs --json` before allocation: missing paths/mount,
low free space, wrong owner/mode and toolchain mismatch fail without installing,
mounting, writing registry, or changing trust. Ordinary state-disk space must also
remain at least 5 GiB free. A lost scratch mount does not reset or rebootstrap data.

For explicitly authorized local disk builds, set `STARTER_PREVIEW_BUILD_MODE=disk`
and point `STARTER_PREVIEW_BUILD_HOME` at a new dedicated owned 0700 disk directory,
separate from `STARTER_PREVIEW_HOME`. Disk mode rejects memory filesystems and
symlinks, checks the task scratch against an 8 GiB software budget and requires
at least 5 GiB available at command/stage boundaries. It is not a filesystem quota:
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
forensics are needed.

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

Public route configuration remains an operator action. The tunnel-preview
fixture certificate lifetime is documented in [operations.md](operations.md#有限-tunnel-preview-维护): default 12 hours, optional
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
Recovery and replay compare the full source and release manifest with the
registered build, including each program's digest. A pending candidate records
both identities. Fixture, reset and migration plans bind their SHA-256 digest
as well as the server digest. If a retained identity is incomplete or differs,
select a verified build explicitly and review a new plan before applying it.

Fixture `none` creates no local users and no IdP; it is a real PG environment
without implicit account fixtures. Explicit reset changes the Dataset while
preserving the instance origin. Offline migration/reset refuses outstanding test
replica leases. The replica helper is the finite local opaque-session delivery
revocation control, not a shared OIDC service.

README development replay also uses Environment/Process ownership: the documented
offline install/init and local login/password-rotation flow run in a private snapshot, SQLite data/credentials
stay outside build scratch, and readiness checks the actual owned process group
that holds each listening socket plus real API/HTML/JS. It reports documentation
development evidence separately from embedded production acceptance.
