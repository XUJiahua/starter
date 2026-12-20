# 操作手册

工具链 Go1.27.2+、Node24、corepack/pnpm10.34.8、Python3、Playwright Chromium。
从根 README 的全新临时 SQLite 流程开始；生产是嵌入UI的starterd，见 [生产交付](production-delivery.md)。

## 当前 schema 与明确授权

仅对本任务/本应用专用空库安装，operator凭据与HTTP app凭据分离：

```bash
(cd server && go build -o /tmp/starterctl ./cmd/starterctl)
# 显式设置 STARTER_DATABASE_DSN 指向专用空库；开发验证不提供生产连接。
/tmp/starterctl install -driver pgsql
/tmp/starterctl check -driver pgsql
```

已有当前库后续用 migrate 追加，历史SQL/checksum不能改；启动只检查、不建表或seed。
不支持旧产品schema接管、双lineage互通或授权回填，不自动drop。历史文件仅保留字节证明；一次性旧fixture明确重建。
完整备份恢复到独立目标验证后才审阅切换，无自动down迁移。详见 [schema](schema-lineage.md)。

1. `starterctl init` only initializes the first platform administrator in an empty identity store; temporary passwords expire in 24 hours and require first-login rotation.
2. Create local accounts and tenants online. OIDC personnel belong to the IdP; exact issuer/sub JIT creates bare accounts, never email/username association.
3. Platform governance and tenant ownership/custom roles are separate. Full old/new changed-role matrices must fit the actor's own ranges; own assignments cannot change.
4. A paused member retains paused assignments; enabling rechecks and restores them. Removal deletes assignments. No Manager/profile/generation or membership scope ceiling.
5. Provider records are online only. Introspection is required per protected request when available; otherwise verified ID token, short session and refresh. All SDK traffic uses the protected HTTP client.

Migration 0012 replaces old identity tables only when all existing application data is empty; otherwise it refuses. Rebuild old disposable development databases. Historical migration bytes remain unchanged. Business imports still require explicit tenant/owner and hash proofs.

## 可选边缘隧道的启用与使用

隧道默认关闭。部署人员先在受信 clean 源码 checkout 只读核对整包发布清单：
`node scripts/verify-artifact.mjs --source "$(git rev-parse HEAD)" /absolute/release/manifest.json`
（不带 `--restore-modes`/`--repo`），再对已验证 release 执行
`/absolute/release/starterctl advanced-check -manifest /absolute/release/tunnel.json`
（校验 `starter-advanced/v1` 声明清单，不是 release manifest）和
`/absolute/release/starteredge version`（对照 manifest/descriptor 的版本）；上述校验
不连接 DB/网络，源码 checkout 预检不是独立 release 的运行前置。随后在停机窗口用
operator 执行离线迁移、基础 runtime grants 和独立 `tunnel-grants.sql`，再配置
`STARTER_TUNNEL_CONFIG`、公网域名及 TLS。新启用/停用控制台身份 profile 前，须按
[隧道手册](tunnel.md)执行停机确认和显式会话重置；恢复备份另走独立信任隔离流程。
普通应用启动和 HTTP 请求不代做迁移、授权或清理。

租户授权人员按动作分配站点/设备/应用管理、设备凭据、应用探测和连接权限。
维护人员在“边缘隧道”创建站点、设备及应用，运维在对应内网使用一次性注册材料
注册并运行 `starteredge`；普通用户选择空间、进入获授权站点，点击“打开应用”。
站点当前只允许一个未删除 Agent，应用可有多个；设备在线后仍须单独探测目标。
完整步骤、配置示例、轮换/撤销和登录兼容边界见[使用与运维](tunnel.md)。

目标可以是已有 HTTP/HTTPS 服务，不需另装 Starter；核心不要求 Keycloak。
公网入口用 HTTPS，私网目标可用 HTTP；目标应用自己的登录与业务权限仍独立检查。

## 验证时机

默认执行节奏见根 `AGENTS.md` 的 Default execution workflow：开发期间运行受影响检查与已知失败复现，
需要预览的任务尽早展示可用结果并继续已授权工作；候选代码收敛并固定干净 SHA 后，按下列矩阵选择最终本地验收。
源码变化先回到开发阶段，集中修复后重启候选验证；失败先诊断并通过最小复现，不为每个中间提交重复全量门禁。

| 改动影响 | 最终本地验收 |
| --- | --- |
| 纯文档 | diff、链接与一致性检查；明确报告运行时测试未执行。 |
| 有限 CI 事件/命令接线与说明政策变更 | 受影响 Node 回归、可用的现有语法/接线检查，以及 diff/链接/一致性检查；仅适用于不改变验证执行与安全行为的修改。 |
| 业务/auth/schema/运行时/构建身份/资源隔离清理/case或receipt安全断言/runner执行行为变化 | 完整 `bash scripts/verify.sh` 及适用 PostgreSQL、OIDC、生成、delivery/evolution 等专项；工具脚本不一概豁免。 |
| 混合或不确定影响 | 混合取更严要求，不确定默认完整本地验收。 |

在现有任务/PR 记录选择理由、实际命令/退出码与未覆盖项，不另建流程报告。
矩阵只决定本地验收，不选择 CI lane：所有 PR 仍须精确最终 HEAD 的全部适用完整 CI jobs/starter-gate
与 merge 前独立源码 review。完整 verify 入口、用例/安全断言与 CI 执行保持原样。

## 累计验证

矩阵要求完整本地验收时执行本节及适用专项；有限接线变更使用已有受影响入口，例如：

```bash
node --test scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs scripts/local-verification.test.mjs
git diff --check
# actionlint 已安装时使用；没有现成工具时报告未运行，不为校验另装工具链。
```

完整本地验收入口：

```bash
(cd web && corepack pnpm install --frozen-lockfile)
# Use the installed Chromium; do not install/download it during tool detection.
bash scripts/verify.sh
```

该脚本含backend全Go vet/race/build、state/lint/Vue build、Starter/应用/角色/五模块/退役API/开户浏览器、
当前生成精确重放、固定28+独立14角色断言+query12、有效receipt owner/漏read/漏role变异体。
报告必须在仓库外，生成验收要求clean tracked源码；候选代码不是恶意代码沙箱。

PostgreSQL专用一次性集群中，账号需CREATE SCHEMA，各例创建/删除独立schema；
`cmd/starterd`的实际最小权限对照还需CREATE ROLE/CREATE DATABASE，
因此完整backend验收的DSN使用该一次性集群的测试管理员，不能使用生产runtime或普通Dataset owner账号。
测试内部单独创建受限runtime角色，并验证超额权限被拒绝：

```bash
(cd server && go test -race -count=1 ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev)
python3 scripts/verify-snapshot-mutant.py --out /absolute/new-external-report-directory
```

执行前显式设置STARTER_TEST_POSTGRES_DSN；PG双连接barrier无sleep，验证单快照与split-key mutant，
以及last-admin竞争。未设DSN不能用SQLite结果宣称PG通过。SQLite真入口还验证每连接FK、连接回收/事务孤儿拒绝。

浏览器使用同一 Environment/Process 生命周期；先按根 README 预置专属持久 state
和专属构建目录，再从干净 linked worktree 执行；本地磁盘使用[显式 disk 模式](preview.md)
（8GiB软件预算、至少5GiB空闲、独立0700 state/scratch，无需挂载），默认CI模式不变：

```bash
node scripts/preview-setup.mjs --json
node scripts/test-e2e.mjs --suite app,frontend-integration,roles --source "$(git rev-parse HEAD)"
node scripts/test-e2e.mjs --suite oidc --source "$(git rev-parse HEAD)"
```

缺镜像先用 `node scripts/preview-setup.mjs --suite oidc --json` 检查；只有明确准备时添加
`--prepare-images`，仅拉所选suite依赖、每镜像一次且最多120秒，不改tag/proxy/trust。
缺镜像与Docker权限/连接错误分别失败；准备原始日志留在私有state。十一个普通dev suite不需要容器镜像。
工具探测禁止下载/安装，缺本地工具需先显式准备；已缓存项目Go仍可用。Corepack冷缓存失败时可能留下空的cache/temp元目录，不等于包安装，也不宣称完全零写入。
本地verify先复用setup、格式检查和现有preview/module-install，再前端state/lint及浏览器启动检查，
之后才backend race、build和全suite。已知失败可用既有 `--case` 最小复现，selection会记录未覆盖；不能代替最终全suite。

默认 app-only，完整门禁仍使用 `bash scripts/verify.sh`。每个 live case 独立 Dataset、
persona 与进程，fixture 入口只在私有 snapshot 编译，监听端口/身份来自 descriptor；
不自行启动另一套 Vite/Go supervisor、不复用未知服务、不传外部 issuer。
`frontend-integration` 是 mock/fault UI 证据；真实开发 OIDC 和 production embedded 严格 TLS
分别报告。严格 TLS、下游模块与 artifact 命令见[测试说明](testing.md)。

README全新副本用verify-readme.py；当前下游用verify-fresh-application.py与verify-fresh-runtime.py；
真实嵌入最小PG/整库备份恢复用verify-delivery.py；当前两应用业务/permission/追加schema迭代用verify-evolution.py。
具体一次性资源/参数见脚本 --help 与维护文档。dependencies门禁保留完整扫描，不用skip/阈值放宽换绿。

最终同一HEAD完整CI/starter-gate必须通过全部jobs，仍需独立源码review；不自动合并或部署。

默认Dataset最低PG16与Keycloak/可信浏览器使用明确官方镜像digest；既有旧PG17 preview证据不重标为最低PG16。新schema升版/恢复使用单独Dataset，不借race集群代替整库恢复。

### 有限 tunnel preview 维护

`node scripts/preview-tunnel.mjs up --source <commit> --artifact <manifest>` 默认本地核心；
显式 `--suite tunnel-oidc` 沿原 OIDC fixture，不接受其它认证模式。新生命周期仅用于由本版
入口建立并记录原材料来源的 allocation；旧人验环境不会自动补 seal 或接管。
创建时另可显式传入 `--certificate-validity-hours <integer>`：缺省仍为 **12h**；人工长期保留预览使用
显式值 `168`（7天）。仅接受严格十进制整数 **1..168**，非法值、超上限或未知选项在 allocation 前拒绝。
该值用于本次新 allocation 的所有 CA 与 leaf（leaf 与 CA 同一有效窗口且不得超过 CA），并记录在受管
descriptor、私有 operator config、lifecycle seal 以及 `routes`/`status` 的 `certificateValidityHours`/
`certificateNotAfter` 供 owner 核对到期时间。该选项只在创建前选择一次；recover/refresh/status/stop/destroy
不接受该选项，也不修改既有 CA、材料、期限或 seal；无该字段的历史 allocation 仍按兼容的 12h 解释且不重写旧记录。
**7天是固定证书有效期，不是自动续期**：到期后不会隐式换 CA/材料；需另行明确审阅续留/新 allocation 决策。
平台→身份提供方的标准 HTTPS OIDC 连接如需“统一退出”（RP-Initiated Logout），除连接测试/save
取得 discovery `end_session_endpoint` 外，operator 还必须在 IdP client 显式登记固定 post logout
redirect URI `<STARTER_PUBLIC_BASE_URL>/api/starter/auth/logout/callback`（Keycloak 属性
`post.logout.redirect.uris`，逐端精确 origin，无通配/跨端）；Starter 不调用 IdP 管理 API 自动登记。
旧 provider 缺该端点时统一退出明确 unsupported、保留本地退出；需要 `id_token_hint` 的 provider 不在当前
支持承诺内，不存 ID token 绕过。统一退出只清当前 RP 本地会话并导航 IdP 原生页面，不提供
front/backchannel 同步撤销，其他 RP 剩余有效期取决于逐请求 introspection/本地到期。迁移
`0022_oidc_logout_states.sql` 及其 runtime-grants/reset/restore/catalog 消费者须随版本成组升级；
控制面 tunnel 的 `0023_tunnel_logout_pending.sql` 一次性 gateway/RP pending 上下文及其
tunnel-grants/schema/verify-delivery/restore/offline-reset 消费者也须同批升级（不改变历史
0001–0022）；恢复/重置后旧 pending/consumed logout state 与旧 gateway pending 均不得复活。

`status|routes|stop|recover|smoke|destroy --instance <id> --allocation <id>` 复用同一 manager；
`refresh` 还需 `--source <commit> --artifact <manifest>`，只兼容替换五个 execution 组件。
停止保留数据/凭据/CA/端口，恢复不 seed/轮换；pending refresh 只能显式
`recover --instance <id> --allocation <id> --operation <operation-id>` 核对原 journal 回旧。
不兼容 ledger/grants 需另行三库 offline plan，fixture/安全输入变化需新 allocation。
URL 配置、进程/静态身份与显式本地 login/context smoke 分开，均不代表 Agent 已准入或
业务健康；OIDC smoke 沿原显式 browser suite，不降为本地登录。未批准公网 route 固定
`not-configured`，不自动改 DNS/hosts/信任；演示凭据仅从返回的私有 config 路径显式读取。

`retire-stop --instance <id> --allocation <id> [--operation <id>]` 是独立的窄退役动作，不改变
普通 `stop|recover|refresh|destroy` 合同，也不替代 destroy/GC。它只接受本版建立、owner/全 ID/
recipe/labels/mount/原目录与原始材料/注册 provenance 仍可核对的 exact owned 运行 topology；旧环境
缺少原始注册或 helper 原件/recipe 时 fail closed，不补造恢复证明，不修改原 worktree 或证书/材料。
退役动作不要求 live IdP/TLS：`realmProof` 固定 `not-observed`，不会写 realm 退场证明；初始 preflight
保存真实数据库 cluster/OID/ledger/grants、容器/挂载/目录/文件 SHA 与原始凭据证明，完成后只声明
exact 容器已观察停止以及网络/挂载/数据/材料/凭据/目录保留，明确不声称行级逻辑恢复。
停止使用 Docker `stop --time -1`（负超时=不强制终结）并对本地 CLI 等待设有限边界；不会 fallback 到
容器 kill/`docker kill`/正超时，取消只结束等待并记录 `retirement-pending`，CLI 非成功返回且必须用同一
`--operation` 显式 resume。私有 `private/tunnel/retirement.json` 是原子写入的唯一权威事实；descriptor
中的 retirement 只是有限投影，投影未写/停顿也由原 instance/registry lock 下的 journal 检查拒绝普通
mutator、slot 复用与 build GC。部分停止/重复 resume 对账已停止项且不重查已停 PG 的 SQL/PID；完成 receipt
或 journal 写入失败不会被当成成功。旧 `oldaf37` 类 role-specific helper 仅接受原 source manifest/
原 material receipt/原 preflight/staged recipe 的严格 path/owner/bytes/mode 绑定（原始 source mode 或
公开 staged 0644），任何缺失/漂移/挂载替换均拒绝。退役后 allocation 仍占用原 slot 并保留数据；正常接口
的后续恢复不支持，新 allocation 不得复用旧 slot 或收养旧数据。`status|routes` 对存在 journal 的
allocation 只读投影 journal 的顶层 state/status/readiness/nextAction/operation（不写 descriptor、不
伪造 readiness/smoke 证明）：未完成时给出可直接执行的同 instance/allocation/operation 显式 resume
命令，完成时给出 retained `retired-stopped` 状态，不回退到旧 `ready`/smoke 建议。
