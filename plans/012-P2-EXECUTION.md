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
受信 config/runtime 装配（含config/starter_tunnel.go）、release/build metadata/安装模板、
cmd/starterctl的限定build-stamp/owner-permission离线入口、权限 Catalog 与对应显式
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
不修改既有WSS探针/断言。当前已开发0018追加迁移：旧sites安全修订=1、app.routingRevision从旧version精确映射，
新增私有agent_approvals不seed批准；旧ID/owner/目标/启停/有效凭据/代次与历史ledger保持。
SQLite真实升级及schema/onboarding定向检查通过，PG最小grants/恢复仍待实测。

当前wire扩展只增加`Server.ServeHTTPWithHeaders`，旧ServeHTTP等价nil委托；固定protocol/
认证仍先于Upgrade。Gorilla1.5.3的[固定源码](https://github.com/gorilla/websocket/blob/v1.5.3/server.go#L210)
只发送显式responseHeader，因此不能靠w.Header或预先GET证明实际101兼容。Module只从
私有可信连接ctx生成≤2048字节ACK，Agent校验唯一/格式/同批兼容字段；服务端新nonce
客户端没有预知值、不加challenge。nonce陈旧/错绑由当前连接/最终CAS拒绝，ACK不是admit。
所有下载/运行元数据均是兼容声明，不是硬件远程证明。准入运行先准备显式CA bundle
绝对路径（可为系统正常根证书包的拷贝），同一次读取生成TLS pool和CA摘要；不改全局
信任库，不降低CA/SNI/hostname，register与本机diagnose原独立语义保留。

安全配置与显示版本已分离：app安全变更推进站点safetyRevision和自身routingRevision，
纯改名仅推进显示version。现有gateway表application_version列明确改存routingRevision，
0018映射保留旧票据字段值；目标变化拒绝旧票据，改名保留票据/会话。所有人类安全写入
复用identitystore.Locked治理锁后再锁父/子行。创建目标提交后也发站点失效事件，所以
原audit rollback测试以成功创建后的事件数作为baseline，失败事务不得产生额外事件，
同时增加安全修订回滚断言。原真实queued反例改为实际disable→拒绝旧请求→显式enable+
新verify，保留全局16/edge8/原等待与不拨号断言；纯改名已不应冒充安全变更。

新verify仅收agentVersion/approvalVersion，服务端固定完整启用目标集；缺全集read/probe
整体拒绝，不返回其他owner细节。显式unapprove复用agents.verify+agent/site read，
不额外要求credential或probe；新增动作在Catalog声明。版本/全集/真实授权版本在网络前
和提交前重新核对，audit失败不持久化、不发布；验证者之后离职不撤销配置批准。
profile reset保留有效机器凭据但失效批准，整库reset同时撤机器凭据，两者均离线审计。
既有owner角色的新key不在HTTP/startup自动补齐：已实现限定这三个key的显式离线
`tunnel-owner-permission-plan/apply -tenant <id>`，apply需ack-stopped和精确plan-sha256，
只给选中tenant既有builtin owner补missing key（已有低范围不扩大），角色version和同事务
审计；自定义角色不自动获权。定向rollback/旧计划/跨tenant拒绝已过（5.972s），PG待测。

开发日志归属本包私有root：approval事务5项定向race已过（14.031s）；真实TLS ACK、
错误protocol/缺失重复ACK与ConfigDigest定向race已过；Module实际注册→nonce WSS→
显式verify→gateway/SSE/WSS/原role撤权及standalone publication原测试定向race过
（46.025s）。这些不是最终冻结候选或隔离browser/PG/原生systemd/完整门禁通过。
新完整Module旧入口/坏capability/protocol/Agent自选nonce拒绝及短断线恢复实测已过
（9.920s），实际SQLite COMMIT后publication前断线与撤销先commit的真实WSS竞争已过
（6.500s）。继续补迟到安全事件保护：Change携带提交时site安全修订，旧事件不清较新
proof/连接；站点teardown以完整connection binding比较，不能拿同代generation删后来
nonce。针对actualModule/事务/新迟到事件的集中定向race过（71.210s）。普通restart可恢复，
已批准配置不绑定原工程师账号；角色/目标变化过程中并不重放写入。

授权摘要普通调用开销做了最小基准：128roles×5keys，100x本机同工具链/硬件开发对照
从约5.636ms/2,433,005 B/2604 alloc降为0.673ms/60,810 B/23 alloc；只是摘要函数，
不冒充真实SQL/全负载RSS门禁。保留全部实际版本和permission行、同SQL、逻辑capture
上限；重复identity字段只编码一次。真实governance SetAssignments撤权再授、成员暂停/
恢复与原access/edge/CLI整体race通过（12.989/1.427/1.028s）；PG/真实KC待测。

安装准备/registration GET已提供实际可用后端：准备不依赖credential/probe，不解析内网
DNS，不给DNS目标默认宽CIDR，必须本机明确批准；材料核对仅返回state/version/
generation/expiry，不重发token。缺credential只显示交接，未创建新机器秘密。定向race
（8.347s）过；向导UI和真实browser尚待接通，不能把此接口当完成P2。

仍需安装服务/真实向导、Linux/systemd/适用专项及最终验收。准备工作目录/编译失败日志只记环境或开发
准备，不算业务故障证据；旧nested本机race仍单列未明。


### 同批下载身份与不可变快照的集中决定

唯一格式`starter-edge-artifact/v1`，固定文件starteredge，单份≤16MiB精确容量字节快照，
最多2并发下载、15秒上限（继承更短请求截止），root取消关闭并join该请求前端。root路径
只在operator可信配置`agent-bundle-directory`选择；绝对普通路径、逐级无symlink、
root/文件不准group/other写。descriptor≤4096字节，binary仅同一fd读入一次，之后不重开
源inode、不每请求复制。运行构造可缺bundle而报告准备不可用；显式配置错误则fail closed。
生产默认tunnel仍关闭。普通授权、实例选择或HTTP请求不能选择path/URL/release/platform。

开发原始红例分类分开：TempDir默认group-write是fixture权限前置；修成0700后实际ELF/
Go平台/模块/toolchain/大小/SHA均正常，但`-trimpath`省略了`-ldflags`，真实加载仍红。
[Go1.27.2固定源码](https://github.com/golang/go/blob/go1.27.2/src/cmd/go/internal/load/pkg.go#L2311)
确认该语义。保留trimpath，不执行待检binary，不做缺ldflags就跳过校验的fallback。

ReleaseStamp=`STARTER-EDGE-ARTIFACT-IDENTITY/v1:` + SHA256(Info固定字段顺序Go JSON) +
`:END-STARTER-EDGE-ARTIFACT`，Info顺序为revision/sourceHash/buildId/goos/goarch/
protocol/capability。唯一Go encoder并有固定v1 golden；`starterctl agent-build-stamp`
（无DB访问）供主release builder及fixture共用，经ldflags注入，不改冻结源码，不生成
计入sourceHash的新源文件，避免身份循环。Current用stamp核原编译三值及实际runtime平台；
inspector在可信descriptor SHA通过后的同一快照上核ELF、实际GoInfo平台/toolchain/
command/module/trimpath及完整marker，缺失/错身份/多个完整marker（含另一身份）拒绝。
标记只是固定同批兼容声明；信任来自受信release manifest与精确binary SHA，非签名/
attestation。下载request不提供expected metadata。runtime/fixture必须使用同批构建值。

真实native开发二进制回归已对齐build formatter→编译后Current→静态inspector，涵盖旧
binary换sidecar、缺失/重复/错marker、错误声明/大小/SHA、symlink和同inode后改写：
`agent-artifact-builder-current-inspector-result.log`为3包定向绿（3.997/1.021/1.055s），
先前CLI formatter多余完成footer红也保留、已修正单行输出。只有这个已知受控源码构建
并通过静态校验后的fixture为核Current运行version；下载loader/HTTP路径从不执行binary。
主发布新增descriptor并把同批bundle复制进控制容器，受管artifact验收与安装专项仍需
继续适配/实际运行；本段不充作当前Source冻结、OS实机或最终门禁通过。

父已认可此最小stamp方向（只读早期核对非代码验收）。最终review清单增加整个
formatter/release/fixture/Current/static inspector/配置目录/下载取消链，继续保留原P1/
nestedrace/strictfixture和旧人工preview证据归属，不改其源码和资源。


### 安装助手与接入 UI 的实施接缝（开发中）

允许改动增加 `tunnel/edgeservice`、`cmd/starteredge/service.go` 和本页既有向导：有限本机
CLI，不新增daemon/manager/远程执行接口；`service-install/status/register/start/stop/restart/
uninstall/clean-preparation` 仅首期Ubuntu24.04 Linux/amd64、root与实际systemd前置。路径
由canonical agent UUID/slot UUID生成；专用低权UID运行Agent。安装先验证当前执行文件的
不可变快照、受信SHA与同批stamp，再准备root只写的binary/config/CA slot和专用700状态
目录；原子发布unit，完成仍未注册/未启动。新材料在这些准备之后单独签发，register只
执行一次，响应不明先核对，不自动重放。正常升级保留已绑定agent的有效600凭据；新私有
credential文件名用于显式恢复，不能覆盖原文件。卸载unit保留UID/凭据/slot，不自动擦除。

≤2保留slot、不加无限重试或后台worker；准备marker先写、有限状态返回slot引用。只读
status在没有已发布unit时返回至多2个已确认marker引用；清理必须明确slot、unit停止且
不能是已发布slot，先验证全部≤5个固定普通root文件再逐个删，marker最后，不使用
RemoveAll、不碰私有state/凭据/其他用户。未知项拒绝并交本机人工核对。文件及发布目录
fsync；操作使用实例flock且有限deadline。原生安装能力尚未实机通过，不把本机纯模板/
临时文件单测或Docker视为AC22成功。独占Ubuntu runner后续核MainPID、真实WSS/业务、
重启保留凭据与exact cleanup。共享宿主没有运行systemctl或useradd。

本机开发 `install-identity-targeted.log`：edgeservice/meta/artifact/starteredge race均过
（1.024/1.018/5.297/1.029s），包含实际受控binary和formatter/Current/inspector/self fd
一致性、错误SHA、marker/平台/原字段边界；不是冻结Source/Build或最终门禁。
`readonly-diagnostics-development.log`：实际WSS只读有限诊断且无credential/probe/verify
权限，503可达而health未判定，不授准入；3.643s通过。UI仍待真实browser，lint不当验收。

前端沿既有session epoch/page loader，并单独持有operation身份与AbortController；准备
CIDR草稿不因背景读取adopt覆盖，导航/权限变化清材料。页面三步可以返回，未确认本机
准备不能签发材料。HTTP浏览器没有WebCrypto时明确要求本机受信SHA校验，不谎称浏览器
已校验；服务端下载字节仍来自已验不可变快照。原P1与旧preview/strict证据不变。


下载定向开发红例已精确分类：新fixture受本机umask影响生成0775，加载器按原规则拒绝，
并非HTTP实现缺陷；fixture显式chmod0755。随后取消测试原oracle只看Get响应头，把正文
未完成误认为成功，已改为完整正文传输/大小与状态判定（不修改产品/容量/超时）。
`agent-download-development-body-oracle.log`实际HTTP成功SHA、未登录/foreign owner/tenant/
撤权/Range/query拒绝、2并发/第3拒绝、Drain取消和join通过4.371s；原红和有限权限
discriminator保留，DEBUG代码已移除。安装/身份/准备的集中开发race9包通过，其中无
匹配测试的runtime/ctl仅编译，不冒称专项执行；日志onboarding-delivery-consolidated-development。
Node descriptor身份/大小/SHA/toolchain及固定control-only只读bundle mount负例已过；
新bundle进入控制面RSS实测仍待strictfixture。原11/9分母不改，seed只增加一次明确verify，
reconnect原断言按“同安全配置自动恢复、换代手工verify”观察admitted，不重放mutation。

早期P2浏览器/预览准备：原budget-only与现有固定image依赖检查通过，未降低5GiB/8GiB。
尚未启动新环境；优先复用现有有限core topology与受管单份artifact，不能把旧spike地址
当本包preview。尚未完成原生systemd、实际管理页面/下载/材料恢复/故障闭环，仍属开发。


启动前预算再次核对：`budget-before-preview-build.log` exit1，persistent可用空间低于原
5GiB门槛；本次0artifact build/0fixture/0browser，未重试、降线或清共享cache/旧资源。
已准备源码中的原UI case续段：真实下载hash/本机有限diagnose/明确准备确认/一次材料/
私有CLI注册/指定连接verify/diagnostics/真实gateway读取，仍为原case及180秒，不扩分母，
尚未执行。容器注册与同批下载不算原生systemd；完整ACL拒绝→本机修正闭环仍待实测。
fixture只显式给writer新artifact/verify/diagnostics和reader独立diagnostics，connector
仍仅原connect权限，不把产品新key自动注入任何真实角色。新控制面只读挂载固定两个
bundle文件，原材料隔离与Build哈希校验保留。旧human allocation与P1工作区未改变。


### 独占原生 CI 接缝（实现待执行）

现有CI新增固定`agent-native` / ubuntu-24.04原生job，复用release同批artifact、preview
资源预算与既有owner/安全证据接口，加入完整inventory/requires/requisite gate；不新增
manager或放宽partial语义。普通Go检查显式skip此原生case，skip不能满足专项receipt。
调用仅GitHub-hosted非root测试进程，有限sudo子命令执行同批已静态验真的starteredge，
测试前记录allocation/manager/agent UUID并拒绝既有unit/目录/账号。共享宿主永不执行。

定向内容是实际Module+canonical临时身份/SQLite控制fixture，正常TLS/同批binary：先
非秘密服务准备，再签发一次材料，低权注册/真实systemd MainPID+Uid/NoNewPrivs/WSS；
故意本机ACL拒绝→verify pending且无业务GET→本机有限diagnose→明确stop/同批新slot
修正ACL/保留有效凭据→verify→实际gateway读→restart新PID/nonce自动复验/代次与版本
未变。此原生case不替代完整Starter/PG/真实browser/OIDC专项。原来模块级fixture仅增加
可选择同批Build与“尚未签发材料”的构造，原定向用默认真实注册路径不变。

cleanup只经exact unit卸载、固定slot clean、一个已知私有credential文件、empty rmdir与
专用账号/组；不RemoveAll、不碰未知数据。失败保留failed/unconfirmed，不把VM丢弃算
cleanup成功。普通报告固定有限字段/7阶段、Source/Build/owner绑定，实际Go JSON必须
恰好执行一次本case与package pass，无skip/retry/额外case，raw只私有hash引用。原生job
尚未运行，当前只编译并skip；receipt guard有独立成功及错Source/Build/owner/cleanup/
stage/skip/retry边界单测，不算AC22已通过。

GitHub官方[runner约定](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)
说明标准ubuntu-24.04为独立VM且Linux提供sudo；仍必须在job实测PID1/OS/root门禁，文档
不能代替实际系统服务证据。所有本机环境预算失败、原CI/P1/nested race归属保持。


原生接缝有限检查：native receipt/完整CI graph原回归14项通过；本机native Go case明确
skip只计编译，未执行sudo/服务/用户变更。共享真实Module fixture新增Build/延后材料
入口后，实际TLS握手、指定撤销竞争、短断线恢复三项定向race通过12.792s；不替代原生
安装证据。root助手子进程环境固定本机PATH/LC_ALL，不继承代理/替代systemd bus/loader
变量，纯构造负例不运行命令。原生专项还核实际UID/GID/NoNewPrivs/零CapEff、unit enable
生成的唯一wants链接清除；最终独立review须覆盖这些root路径/发布/精确清理与证据guard。

资源仍阻塞新受管build/fixture/browser。需要在持久state及独立build盘各满足原≥5GiB
可用（同根盘需运行各stage仍保留该余量），build scratch自身≤8GiB；不是新增固定磁盘
预算。P2私有root只有KiB级元数据/日志，无可清GiB产物；/dev/shm不能用于持久state，
不搬tmpfs绕过stateBudget。没有明确资源变化不重复预算/构建。最终本地完整verify/显式
owned PG/适用专项未执行，CI也尚未推送；不能把后续CI当作本地完整结果。


本轮集中实现将以本地开发checkpoint保留（不是最终验收candidate、不push/触发CI）：
包含准入/恢复、0018/授权实际版本、同批formatter→release→不可变snapshot→下载、有限
root service CLI、三步向导与原UI case续段、独占原生job接缝。Source/Build最终身份尚未
生成受管artifact。普通检查与原native挂钩的source/vet/lint/格式已做，browser/systemd/
完整本地/PG/全CI缺口保持，旧nested本机race未明。无新fixture/后台进程资源需停止；
Go/Node局部临时fixture已自行清理；本任务0700 root保留0600日志和失败证据。后续从此
checkpoint继续反馈，不把其当P2通过或P0–P7完成。


## 385 checkpoint 独立双轴 review 集中修复

父汇总原Standards/Spec对4dd..385只读源码审查：R1迟到撤准入回调未绑定已commit批准
修订，会清新proof/取消新长流；R2下载与credential互补人员无法显式确认他人准备并
继续材料；R3完整目标失败仅有限code无失败app引用，当前setup正常时诊断错目标。
本轮只修这三项；对应版本fencing/审计与P2-01/04、AC12、P2-07/完整目标故障闭环。
不改agent停用/换代、第三方旧探针、原11+9/180秒/预算或P1。schema无新增DDL；原
canonical/逐动作权限和事务审计不变，失败引用不授diagnostics/read或暴露地址。

先真实SQLite提交顺序/实际WSS+长流barrier红→绿，绑定撤准入commit的agent/generation/
approval修订，保留旧批准流真实终止；新批准与新流不受迟到事件影响。R2补互补真实
persona来源及原UI case回归；R3补A正常/B故障引用、独立diagnostics授权和修正/有权停用
后完整重验。UI新增真实browser未执行仍明确待运行，不用静态测试充作browser。
本轮命令只相关Go/race/vet、Node安全/语法与UI lint；不全gate/push/新资源/反复budget。
集中修复后单一clean增量；可规划既有ci-lanes: agent-native,tunnel，仅供review通过后
诊断，依赖release由原resolveJobs补齐；当前不触发CI，不是合并证据。


### 三项集中修复结果与证据归属（待增量复审）

R1：revoke在同事务审计成功后，由service既有OnChange交付精确agent/site/generation与
已commit approvalRevision事件，不再借application/siteRevision0作通配。活动请求记录
捕获的approvalVersion，只终止该代旧批准流；连接单独单调approval floor拒绝旧发布，
不推进通用配置fence误伤后来commit/publication，不清较新proof。设备停用/换代不改。
实际TLS/WSS/旧与新长流、真实SQLite COMMIT后barrier：原385红为“late withdrawal
 erased newer committed connection proof”（3.077s），修复后旧流终止而新流实际继续，
定向绿4.045s。另测错site/gen、重复迟到事件、旧publication、后来commit未publication
及audit rollback不通知/持久状态回滚；原in-flight withdrawal与commit-before-publication
竞争回归保留。不是只比较内存字段或修改第三方协议探针。

R2：明确准备确认移出artifact分支，credential人员可确认本人/有权同事已完成准备，
默认未勾选、不持久化、不自动grant/发材料。新增core-only preparer/registrar有限真实
persona，均仅关联tenant read加一个独立artifact/credential key，无owner/CRUD/probe/
verify/connect；只原UI case用时显式私有fixture治理再真实密码登录，不增加其他case
开户负担或OIDC realm人员。服务级两位真实本地Principal经正式角色/分配验证互补权限；
真实browser代码断言准备人不能rotate、凭据人不能下载、准备未确认不发材料，确认后
签发并私有CLI注册，再换有权验证者继续；未运行，不把服务测试当browser通过。

R3：完整read/probe检查之后才返回失败applicationId与固定nextAction，不返回地址/IP/
原异常；未登录/无全集权限仍整体拒绝，diagnostics另查权。UI不再把B失败诊断成setup A：
重新按现有application GET查当前可见owner/title以显示动作，diagnostic endpoint独立
canonical+read+diagnostics；不可见/缺权限只交接失败UUID，不fallback到A。实际WSS测试
A健康/B本机ACL拒绝，原385红为缺失败B引用（2.677s），修复后明确B、缺diag拒绝、显式
有权停用B后完整集准入、撤probe后无引用泄露。原UI case续段加入实际B故障→B诊断→
明确停用→完整重验，原11+9及180秒不变，browser未运行。

开发过程另保留review-r3-green.log一次“first target not actually healthy”前置失败，
该次未记录code/stage，不能归因于本次需求或伪称根因已修复；增加有限code/stage/
capacity区分字段后的最小诊断同例通过，随后三项集中定向race9.384s、含audit/既有
竞争/完整集与互补权限的受影响race44.746s均通过，未放宽deadline/重试断言。后续若
现场重现按已有有限字段定位，原失败保留不覆盖。此记录与旧nested本机race分别归属。

实际命令：`go -C server test -race ./internal/starter/tunnel -run`限本节AgentApproval/
ApprovalWithdrawalFloor/ModuleDelayedWithdrawal/ExplicitWithdrawal/CommittedApproval/
VerificationReferences/PreparationAndCredentialHandoff/DelayedSafetyChange；相关包vet、
Node语法/原profile与attribution回归、修改Vue/API的eslint通过（详私有logs/review-*）。
本机未重核budget、未创建受管build/fixture/browser/native/PG、未全gate/CI。Go/Node
局部临时fixture均自身清理，日志/原红证据保留0600。旧P1及human preview不操作。
后续新固定提交规划`ci-lanes: agent-native,tunnel`，原resolveJobs给release/tunnel/
agent-native；当前不push，先由父安排385..新HEAD增量复审，partial仍非merge证据。


## 5e6 首轮 partial CI 的 release 反馈缺口与修复范围

独立源码复审4dd..385及385..5e6通过仅代表源码。5e6固定SourceHash为
8811d276591abffaad80bab3f90eccf8c2b3146d2570e4412c21332bba3c7414。
Draft PR54以feat/tunnel-onboarding-model为base，依赖未合并PR53；main仍3b15e31。
唯一诊断run49124108638 attempt1实际选择release/tunnel/agent-native；release首次
build失败，tunnel和native依赖skip，partial gate失败，不是运行验收。install/lint命令
已完成，有限错误只知bash release脚本exit1。stdout重定向预建的release-result.json
为零字节，不是provenance；私有raw build.log未上传且runner销毁，不能补读旧现场。
release cleanup action成功/owned tmpfs清理成功，无Dataset或native资源分配。

本次反馈建设只改既有release脚本、build/preview报告接缝、相应CI结果落盘接线及定向
Node/脚本安全回归。scope为固定phase和真实exit/Source/Build/cleanup有限记录，失败
仍有非空普通provenance；不发布raw日志、源码行、任意stderr、命令参数、env、URL、
绝对路径或认证材料。编译器位置本轮不投影，避免未验证的宽泛redactor。phase/记录
不可参与通过、重试、分母或CI选择；观察失败不掩盖原错误。权限/schema/DDL零变更，
生产auth/router/root服务、11+9/180秒/原预算/required jobs均不变。新增记录保留原5e6
失败和清理归属，不能把观测stub当真实release、browser或native通过。

最小反馈：实际OnboardingSteps.vue经Vue公开SFC compiler内存解析/脚本/模板编译通过，
无生成文件；未复现旧CI构建错误，不能据此归因。按diagnosing-bugs Phase1继续补缺失
现场，不先列静态因果故事。开发验证只定向Node故障注入/私有文件权限/白名单/退出
保持与脚本语法/接线；不重核预算、不受管build/PG/browser/native/完整local，也不再
触发CI。固定新观测checkpoint后由父安排增量review，之后才能再取一轮真实现场。
最终本地与完整CI要求未豁免；旧R3首次健康前置未知、旧nested本机race单独保持。


### e5b release 有限观测实现与定向结果（非原失败修复）

既有build.finish为每次尝试分配私有0600 phase文件，固定脚本只追加14个已编号顺序的
phase/exitCode；包含source/output、Vite、嵌入资产、ctl、stamp、各Go目标、descriptor、
advanced-check、封装/licenses/fixtures与manifest/hash。只接受完整允许字段、顺序前缀
和最后非零exit，最多14条/8KiB；同fd O_NOFOLLOW有限读取，坏/缺记录不影响构建判定。
脚本EXIT trap保持原exit，写记录失败不阻断构建。build.finish另记录install/lint/script/
artifact-check，仍原命令顺序/预算/hash验收，错误对象与exit不替换；原失败优先保留，
cleanup失败额外标记，不能被观测写入失败掩盖。没有新增自动重试/宽松fallback。

preview build/replay新增显式--report新路径，沿现有JSON writer私有0600原子落盘；
失败也输出一个有限结果，不再用stdout重定向预建空provenance。报告是原有CI上传
release-result/replay-result，不加job/selector/runner或报告管理器。公开字段仅
starter-release-build/v1、passed/failed、已接受source.commit/sourceHash、实际buildId、
允许manager phase/child exit、允许script记录、cleanup。未freeze时source为null，
未分配buildId为null；cleanup只表示本次owned build scratch，不冒充后续CI清理。
原错误/stack/raw日志不公开，报告发布失败仅reportWritten=false，不改变原exit。
缺/坏phase仍可构建成功（不是验收绕过，只是观测不参与验收）；replay hash比较原样。

真实脚本最早源码校验的固定python stub exit37：无phase时原回归红（JSON缺记录），
加入phase后绿，exit仍37，任意模拟stderr不发布。这只证明观测缺口红绿，不复现5e6
release根因。额外shell固定阶段exit23/47/89及不可写记录路径保持原exit；现有finish
命令seam固定stub覆盖install/lint/script失败、准确Source/Build/cleanup；缺/坏记录的
成功命令仍绿，错误cleanup不删foreign scratch且不掩盖primary；CLI预检查实际拒绝
错误commit、非空0600失败artifact，已存在/symlink/checkout路径拒绝、不覆旧报告。
任意字符串/路径/额外字段/乱序/重复/容量/权限负例均fail closed，不输出原文。

命令：node --test scripts/release-evidence.test.mjs（9项绿）；定向ci-lanes与
ci-suite-evidence原回归绿（详私有logs/release-observer-ci-safety.log）。受影响Node
聚合实际119通过/1因磁盘前置拒绝：原keyless CI setup测试意外实际调用stateBudget，
本次1次检查未过、0managed build/fixture；不重复该测试或预算。不是120项全绿。
此前shell测试在本机bash启动文件PS1未定义前置失败，改测试用--noprofile/--norc后
观察隔离，未改生产shell环境。JS/bash语法与diff检查通过。未运行原生/browser/PG/
full-local/新CI；未新增受管资源，定向test私有TempDir/子进程自清理。

此观测增量固定后先独立review再按原partial授权取现场，不push当前开发中状态。
原5e6/唯一run49124108638的failure、0core/0native和cleanup证据保留在本任务私有
reports/diagnostic-ci-49124108638；本次stub/Node来源独立，不覆盖原现场。R3健康
前置未知与旧nested本机race均不因观测代码或后续CI绿自动关闭。


### e5b 独立增量复审 R4：原子 no-replace 发布

两轴独立复审实际并发调用publishReleaseReport，发现不存在预读后core.write的rename
可覆盖另一个已成功报告，串行9项测试未覆盖。R4确认是同attempt Source/Build归属
与explicit-new-file合同缺陷；不是5e6原release错误根因。本轮只改该发布接缝：
同目录本次独占创建0600临时文件，完整写入/关闭后以原子no-replace link发布，碰撞
false，只清本次创建的临时名字，不删除winner/已存在普通文件/symlink或外来路径。
不改通用core.write覆盖语义、14phase/8KiB投影、CI接线/footer/预算/hash/replay、
permission/schema或产品行为。先真实函数并发不同Source/Build回归红再绿，核恰一
true与winner完整字节/模式、不覆盖/无残留、原error/exit保持。只跑release evidence/
安全Node与语法/diff，不运行budget聚合/build/fullgate/CI。集中固定clean后父再安排
e5b..新HEAD独立复查，未通过前不push。原119通过+1环境拒绝、5e6根因未知/R3首次
健康前置/旧nested分别保持，P1与旧human预览不动。


R4实际红：`node --test --test-name-pattern='concurrent different-attempt publication'
scripts/release-evidence.test.mjs`在e5b函数上观察2个true而非1（私有
release-publish-r4-red.log，exit1）。修后同命令绿，2/4路不同Source/Build/exit均只
一true；完整JSON精确属于该winner，600/nlink1，无本次临时残留。随后碰撞都false，
原winner inode/字节/模式不变；既有640普通文件、symlink及相同前缀foreign临时文件
均保留原inode/字节/模式，不误清理。只在独占创建成功后登记本次temporary，先
写完关闭再link，不用rename、不依赖“不存在”预读，不改core.write。

受影响命令 `node --test scripts/release-evidence.test.mjs scripts/ci-lanes.test.mjs
scripts/ci-suite-evidence.test.mjs` 77/77绿（10项release含新增并发+67原安全），
仍覆盖原phase/缺记录/原异常exit/CLI失败报告；JS语法和diffcheck绿。无budget聚合/
受管build/browser/native/PG/full-local/新CI，无新受管资源；私有test TempDir与
子进程随teardown清理，原red/green日志0600保留。最终固定source与日志SHA置于本任务
外部receipt；不把本次绿称为原5e6 release根因修复，等待本增量独立复审。


### fe632 唯一 partial 的实际 Vite 反馈增量范围

run49127339673 attempt1/head fe632唯一push后release失败；新普通报告553字节/0600，
source-output0→vite1，manager release-script exit1，scratch removed，CI cleanup action
及有限cleanup成功；replay/tunnel/native均skip，不计运行通过，partial gate红。实际
CI SourceHash 2abfd1dab30bc37ce8b526c8fe6beba410e22bb4ece8a44c6d752d13a02c798e，
Build b7c4dd76-b7eb-4691-b8f5-c6e6f685cbea。它与本地8ecd指纹只存在文件模式差异：
仅将1083文件mode按Git tree归一化后hash精确相等，未修改checkout。两种实际身份分别
保留。完整receipt为任务私有reports/diagnostic-ci-49127339673/summary.json。

原module/branding validators、3改动SFC生产模式内存compiler、严格5文件/4模块的
有界链接检查均本地通过；无full-app输出，不是原错误复现或完整配置通过。按父纠偏
停止扩大子图/静态猜测；5e6与fe632具体构建根因仍未知，不改auth/UI假设换绿。

本次只补实际受管Vite/Rolldown buildEnd/renderError结构化错误观测，不改原
production mode/plugins顺序/alias/target/build命令/exit/write/hash。追加的opt-in
observer只读取实际错误结构并写本attempt私有有限文件，无transform/resolve/output
修改，无logger消息解析；未启用受管环境时是false。官方接口见
https://rolldown.rs/reference/Interface.Plugin#buildend 与同页renderError、
https://rolldown.rs/reference/Interface.RolldownError。不能让hook抛出改变原异常。

有限schema扩展既有release报告可选compiler：state=recorded/missing/invalid，
records至多4条，每条hook=build-end/render-error，category仅parse/missing-export/
unresolved-import/plugin/syntax/vue/css/unclassified，file仅冻结source.files中web下
允许源码路径或null，line/column仅有实际loc且类型/界限有效时记录，否则null；
truncated为布尔。私有文件≤8KiB、0600/O_NOFOLLOW，绑定原Source/Build；metadata读取
≤2MiB且库存摘要须等于原sourceHash。候选路径限制长度/控制字符/绝对根/无URL、
反斜杠、百分号编码、父目录穿越，Vue内部query仅丢弃不发布；缺位置不从message/
stack/source行推断。普通报告重新检查inventory/identity，无自由文本/原stderr输出。
无DDL/permission变化，不新增报告平台/manager，不改14phase/R4 no-replace/预算/
分母/CI接线或选择。

开发仅安全投影、故障注入和小型一次性编译器fixture验证hook确实接收原异常（不是
对原应用的替代失败/成功），无本地fullapp/release/预算/CI。固定增量先交父独立复查，
之后才能再取唯一现场。原cleanup/原异常exit必须保留，观测失败仅有限缺记录。P1与
旧human、R3健康前置未知/old nested与两次不同head构建失败分别保持。


实现采用独立无transform的Node-only observer并仅追加到原plugins末尾，未配置环境时
返回false。只在configResolved核私有source metadata/hash及同attempt输出路径，
buildEnd/renderError无异常时不写；捕获异常中最多4个结构化项/有限cause，不访问
message/stack/frame，不解析stderr。私有记录首先写入wx/0600 attempt文件，已存在
不覆盖；manager在原child终止及scratch清理后核Source/Build、库存和字段，再合入
既有普通report.compiler。原完整source库存只在Node错误对象的releaseSource私有
上下文传递以便最终投影复核，不进ordinary source字段。R4原子no-replace发布不改。
配置加载/前置validators/hook前失败可能仍missing，本增量不伪称覆盖该阶段或推断
位置；未知类别保持unclassified，未提供坐标保持null。

定向真实小fixture通过现有Vite API制造已标记parse故障（不是原应用失败复现）：
实际hook记录parse/web/src/broken.js/line1/column21；observer关闭、启用、输出不可写
三个分支的编译都失败且无dist，观测未改原失败。纯Node投影/库存hash与身份绑定、
额外字段/路径/任意文本/getter/容量/类型/权限/symlink与缺记录、原finish异常对象
及exit41/scratch清理后ordinary投影均验证；原R4竞争与14phase回归保持。临时测试
fixture teardown曾因对目录使用rm而报EISDIR，已改只删除本次空目录rmdir；不是
产品/编译器失败。最终冻结后命令/分母与日志hash置于任务外部receipt。无新本地
预算/fullapp/release/browser/native/PG/新CI；原fe632结果与5e6/R3/nested均分开保留。


本增量开发收口：`node --test scripts/release-evidence.test.mjs
scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs`82/82通过；
`node --test tests/unit/release-diagnostics.test.js`（cwd web）1/1通过，真实故障fixture
明确不算原release红复现。修改JS语法、Vite config/新unit的eslint及diff检查通过。
原14phase/原exit41/无记录不变判定/R4并发原子发布仍在相同定向Node分母内。
不执行预算聚合、不push、无新CI；固定此源码checkpoint后仅交父安排fe632..新HEAD
独立增量复查，不能宣称P2或原始构建故障已修复。


## 恢复本地真实构建：CIDR pattern 被误抽取为 CSS

用户提供可用空间后，原budget-only/完整setup通过，原5GiB/8GiB不变。用已有
checkoutSource在本任务root创建独占detached clean副本b610a6a7-8b63-407a-be60-0826484df008，
仅副本按Git tree mode规范化，SourceHash精确49863743438d51edd2d40d9fdcca7c5c456aacf70fffaa5071a49d2682c0d73d。
固定d682的一次原受管build分配Build d3a86129-0fac-4648-a5cd-5d864807607c，失败signal
与CI一致source-output0/vite1/compiler missing，scratch removed。原私有rawlog保留
0700/0600，不export；本机记录证明两个validator完成、Vite已启动，首个实际错误
来自vite:css-post/Lightning CSS的SyntaxError（Semicolon），不能把同一结论追溯
到已丢rawlog的历史CI。工具Node24.22.0、Go1.27.2、pnpm10.34.8；没有全局升级。

最小真实红：现有UnoCSS配置generate当前OnboardingSteps.vue后，用同依赖
Lightning CSS transform/minify即报错；其他两个SFC、独立tunnel.css通过。再缩到
单个13字符token仍红，位置OnboardingSteps.vue:25的CIDR input pattern（更正此前
“说明文字”暂判）；空输入与另一个token绿。输入原生pattern的含冒号字符类被
UnoCSS当作任意CSS属性，生成非法声明。最小对照只将该冒号HTML entity编码，
Vue parser解码所得pattern字节完全相同，而生成CSS优化通过；不改变浏览器限制。

可证伪排序：H1 pattern的非class文本被误抽取，预期仅编码冒号即可绿（已验证）；
H2 preset/theme本身普遍产出非法CSS，预期空输入也红（反例绿）；H3独立tunnel.css
语法有误，预期直接同优化器红（反例绿）；H4锁定依赖差异独立导致错误，原P1到
d682 package/lock无diff，且单token对照决定红绿，因此不能用升级/换minifier修复。
未宣称这解释了所有历史CI、R3或old nested。

本次scope仅在该native input pattern中用HTML entity表达冒号，保留解码后正则、
原label/控件/权限/ACL服务端检查；不加blocklist、不全文件忽略、不改target/minifier/
依赖/插件或observer。schema/权限零变更，对应P2-08/09构建与原生约束；不改11+9、
180秒或预算。新增真实UnoCSS→Lightning CSS定向回归与Vue解码后的pattern约束
对照，先红后绿；之后以新clean source/newBuild执行一次必要的原构建闭环（不是
无改动重跑），保留d682失败source/build/rawlog。仅注册单份产物，不export重复副本；
新候选最终仍需独立增量review、完整本地/显式PG/适用专项与完整CI，当前不提前全gate。
现代web forms指导保留“use native constraints ... pattern”，不移除校验来换构建绿。


真实回归命令`node --test web/tests/unit/tunnel-onboarding-css.test.js`在未修的
当前组件上2项中1红（生成CSS优化抛SyntaxError），修后2/2绿；反向恢复原pattern仍
红，空CSS和正常p-4/[color:red]工具类绿。Vue AST与v正则证明解码后的原native
pattern未改变，相关eslint/diff检查绿。该最小真实命令约1秒，可在后续source执行；
不凭宽松CSS配置或删除表单限制换绿。源码将先固定为开发checkpoint，原d682失败
build与私有rawlog保留；新source/newBuild闭环结果另记外部receipt。


## fe3 构建后继 licenses 来源校验修复

fe3规范化Source83d9a20b15e09dd7a29b24f42eb2a8db5e063883c17243197f50106f81ea8a66，
Build5156929c-9aea-47e8-a2d8-c3f1b795082f实际Vite及embed/formatter/stamp/四个Go
目标/descriptor/advanced-check/package全0，后继licenses1，scratch removed。整体
release未成功，不注册/导出或用其partial binaries启动。原私有日志已定位
go-release-licenses.py:28调用verify-tunnel-provenance.py失败；原校验脚本和现有
whole-tree license unit均真实红。实际29files与receipt+patch的29个SHA全部匹配，
无extra/missing/bad before；精确原因是已声明的第16项starter_handshake_test.go
未在verifier仍15项的固定allowset中，返回unreviewed patch file or source-before hash。

本次只把此已P2声明/已独立审阅的握手test路径追加到固定allowset，不接受manifest
任意自声明。immutable upstream receipt及其硬编码SHA/sourceCommit/upstreamVersion、
source-before、逐文件afterSHA、seen==allowed、全树实际==expected、symlink拒绝均
保持；不改transport源码/旧probe/协议/预算，不删license gate。schema/权限零变化，
对应P2-09来源/交付完整性。既有whole-tree unit红→绿；新增私有copy fixture验证
握手test被改、额外未声明文件、额外自声明未知文件仍分别拒绝。原negative集保持。

修复另独立clean commit（fe3 review不挪用），父仅复查新增diff。最小红绿通过后
仅必要一次new Source/new Build原构建闭环，无fullgate/push/CI；fe3失败Source/Build
及私有raw保留，旧normalized副本按owner精确清理。P1/旧human不动，R3/nested未知
分别保留。fe3实际构建证明CSS问题已过生产链，不能将licenses失败归为原CSS未修。


来源最小红绿：原`python3 scripts/verify-tunnel-provenance.py` exit1，原4项
`python3 -m unittest scripts.tests.test_release_licenses`中whole-tree case报错；
仅加一个精确allowed路径后前者exit0且installedTreeSHA256Verified=true，后者连同
新增封闭copy fixture共5/5通过。copy正例后分别篡改握手test、添加未知实际文件、
同时把未知文件写入manifest，均按原拒绝类型失败，证明没有把自声明变准许。
不可变receipt和现有全部SHA零diff，传输源码/旧race探针未改。新源码将先冻结，
原fe3失败产物保持未注册、原raw私有保留；后继new Source/Build结果单独记录。


## 成功产物后的原 wizard 定向反馈

3c90完整原release成功，规范化Source398efb2c606303f254bbb39aade0cfb77ce71ede9bb967dc5a5591def073c75a，
Build846df798-6059-4286-b691-42b2161831ff，starterd SHA
4f75ee468bed07f935052cc56769cf9b05aee76df012c477fab3e719ab02b0f2。
仅注册这一成功artifact、无export，14phase及artifact-check0/scratch removed。
fe3..3c90两轴源码复审与独立Python5/5通过，仅源码/最小回归，不替本地运行。

原core指定wizard case首run1f2b17bf在fixture prepare因未准备签名公共NSS缓存拒绝，
0browser/0case，cleanup成功。精确移除本任务无ready/无数据的空缓存目录后，用原
prepare-browser-apt签名/hash入口准备成功、临时容器移除，无宿主安装/信任改动。
修明该前置后run d1cf8f22-ae6b-4967-89b9-ee05709b15ff真实执行1case，52.629s失败，
原core发现11只选择1（其余10未测），retries0/180s不变；fixture/browserSource/
worktree cleanup全成功。原P1刷新/dirty/未知写入等步骤通过；实际互补preparer/
registrar、一次材料/真实CLI注册/上线/首次完整准入已走过。不是case总体通过。

具体红位于tunnel-onboarding.mjs:291的完整B ID可见等待。前一API断言已确认
failed.data.failureApplicationId==B，实际snapshot有失败应用组和诊断按钮；私有
Playwright调用记录确认locator解析到hidden code。真实EntityId组件把全ID放在
默认折叠details中（summary为简写），原module-quality用键盘展开再看完整code；
本driver漏此原生步骤。假设排序H1折叠引用（真实hidden定位支持）；H2错误引用/
回退A（API与snapshot已反证）；H3诊断权限/metadata缺失（诊断按钮存在，且尚未
调用到diagnostic步骤，不能归因为当前等待）。report.phase仍是早前共享ui checkpoint，
不能把该stale标签当session-expiry故障，当前以真实stack位置归属。

本次scope仅driver在该group内focus summary并Enter展开，再保留原完整B ID可见
断言；不改生产EntityId/UI/auth/权限/诊断或等待预算、不删原负例、不接受hidden
当visible。schema/权限零变化。独立clean commit，需父只审3c90..新diff；新
Source/newBuild才重跑同一case，不混用旧artifact Source。原红与全部私有raw保留，
不导出；R3健康前置/nested不因该driver修正自动关闭。


## 7c4 原 case 后继诊断等待的最小定位（开发中）

7c4 newSource/newBuild原release成功；同一原case run664bb608-97e7-4b54-972d-d8801e2840e6
真实运行53.112s失败，retry0/180s/发现11选1不变，全部cleanup成功。已越过完整B ID
展开/可见断言和诊断按钮点击，诊断API的reachable=false断言通过；新红点为
tunnel-onboarding.mjs:298等待诊断文本。当前普通报告未记录该实际响应code/stage，
不能据源码猜auth/权限故障或把旧session phase当事实。截图context也可能带测试
源码片段，不能当完整DOM观测来推导返回码。

下一步只在原真实WSS complete-target-set测试补待准入失败后对B的独立诊断合同，
取得便宜红/绿信号。H1连接/管理诊断在失败后丢失（预期直接WSS诊断online=false或
code不是target_unreachable）；H2前端未采纳真实结果（Go合同绿但页面不出现）；
H3文本locator/结构不匹配（API/页面已有相同码但原匹配不见）。这一步仅真实合同
回归定位，不先改生产auth/状态/预算；未证实问题不凭猜修改。后续源码单独diff。


最小真实WSS红：原目标全集测试补B诊断且预期target_unreachable/target_dial，实际
online=true/reachable=false/target_http_unavailable/target_http（0.354s，exit1）。
该红证明原阶段假设不成立，不声称恢复了原browser未保存的code。合同核对：
本机diagnose明确区分DNS/ACL/TCP/TLS；在线只承诺有限code/stage与本机核对建议，
未承诺跨WSS远端ACL专有码。session.go:serverConnectContext提交CONNECT即返回conn；
session_serve.go:clientConnect用goroutine执行clientDial，拒绝由Error帧稍后到达；
checkFixedTarget的HTTP Write失败为target_unreachable/target_http，ReadResponse失败
为target_http_unavailable/target_http，不能误称远端TCP已确认失败或修改wire迎合测试。

本增量只改测试/driver，不改生产映射/auth/UI/wire/schema/权限。严格仅允许上面
两个code-stage配对，browser另核scope、online=true、reachable=false、healthy=null、
无HTTP成功状态，并等待页面显示此次精确配对；原B端点/失败B引用/pending与后继
有权停用B→重验→真实访问均保留。真实Go测试追加同一个B的本机acl_denied/acl、
零目标HTTP读取、失败后管理连接仍在且proof为空、独立诊断撤权仍拒绝，再验证
有权停用后完整健康集合准入。原native专项同一checkFixedTarget错误预期一并修正
为严格HTTP两配对；保留其本机ACL/低UID/零业务读取/修正恢复断言，当前未跑native。
这不是接受任意失败、去掉失败码断言或放宽预算；原11/9/180s不动。便宜真实Go红绿
先完成，再固定newSource/newBuild必要原case一次；不push/CI/fullgate。P1/human/
旧R3首次健康前置/旧nested风险保持独立。H2/H3仍须真实browser结果确认，不凭
Go通过认定原browser已通过。

最小修正后实际命令：`go -C server test -count=1 ./internal/starter/tunnel -run
'^(TestModuleVerificationReferencesFailedMemberOfCompleteTargetSet|TestModuleReadOnlyDiagnosticsDoesNotRequireCredentialProbeOrGrantAdmission)$'`
两个真实WSS测试通过（exit0）；新增同B本机ACL/无业务proof/零HTTP读取一并通过。
`node --check scripts/runtime-env/tunnel-onboarding.mjs`、`git diff --check`通过。
当前未运行新source的browser/native/fullgate，先固定源码以免混用原Build。


## 240 固定 partial 后原生安装失败反馈（开发范围）

唯一push240触发run49208961166/attempt1：release及同源replay通过；SourceHash
8d3e403c81eb70486d2caa81f90adfe00749ec9873ea462008dbd5ee9c9ab3f2，独立CI
Buildd8734e16-5c43-4217-9e41-1da5d37d1608。core11实际全过/retry0/cleanup全成功，
含原wizard40.789s及原三宽截图；11份result/raw引用/index与独立receipt逐一绑定。
这不解释local run5029截图红，也不回填旧7c4未留存code。native真实进入intent后
失败，slots=null/nativeUid=0/mainPids=null，native cleanup=failed、wrapper=unconfirmed；
外层manager cleanup=success不能覆盖。partial/gate红，不是merge或完整P2验收。
有限总receipt在task-private reports/diagnostic-ci-49208961166/summary.json
（SHA256 6ffa75a0775b81027e3123c145c6d21d9a97e1a0d91f09a896032129b0e3119d）。

当前反馈缺口：invoke已能严格读取有限Result，却在调用者generic Fatal前丢掉Stage/
Code、原子进程exit和结果有效性；slots=null不能证明未发生root变更。这里只做
Phase1反馈建设，不认定安装首因。区分顺序（不是已证原因/概率结论）：H1无合法
结果（预测resultValid=false）；H2有效platform/lock拒绝（精确平台配对）；H3有效
preparation失败（精确准备配对）；H4有效publication未知（精确发布配对）。新字段
只用于定位，绝不参与pass/重试/跳过判断，失败仍原失败，不从任意stderr归因。

允许增量仅原native test/invoke的有界解析与失败report、相关Go/Node安全回归及本记录。
在第一次或重配的固定service-install未满足原断言时，失败report增加可选installFailure，
只含固定verb、严格有限Stage/Code配对或unknown、0..255或null exitCode、resultValid。
原Source/Build/owner字段保持；成功不带此字段，requireNativeEvidence精确成功key/阶段/
case实际执行/cleanup合同完全不变。未知格式、重复字段、超长、错instance/request/slot、
任意字符串/路径/秘密不进入普通report；raw stdout/stderr/raw-go仍私有、不export。
原调用异常与ErrService拒绝传播不变，不新增报告管理器或Root操作。

权限/schema/DDL零影响，对应P2-09/AC22的运行反馈接缝，非AC22通过。明确不改生产
root helper、service-install结果映射/命令/动作、原cleanup判定（其missing account及
注册前credential缺失会报failed是独立静态局限，不能当资源残留/清空证明），不在
共享宿主执行systemctl/useradd，不跑新native/fullgate/PG/CI，不改11/9/180s或预算。
验证仅实际解析/投影安全Go回归、已有verify-agent-native Node成功合同回归、语法/diff。
集中clean独立commit后只审240..新增量，再由父安排是否一次新的native现场；本次仍
不push。旧240运行/全部历史红、R3/旧nested/P1/human保持独立。

定向结果：`go -C server test -count=1 ./internal/starter/tunnel -run '^TestNativeInstall'`
三个普通无root单元测试通过，覆盖原invoke使用的同一有界解析函数、合法结果原error
对象保留、原8192边界、错格式/类型/instance/request/slot、未知与重复字段/尾随JSON、
严格stage-code交叉配对、任意路径/secret/原错误不进投影、真实无特权child exit17及
无ProcessState/typed-nil不伪造exit。没有实际service/sudo/systemd执行。
`node --test scripts/verify-agent-native.test.mjs` 2/2通过，原成功合同及新增failure字段
即使status伪造passed也拒绝；`node --check`、gofmt与`git diff --check`通过。
本增量未运行真实native/build/browser/fullverify/PG/CI；不是安装修复或cleanup修复，
不以240的core11通过计新source运行验收。固定checkpoint后交父仅复查新增diff。


## e28 后完整 pre-slot 拒绝分类增量（P2 开发，非安装修复）

依据父对两名只读committee的汇总，仅修改既有Result.Code/NextAction的有限分类。
e28 run49212776736已实际记录preparation/preparation_failed、exit1、resultValid=true；
slots=null仅结合首次invoke登记和Install分配后不清空SlotID作“pre-slot”条件源码推断，
不是现场trace或未变更证明。匹配fixture配置/credential形状/CA、同批CI二进制静态
Load/FromExecutable及静态校验后Current version均绿，不能猜实际root边界首因。
已有输入检查receipt为task-private diagnostic-ci-49212776736/preparation-input-checks/
summary.json（SHA256 2e0f73fd9486a45b3a267527ab70a81206ca69ba82cc1b0f8cc0bc1569520d11）。

Scope/AC：P2-09/AC22失败可诊断接缝；覆盖Install从preparation进入到slot分配前的
每个提前返回，帮助下一次真实native定位首个拒绝谓词。readRegular/directory只在原
模块内返回有限细分，保留现有包装接口和原error对象/所有调用及副作用顺序。固定
代码目录与新普通临时文件测试是允许路径；不增加可变root、回调、安装hook或管理器。
权限矩阵/HTTP/API/schema/DDL/迁移影响均为零。原fixed roots、owner/mode/non-symlink、
CA/SourceBuild/SHA/16MiB/slot/独立权限、>=5GiB持久与<=8GiB scratch、11/9/180s不变。

排除：不修install首因，不改root操作、CLI exit、成功准入或cleanup规则，不共享宿主
root/user/systemd，不增加受管release/browser/PG/fullgate/CI。generic/unknown不算定位
成功；若下一现场仍为这些值或owner/SourceBuild不符，停止自动CI并先修反馈接缝。
cleanup缺失account/credential的假失败独立后续红绿，不混作安装首因；不rm-f/RemoveAll。

完整提前返回覆盖表（顺序沿现代码；新码Stage均preparation）：

| 检查/返回点 | 固定Code或有限族 | 保留的行为/原error |
| --- | --- | --- |
| instance/version/local approval/SHA；platform；instance lock | 原invalid_local_approval / unsupported_platform / service_operation_busy（原platform阶段） | 全部不改 |
| config读取 | config_{open_failed,stat_failed,type_rejected,size_rejected,writable_mode_rejected,read_failed,read_limit_exceeded} | 原O_NOFOLLOW、size、mode、读取顺序；ErrService |
| ParseConfig | config_parse_rejected | 原ErrService，不解释ACL拒绝为配置坏 |
| credential目录及文件名形状 | config_credential_directory_mismatch / config_credential_name_rejected | 固定实例state路径，不扩大允许文件名 |
| CA读取 | ca_{与config读取相同七谓词} | 原ErrService |
| CA PEM | ca_pem_rejected | 原ErrService，CA验证不跳过 |
| proc/self/exe打开；FromExecutable | self_open_failed / self_snapshot_rejected | 原ErrService；同fd/静态检查不改 |
| base directory | base_directory_{path_component_rejected,lookup_failed,mkdir_failed,chown_failed,chmod_failed,created_stat_failed,type_rejected,symlink_rejected,writable_mode_rejected,owner_mismatch,mode_mismatch} | 原根/祖先root owner及non-writable，原mkdir→chown→chmod→stat；ErrService |
| base ReadDir；保留上限 | base_entries_read_failed / 原retained_installations_require_review | 不删旧slot、不放宽上限；原ErrService |
| 每个既有record | base_record_rejected | 原readRecord error原对象 |
| 当前unit record；version | unit_record_rejected / unit_version_conflict | 原error / ErrService |
| 未确认inactive | unit_inactive_unconfirmed | 原inactive调用次数/ErrService，不假称一定运行中 |
| unit Lstat异常；预期旧unit但不存在 | unit_lookup_failed / unit_expected_missing | 原ErrService；不存在不是绕过version |
| latest耗尽 | base_version_exhausted | 原ErrService |
| account Lookup非UnknownUserError | account_lookup_failed | 原分支及ErrService |
| useradd失败；随后Lookup失败 | account_create_failed / account_recheck_failed | 原固定命令/环境，stdout/stderr丢弃；ErrService |
| account归属marker | account_ownership_rejected | 原精确Name；ErrService |
| group Lookup；group与account gid不一致 | group_lookup_failed / group_identity_mismatch | 原ErrService |
| UID/GID parse；root UID/GID | account_uid_invalid / group_gid_invalid / account_root_uid_rejected / group_root_gid_rejected | 原两次Atoi顺序及ErrService |
| state directory | state_directory_{与base directory相同十一谓词} | 原已批准UID、0700、根/祖先检查及ErrService |
| 旧credential读取 | credential_{七读取谓词另加owner_mismatch,private_mode_rejected} | 原UID、private mode/O_NOFOLLOW和ErrService |
| 旧credential内容/身份；Lstat非不存在错误 | credential_identity_rejected / credential_lookup_failed | 原credentialFor及ErrService；无token/正文 |
| slot分配后 | 不在本增量 | 原slot文件/发布与后继合同保持 |

NextAction仅为固定本机核对建议（配置/CA/批准binary/安装目录/服务状态/专用账号/
私有运行state），不自动放ACL、授权、重试或root修复。原strict native失败投影只扩
精确preparation code集合，不按prefix宽松接受；8192/strictJSON/instance/request/slot/
exit/未知拒绝和成功requireNativeEvidence完全不动。成功report不带installFailure。

验证先无特权真实文件红→绿：不存在/symlink/type/size/mode/owner/privacy与精确边界、
实际包装返回/错误同一性；纯metadata及有限构造覆盖目录拒绝与未能无root执行的
mkdir/chown/chmod/stat/read分支（不得称实际root syscall已测）。每个构造码需精确
白名单/安全NextAction/不泄露；unknown/cross-stage仍拒绝。保留原native成功/原error
及Node伪passed拒绝回归。命令仅相关Go edgeservice+native observation+CLI安全测试、
已有Node verify-agent-native、语法/gofmt/diff；不新增完整verify或CI。新clean实质
checkpoint首次冻结用既有ci-lanes: agent-native，再交父仅审e28..新增量；未审不push。
最终P2仍需真实native完整闭环/exactcleanup、同finalHEAD full local+ownedPG/fullCI/
starter-gate和独立review。P1/human、旧e28/240、本地截图/R3/nested保持独立。

实施收口：新增一个纯有限InstallPreparationAction目录（72个精确码，unknown/generic
返回空），producer同一目录生成静态NextAction，native投影仅在preparation且精确
目录命中时接受；原8配对保留但generic不计定位成功。原失败error不包装、不取错误
文本，未识别内部谓词只返回原preparation_failed/inspect_local_service，不泄露文本。
readRegular/directory旧接口保持，详细实现复用同一单次打开/Stat/读取及目录操作顺序；
未引入可变root/OS callback。slot分配后及全部后继注册/cleanup函数源码正文与e28
逐字相同（SHA256 614c8b50336888a5b32c0a1c277b9e1a2b5353fcd8b590e5dbc731e7182155f0），
最初platform/local approval/锁正文也逐字未变。两个helper旧拒绝仍是同一个ErrService。

红→绿记录：真实普通文件缺失已拒绝但初始细分为空，聚焦回归exit1（want=open_failed
got=，非编译失败）；原native投影不接受新增精确配对也真实exit1。实现后相关Go：
edgeservice全9通过、native失败投影4通过、CLI未知参数/不回显/无host动作1通过，
均skip0；已有Node成功proof合同2/2，gofmt/语法/diff通过。首份开发红另含本任务
TempDir mode未显式准备和泄漏marker误匹配合法private action两项测试自身问题，已
在聚焦红前校正，仅前述真实分类红计反馈能力，不归为安装/产品缺陷。私有日志分别
install-pre-slot-classification-focused-red.log、install-pre-slot-projection-red.log及
pre-slot-final-{edgeservice,native-projection,cli,native-success}.log。mkdir/chown/chmod/
stat或并发读取失败等未被普通文件确定触发的root/OS分支只验证有限构造，不声称
实际syscall执行；没有sudo/user/service/root或新managed build/browser/PG/CI/fullgate。

e28唯一CI已自然结束：release/replay和core11/11（retry0/每case cleanup success）通过，
native preparation_failed/exit1/resultValid=true且exact cleanup failed/unconfirmed，
partial starter-gate红。独立Source c496394108efaf26d4070fa3167ceb2890215c51c8074afef07673d81a704051，
Buildb87b407e-fa2d-46e8-a2ba-b4e7620733ae，不挪给本增量。有限总receipt在
reports/diagnostic-ci-49212776736/summary.json（SHA256 c57929b0d75240c7d66b10d2fb3202bab033bd6a2624d03b8fa5f3c8b5e12017）。
该source实际准备首因仍未知；本次是使下一次一次性原生现场可定位的实质分类增量，
不是安装/cleanup修复，不计AC22通过。下一commit仅agent-native footer依既有requires
带release，未审不push；P1/human/旧风险保持。


## 原生 CI 平台前置与独立恢复（独立增量一，非产品 guard 修复）

b749唯一run49217445427/attempt1已自然结束：release/replay过，native真实拒绝码为
base_directory_writable_mode_rejected/exit1/resultValid=true，SourceHash
53a7c7214ea8159a85e9d661faa0791589c03f13945ab8496fef997d3a1a705a，Build
bd58863a-7948-495a-b36f-5264eec6d903；native exactcleanup仍failed/unconfirmed。
owned普通目录0775→0755仅改变group-write位的就绪红→绿确认同一拒绝谓词，但不是
实际CI祖先stat或代码bug。官方固定[runner-images脚本](https://github.com/actions/runner-images/blob/5ebd98a1ebebec7fe09538a221405e85ee4f42ff/images/ubuntu/scripts/build/configure-system.sh#L9-L13)
明确chmod -R777 /opt，仅支持基线冲突假设，不反推旧CI实际模式/同因。

Scope：仅原native test/runner及strict普通report/原job artifact接线；生产installer的
fixedroots/owner/mode/nofollow/SHA/16MiB/所有错误、原requireNativeEvidence一律不改。
新增权限仅受审专属GitHub-hosted Ubuntu24.04原生独占VM上固定/opt自身可逆mode准备；
共享host、普通Go测试、产品HTTP/tenant/credential权限完全不获得该动作。schema/DDL/
生产permission catalog/grants零变化。不得递归、chown、改子树/生产root或可变root。

新AC22-PRE-01：同批Source/Build/owner和现有专属job/Ubuntu24.04/systemd/非root test
caller门禁满足后，先记录固定/与/opt的有限Lstat事实（目录/nonlink/rootowner/无特殊
位/mode/dev+inode身份）；/必须安全，/opt仅0755或官方已知0777。双Starter父namespace、
固定UUID unit/wants/account/group/lock明确缺席；未知lookup/stat/对象在场一律拒绝。
新AC22-PRE-02：0755 noop；0777只固定chmod0755 /opt一次，不递归/不改owner。先有
可持久intent，再允许动作；之后重新核同一对象/owner/root/模式及namespace，才运行
原installer。无自动retry，任何记录/命令/再核不明均失败。
新AC22-PRE-03：独立native-platform.json绑定同一Source/Build/manager/allocation/agent，
记录before/prepared/after及前后namespace缺席。原native严格成功和新platform严格
成功必须同时成立；成功原report不加key，原case实际一次/no-skip/cleanup合同不削弱。
新AC22-PRE-04：结束仅在同inode/dev/rootowner/nonlink、/身份与安全mode未变、/opt
处于已知准备mode且全部固定namespace/account/group/unit/lock独立确认缺席时恢复原
0777；0755 noop也重新核身份。异常对象/身份/未知缺席阻断恢复，记录blocked/failed，
不以runner销毁代替。若native cleanup失败但所有对象可独立确认缺席，可安全恢复
mode但总结果仍failed，绝不覆盖原native失败；若父/lock残留，则保留更安全0755并
明确恢复失败，后续仅独立cleanup修复，不能清未知对象来换绿。
新AC22-PRE-05：cleanup LIFO先原native精确清理，再独立5s mode恢复；原native20s
cleanup/90s操作与150s整体不变（90+20+5<150），不抬budget或发新worker。intent写入
失败不做mode变更，任何后继写入失败仍导致失败且尝试安全恢复，不假passed。

本增量不修既有partial-cleanup缺账号/未注册credential假失败，明确可能因此阻止
安全mode恢复；下一独立commit才按事前缺席+当前精确owner/marker/封闭内容修复。
不rm-f/RemoveAll/吞错，不改生产helper。两份增量分别固定、父双轴审后才一次新native。

开发验证仅无特权owned metadata/纯决策/恢复状态机负例及strict Node report回归：
允许0755/777、共享host/非指定job/未知模式/foreign/symlink/identity改变/未知stat/
namespace在场/命令或写入失败/cleanup未确认均failclosed；Mode恢复不覆盖native失败。
本机绝不执行sudo/chmod /opt/user/systemd；没有新受管build/browser/PG/fullgate/CI。
仍保留>=5GiB持久/<=8GiB scratch、原11/9/180s和P1/human/历史红边界。最终仍需同
finalHEAD真实systemd低UID/WSS故障恢复/exactcleanup+platformrestore及完整门禁/review。

实现：新增仅test侧固定路径policy/采集器；native-platform.json独占0600 fd，意图先
fsync，身份变化/替换/过长/写入失败拒绝。原native清理LIFO完成后5s内独立核查并
恢复，platform proof以实际原native cleanup状态为必要条件；Go失败也仍被原严格
native verifier拒绝。Node保留原requireNativeEvidence逐字节不变，之后追加精确key/
SourceBuild/owner/agent、三快照dev+inode+mode和全namespace缺席proof；workflow只
在原artifact白名单新增这一有限文件，无selector/job/预算/成功原report改变。
systemctl固定show只接受无error和四属性exact not-found/inactive/dead/0；官方固定
[systemd v255实现](https://github.com/systemd/systemd/blob/v255/src/systemctl/systemctl-show.c#L1964-L2001)
区分show属性与status退出语义，非零退出/缺字段不当缺席。

开发检查：Go1.27.2 `go test -mod=readonly -count=1 -run '^TestNativePlatform'
./internal/starter/tunnel` 3项通过（纯状态/owned目录metadata/private fd，无实际固定根
采集或systemctl）；Node `node --test scripts/verify-agent-native.test.mjs` 3/3通过。
覆盖0755/777、身份/模式/namespace负例、restore不能覆盖native失败、独占fd替换/
mode/过长/已关闭拒绝与所有namespace字段unknown/present拒绝；Node语法/diff通过。
没有实际native、root操作、managed build、browser、PG、完整local/CI；此commit为
具体安全前置实现待review/未来实机验证，不是旧CI祖先已知或AC22完成。父已要求在
下一native前以第二独立commit修正已知partial-cleanup，当前原cleanup暂逐字保留。

## 原生阶段性精确清理（独立增量二，生产 helper 不变）

Scope仅原native test清理与其纯状态/owned文件回归；平台增量基线2f73e5f6固定，
不混合安装首因。权限/schema/DDL零变化；仍仅原专属独占VM、已核SourceBuild/固定
UUID/事前全缺席。原20s cleanup/5s restore/150s整体不变，不新增root生产helper、
可变root/递归删除/重试/扫描器，不在共享host运行任何root命令。

AC22-CLEAN-01：先原versioned service-uninstall（若有发布版本），随后独立精确
unit/wants/service absence；未发布时同样确认stopped/not-found，无确认不删对象。
AC22-CLEAN-02：仅typed UnknownUser/UnknownGroup或明确Lstat NotExist视缺席；其余
error均unknown。原slot继续由原marker/完整闭包service-clean-preparation验证，未获
合法slot或失败保留。缺账号+缺group时允许清理已证归属的空root父/base/lock；已建
账号/state但无credential时允许清理空state及精确GECOS/UID/GID账号和同名private
primary group，不能因未注册credential不存在阻断其余owned清理。
AC22-CLEAN-03：固定双父只能为空或仅本UUID；base在原合法slot清理后必须空，state
只能为空或仅credential.json。所有当前对象nonlink、精确owner/group/mode，file
nlink1/有限size；每次删除前再核同inode/dev/owner/mode/有限封闭内容，账号再次核
同GECOS/UID/GID。只unlink已证普通文件或rmdir已证空目录；不解析/发布credential
正文。普通root目录0700只允许事前明确缺席且installer mkdir后chown/chmod中断的空
部分对象；state若包含credential必须为专属UID/GID/0700。
AC22-CLEAN-04：unknown/foreign/extra/symlink/身份改变失败保留，不rm-f/RemoveAll或
忽略错误。最终全namespace/account/group/unit/lock再次独立确认absence才success，
再由独立platform恢复核对；runner销毁/manager成功不代替精确证明。

开发入口：Go1.27.2所选NativeCleanup纯状态+owned目录/元数据测试、原NativePlatform
policy与Node strict report回归；无受管build/browser/native/PG/fullgate/CI。纯状态
先复现缺账号/缺credential误拒，再有限policy修正；未运行真实root清理不可算AC22过。

本增量实现：仅test文件中的固定UUID对象policy/有限stat与单层ls读取；1024字节
stdout上限、stderr丢弃、固定PATH/LC_ALL，无配置正文/用户名/路径进入普通report。
目录缺席来自直接Lstat NotExist，受限leaf子项来自已核可信父的精确空列表；stat
命令失败绝不推成缺席。目录身份删除前再核dev/ino/UID/GID/mode，普通文件额外核
nlink/size；userdel前重核精确账号/组，userdel自动删除同名primary group时只接受
typed缺席，否则再核原GID后显式groupdel。原合法slot清理不改；事前独立确认service/
unit/wants缺席后才执行slot/其余清理，最后再次完整namespace缺席证明。

最小纯状态红：将原inline“账号必须存在且credential必须存在”的拒绝条件提取到
拟用policy接缝，`TestNativeCleanupMissingAccountAndPreRegistrationAreRecoverable`
两条精确报错（不是原root cleanup实机执行）。修正policy后同命令绿；再跑Go1.27.2
`go test -mod=readonly -count=1 -run '^TestNative(Cleanup|Platform)'
./internal/starter/tunnel` 六项通过，Node原strict evidence三项通过、gofmt/diff过。
owned文件只用于metadata投影/不变字节校验；没有调用任何sudo/systemctl/user/固定根
采集或真实删除。超界stat、非canonical值/overflow、命令错误、foreign link及闭包
负例失败保留。开发首条命令误用server工作目录导致文件写入未发生并仅零匹配Go
退出0，已排除，不计红绿或产品通过；实际红/绿日志另明确保留。

平台2f73独立review尚未通过：Standards R5发现nativeFact遗漏GID，而Spec纯Go3/
Node3通过但不是总体通过；本cleanup不修改平台冻结来源。下一独立R5修复将补显式
UID/GID和same-identity合同，原2f73 runtime仍0。当前cleanup仅开发定向结果，不计
AC22 native lifecycle/exactcleanup/platformrestore成功；等待分别增量review后才安排
同批真实native，旧各run cleanupfailed/unconfirmed/P1/human/截图/R3/nested保持。

## R5 平台身份遗漏GID（独立增量三）

固定2f73源码独立审查Standards有R5阻断、Spec0但非整体通过。nativeFact原只保留
UID==0布尔、未保留GID，导致同dev/ino下GID变更仍可能恢复并通过。修复scope仅
platform事实显式uint32 UID/GID、prepared/restore同一身份比较与Node严格proof精确
字段/整数界/前后一致，以及实际nativeFact fake FileInfo红→绿；不改cleanup dda4、
原nativeoracle/producer命令/固定路径/root操作/权限/schema/预算，2f73不amend。
AC22-PRE-06：根UID必须0并与rootOwner一致；GID记录真实初值（不写死为0），三
快照UID/GID/dev/ino严格相同。缺字段/非数值/非整数/越界/伪布尔/同inode换组一律
拒绝；准备和恢复均含/、/opt。开发仅fake syscall.Stat_t与Node变异，无root采集/
chown/group或native/build/browser/PG/fullgate/CI。最终实机证据仍待审后一次native。

R5实际红：fake FileInfo仅改syscall.Stat_t.Gid，真实nativeFact投影→策略路径，
/与/opt各出现prepared接受、restore接受、最终passed三条错误，共六条断言红，日志
native-platform-R5-red.log。修复后同命令绿，另验证真实初始GID23/42可通过，UID99
（包括伪rootOwner=true）和UID0/rootOwner=false拒绝；根路径无stat/chown。
Go1.27.2 `-run '^TestNativePlatform'` 五项通过，追加cleanup组合共八项通过；Node
strict proof四项通过（含所有snapshot/path字段删缺/字符串/小数/负数/uint32越界/
NaN/Infinity/GID-only变更）；原requireNativeEvidence仍逐字节不变，语法/gofmt/diff
通过。本增量未push/CI/native/build/fullgate，R5待独立复查，不能自行标审查通过。

## R6 清理父目录nlink正常变化（独立增量四）

固定2f73..dda4独立两轴各1阻断、去重R6：nativeCleanupSame对目录比较nlink，
state/base子目录清除后父目录nlink3→2使正确身份也被拒绝，阻断cleanup/restore。
Scope仅test侧目录身份比较和删除前精确空闭包谓词/真实owned父子目录回归；R5
54195dd2已独立冻结，不修改dda4/2f73历史。权限/schema/DDL/生产helper/命令/预算
均不变，不push/CI/build/native/fullgate。AC22-CLEAN-05：目录同type/mode/UID/GID/
dev/ino，允许已证子项删除所致size/nlink变化；实际删除前仍再核空内容，rmdir不
空仍失败。普通文件必须regular、nlink1且同原size/nlink；foreign/extra/symlink/
身份变更继续拒绝。最终runtime/exactcleanup/platformrestore仍须独立原生证据。

R6真实owned普通目录红：双父各创建唯一child、采原metadata、只删除本次child、再采
metadata；inode/dev/UID/GID/mode稳定且nlink各3→2，原nativeCleanupSame两条断言红
（native-cleanup-R6-red.log）。目录分支忽略正常size/nlink变化并保留其余身份后同
命令绿；新增实际caller使用的nativeCleanupEmpty要求已核空闭包。真实非空owned
目录rmdir仍失败且foreign marker字节不变，owner/group/ino/dev/type/mode/unknown
变异拒绝，普通文件多link/size变更拒绝；模拟state/base后再删双父顺序全部绿。
Go1.27.2所选cleanup五项通过；最终R5+R6组合十项通过，gofmt/diff通过；Node四项
为54195dd2平台修复已有结果，本R6无Node源码变化不机械重跑。无sudo/固定root/
native/managed build/browser/PG/fullgate/CI，普通owned temp由测试精确自动清理。
R6仅开发红绿，不自行关闭独立review；2f73原R5、dda4原R6各自审查阻断原属保留。

## 5be 完整验收首轮红：PG fixture / delivery inventory / retention control

固定5be完整本地显式ownedPG verify自然exit1/backend：disabled DROP依赖、过期材料
状态、COMMIT-publication回调、read-only catalogue最小锁权限四红；该轮PG/source
finally成功精确清理，不将后继结果回填。完整CI49224920858唯一dispatch同head另见
preview-manager descriptor静态拒绝和delivery未写report首因unknown；其他job自然
结束。原完整Source/Build/日志/cleanup保留外部final-5be0275d receipt，不重跑换绿。

范围：先一次新ownedPG原预算>=5GiB/<=8GiB，复现原四个test与必要实际TIMESTAMP/
SQL最小权限及delivery原snapshot AST函数对照，结束精确destroy；无全backend/
fullverify/managed build/native/browser/CI。修复若证实仅fixture，则限定旧DROP
清单补0018依赖、不CASCADE；明确时区/UTC测试输入、不改生产clock/期限；测试侧
真实Commit边界barrier/ConnPool wrapper、不skip PG或加生产hook；最小SELECT FOR
UPDATE授权需与已有runtime-grants对照、不去治理锁/授DDL/catalog写权。仅test和
有限验收fixture/闭包库存，schema/DDL/生产权限变更预期0，实际若不同单列。

对应P2-05/09、AC22外的PG矩阵与AC69/70。delivery snapshot精确库存需实测0018
表差异后仅增加starter_tunnel_agent_approvals，保留actual exactset/逐行hash/
restore前后比较与default-off角色对新增表SELECT/INSERT/UPDATE/DELETE拒绝。不得
自动接受任意表，旧无report不能反称已恢复CI首错。

preview-manager先在owned私有copy用原5be loadArtifact和原negative control复现
精确提前拒绝，不运行二进制/服务/新构建。生产descriptor/version/hash/stamp/
SourceBuild一律不弱化。原runtime probe失败→good rollback→7日保留→expiry collect/
原raw SHA/late DockerFinishedAt不删减；若需要新的实质同批负例输入，先列最小设计
再实现，不把早期loader拒绝改称runtime成功。逻辑分开小commit，集中后父增量审；
所有新source结果不挪5be完整红/旧绿，P1/human/历史风险不动。

### PG fixture 集中修复（首个独立实质增量）

新owned PG Dataset36ab4729-d440-4018-bbc9-6c2d1476dfc3，原budget通过，原四个test
在明确TZ=Asia/Shanghai下全部真实重现。修复限定test：DROP依赖精确先approval、
不CASCADE；过期fixture写UTC，并用PG真实TIMESTAMP roundtrip证明东八区wall-clock
未规范化会写入未来、UTC规范化保存原过期instant，生产clock/expiry不改；SQLite仍
原真实Raw COMMIT callback，PG测试用现有sql.DB真实BeginTx/Commit的私有ConnPool
wrapper，仅成功Commit后、publication前撤当前connection，保留全部nonce/已提交
approval/CAS/业务拒绝断言，无生产hook/skip/sleep；catalogue角色只补UPDATE(version)
on identity_settings以满足PG SELECT FOR UPDATE，并实测singleton列仍不可UPDATE，
entries INSERT/UPDATE/DELETE仍拒绝。既有生产runtime-grants已授SELECT,UPDATE该
singleton，未修改其文件或DDL/任何业务授权。

开发绿按实际归属：第一轮补丁运行中前三项（disabled/registration/UTC对照）过，
PG Commit wrapper返回非pointer触发GORM reflect.IsNil panic，属本次test适配开发
错误不归产品；改返回pointer后只复验Commit+catalogue两项均过。SQLite同四相关项
（含UTC对照、不含PG-only catalogue）race四项过。原四红与两次绿日志各自保留，
不把聚合称为某冻结SHA一次全五通过，不计full/CI通过。新schema/生产源变更0。

### delivery 库存闭包（第二独立实质增量）

同一批PG私有schema实际migrate.Install后33表，原snapshot AST原函数读取该实际
inventory即snapshot inventory drift红；仅精确加starter_tunnel_agent_approvals后
33表每表全行hash、重复相同行集合相等、实际新增foreign table仍拒绝。原public
selector由受控transport注入等价私有schema查询结果，不称跑了完整restore/drill或
恢复旧CI首错；旧delivery无report继续unknown。附加default-off矩阵对新表四动作
均拒绝：实际未改生产runtime-grants.sql，PG私有schema补等价USAGE（生产固定public）
后业务INSERT grant正例真、新approval SELECT/INSERT/UPDATE/DELETE均42501。最初
私有SQL fixture漏补此USAGE，未作产品权限红；修正后该实测绿，原日志保留。

代码仅snapshot精确表+default-off deny表各一项；exactset/逐行hash/restore比较不
改变。新增AST五项unit（不import有资源分配的脚本），涵盖显式approval、未知/缺表
拒绝、全行payload hash、approval变化破坏恢复相等及default-off列表；原delivery
CI stage前加该单位命令，不改job/selector/原drill/门禁或分母。单位5/5和实际PG
facts对照绿；不是新candidate完整验收。无生产权限/DDL或业务source更改。

### retention 真实错身份 probe（第三独立实质增量）

原5be loadArtifact+原negative helper在owned copy真实复现exact descriptor提前拒绝，
refresh调用0；合法输入正例过，bytes/modes不变且copy精确清理。同5be fullCI大包
下载一次unexpected EOF，未重试；用既有240合法产物作函数输入（两driver文件240..
5be字节相同），不算5be release/运行验收。已有PREVIEW-R1 S1要求真实运行candidate
launch/probe失败、rollback、7日保留/expiry、raw SHA和晚退DockerFinishedAt，未要求
故障必须为stale binary；历史旧故障实测记录不改，当前明确换为真实owned peer错
身份响应。初拟“同旧ID换starterd”会撞既有image immutable SHA绑定，已否决且未
实现，不改删旧cache/label绕过。

实现：初始真实shared Build与当前真实refresh Build同Source、不同ID。候选私有
copy保持初始release/manifest/version/stamp/descriptor/hash/UUID字节完全不变，复用
原合法image。除本目标有意暂留的previous引用外，其他live引用拒绝；copy目录已在
则拒绝覆盖。peer从本manager重新select、另实例/另allocation、同good Build与Source、
ready正例先由原probe实测。仅当前manager实例临时override probe，精确目标+candidate
才令原真实probe请求peer origin，同时仍以目标instance/candidate验证响应；其它
目标/candidate和rollback用原probe。固定loopback origin/原slot/owned UUID/no TLS
有限profile、原120次上界不增加；不伪造HTTP/直接throw故障或加生产hook。重复override
拒绝，operation任何失败finally删除实例override恢复原method；必须真到candidate和
rollback probe两阶段才可能通过。peer原finally仍覆盖，helper完成后精确关闭。

所有原P2-S1 runtime事件/实际container/phase probe/仍运行exitCode-null、rollback、
再refresh释放previous、under7days/source+release保留、8日expiry collect、raw hashes
与晚退DockerFinishedAt断言原样保留。image/cache无手工变更，普通expiry GC仍按原
identity/reference规则工作。新fault与路由次数仅记录该通过控制的有限元数据。

单位3/3：静态admission envelope完整复制无字节/mode/身份改动、原loader接受且
已有目录/同ID/异Source拒；精确路由与其它目标/candidate/rollback不受污染，结束
原method仍可用；foreign/unready/坏origin/同owner身份不符拒，operation两失败时机/
peer不可用/无真实probe/无rollback/嵌套override/原120上界均拒并恢复。静态单位使用
明示非可执行metadata fixture，不叫真实ELF/Build或runtime通过。原production probe/
artifact/image cache/manager/预算/权限/schema均不改。当前无新build/Docker服务/
browser/native/PG/CI，全套/真实integration留新固定源审后必要验收。

## R7 跨workflow shared image保护（597后独立修复）

固定9a..597独立review：Standards0（Node3），Spec1阻断R7（Node3仍过）；不能整体
标通过。原C选shared A作expiry对象，collectBuilds会删manager全局A image而保留
其immutable cache ref.id，后续同job chaos/TLS/migrations再用A不能重建；当前无live
引用不等于未来无消费者。597记录原属保留、不amend、不删ref/放宽cache或GC策略。

Scope/AC22外的P2-09、原PREVIEW-R1 S1与AC69/70：shared A始终为正常good和后继
公共输入，已有本实例refresh产生的private B才作fault/expiry对象。不新build/
manager/生产API。target由B显式refresh回A，restore peer用原生命周期回A再同A
refresh解除previous B，target暂有previous B有意保留。严格只读核已有本实例
canonical builds/B真实built state、注册reference、Source/manifest/artifact/full源
字节闭包、realpath/owner/mode；不复制覆盖目录、不编造state。其它live/foreign/
不匹配state拒绝，B!=shared A。原错peer真实probe路由/rollback/finally/所有runtime
保留期/rawSHA/DockerFinishedAt断言不减。expiry后再核shared cache原身份与可供
未来消费者用，现有cache/生产GC guard均不改。

新增shared保护AC：两个真实Build中只有private B可成fault/expiry目标，A的release/
source/cache字节与绑定不变；target/peer后继reset/recover和后续chaos/TLS/migrations
仍用shared A。schema/权限0。开发只pure Node+owned文件、现有GC dry-plan和路由
状态回归、语法/diff；不Docker/CI/build/PG/native/fullgate，真实整integration后接
chaos等留审后固定新源验证，不把单位算runtime。沿原>=5GiB/<=8GiB与超时上限。

R7开发反馈：原597 helper+现有collectBuilds dry-plan已实际红，原shared A被选入
8日expiry集合，Docker调用0；并未真的删除image。修复只用本target既有B目录与
producer的精确8键built state，原loader、source inventory/逐文件hash/mode、封闭
目录、SHA256SUMS和当前注册reference联合核验；reject发生在任何refresh之前。
peer回A两次后重新核其它live全部reference，缺少解除previous B时仍拒。

`node --test --test-name-pattern='retention control' scripts/preview.test.mjs`：5/5绿，
含实际GC dry-plan在7日内不收、8日只选B；shared完整source/release与cache字节、
mode、文件身份不变，原shared loader仍接受；B既有state/源/release亦无改写。
foreign注册、篡改state/hash/源/额外文件/symlink/hardlink、其它live引用、peer未
释放previous及原probe路由/finally负例均覆盖。单位使用明示非可执行producer-layout
fixture，生命周期refresh为有限状态stub；不称真实ELF、Docker image可用或跨workflow
runtime已通过。真实integration中的原ensureImage将在expiry后验证A原image绑定可用，
不会修复/删除ref。两文件node --check与git diff --check绿。证据在本task原私有
final-5be0275d目录R7-shared-red.log/R7-unit-final.log，均0600；owned临时目录由测试
finally精确清理。本增量未启动任何managed build/PG/Docker/browser/native/CI。

## R8 本次probe证据与历史同Build证据分离（b500后独立修复）

固定b500增量两轴各1阻断为同一R8；原R7 shared A误收已关闭，但不能整体通过。
原integration先kill/recover B已产生runtime-exit/137，旧find(buildId)必先命中它，
不是本次错peer新probe/仍运行container的证据。历史来源不amend、不删改旧记录。

Scope：P2-09/PREVIEW-R1 S1/AC69-70的证据选择，仅测试侧有限小接缝，无权限/schema
变化。在全部预备refresh之后、故障operation之前记录原runtimeFailures refs/file与
runtimeLogEvidence file基线（包括旧JSON/raw log/hash）；故障后严格差集，只能一个
本次新增candidate B事件，精确核owner/instance/allocation/Source/Build/artifact和
phase probe；只能一个本次新增同B、同event.containerId实际log，仍要求exitCode=null
及原hash。missing/ambiguous/错绑定/缺字段拒绝；不按latest或phase筛来掩盖旧证据。
全部旧reference与bytes/hash保持，选择后和后续GC/recover后再核，不丢历史。

开发先用旧真实find选择表达式的同B runtime-exit/137、旧probe、新probe metadata
取红，再由control同一选择函数取绿；覆盖无新事件、旧log冒新、错container/重复/
伪owner/Build/缺字段及其它Build正常日志。仅owned TempDir/pure Node、语法/diff；
无Docker/CI/build/PG/fullgate。原fault/probe/rollback/7日/expiry/shared保护/预算及
最终完整验收义务不变，A/B不重做；单位不等于runtime证明。既有私有receipt记录
R7关闭/R8原blocked及新修复待独立增量review，P1/human/历史风险不动。

R8实际红：先把control原find表达式抽到本次小选择函数，真实recordRuntimeFailure
在owned TempDir生成同B旧exit/137、旧probe，再追加新probe；同函数仍选旧exit而
`phase === probe`失败。不是Docker历史现场复原。修复后control和单位都调用
captureRetentionEvidence/selectRetentionProbeEvidence：基线保存克隆引用、JSON/raw/
container log原hash；普通0600 owned非link文件及固定runtime文件名/根边界检查。
新事件reference/hash与payload一致、owner三ID/SourceCommit/SourceHash/Build/artifact
精确匹配；新log唯一且同Build+container，旧container不能靠新文件冒充新尝试。
原exitCode=null/新raw与log的hash保留，GC及最后recover后再核所有旧引用/bytes/hash。

`node --test --test-name-pattern='retention control' scripts/preview.test.mjs`8/8绿，
含原R7/route/finally5项及新3项；新负例逐项删除event/ref/log必需字段、无新事件、
仅旧log、错container/旧container新文件、两个新事件/日志、重复reference、伪owner/
instance/allocation/Build/Source/artifact、错误phase/非运行exit、raw/log篡改，均拒。
其它Build正常新增事件/log不污染候选选择；旧reference删除、改写或连同hash一致
重写旧bytes也拒。两mjs语法/diff检查绿。R8-selector-red.log和R8-selector-final.log
在原task私有receipt目录，0600；Node24.22.0，owned临时文件测试finally精确清理。
本次未运行真实Docker/runtime/CI/build/PG/full，源码独立增量复审仍待父安排。

## fresh-verify 的受控 umask 夹具修复（986 后独立增量）

原986 fullCI的既有public console精确有限summary定位到step11 `preview-tests`、
exit1/assertion，tail未截断但无具体TAP计数；不等于恢复runner-local stage.log。
同986的本地foundation显式PG full、exact fresh full及cold单例均过仍是各自证据，
不追溯解释原CI所有失败。cold console无该summary格式，仍unknown，不扩scope。

范围/AC：仅P2-09/AC69/70的Node测试producer-layout夹具与正例回归；权限/schema/
生产行为零变化。保持ci-step的umask077、inventory声明mode/hash、Source闭包和
production loader/ownedObject guard、原断言与超时。只对本次owned TempDir新建
source文件显式设置既有约定mode；目录仍private0700，不放宽任何生产路径。
保留原8项retention case分母及主core11/OIDC9，不新build/PG/Docker/browser/native/
CI/fullverify/宿主root操作，不push；修复后集中一个实质commit交原两轴增量review。
沿原预算，无新增受管资源，原TempDir t.after精确清理，P1/human均不操作。

开发命令：固定clean986对同一原 `node --test --test-name-pattern='retention control'
scripts/preview.test.mjs` 仅初始umask022、077各一次；022 exit0，077 exit1，分别
8/8与两项有效正例失败（其余6项过）。首个真实生产guard断言为retention-control:53
`modes.includes(st.mode & 0777)`，source路径验证堆栈经closedSource进入；不是auth/
网络失败。后续先补原正例的实际file-mode/目录mode回归取得数值红，再最小修复；
修复后同8项在077、022均须绿，加既有source快照低成本回归、语法/diff检查。
原986及该两受控基线私有日志分属保留，不把局部绿叫最终新HEAD完整验收。

实际数值红：只加原正例的模式回归，未修producer前在077下同一case exit1，
实际0600（384）!=声明0644（420）；不是仅从umask推算。最小修复在此夹具写完
新source文件后显式chmod0644，与真实snapshot producer保持一致。原正例同时核
shared/private两树每个source文件的声明mode、所有父目录ordinary/当前UID/0700。
修复后同8项在077与022各一次均8/8、0skip；077下另3项既有source snapshot/
private checkout/artifact路径拒绝回归3/3，node语法/diff绿。Node24.22.0，总耗时
秒级，无Go/build/PG/Docker/browser/native/CI或新受管资源，原t.after清理全部TempDir。
已证明该夹具的确定mode缺陷及其红绿；原CI未导出具体subtest/断言，仍不声称解释
所有preview失败或恢复旧私有日志。cold原未知保留；本增量固定后待独立review与
新HEAD适用最终验收，当前不push、不跑全套，不挪986已完成结果。

## 2b196 后：完整 case 与镜像准备的有限失败反馈

固定2b196的显式PG完整本地验收成功；完整CI49264255914的core10/11、OIDC8/9与
strictTLS准备失败仍阻塞gate。本机同批制品单例获得onboarding:186 screenshot10s
真实红、cold未复现；随后唯一实际页面overlay首张1903ms成功即停止，无前台/viewport
后继对照，不是修复或原case验收。旧来源和私有receipt保留，不追溯归因。

本批scope/AC：只补P2-09、AC69/70的既有安全反馈，不改产品、schema、permission、
身份或资源权限。原UI/cold完整case通过现有TunnelBrowser的局部生命周期方法捕获
首错，将recordFailure的有限结果写入普通attribution并原样重抛；report/close仍执行，
其次生失败也令case失败，且不覆盖首错。有限投影补明确screenshot API及遗漏的两个
固定源文件，限制行列/数量，拒绝任意文本、URL、伪文件和自定义getter。cold初始
launch与login按钮等待分别记录A/B明确阶段；不扩大results通用解析器。

镜像准备保持原digest、prepare opt-in、inspect→pull→inspect顺序、15s/120s
AbortSignal、预算和原Error/cause/CLI退出。只将真实失败对象关联到固定imageKey、
pull或post-pull-inspect操作、由真实signal/DOMException/有界exit证明的有限outcome；
未知仍unknown，不从message猜timeout，不发布命令、路径、stderr或私有image日志。
复用原JSON失败出口，不新增runner、manager或报告平台。原core11/OIDC9、180s、
retry0及每张截图10s不变，不改截图/认证/字体/等待行为。

本批编号子AC：P2-FB01完整case首错恒等、普通attribution及report/close次生失败；
P2-FB02固定文件/operation与有界位置、拒绝任意文本/URL/自定义getter；P2-FB03
冷启动A/B初始launch/等待/观察的准确阶段；P2-FB04镜像pull/后置inspect及实际
timeout/cancel/exit的有限证明、原执行次数/deadline/Error/cause/成功合同不变。

开发权限矩阵：仅读写本worktree上述测试/反馈模块与本任务私有日志；Node单位只用
execute stub和owned TempDir，不调用Docker/宿主root、真实budget聚合、PG、browser、
native、build或CI。资源预算仍>=5GiB持久空闲/<=8GiB scratch，不调高。变更后按严格
影响矩阵仍需最终完整local+显式PG及fullCI/gate；本开发阶段只运行受影响的
`node --test scripts/tunnel-attribution.test.mjs`、local-verification中明确镜像preflight
name选择、相关node语法与`git diff --check`，实际producer的错误恒等/次生异常/安全
负例先红后绿。一个集中clean实质commit交原两轴增量审，不push。

停止条件与后继次数：本批无真实环境运行。审后若父另安排，仅一次既有诊断
`ci-lanes: tunnel,tunnel-oidc,strict-tls`（原release依赖、完整原分母），非merge证据；
unknown/准备失败即停，不自动加字段或再跑。只有具体红才能进入因果修复；收敛
final HEAD再按授权完整验收。P1/PR55/旧human六容器与36929入口均不操作；旧nested、
R3、截图/cold/strictTLS未知边界不因此关闭。

实际开发结果：新增完整case/finite/cold初始阶段4项先在旧producer上全部红（缺
生命周期方法、screenshot/file投影）；镜像新增2项在旧producer上2/2红。集中修复后
`node --test scripts/tunnel-attribution.test.mjs` 19/19绿，包含真实普通report文件、
capture/report/close/发布失败、首Error恒等、getter读取0、URL/伪文件/行列上限。
`node --test --test-name-pattern='preflight requires only images|image preparation
feedback|image feedback rejects' scripts/local-verification.test.mjs` 4/4绿；execute
stub真实走原inspect/pull/后置inspect，核各分支调用次数和原15s/120s信号、实际
DOMException/abort signal而非message、exit范围/未知getter/未知镜像、原cause与
wrapper无exitCode、原无identity拒绝和成功结果。未运行该文件其它budget类测试。

7个受影响JS/MJS的`node --check`、web中`corepack pnpm exec eslint
tests/tunnel.spec.js tests/tunnel-oidc.spec.js`及`git diff --check`均成功。Node24.22.0，
日志仅本任务私有feedback-repair目录0600；owned TempDir由原t.after清理。0真实
Docker/PG/browser/native/build/CI/fullverify，未改变产品行为或关闭历史根因。本源
仍需父安排原两轴增量源码复查，允许的后继诊断CI必须另获具体启动安排。

## P2 正式接入体验实现（独立集成增量）

最新fetch main ca4d3efc832b07b45345a1a7ff9ade6392b1e829（较已知871554只增加PR56
体验交付规则，无新产品代码）。从该main创建feat/tunnel-onboarding-experience，
显式no-ff合入冻结09dce00e913392aacb1f23bf2265825d9578eed5，集成基线
f228abebeaaa630934db0aec58d7f18ed5c8244f；无冲突，不改P1/P2历史，不合并GitHub PR。
后续review范围仅此integrationBase..UIHEAD。视觉/交互基准为独立原型de767421，
父/root已实际图与流程内部体验review通过；该原型只内存，不是正式产品运行证据。

主任务：新建应用→保存配置→概览/继续三步→下载与本机准备→注册与连接→指定验证
→概览打开应用→返回/修改。首次、进行中、已接入、故障、缺权限、结果未知分别有
状态与下一步。experience owner仍父/root；实施者先自查真实页面与图片，再父亲自
走查及独立review，不能以截图存在或CI代替体验结论。

Scope仅onboarding.vue、OnboardingSteps.vue、tunnel.css，必要的现有展示组件小适配，
原tunnel-onboarding driver/原UI spec/受影响既有state tests、012及必要维护说明。
不拷原型HTML/模拟bool；不改backend/API/auth/permission/DDL/Go/deps/工具链/CI选择器/
超时/预算，不新工作流框架或全站chrome。技术与安装信息可收纳但不可删能力。
权限矩阵不变：setup读需关联read；新建/编辑各自create/update；准备artifact；
材料及注册记录credential；verify及全集read/probe；详细diagnostics+read；打开
connect，各自服务器查权。无artifact的registrar可明确确认同事准备，无额外授予。
Schema/迁移/API变更0；不加后端ready字段。

UX01正式：限宽新建→保存概览→继续三步→真实验证→打开/返回；末动作纯导航。
UX02正式：agentStatus实时主来源；注册/在线/准入/目标验证和诊断分开，未取新诊断
只能标本次验证时可达/尚未核对，读失败/无权不能伪造失败或绿色；版本/状态/目标
修订变更撤旧目标facts，改名保留proof，目标修改重新验证。
UX03正式：已接入默认概览；编辑显式drawer；平台/Source/Build/SHA/size/安装命令
按需展开且可复制原值，配置/CA/ACL入口不缺。PageContainer/StatusBadge/既有token。
UX04正式：same-fingerprint后台refresh不adopt现有草稿；operation归属独立于读取seq，
保session/view/revision快照；create unknown原request幂等GET，PATCH unknown显式重读；
取消先核对不重放。概览/向导切换不卸载控制器，CIDR/手动确认/unknown保留。材料
关闭/权限/退出/epoch同步清秘密。drawer dirty确认/版本冲突/焦点返回与前后步聚焦。
UX05正式：实际1440/390/320长内容/键盘/底部/图片亲看，不仅assert；父看真实新页。
UX06正式：真实API/真实权限/真实WSS，不把原型数据或旧artifact当新源；记录精确
Source/Build、原fixture网络边界与人验loopbackHTTPS差异。
UX07正式：独立新preview/allocation/端口，排除40351/42781/33401/36929；源码和体验
收敛前不push/CI/fullgate。当前目标为可运行可review增量+原UI定向结果+新真实预览；
后续父走查/独立源码review后固定候选再完整localPG+fullCI/gate，不冒P2全部已通过。

验证入口：复用原Node24/pnpm10.34.8依赖，受影响state/ESLint/SFC或web build先反馈；
布局/API收敛固定clean开发candidate后仅必要一次同源受管preview build与原core UI
case5a8fe03a3184b72f755e-d5d5595a246cc7e9ba2a（core11/OIDC9、180s/retry0、截图10s
原值）。driver先按可见用户动作打开编辑/准备，再断言；保heldResponse后台竞争、
unknownPATCH/原request、单次mutation、互补persona/故障B/真实准入访问及三宽截图。
预算仍>=5GiB持久空闲/<=8GiB scratch，原manager/owner方式，新owned资源精确清理，
人验preview保留并提供stop。失败先本机私有首错，不猜auth或盲全套；不新增观察平台。
最终矩阵因运行UI/case变化选严格完整本地+显式PG/适用专项/fullCI，此阶段暂不执行。
旧截图/cold/strictTLS环境及R3/nested未知均原归属，不称本次改版修复其原因。

正式UI开发检查：独立worktree为tunnel-onboarding-experience-implementation，
现有依赖通过只读node_modules链接复用（锁文件不变、不修改共享包）；Vue SFC两页
编译、受影响ESLint、node脚本语法、diff检查成功。开发web生产构建exit0；随后
setup未知结果显示细化由SFC/状态回归核对，尚不冒同源release成功。现有
page-read-failure回归追加实际SFC script+真实Vue响应性7项（非浏览器/授权证明），
连原4项+真实CIDR/CSS2项共13/13，核权威准入不要求credential、不凭在线生成可达、
验证即时/纯导航/草稿、版本/状态/目标失效与改名保留、失败读与unknown、operation
busy归属、精确B不fallbackA及setup PATCH未知锁。原session8项此前受影响检查亦绿。

现有driver保留原case/分母/180s/retry0/10s截图；明确打开编辑、准备和SHA原值
披露后再断言。模态编辑背景链接不可操作，dirty路由守卫改由真实浏览器Back触发，
仍要求继续编辑后路由/输入不变，不使用evaluate改DOM或绕过守卫。后台权限刷新、
heldResponse、未知PATCH单次提交、互补persona、故障B、授权停用后准入与实际访问
原oracle保留；成功保存关闭抽屉，检查busy转为关闭后编辑入口重新可用。

本轮新私有根/tmp/starter-tunnel-ux-w5msxt7j，state/build/reports分别0700，
environment0600，disk原budget-only已过（>=5GiB/<=8GiB不变），不复用旧manager。
开发候选固定后才用原preview build→原core UI单例；该轮新Source/Build、原始私有
日志及资源清理将写本根既有结果，未知首错先最小诊断，不自动全套/CI。新人工预览
仅新allocation/loopbackHTTPS，原40351/42781/33401/36929保护不变。

062d首次同源release成功（ec72ffe7，Source585e981a），首次UI准备因新manager无
签名browser包失败，0case/清理成功；复用既有prepare-browser-apt --from固定已签名
包并重验signature/hash，旧缓存只读。本任务失败前置留下的空700 cache目录先核
owner/nonlink/无ready/空后rmdir（不清共享缓存）；随后包准备通过，源码/制品未变。
原UI实际首轮执行红，清理成功：unknown PATCH后模态抽屉让全局“刷新权限”在背景
不可操作，backgroundRefresh等不到capabilities响应（helper:175/30）。这是新模态
恢复入口的真实接缝，不能归因认证或旧截图。最小修复仅在本页drawer unavailable
区域提供既有refreshContext的显式按钮（有限error、保留输入、不重放mutation），
driver从当前具名dialog内点击该实际入口，原单次提交/权限refresh检查不减。
不修改context/auth/API或超时；补实际本页恢复函数低成本回归后固定后继源再构建。
旧062d红与0case前置独立保留，不能挪用为新HEAD通过。

模态恢复入口修复的实际回归：受影响ESLint通过；page-read-failure实际producer
12/12（原4+本次8）通过，新增恢复函数只调用既有上下文refresh、不改draft、不
重放写，失败仍有限error。下一开发候选再次冻结后仅同源release+原UI单例必要复验，
不以原062d构建覆盖后继源码，不触发full/CI。前轮run6e003d9e已清理成功，首个
runb1112e2e为签名包准备0case；包准备的空目录拒绝与显式修正归环境，不归产品。

7f64同源release成功（f1ece83e，Sourcef8d1dd60），原case实际红且清理成功；modal
内权限恢复/未知PATCH及原幂等/实际前半链已绿。后台draft两个子断言红及后继站点
selectOption首错不能按用例名归因。新owned真实preview（暂为诊断7f64）同制品
已真实seed/注册/准入；1440、320、320 forced实际held刷新均未复现字段缺失，
不据此修业务。秒级真实“打开→取消→旧helper”明确复现：关闭动画仍visible，
旧helper返回但动画结束没有editor；同页改为真实点击修改入口则实际打开。只修
driver误认关闭DOM为打开的准备前置，不加sleep/超时/重试。

另原case calllog精确为select已启用但did not find some options；h.ui创建19
分页站点，服务按UUID排序仅首20，不能假设特定A一直在列表。driver改从既有
站点详情“在此站点接入应用”真实入口获取独立查权的明确站点（现有getSite路径
会加入可见选择），首轮仍显式清空→选择以保held select测试，reload后再次清空
确保原原子新建站点/设备断言不变。无广域list/后端分页改动/参数授权或负例删减；
不追溯宣称旧R3/历史CI同因。

本批状态回归还证实两实际SFC接缝：material核对只返回注册记录，第二个连接读取
挂起期间曾短暂复用旧admitted；用真实await barrier先红，改为等当前agentStatus
才恢复当前状态。新verify失败、版本未变时原成功targetObservation曾残留，先红
后在新verify或本应用diag开始时撤旧观察；权威准入仍以GET状态为准，不新增ready。
这两个是UI表示/操作一致性修复，绝不改backend/admission/权限。集中三类修正后
再固定候选做必要同源构建/原case，不盲全套或CI；7f64诊断preview不是最终交付。

与该站点前置相关的实际load单位还复现：背景首20目录替换会丢掉已经明确读取并
选中的站点option（fields.siteId仍有值）。本页仅保留该既读行作已选草稿，未增加
任何查询/列表范围；最终保存仍原parentVersion和服务端实时查权。readonly snapshot
不是准入证明，权限变更仍旧view/tenant guard清除。先红→绿，帮助说明标当前草稿。
不靠增大list limit/给未读ID编选项来换测试绿。新回归与前述短浏览器对照独立记录，
历史R3仍不追溯归因。

集中修复后的低成本结果：受影响ESLint、JS语法/diff通过，实际producer状态/CSS
18/18通过（含前述两个状态先红后绿、关闭动画helper实际调用、背景目录选择草稿
先红后绿）。真实浏览器短对照diagnose-closing在同一7f64实际页面得到关闭中
visible=true→旧helper返回→结束无editor，正确点击重新打开；不是synthetic页面
或修改业务DOM。该诊断preview仅7f64，将精确退役后保留其私有结果/截图；后继
新preview必须新Source/Build/allocation，不覆盖任何用户既有验收入口。

4bd正式UI独立双轴审查未通过，去重四项P2阻断，本批集中修复而非逐项构建：
UX-R1：409后原生表单提交仍可到editSetup；所有提交入口共同检查conflict，只有
显式读取当前配置成功才解除，不改变双version/unknown/dirty/operation归属。
UX-R2：步骤顶栏不能在child unknown或setup unknown时显示旧在线/准入为当前事实；
与概览共用可靠状态判定，未知表述为待核对，不假造离线。
UX-R3：verify已返回有限结果后，权威agentStatus读失败必须撤旧当前准入；保留
合法failureApplicationId B及交接/独立诊断约束，不把读失败丢成旧成功或重放写入。
UX-R4：agentStatus与artifact preparation读取分别处理；准备读取失败不能否定
刚成功读取的当前准入，也不能补artifact/credential/connect等独立权限。
对应正式UX02/04与原P1恢复、P2全目标集诊断AC；权限矩阵和schema影响均0，允许
改动仅现有两Vue页、实际SFC状态测试及此记录。原错误/取消/epoch/迟到响应防护、
资源预算、core11/OIDC9/180s/retry0/截图10s不变。使用已读MWG forms指南，保留
原生form语义与独立提交防护。本批先实际SFC红→绿，再受影响ESLint/SFC/diff；不跑
新browser/case/build/PG/fullverify/CI、不push，固定一个实质commit供4bd..新HEAD
增量复查。完整最终验收仍按严格矩阵后续安排，低成本结果不冒浏览器/授权通过。

现有唯一4bd人验attempt已自然完成：真实登录、下载SHA、配置/复制fallback、注册
核对、指定验证、诊断、实际目标200/1024bytes和390/320长内容通过；浏览器已关闭，
新环境43629保留运行。已亲看当前1440概览及390/320截图，主次/长地址换行可用；
它仍运行4bd并具有上述已知问题，不刷新或销毁、不用它代替后继源码验收。原core
36子step通过而首1440/fullPage截图10s红的整case仍failed，其他历史红分别保留。

同批父亲看4bd三宽图后补充保存回执矛盾：成功保存仅显示“配置已保存。”，未确认
上线/可达提示留给权威事实与未完成面板；不用历史notice冒动态状态，不新增机制。
四项修复的实际SFC反馈：原4bd+新增六条回归，单文件22项中原16绿/新增6红，分别
为原生入口未disabled、实际submit在conflict仍写、步骤顶栏unknown仍显示当前状态、
verify后GET404/503保留旧准入、准备503撤掉成功状态。不是浏览器Enter证明。
修复后单文件24/24，加原CSS2/2共26/26；另两条核verify后权威读barrier期间立即
撤旧准入、取消后迟到读取不能复活proof且不重放mutation，以及GET失败后有限B
仍可按独立diagnostics权限诊断、失权拒绝且不fallbackA。成功读取当前状态与安装
准备分支独立；GET失败不把已返回verify有限结果当未执行或丢掉B。若verify返回
通过而当前状态未核对，其回执只描述“本次验证返回通过”，不宣称当前连接已准入。
409后直接submit及原生提交入口都阻断；显式reload失败仍保留conflict和输入，读取
成功才采用新双version解除，之后提交只一次。现有取消/own/session/revision防护不减。
受影响ESLint、两页真实SFC script/template compile、JS语法、diff检查通过。最初
测试编辑的路径/字符串准备错误在实际红例前纠正，不计产品红；实际红日志为后继
有效22项（16pass/6fail）。reviewer原单文件16/16与实施者此前16+CSS2=18口径分开，
不合并独立review计数。本批未新跑case/browser/build/PG/full/CI，不push，4bd人验
43629保持原Source/Build；后继源需增量复审与另行必要真实验证，不挪4bd通过证据。

56b增量复审原四触发及notice关闭，但新增/遗漏三项P2，当前批集中修复：
UX-R5：同步保存notice的原driver两处精确用户文案消费者，rg查旧字串，不改业务
oracle/时间/分母，不靠昂贵case发现静态契约不一致。
UX-R6：create与PATCH冲突恢复分开。create409后显式核原request是否已保存，再读
当前批准entry/所选site和单Agent版本；确认不存在且全部读取成功才允许用户主动
再提交。title/target/选择/原requestID保留，不自动mutation；读失败/选择改变/epoch
失效不解除。若原request已有记录，保留草稿并给显式打开该已存接入的路径，禁止
再次create；PATCH仍仅显式reload成功采用当前双version，不改原unknown恢复合同。
UX-R7：已确认verify POST有限回执与当前连接proof分离。后续读取取消不得清掉
同一session/view/目标和Agent版本下的失败B；取消已知POST后的读取与POST本身
未知分别提示。当前准入仍须权威状态，不保旧proof；B独立读取/诊断不fallbackA。
新verify、目标/Agent/approval版本和会话/视图边界清旧有限回执，不能无限保留。
权限矩阵/API/schema均不变，允许现有两Vue页、原driver的两个文案消费者、实际SFC
测试与此记录。先低成本实际SFC红→绿/语法/lint/SFC/diff；本批无build/browser/case/
PG/full/CI/push，无新资源或框架，固定一个56b..新HEAD实质commit供原两轴复查。
43629仍4bd不刷新，原36子step绿/整case截图红与全部旧preview/P1分别保持。

本批实际反馈：56b原脚本+加强/新增actualSFC与文案消费者共35项，27pass/8fail：
取消后B丢失、旧notice两处等待、新建冲突不能显式核对依赖、两种迟到边界、已有
原请求覆盖草稿、session/view有限回执未清。首轮新增barrier等待原实现根本不会
调用的site读取，已精确停本次owned Node父/子（非产品运行），改为race实际核对
调用与原函数结束：缺读取立即明确红、不引sleep/业务timeout；上述35项红为修正
后的有效完整结果，0cancel。无浏览器/资源运行。
修复后actualSFC/消费者41/41+原CSS2/2=43/43。覆盖：create409原requestID不变，
GET404只表示当前可见未找到；成功核entry/site/单Agent当前版本后保留全部输入和
dirty，只有用户再点保存才mutation。request/entry/site/agent读取失败不解锁，换
选择/epoch迟到不改草稿和版本，入口不可用/设备已替换拒绝；找到原请求则保留
输入/锁，提供原setup显式链接（原dirty导航确认），不直接adopt或重复create。
PATCH原reload恢复不变。driver仅两精确notice同步，rg scripts/web源码和测试旧
notice=0，原标题/等待/业务断言/分母不变，不以静态单位冒实际case通过。
有限verify回执与proof分别失效：已知POST先读取有限B的当前可见元数据，再读
连接状态；取消后续读为verify-status，取消尚未返回的POST仍verify未知。B保持
原独立诊断权限，不因当前连接未核对改A；仅GET核对不重放POST。新verify真正
开始时清旧回执，目标/设备/approval版本、tenant/principal/setup与session/view
边界同步清B，迟到响应不能再挂回。unknown/statusReady只撤当前proof和可达观察，
不清同一安全版本已返回的有限回执。无新后端ready/权限/接口或通用workflow。
受影响两Vue+实际SFC测试ESLint通过，两页script/template编译通过，driver/state
JS语法和diff通过。driver不在web ESLint适用范围（首次命令明确ignored warning，
未计driver lint通过）；driver改动仅两个字符串并做语法/精确消费者回归。本批无
新build/browser/case/PG/full/CI/push；新源码仅供56b..后继HEAD独立增量复查，
所有4bd preview/旧human/P1与原截图/其它历史失败归属均不变。

461最终完整验收已自然结束：本地显式ownedPG完整verify一次exit0、PG/source
exactcleanup success；同源fullCI49326384768原cold B edge-persona-callback的
locator.waitFor超时阻塞gate。后继最短原persona链在明确Docker Hub匿名postgres
pull授权EOF环境恢复后仅执行一次，helper绿即停NOT REPRODUCED、全清理，不改
认证/路由，不用本机绿关闭CI历史。下一批仅补既有失败现场接缝，原验收记录不改。

本批scope/AC UX-D01：prepareEdgePersonas仅保当前edge page/key，SSO点击前限定
观察此页exact origin的GET /api/starter/me、/api/starter/capabilities，最多8条，
仅相对时间/整数status/finished/failed，不读headers/body、不发新GET。成功不加
页面读取或业务动作，finally卸监听。UX-D02：原catch在context.close前一次<=1s
只读snapshot，复用viewObservation/routeClass，有限origin/path/hash类别、ready
枚举、工作台/账号heading可见布尔与有限alert数；失败/超时明确unavailable，不
造false事实，不输出rawURL/query/hash/HTML/locator/stack正文。UX-D03：原Error
恒等抛出、原close/首错归属保持；采集次生错不替首错，普通report可见有界输出。
新有限路径只精确tunnel-personas.mjs，不泛改results parser/快照平台。判别预测仅
为：仍idp/callback/login→回调未完成；已应用但精确context GET未完成/非2xx→读取
缺口；其它route/account heading→已提交其它SPA视图。尚无因果结论。
允许现有personas/attribution最小接缝、原Node安全测试和012；权限/API/schema均0。
原9/180s/retry0/10s/URL与heading等待、前台/字体/网络资源/认证均不变；仅开发
producer Node安全红→绿/语法/diff，不运行browser/镜像预检/budget/build/full/CI。
固定一个clean实质commit，ci-lanes:tunnel-oidc仅供审核后父安排唯一原9诊断CI，
未审前不push；partial不为merge证据。保461原gate红及所有human/P1/PR57Draft。

本批有效低成本红：原461实际helper/catch+新增Node producer测试26项20pass/6fail，
覆盖原普通report无B失败现场、拒绝/超时/getter未知无表达、采集错替首错及缺少
有限request producer。修后30/30（新增精确account分类/原helper文件白名单、IdP/
callback类别与scalar拒绝、close次生错和监听部分安装失败）。测试执行实际catch、
实际viewObservation浏览器闭包（Node VM合成DOM）、实际普通report写出，非源码
字符串镜像，不冒实际浏览器或CI现场。失败B一条snapshot进入普通attribution，
8条容量、错origin/query/path/method拒绝、status非法留null、headers/body getter0，
秘密/rawURL/源码stack正文不进普通report。原第一Error恒等、context.close仍执行；
失败采集/超时<=1s为unavailable且未知bool/count为null，成功新增DOM读取0并卸监听。
close自身若失败会留有限phase且使成功路径失败，已有主失败时不替主错。
实际DOM字段仅当前工作台/账号heading可见布尔、ready及alert count（上限50），
不是页面内容；只增加account固定route和tunnel-personas精确源码路径，原成功
viewObservation不增加evaluate调用。未调整waitForURL/heading/字体/前台/业务网络/
CPU/Mem/9分母/180s/retry0/10s。受影响Node30/30、脚本语法/diff通过；ESLint显式
沿现有flat config检查三个mjs通过（首个CLI配置模式/随后finally语法先纠正，不计
产品红；未关lint规则）。本批无budget/镜像检查/browser/build/PG/full/CI/push。
下一步只提交父461..后继小增量复查；尾注tunnel-oidc供审核后唯一原9定向CI，
不先执行、不用partial或本机诊断绿替换461完整CI失败/未知因果，全部human保留。

cf606b增量复审：Standards0（独立30/30）；Spec1 P2阻断（源码推导，非browser红）：
failure模式只按rect判可见，visibility:hidden/collapse仍有rect，可产生heading/alert
假阳性。本独立修复仅可见性谓词+现有实际闭包VM负例及此记录，权限/schema/API0；
保留rect处理display:none，computed visibility排除hidden/collapse，样式不可得仍
unknown/null且原Error不变。先VM hidden/collapse红→绿/visible与style throw回归，
原30项保持；无browser/build/budget/CI/push/等待或资源变更。仅cf..后继固定源供
父复核，原cf Specblocked历史保留，诊断footer仍tunnel-oidc，不冒原461gate通过。
实际闭包VM先红34项31pass/3fail（hidden、collapse、style throw/未知值）；单一
可见性谓词修复后34/34，原30项不减。visible与display:none空rect正反例保持，
样式读取throw/未知computed值仍unavailable/null，主Error恒等/context close保留。
受影响ESLint/语法/diff通过；这是Node VM证据，不是browser复现或原CI根因修复。
