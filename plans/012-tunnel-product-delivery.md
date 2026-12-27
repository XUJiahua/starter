# 012 内网应用接入、交付与运维：当前执行计划

## 当前交付收口（2026-12-22）

**当前主线 A–E 已交付，无未完成的功能阻塞。** [PR #81](https://github.com/XUJiahua/starter/pull/81)
已合入 main `64964e9ac16658f3a5045eace0f251691f3a6f37`；其 tree
`5835cadbe6608414ddddcbcbe03baf277f670b61` 与验收源 `f65cf327bd5e8299eb39a9bbf6ce545b99648640`
相同。[完整 PR CI](https://github.com/XUJiahua/starter/actions/runs/50861371980) 和
[合并后 main CI](https://github.com/XUJiahua/starter/actions/runs/50875436069) 均为
completed/success，各 30 jobs success、docs 按规则跳过、starter-gate success。
技术、体验、资源与各版本的证据归属见 [最终验收状态](012-ACCEPTANCE.md#当前主线最终验收状态2026-12-22)
及 [交付证据](012-SOURCES.md#当前主线交付证据2026-12-22)。

当前人工预览的收口快照是普通发布 build `ef896d93-a413-4802-8c9a-19d213c97589`、
运行源 `f65cf327…`，不是重新标记为 merge SHA 的制品。七个持续服务使用公网 TLS、
同机 HTTP/WS、内网 HTTP 目标与 PG 私有 Unix socket/SCRAM；实际入口、私有账号及
精确停止/恢复归属见 [操作手册](../docs/starter/operations.md#当前主线与共享原生sso交付收口2026-12-22)。
PR #81 收口时，P6 受限浏览器变体、完整 restricted manager profile 与 AC73–AC78
仍为后续扩展，验收记录保留当时状态。

PR #85 后续补齐了 Linux ARM64 原生发布和 Agent 服务验证。AC78 的其余平台与恢复场景仍按实际需求推进。
当前平台与制品支持见[发布手册](../docs/starter/production-delivery.md#原生发布包)，
验收来源见[双架构交付记录](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/done/tunnel-domain.md#交付状态)。

本次文档收口范围仅为计划、验收/来源台账、索引和运维状态同步；排除源码、CI 规则、
构建、数据库及预览生命周期操作。文档 AC：文1 状态与上述固定版本/CI 一致；文2 保留历史失败、
未执行项及运行制品身份；文3 计划/验收/运维/索引互相可达且不扩大能力声明。
权限矩阵与 schema 均无变化（Schema0）。验证使用 diff、相对链接、编号/事实一致性和
现有 CI 分类；本地不重跑产品用例，远端按既有规则要求完整 CI/starter-gate 与独立审阅。

## 当前执行计划（2026-12-21）

本节是当前主线。文末保留的原始 P0–P9 计划是历史设计，其旧状态、受保护资源、
“全部 P1–P7 才完成”和受限前通道前置不能覆盖用户后续明确的架构与范围决定。
实际接手以本节、当前维护手册、对应 PR/发布清单和运行 Source 为准。

**交付目标：用户能够把现有内网 HTTP 应用接入，完成安装上线、正常访问、统一登录、
权限隔离、诊断维护、升级恢复，并获得持续可用、可操作的人工预览。**
已有能力直接复用；代码门禁通过、部署接线完成和用户实际走通分别记录。

### 1. 架构与明确范围

- 浏览器访问公网 HTTPS 业务入口和 Keycloak；公网证书由 Cloudflare 管理。
  Cloudflare 到专属 cloudflared 经过加密 Tunnel，同机转发到中控/Keycloak 使用 HTTP/WS。
  各段信任单独表达，不把整条链称为一个端到端 TLS 会话。
- 内网站点只安装独立 Agent，主动向中控公网入口建立 WSS；目标是已有 HTTP 服务。
  不要求每个目标另装 Starter、数据库或前端。已有 HTTPS 目标的正常证书校验能力保留。
- 当前人工 Demo 的 PG 使用独立受保护 Unix socket + SCRAM；不管理持续预览私有 CA。
  普通生产 TCP DSN 的原 verify-full 合同不变，严格 TLS fixture 仍只用于对应功能验证。
- 浏览器直接进入公开 IdP 的原生页面；每个 RP 独立 client/code flow、本地会话与权限。
  不代理 IdP 登录页面、密码或 OTP，不根据外部角色/邮箱/用户名自动授予本地权限。
- 普通网站继续使用独立 hostname；共享同源入口只承诺已审合作 Go 示例与明确批准的适配。
  不宣称任意第三方网站零改造共享登录，也不把同源页面视为对恶意脚本的隔离边界。
- P6 的“浏览器、应用和网关都不能直达公网 IdP，仅 Agent 可达”属于额外受限场景，
  **单列后续扩展，不是当前主线、Demo 更新或首期交付的前置条件**。
  历史 blocked、隔离实验和失败证据保留，不改记完成，不绕过旧执行阻断。

### 2. 编制基线与已完成能力（历史编制快照）

本次计划编制基线为 main `f1d52e79f7fdfadc0af1696a4d7797a41d53c750`，
包含已合 [PR #80](https://github.com/XUJiahua/starter/pull/80)。其 tree 与验收源
`ab1a610186eb483095344b51b62b6f4a6d81ad32` 相同。
[PR 完整 CI](https://github.com/XUJiahua/starter/actions/runs/50789776136) 已通过：
30 jobs success、docs 按规则跳过、starter-gate success；发布浏览器 core11/shared1/
OIDC12/shared-native3 共27例、27个独立 Dataset 全通过且清理成功。
本地完整17阶段、60例开发浏览器及独立发布 shared-native3/shared1、PG与适用专项亦通过。
这些是对应源的历史验收事实；新 main 发布版本仍须读取它自己的 CI/制品身份。

| 已有交付 | 当前使用方式 |
| --- | --- |
| 接入向导、材料、注册、上线、指定设备验证与准入 | 复用 P1/P2 与现有权限、ACL、版本和实际 Agent 流程 |
| HTTP/WS/SSE 代理、权限、撤销、诊断、健康历史、人工升级/回退 | 复用已合实现；在最终部署上走完整维护流程，不重复开发 |
| 共享入口 local 模式、每页证明、私有 jar、取消及会话隔离 | PR #78 已合；取消立即撤销本页能力，直接关 tab 按短期限过期 |
| 标准 HTTPS 共享原生 OIDC/同入口 SSO | PR #80 已合；独立 client、每应用本地权限与真实回调、并发/取消验收 |
| 新架构普通公网人工 Demo | 编制时为 source385/build71 与普通三 RP；后续共享原生部署、实际旅程及清理由 PR81 完成，当前身份见本页收口记录 |

**编制时的部署缺口（已由 PR81 补齐）**：当时 `tunnel-http-demo` 生成器没有 shared/native
route 选项。后续沿原生成器补齐正式配方、实际 SDK 显式出口与普通发布包衔接；没有复制
严格 TLS 测试拓扑作为持续部署，也没有将中控代理配置假定为目标 RP 自动继承。

### 3. 按优先级执行

| 顺序 | 工作包 | 状态与完成证据 |
| --- | --- | --- |
| A 发布与范围收口 | 固定版本、范围与门禁归属 | 已完成；PR81、验收源 f65cf327、main64964e9a、两个完整 CI 分列，P6/IdP内部功能排除 |
| B 正式部署接线 | 原生成器装配共享入口、独立 native clients 与显式出口 | 已完成；普通发布二进制、原离线批准、七服务与 closed 配置消费者均有验收 |
| C 新架构预览与主旅程 | 新 owned 数据、实际公网与两个真实 Agent | 已完成；安装包 SHA/版本、注册准入、裸 JIT 后本地授权、A/B 原生 SSO 与业务旅程；保留只读超时及页面恢复记录 |
| D 权限、并发与维护闭环 | 隔离、取消、诊断恢复、重连、升级回退与下一次使用 | 已完成；实际 A 写/B403、附件/WS/SSE、取消隔离；目标纠正、原凭据重连、control+PG 重启及再使用；CI 原生升级/回退/再准备取消 |
| E 最终交付与清理 | 技术与体验审阅、手册与资源交接 | 已完成；本地17阶段/60例、发布27例、native2例、独立源码/体验审阅、PR/main CI；临时验证库与闲置 HTTP runtime 精确清理，数据/证据保留 |

以下阶段说明、D09–D12 研发反馈及文末原始计划保留其当时语境；其中的失败与“待验证”
不是当前未完成项。不得将后来的成功回写成原失败运行已经通过。

#### A. 固定可交付版本

- 编制时合并后 main CI 为 [50798333029](https://github.com/XUJiahua/starter/actions/runs/50798333029)，
  状态以实际自然终态为准；不能把 PR 的绿结果改称 merge SHA 已验收。
- 若出现产品失败，先保留首个有效反馈、定位并做受影响回归，再集中冻结新候选；
  不盲目重复 full、不自动重放业务写入。仅文档同步不要求重新开发已有功能。
- 本地、PR、main 和实际预览的源/制品分别登记；新部署用所选版本的真实普通发布包。

#### B. 最小补齐正式部署，不扩大成新平台

- 沿已有 generator/profile 与 Compose 装配已有 `tunnel-issues`；提供 local/native 明确模式、
  精确 route/site/entry、每 RP 独立 secret 与固定 callback、原批准 build/script 摘要。
  不另造控制器、不使用 `tunnel-fixture` 建持续服务、不在 HTTP/启动 seed 或暗增权限。
- 固定公网 issuer、每 client 精确 callback；先做实际应用命名空间下的发现/连通最小检查。
  浏览器、中控/RP、Agent WSS 是不同出口；仅在需要且受控的接缝复用既有显式代理能力，
  保留 DNS/IP/socket、CA/SNI、SSRF、授权、原超时与预算。不借宿主机探针替代应用可达。
- 为当前演示选择最小必要服务；原独立模式与共享模式分别声明，不为保持测试容器数量
  而启动无用组件。Go 目标无需附带另一套 Starter/PG；其合成内存数据不作为持久恢复证明。
  既有应用的数据持久化仍由该应用负责，中控 PG 与 Agent 凭据按已有恢复合同管理。
- 优先复用已批准域名/专属 tunnel，不新增 DNS 平台。固定路由、realm/client 允许范围、
  账号和本地角色由 operator 明确配置，秘密仅存新 owned 私有目录。

#### C 阶段反馈：安装包公网传输（2026-12-21）

lead 在 `5eecac81` / build `1eb0817d...` 的真实公网安装页面取得一次有效失败：
12,234,876 字节 Agent 下载返回200，但只收到部分正文，浏览器拒绝完成校验；
控制端该请求15.006秒结束，与现有固定15秒下载/socket预算一致。保留原失败，
不重试整条旅程、不扩大预算。相同批准二进制的gzip表示为4,829,813字节。
A/B实际注册、准入、原生SSO、A写入/附件/WS/SSE及B后端写拒绝已有分列反馈，
不因此把失败下载记绿；后续仍须完成最终版本实际体验与维护链。

本次集中修复范围仅为可信固定安装包增加预计算、只在更小时保留的gzip表示；
复用现有静态资产的编码协商实现，不压缩令牌、用户数据或动态API。原无编码客户端
继续得到原始二进制。安装权限、tenant/owner、原16MiB原始制品上限、两下载槽、
15秒预算、Range/查询拒绝、SHA/Source/Build/平台/字节校验与取消join均保留。
每个bundle至多保留一个小于原文件的gzip快照，无逐请求整包压缩/复制。
权限矩阵沿本任务的 `agents.artifact`；Schema0、无迁移/依赖/授权/IdP策略变更。

- D09：真实下载handler在固定线字节预算下由红转绿；gzip解码后大小/SHA与原批准
  二进制一致，响应长为实际表示长度，正确Vary，明确排除/不可接受编码不被忽略。
- D10：原静态JS/CSS编码消费者与原下载授权/容量/取消合同回归通过；最终新HEAD
  完整local/PG、full CI/starter-gate及独立review；用对应新制品重新完成公网安装下载。
- 验证入口：`go test -race -count=1 ./internal/starter/tunnel/agentartifact ./internal/starter/webui`、
  `go test -race -count=1 ./internal/starter/tunnel -run 'TestAgentDownload'`，随后冻结候选
  执行原完整 `bash scripts/verify.sh` 与既有适用矩阵。旧5ee验收单独保留。

#### C. 用户首先能完成的旅程

安装包修复候选 `82ae248d` 的完整 local17阶段/60开发用例通过，但 CI
`50825704430` 保留安装下载事件超时的红例。原故障注入 case 在复用浏览器上下文时
可重复得到正文中断；同会话新 page 仍失败。独立的最小实验使用同一82制品、原权限与
固定预算，在干净 context 中经同一 fixture front/HTTP2 完整收到12,243,068字节并核对SHA，
front/browser 无OOM。此结果支持隔离测试操作员上下文，不能唯一归因于某项历史注入，
也不能把原红例改记通过。生产表示/授权/协议/资源预算无需据此改变。

- D11：已完成故障注入断言之后，安装操作员以独立 context 正常登录；preparer/registrar
  的原权限负例、实际下载原字节SHA、注册/准入/诊断和最终1440/390/320断言全部保留。
  原失败 case 在新候选上实际通过后才关闭此项；不增加重试、延长原10秒/180秒窗口或
  改写case分母。Schema0、无生产代码/信任/角色变更，新增上下文随 owned browser 统一关闭。
  验证先运行原单case，再冻结完整local/PG与自动full CI，旧82证据独立保留。

- D12（公网实际反馈后返回开发）：b872 完整 local17阶段/60case 与自动 full CI
  50839465717 通过；实际公网 A/B 接入、裸JIT后显式授权、A写/B实际403与一次
  WS/SSE成功分别保留，不能将未完成的附件/长旅程收口记为通过。实际网关出现
  fence control identity unavailable；独立生产 HTTP client 两次读取探针复用了连接，
  仍耗尽共用2秒（首1324ms，次仅余665ms）。这是路径级证据，不是实际introspection
  等价证明。将固定预算合同明确修订为默认2000ms、仅可信operator显式选2000..5000ms；
  新HTTP共享Demo显式5000ms。全局排队/chooser/cancel/边缘等待/初始授权/fence仍共用
  单一绝对截止，容量不变；初次lease授权及每次续验仍各最多2秒，租约/续验周期与
  live检查、权限、SSRF/TLS、socket/body上限及页面/会话期限保持。较长准入可能与
  lease续验重叠，须真实gateway+owned WSS回归证明取消、拒绝和join仍fail-closed。
  配置仅经trusted文件→runtime→ModuleOptions，零值legacy默认、越界启动拒绝；
  同步机器manifest/固定消费者/部署编译器与发布兼容性，不改旧owner/config。
  Schema0、无SQL迁移；验证先真实双慢Verify默认拒绝/显式有限成功、fence拒绝零转发、
  统一截止与取消/drain/续验重叠，再冻结新候选完整local/PG/自动full CI及公网体验。
  实施反馈：真实gateway+注册/ACL/WSS双慢Verify在旧实现返回503（预期200），
  修后相关race回归24.210s通过，包含默认拒绝、显式5s成功、初次授权仍2s、fence
  拒绝零转发、续验重叠与drain/join/名额回收；Node编译器22/22、raw配置与advanced
  合同通过。部署JSON的null负例先红后绿，最终独立Spec/Standards窄审关闭。
  额外development runtime整包使用自设180s超时，在既有CustomerPolicyMatrix中
  耗尽，未出现产品断言失败，不能记为通过；改用受影响tunnel装配子集race5.697s
  通过。最终候选仍须原canonical full/backend超时与完整CI，不挪用b872门禁。
  `3ffd4a39` 首次formal local在environment缺少新owned state/build目录时零产品用例
  失败，保留后做一次有界准备恢复；随后在module-install真实失败：新增配置文件字节
  未同步固定SUPPORTED_WIRING与结构fixture。集中同步两份已审配置的固定SHA及
  fixture原字节，原安装plan/patch/doctor/未知wiring拒绝测试2/2通过，不改生产
  gateway实现或授权。失败local后继未执行，专属PG/volume/临时密码文件已精确删除。
  `3ffd`远端run50854209739保持自然运行，不由下一次push自动取消；后续冻结修订
  必须重新完成本地/PG与自动full CI，不能将3ffd或b872的结果挪作新HEAD。
  `69f10ea2`修正固定wiring后，local通过至browser-check，但backend的tunnel包
  在Go默认10分钟整包上限结束；当时的既有SharedEntryRollback用例仅运行2秒，
  同owned PG上单独race诊断8.062s通过。此前b872同包596.471s，本次新增有限
  准入回归约24s；这是整包执行预算不足的证据，不是放宽运行请求截止的依据。
  本次集中追加范围：canonical backend及CI postgres/fresh-postgres的整包测试
  上限显式15分钟，操作手册同源；所有测试、race/count、断言及用例内截止保留。
  权限矩阵无变化、Schema0；不改任何生产HTTP/网关/lease/下载/浏览器预算。
  验收：shell语法、既有CI/verification接线回归；冻结新HEAD后完整local/PG
  及一次自动full CI，保留69原超时与3ffd原失败，不重跑旧CI或隐瞒未执行后继。

1. 从“接入内网应用”选择空间、批准入口、目标 HTTP 地址和已有/新站点。
2. 在实际 Agent 主机确认准确 ACL，领取同源安装材料，注册并运行 Agent。
3. 控制台分别显示注册、在线、可达、健康和验证准入；失败给出可执行的下一步。
4. 浏览器打开已授权应用；标准公网 IdP 原生登录。共享 A/B 各自完成自己的 code flow，
   Realm 策略不要求额外认证时不重复输密码，业务读写权限仍各自独立。
5. 实际创建/读取/更新业务数据；A/B 同号记录及不同 owner 不串，readonly直接写拒绝。
6. 页面刷新、后退、新标签、复制当前页深链和重新登录均按已声明边界工作。
   适配已承诺的上传/下载、WS/SSE 时使用真实接口与数据，不增加示例没有的泛化承诺。
7. 点击“取消登录”立即撤本页能力，删除/审计成功才确认；直接关闭 tab 按原短期过期。
   本地退出、来源撤销、IdP停用分别记录，不把租约上限当远端 IdP 全局退出保证。

完整公网旅程在专属 ingress 实际指向新部署后执行。切换前保留当前新架构健康版本的
准确配置与回退入口；失败先留首个反馈并按既有回退流程恢复可用性，不伪造测试成功。
验证完成后退役不再使用的上一版本 runtime；不重新把旧 TLS 环境纳入回退或续证计划。

#### D. 维护与故障闭环

- 选一次新 owned 目标配置/可达故障，实际执行“看见错误 → 分层诊断 → 本机纠正 →
  显式验证准入 → 业务恢复”；区分 Agent 离线、目标不可达和业务不健康。
- 验证维护改名不改变身份/凭据或无谓退出；目标、ACL、准入或授权变更按原版本规则失效。
- 验证服务重启、Agent重连、人工升级/回退与再一次正常维护可完成，不扩大成自动升级器。
  控制面数据/凭据保留与恢复用真实持久存储证明，不用 Go 示例内存状态冒充数据库恢复。
- 撤权、未登录、跨租户/owner、只读写入、伪造输入、旧版本、审计失败回滚保留直接负例。
  远端 IdP 失效边界按现有逐请求检查/短会话合同实测，未提供的推送退出不记支持。

### 4. 编号完成标准

- D01：新架构、普通/共享适配范围、版本与部署接线准确，部署不依赖测试 PKI/producer。
- D02：用户沿 C1–C7 完成真实公网主旅程，原生登录、独立目标角色及隔离正确。
- D03：取消/关闭tab/退出/撤销有明确且实际验证的状态，迟到结果不复活旧能力。
- D04：至少一条可执行诊断恢复链，以及升级/回退/再次使用的维护链通过。
- D05：正常流量与既有消费者工作时，原容量、授权/租约和私有数据边界保持；整体准入按已审D12默认2000ms、可信operator显式2000..5000ms，其余原超时不变。
- D06：技术验收与体验验收分列；任务 lead 真正走旅程，独立 reviewer 检查源码与体验。
  桌面/390/320与键盘/焦点/返回路径可用；截图存在和 CI 绿不能独自证明产品可用。
- D07：正式候选技术门禁、制品与运行 Source 绑定正确；历史失败与未执行项如实保留。
- D08：owner、私有账号取用位置、停止/回退与清理归属可交接；临时 runtime 清完，
  必要业务数据/审计/失败证据留有明确去向；不把保留数据称 cleanup0。

### 5. 权限矩阵与 schema

| 主体 | 当前任务职责 | 保留边界 |
| --- | --- | --- |
| 部署 operator | 选发布包，批准入口/route/client、私有配置及专属 ingress | 不从请求选择 IdP，不隐式授目标或租户权限 |
| 站点主机操作员 | 安装、明确本地 ACL、注册/运行/维护所选 Agent | 不扩大其他目标范围，不代替业务身份 |
| 应用维护者 | 有权 setup/read/create/update、指定验证与诊断 | 原 tenant/owner/逐键权限、依赖交集与版本检查 |
| 业务用户/只读用户 | 连接已授权入口；按目标本地角色读写 | connect 不授业务权限，隐藏按钮不代替后端拒绝 |
| 资源 owner | 精确识别/停机/清理本任务闲置 runtime | 无全局 prune、无接管共享服务、无未经要求的业务数据删除 |

本次文档与部署接线计划预期 Schema0，复用已合迁移与 grants。
若实际发现必须改业务/auth/schema，须先更新同一任务的范围/AC并按追加式迁移合同审查；
不改历史 SQL/checksum，不把部署脚本当作授权或迁移豁免。

### 6. 验证方式与测试职责

- 开发：先跑变动接缝的最小有效回归和一个真实目标环境路径，明确失败阶段再修；
  不将每个中间 edit 都送 full，也不靠重复整条登录旅程调查单个问题。
- 正式运行/构建身份/权限/资源隔离或 runner 行为改动：冻结 clean HEAD 后，按现有矩阵
  跑完整 `bash scripts/verify.sh`、新一次性 PG 和适用的交付/恢复/OIDC/原生专项；
  原 core11/shared1/OIDC12/shared-native3 分母保持，新增自有场景须更新完整 inventory。
  需要源码修复则先收敛、再启动新候选，不能挪用旧源的绿。
- 测试聚焦本项目的转发、权限、隔离、callback、取消、撤销、恢复、审计和资源生命周期。
  Keycloak 只保留代表性原生认证接入冒烟；不重验其锁定阈值、OTP算法、取码设备/渠道、
  主题或复杂多标签策略。镜像远端来源在 runner 准备验证，逐次本地身份核对仍保留。
- 纯文档仅运行 diff、相对链接、事实/范围一致性检查；未运行产品测试须明确。
  CI lane 由现有规则独立判定，不通过调整白名单或 partial directive 改造合并证据。
  所有实际 PR 的适用完整 CI/starter-gate 和 merge 前独立审阅要求保持。
- 计划编制阶段仅记录范围、角色、排除、D01–D08和验证命令；后续实施按下面的
  B 实施记录和 A→E 顺序推进，实际命令/结果与当前版本继续在同一记录收口。

### B 实施记录（2026-12-21，按 A→E 继续）

负责人/体验 owner：当前任务 lead。开发分支 `feat/tunnel-http-demo-shared-native`，
从 `origin/main=f1d52e79` 建独立 worktree，并保留计划提交 `14f85d8e`。

范围：复用正式 HTTP Demo producer，增加第二阶段的只写新目录共享/native 接线。
先启动新 root 的 control PG/control/IdP，通过真实权限流程创建租户和站点；再由 operator
输入真实 site UUID、租户和确切 issuer/sub 角色映射，生成同一 project 的七服务 Compose、
共享 catalog/runtime pin、两个独立客户端的精确 callback 登记材料、Go 事项目标和 Agent ACL。
绑定生成器不访问数据库、不创建账号/站点、不调用 IdP/网络、不启动或切换服务。
固定使用已批准 `origins.a` 为共享业务 origin，`origins.b` 保留现有 DNS/ingress、无 catalog
授权时拒绝；不新增 DNS。目标 HTTP:8082，无额外 Starter/PG。事项数据明确为进程内合成数据。
必要时为 Go 示例增加显式私有 IPv4 CONNECT 出口；DNS 全量校验/literal-IP CONNECT、
系统 CA/SNI、固定 endpoint、3s/5s 原预算和逐请求 introspection 保持，不继承环境代理。
示例是独立 Go module，出口实现限定在示例边界，不迁移主服务 transport 或增加通用 SDK。

编号 AC：B01 默认独立三 RP 生成行为保持；B02 两阶段使用真实已授权 site ID，不自动造身份；
B03 shared catalog/pin/build/script/client/target 一致，Go 目标无 PG/私有 PKI；
B04 绑定只写新 `shared/`，原 owner/files/state 不改，所有输入/文件/源制品闭集且精确核验；
B05 native 仅独立 client、固定 site callback、显式 sub 角色，无 realm/email 隐式授予；
B06 optional proxy 保持 DNS/IP/TLS/取消/响应上限与原预算；B07 最小真实部署→登录→目标权限路径，
失败明确定位后修复；B08 按 D01–D08 收齐最终门禁、独立源码/体验 review 后合并及切换。

权限：operator 仅生成部署/批准 catalog/client；正常控制台管理员/站点维护者按既有角色创建
租户/站点/Agent/目标；目标本地 roles 由显式 issuer/sub 绑定；普通用户不得读私有文件。
Schema0：不新增迁移、表、grant 或生产 seed。排除 P6/外部 IdP 功能认证/旧 CA/旧环境复活，
不修改授权、容量、租约、超时和缓存规则。

开发验证：`node --test scripts/tunnel-http-demo*.test.mjs`；
`(cd examples/tunnel-issues && go test -race -count=1 ./...)`；既有 CLI/Compose 实际 consumer；
新 owned 实际 app namespace 公网 issuer/HTTP target/正常公网 WSS 主路径。
冻结候选后：完整 `bash scripts/verify.sh` + 新 PG + 适用 delivery/OIDC/restore/升级专项，
精确 HEAD 完整 CI/starter-gate、独立 diff 和实际旅程审查；不把旧 PR80 制品重标为 main。
A 完成：main push run `50798333029` attempt1 自然 success，31 jobs 为30 success、docs skip，
`starter-gate` success。已验证 main 普通制品 build `ce2907a1-f682-493e-bd50-54eef0819ee0`，
artifactSHA `9dbbe006ac764a48084ab3ba97584fcaff8992d4453f30a802f1593b1ba999ec`，
sourceHash `f34483ab6d8c33442f5588b1a96a070b302eab80690fa203fe0ab4a0e59c93c2`。

B 开发：`08c63c38` 已用正式 producer 生成独立开发制品，普通生成器建立全新 owned root，
实际启动 control PG/control/IdP 三项，经正常 API 完成首管理员改密、两个租户的显式初始
owner 指派与两个真实站点创建；无 DB/fixture seed，无公网切换。独立早审发现并修正：
共享 runtime allowlist 仅保留 A；sub 按 UTF-8 255 字节、最终 native JSON≤16KiB 校验；
新增实际 CLI/private IO/Compose、超限零输出、immutable 子目录下一次绑定回归。
新增用例同时接入原 verify.sh 与 CI 的 tunnel-http-demo stage，不仅本地单跑。
尚未将开发制品/初步建站结果当成 C 的完整公网 native 体验验收。
实际准备进一步暴露原 producer 在 umask077 下复制发布文件为700/600、与 manifest 的
755/644 不符的问题（启动前失败，无新 runtime）。已用真实 CLI 一次红→绿回归，
对新建副本的 exclusive file descriptor 显式恢复已验证 public release mode；
不改源制品、host umask、私有目录0700/秘密0600或 artifact 校验合同。

### 7. 后续扩展，不阻断当前主线

后续按真实需求另行立项：P6受限浏览器前通道/同入口SSO、特定新目标应用适配、
多Agent冗余、远程ACL控制循环、自动签名升级、控制面HA、其他OS/架构实机支持。
保留已有编号、风险和历史结果，不自动把这些项目串成当前交付的依赖链。

以下不作为隧道研发或验收待办：IdP内部密码/锁定/OTP算法、MFA设备和取码渠道认证、
任意主题的独立功能矩阵、持续Demo私有CA续期、任意网站零改造共享适配承诺。
出现具体集成问题时验证并修复本项目接缝，外部产品的功能仍由外部产品负责。

原P6场景只证明部分网络隔离与SDK后通道，前通道工作曾受平台安全检查中止；
此事实不改写，也不以普通公网成功替代受限验收。

---

## 附录：原始计划与历史快照（以下不再决定当前执行范围）

保留原文用于追溯；其中旧主线/保护对象/合并状态/首期 P6 前置等已由上面的当前执行计划
及用户后续决定替代。这里的旧失败、unknown、尚未验收记录不会因新范围而变成通过。

# 012 内网应用接入、交付与运维的完整产品实施计划

状态：原计划文档提交18f031c2已交付；P1/PR53与P2/PR54、接入体验/PR57最终005已通过各自最终验收、均未合并。当前独立[P3实施](012-P3-EXECUTION.md)基于重新fetch的main `ca4d3efc`显式合入005，integrationBase `1bc28d0b`；P3–P7未完成，旧证据不计新包通过。见[首包记录](012-P1-EXECUTION.md)/[P2记录](012-P2-EXECUTION.md)。原计划2026-12-13从main `3b15e314eba9d75af9fdebb5ff7dd490906cfe68` 建立 `docs/tunnel-product-delivery-plan`，工作区 `/home/jiahua/.paseo/worktrees/11my3o3u/tunnel-product-delivery-plan`/`wks_95179c701c29112c`，保持原归属。`012` 接续011；索引见[README](README.md)。

本计划纠正先前只围绕网关/OIDC推进的范围遗漏：**从“接入一个内网应用”开始，到安装、真实上线、故障定位、恢复、升级回退和稳定人工预览结束，才算首期交付。** 基础协议/模型先落定，向导、权限、诊断和恢复在每个阶段一起交付；不能把“后端已通”作为产品完成。#49/#50/#51 是关联需求，不能覆盖最初接入与运维目标。

配套必读：[全局 AC 与验证矩阵](012-ACCEPTANCE.md)、[源码核对与旧证据归属](012-SOURCES.md)。本文定义旅程、范围、顺序、模型及修改接缝；AC 文件给出逐项 oracle 和阶段归属，Sources 文件区分已读代码、历史实验、未验证推断。三者组成零上下文执行包。

## 0. 本轮许可、保护对象和实施边界

原18f031c2计划交付仅允许计划文档，采用documentation-only验收；该历史许可不代表现在仍禁止实施。用户现已授权同一agent在新的隔离feature worktree分包实施、验证及draft PR；本包允许路径、DDL、权限和命令以[012-P1-EXECUTION](012-P1-EXECUTION.md)为准，采用runtime/schema严格验收。不得修改独立计划worktree、旧spike、父 `fearless-octopus`、其他工作区或主机全局网络；不push main、合并或生产部署。

**在验收中的人工预览为受保护资源**：allocation `96492117bbb04125b11d132b731e9c42`，`http://127.0.0.1:36929`，原 spike 工作区 `/home/jiahua/.paseo/worktrees/11my3o3u/keycloak-restricted-feasibility`。本计划及后续实施的默认资源选择不得引用它作为测试 Dataset、端口、fixture 或迁移目标，不 stop/reseed/refresh/switch；不得在本文/issue复制密码、secret、私钥或 token。原源码和 evidence 保持原归属。后续变更需新 allocation，不自动接管用户预览。

将来的首期实现保留 Go/Gin/GORM + Vue3/Element Plus、上游 module/许可、主线身份/AuthorizeAll/tenant-owner、追加离线迁移、事务审计和预算。独立 `starteredge` 不依赖内网再安装 Starter/DB/Vue。Go 精简事项示例是**独立业务应用接入契约**，不改夜莺、不引入 React，不宣称任意网站零适配。

首期不做：多 Agent 冗余、远程 ACL 控制循环、自动签名升级 supervisor、控制面 HA、动态 DNS 平台、任意网站认证代理、恶意租户同 origin 脚本隔离、通用 SCIM/外部角色授权。它们仍在第 3 节逐项记录源码、依赖、触发条件和未来 AC。首期必须完成**单 Agent 的人工安全升级/回退**，不能借这些排除项省掉安装和日常维护。

## 1. 基线事实与证据边界

- 本次 `git fetch origin` 后 main 为上述 `3b15e314`；与旧 `12549e95` 的实际 diff 只有交接/归档/索引文档，未改变 tunnel/auth/runtime/build 代码。不是仍把旧 SHA 当当前 main，也不推断新 main 已支持共享网关。
- 当前生产 `service.go`、`0014_tunnel.sql`、`schema.go` 仍为每站点一个未删除 Agent、全局一 hostname 一 application；入口和部署未分离。`gateway_store.go`/`runtime/tunnel_auth.go` 已有 canonical 来源引用、实时授权和版本；`module.go`/`admission.go`/`lease.go` 有真实 WSS、准入与 live lease。不能用独立 query router 替代它们。[S1–S5](012-SOURCES.md)
- 当前有站点/设备/应用 Vue CRUD、一次性材料清除、版本冲突、连接状态和手动 HEAD 探测；探测能区分 online/reachable，有有限 code/requestId。`RegisterObserved` 已有有限阶段，但 CLI 仍只提供 version/register/run；不是完全没有诊断，也不是完整用户诊断产品。[S6–S8](012-SOURCES.md)
- release 固定 Linux/amd64，已有独立 starteredge、版本/SHA 清单和 edge Dockerfile；未形成多平台支持证明、下载向导、服务安装/升级闭环。普通 preview 已有 Source/Build/Dataset/refresh/recover；`preview-tunnel` 仅 up/destroy，报告 processes-ready、登录/注册/验收 pending，不具备本次要求的完整稳定隧道体验。[S9–S11](012-SOURCES.md)
- 参考项目 `hardy-turkey` 当前 clean，HEAD `405d6e542a67555f04196eacc0b1cab51480a813`，与最初调查一致。已核实现，不执行其中命令。其 React、state/organization 模型、独立 monitor.db、旧 site-token 和集群权限不能直接搬进 Starter。[R1–R8](012-SOURCES.md)
- 原协议 PoC、Go 双应用、独立共享网关、localhost 人工 smoke 分别在自己的固定来源通过。**75 项和 31 项旧结果均不计为新 main 产品通过**。共享原型没有 Starter WSS/liveLease/SQL授权/生产审计；人工浏览器在宿主，严格浏览器在隔离 front 网络；演示无 OTP 用户与严格 TOTP 不同；当前仍三次登录。详细 SHA/环境在 Sources。

## 2. 首期用户旅程与运维旅程

职责是授权组合，不新增一个能绕过所有边界的“超级运维角色”：部署 operator、租户授权人员、应用接入维护人员、Agent 主机操作员、业务用户、诊断只读人员分别授予所需动作。顶栏空间和目标页标题始终显示租户；浏览器最后选择的租户不能决定另一个标签页的目标。

### 2.1 从应用出发的向导

| 步骤/触发 | 角色、输入 | 明确结果 | 失败/中断恢复 |
| --- | --- | --- | --- |
| J1 “接入内网应用” | 已登录且有相应 create/read；选择当前空间、已批准业务入口、独立 hostname/共享部署及适配 profile | 入口受 operator allowlist 限制；解释普通网站和受控示例的兼容范围；无需先命名站点/设备 | 无入口批准时显示所缺部署配置及负责人；页面不能添加公网 hostname/修改 DNS；无权时不产生记录 |
| J2 填目标 | 完整 HTTP/HTTPS 内网地址、已有/新站点；名称默认由目标派生，可后改 | 控制面验证 URL/父资源/权限；域名由 Agent 主机解析；已有站点不重复创建，不改其其他应用 | 私网 DNS 不由控制面猜测；指出容器 localhost、HTTP 明文、HTTPS SNI/CA；字段错误就地修正 |
| J3 确认 ACL 建议 | 主机操作员确认实际 host/IP/CIDR/ports；维护者只提交建议 | IP 建议 /32 或 /128、准确端口；域名保留 host + 操作员确认的 IP/CIDR；明确显示与现有本地 ACL 的差异 | 不自动放大本地 ACL/公网 host allowlist，不从用户 URL生成任意网段；配置必须在 Agent 机器显式应用 |
| J4 保存接入草案/拓扑 | 按操作集合一次校验全部 read/create；已有资源 version；请求 UUID | 新站点/Agent/部署的必要组合在一个事务创建，owner 服务端赋值；单独 credential 步骤不隐含授权 | 同请求 ID+相同规范输入确认原结果，不能重复创建；相同 ID 不同输入冲突；请求结果未知时“核对结果”，不换新 ID 盲提交 |
| J5 下载和安装 | 平台选择、匹配构建/校验值、安装目录、CA、服务账户；独立 credential 权限显式生成材料 | 非秘密配置与一次性材料分开；给可下载安装包/服务模板/检查步骤；真实主机生成私有运行凭据 | 不把缺 credential 权限变成向导全失败：保存“待有权人员生成材料”；刷新后继续非秘密进度；明文不进 localStorage/URL |
| J6 注册并上线 | 主机操作员安装/注册/启动；维护者刷新状态 | 区分未安装、未注册、连接中、在线但待验证、已准入；自报主机名/版本仅显示 | 注册是单次交换，不因网络失败重放。先查状态/代次、核本地凭据是否存在；若响应或写入不明，明确有影响的 versioned 轮换和新路径恢复 |
| J7 实际指定设备探测 | `probe` + 新 verify 权限组合；固定 agent/connection/generation/config/目标集合版本 | DNS/ACL/TCP/TLS/HTTP 可达与业务健康分别显示；验证成功、证明未变才准入 | 管理探测可用，待验证 Agent 不承载业务；离线/撤权/目标修改/重连时旧验证不能提交；本地修复后显式重试，不拿其他设备/池的成功代替 |
| J8 完成/日常入口 | 可选改名、业务用户独立 connect | 返回“此空间的应用”卡片、状态、健康/历史和维护入口；实际打开/认证/受保护读写是独立 smoke | 没有 connect 可完成管理工作但不能打开；缺目标本地权限仍拒绝；关闭页面后从草案/站点“继续接入”回同一资源 |

向导每一步可返回且不隐式写入；切换空间、撤权/退出、迟到异步响应不得覆盖当前步骤。用户能区分“明确失败”“结果未知”“已保存但尚未上线”；旧写入不自动重试。源 ID、数据库进度是恢复依据，浏览器只保存非秘密 request/setup 引用和偏好；恢复仍实时查权。首期要求桌面/390/320、键盘/焦点/滚动、长名称/错误提示的完整任务链。[AC11–AC20](012-ACCEPTANCE.md)

### 2.2 可执行的日常运维闭环

| 触发 | 操作者、动作 | 期望结果与恢复路径 | AC |
| --- | --- | --- | --- |
| 查看/定位故障 | 分别读取设备连接、目标可达、业务健康；按关联 ID 看有权诊断 | 告诉用户失败阶段和下一步；不知道/过期显示 unknown/stale，不用绿点替代实际探测 | AC24–AC29、AC31、AC38 |
| 改名 | site/agent update + version | 只改显示名/自动命名开关；ID、凭据代次、授权、目标和活动流不变；不把主机名当机器身份 | AC32 |
| 修改/停用部署 | applications update/delete；读原 version、目标与受影响 context | 事务审计；安全/路由变化使旧 context/池/流失效，旧写不转发；健康设置变更只更新健康 profile | AC08–AC09、AC33、AC38 |
| Agent 离线/恢复 | 主机进程/服务、CA/WSS、当前代次、ACL 分阶段检查 | 只重建连接；不重放已发送 HTTP 写入/上传。UI保留非秘密草稿，说明结果未知，恢复后先读回再由用户重试 | AC31、AC34、AC49 |
| 凭据丢失/撤销/轮换 | 独立 credential 权限 + 新 version；主机停止旧服务，注册新私有路径，切配置再启动 | 旧 generation 的 WSS/管理与业务均拒绝；材料一次显示；不自动轮换其他站点或把生成材料当上线成功 | AC18、AC23、AC34 |
| 配置变更 | 本机 ACL/CA/认证出口由主机操作员确认；保存修订、重启、再 verify | 不假装远程控制面能修改本地文件；不扩大 ACL；旧连及证明失效，新准入后恢复 | AC28、AC35 |
| 用户撤权/版本冲突 | 授权人员主线治理；维护者 reload 后审阅差异 | A 的撤权终止 A 的旧访问和长流，B 保持；账号/来源 session 退出影响其全部上下文；过时表单不覆盖新配置 | AC06、AC08、AC46、AC60 |
| 单 Agent 人工升级/回退 | 主机操作员批准兼容 artifact/窗口，校验、保留 previous、停止/替换/启动/指定验证 | 候选不可用退回已校验且与控制面兼容的旧构建；升级有中断，不宣称零停机；不改变凭据或重放请求 | AC21–AC23、AC36 |
| 控制面离线迁移/整库恢复 | 独立 operator DSN、备份/ledger、runtime grants；全停时执行 | 新目标先 restore-reset 隔离旧信任，再核最新授权清单；重注册设备/重新登录；provider vault key 可解密，不能盲换 key | AC10、AC37、AC69 |
| 预览故障/升级 | 同一受管 manager，准确 instance/allocation/Source/Build | stop 保留数据；recover/refresh 尽量保留 URL/账号/资源；失败留旧服务或明确中断状态；destroy 精确删除自身资源 | AC63–AC68 |

## 3. 原参考能力 → 当前 Starter → 交付取舍

以下 C1–C6 是最初六项，**均纳入首期 P1–P7**；不是 OIDC 的附属文档。参考代码只是实现来源，不是本轮重验结果。参考项目有的宽权限、raw exception、运行建库、旧凭据/HA模型不作为移植规范。

| 能力 | 参考实际接缝 | Starter 当前能力/缺口 | 本次新增/阶段/理由 | AC |
| --- | --- | --- | --- | --- |
| C1 应用起点向导与恢复 | R1 enrollment 请求 ID/原子创建、已有站点接入、自报主机名 | S1/S6 分表 CRUD、材料 dialog，缺原子 setup/恢复/ACL向导 | P1/P2/P3 应用优先全过程，保留每动作权限、改名稳定身份；首期必须 | AC11–AC20、AC32 |
| C2 安装、构建和服务交付 | R2 六平台目录/同批构建/同一 fd 校验下载；R6升级 | S8/S9 独立 starteredge/清单、固定 linux/amd64；缺 UI 下载/服务管理/可操作升级 | P2 首期 Linux/amd64 原生+systemd与现有容器包；其他平台只在实机矩阵通过后支持，交叉构建不等于支持 | AC21–AC23、AC36、AC78 |
| C3 分层诊断 | R3 Diagnose、有限阶段、关联 ID；参考部分 Message 仍来自 raw error | S6–S8 有 code/requestId/代理观测/注册观察，缺本机命令与用户建议/两端关联 | P2 本机离线 diagnose + 在线关联与授权视图；保留有限码，禁止原异常透出 | AC24–AC30 |
| C4 运维闭环 | R1/R2/R4/R6 中断恢复/轮换/升级/配置 | S1/S6–S10 已有撤销、live lease、离线会话/信任重置；分散手册不等于闭环 UX | P2/P3 把可恢复动作与 UI 状态连接，保留审计、冲突、独立 operator；首期人工升级回退 | AC31–AC37 |
| C5 健康、历史与告警可见 | R5 health config、独立 monitor.db、逻辑上限/存储故障观测 | S6 仅手动 HEAD / 的可达，UI 内存最近结果，无业务健康/持久历史 | P3 首期有限历史/界面失败告警+聚合指标；用 Starter DB/追加迁移，不搬独立 SQLite monitor.db；不做外部通知平台/SLA | AC38–AC40 |
| C6 稳定人工预览 | R8 up/refresh/status/smoke/stop/destroy 与固定 routes | S10/S11 普通 manager 完整，tunnel 只有 up/destroy；旧本轮人工 helper 独立且破坏式 stop | P3/P7 扩现有 manager 的 finite tunnel profile/lifecycle，不再增加第三个管理器；精确公网映射由 operator 提供 | AC63–AC68 |
| 共享入口/实际传输/独立网站 | 参考是独立应用域名；新共享能力来自旧 spike | S1–S5 一 host 一 app；P0 原型直接 HTTP，非真实 tunnel | P1/P4 canonical context/jar +实际 WSS/admission/liveLease + Go A/B；普通网站独立 hostname 保留 | AC41–AC50 |
| 统一认证/受限 HTTP | 原参考已有企业登录，但不能替代主线 | S7 成熟 OIDC/精确绑定；starteredge 没交互代理，旧原型三模板/三登录 | P5/P6 固定主题/required actions/SSO任务，与本地身份核心分开 | AC51–AC62 |
| 多 Agent 冗余 | R2 `dialSite` 新 TCP 轮询、已发送请求不重放；每站点多个独立实例 | S1/S3 有 deviceID/generation，active-agent唯一，连接全局上限2；不是冗余 | **后续 P8**，触发：明确单站点可用性需求+原2边缘预算重新评审；依赖 P2 的指定准入/等价 ACL、P4流隔离。不可先删唯一索引/自动故障重放 | AC73 |
| 指定新 Agent 验证才准入 | R2 pin/独立禁复用 transport、最终比对连接/配置/目标集合 | S6 probe 自动找当前单 Agent，无 pendingVerification | **首期 P2** 给每个新/重配单 Agent 同样的安全准入；多 Agent 扩展在 P8，不与本期准入混淆 | AC19、AC28、AC74 |
| 远程策略收紧 | R4 同一解析 host/IP/port 本地∩远端、空策略拒绝、过期断连 | S8 `Policy.remote` 只有交集原语，Config始终传 nil，无 fetch/版本/生命周期/UI | **后续 P8**，触发：已批准中央收紧需求；先有本地opt-in与可观察版本/失效SLO。参考约38秒不等于Starter本地撤权10秒，另定合同 | AC75 |
| 签名自动升级/回滚 | R6 Ed25519、sequence高水位、journal/current/previous/supervisor | S9 仅发布 SHA/version，无 supervisor | **后续 P8**，触发：批量运维规模+离线签名责任人/公钥信任流程+实机恢复；首期先有人工闭环，不能把站点credential变发布授权 | AC36、AC76 |
| 控制面 HA | R7 PG owner/epoch/lease、mTLS inter-node routes/fence | S3 Connections进程内、单中控；PG身份共享不代表隧道HA | **后续 P9**，触发：有明确可用性SLO、跨节点连接/jar/SSO信任存储与容量/双节点恢复验收；不从原项目整包搬权限和集群 | AC77 |

## 4. 产品模型、身份与接入契约（P0/P1 先冻结）

### 4.1 入口与部署、三种 profile

`ApplicationEntry` 是 operator 批准的 scheme/host/port、应用适配版本及公开静态资源清单；`TenantDeployment` 是租户/owner/站点/固定目标/client/入口引用/启停；`PageContext` 固定绑定真实来源 session、subject、入口、部署、授权/路由修订、期限。入口不成为租户业务授权表，query/header 只是非秘密资源引用。入口authority/profile的权威是operator批准的只读catalog；数据库entry由拟新增离线starterctl plan/apply（映射文件+精确plan hash）显式登记，runtime只校验catalog revision一致，不在启动自动seed或允许租户创建入口。公开 UI 叫“业务入口/租户部署”，不暴露内部表作为必须理解的步骤。

| profile | 浏览器/路由与认证 | 首期约定 |
| --- | --- | --- |
| `website-independent` | 独立批准 hostname，保留现有目标网站认证/过滤 | 继续支持现有 HTTP/HTTPS 目标、WS/SSE/流；仅因独立 hostname 不自动兼容 header-only token 应用 |
| `example-shared` | 一业务 origin、根业务路径、每页 context、目标 cookie 私有 jar | 同一受审阅 Go 示例的 A/B 独立部署；API/form/relay/callback/导航/上传/下载/流显式 helper；新增有限WS/SSE/附件上传下载端点来验证真实传输，不以旧例无路由标N/A；不重写任意 HTML/JS，不接恶意自定义脚本 |
| `restricted-intranet-http` | 既有应用 HTTP 入口、唯一登录按钮、本地有限认证路由→Agent→原 KC | 不改客户 DNS/hosts/PAC/路由/浏览器/客户端，不用手机；只有 Agent 通向 KC；原公网上游TLS与协议校验保留；不是把控制面整个默认降级为HTTP |

公网共享入口默认 HTTPS，与控制台 hostname 分离；仅同一业务入口 A/B 是同 origin。Origin证据必须分profile：公网标准OIDC允许导航到批准的控制台/Keycloak认证origin，但A/B业务、目标callback、共享relay仍在同一业务origin；受限HTTP交互模式没有浏览器跳公网KC的例外。不能把公网标准OIDC的合法导航误判为A/B串域，也不能据此放开受限浏览器出口。`restricted-intranet-http` 由部署配置绑定准确入口，单应用直连不要求安装另一套 Starter。若组合成同 origin 内网共享入口，**必须在 P0 明确 canonical 来源校验后端的位置、到控制面/DB 的批准通路及生命周期，不得在 Agent 偷装控制面/DB，或退回 PoC JSON allowlist**；无此通路属于部署前置缺失，不以用户名头替代。共享/HTTP/auth connector 三种开关均默认不启用，由受信配置控制，不按公网探测失败自动切换身份。

旧应用明确映射为 independent entry，保留 application/deployment ID、tenant/owner/目标/启停；共享入口由显式映射引入。同入口同租户首期至多一个有效部署；不是直接移除全局 hostname 唯一索引后由多个租户竞争。display version 用于编辑冲突；单列 routing/security revision，纯改名不无故撤销凭据/流。

### 4.2 canonical 来源、page context 与私有凭据

1. 复用主线 `identity.FromContext`、canonical SessionReference/验证、实时 enabled account/provider/membership、同一 SQL snapshot 的 AuthorizeAll Decision 与 tenant/owner 约束。PoC 的 g 侧车和授权 JSON不能移植为第二人类认证系统。
2. 公网从控制台已验证来源以一次性精确入口 ticket 建立网关身份引用；来源 cookie 只表达人，不选择当前租户。可复用既有 Entry/ConsumeEntry 接缝，但新入口记录不能只绑定 hostname/application。若确需独立身份 RP，必须新独立 client，使用同一主线 canonical 接入并解释理由，不自动多做一次密码登录。
3. 每页显式创建 context，固定 source-session/subject/tenant/deployment/entry/profile/build/access revision/absolute expiry；创建和续租都重新查权。缺、错用户/来源/入口/部署、过期/撤销、旧版本在拨目标前拒绝。根入口可登录/选择；callback仅由已登记state一次解析；公开固定静态例外精确到构建清单。
4. A/B 原同名 session/flow/pre/CSRF 隔离在每 context 私有 cookie 容器；浏览器来源 Cookie 不送目标，目标 Set-Cookie 不进入共享浏览器域。URL helper 不是安全边界；授权来自来源证明+上下文记录+实时 Decision。来源退出/账号停用清相关全部，A 应用退出只撤 A context/jar。
5. jar/HTTP池/refresh锁/state/relay/流/可选缓存不能只按 hostname；绑定 deployment/profile/build/context和必要用户范围。默认无私有响应缓存/Service Worker；固定静态按精确 build复用。上下文复制tab是否沿用由显式契约决定，跨来源登录不能复活；业务标题始终带租户。
6. 仍过滤 Authorization/x-token/Forwarded/身份提示头及保留 Cookie。显式 profile 才能恢复**目标自己的**凭据，不能把控制台/另一个client凭据恢复给目标。标准 go-oidc/oauth2/主线 OIDC 继续验证真实 issuer/signature/aud/azp/nonce/state/PKCE；不签发第二issuer、不自造协议验证。
7. 实际请求必须经原 WSS、device/generation/config-admission、global/per-edge准入与 liveLease。继续 global16 active、16 pending、edge8、单次绝对准入2秒、原32MiB上传/256MiB增量steady/512MiBpeak/p95新增≤100ms及≤10秒拆连接合同；不预读body路由、不增加排队goroutine、不自动重放写入。长流和 HTTP/DB/IdP 非原子性单独报告。

新增有限状态的 P0 初始提案：global64 page context/每来源8；global16交互flow/每client8；128 callback绑定；jar每context最多64 Cookie/64KiB；flow 300秒、context600秒且不超过来源绝对期限；认证请求16KiB、响应1MiB上限并有有限 streaming/timeout；SSO容器另按最多32来源×64KiB预算。**这是待测预算提案，不是产品已支持或允许抬原传输限额**。P0必须核最坏内存、worker、socket、timer/关闭成本并冻结更严上限，P4–P6按冻结值测；不足则减并发/优化或报告，不事后抬门槛。重启/jar丢失显式重新登录；首期单控制面不假装有分布式 jar/无缝恢复。

### 4.3 权限与审计矩阵

以下新增 key 为**拟新增合同**，P0 固定 permission Catalog、requiredKeys、own/tenant 范围及 UI capabilities；不得运行时拼任意 key，不自动给所有原角色。拟artifact/diagnostics/history是read模式，verify/health是write模式，范围均为own/tenant；create仍仅own，依赖仍按Decision求交。

| 动作 | 权限和边界 |
| --- | --- |
| 选择/配置入口 | operator 受信配置批准 scheme/host/profile/TLS/来源/预算；业务用户只选已批准资源，无 DNS/CA/网络扩大权 |
| setup 读取/创建/变更 | 原 sites/agents/applications read/create/update 按本次实际涉及集合取交集；创建 owner服务端赋值，旧父资源也按 Decision scoped 检查；不能只查顶层 sites |
| 生成/撤销注册材料 | 原 `tunnel.agents.credential` + agents.read/sites.read，version与事务审计；独立于create、download、connect |
| 二进制/安装配置下载 | 拟 `tunnel.agents.artifact` +关联 read；配置下载仅非秘密、严格白名单，不包含 client/设备secret；材料仍独立 credential |
| 手工 probe/指定 verify | 原 applications.probe +依赖；拟 `tunnel.agents.verify` + agents.read/sites.read，并逐应用 probe/read；验证不能借一项权限读全部跨 owner 目标 |
| 看诊断/历史 | 拟 applications.diagnostics/history +应用/站点read，tenant+owner Decision；敏感内网详情仅 diagnostics 授权且本次新探测；普通connect不见IP/配置 |
| 健康配置/后台监测 | applications.update +拟 applications.health；审计配置；模块内部专用有限 collector 只能无凭据健康检查，不伪装人类/owner，不取业务权限/secret |
| 打开/每请求/续租 | 原 connect +apps/sites read，canonical来源/当前membership/tenant-owner/逐key范围/部署版本及Agent准入；平台管理员不绕过 |
| 目标事项读写 | Go示例自身精确issuer/sub的显式read/write授权；Starter connect不自动产生目标业务账号/管理员；示例seed只用于一次性环境 |
| 系统服务/离线恢复 | 主机操作员/独立数据库operator；不是租户HTTP API，保留ack-stopped/plan hash/私有路径/审核责任 |

所有人类管理 mutation：严格DTO、未知/重复字段拒绝、expectedVersion、资源条件与授权同快照、写入+审计同事务；审计失败不得留下记录/材料消费/准入提交。网络断连接在事务提交后发生，沿 live lease 保证时限，不写“数据库与网络原子”。遥测样本不是授权审计，存储故障不能抹掉诊断或放宽访问。

### 4.4 拟接口与状态机：P0必须冻结，当前不可调用

沿现有`/api/starter/tenants/:tenantID/tunnel`前缀、严格DTO、`code/data/msg`、列表data数组与limit/offset；权限从context取，tenant路径只定位，body不接受owner/subject/permission或任意issuer。路由名是设计草案，实施提交先更新实际contract与调用点，不能拿表当已有API。

| 接口/操作 | 输入与返回/状态语义 |
| --- | --- |
| POST setups | canonical request UUID、entry ID/profile选择、固定targetURL、已有site ID+parentVersion或新site选项、明确ACL建议；server校验组合权限/规范输入digest，事务创建关联资源+setup+审计。返回setup/resource IDs、version、下一步所需权限；不自动返回credential |
| GET/PATCH setups/:id | GET仅有权非秘密阶段/输入/资源引用/版本；PATCH显式expectedVersion/有限可改字段，不因返回步骤保存配置。same request重试确认不新建，不返回旧token；同ID不同digest为409 |
| POST agents/:id/rotate / revoke | 复用原credential动作与version、generation；旧材料不可重读。先完成构建下载/主机安装准备，再显式生成短期材料（当前2分钟）并显示有效期，避免把材料过期错当安装失败 |
| GET agents/:id/artifacts | 有限平台目录、Source/Build/protocol/capabilities、SHA/安装说明；下载仅operator固定只读bundle，不接用户上传/URL。配置与材料下载分开 |
| POST agents/:id/verify | expectedVersion/configRevision与待验集合版本；服务器自己pin当前连接，不能信客户端连接ID证明。检查过程不持长DB锁，最终重新查权/核版本/事务审计；未达标保持pending返回有限checks，变更冲突409 |
| POST applications/:id/probe / GET history | probe仍独立权限，返回在线/可达/健康/时间/有限诊断/关联ID/historyStored；history有限since/limit、当前profile和每次查权。详情敏感字段按diagnostics独立裁剪 |
| POST entries/:id/contexts | 选择部署ID/version，来源引用从canonical runtime capture，不接浏览器token/角色；确认权限后返回非bearer contextRef、原根路径URL、tenant/application caption、expiresAt；原始秘密不回显 |
| callback / relay / logout | state/relay ID解析已登记flow→client/context/source/callback，一次消费；cancel/过期清理。app logout仅撤A jar/context，source logout撤相关全部，统一IdP退出另有能力契约 |
| Agent version/status/diagnostic | 自报revision/capability/config revision只观测，admission仍由批准构建兼容/credential/WSS/指定验证决定；有界报告不能创建人类Principal、不能让浏览器选择任意网络目标 |

setup生命周期：`draft → resources_saved → awaiting_material → awaiting_agent → online_pending_verification → admitted → completed`，以及`blocked/abandoned`。注册交换另外记录`not_started / attempted_unknown / credential_stored / connected`，不把超时伪装成确定未消费；未知阶段必须查询与显式轮换。流程退回不回滚已合法创建的业务资源，也不自动删除；UI明确显示保留对象/下一步。无关联资源的失效草案有限TTL/配额清理；已提交request确认记录随资源保留，不因内存TTL到期就允许同request重复创建，删除/归档后的迟到请求也不能默默新建。P0给出pending数/输入大小/保留和拒绝过期request的确切策略并在AC14/16测试。

admission生命周期：`unregistered → pending → verifying → admitted`；credential/config/目标集/连接代次变化使验证作废，按声明重回pending；display rename不变，普通enable不能越过verify。page/flow生命周期：`pending → active/consumed → expired/cancelled/revoked`，失败/撤销终态不能由迟到刷新/恢复重连复活。HTTP/DB/IdP不具备跨系统原子性，提交与关闭/未知结果独立呈现。

## 5. 安装、诊断、维护与有限历史的首期合同

### 5.1 Agent 安装与人工升级

- 首期支持声明为**原生 Linux/amd64**，至少一个明确发行版/版本的真实 systemd 环境完成安装/启动/重启/日志/卸载保留凭据与升级回退验收；同时保留已有 edge Docker交付。Linux/arm64、macOS/Windows 可做构建产物但必须标“仅交叉构建/未支持”，不在普通向导伪装成已验平台。要求支持时启用AC78并准备对应原生runner/服务管理验收。
- 构建目录包含同 Source/Build 的 platform metadata、OS/arch/protocol/capabilities、SHA256SUMS、非秘密模板/许可，下载先验证当前控制面兼容目录、元数据/实际Go平台、大小/摘要，并用同一已打开 fd 传输。目录缺失/不匹配失败，不从旧Release/tag抓同名文件冒充当前产物。下载参数有限，拒绝穿越/符号链接/未知平台。
- 向导提供下载、校验、安装服务模板和“完成后核对”操作，不以一段手写 register/run 命令作为唯一体验。服务模板采用专用低权用户、只读程序/CA/配置、私有0700目录/0600凭据、明确日志与重启退避；不由控制面远程执行shell/sudo。初次配置、下载的材料、运行凭据用途分开；成功注册显式清材料，本机诊断不输出秘密。
- 兼容矩阵按 control artifact / edge artifact / wire version / required capabilities / schema / profile 逐项列 **tested/unsupported**，初始仅同批为保证；禁止用“protocol=1”或自报revision认定安全兼容。首期人工升级的 previous 必须是控制面仍明确接受的已校验构建；新 capability 不满足时拒绝接入，不能回退到不认识准入字段的旧Agent。
- 升级先 stage候选+SHA/出处+兼容检查，确认停机影响，停止旧Agent并确认退出，保留previous/config/credential，原子替换，启动核版本/连接并指定verify+实际探测；失败停候选后恢复已验证previous。若控制面/ledger不兼容，停止并给独立备份恢复方案，不执行未知二进制、不自动down。用户配置变更、凭据换代与二进制升级分别处理，失败不盲轮换。P3交付前必须实际给出同一控制面接受的两个已审阅同wire/capability构建作为candidate/previous并完成回退；不能只发布一个N版本把回退留空。旧legacy Agent不满足安全准入capability时明确不兼容，不冒充可回退。不得宣称无中断或安全自动更新。[AC21–AC23、AC36](012-ACCEPTANCE.md)

### 5.2 有限诊断与隐私

新增 `starteredge diagnose` 作为离线本机操作（**拟新增，当前不存在**）：不需先连控制面/拿人类token，读取明确本地配置，对操作者明确目标走同一解析/IP pin/本地ACL，依次DNS→ACL→TCP→TLS→HTTP，有限总时限/response，不重定向、不带用户Cookie。control WSS/TLS、注册与目标分开诊断。目标HTTPS的control proxy当前按内网目标名校验SNI/CA；本机诊断须显式使用等价目标CA和hostname，不能把控制面CA混作目标CA或以本机成功冒充control侧TLS已通过。

线上沿原 `transportevent`/有限remotedialer error frame传 code+stage+服务端关联ID，通过认证且有权限的有限详情通路关联Agent观察；不把完整原异常塞入frame/响应。初始码集合：configuration、registration、control_dns/tls/wss、agent_offline、dns_failed、acl_denied、connection_refused、network_unreachable、target_tls_rejected、target_http_unavailable、health_unexpected_status、authorization_changed、capacity、timeout、unknown；同时提供静态可执行建议。未知异常归 unknown，私有本机日志仍不能记录认证正文/密码/OTP/token/secret。

公网普通错误仅阶段/关联ID/一般建议；有 diagnostics 权限才读必要目标/解析结果，限条数/长度/时效，重查tenant/owner与当前部署；历史不保存完整 DNS/IP 列表。Agent自报主机名/版本/策略版本是遥测，不是远程硬件证明。注册复用已有 RegisterObserved，保留不自动重试的一次性交换语义。

### 5.3 业务健康、有限历史与可见告警

**首期明确选择有限持久历史**，不是只有最近一次探测，也不做完整监控平台：

- 设备 online 表示机器通道；reachable 表示收到目标HTTP响应；healthy 按显式健康配置判断。支持HEAD/GET、在登记base之下的安全相对path、精确期望状态或默认200–399；不接受任意URL/query/转义点段，不带业务Cookie/认证头、不跟随重定向。503可以 reachable=true/healthy=false，401也不伪称业务登录成功。
- 手工probe立即返回结果；后台单scheduler/最多1个inflight、默认每应用5分钟（有界轮转），复用同一真实WSS/Agent/ACL/TLS和准入预算；饱和记deferred/stale，不新开无限worker/抢占业务或绕过pending准入。目标健康观测是专用模块职责，不伪造人类session续租；只选enabled且已验证设备/目标配置。P0冻结预算后测其与双edge/冷启动/长流争用。
- 用现有Starter DB的独立追加样本表，不复制参考monitor.db/运行时建库。样本只存配置profile/revision、UTC时间+排序id、online/reachable/healthy/status/latency、有限code/stage/requestId；默认七天、每部署最多1440、全局最多100000，逻辑上限不承诺文件物理大小/完整七天覆盖。有限批次清理不阻塞授权/审计。
- 当前配置结果以profile hash+revision提交；旧检查迟到不能覆盖新配置，改健康path不撤正常业务会话，改目标/站点则失效路由和旧profile。重启显示最近样本并标时间；旧结果不得当作新诊断。历史用当前app权限/owner联合查询，已删/不可见统一404。
- UI首期提供当前状态/采样时间/最近失败/恢复、1h/24h/7d窗口的有限趋势和明细；连续3次业务检查失败显示告警，deferred/unknown不伪称成功/不计健康失败。恢复样本显式解除。仅按检查次数计比例，不宣称SLA。聚合错误/存储失败指标不以tenant/内网URL作为公开label；不发送邮件/Slack/Webhook通知。
- 存储失败保留本次真实诊断，返回 `historyStored=false`、有权UI可见“历史保存失败”，增加有限storage error指标；不得覆盖为agent_offline或健康成功。样本保留/配额/历史读取权限/存储故障都要测。外部告警渠道、长期归档/SLA统计为后续明确触发：实际保留/通知合规需求出现后另定存储和授权方案。[AC38–AC40](012-ACCEPTANCE.md)

## 6. 统一认证与“减少重复登录”的设计闸门

共用一个逻辑Keycloak、一个业务Realm，**每个独立应用部署独立client**，来源需独立RP时也独立client。client/secret/callback/scopes/audience必须列清单；应用后端存自己的secret，浏览器不含它；同人是否同sub须按实际subject配置确认。Starter精确issuer/sub JIT只能裸账号，本地主线membership/role/tenant-owner不受SSO替代；示例自身本地授权单独显式seed。没有password grant/Direct Access Grant、共享管理员、用户名注入、token交换捷径或issuer/nonce/PKCE验证减项。

### 6.1 P0定支持模型，P5/P6分别验证

公网profile走标准Authorization Code+PKCE；已有Keycloak浏览器SSO会话可供各client正常授权，但不省略各自code flow/回调校验。本机HTTP受限profile由受信部署配置准确选择，浏览器只访问已有本地入口，其有限认证路由/资源/表单/取消/回调经Agent；后通道SDK transport只允许固定issuer/Realm端点、固定client/callback。Agent到KC正常HTTPS/CA/SNI/hostname，无环境代理/任意重定向，无请求方自选上游。原生POST仍验证精确Origin/CSRF，受控模板采用经实测兼容的Referrer-Policy（原例使用same-origin），不因为no-referrer产生Origin:null就接受null。HTTP明文与代理宿主机进入凭据可信范围是已接受条件，不以此否决需求或放松公网上游。

固定Keycloak 26.8.2及源码/theme是**实验基线，不是永远支持最新版**。P5先核其生产适用性和固定补丁版本，建立版本/主题/flow/capability矩阵；升级必须重新跑支持集。以成熟SDK验证实际原issuer签名token；不能以官方reverseproxy文档当成这种交互代理得到官方完整支持。[官方hostname](https://www.keycloak.org/server/hostname)、[reverseproxy](https://www.keycloak.org/server/reverseproxy)、[OIDC端点](https://www.keycloak.org/securing-apps/oidc-layers)。

首期计划支持密码/错误密码和锁定、TOTP验证、首次改密、**CONFIGURE_TOTP注册**与该批准组织策略要求的必要required actions；对每个动作固定模板/表单/cancel/expired/retry/资源/Location并实际验证。OTP注册尚未实测，不能继承base页面就标通过。合成fixture可在私有worker从真实注册动作取得seed并生成验证值，但它不是终端用户OTP产品；P0必须说明组织已有、无需新增客户端/手机/第二设备的OTP来源/注册路径，未满足就报告具体前置/未支持，不能提供公开seed/即时代码接口伪造MFA或跳过required action。遇到强制未支持动作明确失败并给管理员可执行处理说明，不全Realm关闭MFA。

Passkey/WebAuthn、外部IdP联邦、邮件验证/恢复、任意主题/任意required action不纳入受限profile的已支持集合；标准公网可保留IdP本身能力，但没有产品实测不能宣传支持。WebAuthn不能换origin保留原RP ID并关闭校验，受限浏览器不可达外部IdP不能靠重定向通过。必要策略包含这些动作时，在启用前阻止不兼容profile并给出边界。

### 6.2 重复登录收敛必须作为交付任务

当前人工原型每flow私有jar、`prompt=login`、g/A/B分别输入，是**原型缺口，用户未接受它作为最终产品**。单按钮只解决入口选择，不等于SSO已完成。

P0/P5专门设计并对比两条路径：

1. 公网共享入口复用canonical来源和现有浏览器Keycloak SSO，删除不必要的g侧车重新认证/强制prompt。A/B仍各做自己的code flow、本地会话和权限校验；Realm的reauth/MFA/max_age/consent策略继续生效。
2. 受限HTTP同一受信入口下，评估**仅在已验证人类来源session/issuer/subject绑定内**保留短期KC SSO状态的专用容器。SSO容器与应用jar、各client auth-session、state/nonce/PKCE/relay必须分别隔离，任何新client请求仍经KC授权。需从固定KC源码证明可保留/销毁的具体cookie语义；不能把所有用户/租户jar合并、凭username选择jar，或把来源access token充作目标登录token。应用/来源失效或主体不符时销毁；不同来源登录session、不同用户/入口不复用。该方案目前是待验证设计，不作可行性结论。

同一入口的目标验收：一次按Realm策略完成密码/MFA后，进入A/B无需重复密码输入，除非IdP明确要求reauth；记录发生次数、策略原因、各client实际code flow、并发反序回调与本地不同权限。拒绝共享user token/identity header/第二issuer等捷径。不同独立内网origin无共用浏览器会话时不承诺自动SSO，必须给精确矩阵；不能将该边界混作同一入口三次登录的理由。**安全SSO方案未证明时P5/P6不标完整完成，报告阻塞及支持范围建议；不能默认把三次登录作为最终验收。** 协议依据是[OIDC Core授权请求/提示与校验](https://openid.net/specs/openid-connect-core-1_0.html#AuthRequest)，不是无需验证的SSO保证。[RFC9700](https://www.rfc-editor.org/rfc/rfc9700.html)的原code flow安全边界继续保留。

应用本地退出、来源退出、明确统一Keycloak退出分别命名/实测。首期必须有前两者；统一RP-Initiated/Backchannel Logout如无真实反向可达/验签/callback合同则明确unsupported和实际剩余期限，不宣称全局即时退出。IdP远端撤销按introspection/refresh真实行为测量，与主线本地撤权≤10秒长流合同分开。Agent/KC断开时fail closed，未知refresh结果不能重放旧token或无限旧缓存，恢复需原client/新flow、不得换租户/身份。

## 7. Schema、旧数据映射与恢复

实施仅追加 checksummed 离线迁移；当前最后编号0016，**预留概念批次M1–M4，不在计划硬占0017等号码**，执行时按最新ledger分配且SQLite/PG同语义。历史SQL/checksum不改，生产HTTP/启动不建表/seed。

| 批次 | 拟字段/表与约束 | 兼容/审计/运行账号 |
| --- | --- | --- |
| M1 入口/部署与setup | approved entry稳定ID与profile/authority/revision；旧application保留ID作deployment，新增entry FK与入口+tenant有效唯一约束；setup request/setup rows保存tenant/actor/版本/输入digest/资源引用/非秘密阶段；bounded唯一requestID+作用域 | 旧public host按**显式离线映射**一一建independent entry，不按标题/字符串相近自动合并；新entry约束就绪后才替代旧host唯一约束；保留active-agent唯一；基础/隧道grants按表分别追加 |
| M2 准入与安装 | agent setup/config revision、pendingVerification、显示主机名/autoName/观测版本；verify证明连接代次/目标集/权限版本；artifact catalogue为只读部署清单，非用户上传执行文件 | 旧autoName=false；旧设备不自动宣称已验证，停机升级清单中标待重新verify，ID/tenant/owner/原凭据代次保留以供受限管理连接；只有verify可准入，不可普通enable绕过；状态mutation与审计同事务 |
| M3 健康与遥测 | deployment健康配置/profile revision；样本表FK部署+tenant，profile/time/id索引及有限保留清理；结果可未知/stale | 不回填假的健康历史；健康写入是有限遥测，不改变业务授权；history读取join当前可见部署Decision；样本表可限定清理，审计表仍不授UPDATE/DELETE |
| M4 page/auth lifecycle | 复用/扩展entry票据与gateway session绑定，新增page context及source/subject/entry/deployment/access revision/期限/撤销索引；flow→client/context/callback关联、预算/清理；secret用主线vault，jar默认仅内存 | 切换先停止HTTP/worker并失效原gateway/临时flow信任；保留账号绑定/membership和目标业务数据。敏感jar不存普通DB/审计/备份；如确需持久化必须先补加密key/事务/恢复设计，不临时落JSON |

每批迁移需新库+含真实旧隧道行的当前lineage库验证：映射前后行数与规范行摘要、ID/归属/目标/启停/权限不变、FK/唯一性、旧会话拒绝、版本冲突、失败回滚、最小PG权限。已有旧identity非空schema不接管，保持0012拒绝合同。新增keys需显式角色治理/离线批准，不自动升级所有人角色。

回退不删新迁移/伪造ledger。旧构建不兼容当前ledger时停止；在独立目标恢复完整停机备份，校验provider-secret/session密钥可用、schema/行摘要/审计，沿`starterctl tunnel-restore-reset -ack-stopped`失效所有旧用户/设备/flow信任，再核备份点之后最新授权，逐设备新材料注册/准入。profile切换沿`identity-sessions-reset`，两种命令用途分开；不是换key就恢复信任。新setup/entry/context/SSO状态必须加入这些原子reset的清单和audit rollback测试，不留下恢复后可复活的jar/handle。[AC10、AC37、AC69](012-ACCEPTANCE.md)

## 8. 分阶段依赖与可独立评审的交付包

```mermaid
flowchart TD
 P0[P0 旅程/权限/模型/兼容和SSO设计闸门] --> P1[P1 入口部署与setup/离线迁移]
 P1 --> P2[P2 应用向导+安装+诊断+指定准入]
 P2 --> P3[P3 日常维护+健康历史+受管预览本地核心]
 P1 --> P4[P4 真实WSS共享context/jar+Go A/B]
 P2 --> P4
 P3 --> P5[P5 统一OIDC及重复登录收敛]
 P4 --> P5
 P5 --> P6[P6 受限HTTP交互代理/MFA/生命周期]
 P3 --> P7[P7 全旅程/恢复/容量/最终门禁与人工收口]
 P4 --> P7
 P6 --> P7
 P7 --> P8[后续触发 多Agent/远程收紧/签名更新]
 P7 --> P9[后续触发 控制面HA]
```

P0–P7共同构成首期完整范围。P8的冗余/远程策略/自动签名更新与P9的HA是分别触发的后续包，HA不强依赖先做远程策略或自动升级；其自身跨节点身份/连接/SSO状态合同需另评审。P3可作为可用本地核心中间版本评审，**不能因此关闭全部需求**。按依赖顺序一次交付一包；代码评审与证据作用域独立，旧原型不直接merge。当前唯一agent按新授权执行P0/P1，后续包尚未启动。

| 阶段 | 交付物/用户可用增量 | 允许的源码接缝（详细S编号见Sources） | 退出条件/验收 |
| --- | --- | --- | --- |
| P0 设计冻结 | J1–J8和运维故事板、错误恢复、profile/SSO/OTP来源决策；DDL/permission/预算/兼容与原版行为清单 | 先更新012计划/必要contracts/设计，不先改授权/网关默认值 | 设计review确认：无副本身份系统、无模糊权限/旧数据映射、安装平台真实、SSO未决任务有owner；高风险未知先定最小验证出口，再实施 |
| P1 模型与幂等setup | 可选批准entry、原子保存草案/确认未知结果、独立阶段权限；migration plan/check可读 | `tunnel/{models,service,schema,permissions,http,gateway_store}.go`、`migrate/sql/`追加、`access`声明、独立grants/`starterctl`离线接缝 | AC01–AC20相应API/SQL范围+审计故障；PG双连接竞争/映射/旧session失效；UI至少可恢复保存草案，不仅DB建表 |
| P2 接入垂直切片 | Vue向导安装下载/一次性材料/真实上线/指定验证/本机与在线诊断/改名 | S6–S9的Vue/API/state、`edge`/`starteredge`、`module`、注册/verify/协议有限观测、release与安装模板 | J1–J8可用、Linux真实服务生命周期、材料未知恢复、未准入禁止业务、无权限/异步冲突负例；独立hostname真实WSS；不增加站点Agent数 |
| P3 运维/历史/预览 | 修改/停用/轮换/断线恢复、人工升级回退、健康历史/存储故障、同manager可恢复preview | S6/S9–S11、health/history有限store/worker、现有Environment/Dataset/preview CLI与tests、docs | AC31–AC40、AC63–AC68；核心仍不启动KC。人工预览能评估真实安装/诊断/恢复与事项业务；ready/smoke分开 |
| P4 共享网关真实组合 | main canonical入口、两租户Go业务页、URL helper/jar、完整普通请求与长流 | S1–S5、`runtime/tunnel_auth.go`、拟新 `examples/tunnel-issues/` 独立Go模块/URL与认证adapter、有限共享profile/tests | AC41–AC50；实际Agent WSS/admission/liveLease；同origin双tab/同ID交错读写、上传下载WS/SSE撤权、过滤/容量/独立host回归，不能用直连toy GW替代 |
| P5 标准OIDC与SSO | 统一client矩阵/精确绑定、来源一次认证后的各部署独立code flow；client/key故障/续期/退出边界 | 现有 `oidcauth/oidchttp/oidcclient/providers/identityadmin/identityhttp` 与可信runtime transport装配；KC私有fixture、Go示例adapter | AC51–AC56、AC59–AC62的公网项；先过SSO设计/真实行为出口，无共享token、无额外密码强迫；本地核心suite不依赖此阶段KC |
| P6 受限HTTP固定交互代理 | Agent显式enable、固定上游/来源/client、有限主题与必要actions、HTTP唯一按钮、故障/恢复/资源销毁、SSO支持矩阵 | 在Agent独立包/受限配置与明确应用auth adapter；既有OIDC库HTTP transport接缝；主线默认HTTPS/SSRF不改宽 | AC51–AC62受限网络项；浏览器/应用/GW直连KC确实阻断，只有Agent正常TLS；CONFIGURE_TOTP/锁定/取消/过期/重放；同入口重复登录收敛未证明则不标整期完成 |
| P7 产品收口 | 串起接入、认证、业务、诊断、历史、维护、备份恢复、升级回退与稳定人工验收，发布/兼容/责任人清单 | 现有runner/suite/CI/receipt/readiness与部署手册，禁止改分母换绿 | AC01–AC72的最终集成证据、全verify/PG/KC/完整CI/starter-gate+独立review；未满足则按具体AC阻塞，不以局部75/31项代替 |

## 9. 稳定人工预览与真实资源归属

复用当前 `scripts/preview.mjs`/Environment/Process/Dataset的registry、锁、Source/Build、私有persona、plan-hash离线动作和精确清理，统一普通与finite tunnel profile的生命周期；改进现有`preview-tunnel`为薄入口或纳入同CLI，不再复制一个临时Python控制器当最终产品。拟增加 profile及`smoke/credentials`等命令，**当前未实现，不能把命令草案当可运行现状**；现有命令见Acceptance的验证入口。

首期必须支持一条受管 up/status/routes/stop/recover/refresh/destroy：

- 每实例稳定/可确认URL，up复用已登记服务不暗更新；Source/Build/instance/预期fixture/实际进程与资源身份匹配才ready。URL输出不代表ready；ready不代表浏览器业务smoke通过。凭据只在明确本机私有读取动作提供，普通status/报告/issue不输出。
- refresh先构建/核ledger/配置兼容，再同origin切换；尽量保留原Dataset/账号/ID/端口/CA/Agent材料及合法revocation。必须重启的context/jar/flow明确失效并要求新登录；配置或schema不兼容先给plan，不偷偷reset/reseed。失败保留旧服务或清楚的恢复状态，未知写入不重放。
- stop停止自己的服务/worker但保留绑定与Dataset；recover核owner和原Build/ledger后恢复，不能猜另一个Dataset。destroy核exact instance+allocation、container/image/network/database/PID起始身份和归属标记，拒绝未知存活监听；共享cache/别人的preview保持。失败诊断私有保留，成功cleanup不覆盖产品失败。
- 公网HTTPS只用operator提供的**固定一层域名**、精确DNS/ingress/证书映射。可规划如`control-review.example.net`、`issues-review.example.net`、`legacy-review.example.net`，均是说明用占位，不能当已分配域名。共享A/B只用issues那个origin；独立网站用独立host；没有自动创建DNS或接管`*.cubbber.dev`，没有“多层名字已有父通配证书就够”的假设。
- 缺公共route时状态`not-configured`，仍可做严格私有TLS验收；人工公网验收标未执行，不能发无效地址或开放临时公共端口。HTTP内网演示用独立显式profile，不改变公网HTTPS/Secure默认。证书过期/域名错实例/host占用有可操作恢复，不改全局trust/DNS/firewall。
- fixture使用两个真正独立Go事项进程/数据/client与同ID标记、writer/reader、真实实际Agent；标准本地核心不用KC，OIDC/受限认证另有一次性KC和严格网络profile。人工方便的无OTPpersona必须显式标不同于严格MFA，不能替代它。[AC63–AC68](012-ACCEPTANCE.md)

旧human allocation不是新manager迁移对象。源码/fixture更新均新环境验证；只有用户另行结束旧preview后才讨论退役，当前计划不提供会误触它的默认操作。

## 10. 验证、证据、风险与执行交接

每包先跑受影响最小回归；有失败先定位最小复现，再固定不可变candidate。影响auth/schema/runtime/cleanup/runner安全的实现包按根规则执行完整`bash scripts/verify.sh`和适用PG/OIDC/交付专项；不机械给每个中间编辑重跑全gate。新增suite沿既有Dataset/owner/CI/receipt与case inventory，原`tunnel`11项/`tunnel-oidc`9项及原分母保留。本文档的实际检查和未来命令区分见[Acceptance](012-ACCEPTANCE.md)。

最终实现必须：本地核心不启动KC；PG最小权限/AuthorizeAll快照与audit rollback；真实一次性KC、共享Go双应用、真实WSS与HTTP/HTTPS/流上传下载；schema/升级/整库恢复；固定Build和有证据人工preview；完整最终HEAD CI及starter-gate；独立源码review。没有CI运行/独立review不得称完成或合并通过，不自动发布。scope变化先改本计划/AC/权限/schema/预算，不靠跳过认证或修改断言换绿。

| 主要风险/待决设计 | 截止与退出条件 |
| --- | --- |
| 同入口重复登录收敛需要改变flow级jar/来源绑定 | P0定设计、P5/P6真实验证；无安全隔离/完整OIDC就阻塞SSO AC61，不接受三次为最终或共享token捷径 |
| OTP注册实际用户在无安装/无手机条件下的OTP来源尚无证明 | P0明确现实前置与支持策略，P6真实CONFIGURE_TOTP测试；fixture生成OTP不冒充用户体验，无法满足必要动作就不能启用该profile |
| 内网HTTP共享入口的canonical来源后端通路 | P0明确位置和批准通路；单应用adapter不装Starter，组合网关不能换JSON权限；前置缺失准确报告，不能新增客户DNS/PAC或第二issuer |
| 新context/jar/health抢占原WSS预算 | P0冻结最坏数值，P4/P7原冷启动/双edge/RSS/p95/慢body/长流重测；不抬原预算，失败优化或明确阻塞 |
| 旧表映射/旧程序忽略新准入状态 | P1/M1–M4离线全停/旧session失效/旧Agent能力拒绝+PG恢复演练；不改历史migration、不混跑不兼容版本 |
| 固定主题与KC升级偏差、未知refresh结果 | 支持版本矩阵/真实MFA+required action/异常协议测试；失败关闭且新flow，不能宽松fallback |
| 安装与系统服务支持被交叉构建夸大 | 首期实机Linux证明；无runner平台保留未支持，不能以ELF/PE/Mach-O存在作为可用证明 |
| 公网预览实际域名/证书权限尚未分配 | P3能管理但not-configured，P7人工公网验收需批准route；不扩用户授权范围自动改DNS/服务 |
| 健康历史失败隐匿真实诊断或泄露内网信息 | 有限码/权限/存储故障UI和指标独立；失效结果不覆盖可达/健康，历史不成为授权旁路 |

推荐后续分工是**实施包职责，不是本轮创建agent**：A负责P0/P1模型/授权/追加迁移并与B共同评审旅程；B负责P2/P3 Vue向导、安装、诊断、维护和preview，不能等后端全部做完才介入；C在P1/P2稳定后负责P4真实WSS共享契约与Go例子；D在SSO设计通过后负责P5/P6主线OIDC/受控连接器；P7由独立验证与源码review角色对同最终SHA收口。若继续单agent执行，就依P0→P1→P2→P3→P4→P5→P6→P7顺序，每包另建基于最新main的隔离分支/清晰依赖，不擅自并行或把spike直接merge。

#49需纠正“必须夜莺跨仓库实施”为本次Go示例契约；保留共享origin、完整请求与动态撤权要求。#50需把普通公网标准SSO与受限代理SSO分开设计，删除无条件免重复登录/仅discovery通过就接通的假设，保留目标独立授权。#51需补OTP注册/required action、SSO容器、安装与诊断/维护/版本升级边界，不能用DNS透传或仅token后通道替代。三issue均不在本轮修改，执行时以本文统一依赖和实际AC证据对齐。
