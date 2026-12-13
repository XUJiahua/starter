# 012 P2：应用接入、Agent 安装、指定验证与诊断

状态：开发中，不是 P2 完成或最终验收。Paseo workspace `wks_6b33cf8fd88c4177`，
`feat/tunnel-agent-onboarding`，目录 `/home/jiahua/.paseo/worktrees/11my3o3u/tunnel-agent-onboarding`。
开工重新 fetch main，实际仍为 `3b15e314eba9d75af9fdebb5ff7dd490906cfe68`。
从该 ref 创建工作区后 fast-forward 引入完整 P1 提交链至
`4dd0a22e9f571e5215aeb6d35e568c090e7f1124`；本包独立 review base 固定为 4dd。
P1 分支、worktree、final receipt 不改，不拿其通过结果充作 P2 验收。

## 范围、依赖与分包边界

本包沿 [主计划](012-tunnel-product-delivery.md) P2 / [全局 AC](012-ACCEPTANCE.md)：
从 P1 保存后继续 ACL 本机确认、构建下载/安装准备、独立凭据操作、真实注册上线、
指定连接验证准入、实际应用访问及故障恢复。新 key 不自动授予自定义角色；缺权限显示
待有权同事操作，不补 grant、重放 mutation 或重复签发材料。

工作顺序：先交付可独立开发的本机 diagnose / 注册有限错误与 ACL 建议，再完成
artifact/安装及指定准入的协议/迁移，经真实 WSS 与完整向导组合验证收口。
阶段结果不能把接口存根、Docker running、CLI version 或截图当整项 AC 通过。
必要时在 P2 内拆清晰依赖的可用增量，仍保留剩余项，不以其中一包宣称 P2 完成。

当前 CI `pull_request` 不限制 base 分支，checkout 明确使用 head SHA；选择 stacked draft PR，
base 为 `feat/tunnel-onboarding-model`（PR53），说明依赖未合并的 P1；不为推进合并 P1。
最终仍运行完整 CI/starter-gate。P1 合并后再经实际 main diff 审核是否 retarget/rebase，
不自动改旧分支或丢失依赖关系。

允许路径：`server/internal/starter/tunnel/**`、`server/cmd/starteredge/**`、
受信 config/runtime 装配、release/build metadata/安装模板、权限 Catalog 与对应显式
fixture/grants；只追加 `migrate/sql/0018_*`（当前最新0017，实际落地前再核）；
`web/src/{api/starter/tunnel.js,view/starter/tunnel/**,starter/modules/tunnel/**}`；
既有 suite/case-map/results/CI 的精确新专项登记；本 012 与维护文档。
不更换上游 module/Go/Gin/GORM/Vue/ElementPlus，不改夜莺/PoC 身份/默认安全策略。

排除 P3 健康持久历史/完整升级回退/preview 生命周期，P4 shared context，P5/P6 SSO/
受限认证代理，P8 多 Agent/远程 ACL/签名自动更新/HA。原单 Agent、独立 hostname、
host 唯一及 global16/edge8/pending16/2秒准入、≤10秒本地 lease 原预算保留。
同源安装和新 capability 没有实际通过前不宣称旧 Agent 安全兼容。

## 接缝与安全决策（设计早审后集中冻结）

父会话两轴只读早审已核对4dd代码及快照SHA `1d655300…142c7`，未运行资源/门禁；
以下合同按父反馈冻结，早审不算生产代码通过。最终实现仍需独立源码双轴 review。

- 当前 `Module.connect/currentAgent/probe/gateway` 与 `Connections.Attach` 只有机器绑定和
  在线状态，没有设备准入。机器 WSS 可在 pending 接受管理验证，但业务/监控不得使用它；
  后续普通 enable 不得绕过证明。`machineKey(agent.generation)` 会在同代重连复用，
  新验证必须使用服务端生成的 connection nonce/sequence 对应的专属 broker key，
  不能让旧 dialer 或旧结果绑定到后来连接。
- 持久 admission 是**批准的安全配置**：精确 tenant/owner/agent/generation、config
  digest、同批 Source/Build/capability、站点安全修订及全部启用应用的安全集合摘要，
  admittedAt/version。**瞬态连接证明**只在当前Module内，绑定服务端nonce/sequence；
  进行中verify断线即失败，旧网络结果不得提交到新连接。持久行不把旧nonce当授权。
  旧行不自动 approved，旧 ID/owner/目标/启停不变，表/字段及reset/grants随实际0018冻结。
- verify 开始及最后提交各用 canonical identity + live membership + 一次 AuthorizeAll
  求本动作所有键的交集；逐站点所有启用目标必须可见且有 probe 权限，不能只验可见子集。
  网络期间不持 DB 锁，最后重核 connection/generation/config/app集合/版本/授权；
  原子审计后才 admitted，审计失败回滚，未知结果先 GET status 不重放。
- 权限版本不能只比较范围或前端capabilities fingerprint。扩展identitystore现有Snapshot
  **同一条SQL投影**，取得account/tenant/member ID+version、member.assignmentVersion、
  排序role ID/version等实际版本；重建成员/撤权再授摘要均变化，超过明确上限整体拒绝、
  不截断。AuthorizeAll仍一次SQL/同Decision。该摘要仅约束本次verify开始→最终commit
  的ABA与审计，不永久绑定验证人的角色/成员/账号/浏览器会话。工程师离职不会使其他
  获准用户全部掉线；各访问者仍独立canonical+liveLease，撤准入需显式versioned动作。
- Agent config/Build/capabilities 自报用于协议/兼容绑定，不是远程硬件/主机证明。
  缺新准入 capability 的旧 Agent 必须拒绝，不宽松 fallback。现有 remotedialer
  wire/流控探针不因历史 race 风险修改；若需要 wire 变更独立论证，不放宽旧测试。
- 下载仅 operator 固定同批 bundle；拒绝请求路径/URL/跨版本选择。固定平台、真实 Go
  build info、Source/Build/protocol/capabilities/大小/SHA 必须相符；使用同一已开 fd
  验证并冻结一份严格size-bound不可变字节快照，所有下载复用，不能每请求复制、校验后
  重开路径或继续读可变inode。第一平台Linux/amd64，最多一份16MiB字节快照、下载2并发，
  超界明确不可用；SHA/平台/Build绑定后才提供。先实测原RSS预算，超预算不能抬线换绿。

### 短断线、变更、锁序与发布

- 短断线/普通同Build控制面重启保留已批准配置，丢弃连接证明。新连接先recovering/pending，
  禁业务；generation/config/安全目标集修订/批准Build与capability精确匹配时，仅对固定
  已批准目标做新连接的有界复验，成功生成新nonce证明并自动恢复，不重新安装/消费材料，
  不要求管理员每次重新接入。新/改配置、目标安全修订、换代/显式撤销需有权人员重新批准。
- 恢复调度复用现有device lease tick，无新增周期timer/无catch-up队列：全Module最多
  一个有root取消和wg join的恢复任务，原子占用容量1gate后才启动，竞争时延后；每连接
  最多每30秒一次、整个固定目标集总deadline2秒、目标≤32、逐个探测只占一个流。
  手工verify共用该容量上界，忙时429不排无限队列；所有结果最终核nonce/安全修订。
  不重放业务写，不把复验变成任意拨号。新增有界任务的实际worker/RSS/延迟须计入原门禁。
- 治理锁identitystore.Locked → site → agent → applications → admission，网络阶段零DB锁。
  不持Module/Connections mutex等待DB/网络/关闭socket。audit事务commit之后，在内存
  对当前nonce+安全修订做CAS发布；publication前已断线/换nonce则失败关闭，不绑定新连接。
  网关初查/watch/最终fence必须核同一配置批准与nonce，不能只把HasSession换成另一个bool。
- 目标集包含每个启用app的ID/tenant/owner/site/精确目标/入口等安全字段，缺全集权限整体
  拒绝，只给非秘密可移交引用；空集no_enabled_targets不产生可用证明。站点安全修订在
  app新增/删除/启停/目标及入口变化时单调推进，防改变后改回的ABA；显示version与安全
  修订分开，纯改名保留ID/代次/批准/现有流。单目标故障明确code/建议/影响整个站点，
  可修目标或由有权者停用该故障目标后重新批准；401/503只代表HTTP可达，不推断健康。
- 配置批准/瞬态绑定加入整库restore/profile reset的显式失效与事务审计，不在startup自动
  seed/reset。普通重启与整库恢复不同，不能从恢复库静默重建信任。
- 旧有效credential可停机升级同批新二进制并保留文件，进入pending管理态、显式验证；
  不能因普通二进制升级强制轮换。无新capability旧binary明确拒绝。只有材料丢失/已消费
  落盘失败/注册响应未知才先核对并显式versioned轮换、新私有路径恢复。顺序必须先完成
  下载/校验/CA/本机ACL/服务准备，再生成两分钟材料；无credential权限也能做非秘密准备。

必测竞争：commit成功但publication前断线、撤销先commit、audit rollback、旧detach迟到、
旧cleanup不删新连接、目标集/权限版本ABA、短断线恢复不复用旧nonce/不重放写入。

## 权限矩阵与 schema 影响

| 动作 | 服务端要求 |
| --- | --- |
| setup 保存/读回/编辑 | 沿 P1 同 Decision 的 sites/agents/applications read/create/update，不自动触发其余动作 |
| artifact/非秘密安装配置 | 新 `tunnel.agents.artifact` + agents.read/sites.read，当前 tenant+owner 交集 |
| 材料轮换/撤销/状态核对 | 原 credential +关联 read、expectedVersion；token 只一次返回，不进 URL/storage/log/report |
| 指定 verify | 新 agents.verify(write) + agents.read/sites.read + applications.read/probe，完整目标集合交集 |
| 详细在线诊断 | 新 applications.diagnostics(read) +应用/站点 read；普通 connect 仅有限 code/stage/关联ID |
| 本机 diagnose/安装服务 | 本地主机操作者，自己的明确规则和目标；不持人类 token、不提供远程执行/扫描/通用代理 |
| 打开应用 | 原 connect+read，另检查真实 admission/liveLease；不产生目标业务账号或管理员 |

低风险本机 diagnose 第一段无 DDL/permission 变更；准入追加迁移单独冻结，不改历史
checksum、不 AutoMigrate/HTTP seed。新增表纳入最小 runtime grants、schema readiness、
停机迁移、restore/profile/reset及回滚验收；旧证明/兼容矩阵不得由运行启动自动补齐。

## 编号 AC、实际平台与预算

全局子集 AC01–AC10、AC11–AC30、AC32（改名子集）、AC35（配置失效）、AC69/70
（本包适用门禁）；每项须按实际子检查给已测/未测，不给部分完成的整项打 Pass。
本包局部编号：P2-01应用优先可恢复向导与分权；02 ACL 建议/本机确认；03有限同源
artifact及文件安全；04独立安装/材料清理/unknown恢复；05指定连接准入与所有 race；
06本机/在线有限诊断+TLS/ACL/IP pin；07真实故障→修正→再verify→访问；08窄屏/键盘/
草稿/operation归属；09原11/9套件+完整同源门禁/清理；10原生 Linux/systemd AC22。

私有资源根 `/tmp/starter-tunnel-p2-pako_b4b`，独立 manager
`af41e66f-280a-4ce6-a37f-75deeea7bcbe`、task `starter-tunnel-p2-pako_b4b`、slots55110/55127，
owner/registry/环境为0600，state/build分离0700。初始 budget-only 已通过，沿原≥5GiB
空闲/≤8GiB scratch，不删共享 cache、P1 产物/旧证据。构建注册单份 artifact，不重复 export。
旧 human `96492117bbb04125b11d132b731e9c42` 六容器/36929、旧工作区均不操作生命周期。

平台盘点：本 host 原生 x86_64/PID1 systemd，但它是共享宿主，禁止改其全局服务；
Paseo 无登记 VM host、无 task-owned本地VM，virsh/qemu未安装。仓库 ubuntu-latest
CI 是可评估的临时独占 runner 候选，尚未实际验证原生服务生命周期。AC22 目前未执行，
不能拿 Docker/systemd-detect 或交叉编译充作通过；继续其他可做工作，不为缺平台停全包。

开发先受影响 `go test -race`、CLI/文件/TLS/故障红绿、state/lint/build及真实浏览器
定向；新 case 沿既有 inventory/map/receipt 精确登记，原 core11/OIDC9不减少。
clean pinned final 后：同源 build、显式新ownedPG的完整 `bash scripts/verify.sh`，
适用 PG 最小 grants/snapshot/restore、真实 core WSS/安装/诊断/Keycloak专项、完整
CI/starter-gate与父安排独立双轴 review。CI专项和本地各自记录，不挪用P1结果。
普通证据仅白名单/摘要；源日志/秘密私有且0600。旧本机 nested race、SSO/OTP/
受限 canonical 后端通路风险保留；本包未修复它们，也不自动 merge/deploy。

## 开发进展（不计最终验收）

已实施低风险 `starteredge diagnose` 与原 RegisterObserved 有限 CLI 输出；不读运行凭据，
复用 Policy 的 DNS/ACL 判定并 pin 同一次解析集；本机 target 与 control 预检严格区分，
control匿名401不声称WSS在线，HTTP401/503不声称业务健康。默认无地址/正文/原异常，
显式local details最多8答案，总截止5秒/响应头8193字节，取消关闭并join自己的socket。
CLI/本机实际HTTP/TLS、错误CA/hostname、混合ACL拨号前拒绝、无重解析、无redirect/
凭据、过大header、取消/已过deadline与有限详情定向 `go test -race` 已通过；edge/CLI
完整两包也通过。开发日志在本任务root，尚未冻结最终source/build，不计P2最终门禁。
最早新测试的语法/未定义API编译红仅表示测试准备/能力尚不存在，不宣称产品故障复现。
后续仍需准入/wire/schema/安装/完整UI与真实WSS、平台专项及最终完整验证。

已落地 `Decision.AuthorityVersion()`：现有Snapshot同SQL投影account/tenant/member/
assignment实际版本和全部分配角色（含disabled）的ID/version；disabled角色仍不授权限。
排序摘要包括原required keys及权限行，不另查DB；capture上限128角色/4096行/64键，
超界返回明确错误、不截断生成摘要，普通union/intersection授权保持原语义。
SQLite定向race已覆盖相同有效范围下账号/租户/role/assignment版本变化、成员重建、
disabled角色版本和超界捕获；PG barrier及完整身份/真实KC仍待最终适用验证。
一次真实TCP成功后TLS失败被误分TCP的开发负例已红→绿修正，只在新diagnose路径分层，
不修改既有WSS探针/断言。当前尚无admission迁移或线上可用证明。
