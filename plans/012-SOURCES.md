# 012 源码核对、历史证据与本轮检查

所属：[主计划](012-tunnel-product-delivery.md)、[验收矩阵](012-ACCEPTANCE.md)。

## 当前主线交付证据（2026-12-22）

| 对象 | 固定身份与已核结果 |
| --- | --- |
| 功能交付 | [PR81](https://github.com/XUJiahua/starter/pull/81)，验收源 `f65cf327bd5e8299eb39a9bbf6ce545b99648640`；main `64964e9ac16658f3a5045eace0f251691f3a6f37`，tree均为 `5835cadbe6608414ddddcbcbe03baf277f670b61` |
| 最终PR CI | [50861371980](https://github.com/XUJiahua/starter/actions/runs/50861371980)，pull_request/attempt1/full，30 success、docs skipped、starter-gate success；实际发布浏览器11+1+12+3共27例，native initial+upgrade共2例，均passed/cleanup success |
| 合并后main CI | [50875436069](https://github.com/XUJiahua/starter/actions/runs/50875436069)，push/attempt1，HEAD64964e9a，completed/success，30 success、docs skipped、starter-gate `157065745233` success；不把PR制品冒称main构建 |
| 普通发布制品/预览 | PR CI artifact `17463394632`，build `ef896d93-a413-4802-8c9a-19d213c97589`；sourceHash `20554e86103899a0630237d464d777396148b19a993359f35f272bfaf288334a`；starterd artifactSHA `741755fcf08e7947787c91428430a205947dbce26b451c75938fe48bf85623a0`；verify-artifact通过，预览如实保持f65源 |
| 本地最终验收 | `/tmp/hed-1222/report/local-full-summary.json`：同源clean f65、sourceHash同上、verify.sh exit0/17阶段、60/60开发浏览器及cleanup success；三生成形状各28/28、roles14/14、query12/12，回放manual edits0，owner/read-dependency/role变异均拒绝 |
| 独立PG证据 | `/tmp/hec-1222/report/snapshot-mutant/report.json`：同源f65，真实双PG连接/barrier，baseline passed与splitSnapshotMutantRejected；最终backend亦使用新owned PG16.16；不是用SQLite结果代替PG |
| 实际体验与运维 | 私有 `/tmp/starter-current-delivery-20261221/budget/`：operator-completion、mainline-experience-closeout、explicit-cancel-same-operation-completion、maintenance-resume、persistent-control-final-read、next-use-native-reauth-completion及独立体验审阅；具体能力/证据边界见验收页首 |
| 原生升级/回退 | PR CI artifact `17464507350`，initial/platform/upgrade与三项cleanup evidence成功；五份native收据SHA及三项cleanup SHA逐项匹配；升级、回退、淘汰旧槽及再准备/取消后访问/安全/凭据保持 |
| 保留边界 | 上传的发布结构化archive缺discovery/raw inventory，不能在本机完整重放requireSuiteEvidence；CI内原consumer已成功。previous native manifest内容未上传，仅保留有限hash绑定收据，不补造缺失内容 |

主旅程先证明裸JIT，再显式授本地四个read/connect权限；实际A写/B403、隔离、WS/SSE、
附件SHA、刷新/深链与三宽度通过。操作员两次公网只读超时经UI刷新恢复，无注册/写入重放，
不能称无中断。取消页CSP拒绝原observer fetch，保留其失败；同一已取消上下文正常页面GET401
和其他页仍可用完成补证，没有重复取消。手工control+PG重启只证明记录的数据/凭据保留，
不充作完整逻辑恢复；后续SSO再使用无需新密码。Spec/Standards与实际体验审阅分开完成。

原始module-install固定摘要失败、Go默认600秒整包超时和hec本地59/60结果保留。
hec失败trace为模块加载`ERR_NETWORK_CHANGED`，与并行Agent停机时间重合；原用例在安静
诊断中通过，hed完整恢复未并行执行手工生命周期操作且60/60通过，不据此唯一归因或称flake。
本轮闲置HTTP runtime清理30容器/16空网络；临时验证PG/volume/秘密环境文件删除，
数据与失败证据保留；示例内存事项行不称持久保留。此前历史retained资源按各自记录保留，
不冒cleanup0。当前七服务owner/停止恢复/私有账号路径见操作手册。

下文是2026-12-13原计划阶段的**只读调查快照**，当时未运行的事实不因上述交付而改写，
也不代表当前功能仍未实现。参考项目安装/运行/清理指令未因本次文档收口而执行。

## 1. 实际来源与漂移

| 对象 | 核验身份/状态 | 用途 |
| --- | --- | --- |
| 本次main | `git fetch origin`后 `3b15e314eba9d75af9fdebb5ff7dd490906cfe68`；新worktree clean起步 | 计划事实基线；branch `docs/tunnel-product-delivery-plan`、workspace `wks_95179c701c29112c` |
| 原spike基线 | `12549e95c75d84a3ce117a2c1dd0d67e9f7b8c10` | 不能继续称当前main；`git diff --name-only 12549e95..3b15e314`实际仅交接/归档/索引文档，未出现产品source/build改动 |
| 参考项目 | `/home/jiahua/.paseo/worktrees/1a5fqrrx/hardy-turkey`，HEAD `405d6e542a67555f04196eacc0b1cab51480a813`，`git status --short`空 | 模块 `github.com/XUJiahua/tunnel-mvp`，只读产品能力/实现参考，未重跑其验收 |
| 原实验/人工预览 | `/home/jiahua/.paseo/worktrees/11my3o3u/keycloak-restricted-feasibility`；交付HEAD `e3b2f3c393e23ae5c9ab30e1bcad133ef1ec2e26` | 只读报告/原公共evidence，禁止操作其preview及私有credential |
| 父工作区 | 用户指出fearless-octopus有未提交修改 | 本轮不访问/不修改它的文件、不切branch、不清理 |

新main读过的规则与维护文档：根AGENTS/AGENT、[README](../docs/starter/README.md)、[architecture](../docs/starter/architecture.md)、[operations](../docs/starter/operations.md)、[oidc](../docs/starter/oidc.md)、[tunnel](../docs/starter/tunnel.md)、[testing](../docs/starter/testing.md)、[preview](../docs/starter/preview.md)、[production-delivery](../docs/starter/production-delivery.md)、[plans索引](README.md)。Go工具链以operations当前1.27.2+为实施核对点，根AGENTS仍有较低最低版本文案，不拿旧数字绕过当前构建要求。

GitHub完整body使用`gh issue view NUMBER --repo XUJiahua/starter --json number,title,body,url,updatedAt`读取，未评论/编辑：

| 需求 | updatedAt（UTC） | body UTF-8 SHA256 |
| --- | --- | --- |
| [#49 共享域名/多标签](https://github.com/XUJiahua/starter/issues/49) | 2026-12-12T15:10:10Z | `fcab4a371ac702d80cb37b7f74513ebacbe1f90d1e17ddb4a67d3ea6533e2ecf` |
| [#50 统一Realm/独立client](https://github.com/XUJiahua/starter/issues/50) | 2026-12-12T15:28:46Z | `70f0d29e819aa72d521b4b2911cb86f953a3b8128ae37cddd9ab4b0c8a8df8d2` |
| [#51 受限内网HTTP交互代理](https://github.com/XUJiahua/starter/issues/51) | 2026-12-12T16:05:24Z | `1d57e7648f8c14f696be510c28fac0880920ee91f14b9fd8c3d47f94ea47959f` |

本轮用户最新范围优先于issue里仍写的Nightingale：使用完整Go精简示例，不要求再固定/构建/改造夜莺。#50 E的内网DNS/TLS透传选项不满足#51；不列为当前受限场景交付。#49/#50/#51没有覆盖接入/安装/日常运维全部要求，故由012统一产品旅程和依赖收口。

## 2. Starter已实际读取的源码接缝与允许改动

以下文件均在main上述SHA；计划中的未来改动只应落在对应范围及其直接测试/文档。新增目录/文件标“拟”，不是现有能力。无依据扩大到全局授权/旧上游框架。

| ID | 实际读取文件/函数 | 当前事实与未来改动边界 |
| --- | --- | --- |
| S1 | [service.go](../server/internal/starter/tunnel/service.go)：permission/scopedResource、CreateAgent、CreateApplication、mutate、UpdateSite/Agent/Application | `AuthorizeAll`/Decision/父scope/version/审计已有；Create/UpdateApplication显式查public_hostname冲突。可增加tx内setup组合/路由与显示变更分类，不能绕过原service或拆事务丢审计 |
| S2 | [models.go](../server/internal/starter/tunnel/models.go)、[schema.go](../server/internal/starter/tunnel/schema.go)、[0014](../server/internal/starter/migrate/sql/0014_tunnel.sql)、[0015](../server/internal/starter/migrate/sql/0015_tunnel_opaque_sessions.sql)、[0016](../server/internal/starter/migrate/sql/0016_tunnel_oidc_profile.sql) | active-agent/site与public_hostname live唯一，application含host/target同一行；context/entry未分离。只追加新SQL与schema检查、独立grants，不改旧文件字节；`schema_test.go`有拒绝第二host/缺索引的原oracle |
| S3 | [lifecycle.go](../server/internal/starter/tunnel/lifecycle.go)、[lease.go](../server/internal/starter/tunnel/lease.go)、[admission.go](../server/internal/starter/tunnel/admission.go)、[module.go](../server/internal/starter/tunnel/module.go) connect/gateway/watch/changed | Connections进程内deviceID+generation+sequence、容量2、重复拒绝；8秒lease/2秒renew/2秒授权预算；global16/pending16/2秒admission。拟pending/verify/config revision与context必须接这些真实路径，不旁路另建HTTP代理 |
| S4 | [gateway_store.go](../server/internal/starter/tunnel/gateway_store.go) Launch/EntryReference/ConsumeEntry/GatewayReference/AuthorizeGateway；[runtime/tunnel_auth.go](../server/internal/starter/runtime/tunnel_auth.go) Capture/Verify | local/oidc摘要引用走相同canonical服务并比对absolute expiry；票据/会话绑定application/host/version。扩entry/page绑定与撤销，而非导入PoC g会话/JSON allowlist |
| S5 | [proxy.go](../server/internal/starter/tunnel/proxy.go) newApplicationProxy/reservedCookie；[target.go](../server/internal/starter/tunnel/target.go) | 默认过滤Authorization/x-token/身份提示与转发头，TLS SNI/Host与批准目标区分、Secure目标Cookie。拟profile私有jar/有限目标凭据与helper，保持普通独立网站默认；不全局放通 |
| S6 | [http.go](../server/internal/starter/tunnel/http.go)、module.probe/agentStatus、[diagnostics.go](../server/internal/starter/tunnel/diagnostics.go)、[proxy_diagnostics.go](../server/internal/starter/tunnel/proxy_diagnostics.go)、transportevent | 原probe 2秒、HEAD /、online/reachable/code/requestId；已有有限授权/代理诊断与关联，不是没有诊断。缺health配置/历史/离线本机命令及关联详情产品；只能沿有限码/授权能力扩展，raw异常不出公网 |
| S7 | [permissions.go](../server/internal/starter/tunnel/permissions.go)、[runtime/starter_oidc.go](../server/internal/starter/runtime/starter_oidc.go)、runtime.go、主线identity/oidcauth/oidcclient/oidchttp/providers/identityadmin/identityhttp | sites/agents/applications CRUD+独立credential/probe/connect，canonical opaque/OIDC及provider vault/SSRF可复用；新增Catalog keys显式治理，不能改全局guard语义。OIDC模块只为已明确的可信transport/profile生命周期接缝改，成熟协议库保留 |
| S8 | [edge/agent.go](../server/internal/starter/tunnel/edge/agent.go) Config/LoadConfig/Register/RegisterObserved/RunObserved；[edge/policy.go](../server/internal/starter/tunnel/edge/policy.go)；[starteredge/main.go](../server/cmd/starteredge/main.go) | 独立Agent只有version/register/run，注册一次请求、不覆盖旧凭据，有阶段观察但main调用Register；Policy支持remote交集原语，Config.validate始终NewPolicy(rules,nil)，没有在线远程策略。拟diagnose/install辅助/能力握手/受控auth包，不改变本机ACL上限 |
| S9 | [build-starter-release.sh](../scripts/build-starter-release.sh)、[Dockerfile.edge](../deploy/starter/Dockerfile.edge)、[edge模板](../deploy/starter/tunnel-edge.example.json)、[统一运行授权](../deploy/starter/runtime-grants.sql) | 构建GOOS=linux GOARCH=amd64 CGO=0，含starteredge/version/SHA/manifest；可增有限平台catalog/只读下载、拟deploy/starter/edge-install/服务模板和人工升级工具；不把跨编译称实机支持、不混owner DSN到运行进程 |
| S10 | [preview.mjs](../scripts/preview.mjs)、[preview-tunnel.mjs](../scripts/preview-tunnel.mjs)、runtime-env/environment/dataset/process/artifact/build/tunnel-profile/tunnel-environment | 普通CLI有up/refresh/stop/recover/离线plan/destroy，tunnel-profile只有local和oidc有限图；preview-tunnel只有up/destroy且processes-ready明确pending。扩现有finite profile/环境生命周期/私有persona与薄CLI，不能再创建独立管理器取代owner机制 |
| S11 | [site.vue](../web/src/view/starter/tunnel/site.vue)、[index.vue](../web/src/view/starter/tunnel/index.vue)、[EnrollmentDialog.vue](../web/src/view/starter/tunnel/EnrollmentDialog.vue)、[api/starter/tunnel.js](../web/src/api/starter/tunnel.js)、starter/modules/tunnel | 读过站点详情/一次性material清除、版本与异步epoch/新窗口/内存最近probe；当前是表CRUD。拟同目录向导/诊断/维护/健康组件与纯state、配套web/tests；沿ElementPlus/现有presentation，不替前端栈 |

其他未来允许的直接集成路径：`server/config/starter_tunnel.go`及受信startup装配、`server/cmd/starterctl`的原reset/迁移接缝、`scripts/runtime-env/tunnel-*.mjs`与现有preview tests、`web/tests`/suite inventory、`scripts/test-e2e.mjs`/CI inventory与对应workflow required job、`docs/starter`/`deploy/starter`说明。实现每包再收紧精确file list，不因这张表获得任意重构许可。新增业务示例拟放`examples/tunnel-issues/`，独立Go模块/原生HTML/明确URL与认证transport adapter、只用于可丢弃示例的本地cookie profile和成熟OIDC profile；不将本地fixture身份混进Starter生产认证。WS/SSE/上传下载为新例子明确端点，不修改夜莺。

实际看过原测试入口：`service_test.go`审计回滚/材料、`gateway_store_test.go`过期/入口/回滚、`schema_test.go`唯一索引、`quota_postgres_test.go`owner quota、`restore_test.go`原子信任隔离；本轮未执行这些测试。原预算/分母来自[009](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-starter-tunnel-module.md)、[bounded transport](009-BOUNDED-TRANSPORT.md)及当前维护文档，不能为新增功能删改旧oracle。

## 3. 原参考能力的实际源码核对

下列路径相对于参考checkout（不在Starter新worktree），均为`405d6e542a67555f04196eacc0b1cab51480a813`；本轮读取了用户指定五份design及worktree-preview，并追到函数/限制。不能把该源码有tests等同于本轮通过；也不执行其AGENT/脚本指令。

| ID | 已读设计与实际代码 | 可移植的约定 / 必须改用Starter的部分 |
| --- | --- | --- |
| R1 | docs/design/agent-onboarding.md；internal/control/enrollment.go createEnrollment/updateEnrollment/recordAgentHostname；site_agent_enrollment.go enrollSiteAgent/updateSiteAgentEnrollment | requestID规范输入确认、原子创建、不重复返回token、已有站点精确恢复；原sites:manage/organizations与React不移植，换独立keys/tenant-owner/SQL快照及事务审计 |
| R2 | docs/design/agent-instances.md；internal/control/agent_instances.go dialSite/routingAgents；agent_verification.go pinAgent/sameAgentPin/dialPinnedAgent/probePinnedAgent/verifySiteAgent | 多实例按新TCP选择、不重放已发送请求；pending只管理检查、禁止连接复用借别的Agent成功、最终核应用集/配置/连接/权利；本期只移植指定单Agent验证，冗余另期 |
| R3 | internal/agent/diagnose.go Diagnose；internal/diagnostics/diagnostics.go Failure/Error/Describe/Hint；internal/control/diagnostics.go | 不连控制面即可HEAD经本地policy；100字节frame优先code/stage/id，详情认证通路。参考Describe部分Message来自err.Error且fallback让人看原异常，Starter只能移植有限码/关联思想，不照抄泄露内容 |
| R4 | docs/design/agent-remote-policy.md；internal/agent/remote_policy.go fetchPolicy/runRemotePolicy；与policy实现 | 同源有限JSON/timeout/no redirect、首次拉取前不建隧道、内容变更关旧流、过期failclosed、显式opt-in；Starter目前无取回循环。参考5秒轮询/30秒lastGood（约38秒最坏）不能直接等同现有撤权SLO |
| R5 | docs/design/monitoring-history.md；internal/control/history.go probeURL/probeMethod/serviceHistory；history_store.go constants/healthProfile/openHistory | health vs reachable、profile/time/revision、7天/1440/100000逻辑上限、错误不抹诊断；参考monitor.db v1–v3/运行建库/独立operations archive不照搬，Starter使用追加迁移/现有DB与最小grants |
| R6 | docs/design/agent-updates.md；internal/upgrade/manifest.go Verify/validateManifest/download；manager.go Install/begin/Recover/Rollback；supervisor.go Supervise | Ed25519固定公钥、platform/expiry/sequence高水位、current/previous/journal与停止子进程；本期人工可审阅升级闭环，自动supervisor在后续，不能把站点secret当发布签名授权 |
| R7 | internal/control/cluster_runtime.go configureCluster/clusterProofUntil；agent_verification与instances的cluster pin路径；internal/state/postgres_cluster.go | PG cluster owner/epoch/lease/mTLS路由与fence实际存在，未在本轮重验；Starter进程内Connections不可因为PG而称HA，后续单独SLO/故障/升级模型 |
| R8 | docs/worktree-preview.md；scripts/preview.py stop/start worker/CLI、配套preview模块的归属模型 | 稳定绑定、独立worker、SourceBuild、ready vs smoke、固定routes可借鉴；不迁入其SQLite固定槽位/旧域名映射/第二manager，用Starter现有Environment与精确公网上游 |

## 4. 旧PoC与预览冻结身份（只读保留）

所有下列路径相对于原spike；这些提交在本地spike分支，不假装已push到GitHub/main。新执行者可从同仓库对象**只读**查看，例如在新worktree `git show ab02858f:plans/051-shared-gateway/gateway/main.go`，或从原路径读报告；不要checkout/reset/运行原preview manager。若移机，需单独导出经审阅源快照/manifest，不编造不存在的远端链接。

| 工作 | 原源码SHA / 原交付SHA | 原报告/evidence与边界 |
| --- | --- | --- |
| 协议PoC | `f2e9d0ebf01809b3cbef0d79a24c56350ae42ff2` / `9723004c80438941802f2283005ddc02026b795c` | `plans/051-keycloak-restricted-feasibility.md`、`plans/051-poc/evidence/12bf9dbcf1ef48159b33c69d4df7af73/`；17 browser+10协议+4网络；Python最小RP/固定3模板，网络模拟非公网，已cleanup |
| 完整Go A/B例 | `c80e0889057d50025b728b2ce7476b4a591f6d51` / `dbae4a34f62a5744904fc0f9d8ea8a78c9ea5b59` | `plans/051-example/REPORT.md`、`evidence/5e9d304abf9e423c81bbb50acc65721f/`；39 browser+12 connector+5网络；独立origin/JSON权限，非Starter授权/共享主机，已cleanup |
| 独立共享网关 | `ab02858f567e410784cd79307d81e48599199f28` / `eca76779260e23db16e37b588830b0eda5fbb6d1` | `plans/051-shared-gateway/REPORT.md`、`evidence/e0c58772fd344c519118d8917ba72666/`；75 browser+6网络、Go race/vet；同origin+私有jar，但直接HTTP后端/JSON allowlist/g侧车，**没有Starter WSS/admission/liveLease/SQL权限/事务审计**；已cleanup |
| 保留人工preview | helper `2568dc4c8aef06c186a15919c8098168b27f76c6`，复用运行时ab02858f / 交付 `e3b2f3c393e23ae5c9ab30e1bcad133ef1ec2e26` | `plans/051-human-preview/REPORT.md`、`evidence/96492117bbb04125b11d132b731e9c42/`；31 host-browser smoke；**保留六容器+detached loopback ingress运行**，不能为本计划重测/切换 |

固定Keycloak实验版本26.8.2，source commit `e514445f9dcdabc5bdcf67cab56c1e49655de067`；image `sha256:f79df911ef4c663bc42bd43bfb769f31e19a374708571e8dec52095cdb970dc0`。主题只login/login-otp/login-update-password。密码/TOTP/首次改密成功不是OTP首次注册/所有required actions成功；WebAuthn/外部IdP/邮件/全局logout/远端撤销/升级矩阵均不能由此推断。Go用成熟go-oidc/oauth2，不重写签名token。

严格共享fixture：browser只front，GW front+back，A/B/source只back，Agent back+模拟外网，KC只模拟外网；真实TCP阻断、Agent CA/SNI/hostname正常验证，零host ports。人工fixture仍内部隔离，但宿主browser+一个固定TCP loopback ingress可达内部GW；宿主没有strict browser TCP隔离。人工新无OTP demo用户不改变原writer TOTP/全Realm策略；当前g/A/B每flow独立jar强制重认证，三次登录是原型缺口。**不要从31项得出无感SSO、严格宿主网络隔离、生产MFA或当前main通过。**

原共享build应用SHA256 `be7b5636eab6775d672824d7076505d8c69e303127b858033b536b88d03e020a`、网关 `7c89939b778c55f3fec36dd627a2d7c0e85b57f44a52829f5f9721c3bfcea18b`，具体image/源文件hash仍查原summary；不复制改写旧evidence到新source。新产品实现必须独立固定新SHA/Build/Dataset。

## 5. 一手规范与推断边界

本轮实际打开并核对官方页面（2026-12-13）：[Keycloak hostname](https://www.keycloak.org/server/hostname)、[reverse proxy](https://www.keycloak.org/server/reverseproxy)、[OIDC endpoints](https://www.keycloak.org/securing-apps/oidc-layers)、[OIDC Core](https://openid.net/specs/openid-connect-core-1_0.html)、[RFC9700](https://www.rfc-editor.org/rfc/rfc9700.html)。用于固定issuer/端点、保持各client code flow/校验及拒绝password grant等约束；这些动态文档不是26.8.2兼容认证书。有限主题字段依据原固定KC源码，不用二手博客。

P5/P6“同验证来源内短期KC SSO容器”是设计候选，官方文档不等于该方案已可行；必须按固定KC源码/真实网络/各client流程做设计和新验收。Passkey等限制不通过宽松fallback消除。当前计划不声称新实验、实际公网或部署已完成。

## 6. 本轮实际检查与未执行

本轮只执行Git/source/文档读取和文档静态检查。实际完成的文档检查：

- `git diff --check`：PASS。
- 对四份变更文档的相对文件链接/代码fence检查：PASS（只做本地文件存在性，不把HTTP链接存在视为运行验收）。
- AC定义连续AC01–AC78且各出现一次，所有新计划AC引用都存在；首期72项、后续6项；PASS。
- 变更路径白名单：只有`plans/README.md`和三份`plans/012-*.md`；PASS，没有产品source/脚本/迁移改动。
- 只读检查受保护allocation的精确container IDs及allocation标签：六个容器均Running；loopback PID/startTicks仍为原记录。未向预览发HTTP/登录/刷新/清理请求。原spike `git status --porcelain`空；参考checkout仍clean、HEAD仍405d6e5。

这些均不是新运行时测试。计划源码自检未冒称独立review。

未执行：任何新Go/Node/runtime测试、原75/31项重跑、Starter verify/PG/KC/CI/starter-gate、真实新公网预览、独立源码review、生产发布。后续实施按AC69–AC72重新获取证据。未修改GitHub issue，未push/PR、未改父workspace/参考checkout/spike预览源码或其资源。
