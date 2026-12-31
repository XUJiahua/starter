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

## #97 AC5 · 本地最终验收与正式 CI 覆盖调查（2026-12-29）

本节是 [#97 阶段二 AC5](https://github.com/XUJiahua/starter/issues/97) 的一次性调查快照，
**不是新的验收矩阵，也不是 AC6 迁移批准**。现行 [本地验收矩阵](operations.md#验证时机)、
选择器、工作流、用例及门禁不变。以源码入口为准，后续变更须重新核对受影响行。

### 调查对象及证据口径

- 源码基线为 main `16fd6690b845694451ba373009f9b7f8851f06a2`，tree
  `e7106c7306e9dc955b97cbcc3436c329b6f7ccc2`。核对 [verify.sh](../../scripts/verify.sh)、
  [local-verification.mjs](../../scripts/local-verification.mjs)、[CI workflow](../../.github/workflows/ci.yaml)、
  [inventory](../../scripts/ci-inventory.json)、各脚本/包入口、[setup action](../../.github/actions/preview-setup/action.yml)
  和 [cleanup action](../../.github/actions/preview-cleanup/action.yml)。
- 历史实测证据来自 [#98 最终 Ready run 52438821007](https://github.com/XUJiahua/starter/actions/runs/52438821007)
  attempt 1，HEAD `dd2352ac7a9f46d807a099c1e1de7e18c494f52c`（与调查基线 tree 完全相同，
  但不是同一 commit）。43 Job：41 success、2 预期 skipped；[starter-gate](https://github.com/XUJiahua/starter/actions/runs/52438821007/job/162230726215)
  success，总墙钟 1978s。核对了本次 run 的实际 Job/step 状态、时间及公开结构化制品；
  下表以该 run 中的 Job 名、step 和制品名定位，不把历史回执当作未来候选合并凭证。
- 根应用（R）的测试/报告必须指向根提交；生成下游（D）必须指向 application commit。
  实际下载的 `fresh-verify-core-summary`、`fresh-verify-e2e-summary`、`fresh-verify-generated-summary`
  报告均指向 foundation `dd2352ac…`、application `f4deca43695779e1b01959998648078bbbbbf521`，
  同一 sourceHash、Build ID 和 artifactSHA256；其 prepare 状态 `build-passed-runtime-pending`
  不是 runtime 通过（runtime 另有回执）。`fresh-verify` 在解包的 D 执行三片，environment 共享重复，
  frontend-install 在 core/e2e 各一次，非重复的测试阶段各一次；没有运行根 worktree 的 `--local` 末段 pin。
- E = **等价（源码/命令级）**：同一对象、同一入口和断言，CI 适用 Job 是必需的；
  P = **部分等价**：覆盖一部分或对象/环境/失败语义有差别；N = **未覆盖**：没有对应的正式
  根对象/本地现场证据。E 只是 AC6 的优先候选；本调查没有同一新候选两边完整回执，
  因而 E/P/N 均不授权减少本地验收。执行断言的等价性与独立回执、制品发布的完整性分别判断。
- 时间：[#96](https://github.com/XUJiahua/starter/pull/96) 的 `d171d5fb` 本地 full 17 阶段合计
  3279s，backend 645s（#97 基线）、e2e-dev-suites 1309s（准备 457、执行约800、关闭约34s，
  等待进程就绪约351s 包含于准备）、generated 1190s；其他阶段合计135s，单项未取得回执，
  不填估计值。表内 CI 时间为 #98 Job/step 的实测秒或分钟（含相应准备/清理，不是本地耗时）；
  并行 Job 不求和冒充墙钟。#98 本地 full 在环境预检失败，没有新的完整本地耗时。

### 17 个 full 阶段映射（根项目 R）

通用边界：本地按记录 SHA 的 `--local --candidate`，独占原生 Linux/当前 CPU、
同仓库锁文件，私有0700 state/build（有界 tmpfs 或显式 disk），不共享 Dataset、账户、端口与日志。
正式 CI checkout 精确候选，双架构 Job 各自使用 native Ubuntu24.04，其他 Job 为 ubuntu-latest
（此次 AMD64）；setup-go 按 go.mod，显式 setup-node 的 Job 配置 Node24（部分固定小版本），
backend 未显式 setup-node，仍用 Node 执行退役标识单测。pnpm 按 packageManager、冻结 lockfile，
实际工具版本/冷暖缓存和依赖身份须在 AC6 核对。使用 preview-setup 的 Job 独占 8GiB tmpfs、
专属 state，`always()` cleanup 绑定资源和 mount owner；失败摘要脱敏。必需 Job 失败、取消、
缺失或清理步骤失败不可当成通过；Job 成功不自动证明回执完整或制品可取得。
无预览的纯脚本/Go Job 以退出码、Job 日志及 disposable fixture 为证。
下表各项本地耗时除上节三个已知阶段外均未单独测量。

| 本地阶段 / 命令与断言 | 正式 CI 对应实际入口、证据（R/D）、历史耗时 | AC5 判断及迁移/保留建议 |
| --- | --- | --- |
| environment：`node scripts/preview-setup.mjs --suite`；平台、工具版本、私有路径、容量、镜像/daemon，准备失败先于业务用例 | R release/frontend/generated/preview-manager 等 setup action；D fresh-verify 各片再次 setup；CI 清理校验 mount owner（preview-manager 制品） | P：CI tmpfs 与本地 disk/本机资源、已装依赖及每重阶段预算不同。保留本地实际使用环境的预检，未运行本地环境不需造一个；不迁移本地现场证明 |
| backend-format：`verify-backend.sh --format-only`；退役标识单测、gofmt | R backend (amd64/arm64) `bash scripts/verify-backend.sh` 内先执行同一命令，失败 Job 非绿；D core 另运行 | E（root 双架构）；包含于 backend，保留开发期快速格式反馈，不重复最终阶段 |
| ci-wiring-tests：`node --test scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs`，含 local-plan、候选负例、inventory/gate/回执失败 | R changes 同一命令（10s，直接 step success，所有 lane 执行）；D core 另一对象 | E；根命令已必需，当前变更仍执行最小相关回归 |
| verification-tests：`node --test scripts/local-verification.test.mjs`，阶段失败/中止、预算、镜像准备、11 suite 与分片等 | D fresh-verify (core) 同完整入口（core acceptance 937s，非此单项）；R changes 只运行上一行，Draft quick 非正式 | P：未见 R 正式直接运行此文件；如确认独有根断言缺口且拟迁移，复用既有 preview-manager step，现有测试保留 |
| preview-tests：`node --test` 四文件 `preview.test.mjs`、`tunnel-images.test.mjs`、`tunnel-auth-contract.test.mjs`、`tunnel-lifecycle.test.mjs`；精确 release/镜像/provenance、失效/恢复负例 | R preview-manager 双架构运行第一文件（amd64 35s），tunnel 双架构 provenance step 运行中间两文件（amd64 23s 含其他断言），D core 执行全部 | P：R 缺 `tunnel-lifecycle.test.mjs` 独立入口；真实 lifecycle 集成不能替代其中原材料/ledger/rollback 各负例。拟迁移且确认缺口后可补到 preview-manager 现有 Node step |
| tunnel-http-demo：`node --test scripts/tunnel-http-demo.test.mjs scripts/tunnel-http-demo-shared.test.mjs`，独占 Compose/交接安全 | R preview-manager 双架构同命令（amd64 2s），另有真实 socket PG/Keycloak demo；D core 另运行 | E；同断言且 CI 多真实 fixture，保留本地特有人工 Demo 旅程，不重复自动单测 |
| module-install：`python3 scripts/module-install.test.py`，名称/安装接线 pin、计划幂等、doctor、收据缺失/错配拒绝 | D core 执行该脚本；R evolution/default-shape/fresh-prepare 使用真正 installer；D 的 pin 测试显式读 locked foundation，非 R 全阶段。evolution 的 `unittest discover -s scripts/tests` 不包含根下此文件 | P：未见 R 正式直接执行这组正负例；先核对 D 读 locked foundation 的 pin、共享脚本/fixture 及断言是否已等价，仅独有根缺口需补 evolution 现有 Python step |
| release-licenses：`python3 -m unittest discover -s scripts/tests -p test_release_licenses.py`，许可/替换/篡改拒绝 | R evolution `python3 -m unittest discover -s scripts/tests -v`（7s，44 测试，其日志明确含 6 项 test_release_licenses 全部 ok），release 构建实际 license 清单；D core 另运行 | E（AMD64 命令子集，架构对 fixture 的影响待核）；无需另建 Job |
| frontend-install：web `corepack pnpm install --frozen-lockfile`；拒绝共享 symlink、固定依赖 | R frontend 双架构 `pnpm install --frozen-lockfile`（2/3s，packageManager 同源），其他浏览器消费者各自安装；D 私有下游安装 | P：锁文件与冻结语义同，但本地 symlink/disk guard 是现场条件；本地需要 web 时保留依赖准备；CI 安装不证明本机可用 |
| test-state：web `pnpm run test:state`，tests/unit/*.test.js、static-request-graph | R frontend 双架构相同 step（8/5s） | E；候选切片仍运行相关状态测试 |
| lint-starter：web `pnpm run lint:starter`，同 ESLint 范围 | R frontend 双架构相同 step（3/3s） | E；开发反馈保留 |
| browser-check：实际 Chromium launch/close（不是只查版本） | R frontend 双架构 `pnpm exec playwright install --with-deps chromium`（37/32s）后真实 browser suites；D e2e 实际 launch/close | P：CI 真浏览器运行覆盖远端启动，但未见 R 独立这个 smoke 命令；本地实际浏览器运行仍需自己的可用性证明，不为此另建 CI Job |
| backend：`bash scripts/verify-backend.sh`，format、`go vet ./...`、`go test -race -count=1 -timeout=15m ./...`、starter_e2e tag 真实 SQLite FK/回收/事务 fixture、`go build ./...` | R backend 双架构同文件（907/492s），另 native first-login、OIDC 多 issuer、Docker embedded build、tracked diff；专用 PG 见下表；D core 同名但不同对象 | E（普通后端命令；本地有 DSN 时 PG 专项单独核对）。最优先 AC6；不将 SQLite 通过当 PG/真实生产制品通过 |
| build：web `pnpm run build`，模块/品牌校验+Vite | R frontend 双架构同命令（3/4s），release 另外嵌入 build 并重放；D e2e | E（普通前端构建，不等同 release）。本地预览需要的构建不删 |
| tunnel-components：web `node --test --test-concurrency=1` 七文件（下节列全）；真实浏览器组件、焦点、登录、native temp/process、redirect 边界 | R frontend 双架构直接运行 `test-shared-native-redirect.mjs`（amd64 2s）；另有 wildcard/shared 实际入口及业务 suites；D e2e 执行全组 | P：R 缺其余 6 文件直接入口；若确认这些独有断言需迁移，可扩展 frontend 已有 redirect step 运行必要文件，保持串行/真实 Chromium |
| e2e-dev-suites：web `pnpm run test:e2e --suite app,frontend-integration,presentation,product-experience,roles,workorders,admin-boundary,members,attachments,provisioning,customers`，web wrapper 调同一根 runner，全部发现/执行身份和失败/cleanup 约束 | R frontend 双架构 5 suite、generated workorders + 5 专项 Job（单架构）合计11；D e2e 全11并独立 `ci-suite-evidence`；根实际制品核对见下节；R frontend 15.9/16.0min 含其他真实入口；其5 suite step 合计755/785s，6专项 step 合计453s（并行，不是墙钟）；D e2e 1300s | P（AMD64 根同用例语义，ARM64 根只有5组；CI 根 runner 有完整执行检查，但无普通浏览器独立 suite-evidence 校验；本地真实体验/现场不同）。优先验证可迁移常规部分，不删本地业务切片/体验与未等价架构项 |
| generated：`bash scripts/verify-generated.sh`，workorders 精确重放和 committed bytes、inventory/fieldmatrix 独立 fixed28+role14+query12、owner/read-dependency/role 三有效 receipt 变异拒绝，临时目录清理及 git diff | R generated 直接同脚本（1122s；`generated-verification`），另 workorders 浏览器；D generated 994s，报告身份不同 | E（AMD64 根命令/断言对应，历史报告可取得；不保证以后报告发布完整）。ARM64 本地原生生成尚无等价证据。优先在同架构比较；不以 D 或 default-shape 替代 R |

不同 profile 的额外边界：
- `docs` 的本地 `checkGuides` 检验相对链接目标实际存在，且人工核锚点/外链；
  CI docs 独立分类+diff/whitespace，不检验链接/人工语义（P）。保留本地低成本检查。
- 有限 CI 事件/接线或政策说明按 [本地验收矩阵](operations.md#验证时机) 人工判断，执行受影响
  Node 回归、语法/接线与 diff/链接检查；changes 有 wiring 回归，未覆盖全部人工核对（P）。
  actionlint 仅已安装时使用，否则报告未运行，不新增工具或扩大轻量档。
- `go-unit` 仅 display/listquery 两包 vet、无缓存 race + format；R backend 双架构超集（E），
  本地仍是快速有价值反馈。 `pages/web` 的阶段为上表子集；pages 仅前五组（客户页再加 customers），
  web 包含全部11及组件；本地末段 `node scripts/ci-suite-evidence.mjs --source HEAD --suite ...`
  核对实际工作区所有期望回执。R 每 Job runner 证明各自完整执行，但不等价于该独立回执校验（P）。
  full 原本不执行这个末段；不得因为迁移普通 full 回归而无条件增加根汇总检查。
- `--local` 开始 diff/clean/no hidden/no diagnostic + 结束 `--check-pin HEAD BASE PROFILE`
  是实际本地工作区的防误用与候选一致性检查（N：CI 无法证明本机未漂移）。
  CI changes/starter-gate 的远端候选/tree/base/migration 复核是另一门禁；R local-plan fixture
  已测试负例，D `--part` 无本地 pin。保留两者。full 的末段 pin 不是 pages/web 独立 suite-evidence。
  本地 disk 每阶段容量/退出回执不同于 CI tmpfs；保留实际执行、清理、不覆盖旧失败的记录。

### 根对象缺口与实测回执

1. **根脚本/组件执行缺口**：对 workflow、composite action、脚本调用及 web/package.json
   的测试入口核对后，未见正式 R 直接要求以下 3 个脚本/测试入口：
   `scripts/local-verification.test.mjs`、`scripts/tunnel-lifecycle.test.mjs`、
   `scripts/module-install.test.py`；以及 web 下 6 个组件入口：
   `scripts/test-tunnel-material.mjs`、`scripts/test-quality-navigation.mjs`、
   `scripts/test-native-browser-temp.mjs`、`scripts/native-browser-process.test.mjs`、
   `scripts/test-tunnel-focus.mjs`、`scripts/test-tunnel-login.mjs`。
   第七个 `scripts/test-shared-native-redirect.mjs` 已在 R frontend 单独执行。
   这些文件不是 `test:state` 的 unit/*.test.js glob 或 evolution 的 Python discover 子集。
   D fresh-verify 执行对应文件，且部分根实际集成场景相交；这是**直接根入口/完整断言集合的缺口**，
   不是断言产品能力完全未测。特别是 D installer 的 pin 已读取锁定 foundation；先核对脚本/
   fixture 身份及具体断言。AC6 经评审仅对拟迁移且证实独有的根缺口扩展既有 Job step，
   不新增 Job、测试代码或根完整 DAG，不删下游检查；已等价的断言不重复执行。
2. **根与下游浏览器**：读取实际 `frontend-owned-e2e-results-amd64/arm64`、`generated-owned-e2e-results`、
   `admin-boundary/members/attachments/provisioning/customers-owned-e2e-results`、`fresh-verify-e2e-owned-e2e-results`
   的 result.json，对每组 `caseId,file,title,project,networkMode` 集合比较，不只比较数量。
   R AMD64 11 suite 共146（app3、frontend-integration43、presentation10、product-experience57、roles5、
   workorders5、admin-boundary4、members6、attachments6、provisioning2、customers5）；
   D 11 suite 亦146，集合逐组相同；R ARM64 前5组118，集合与 R AMD64 对应组相同，后6组28
   并未在 R ARM64 正式 Job 执行。每份所读 result 状态 passed、cleanup success、exitCode 0，
   source.dirty=false，根与下游 sourceCommit 各自一致但互不相同。
   `fresh-verify-e2e-summary/ci-suite-evidence.json`（artifact 18110538960）11组 passed、D SHA；
   R 普通浏览器 Job 的 `test-e2e.mjs` runner 检查零用例、caseId 集、完整执行和 cleanup；
   `ci-suite-evidence.mjs` 另校验完整五元组、selection、raw SHA、index/attempt 去重及 Source/Build。
   pages/web 现已强制后者，full 没有该末段。根普通浏览器 Job 只上传部分结构化回执，
   未上传私有 raw-result/selection，上传未设 `if-no-files-found: error`；starter-gate 读取 needs，
   历史成功不能证明未来漏回执必然阻断 gate。若拟迁移 pages/web 的独立证明，复用
   `ci-suite-evidence.mjs --source ... --suite ...` 在各既有 R Job 完成所属组后、Job 资源清理前
   检查私有回执，保存脱敏摘要；不公开原始私有日志/trace。普通 full 如已有充分证据，
   不额外建设跨 Job 汇总或追加独立校验。未证明 ARM64 后6组/生成器等价前，
   保留对应原生本地验收；如必要再扩既有矩阵，不先承诺扩所有 Job。
3. **生成器**：下载 R `generated-verification`（18111836812）以及 D
   `fresh-verify-generated-summary`（18112076712），三正例各 28/28、14/14、12/12；
   `mutants/report.json` 三项 validReceipt=true 且 rejected=true，外层 passed；
   R baselineCommit 为根 SHA，D 为 application SHA，不能互用。
   生成器内部断言/退出码和报告上传是不同证据；根 generated-verification 上传未设
   `if-no-files-found: error`，gate 也不独立核对报告。AC6 取不到适用报告时不得迁移。
   真实业务、默认产品质量、迁移/安装与独立生成器断言不能以此互相替代。

### 适用专项（并非每次 full 都无条件叠加）

这些是 [操作手册](operations.md#累计验证)、[测试手册](testing.md)、专题手册的既有适用项。
时间为 #98 历史 Job 或直接 step，非本地专项耗时；未取得同候选本地完整专项回执。
除注明 D 的项目外，CI checkout R；制品路径均从对应架构 release/独立下游准备获得，
不以本地任意 binary 或数据库代替。表内 E 指同一指定入口/断言，P/N 保留差异或现场。

| 本地适用专项 / 断言 | 正式 CI 入口与历史实测回执 | AC5 迁移建议 |
| --- | --- | --- |
| PostgreSQL：server `go test -race -count=1 -timeout=15m ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev` + `verify-snapshot-mutant.py`；真实 PG 快照、并发 last-owner、最小 grants/readiness、双连接 barrier | R postgres 双架构 pinned PG16 service+专用 DSN（race 720/480s、mutant 10/6s）；读取 `postgres-snapshot-evidence-*` 两份 report，baselinePassed 和 splitSnapshotMutantRejected 均 true、根 SHA；D fresh-postgres 对独立 PG 同 race（615s，不含根 mutant） | E（相同 disposable PG16 的指定 R 命令）；P 本地其他版本/真实拓扑及独有 DB 风险；DSN unset 是 NOT RUN |
| Keycloak/OIDC：`node scripts/test-e2e.mjs --suite oidc --source FULL_SHA`；真实 discovery、会话/revoke、账号/租户拒绝；generic OP 另有多 issuer | R keycloak 双架构 digest 镜像、独占 realm/客户端，root 两份 keycloak-owned-e2e-results 10/10 passed+cleanup，step 421/480s；R backend generic OP；D fresh-oidc `ci-suite-evidence`10/10、D SHA（554s） | E（固定 fixture 的 R suite）；P 本地特有 IdP、网络/实际业务旅程不等同，仍保留 |
| 双架构发布与重放：`preview.mjs build --source`、`replay --artifact`、`verify-artifact.mjs --source`；受信来源、源码/Build ID/摘要、文件模式/ELF/工具链；[校验和不证明记录来源](production-delivery.md#原生发布包)，不验证发布包数字签名 | R release 双架构 1.1/1.0min；读取 `starter-release-provenance-*`，两份 build+replay status passed、同架构 Build ID 一致、source.commit 根 SHA（amd64/arm64 Build ID 不同），cleanup removed；preview-manager/delivery/tunnel/tunnel-oidc/agent-native 消费匹配包 | E（指定原生 release/replay）；P 本地目标主机或不同发行配置；不以另架构产物冒充 |
| 预览控制与保留：manager case map、`preview.integration.mjs`、chaos、migrations、retention、生命周期 recover/refresh 与 Dataset 清理 | R preview-manager 双架构（15.6/13.8min），`preview-manager-controls-amd64` 读取 chaos/migrations passed、根 Build ID，retention 外层 passed / inner failed / inner cleanup success（预期负例），CI cleanup success | E 指相同自动化控制；P 本地活跃 preview/Dataset/owner/slot、未覆盖的 lifecycle 单测见上；独立现场验收保留 |
| 交付/整库恢复：`verify-delivery.py` + `test_delivery_snapshot.py`，真实生产容器、最小角色、备份到独立目标、恢复后 browser/审计，禁止生产数据 | R delivery 双架构匹配 release、独占 PG service/owned container；drill step 71/84s；`delivery-owned-e2e-results-amd64` oracle cleanup 和 CI cleanup success；Job 整体 success | E 固定 fixture 入口；P 真实部署机、数据备份/兼容决策及恢复，不将 CI 当生产发布 |
| README 全新副本：`python3 scripts/verify-readme.py --out ...`；精确候选源码，README 初始化、首次改密/租户、版本化 CRUD、Vite/API、独占 fixture 清理 | R frontend 双架构 `Replay README setup in a fresh copy` 同命令（AMD64 36s、ARM64 33s，step success）；脚本 report.json 记录 sourceHash/commit、fixture、进程就绪，finally 的 lifecycle/cleanup-result.json 记录清理（失败退出）；未单独取得历史报告 | E（同一 SQLite dev fixture 的命令/断言）；P 实际目标机与人工体验，不等同 embedded production。保留适用现场验收，无需新 Job |
| 默认产品质量：`test-e2e --suite module-quality`（本地 source 或指定 artifact），`verify-default-experience.py` 4 形状 | R module-quality 消费匹配 AMD64 release（8.1min），`module-quality-owned-e2e-results` artifact 26 case、passed/cleanup；R default-shape 各全新安装 qualitytasks、inventory、fieldmatrix、columns-subset（24.4min）4 report passed，根 sourceCommit/各自 applicationCommit | P source vs artifact、AMD64 vs 本机、自动化质量 vs 体验。仅同样输入的自动化部分可迁移 |
| 新应用生成、运行、演进：`verify-fresh-application.py`，`verify-fresh-runtime.py`，module:stocktasks、`verify-evolution.py --target-commit`；追加迁移/显式授权、两应用真实迭代 | R fresh-prepare（4.8min）pack Git bundle/receipt；D fresh-runtime（2.9min）runtime-passed、同 D/Build ID、独立 suite 1 passed；D fresh-verify 三片（16.8/22.7/17.6min）。R evolution 24.0min，`starter-evolution-evidence/report.json` passed、根 foundation 及两个不同 app 身份 | E 同样 prepare/runtime/evolution 入口及专用 app；P 本地新业务应用/独立迁移数据、根 vs D 仍分证；普通根全量不能替代这些 |
| 下游 PG/OIDC/dependencies/retention：`ci-fresh-package.py unpack`，应用实际 PG、OIDC、依赖审计、`verify-fresh-browser-retention.py` expected-failure | D fresh-postgres/fresh-oidc/fresh-dependencies/fresh-retention 独立 consumer（11.5/10.3/1.3/2.2min），对应 summary 的 foundation/application/source/Build 一致，OIDC 独立 10/10、依赖 report passed；PG/retention summary 是准备身份，执行与清理须结合 step success/各自 structured outputs，不能用 prepare 状态充当通过 | E 同一个 D 的专项命令；P 本地另一个 app/环境，要独立重新验收。预期 inner failure 与外层验收成功分列 |
| 依赖扫描：`verify-dependencies.py`，冻结 pnpm production 与 full 安全扫描 | R dependencies（0.2min）`starter-dependency-audit/report.json` passed；D fresh-dependencies 同扫描独立报告；生产 high/critical 零阈值不变 | E 同锁定依赖与政策；本地诊断使用现有入口，不改变扫描阈值 |
| 隧道及 restore：`test-e2e --suite tunnel/tunnel-shared/tunnel-oidc/tunnel-shared-oidc --artifact`、source/mount/introspection/grants/restore、remotedialer race/vet | R tunnel/tunnel-oidc 双架构匹配 release（24.9/22.9、19.0/20.3min），固定镜像，双架构 `prepare-browser-apt.mjs`（5/7s）和 tunnel provenance step 的 `verify-browser-apt-install.mjs`（整步23/20s）校验签名 NSS、拒绝异构/篡改/额外文件；独占 CA/网络/PG/realm。读取 AMD64 两份 structured results/独立 match-build 回执，11+1 / 6+3 passed、root SHA、cleanup success；ARM64 Job success | E 同一固定 fixture & artifact 入口；P 本地真实接入链路、网络/信任配置/共享现场。不得把预览原地换钥或本地独有风险迁移 |
| native Agent：`verify-agent-native.mjs --artifact ... --upgrade` 和 native 单测；实际低权限 systemd、注册/故障恢复/WSS/业务/升级 | R agent-native 双架构专用 Ubuntu24.04（1.9/2.0min）；`agent-native-structured-results-amd64` native、upgrade 通过且 cleanup success，根 SHA、release Build ID；不是容器模拟 | E 同一独占原生目标 fixture；实际部署主机的准入/运维验收 P；不为本地重建共享 systemd 主机 |
| 真实用户旅程、原生 text zoom/Orca、显式 query 性能报告、实际目标平台/部署恢复及独立 Review | R/D 自动化覆盖相关部分；`verify-native-default.mjs`、`--orca` 无正式对应完整原生体验 step，默认 Go race 未设 `STARTER_PERFORMANCE_REPORT` 不证性能；无人工 Reviewer/用户体验凭证 | N 对真实体验/人工决策、原生辅助技术与显式性能；必要场景继续本地/目标环境验证，不冒充集成 CI |

### 对 AC6–AC8 的最小建议（待审核）

1. **后端先做，再比较同架构根生成器**：保持原本地 full 和适用专项，选择下一次真实、固定候选
   在已有原生测试环境和 Ready PR CI 同时执行；核对精确 SHA、BASE、架构、工具/锁、
   相同命令/断言/失败退出/cleanup/报告与现有 gate。后端普通入口/PG16 标准 fixture 为优先候选；
   生成器仅在已有等价 AMD64 环境比较，ARM64 原生生成及后6个 suite 继续保留。
   #96 生成器1190s 是历史成本而非已节省时间，不能据此承诺 ARM64 提速。
2. **浏览器及脚本缺口**：先核对上面 3 + 6 个根直接入口的实际断言必要性，仅缺口实锤时
   在现有 preview-manager/evolution/frontend steps 加必要命令；独立浏览器证明按拟迁移 profile
   比较，不强制新增全11组根汇总。根/下游两者均需保留。若拟迁移项的失败、必要回执缺失/
   错 SHA、取消或清理不成功仍可通过 gate，则修现有接线/回归后才能迁移。
   无新增调度器、Job、状态库、证据格式。
3. **只调整已证明等价项的最终本地职责**；本地仍需要最小切片反馈、真实早期风险、
   必要失败复现、适用体验、现场/架构差异、未覆盖项、候选 pin。保持原 full 入口作回退。
   若 CI 覆盖退化/证据无法取得/新环境不等价，恢复该项原本地验收并修 CI。
   先独立 Reviewer 审核等价和契约变更，再实施；不以本 PR 的文档 gate 宣称 AC6–AC8 已完成。
4. 使用现有 stage/runner 计时、CI Job 和 PR 记录，比较冻结后墙钟、各阶段准备/真实执行/
   清理/等待，以及提前重跑次数。#96 三个主要阶段约 96% 的本地耗时是调查优先级，
   不是已节省时间；CI 与本地并行，10–15 分钟本地目标须经真实任务验证。
