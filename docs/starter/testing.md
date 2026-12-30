# Explicit verification targets

## 双架构原生验证

在与目标一致的独占 Linux 主机上运行完整验证。Apple Silicon 本地使用 Linux ARM64。
开始前确认 `uname -sm`、`node -p process.arch`、`go env GOHOSTOS GOHOSTARCH` 和
`docker version --format '{{.Server.Os}}/{{.Server.Arch}}'` 对应同一目标。
x86_64 对应 Node x64、Go 和 Docker amd64。aarch64 对应三者的 arm64。
在仓库根目录执行 `GOTOOLCHAIN=local go version`，确认 PATH 中的 Go 本身满足
[go.mod](../../server/go.mod) 的最低版本。仅在 `server/` 中执行 `go version` 可能看到自动选用的版本。
[发布测试夹具](../../scripts/tests/release-fixture.mjs)和[环境探测](../../scripts/preview-setup.mjs)
固定使用本机工具链。若两处版本不同，在当前终端将已安装的目标 Go 的 `bin` 放在 PATH 最前，再复核版本。
用 `(cd web && corepack pnpm --version)` 核实仓库指定的 pnpm。

执行[原生预检与依赖预热](operations.md#原生预检与依赖预热)。按[影响矩阵](operations.md#验证时机)
选本地验收。正常 full 候选使用已记录 SHA 的 `bash scripts/verify.sh --local --candidate FULL_HEAD_SHA`，
并执行 PostgreSQL、OIDC、生成下游、交付等适用专项。无参数入口用于受控诊断或显式升级，见影响矩阵。

[CI 工作流](../../.github/workflows/ci.yaml)使用 Ubuntu 24.04 的原生 AMD64 和
ARM64 托管运行器。每种架构都构建并重放自己的发布包，分别运行后端、PostgreSQL、前端、
开发容器实际登录、Keycloak、预览管理、交付、隧道与 systemd 验证。
`tunnel` 和 `tunnel-oidc` 各自覆盖普通及共享入口。每个消费者下载
[对应架构的包](production-delivery.md#原生发布包)，报告名称也含架构。
任一架构失败都不能通过 `starter-gate`。通用生成、演进及下游验证仍按原清单运行。
只选部分任务的结果仅供诊断。不要把另一提交的成功记录作为当前提交的验收结果。

- PostgreSQL 16/17、Keycloak 和 Playwright 固定公共索引以及两个架构各自的子清单和配置，
  执行时按子清单摘要拉取，检查本机镜像、层和运行配置。记录见 `contracts/advanced` 和
  `scripts/runtime-env/tunnel-images.mjs`。更新时两种架构都要核对。
- 浏览器依赖使用 Ubuntu Noble 的签名元数据。AMD64 使用 archive 和 security，
  ARM64 使用 ports 的 ubuntu-ports。两者分别校验平台、版本、大小、包摘要、签名和固定密钥环。
  `node scripts/prepare-browser-apt.mjs` 与 `node scripts/verify-browser-apt-install.mjs`
  在本机架构运行。保留拒绝异构包、篡改与额外文件的断言。
- 重启仍要求精确的可执行路径、进程和容器身份。长连接单独验收，先核对两个边缘节点的
  原 WebSocket 和 SSE 均连续可用至少 35 秒、各自收到超过 50 条消息且无提前关闭，
  再执行撤权，10 秒内拒绝新请求并关闭原连接。检查每次尝试的 `tunnel-browser.json`
  中逐流计数、存活时间与关闭时间。前置失败不能当成已执行撤权，禁止自动重放写操作。
- 本地开发容器不能代替原生 systemd。独占 CI 的 `agent-native` 继续验证原生安装、注册、
  低权限进程、升级、回退、退役、再次准备及取消。不要在共享主机安装服务。

`corepack pnpm test:e2e` defaults to the **app** project only. It is not the full gate.
Choose one explicit fixture project using `STARTER_E2E_SUITE=roles corepack pnpm test:e2e`
and `--project=roles` when calling Playwright directly. Unknown names, multiple
selections in one fixture, retired priority flags and missing IdP dependencies
fail. Retries default to zero. Each mutable suite needs its own Dataset.

The common runner accepts full immutable source commit IDs:

```bash
node scripts/test-e2e.mjs --suite app,roles,members --source FULL_40_HEX_SHA
node scripts/test-e2e.mjs --suite oidc --source FULL_40_HEX_SHA
node scripts/test-e2e.mjs --suite embedded --artifact /absolute/release/manifest.json
node --test scripts/preview.test.mjs
```

It creates a new linked checkout and per-live-case environment with private credentials; the pure mocked integration group shares only its non-mutating backend fixture, pins its source hash,
records case inventory, rejects zero tests, runs a real browser and cleans its
owned environment in finally. Failure/retry uses a new run/attempt directory;
previous failures and raw result hashes remain available. Private fixtures and
storage states must not be published as ordinary CI evidence.

`frontend-integration` contains the existing mocked and fault injection UI cases;
its result is separate from live app/roles/members/attachments/customers/
provisioning/workorders/admin-boundary and OIDC checks. Dev-fixture results are
not embedded production acceptance. Human keyboard/assistive-technology review
is a separate result and cannot be inferred from an API test or screenshot.

The exact original case/title/source-line migration inventory is in
[the ledger](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/PREVIEW-LEDGER.md), with the exact69 original case IDs,
explicit new projects and coverage correction in [the case map](../../plans/PREVIEW-CASE-MAP.json).
`node scripts/preview-case-map.mjs` regenerates discovery-only inventories without
starting any service; discovery does not count as execution. Existing unit, Go race, PG barriers,
independent generated28+14+query12, behavioral mutants, delivery/restore, downstream,
evolution and dependency gates remain required. The manager tests join
`starter-gate`; they do not replace any of those gates.

Original discovery projects come only from that frozen69 map; new suites do not
change its bytes, identities or denominator. The additional `presentation` suite
is explicitly mocked and runs separately via `node scripts/test-e2e.mjs --suite
presentation --source FULL_COMMIT` (also wired in verify.sh and CI). Embedded
module-quality9 and the default downstream12 remain separately executed suites;
the latter includes a real declared `constructor` enum value with an omitted
tone to verify the neutral fallback reads only own mapping keys.
Installation structure tests use five hash-locked supported-source fixtures,
so an installed downstream's handwritten wiring cannot redefine their baseline;
the real plan/doctor still refuses unknown or evolved public structures.

Every attempt keeps raw JSON, trace and service logs privately even after failure
and resource cleanup. Structured results distinguish product failure, environment
failure and cleanup failure. Ordinary CI artifacts contain aggregate results and
checked service logs; they exclude secrets, dumps and raw traces. A repaired rerun
creates a new attempt and never overwrites the failed one. `--case` is an explicit
local diagnostic narrowing with an uncovered-case list; CI runs full denominators.

Failed CI jobs additionally print sanitized browser case summaries before owned
cleanup; see the [public diagnostic policy](preview.md). Unknown error text and
sensitive fields are `[redacted]`, rather than exported as assertion values.
The existing CI regression command covers this publication boundary without
starting browsers or services: `node --test scripts/ci-suite-evidence.test.mjs`.

A module can contribute `web/tests/modules/NAME/suite.json`, `fixture.json` and
ordinary spec files. The suite declaration is `{ "format":"starter-module-suite/v1",
"module":"NAME", "files":["NAME.spec.js"] }`; files must be committed ordinary
files in that directory. Run `--suite module:NAME --artifact ...`. The finite
`starter-module-fixture/v1` recipe `crud-role-matrix/v1` creates explicit own,
read-only, write-only and administrative personas in alpha/beta. An optional
`delegation` map names only this module's declared keys and reviewed own/tenant
ceilings; it grants no business role implicitly. The explicit fixture validates its module Catalog; ordinary grants use current role APIs. No arbitrary SQL, shell hooks, auth or Layout override
is accepted. The fresh stocktasks fixture demonstrates discovery and a command
that remains denied until an explicit runtime role preview/apply.

The historical OIDC case title “external realm-admin with matching email is not
automatically bound” is retained as a case identity. Its current assertion verifies
that the same display/email or local username never merges accounts: the external
issuer/sub creates a distinct UUID bare account with no roles or memberships.
Online tenant administration must explicitly add it. Mixed-mode self-linking instead
requires a recent local password check and a verified state/nonce/PKCE callback;
manual sub prebinding and automatic group/role grants are rejected.

The no-introspection OP fixture uses the maintained ZITADEL OP package, separately
from Keycloak. Go tests cover two providers, JIT, profile snapshots, refresh rotation,
expiry/revocation, invalid callbacks and provider lockout. Introspection providers are
checked every protected request; others expire after the short session period and
must successfully refresh. No direct external token is accepted on business APIs.

`web/tests/identity-journey.mjs` runs its live flow groups and 1440/390 screenshots
with one browser launch. It resolves the repository-locked Playwright and passes
executablePath only when PLAYWRIGHT_CHROMIUM_EXECUTABLE is explicitly set. Local
Chromium 1248 override evidence must be labelled; CI installs the locked browser
(Playwright 1.61.1 requires revision 1228). Never install into the shared node_modules
symlink, mutate its packages or commit the symlink.

## 诊断与反馈效率

原生开发夹具逐例分配数据和进程，记录后端进程身份后立即启动并记录 Vite。
两者可以同时初始化。后端就绪、前端身份和代理探测全部通过后才运行用例。
任一探测失败都保留失败回执并回收本例已登记的进程，不重试或跨例共用服务。

沿用根 [AGENTS.md](../../AGENTS.md) 的执行流程和最终验收矩阵，在现有任务/PR
记录以下决定，不新增每个 SHA 专属的调度器、报告体系或流程文档。

1. 运行 `bash scripts/verify.sh --plan`，确认基点、工作区与 `local` 的范围，再用 `--quick`
   和具体失败复现获取首次反馈。工作区建议可能只覆盖正在编辑的文件，最终本地范围始终看整个分支。
   quick 不是业务用例通过的证据；按当前切片优先使用现有最小入口：Go service 用
   相关 package / test，权限规则用正向、拒绝、撤权用例，页面行为用前端 state / 相关浏览器 suite，
   查询用真实数据库专项，生成器用相关生成与独立验证，执行器用现有脚本回归。
   例如在 server 目录使用 `go test -race -count=1 ./internal/starter/projects`，
   在根目录使用 `node --test scripts/tests/local-plan.mjs` 验证候选选择和参数行为，
   按需使用 `node --test scripts/local-verification.test.mjs` 验证阶段及接线；浏览器、数据库与生成器专题继续
   使用下文已有入口。只需当前切片相关的用例，不能以此替代最终范围。
   只有待核实的问题需要远端环境时才使用[部分 CI](#诊断用部分-cici-lanes)。
2. 先看剩余 CPU、内存、磁盘与实际可用槽位。独立审查、已有页面体验走查、文档核对和远端 CI
   可以并行。受同一构建锁保护的准备步骤串行，各分配不共用数据库、状态目录或会话。
   [并行本地 full](operations.md#验证时机) 和 fresh-verify 的 e2e 片启用 `--parallel-dev`。
   至少两个空闲槽时，product-experience 和其余普通开发套件分两组，各用独立工作树与运行目录。
   只有一个空闲槽时整组串行。汇总时核对源码、用例清单、Dataset 唯一性和清理结果，失败不重试。
   PostgreSQL 测试夹具通过连接启动参数设置各自的 search_path，重连后保持 schema 隔离。
   使用完成通知或有间隔的状态检查。新失败先读私有证据，集中修复，同一结论不反复累计审查。
3. 记录首次反馈、准备、测试、清理、排队和总墙钟时间。对照运行须列出 SHA、原生架构、工具版本、
   依赖身份、冷暖缓存和实际用例。复用 `starter-stage/v1` 的 `durationMs` 以及预检输出。
   `STARTER_STAGE_BUDGET_SECONDS` 默认 900 秒，可设为 1 至 99999 的整数。阶段结束若超出预算，
   输出 `overBudget` 和 `starter-budget/v1` 提示，检查该阶段的日志、缓存和资源争用再决定下一步。
   提示不杀进程、不重试、不改变退出码、用例截止或生产超时。父子阶段、并行任务耗时不要相加。
4. 按 [冻结流程](development-workflow.md#4-冻结候选与最终本地验收) 收敛后，
   以记录的干净 SHA 运行适用本地验收和正式 CI。已有阶段成功仅对这一候选及其实际覆盖范围
   有效。独立审查和适用体验验收均须完成。保留失败、恢复尝试、清理结果和未执行项。

- **先验证高风险接缝。** 涉及 systemd、UID/GID、文件权限、真实 WSS、TLS 或发布封装时，
  先在允许操作的独占目标环境打通最小真实链路，再扩大实现。普通文件测试、静态校验、
  mock 和容器分别提供其实际覆盖的证据，不能替代原生系统服务验收。
- **选择能改变下一步的最便宜实验。** 先查已有失败信息，再跑相关单测、原单例或最小真实复现；
  只有需要真实产物或完整集成才能回答的问题才启动相应构建和门禁。新增观测前先说明：
  哪个未知分支需要区分、什么有限信号能区分，以及观察到各结果后分别做什么。
  若新信息仍不能区分这些分支，先修正实验设计，不连续增加观测层或盲目重复 CI。
- **私有诊断与公开证据分开。** 在任务许可范围内读取已有私有日志的首个实际错误，
  先定位命令、阶段和源码位置；不把任意错误文本、配置、凭据、认证 URL 或 trace 发布到普通产物。
  需要跨清理保留信号时，优先复用现有阶段/结果格式，保存有界失败码、身份绑定和独立清理状态。
  不为脱敏而丢掉定位能力，也不为定位而扩大公开内容。
- **按真实前置驱动浏览器。** reload、授权刷新或导航完成不必然意味着 SPA 首次路由已经挂载；
  等待本流程实际需要的可见就绪状态。折叠详情中的字段先按真实用户步骤展开再断言。
  单独证明是驱动前置缺失，才能修改 helper；不得放宽产品断言、撤权时限或取消原负例。
- **契约变更要沿消费者检查。** 新增外键同时核对清理依赖顺序与恢复表清单；
  新增锁读取核对最小列权限；时间 fixture 遵循生产 UTC/精度约定；事务 barrier
  覆盖实际数据库 Commit 路径。制品身份绑定变化还须检查发布、下游与故障注入，
  避免旧负例在预检就被拒绝，却没有到达它声称验证的 runtime 阶段。
- **故障注入也要保护共享输入。** 注入范围限本次实例和候选，退出恢复原行为；
  旧失败记录保留，使用本次新增且身份匹配的事件作断言。GC/保留期负例的候选不得
  同时是后续验收依赖的共享制品或镜像，不能通过修改共享缓存或削弱身份校验构造失败。
- **准备与清理覆盖中间状态。** 复用现有入口核对工具链、空间预算、空闲端口及所选依赖，
  不接管未知服务。前置纠正后再执行原命令时，保留原准备失败并明确实际测试次数。
  清理分别覆盖未创建、部分创建和完整运行状态；对象不存在须明确确认，查询失败或归属
  不明仍拒绝删除。manager 清理成功不代表原生服务清理或平台属性恢复成功。
- **集中收口，不以重跑换绿。** 相关修复保留可审查提交，按完整问题批次复审受影响增量；
  不为状态更新重复累计审查。候选收敛后按现有矩阵完成最终验收。调查偶发失败的受控重复
  须提前记录目的、次数和停止条件，保留原失败，不引入测试重试或自动写重放；一次通过只
  能说明本次未复现，不能证明旧失败根因已解决，更不能把历史或部分 CI 作为当前完整门禁通过。

### 运行流程与资源寿命

先在现有任务/PR 写清一条完整运维任务的前置、执行、退出及恢复路径，不新增流程文档。
复用现有资源前，沿实际源码核对获取点、持有者、释放点和取消路径；不能只看容量数字、
字段名或“复用已有实现”的设计结论。长连接、短请求、全局容量和每站点容量分别核对。

| 已出现的问题类型 | 实施前必须回答的问题 | 最小验证 |
| --- | --- | --- |
| 两条常驻 WSS 占满容量，升级所需目录查询持续 429 | token 是握手结束释放，还是整条连接结束释放？全部受支持设备在线时，短查询是否还有执行路径？ | 保持正常满连接，执行一次必要查询并确认原连接未断；另验真正短请求过载与取消释放。不要靠断开设备、提高预算或旧回执绕过。 |
| 旧进程已停，界面提示恢复，但状态机只允许继续发布候选 | 每个下一步是否有合法前置、授权和持久状态迁移？候选被撤回或被放弃时，能否保留原部署并显式退出？ | 用已知停机现场走完中止、精确清理或保留旧槽、终结意图，再允许独立显式启动。未知或混合现场仍拒绝，不自动重放。 |
| 二进制回退顺带恢复旧 ACL、CA 或凭据 | 实际 unit、配置路径和记录 hash 绑定了什么？回退改的是二进制还是整个旧布局？满两槽时迁移如何腾挪？ | 沿真实路径验证安全集保持当前值；列出多文件发布和部分清理的中断点，核每个已知恢复动作，不用修改旧 hash 冒充原记录。 |

拒绝测试通过不等于正常任务可用。先验证必要的成功路径，再加入常态满载、取消、撤权和
中途停止等受影响状态。设计审查没有追踪到的实现事实应及时修订设计；不得为服从旧提案
继续交付已经证实不可用的流程，也不能由此放宽权限、容量或未知状态保护。

可重复操作的主链应包含下一次使用。例如升级不能止于 A→B→A，还须明确退役不用的槽、
准备下一候选和取消后的资源状态；首次实施时就把同一条真实验证路径接入现有入口。
设计恢复动作时同时回答缺失内容从哪里来、谁授权、还需几个槽，以及取消后留下什么。
只对承诺支持的已知状态实现恢复；未知或混合状态仍阻断，不因测试容易构造就默认扩成
通用自愈、完整 crash 矩阵或新调度框架。新的必要恢复范围应先更新原任务 AC。

以完整风险切片收口反馈：一次汇总确定问题，集中修复，按固定来源复核受影响增量并关闭
原 finding；未改变的设计不重复早审，旧功能不反复累计复审。通过后继续已授权的下一步，
不等负责人重复说“继续”。新的信任来源、特权动作或容量假设仍需明确审查；最终候选的
独立审查、适用完整本地验收和完整 CI/starter-gate 不减少。

任务负责人应把实现、现有验证入口和清理消费者作为一个风险切片交接，集中给一次修复任务。
普通 driver、文案和呈现修复在安全合同未变时由负责人直接核受影响增量；新的授权、信任或
特权清理边界做专项独立审查。最终独立 review 保留，不让每个 helper、回执或已关闭 finding
产生重复双轴审查或串行等待。相关检查通过后继续，只有新改动、失败或未解决问题才扩大复验。
复盘优先记录首次真实反馈前做了多少工作、哪些等待和返工可避免；提交数、测试数、
代码行数及回执数量不能替代用户任务的完成。经验写入文档后，明确是否已进入主线，
并立即应用于当前工作，不能把尚未合入的本地规则称为其他 Agent 已遵守的默认行为。

进度更新优先说明实际走通的任务、当前唯一阻断及下一步。SHA、命令和证据索引保存在
现有任务/PR及回执；需要区分候选或验收归属时再引用，不在每次更新重述全部历史失败。
只有真实平台才能回答的问题，应尽早在允许的独占目标上取得最短反馈，而不是等纯判断
与文件测试全面铺开后才首次验证。普通临时目录 IO 仍不能证明原生系统服务行为。

### 失败反馈与局部恢复

- 首次集成前逐个核真实消费者：当前角色能否调用该 API、DTO 必填版本、发行库存与实际
  迁移 lineage、固定 Host，以及镜像内实际可执行工具。用已有最短入口验证，避免每发现
  一个普通调用错误就重建整个产品；不得补权限或放宽守卫来适配错误的测试调用。
- 准备步骤在原结果格式中保留有限阶段、退出类别和独立 cleanup 状态，随既有普通产物
  保留到 runner 销毁后。认证正文、任意 stderr/stack/URL 仍留私有；只有“failed”且定位文件
  已随清理消失，不足以支持下一步诊断，也不应因此再建一套观测框架。
- 环境准备失败后，先用原最短下载/校验入口确认当前前置。确有恢复理由且 SHA、输入与
  安全约束未变时，可明确限定一次仅失败 job 的恢复，保留原失败、成功 job 和完整本地结果。
  分开记录 run/attempt 与实际新执行项；聚合列表中的成功记录不等于再次执行。再次失败就停，
  不自动循环重跑，也不把准备成功说成产品用例通过；最终完整 inventory/gate 仍必须成功。
- 多页面截图前明确目标页、视口和前台准备，保留原断言、全页范围与超时。出现超时可做
  一次同页单变量对照，原错误继续计失败；后继成功只支持该现场的准备措施，不证明旧失败
  来自字体、后台页或产品逻辑。诊断截图不能替代原完整用例和人工查看画面的体验验收。
- 诊断复用已有制品时遵守原加载器与身份校验，分别记录执行脚本和实际 runtime 的版本；
  不能把新脚本加旧 runtime 的通过结果当作新 HEAD 的交付证据。保留完整最终验收要求。

## 用户体验交付检查

沿用[视觉系统](visual-system.md)和现有任务/PR，不另建体验流程文档或自动审批框架。
任务负责人对可用性负责；执行 Agent 完成功能和体验自查，独立 reviewer 检查实现与
用户旅程、状态和视觉规范的一致性。技术检查与体验检查分别给结论，任一未通过
都不能把可见功能称为产品就绪。无需用户逐阶段确认，重大方向歧义才请求澄清。

| 阶段 | 在现有任务/PR 中的最小交付物 | 继续条件 |
| --- | --- | --- |
| 开始实施 | 一条主任务的进入→操作→结果→返回路径；适用的首次使用、进行中、已完成、失败、无权、结果未知状态，以及每种状态的下一步 | 明确用户目标、页面主次和真实/模拟边界；不能只列 API 和控件 |
| 早期可用切片 | 可操作预览，先走通一条完整路径；必要时先用内存原型探索，再接真实组件与 API | 负责人实际查看画面并操作，确认方向和状态表达成立，再扩大 UI；必要的原生/网络/安全接缝验证可并行，不等整个后端完工才展示 |
| 候选收敛 | 真实实现的主路径和适用异常状态、桌面/390px/320px、键盘返回和草稿保留的实际走查 | 执行者自查、负责人走查、独立 review 的问题集中修复；按改动风险选择受影响检查，不为每次视觉调整重复完整门禁 |
| 正式交付 | 体验结论（负责人、版本、已走路径、未覆盖项）及原有技术验收结果 | 体验问题已收口，精确最终 HEAD 的适用完整本地验收、CI/starter-gate 和独立审查通过；原型结果不代替真实实现验收 |

走查至少回答：首屏能否判断“这是什么、当前怎样、下一步做什么”；当前状态与主动作是否
一致；低频编辑、技术指纹和长说明是否合理收纳；错误能否理解并恢复；返回、取消和背景
刷新是否保留输入与焦点；窄屏长内容和最后一个动作是否可达。安全规则、完整标签、错误
信息与复制原值的入口保留，收纳不等于移除能力。

证据应写“实际做过什么、发现什么、修正什么”，并区分未执行、模拟、实际通过和失败。
截图必须被实际查看；程序截图成功、无溢出或按钮尺寸合格均不足以证明页面层级清楚。
若主任务或状态表达不成立，回到设计与受影响验证阶段，收敛后再冻结候选做正式验收。

## 默认生成产品质量回归

该回归独立于固定28+14权限分母，沿同一Environment、不可变source/Build与每case Dataset。

```bash
node scripts/test-e2e.mjs --suite module-quality --source "$(git rev-parse HEAD)"
# 新下游：两次原样生成、独立verify、只读安装plan、精确source preflight、显式patch应用、doctor、真实Build与embedded suite。
python3 scripts/verify-default-experience.py --out /absolute/new-default-product-downstream
python3 scripts/verify-default-experience.py --module inventory --out /absolute/new-noenum-product-downstream
python3 scripts/module-install.test.py
```

`module-quality`验证当前原样工单生成页的中文caption/CRUD/320、390、桌面/键盘展开和复制原ID。
`scripts/verify-generated.sh` 另生成 `contracts/examples/fieldmatrix.json`（10 字段、3 组）作为共享 CRUD 组件的多字段压力形状，经 SFC 编译/lint 与 28+14 验收；CI `default-shape` 另以 `verify-default-experience.py --module fieldmatrix` 原样安装并运行 `scripts/fixtures/fieldmatrix-e2e`，覆盖极值下的列表、详情分组与 >8 字段全宽编辑器。
macOS 本地运行生成器相关脚本时，`TMPDIR`/`mktemp` 须给出不经符号链接的真实目录（`/var` 与 `/tmp` 均为符号链接），否则生成器按设计拒绝输出。
新下游qualitytasks只贡献显式module suite，原生成列表/详情/表单/descriptor及全部九文件按receipt逐字校验，不手补详情；长标签、特殊文本、隐藏归属/深链/刷新/Back/无效ID/独立权限与dirty取消单独验证。unknown enum回包属fault-injected-live测试，不计为正常live响应。
这些自动case不等同于原生text-only 200%或Orca通过：后两项须记录真实浏览器字体/几何和读屏输出，禁止deviceScaleFactor/rootCSS代替。

原生放大与真实读屏是两个独立检查，需Linux上已安装Xvfb、Firefox/geckodriver、Google Chrome、Orca和speech-dispatcher；不更换应用工具链，不修改宿主信任/桌面设置。先完成上面的新下游Build，取该run的精确artifact路径：

```bash
node scripts/verify-native-default.mjs --artifact /absolute/qualitytasks-release/manifest.json --repo /absolute/qualitytasks-application --out /absolute/new-native-evidence
node scripts/verify-native-default.mjs --orca --artifact /absolute/qualitytasks-release/manifest.json --repo /absolute/qualitytasks-application --out /absolute/new-orca-evidence
```

两命令使用既有Environment创建一次性test Dataset和精确source-mode checkout，finally清理；浏览器/读屏器用专属X display、D-Bus和runtime目录。Firefox通过自己隔离浏览器的native fullZoom=1/textZoom=2校准14→28，使用[标准BiDi viewport](https://developer.mozilla.org/en-US/docs/Web/WebDriver/Reference/BiDi/Modules/browsingContext/setViewport)精确设置1280/390/320布局宽度，不设置devicePixelRatio/页面CSS字体。只请求窄窗口时Firefox会钳到500px，不能当作320/390通过。native输出单列正常CRUD与unknown回包fault-injected-live。`--orca`以真实Orca的SPEECH OUTPUT检查原生HTML对照、生成表单标签和复制status，不能拿ARIA树当通过；读屏失败保留原日志并返回非零。


008增加 product-experience（normal-live/fault-injected-live）与独立query12，原69及28+14保留。当前rich12与noenum3在各自全新派生应用执行，互不借用手写fixture。浏览器family串行调度，避免一个family创建Docker网络打断另一个Chrome静态资源；无自动写重试或测试重试。

原生任务默认使用本任务辅助端口31970、独立X191/X192，先检查占用并记录owner。Orca wrapper创建0700 runtime中的专属Pulse Unix socket和null sink，finally只停自己的进程；没有系统pulseaudio时可显式提供 `STARTER_NATIVE_PULSE_BINARY`/`STARTER_NATIVE_PULSE_MODULES`/对应私有LD_LIBRARY_PATH。既有桌面声音服务、信任库与用户预览不改。完整读屏SPEECH OUTPUT与非静音音频两项都必须实际验证。

显式性能job：`STARTER_PERFORMANCE_REPORT=/private/new-report.json go test -count=1 -run '^TestProductQueryPerformance$' ./internal/starter/runtime`（cwd server；PG另从私有文件设置STARTER_TEST_POSTGRES_DSN）。未给report时只明确skip该性能job，不计性能通过或安全分母；固定28+14+query12没有skip。输出含60/10000、own/tenant、首次/20次median/p95、EXPLAIN与工具信息；first表示候选查询首次调用，之前已执行基线，不称冷缓存。生产浏览器/双语言和资源开销另列。

## Draft 与正式 CI

Draft 默认只运行 `draft-fast`（`verify.sh --plan` 和 `--quick`）；
即使成功，`starter-gate` 也明确拒绝将它视为正式验收。Ready 事件即使
HEAD 不变也重新开始正式验证；转换回 Draft 会取消被替代的 PR run。
正式 PR HEAD 必须包含当前 main，changes 与最终 gate 分别刷新 main、
校验候选 commit/tree 与 migration lineage。基线变动必须更新后重验。
不强制修改 GitHub 分支保护；无保护时合并前仍须人工确认候选与当前 main 一致。

## 诊断用部分 CI（ci-lanes）

运行 `bash scripts/verify.sh --plan` 查看 `quick.requested`、`quick.jobs` 和 `quick.directive`。
前者给出候选任务，第二项包含依赖闭包，最后一项是可选的 PR 诊断指令。建议不会写入 GitHub 输出，
也不会提交或触发 CI。按待区分的故障选最少 job。在已有 PR **最新 head 提交**的提交信息中单独写一行。

```bash
git commit --allow-empty -m 'ci: rerun selected jobs' -m 'ci-lanes: frontend,provisioning'
```

- 只认 `pull_request` 事件的 head 提交信息；PR 正文、更早的提交、`push`（main）与 `workflow_dispatch` 一律忽略，按原规则全量或 docs 分类。fork PR 没有 upstream 写权限，无法触发 upstream 的 `workflow_dispatch`，因此不提供 dispatch 输入。
- 可选值是 `scripts/ci-inventory.json` 的 `full` 列表。`requires` 自动补齐依赖：选 `preview-manager`/`delivery`/`module-quality` 带上 `release`，选任一 `fresh-*` 带上 `fresh-prepare`。未知名称、空列表、空条目或多行指令让 `changes` 失败并列出可选值。
- 被选 job 的内容、证据加密与保留与全量运行相同；未选 job 显示 skipped。
- **部分运行不能作为合并证据。** lane 为 `partial` 时 `starter-gate` 必然失败，日志与摘要标注 "PARTIAL RUN"，并单独说明被选 job 是否全部成功。合并前必须再推一个不带 `ci-lanes:` 的提交，在最终 HEAD 上得到全量 CI 与 `starter-gate` 通过。
- 回归：`node --test scripts/ci-lanes.test.mjs`。

## macOS 本地说明

本节记录本机差异，不能据此放宽Linux CI或安全检查。只用已安装工具；不改全局PATH/shell配置、不安装软件，不在共享node_modules安装/修改包。私有快照的Vite须显式设置cacheDir到该任务私有目录，避免默认写共享node_modules/.vite。

- `/var`是指向`/private/var`的符号链接；无参数`mktemp -d`默认可能生成/var/folders路径，生成器会按祖先必须真实目录的安全检查拒绝。用户提供的`/private/tmp/starter-ux/shim/mktemp`仅把这一种调用转到/private/tmp，其余原样转发；不修改生成器。此机器已批准的命令为`PATH=/private/tmp/starter-ux/shim:$PATH bash scripts/verify-generated.sh`，只影响该进程，Linux CI不需要shim。
- 本机 `/bin/bash` 为 3.2，缺少 EPOCHREALTIME 时阶段计时回退至秒精度。可在宿主机查看 `--plan`。完整验收使用原生 Linux，不能用宿主机零散子检查替代。
- 使用tarfile安全提取`filter='data'`的`verify-snapshot-mutant.py`、`measure-cleanup.py`需要Python≥3.12；不要用系统Python3.9声称完成验收。此机器可显式调用已安装的`/opt/homebrew/bin/python3`，不改PATH或安装Python。
- 仓库锁定@playwright/test/playwright-core 1.61.1，browsers.json要求chromium1228；本机只有1248缓存。这不是脚本解析到另一副本。CI按锁执行playwright install。当地证据可显式设置`PLAYWRIGHT_BROWSERS_PATH=/Users/administrator/Library/Caches/ms-playwright`及`PLAYWRIGHT_CHROMIUM_EXECUTABLE=/Users/administrator/Library/Caches/ms-playwright/chromium-1248/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`。含空格值须shell引用；脚本仅在设置该变量时传executablePath，不硬编码路径、不下载浏览器。报告注明使用1248。
- Docker Desktop的host网络位于Linux VM内；Mac主机curl不一定能访问容器loopback。生产容器验证须用本任务独占探针加入精确容器network namespace，仍分别检查`/api/health`与`/readyz`，不只验证容器running。CA证书文件路径也与Linux不同；本地构建调用适配不能替代Linux原制品/TLS/backup/restore流程。
- Linux `/proc`进程身份、flock、GNU `du -sb`/bounded tmpfs预算、非法UTF-8文件名检查无法作为macOS等价结果；非法文件名会EILSEQ，完整manager/runtime/lifecycle及对应CI lane交Linux验证。逐项报告未覆盖，不跳过断言换绿。

### 历史独占 Linux 容器复现记录（旧工具链）

以下命令保留旧身份重构任务的容器复现语境及当时 Go1.26.10/Node24.22.0 的下载与校验值，**不是当前工具链准备步骤，不应直接复制执行**。
当前 Go 最低版本为 `server/go.mod` 的1.27.2，pnpm为 `web/package.json` 的10.34.8，Node为24；
应按当前 `.github/workflows/ci.yaml` 与 `.github/actions/preview-setup/action.yml` 的准备和验证入口，在本任务独占环境中核对实际工具链。
不据此增加 `make verify-linux` 等新入口，也不能把私有 macOS adapter 的结果标为完整 lane 通过。下列容器、镜像、端口和哈希仅描述旧任务，不能作为接管当前资源的依据。

宿主只准备独立快照与有归属的容器，不安装工具、不共享 node_modules/Go 缓存/Docker socket、不发布任何宿主端口：

```bash
umask 077
candidate=$(git rev-parse HEAD)
test -z "$(git status --porcelain --untracked-files=no)"
task_root=$(mktemp -d /private/tmp/starter-identity-linux-XXXXXXXX)
task_owner=$(basename "$task_root")
git clone --no-hardlinks --no-checkout "$PWD" "$task_root/snapshot"
git -C "$task_root/snapshot" checkout --detach "$candidate"
docker pull ubuntu@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd
printf 'FROM ubuntu@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd\nLABEL starter.identity-ci-owner=%s\n' "$task_owner" > "$task_root/Dockerfile"
docker build --pull=false -t "$task_owner:runner" - < "$task_root/Dockerfile"
task_network=$(docker network create --label "starter.identity-ci-owner=$task_owner" "$task_owner-network")
task_container=$(docker run -d --rm --init --privileged --cgroupns=private \
  --memory=5632m --memory-swap=7g --cpus=4 --pids-limit=4096 --shm-size=1g \
  --label "starter.identity-ci-owner=$task_owner" --network "$task_network" \
  --mount "type=bind,source=$task_root/snapshot,target=/snapshot,readonly" \
  "$task_owner:runner" sleep infinity)
```

创建时把完整 container/network/image ID、唯一 tag、owner、snapshot 路径及 SHA 写进任务目录的 `owner.json`（0600，目录0700）。检查 `docker inspect` 的 Mounts 恰好只有上述只读快照。`--privileged` 只给这个容器，用于内部 tmpfs、独立 Docker daemon 与 Linux 进程测试，不能挂载宿主 socket 或修改宿主 binfmt 注册。

容器内以 root 准备工具，再以独立 `runner` 用户执行测试。Ubuntu 26.04 的系统 Python 在本任务为3.14.4；Go1.26.10、Node24.22.0、pnpm10.34.8，不能让 root 目录中没有 package.json 的 Corepack 自动选择最新 pnpm。工具包安装须串行，避免 Playwright 的 apt 与另一个 apt 争锁：

```bash
# 以下仅在该容器内执行；官方 HTTPS 源需要先有 CA。
export DEBIAN_FRONTEND=noninteractive
apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=30 update
apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=30 install -y --no-install-recommends ca-certificates curl openssl
sed -i 's|http://archive.ubuntu.com|https://archive.ubuntu.com|g;s|http://security.ubuntu.com|https://security.ubuntu.com|g' /etc/apt/sources.list.d/ubuntu.sources
apt-get -o Acquire::Retries=1 -o Acquire::https::Timeout=30 update
apt-get -o Acquire::Retries=1 -o Acquire::https::Timeout=30 install -y --no-install-recommends \
  git bash util-linux findutils coreutils python3 sudo gcc g++ make docker.io docker-buildx iptables uidmap xz-utils unzip libnss3-tools fuse-overlayfs
mkdir -m 0700 /tmp/task-tools
cd /tmp/task-tools
case "$(dpkg --print-architecture)" in
 arm64) go_arch=arm64; node_arch=arm64
   go_sha=3f4227ce7b206a513e794f1393adb473a07b46e94d18bd15d1c684bbb7319797
   node_sha=fef00bb4d36e1c50104a9775a10359beee98f162b4104dd12472c75065c6a143;;
 amd64) go_arch=amd64; node_arch=x64
   go_sha=ccfe7ae822d2c2f41f4fe7c956199967a4dac22d0ee0d2b2bfdb440aab3b20c5
   node_sha=cc2f601cee82d9a5a233302fe307abc600727035fd7d2c3a3571755989e95008;;
 *) exit 1;;
esac
curl --fail --location --retry 2 --continue-at - --max-time 900 -o go.tar.gz "https://go.dev/dl/go1.26.10.linux-$go_arch.tar.gz"
curl --fail --location --retry 2 --continue-at - --max-time 900 -o node.tar.xz "https://nodejs.org/dist/v24.22.0/node-v24.22.0-linux-$node_arch.tar.xz"
printf '%s  go.tar.gz\n%s  node.tar.xz\n' "$go_sha" "$node_sha" | sha256sum --check
tar -xzf go.tar.gz -C /usr/local
tar -xJf node.tar.xz --strip-components=1 -C /usr/local
ln -s /usr/local/go/bin/go /usr/local/bin/go
ln -s /usr/local/go/bin/gofmt /usr/local/bin/gofmt
corepack enable
useradd --create-home --uid 1001 --shell /bin/bash runner
usermod -aG docker runner
printf 'runner ALL=(ALL) NOPASSWD:ALL\n' > /etc/sudoers.d/task-runner
chmod 0440 /etc/sudoers.d/task-runner
cp -a /snapshot /worktree
chown -R runner:runner /worktree
install -d -m 0700 -o runner -g runner /runner-temp
# 在启动内层daemon/容器之前，为本任务私有cgroup开启嵌套控制器。
python3 - <<'PY'
import errno,pathlib,time
p=pathlib.Path('/sys/fs/cgroup')
assert pathlib.Path('/proc/self/cgroup').read_text().strip()=='0::/'
assert (p/'memory.max').read_text().strip()=='5905580032'
enabled=(p/'cgroup.subtree_control').read_text().split()
if enabled:(p/'cgroup.subtree_control').write_text(' '.join('-'+c for c in enabled)+'\n')
assert (p/'cgroup.type').read_text().strip()=='domain'
(p/'init').mkdir()
for attempt in range(20):
 for pid in (p/'cgroup.procs').read_text().split():
  try:(p/'init/cgroup.procs').write_text(pid+'\n')
  except OSError as e:
   if e.errno!=errno.ESRCH:raise
 try:
  (p/'cgroup.subtree_control').write_text(' '.join('+'+c for c in (p/'cgroup.controllers').read_text().split())+'\n')
  break
 except OSError as e:
  if e.errno!=errno.EBUSY or attempt==19:raise
  time.sleep(.1)
PY
dockerd --host=unix:///var/run/docker.sock --data-root=/var/lib/task-docker \
  --pidfile=/run/task-docker.pid --storage-driver=fuse-overlayfs --bip=172.30.239.1/24 \
  --default-address-pool=base=172.29.0.0/16,size=24 --log-level=error > /tmp/task-dockerd.log 2>&1 &
# 确认 docker info 成功后再继续；不设置 TCP Docker endpoint。
cd /worktree/web
sudo -u runner -H env COREPACK_DEFAULT_TO_LATEST=0 corepack prepare pnpm@10.34.8 --activate
sudo -u runner -H corepack pnpm install --frozen-lockfile
sudo -u runner -H corepack pnpm exec playwright install --with-deps chromium
```

存储也要验证实际行为：外层文件系统不能再挂载内核 overlay 时，在这个容器内安装的 `fuse-overlayfs` 提供写时复制；不加载宿主模块、不挂载宿主 socket、不修改 binfmt。启动后检查 `docker info --format '{{.Driver}}'` 为 `fuse-overlayfs`，并执行下面的真实限额控制。不要用 `vfs` 跑多个浏览器环境：它会完整复制浏览器文件系统，双浏览器环境曾使宿主可用空间从约11GiB降到3GiB；已按精确测试PID取消并由既有cleanup释放，不能把该次中断算通过。容器内statfs反映VM文件系统，不能替代宿主 `df -h /private/tmp`；每lane及长步骤期间检查宿主剩余空间，接近5GiB时停止自己的测试并清理。没有可用FUSE时先解决该独占容器环境，不对宿主执行全局清理或更改存储配置。若更换已运行的内层daemon驱动，先保留证据和所需镜像，核对精确PID/cwd/命令并停机，确认其容器与挂载全部退出；只在已验证归属的空data-root启动新驱动，不能原地混用不同驱动的数据。

cgroup步骤依据 [Moby DinD wrapper](https://github.com/moby/moby/blob/master/hack/dind) 与 [Linux cgroup v2 约定](https://docs.kernel.org/admin-guide/cgroup-v2.html)，只处理已核对的私有namespace与外层5632MiB边界；不执行wrapper里可能涉及其他内核接口的挂载操作。必须在内层分配前完成，不能删除活跃cgroup修补环境。本任务用单独带owner标签的短命容器验证实际`memory.max=134217728`、`cpu.max=100000 100000`、`pids.max=128`并精确清理，不只看Docker HostConfig声明。

上述公开归档SHA于2026-12-11核对 [Go官方版本清单](https://go.dev/dl/?mode=json&include=all) 与 [Node官方SHA清单](https://nodejs.org/dist/v24.22.0/SHASUMS256.txt)。升级工具链时应随workflow重新核对，不能移除校验。ARM64归档在本任务已下载并校验；AMD64归档SHA仅核对官方清单，不冒称本机执行过AMD64 Go/Node工具链。

测试不能以 root 运行。每个 job 使用从快照复制/克隆的干净源、全新的 `RUNNER_TEMP`、`GITHUB_ENV`（0600）、`GITHUB_RUN_ID`/`GITHUB_RUN_ATTEMPT`/`GITHUB_JOB`；按 `preview-setup` action 原样创建0700 state、8GiB tmpfs及 mount-ownership.json，导入该 action 写入的环境变量，结束时执行 `preview-cleanup` action 的精确资源和 mount 归属检查。官方镜像按 action 的 `image-suites` 明确准备；不指向已有数据库/Keycloak。PG service 用 workflow 的 PostgreSQL16，独占容器、owner 标签、内部 loopback 5432、密码与 DSN 只写0600文件。容器内默认测试端口没有映射到宿主，不能拿宿主服务代替。

实际检查命令如下；表中 `$RUNNER_TEMP` 属于当前 job，`$STARTER_RELEASE_DIR` 是相同固定候选按 release job 构建、校验的制品。`GOFLAGS=-mod=readonly`，不用 `-mod=mod`，每个 job 结束检查 `git diff --exit-code`。

| lane | workflow 实际入口（各命令都须成功） |
| --- | --- |
| release 准备 | `node scripts/preview.mjs build --source "$(git rev-parse HEAD)" --out "$RUNNER_TEMP/shared-release"`；`node scripts/preview.mjs replay --artifact "$RUNNER_TEMP/shared-release/manifest.json"`；消费前 `node scripts/verify-artifact.mjs --restore-modes --source "$(git rev-parse HEAD)" "$STARTER_RELEASE_DIR/manifest.json"` |
| postgres | 0600文件加载 `STARTER_TEST_POSTGRES_DSN`；server目录运行 `go test -race -count=1 ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev`；`python3 scripts/verify-snapshot-mutant.py --out "$RUNNER_TEMP/starter-snapshot"`。先确认 webui/assets 只有README占位，不借用release嵌入。 |
| preview-manager | `node --test scripts/preview.test.mjs`；`node scripts/preview-case-map.mjs`；`node scripts/preview.integration.mjs --artifact "$STARTER_RELEASE_DIR/manifest.json"`；同参数运行 `preview-chaos.mjs`、`preview-migrations.mjs`；`node scripts/verify-preview-retention.mjs`。原case baseline为`b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa`，只在该job源副本执行workflow的定向fetch，不改变其他job完整Git历史。 |
| delivery | `STARTER_DELIVERY_CI=1`，设置精确自有 `STARTER_DELIVERY_POSTGRES_CONTAINER`；`python3 scripts/verify-delivery.py`，包括真实生产容器、最小角色、备份恢复及浏览器断言。 |
| module-quality | action `image-suites=module-quality`；`node scripts/test-e2e.mjs --suite module-quality --artifact "$STARTER_RELEASE_DIR/manifest.json"`。 |
| default-shape | action `image-suites=module:qualitytasks,module:inventory,module:fieldmatrix`；`python3 scripts/verify-default-experience.py --out "$RUNNER_TEMP/starter-default-product"`；分别增加 `--module inventory`、`--module fieldmatrix`、`--columns-subset`，使用workflow对应的三个独立输出目录。 |
| frontend | web目录 `pnpm run test:state`、`pnpm run lint:starter`、`pnpm run build`；`python3 scripts/verify-readme.py --out "$RUNNER_TEMP/starter-readme"`；`pnpm run test:e2e`，再分别设置 `STARTER_E2E_SUITE=frontend-integration,presentation,product-experience,roles` 各跑一次（不可把逗号串直接作为单次fixture的suite变量）。 |
| fresh 准备/传输 | `python3 scripts/verify-fresh-application.py --out "$RUNNER_TEMP/starter-fresh"`；`python3 scripts/ci-fresh-package.py pack --fixture "$RUNNER_TEMP/starter-fresh" --out "$RUNNER_TEMP/fresh-package"`；每个fresh job用自己的输出目录按workflow执行 `unpack`，在该干净下游web执行 `corepack pnpm install --frozen-lockfile`。 |
| fresh-postgres | 在解包的下游server运行与postgres行完全相同的Go race命令，显式加载自己的service DSN，不能被上游测试结果代替。 |
| fresh-runtime | `python3 scripts/verify-fresh-runtime.py --fixture "$RUNNER_TEMP/starter-fresh"`；下游根目录 `node scripts/test-e2e.mjs --suite module:stocktasks --artifact "$RUNNER_TEMP/starter-fresh/release/manifest.json"`；上游 `node scripts/ci-suite-evidence.mjs --fixture "$RUNNER_TEMP/starter-fresh/report.json" --suite module:stocktasks --require-runtime --match-build --out "$RUNNER_TEMP/ci-suite-evidence.json"`。 |
| fresh-verify | 在解包的下游根目录，设置 `STARTER_VERIFICATION_REPORT_DIR="$RUNNER_TEMP/starter-fresh-verification"`、`STARTER_UI_EVIDENCE_DIR="$RUNNER_TEMP/starter-fresh-ui"`，以 matrix 并行执行 `bash scripts/verify.sh --part core|e2e|generated`，三片合起来恰好覆盖完整 `verify.sh` 的每个阶段一次（`local-verification.test.mjs` 守护该划分）；e2e 片再运行workflow的全部11 suite `ci-suite-evidence.mjs`检查。正常本地 full 验收使用已记录 SHA 的 `bash scripts/verify.sh --local --candidate FULL_HEAD_SHA`；无参数入口的受控用途见[影响矩阵](operations.md#验证时机)。 |

workflow 中的 `ci-step.sh` 包装也原样保留；失败只发布脱敏摘要，原始日志/trace保留任务私有目录。工具准备失败、预期变异被拒绝和产品用例失败分别记录。上述 lane 通过仍不等于 GitHub `starter-gate` 通过。

该历史任务曾使用原生 Linux/ARM64 容器和 AMD64 CI runner。当前以本文开头的双架构原生要求为准。当时 Go race与Linux `/proc`/flock/tmpfs按原生命令执行，release仍由原脚本构建linux/amd64。运行前另用Go生成最小linux/amd64 ELF并成功执行，验证Docker Desktop已有兼容能力；没有注册新的binfmt或修改宿主。这个架构差异须随结果披露，不能声称与托管runner完全一致。

退出前先在每个lane执行既有cleanup，保留私有失败证据。随后从 `owner.json` 读取完整ID，分别检查 `docker inspect`/`docker network inspect`/`docker image inspect` 的精确ID和 `starter.identity-ci-owner` 标签，才停止这个 `--rm` runner、删除其网络与唯一的 `$task_owner:runner` tag。不要prune，不删除无本任务标签的基础镜像。快照目录只在核对精确真实路径、owner记录且容器已不存在后删除；不能用通配符清理。凭据与原始诊断在复制出容器时保持目录0700、文件0600，不进入提交或PR。


### 隧道核心与 OIDC 集成分开验收

`tunnel` 使用真实本地密码登录与主线 opaque 会话，11项覆盖独立连接权限、
界面与材料、六种本地撤权/故障、容量及重连。其专属拓扑没有 Keycloak、provider、
realm/client，也不要求 Keycloak 镜像；本地身份仍经账号创建、首次改密和实时治理。
`tunnel-oidc` 的 6 项含双端冷启动、provider 故障撤权、独立业务身份、[标准 HTTPS 旅程](oidc.md#隧道下的标准-https-示例)
和[密钥轮换与退出](oidc.md#标准-https-的密钥维护和退出边界)。后者使用独占 Realm，记录远端拒绝耗时和剩余会话数。
角色、成员、账号、退出、到期、数据库六种撤权是隧道租约检查，与登录方式无关，只在 `tunnel`（本地会话）中跑一次；OIDC 会话侧的账号停用、退出与 provider 不可达由 `oidcauth` 的 Go 测试（`oidcfixture`）覆盖，不再每种模式冷启动一次 Keycloak。
两个 suite 在 CI 是独立必需 job、独立完整 discovery/receipt，不互为前置，任一失败仍阻止交付。
设备注册不隐式登录边缘人员；仅真实冷启动专项明确完成 RP 身份准备后再清缓存/施加载荷。

```bash
node scripts/prepare-browser-apt.mjs
node scripts/test-e2e.mjs --suite tunnel --artifact /absolute/release/manifest.json
node scripts/test-e2e.mjs --suite tunnel-oidc --artifact /absolute/release/manifest.json
```

PG 最小权限和整库恢复继续独立报告；已存在 `tunnel/v1` OIDC 预览按原身份清理/保留，
新默认 preview 是本地核心，显式 `preview-tunnel ... --suite tunnel-oidc` 才创建 OIDC 拓扑。
此拆分不声称修复历史 IdP/浏览器偶发失败，不延长撤权截止或移除业务断言。
