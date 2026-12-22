# 012 历史剩余交付集成记录（integration/starter-remaining-delivery）

本页保留早期集成分支的原始范围、候选、blocked与未执行记录，不是当前待办清单。
当前标准公网主线A–E已由[PR81收口](012-tunnel-product-delivery.md#当前交付收口2026-12-22)，
源码/PR及main CI、实际预览与保留边界见[最终证据](012-SOURCES.md#当前主线交付证据2026-12-22)。
P4共享入口和标准同入口SSO已后续交付；P6受限变体仍列后续，原blocked不改写为通过。

当时状态：**集成候选验证中，Draft PR；当时不合并、不部署、不改现有用户人验。**
本记录只覆盖把已验收且无开放阻断的 PR 代码整理为可审阅集成候选、普通集成修复、
真实用户验证和门禁；不重开历史 PR 验收，不新增第二套流程/报告体系。
实施 worktree：`/home/jiahua/.paseo/worktrees/11my3o3u/starter-remaining-deepseek`，
分支 `integration/starter-remaining-delivery`，从 `origin/main`
`c2f1f02b3d9d1d75788148fe01d9f1a66cdc1560` 创建。父工作区 `fearless-octopus`、其他
human allocation（33401/36929/42781/unknown4/P1）与当前人验
`http://127.0.0.1:18280`（`/tmp/tunnel-ux-7K7clEW2/candidate/`）保持原归属，不操作。

## 集成范围、实际 base 与 head

| 来源 | 精确 head | 本分支 merge commit | 说明 |
| --- | --- | --- | --- |
| main | `c2f1f02b3d9d1d75788148fe01d9f1a66cdc1560` | 基线 | 含已合 #59 文档规则，不覆盖 |
| #60（含 #53 4dd0a22e、#54 2b196d32、#57 00500f03、#58 4d192bea） | `72ec882171639496a3b5e7362935dea44f7882cf` | `3a505ced`（no-ff） | P1–P3 接入/安装/准入/维护/健康历史/体验修复 |
| #67（含 #64 36e3b185、#65 79a1dd11、#66 e6aacc4e，及 8a95b292 整合 #63 c3192114/#62 68174b20） | `3253578f00671e8349b02d1df1ad897af403b201` | `81ff87fc`（no-ff） | P5 标准 HTTPS 生命周期 + P6 后通道/隔离前置 + NSS 单次命名索引修复 |

集成实际 base 为 `c2f1f02b...`，两个 no-ff 合并提交记录来源依赖；不重写、不合并上游
Draft PR。最终候选 SHA、CI 与本地门禁结果见 PR 正文“验证”与本文进度。

**明确排除**：PR #61 `b6f16d578255ea0739cfe64cb81312790ac08f4c`（P4 共享网关）。
它有开放独立审阅阻断——跨浏览器会话隔离风险、父站点授权检查顺序、治理撤权重授验证
缺口（原 6 findings 仅关闭表单/首错/清单 3 项）；绿色 CI 不等于风险关闭。`git merge-base
--is-ancestor b6f16d57 72ec8821/3253578f/8a95b292` 均为否；候选不存在 P4 共享入口、
同源 context/jar/relay 或受限浏览器凭据中转/上游登录会话路径。P4/P5/P6/P7 完整交付
不因本候选通过而完成；2026 平台安全限制导致的前通道阻塞事实保持原样，不绕过、不改名重试。

## 集成冲突与去重

- `web/tests/helpers/identity.js`：两线均已包含同一 `memberState` 等待修复
  （#60 `d12973b0`/`c79d85af`，#67 复用为 `36e3b185`）；内容相同，合并保留一份，
  不削弱 HTTP 200/确认关闭/下一动作可用断言。
- `web/tests/provisioning.spec.js`：两线均有“reload 后先等初始账号路由挂载再第二
  次 hash 导航”的两行前置（#60 `4dd0a22e`，#67 `021694a6`/`bcce956a`）。保留 #60
  含有限导航观测包装的版本，其中仅有一份该前置；不重复等待，不改原 5 秒空列表、
  90 秒总预算、CRUD/权限断言、重试或写重放策略。
- `scripts/tunnel-attribution.test.mjs`：合并双方新增测试并去重 import。保留 #60
  有限页面/诊断/错误归属断言（含 persona/case/report/close 失败不覆盖首错），
  同时保留 #67 TOTP 步进、生命周期 cleanup 首错、网关代理有限事件归属测试；
  合并自动带入的重复 `fs/tmpdir/join` import 已删除。
- #67 NSS 修复保留：仅在同源已验签清单下，by-hash 404 触发同源官方命名路径一次
  回退，仍校验压缩/解压长度与 SHA-256；`scripts/verify-oidc-isolation.mjs`、
  `browser-apt-prepare-result.json` 与工作流保留。不回退到反复 404 旧实现。
- 其他自动合并文件逐项保持双方功能：`tunnel-environment.mjs` 同时保留本地演示入口
  与 P5/P6 标准 Realm/keycloak.v2/固定 client 校验；`identity.go` 同时保留本地演示
  职责分离 persona 与 provider 轮换；`ci.yaml` 保留双方专项步骤/产物。
- 普通集成修复：`local-verification.test.mjs` 中 #60 新增的三个 image 准备反馈用例
  仍硬编码旧 Keycloak digest `b12c...`，与 #67 将 `oidc` 镜像 pin 到 Keycloak 26.8.3
  `d4b6...` 冲突，导致 3 项失败；更新为当前固定 digest 后 20/20 通过，不放宽断言/
  超时/重试或生产行为。
- 普通集成修复：`verify-oidc-isolation.mjs` 与 `isolated-keycloak.mjs` 的测试材料
  plan 仅返回 `args`，缺 #60 `TunnelResources.container` 新增的受信 bindings recipe
  校验；补齐实际只读 bindings 清单并给隔离夹具记录由当前 clean/commit/测试二进制
  SHA 派生的诚实 Build 身份。两种隔离模式通过（synthetic：3 处直连拒绝、agentTLS、
  1 次 introspection、7 资源 retired；keycloak：6 处直连拒绝、Realm 26.8.3 discovery/
  JWKS/enabled/authorizationStarted/inactive/retired、10 资源 retired），无网络/挂载
  边界放宽。

未发现集成实质依赖 #61 的生产调用点；若后续出现，停下报告具体调用点，不悄然引入。

## 编号 AC 与当前覆盖台账

详细验收 oracle 见 [012-ACCEPTANCE](012-ACCEPTANCE.md)；以下只记录本集成候选的
可审阅覆盖状态，最终以固定 SHA 的门禁/证据为准。“候选实现”不等于最终通过。

| AC | 状态 | 归属/缺口 |
| --- | --- | --- |
| AC01–AC20（P1 接入/权限/事务/向导） | 候选实现，待固定 SHA 门禁 | #53/#54/#57/#60；步骤权限、请求幂等、草稿/未知恢复、指定准入、窄屏体验 |
| AC21、AC23–AC30、AC35（安装材料/诊断/本机配置） | 候选实现，待固定 SHA 门禁 | #54/#57/#60；制品同源校验、本机 diagnose、有限诊断/关联 ID |
| AC22、AC36（原生 systemd 安装/人工升级回退） | 部分/待原生目标证据 | 原 P2/P3 已交受控原生夹具与两构建回退路径；用户真实主机安装不在本任务，需专用 VM/runner 原生验收 |
| AC31–AC34、AC38–AC40（维护/健康/历史/升级） | 候选实现，待固定 SHA 门禁 | #58/#60；改目标/入口/撤销、有限历史/配额/失败告警视固定门禁 |
| AC37（整库恢复/信任隔离） | 候选实现，待独立 PG/delivery 门禁 | 追加迁移 0017–0021 消费者、grants、restore 清单 |
| AC41–AC50（P4 共享业务入口/WSS 页面隔离） | **blocked，未交付** | #61 排除；风险与实现均不在候选 |
| AC51、AC52、AC55、AC56（标准 HTTPS 独立 client/绑定/锁定/改密/TOTP 合成） | 部分/待固定 SHA OIDC 门禁 | #62/#63：独立 client、精确 issuer/sub、锁定/改密/TOTP 合成、错误/重放拒绝 |
| AC53、AC54、AC56（受限网络、无手机 OTP 真实终端来源） | **blocked/未完成** | #67 仅后通道装配与无浏览器负测；浏览器不可达 KC 的前通道受平台安全限制，未实现真实 Chromium 登录；OTP 来源未解决 |
| AC57–AC59（连接器授权/flow 生命周期/断路） | 候选子集，待固定 SHA | #67 后通道、固定 JWKS/introspection、inactive 拒绝、隔离负测 |
| AC60（统一退出/远端撤销语义） | 部分 | #63 本地/远端退出边界；无统一 RP 发起/反向退出全量证明 |
| AC61（同入口 SSO 一次认证） | **blocked/未完成** | 需 P4 共享入口与受限前通道；不把三次登录当完成 |
| AC62（KC 版本/主题/升级/轮换兼容矩阵） | 部分 | KC 26.8.3/keycloak.v2/client 轮换/签名键过渡与退役；主题/任意 action 未支持需明确拒绝 |
| AC63–AC68（受管预览稳定交付） | 部分/候选实现 | #60 retained lifecycle/Source-Build/精确 cleanup；公网域名/证书 route 未配置，不能以 localhost 冒充 |
| AC69–AC72（最终交付/门禁/完整旅程/独立 review） | 进行中/未完成 | 本任务固定候选门禁与 Draft PR 证据；完整旅程受 P4/受限 P6 阻断；独立源码 review 与合并另由 root 安排 |

## 权限矩阵（相对 main 的累积变化）

- 主线身份/AuthorizeAll/tenant-owner、DTO 严格字段、版本/事务审计不变；无新平台/租户
  越权路径，平台仍不隐式进入租户。P5/P6 不新增生产权限或入口开关。
- 追加动作键：`tunnel.agents.artifact`（read）、`tunnel.agents.verify`（write，另要求
  `applications.read`+`applications.probe`）、`agents.unapprove` 动作（`agents.verify`
  +`agents.read`+`sites.read`）、`tunnel.applications.diagnostics`（read）、
  `tunnel.applications.health.configure`（write）、`.health.check`（read）、
  `.health.history`（read）、`.health.schedule`（write，另要求 `.health.check`）。
  范围仍 own/tenant，每键并集后与动作依赖取交集；新键不自动授予旧角色，需显式分配。
- 既有 `agents.credential`、`applications.probe`、`applications.connect` 与各资源
  read/create/update/delete 仍独立授权，不因新增键自动获得。
- E2E fixture 新增 `preparer`/`registrar` 职责分离 persona（`scripts/e2e/tunnel` 与
  `identity.go`），仅测试专用，不是生产角色/默认 seed；P6 隔离测试限定任务 owner
  初始化，设备身份不作为人类身份。

## Schema / 迁移影响

- 相对 main 追加离线 checksummed 迁移：`0017_tunnel_onboarding.sql`、
  `0018_tunnel_agent_admission.sql`、`0019_tunnel_health.sql`、
  `0020_tunnel_health_runs.sql`、`0021_tunnel_agent_catalog.sql`；不改 0001–0016
  字节，无 AutoMigrate/启动建表/seed。P5/P6 无 schema 变更。
- 最小 runtime grants 追加于 `deploy/starter/tunnel-grants.sql`；restore/profile reset
  清旧批准/委托/非秘密信任，消费者清单沿既有 delivery/restore/evolution 门禁验证。

## 验证选择与命令（固定候选后集中执行）

本次为业务/auth/schema/运行时/资源隔离/测试断言混合影响，按根 `AGENTS.md` 与
`docs/starter/operations.md` 取更严格要求：完整本地验收 + 适用专项，不能以部分 CI
或旧源码证据代替最终 HEAD。

```sh
# 独占一次性 PostgreSQL（本任务目录 0700，DSN 仅进程内环境）
STARTER_TEST_POSTGRES_DSN=... bash scripts/verify.sh
(cd server && STARTER_TEST_POSTGRES_DSN=... go test -race -count=1 ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev)
STARTER_TEST_POSTGRES_DSN=... python3 scripts/verify-snapshot-mutant.py --out /absolute/new-task-report
node scripts/test-e2e.mjs --suite oidc --source FULL_FINAL_SHA
node scripts/test-e2e.mjs --suite oidc-embedded --artifact /absolute/same-source-release/manifest.json
node scripts/test-e2e.mjs --suite tunnel --artifact /absolute/same-source-release/manifest.json
node scripts/test-e2e.mjs --suite tunnel-oidc --artifact /absolute/same-source-release/manifest.json
node --test scripts/preview.test.mjs
# 隔离/后通道/NSS 专项
node scripts/verify-oidc-isolation.mjs
node scripts/verify-oidc-isolation.mjs --keycloak
node --test scripts/browser-apt.test.mjs scripts/tunnel-attribution.test.mjs
# 精确同源 release 与交付（按 production-delivery/testing 参数）
node scripts/preview.mjs build --source "$(git rev-parse HEAD)" --out .../shared-release
node scripts/verify-artifact.mjs --restore-modes --source "$(git rev-parse HEAD)" .../manifest.json
python3 scripts/verify-delivery.py  # 或 STARTER_DELIVERY_CI=1 专用 PG 容器
```

验证只使用本任务新 owned state/scratch/端口/容器网络与一次性 PG；不重启或清理受保护
预览，不全局 prune，不删除共享缓存/历史私有证据。浏览器/夹具串行避免网络竞态，
清理按精确 ID/labels/PID 核验。

## 进度记录

- 2026-12-17：核对 #60/#63/#67 精确远端 head 与 #61 排除；no-ff 合入 #60、#67，
  解决两处测试冲突并保留双方有限归属/NSS 修复；Go Tunnel/OIDC/provider 定向测试、
  前端 `test:state` 141 项与 `lint:starter` 通过；`node --test
  scripts/tunnel-attribution.test.mjs` 53/53 通过；`ci-lanes`/`ci-suite-evidence`/
  `preview` 134 项、`local-verification` 修正 digest 后 20/20、module-install 与
  release licenses 通过；前端生产 build 通过。Draft 集成 PR #68 已创建。
  本任务 owned state/browser-apt 准备成功（直接 by-hash，均 200/验签通过）；
  隔离夹具补齐 bindings/Build identity 后 `scripts/verify-oidc-isolation.mjs` 两种
  模式 passed，`browser-apt.test.mjs` 25/25。开发期 `provisioning,members` 真实浏览器
  套件通过且 cleanup success（属中间 SHA，最终候选须重跑）；真实 `tunnel` 接入旅程
  用例（本地登录→新建/草稿/材料→Agent 上线/指定验证→目标访问→健康/维护）通过且
  cleanup success；`tunnel-oidc` 标准 HTTPS 独立 client 与生命周期（client 换密/签名键
  轮换/退出边界）两用例通过且 cleanup success；独占 PG 下完整 Go `-race` 后端/命令测试
  通过（exit 0，含 `./internal/starter/...`、`cmd/starterctl|starterd|starterdev`）。
- 文档补齐：`docs/starter/tunnel.md` 增加首期已交付范围的责任分工、兼容/未支持矩阵、
  升级/回退/备份恢复步骤与人工验收最少步骤；`production-delivery.md` 补充追加迁移/
  grants/恢复信任隔离入口。P4/P5 完整/P6/P7 未完成边界明确保留，不以文档补齐替代门禁。
  后续固定候选门禁与真实旅程结果追加于 PR/本记录。
