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

当前实际保留的两个 owned 人工预览（2026-12-19 运维交付快照，均按固定 168h 创建、不自动续期：
HTTP 本地预览 18290 的保守最早到期为 `2026-12-24T21:45:30Z`；公网 OIDC 预览的保守最早到期为
`2026-12-24T21:47:35Z`，逐组 CA/leaf 同窗口且链/SAN 已核验）分别绑定 PR #70 已合并的候选源
`faa6b45f523b0077b9c348e505e2531ba8b0369e`（其与 main merge commit `feebbe14...` 的 tree 相同，
运行环境 Source/Build 身份仍如实报告候选 `faa`/sourceHash/build，不把 merge commit 当作构建源或重跑 CI）。
本次文档更新只读核对 owner descriptor/config/lifecycle seal：两个预览仍为 `state=ready`、候选
`faa`/Build `f55ea997-2caf-4af9-95a3-16c3f2415e5e`，上述两个 `certificateNotAfter` 时间、CA/数据/
route/connector/host 进程均未更改；7 天是固定有效期而非自动续期，未为文档更新执行浏览器或网络 smoke。
公网预览已经真实公网 DNS/TLS 三 RP/KC 旅程验收，HTTP 预览已真实本地核心旅程验收；这些证据不把旧入口
当作健康回退，也不替代新的完整发布/生产部署验收。私有的 owner、停止/同新目标重启脚本、合成账号/OTP
与本地回执留在任务私有目录，不进入 tracked 或 PR；不得在文档/日志中公开。

旧入口的专用 connector/adapter 已先退役；被替代旧 allocation 的 DB/卷、CA/材料、日志和原始 receipt 均保留。
历史官方 `preview-tunnel.mjs stop` 失败事实继续作为历史保留：old 18290 缺少原注册凭证 provenance；
old af37 的 owner worktree 与 allocation source 的 browser helper pin 不一致；未发布 e4 临时 allocation 的
过期 fixture IdP operator TLS 校验失败并留下 failed normal stop seal。这些记录没有被删除或重写，
新的 `retire-stop` 也不是 normal-stop/TLS/realm 修复，不声称 logical restore。

**当前处置（只读/退役证据，不改变上述历史）**：
- old af37：instance `6228ae1b-e611-4678-bc70-ba1345a67958` / allocation
  `6a3f0e6c-0db5-428b-a467-a886b08c9f34`，已由 clean driver `d3dc2489...` 的官方 `retire-stop`
  一次完成 retired-stopped（operation `d341942c-ab9b-4642-bc27-4fd40a7d4d4a`）；15 个精确容器全部停止
  （14 个 exit0 + idp exit143，无 OOM），7 个网络、slot `31604`、DB/data/material/credential/audit/seal
  保留；既有 preflight 只追加 commands 审计（原 register/start 条目保留），lifecycle/materials/
  runtimeSources/config 原 SHA 未变；`realmProof=not-observed`、`postStopLogicalRestoreVerified=false`。
- e4 temporary：instance `05a5a0c7-f35f-4c3e-8c3c-06728ad9071d` / allocation
  `a68e24d5-673f-4273-9f9c-18360a72f028`，同一官方 `retire-stop` 一次完成 retired-stopped（operation
  `5217460e-f48d-4e27-8162-8b4842db3053`）；15 个容器全部停止（14 个 exit0 + idp exit143，无 OOM），
  7 个网络、slot `31605`、DB/data/material/credential/audit/seal 保留；原 failed `lifecycle.stop`
  （`19742bb3-364e-4c2c-9466-a929ea68cb40`、lifecycle SHA `0cb1f109...`）逐字节保留，未伪造 normal-stop
  完成；commands 仅 append-only 追加，原材料/配置 SHA 未变；`realmProof=not-observed`、
  `postStopLogicalRestoreVerified=false`。
- old 18290：instance `d365337a-003a-4c83-97ef-613ef50f5592` / allocation
  `f2014992-4f67-4a32-b32f-2d45efe684b1` 仍因缺少 original registration provenance 明确排除，未调用
  stop/retire 尝试，也不追认当前 credential；其旧容器与数据保留。它不等于当前 HTTP 18290 replacement
  （faa7d 新 root / instance `e0b4fee5-239b-48dd-8424-59eda1dd0514`，见上节）。
- 新建 retire 测试专用 allocation（14 容器/7 网络/slot `34101`）是明确有意 retained，不冒 cleanup0；
  所有 protected preview、private OIDC 与共享服务均不清理。遇到官方 guard 拒绝时仍只能记录确切边界并
  保留数据/证据，不得用手改 labels、关闭 TLS、强停或 destroy/rm 绕过。

**候选与 main 状态区分**：main 仍为 PR #70 merge `feebbe14c96404ed66fa755617995ad24428be50`，
当前两个 owned 预览仍绑定候选 `faa`/Build `f55ea997...`。AC60 PR #72 head `a806fb8f...` 为 Draft/open：
其原候选本地验证与 CI run `50541985252` 已完成且 root review 接受，但尚未合并，只覆盖标准 HTTPS 与
next-request introspection 边界，不扩大 P4/restricted P6/AC61/backchannel/≤10s。retire PR #73 head
`d3dc2489...` 为 Draft/open：本地 full 与 CI run `50559681449` 通过并已 review 接受，但尚未合并；候选
`retire-stop` 是独立窄维护动作（私有 journal 权威、历史 provenance/helper 校验、非强制停止与显式同
operation resume、终态保留 data/material/网络/slot/build，不支持 logical restore），不改变 normal
stop/TLS/realm，未发布到 main、未更新主人验。不得把候选通过写成 main 已发布或已更新当前预览；候选
`retire-stop` 未合入前不得假定 main 入口提供该命令。

`status|routes|stop|recover|smoke|destroy --instance <id> --allocation <id>` 复用同一 manager；
`refresh` 还需 `--source <commit> --artifact <manifest>`，只兼容替换五个 execution 组件。
停止保留数据/凭据/CA/端口，恢复不 seed/轮换；pending refresh 只能显式
`recover --instance <id> --allocation <id> --operation <operation-id>` 核对原 journal 回旧。
不兼容 ledger/grants 需另行三库 offline plan，fixture/安全输入变化需新 allocation。
URL 配置、进程/静态身份与显式本地 login/context smoke 分开，均不代表 Agent 已准入或
业务健康；OIDC smoke 沿原显式 browser suite，不降为本地登录。未批准公网 route 固定
`not-configured`，不自动改 DNS/hosts/信任；演示凭据仅从返回的私有 config 路径显式读取。
