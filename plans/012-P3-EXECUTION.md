# 012 P3 维护、健康历史与受管预览执行记录

状态：实施中，非整包通过。唯一实施者沿用原 agent；体验 owner 为父/root。
2026-12-15 再 fetch 后 main 为 `ca4d3efc832b07b45345a1a7ff9ade6392b1e829`。
Paseo workspace `wks_22f5455b7a319707`，分支 `feat/tunnel-operations-history`，
工作区 `/home/jiahua/.paseo/worktrees/11my3o3u/tunnel-operations-history`。
从 origin/main branch-off，再显式正常 merge 已交付 `00500f03970ed463e49e000567abff93ce6887e1`，
integrationBase 为 `1bc28d0b26f1871058b4f934d33cecd9e4e1d975`。
旧 PR53/54/57 未合并/改写；未来 stacked Draft 依赖 PR57，独立 review 仅本 base 后增量。
P2 的 full49350122641/localPG 通过只归005，不计本包通过；历史失败原因仍原属 unknown。

## 范围、旅程和分包

整体依 012 主计划5.1–5.3/8/9与 AC31–40、63–68：维护编辑/改名/停用/设备撤销轮换、
断线与未知恢复、本机 ACL/CA 变更重启验证；单Agent人工升级/回退；有限持久健康历史；
现有 Environment/Dataset/Process 的有限 tunnel profile up/status/routes/stop/recover/refresh/destroy。
不做 P4共享gateway、P5 SSO、P6 HTTP交互代理、多Agent、HA、自动签名升级、外部通知、SLA或新平台。
保留核心不依赖KC、core11/OIDC9原分母及全部授权/时间/CPU/内存/网络预算。

第一可用切片 P3-A：从应用概览进入“维护接入”→核当前独立事实→按明确影响撤准入→
核对当前状态→本机修正/重新验证→返回应用。复用已有真实 API，非 mock 安全成功。
普通重启不引导轮换；准备、材料、验证、诊断和连接仍分别授权。应用编辑沿原 drawer，
不把所有站点/设备 CRUD 常驻堆进概览。后续 P3-B 健康/profile/history，P3-C 双真实构建升级，
P3-D 既有受管preview收口，相关高风险决定先集中设计review；A 不等待它们停工。

主要状态与下一步：

| 状态 | 呈现及下一步 |
| --- | --- |
| 在线、已准入 | 独立显示在线/准入/本次目标观察；打开应用或维护，不默认下载/轮换 |
| 离线/复验中 | 说明保留有效凭据，在主机核服务/CA/WSS；重连按原固定目标复验，未重放业务 |
| 明确撤准入 | 标明影响本站全部启用应用及活动流；保留注册凭据，重新指定验证后恢复 |
| 写入结果未知 | 当前proof待核对；只读核当前版本，不重放撤销/轮换/验证；失败保留未知 |
| 无对应权限 | 可读事实和交接标识；不补grant、不请求credential来展示概览 |
| 目标可达/健康未知 | 只表示本次有响应；401/503不等于健康；无健康配置/样本不画绿或假趋势 |
| 健康历史失败 | 保本次有限结果和 historyStored=false，历史不可用不映射离线或成功 |

## 编号 AC 与权限

P3-01/AC31、34、35：维护入口、保凭据恢复、明确对象影响、unknown先读回与无重放。
P3-02/AC32、33：改名不撤proof；目标/启停安全变化撤旧观察/流，版本与审计不减。
P3-03/AC36：两份实际可信兼容构建的stage/切换/坏候选回退，凭据保留，真实原生服务验收。
P3-04/AC37：追加迁移/最小grants/整库restore及信任重置消费者闭包。
P3-05/AC38：HEAD/GET、安全相对path、精确/默认status、真实WSS/TLS/ACL、有限截止。
P3-06/AC39：UTC历史7天/每deployment1440/global100000、有限清理及当前owner联合授权。
P3-07/AC40：1h/24h/7d趋势明细、连续3失败/恢复、deferred未知不计失败、存储故障可见。
P3-08/AC63–68：同manager真实生命周期、ready/smoke分离、保数据/身份/URL、exactcleanup。
P3-UX01：维护任务进入→动作→结果→返回，真实1440/390/320、长名/键盘/焦点；实施者亲看、root实走，
体验审阅与源码review/技术门禁分开。模拟/待API部分明确标记，不用假按钮冒完成。

| 动作 | 现有/拟新增授权及范围 |
| --- | --- |
| 概览/维护事实 | 现sites.read+agents.read+applications.read；tenant/owner不变 |
| 编辑应用/停用 | applications.update+read+sites.read，同快照/版本/事务审计 |
| 设备改名/停用 | agents.update+read+sites.read，原generation合同 |
| 撤准入 | agents.unapprove 动作，即agents.verify+read+sites.read；精确approvalVersion |
| 轮换/撤设备凭据 | agents.credential+read+sites.read；不得因read/verify自动调用 |
| 指定验证 | 现agents.verify +完整appset read/probe，同SQL Decision/ABA与nonce |
| 诊断/连接 | applications.diagnostics 或 connect，各自read；不互授 |
| 健康配置/主动检查/历史 | 提案新增applications.health.configure(write)、health.check(read)、health.history(read)，
| | 各含app/site read；后台opt-in另health.schedule(write)，不得借普通probe自动后台化；待设计review |
| 下载/升级批准目录 | runtime只读operator目录；主机root显式操作与站点业务权分开 |

P3-A 权限/schema/API变更均0；直接调用已有后端，不搬PoC身份/allowlist。

## 高风险接缝设计提案（未review，不先改授权/DDL/wire/root操作）

### 健康配置、授权与采样

现 `agent_diagnostics.go` 只有到达性、Healthy=nil；`agent_verification.go:checkFixedTarget`
固定HEAD /，不是健康实现。新增有限模块内 `healthProfile`/`healthSample`，不改原verify的到达语义。
配置DTO仅enabled、HEAD/GET、相对path、可选单个expectedStatus、version；默认200–399。
path限制为起始单/、最多512ASCII字节、无query/fragment/%/反斜杠/点段/双斜杠/控制字符，
不允许origin/认证头/body/redirect。配置相对已批准base，host/端口/TLS/CA/ACL全部复用真实通道。
profile revision独立于routing安全修订：健康path/status改动只清当前健康观察，target变化撤安全proof。

后台只在有权人显式opt-in后采样。提案持久保存 schedule授权人accountID/tenant/app/profile revision，
是可撤销的监测委托，不是browser session或永久角色授权；每次资格/最终提交用identitystore单SQL
当前live account/member/role键范围复核，撤权只停止该监测，不撤他人业务准入。
不能构造假的人类session或用tenant-owner绕过；拟在 access/identitystore 内加明确scheduled授权投影接缝，
复用现snapshot决策，不在tunnel另拼身份表/伪造identity.FromContext。此接口需父设计review后再实施。
profile写入先identitystore.Locked，继而site→app→profile；网络零DB锁/Module mutex。
后台开始捕获profile版本、target routingRevision、agent generation/connection nonce/approval revision，
结束重查资格和所有fence；过期/撤销/deferred不发布healthy事实。不重放写入、不持锁等WSS。
后台唯一goroutine/最多1inflight、每app默认5min，按稳定ID有界轮转；一次query<=100候选，
deadline沿原2s，总容量沿global16/edge8/pending16/site限制，不新增无限队列/worker；stop取消并join。
存储错误保真实本次结果，有限historyStored=false；scheduler错误不终止业务连接。

### DDL、grants、恢复及容量

当前ledger最新0018，暂拟0019（实际写入前再核），仅追加checksummed离线迁移。
profiles 独立app FK+tenant/owner/schedule actor/version，samples FK当前app/profile revision，
只存UTC时间、finite code/stage/requestId/latency/status、online/reachable/healthynullable；不存原地址DNS/secret。
7天/每app1440/global100000逻辑上限；插入与有限清理同事务并串行容量行锁，超界清理未完成则
本次historyStored=false，不无限DELETE/全表加载，不暗称物理文件上限。每次清理最多256行，批次有界。
新/旧行不伪填健康：旧app无profile、无样本；显式opt-in才后台采样。display rename保原profile身份，
target修订使旧样本标历史配置，不冒当前proof。审计同事务；样本遥测非人类操作审计，不记录原错误正文。
最小runtime仅新profile所需SELECT/INSERT/UPDATE，新sample SELECT/INSERT/有限DELETE，审计仍仅INSERT。
消费者必须同步：`tunnel/schema.go`精确schema/index、`deploy/starter/tunnel-grants.sql`、offline migrations/checksums、
runtime disabled-schema测试、`grants_postgres_test.go`、`runtime/runtime_postgres_test.go`依赖DROP顺序、
`oidcauth/restore_postgres_test.go`/`tunnel/restore.go`离线信任重置、`scripts/verify-delivery.py:snapshot`
exact inventory/所有行hash、`scripts/tests/test_delivery_snapshot.py`、新库/旧行/审计回滚/PG+SQLite。
restore/profile reset须停scheduler，清monitor委托审批（保历史但标旧profile），无旧proof复活。

### 人工升级与可信兼容目录

实际 `agentmeta.Hello.Compatible` 当前是完整Info相等，module全部入口及恢复/诊断都依此；
`agentartifact` 静态校验不可变<=16MiB snapshot、真实Go平台/全stamp/SHA；不能仅改protocol比较。
提案operator显式只读可信目录最多2份完整Bundle（当前+approvedPrevious），各完整manifest/Source/Build/descriptor/SHA
经过原校验；模块构造冻结目录，不从Agent header/request/线上上传扩容。默认仍只当前，目录缺省不宽松。
用模块私有 exact-approved Info选择，所有握手/verify/恢复/诊断调用点一致；原Info.Compatible不全局变宽。
持久审批仍绑定实际hello完整Info，切binary换nonce进入pending并重新批准；普通同binary重连自动复验不人工重装。
离线目录撤回旧Build时断旧proof/长流；授权目录更改不是租户角色/凭据权限。
本机复用`edgeservice`固定根、instance锁、2slot与版本/owner/nofollow guard，新增明确stage/switch/rollback合同：
候选完整写入校验后保留current/previous；停旧确认退出→原子发布unit/record→启候选→真实管理验证/访问；
失败只回到已校验且目录仍接受previous，不自动降schema/改凭据。小journal仅本instance固定字段与版本，
未知结果先service-status；不能删除foreign slot/复用候选同ID冒不同字节。root系统动作仅专用Ubuntu24 CI。
待设计review后先两个真实受审构建最短原生proof，复用已验证native platform restore/exactcleanup，
不在最后全gate才发现同Build限制；本机绝不systemctl/useradd/chmod系统路径。

### 受管预览

读现 Environment/preview-tunnel有限入口；扩当前方法支持既有finite tunnel profile，
不新增第三manager/临时ingress控制器。up不更新；status分URL/processes-ready/完整ready/smoke；
stop保Dataset/CA/凭据/ID/端口，recover先核owner/source/ledger，refresh先校兼容且失败保旧/明确恢复，
不reseed/reset。公网无operator固定一层DNS/ingress则not-configured，继续严格私有TLS但不冒公网验收。

## 允许路径、资源与验证

允许 `web/src/view/starter/tunnel`/原API及必要既有shared/page接缝、原state/UI driver/tests；
`tunnel`健康与edge/service/catalog、access/identitystore明确授权接缝、runtime配置装配、追加migrate/sql、
grants/schema/restore与已有delivery/native/preview入口及tests、012与必要使用文档。不得为绿改安全断言/预算/CI选择。
第一切片只维护UI/原API接线+actualSFC回归，无schema/grants/授权生产变化。
私有root `/tmp/starter-tunnel-p3-w3nhoawq`；state/build分离0700，owner0600，尚无fixture/allocation。
原>=5GiB持久空闲/<=8GiB scratch不改；slots在真正分配前确认全新，绝不借human Dataset/端口。
保护35485/43629/40351/42781/33401/36929、P1/P2/UI/prototype worktrees及原证据，不stop/refresh/reseed。

开发命令按影响：actualSFC/finite纯函数 `node --test web/tests/unit/page-read-failure.test.js`，
受影响ESLint/SFC/CSS，Go原工具链 `go test -race`仅health/catalog/service定向；PG/SQLite实际边界与
native最短proof在具体安全设计review/原budget后新owned资源，失败先原私有首错，不叠observer/反复全gate。
体验收敛/pinned clean后才同源受管release+原UI case、亲看真实图/root走查，最终单次
显式ownedPG `bash scripts/verify.sh`、适用完整CI/starter-gate+独立源码review；旧005结果不可挪本包。
目前未启动新build/CI/full/PG/native/browser。本文是唯一P3任务台账，后续事实追加本处/原私有receipt。

## 早审收敛决定（替换上文提案中的待定接口，实施前固定）

父/root固定早审snapshot `433effd1915605477460898532303dd8c10a4b54d03a5388778416517cc0acb6`
为只读设计review，方向可继续，不是源码/资源验收。以下为此次集中修订的具体合同。

| 接缝 | 最小接口/持久状态 | 拒绝与恢复 |
| --- | --- | --- |
| 健康委托创建/撤销 | 仅真实authenticated `health.schedule` 动作；profile+delegation+audit同治理事务；DB保存随机委托ID、tenant/app/当前owner、actor、profileVersion、固定requiredKeys版本、version/state | 不收调用者subject/任意keys；失权、换owner、profile/target变更使委托suspended/revoked；不得自动regrant复活，需有权人显式新opt-in |
| scheduled查权 | `access.Guard.AuthorizeHealthDelegation(ctx, delegationRef)`，仅此特定用途；identitystore一条SQL从委托JOIN当前app/profile及live account/tenant/member/assignment/roles | 不加通用AuthorizeAs，不插假Principal/session到context；不接受任意accountID；返回同一原Decision约束当前app/owner；HTTP不能借此接口成为指定actor |
| 采样提交 | 开始capture AuthorityVersion+委托version+profile/routing/agentGeneration/nonce/approval，网络后治理锁内再次同SQL查权且全部相等 | revoke→regrant ABA使AuthorityVersion变化，丢旧结果；失权只停监测，不撤他人业务准入。结果未知/deferred不当健康失败 |
| 容量行 | 拟0019离线创建 `starter_tunnel_health_capacity(id SMALLINT PRIMARY KEY CHECK(id=1))`并INSERT唯一行1；runtime无INSERT/DELETE此行，SELECT+仅该列UPDATE授予PG行锁所需权限 | 不依赖易漂移计数器；索引bounded子查询只COUNT最多100001个全局/1441个本app样本，不加载行到Go；超界拒插且保本次结果historyStored=false |

所有手工/后台sample写入、清理、配置停用/删除、restore/reset共用容量串行合同。
完整锁顺序：**governance → site → agent → 按ID排序的被触app行 → approval → profile → delegation → capacity**。
只触子集时跳过不需的锁，不反向抢锁；网络阶段无DB/Module/connection锁。
最终fence+sample插入+容量判断一个事务；audit用于配置/委托动作，同事务失败全部回滚。
TTL清理只 governance→capacity，单次最多256行，绝不循环占治理锁；有独立timer进展，
即使无新样本/满额也清到期数据。历史查询始终过滤七天外数据，不用清理是否完成决定可见期。
scheduler单goroutine/一inflight在成功、deferred、无权、存储拒绝时均推进稳定ID cursor，
最多100候选后有限绕回，不补跑错过周期；下一次仍按每app至少5min。停用即取消并join。
当前app/site为软删除：scope JOIN enabled/deleted即时阻采样，保历史到TTL且不泄露；
不存在计数器漂移。物理FK删除/整库恢复仅停机operator独占，先清委托批准/nonce，
重建容量行沿离线migration，绝无HTTP/startup seed；restore保留旧样本但失效委托和profile批准。

兼容目录明确为**受控停机应用**，无livewatch：新增离线catalog plan/apply，输入两份完整
`agentartifact.Load`原静态校验Bundle，最多current+previous，生成精确descriptor有序摘要。
DB记录单调catalog revision+digest；apply须ack-stopped/版本/plan hash，同事务增加revision、
清全部旧设备批准并audit；再加回相同目录仍新revision，不复活撤回前proof。普通不变目录重启不apply。
Module构造冻结两Bundle/精确Info与DB catalog revision/digest一致，defaultcurrent仍一份；
ReadHello、ACK后确认、verify、approvedConfig、恢复、诊断、proxy/liveLease所有调用点选择同一actualInfo。
approval新增catalogRevision并绑定实际hello Source/Build/capability，不全局放宽Hello.Compatible。
最坏额外不可变字节16MiB（一份变两份合计<=32MiB），所有下载复用共享snapshot不每request复制；
原RSS门槛不变，原双edge/cold专项实测预算；不够则优化/阻塞，不加缓存预算。

本机2slot流程：current+oldPrevious满时先显式核验oldPrevious非运行、精确owner/closed内容，
用原slot discard动作清除它，再stage candidate；保current为本次唯一rollback，foreign/extra拒清。
固定journal仅UUID/version/两个slot/SHA与枚举phase；每次写0600临时文件→fsync→rename→父目录fsync。
commit点：`staged`(旧unit仍current) → `old-stopped`(确认PID退出) → `published`(unit/record原子目标已定)
→ `reloaded` → `candidate-started`。中断后status按journal+实际unit/record/PID报告：
staged仍旧current；old-stopped可显式recover旧current；published但record/unit不一致先停，不猜恢复；
published一致后recover同candidate或显式rollback，daemonReload/start未知先核status而非重放。
rollback同样记录phase，只切已校验且目录仍接受的previous二进制，不恢复旧ACL/CA/config/credential；
previous撤回则停。每次新PID必须新nonce+指定准入/实际访问，无旧请求重放。
先在原专用Ubuntu24 native job同一control接受两真实已审build跑最短proof，再扩大断点/回退矩阵；
共享宿主绝不root操作，既有platform/exactcleanup不改成runner销毁即成功。

最小红绿出口：P3-R01真实委托SQL撤权/重授ABA、wrong ref/owner/tenant、auditrollback；
R02 SQLite/PG并发最后名额/满额无insert、256TTL进展/游标公平/软删/restore；R03默认仅current、
未知/篡改/撤回再加catalog仍拒旧批准、所有actualInfo调用一致；R04 owned临时journal各断点纯决策与
两实际build原生服务最短A→B→失败回A（含nonce/业务/cleanup/restore）。未跑前均不记通过。
第一切片/P3-A继续仅原API UI与状态测试；健康profile纯函数先限制literal ASCII path<=512，
默认HEAD /、精确status200–599或0=200–399；不带query/%/dot段/redirect/凭据，不新增网络能力。

## P3-A 第一个开发 checkpoint

父/root复算上述修订snapshot并完成设计核验：**原两轴早审意见+root本次修订核验通过**，
不是原reviewer亲跑/新源码reviewpassed，亦无生产/runtime证据。后续高风险沿本冻结合同实施。

本checkpoint只交付维护入口、事实/时间区分、已有撤准入API与原unknown/operation控制器的
真实接线；后台profile/DDL/history/catalog/journal尚未接入。不能把“尚未取得业务健康结果”
当健康通过、假趋势或采样失败。改名/目标编辑仍走P2原drawer；应用停用等后续维护动作未新增。
维护页保留准备草稿；撤准入独立权限、明确site/agent与全站活动流影响、安全默认取消、
approvalVersion/当前selection/session fence，409/未知写及已确认POST后读失败均锁住动作、
只能只读核对，不重放POST/轮换。实际接口只给既有unapprove请求加可选AbortSignal，后端不变。

低成本 actualSFC 红48项=原41pass+新增7fail，原脚本修复后48/48；补充目标变更确认fence及
核对失败保unknown后，actualSFC49+原CSS2=51/51。受影响ESLint通过，actual script/template编译通过。
healthprofile新独立纯包的测试先因缺实现编译拒绝（不冒运行红），实现后3个顶层测试含路径负例
在Go1.27.2 `go test -race -count=1 ./internal/starter/tunnel/healthprofile`通过；无dial/SQL/委托权限。
普通HTTP401/503不在默认健康成功范围，只有明确expectedStatus可精确接受；不输出路径/raw错误。
上述均非browser/真实授权/完整验收，原11/9/等待/预算不动；未build/CI/PG/native。

下一步在此clean checkpoint按原budget/preflight做一次同Source新Build受管release及唯一新owned
人工preview，预期source为本checkpoint的完整fingerprint（不预填SHA/Build）；先真实smoke
概览→维护→撤准入确认→只读核对→再verify→实际应用访问→返回，亲看1440/390/320/长名/键盘。
preview权限/unknown若仅状态单位或模拟则明确，不冒真人负例；不以早期preview代替P3验收。
所有旧human与其credentials/资源仍完整保留，当前不push/full/CI；父只审integrationBase后新增量。

b86开发checkpoint后仅一次同源release成功：Source `651b014a5a4fddc1035290633578c187d64cf98cf8280fee0655a0f2a23551a4`，
Build `45770c66-5c0f-4812-8071-3463b080b757`。新human39275/allocation
`0122a1bb-baa2-447c-865f-ff111f913630`（14容器7network）保留，owner/stop与普通证据在
`/tmp/starter-tunnel-p3-w3nhoawq/human-preview-b86`；旧全部human不动。
实施者真实维护取消0写、unapprove1→只GET核对→verify→目标200/1024、0轮换、三宽/键盘
及亲view六图通过。原两轴源码0/0，双方actualSFC49/lint通过，healthprofile race Spec缓存结果；
CSS2仅实施者运行。根/root实登走取消/unapprove1/verify1/rotate0/实际popup根GET与返回focus，
计数仅页面resource timing，不冒服务端审计；root没可靠观察one-kib（工具限制，非产品红），
移动端只view图，未冒亲自输入。准确边界见原私有receipt保previousSHA。

R-P3-UX1：root实际取消确认后焦点落BODY；体验暂pending，不用源码review0替体验通过。
本维护动作局部在确认VNode真正unmount后恢复invoker，确认成功回维护结果heading，
session/view/selection/mounted/current panel变化均不拉焦点。不改全局MessageBox、不加sleep或等待预算。
依据锁定Element Plus2.13.6 `messageBox.ts` 的after-leave vanish→render(null)真实关闭链，
使用Vue公开onVnodeUnmounted钩子而非Promise settle（其早于关闭动画）；原safe cancel焦点保持。
actualSFC新三focus场景原实现红→修后单文件52/52，尚未用新build/browser验证修复；不为本点单独重建39275。
核对时间ISO可读性随健康历史UI统一既有locale格式，datetime仍ISO，不另加日期库/测试平台。

## P3-B 第一数据库接缝（开发中，不是完整健康交付）

范围为P3-R01/R02与P3-04/05/06的基础：0019离线追加profile、委托、有限样本与容量单例；
专用委托一SQL查权、真实authenticated配置/opt-in与审计事务、网络前后DB版本/授权fence、
bounded容量/TTL与按当前app/site owner读历史。同步精确schema/index、最小grants、默认关闭、
依赖DROP、整库snapshot/full-rowhash与离线restore/profile reset消费者。历史没有自动owner回填，
旧app无profile/委托/样本；容量行仅离线迁移创建。后台HTTP/worker尚未接线，不宣称已采样。

权限事实：新增四个明确health key，原read/credential/probe/connect/verify不隐含health授权；
仅配置和schedule是真实authenticated服务方法，委托不接受actor/tenant/任意keys。
此批无HTTP路由/DTO adapter、scheduler、网络请求或新主机权限。已有用户不自动获得新keys，
需授权人员按其自身范围显式分配可授自定义角色；不得改P2三key离线计划偷偷扩权。
若旧租户无人持有这些新key，需后继明确的operator health授权计划，当前无自动补权路径；
此基础checkpoint尚不提供健康HTTP页面，不能声称旧owner已可启用健康。
schema新增四表，不改0018及历史checksum。profile/委托runtime仅SIU，sample仅SID，容量仅SELECT
及PG行锁必要UPDATE(id)；default-off基础角色四种访问仍全部拒绝，容量不允许INSERT/DELETE。

存储只接收有限code/stage+UUID，UTC、HTTP status/latency、profile/routing修订与nullable健康，
无URL/DNS/原异常/凭据。健康失败503仍reachable=true；unknown/stale/deferred不得生成失败样本。
容量采用锁后的bounded COUNT，无counter漂移；TTL单次<=256、七天外读取即时过滤。
DB attempt接口仍私有且未连接Module：只有补齐实际nonce/generation/admission的最终fence后
才可成为网络采样出口，当前DB测试不能冒连接安全通过。业务proof不因health配置改变而撤销。
恢复显式撤active/suspended监测委托并与原reset审计回滚；保留历史样本。

实际SQLite新增红：站点停用后再启用，原委托恢复可用（明确返回nil），违反显式reoptin。
修复仅原site变更治理事务撤该site委托，不改名时撤销、不另授权限；新启用需重新opt-in。
另保0019未实现时容量表缺失的迁移红，不把未实现接口的编译拒绝当运行红。

此批验证：原52项actualSFC/lint；Go1.27.2 `go test -race -count=1` 仅health/迁移/schema、
受影响access旧语义；Python原delivery snapshot 7项。必要PG只用本任务新owned空Dataset，
原budget-only先核>=5GiB/<=8GiB，复用受信完整b86 manifest仅作empty=true分配metadata，
不执行其旧starterctl/binary/seed/migrate；测试当前源自行离线Install到独立schema。
私有DSN仅env，固定命令health小集+最小grants；finally原destroyDataset精确核owner/label/OID/mount。
不新release/fullverify/browser/native/CI，不触39275或任何oldhuman；失败先保原私有首错。
实际绿/红、源diff与清理归属后续写本节/既有私有receipt，不把开发checks当完整验收。

另两个真实窄红已收口：同profile旧版本的停监测请求原能撤较新opt-in，现在schedule与
profile共用乐观version、同事务推进，不改变routing/business proof；stale返回409而不撤新委托。
同owner有两个app时原委托Decision范围过宽；现在不暴露通用Decision/Principal，只提供
精确绑定app、父site、profile的查询接缝，仍使用原单SQL live版本投影与逐键范围。
final DB提交再次治理查权、依site/app/profile/delegation/capacity顺序锁定与比较；显示改名保有效，
role ABA/撤销/profile或target变化均不提交旧异步结果。网络nonce/generation/admission尚未接线。

开发结果：actualSFC52/52、受影响ESLint通过；Python snapshot7/7；SQLite race health store/
独立TTL/全局与每app容量、审计/存储故障、旧access union/intersection及AuthorityVersion、
默认关闭缺表运行、迁移与index权限负例均按各定向命令通过，非全backend/full。
PG第一批真实health+最小grants+迁移通过（最后名额用两个独立连接），之后只对新发现
schedule CAS/精确委托范围/最终DB fence做第二窄批，两批各自新owned空Dataset，均exit0且
原destroyDataset核容器absence、OID/mount/owner后清理success；未重复原全局容量专项。
普通证据在本任务reports/health-pg与health-pg-version-scope；私有原日志不export。
这均为开发checkpoint证据，不冒final SHA/fullgate/真实WSS健康或体验修复通过；
39275仍b86/Build45770不refresh，root体验UX1待后继同批真实页核验，其他human不动。

### ea08源码审查：专用授权绑定封装修复

固定b86..ea08两轴各1 P2，为同一项：HealthDelegationDecision.ApplicationID公开可写，
取得A合法委托后包外改为同tenant/owner的B，原app/profile selector会跟随改写。
尚无健康HTTP/网络接线，不能冒外部已利用；接线前必须关闭此接口缺口。
本批仅将app/site/ref及委托/profile/routing版本统一收为私有值，有限Binding只返回独立标量副本；
selector与Authority仍只读内部捕获值，调用者同步读投影，不接受回写或新Principal/session/token。
对应P3-R01精确范围；权限语义/schema/grants/预算均无变化，不混新功能。
先用真实SQLite A/B和现有selector证明改写可重定向，再覆盖修改投影副本不能改变app/site/profile
选择、额外B条件仍空结果、Authority与原绑定不变；同时跑受影响attempt/CAS及access版本小集。
不重跑100k容量/PG两批/full/build/browser/native/CI，不push、不触全部human。
原review blocked历史保留：Standards Node52/lint/Python7、Go Health8/access5/migrate1/defaultoff1；
Spec Node52/lint/Python7、Go Health12/access5/migrate1/schema3/defaultoff1，均Go1.27.2 race/count1、
无PG/无cache，不把两轴分母合并。修复后仅ea08..新HEAD待两轴复核，UX1真实browser仍pending。

真实红命令 `go test -count=1 ./internal/starter/tunnel -run '^TestHealthDelegationBindingCannotRedirectSiblingScope$'`
在SQLite运行，A合法ref改公开ApplicationID=B后，原application与profile两个selector均返回B，exit1。
修复将全部绑定字段私有化；Binding()只返回三个string/三个int64的独立值副本，无pointer/map/slice。
原selector直接用私有字段；capture/final只读从原decision取得的新副本，不接受外部metadata回写。
同一真实A/B夹具验证：修改副本全部六项、含父site/ref/三个版本后，原app/site/profile仍精确A，
额外B条件与zero decision均空，AuthorityVersion/原绑定保持；最终DB recheck也比较完整原绑定。
新scope/oneSQL/revoke-regrant/attempt/CAS与access AuthorityVersion/union小集共10个顶层测试
（tunnel5、access5及其原子场景）Go1.27.2 race/count1/noPG通过，gofmt与diff通过。
未重跑原Node52/Python7/容量100k/PG/full，未build/browser/CI/资源变更；本微修源码仍待独立增量复核。

### P3-B 实际健康链下一切片

父确认ea08..36a两轴各0、scope/oneSQL/regrant/attempt/CAS5与access5分别独立race/count1/noPG
无cache通过，root亦核私有绑定与最终比较；原ea08 blocked历史保留，非WSS/browser验收。
本切片按P3-04..07实现严格健康DTO/四键独立权限、Module固定目标HEAD/GET、当前profile单次结果/
历史与维护UI。先复用原agentRuntimeFixture真实HTTPS注册、WSS、Agent ACL、TLS及准入，
不拿DB-only或mock dial当网络通过；原verify仍只验证到达性，健康不接受Cookie/Authorization/
redirect/任意URL/query，2s/global16/edge8/pending与RSS不变。
网络零DB/Module锁；开始捕获profile/routing/Authority及实际generation/nonce/批准proof，
最终治理→site→agent→app→approval→profile（scheduled再delegation）→capacity查权/比较，
插入前后短内存fence，提交后再比当前连接才返回“本次检查时”事实，不把历史样本变成当前proof。
提交后连接已变化不得发布当前健康；与所有瞬时观测一样，提交线性化之后的新断线不追溯改写历史。
存储故障必须保已核实的本次真实结果并historyStored=false；权限/配置/准入fence失败不返回旧健康。
下一窄出口：204 healthy、503/401 reachable但默认unhealthy、TLS/ACL拒绝、无redirect/身份头、
旧profile/nonce/批准/角色ABA迟到拒写、storage fault、容量/停止。只跑原Go in-process真实
loopback fixture与SQLite，必要PG沿原owned入口；无新release/browser/full/CI/共享host操作。
HTTP接线同步route contract/严格DTO与消费者；旧owner另有限离线plan/apply+版本审计，不自动补四keys。
之后单scheduler/1inflight/稳定cursor/独立<=256 TTL timer/取消join与可操作维护UI，再固定checkpoint。
若确需新增schema列或case/inventory，先在此精确记录消费者，不删原core11/OIDC9或改180s/retry0。
原39275与所有human/P1继续保留，不把它们冒新健康源；UX1随后续同批新真实页面核验。

#### 手工HTTP/WSS技术checkpoint（先审实际网络接缝，后继继续worker/UI）

已实现原Module内单次检查、严格六条健康route、独立四key授权及旧owner明确CLI计划。
实际HTTP adapter链：配置profile→原真实WSS/ACL目标GET→历史读取→修改profile→旧版本409且
不再请求目标。原verify/诊断语义不改；移除credential/verify/probe/connect/diagnostics后，
独立health.check仍可用；无身份、foreign tenant/owner、forged/duplicate DTO及缺key均拒。
本checkpoint没有scheduler/维护健康面板，health-schedule active只表示已保存的授权引用，
不声称已经采样；需后继接完worker与UI后才新构建/新预览。先固定此较小网络接缝供源码审查，
不等待所有P3代码才验证WSS，也不混catalog/native/manager。

真实功能红：204经新固定WSS请求已到达目标，但未分类Healthy/finite sample code，提交ErrInvalid；
补独立健康分类后204 healthy、503/401 reachable但默认unhealthy，实际每次单一请求/无身份头。
五个held-response实际场景：profile变化、同凭据重启新nonce、generation变化、DB撤批准但
故意延迟原OnChange内存失效、角色撤后重授ABA；均拒旧结果且0历史写入。
存储Create故障保真实204结果并historyStored=false；设备表读取故障返回unknown/unavailable，
不伪造offline。真实目标TLS+CA验证和302不跟随、换不可信证书后拒绝、ACL本机配置改后重启
只能pending，公共健康不得绕准入；私有fixed transport也确实被Agent ACL拒绝且目标0次HTTP。

两次测试准备红独立保留，不当产品原因：nonce测试把自动重连backoff误当1s就绪承诺，改用
原Agent stop/join/start确定替换同凭据连接，不延长健康2s；TLS试图GetCertificate切换IP目标证书，
实际Go文档规定无SNI且已有Certificates时不调用，改为真实GetConfigForClient握手边界并断言
替代证书确被发出。不放宽生产CA/SNI/timeout/ACL；原失败日志均私有保留。

收敛后仅原Go1.27.2 `go test -race -count=1 -v` 定向ModuleHealth/HealthHTTP/health owner/P2 owner/
CLI及原HTTP hints安全集通过：14个顶层（tunnel13、CLI1，另有原子场景），不是core11/OIDC9。
无PG/managed fixture/build/browser/full/CI；in-process新HTTP/TLS/Agent fixture均原finally关闭/join，
SQLite临时目录由测试精确清理。未冒原生systemd、隔离容器网络/RSS或浏览器体验证据。
下一步按冻结设计继续单scheduler/1inflight/独立TTL/cursor，再维护健康UI与同源新真实预览；
所有旧human/P1及b86/39275不refresh，focusUX1真实浏览器仍pending，历史失败原因不追溯关闭。

### Worker与维护健康UI切片

10fb固定网络接缝两轴各0，双方Go1.27.2 race/count1/noPG/noCache tunnel13+CLI1，root已
精确移除其detached审查树；不在实施者cleanup内，不重复该窄集。以下仅继续worker/UI。
scope=P3-06/07与UX01；四keys/原proof与2s/容量/单Agent不扩，所有human不动。
追加0020仅在委托表增加last_run_at/state/code、last_sample_at、last_history_stored五个有限
运行观察列，旧active授权默认never/null，不伪造一次实际检查；不复用授权updated_at冒执行时间。
同步schema字段/迁移默认映射/原full-row restore与grants消费者（表与SIU权限不变）。
默认5min最小间隔以最后claim或初始created_at判断；governance下精确ref/version和due条件原子claim，
不增加授权version或人类lease，不补跑错过周期。claim记录unknown直至完成，重启不冒旧任务仍运行。
单goroutine、1inflight、稳定ID cursor、最多100个候选缓冲，所有deferred/无权/存储拒绝先推进cursor；
每批/每网络动作之间检查独立1min TTL时点，单次<=256，零样本/满额也有进展；stop取消并join。
后台只经原持久委托与单SQL live Decision复核，和手工复用同一固定目标/WSS/最终connection fence；
失权仅精确suspend旧ref并事务审计，不能借系统actor发新授权或伪人类session，显式reoptin才恢复。
维护UI把授权、最近执行摘要、实际样本/本次结果分别显示；epoch/选择/版本/operation owner、
dirty/unknown/读失败/缺权限不省略，历史时间locale呈现且time保ISO。无需新通用框架/后台队列。
先Go小实际worker/授权/TTL/停止边界与现有actualSFC回归，不full/CI/build/native；
真正可操作单条UI链收敛后才一个同源新preview，39275不refresh，UX1一起实核。


#### Worker/维护健康页开发checkpoint收口（非最终验收）

实际网络复用原Module/Agent/WSS，新增scheduled caller最终查真实委托/Authority及当前proof，
不使用人类session。原2s/global16/edge8/pending/RSS不改，advanced worker声明明确增加health；
未加第二scheduler或通用网络接口。授权active不等于执行；claim只更新运行观察、不更新授权version，
延后/未知不擦掉带时间的上一真实样本，历史UI仍标当时配置及有限窗口。

用户主链已接现有维护入口和真实六条API：配置健康→明确保存→单次检查→读取有限历史→
修改profile清本次结果；后台opt-in/停用仍单独动作，四keys独立，不自动补权。旧owner使用
10fb已审的有限离线健康权限plan/apply，不以fixture初始授权冒生产回填。新HealthPanel是本页
任务组件，保挂载/输入、原父dirty/operation归属，非活动内容display:none不入Tab；无新通用框架。
后台refresh不adopt编辑草稿；新版本冲突拦统一提交；取消等待保unknown，只读核对、不重放。
profile/历史/监测授权读取分别处理，历史失败不作无样本或成功，监测GET失败不清unknown。
维护核对时间改用原RecordTime locale展示、datetime仍ISO；R-P3-UX1源码修正原样保留，
本次未browser，真实取消焦点仍pending，不冒b86预览已修。

本批有意义红绿：actualSFC中父setup进入待核对时旧health操作仍busy，新增同步可用性/
blocked fence后取消、保unknown，迟到结果不发布；scheduled延后曾清上次样本时间，改为只有
真实complete观测更新last_sample_at/storage；POST新增运行字段最初为空，改为never/null及
新授权最早可执行时间（非执行承诺）。原红日志私有留存。
两项测试自身准备误差单列：TTL对照用now+1min忽略内部单调elapsed，改用实际nextTTL；
stale读取stub错误把同一旧barrier交给新view，改为仅旧请求挂起。无放超时或生产时钟。
另相对cwd导致未执行的文件/format命令按准备错误保留，未当产品红或已执行测试。

受影响检查（Go1.27.2、race/count1/noPG/非cache）按实际日志分别归属：
- Worker 8顶层+原受影响attempt 1：due/CAS、100候选SQL边界与cursor、公平推进、无样本独立
  TTL256、实际WSS503/存储失败204、取消join1inflight、角色ABA/新nonce迟到0历史、延后保旧样本。
- 运行初态DTO 1顶层单独红绿；0020原迁移/历史0019升级2顶层；schema安全3、advanced声明3。
- actual Vue setup/真实reactivity：原52+新health10=62；原CSS2，共64。API仅内存stub，
  不当browser/真实授权或网络证据。相关eslint0，两个SFC parse/script/template通过，diff检查通过。

原0020迁移在真实SQLite历史0019含active委托行上验证：原scope/version/Authority/时间不变，
last_run_state=never且实际时间/存储nullable；拒任意state/超长code。当前health表库存不变，
runtime grants原表SIU不扩，默认off无新表要求，restore全行hash自动含五列；后续最终PG/
restore/grants真实专项仍需在final-head执行，旧PG绿不挪本源。

本批只in-process HTTP/WSS/SQLite TempDir及Node，均原finally关闭/join/清理；0新受管PG、
build、fixture/Docker、人验preview、browser、native、fullverify、CI或push。所有human/P1/
39275数据身份与Source不动。下一步固定此增量供仅10fb之后源码review，然后单一同源
release/新owned真实预览供体验owner/root走配置→检查→历史→改profile及UX1焦点。
当前没有新Build/浏览器证明，不声明自动监测、原生升级、完整P3或最终gate已通过；
catalog/journal双真实Build/native proof及既有manager生命周期仍后续独立范围。


#### 89cdd384 健康页独立增量review反馈与修复范围

原10fb..89两轴尚未通过：Standards2 P2/Spec2 P2、重叠1、共3项，后端当前无新finding。
仅修HealthPanel+现有actualSFC Promise barrier回归：
1. 明确4xx拒绝与无响应/5xx未知分开；400保输入可改正、403显示权限拒绝，409显式读取
   当前版本并保留草稿比较；check-only确定409不借history/configure权恢复，真正unknown仍
   保既有只读/交接合同。save/check/schedule并查，后继只读失败不反称已确认POST未提交。
2. blocked不启动读；读状态仅当前read owner释放，adopt仍完整session/view/active/blocked
   fence。blocked解除可重新读，不允许旧响应解新read锁或回填旧视图。
3. 仅健康check捕获connectionStamp并拒迟到发布；配置save/schedule不因纯连接变化丢确认。
   不加API/nonce暴露，不自动重放，不扩大授权/通用恢复接口。
schema/权限/后端/资源预算变更均0，原core11/OIDC9/180s/2s/真实错误不减。
本批只Node、eslint、SFC与diff/消费者检查；不重跑Go18/PG/容量/build/browser/CI/preview。
原两轴实际Node62/62+lint；Standards Go18、Spec Go15（均Go1.27.2 race/count1/noPG/noncache），
原CSS2仅实施者，不强合分母。root已精确移除自己的detached89审查树及其只读依赖symlink，
不计实施者cleanup。保留本89 review blocked历史；修复仅89..后继供原两轴微复核。
所有human/P1/39275仍原b86；focusUX1与新健康体验尚未browser，修复收敛前不构建新预览。


本批修复收敛：三类入口共用本页有限错误分类，无响应/5xx才unknown；明确400/403保持
可纠正输入，409保冲突直到显式GET。配置草稿与当前服务器值并列比较，用户明确“在当前版本上
继续编辑”才更新baseline版本，字段原值保留且不写；check-only确定409无需history/configure。
确认过的schedule POST后续GET失败单列schedule-read，不误说原写被拒；真正unknown检查无
history仍交接/只读核对，不加万能恢复通道或自动重放。
blocked/非活动不启动load；finally只当前read序号+AbortController释放reading，adopt仍完整
active/session/scope/blocked fence。解除blocked只读恢复，旧read不解新锁；recover也钉住
自己的读取序号。新health check捕获connectionStamp，发生过变化即标该操作失效，A→B→A也
不能复活旧payload；只此check有连接依赖，独立save/schedule确认不丢。没有更改服务API/nonce暴露。

实际原SFC+Promise barriers先红：33个Node计数中12失败（含子测试，8个顶层失败），分别
触发确定4xx、blocked/非活动锁及旧连接绿色回挂等；随后最终组合89/89通过，口径为原52
顶层+health23顶层+14子测试=89，非core/browser分母。原10个health测试保留并按明确比较/
schedule-read语义增强；新增13顶层覆盖400纠正、三入口400/403、check/schedule仅本权409、
失败/迟到读取、blocked前中后/旧owner、非活动视图、connection ABA、新检查、纯连接独立写、
network/5xx unknown与已确认POST后读取403；并核重读期间新输入仍保留。
一次新增测试括号语法错误为测试未执行的准备红，单列保留，不当产品复现。
相关eslint exit0、HealthPanel真实compiler-sfc parse/compileScript/compileTemplate通过，diff检查0。
未动后端/DDL/keys/budget/driver等待，没有Go/PG/CSS重跑/build/browser/CI/新资源；原所有human
仍原Source。此为实施者受影响回归，不自行关闭独立review或体验pending；固定后仅89..新源复核。


## P3-C1 可信Agent Bundle/catalog离线基础（下一独立实质切片）

9c健康slice体验由root实际独立浏览器走查通过、UX1真实焦点pending关闭；root真实12:20:46
后台采样与12:22:52手工检查均独立归属，未追写实施者更早never/null。配置草稿继续/明确放弃、
返回维护H2焦点实走，root未保存配置/改schedule/撤准入/verify/rotate/访问目标；移动仅看图。
现有owner/receipt已追加root reviews+previousSHA，源状态不另commit。所有预览原样保留。

本切片scope=冻结P3-R03/AC人工升级可信目录前置；不混journal/2slot/native/manager/新UI。
C1-01 原agentartifact.Load逐份完整静态校验，最多current+previous，两份合计<=32MiB；
私有immutable Bundle快照，descriptor投影/目录摘要不暴露可变Info/数据，不每请求复制二进制。
C1-02 离线plan/apply仅明确operator；固定版本JSON+两个显式可信目录/expectedInfo，拒未知字段、
symlink/路径穿越/变造descriptor、SHA/stamp/平台/GoVersion不符。信任来自operator受信清单和精确
binary SHA，非远程attestation；不执行待检binary，不用协议相同冒兼容。
C1-03 实际最新ledger0020，追加0021：catalog单例revision/digest/有限descriptor manifest与
approval.catalog_revision（legacy0）。迁移只创建零态，不推断新批准/扩key。runtime对catalog
仅SELECT，离线schema-owner写；无HTTP/startup seed或治理入口，无新业务权限键。
C1-04 stopped ack+精确plan hash+DB版本，治理锁→catalog单例→旧approval清理，digest/单调
revision+全部旧批准失效+audit同事务，溢出/过期计划/audit故障全回滚；相同集合再apply仍新revision。
撤回再加不能恢复旧proof；restore/profile reset沿原清approval/nonce，不恢复旧批准。
C1-05 允许存储/CLI与wire两checkpoint。当前先不开放Module双Build选项；catalog revision0
仍原default exact-current，不改Hello.Compatible。非零catalog在wire全接之前启动明确failclosed，
不能只拓宽hello而漏ACK/批准/恢复/诊断/health/lease；下一独立wire增量再统一私有actualInfo。

权限矩阵：offline operator需DB治理/目录写/approval update/audit insert和停机确认；HTTP角色仅
可选模块catalog SELECT，无catalog mutation；新table基础runtime默认off仍无读写。现有四health/
credential/probe/connect/read/create各自权限不变，tenant/owner/同SQLDecision不变。
消费者同步：精确schema/table/approval列、tunnel-grants SELECT-only、defaultoff DROP/拒绝SQL、
restore完整行hash/库存、离线CLI allowlist与flag检查；旧迁移不改，生成按实际新ledger重放。
预算原5GiB/8GiB/RSS/2s/global16/edge8/pending不动；仅owned TempDir/SQLite与必要原Go窄集。
验证命令拟 Go1.27.2 env-unset-PG -race-count1 agentartifact/catalog治理/CLI/defaultoff/schema小集、
Python delivery AST库存负例、diff。可复用现有bundle测试的真实ELF构造，不运行待检二进制；
不受管release、PG fixture、root/native操作、browser/preview、fullverify、CI或push。
先产catalog基础可复核checkpoint再接wire，半接线阶段明确不可部署catalog功能。

本次具体接口进一步限定：每份Reference含绝对目录、精确Info和operator从受信release manifest
抄取的starteredge SHA256；Load原校验之后还必须与该独立expected SHA相同，不以同目录sidecar
自声明SHA代替operator批准。输入不是Agent header或HTTP；两个Reference在入口复制，私有
Catalog不保留调用方可写Info。此为原信任合同的收紧，非签名/远程attestation。
中间实际SQLite首次迁移红定位0021注释含分号被既有statement分割器拆成SQL，改本新增注释
为逗号（原迁移/分割器不改）；元数据零值Manifest最初为空slice而测试要求nil，统一零值方法
不产生有效metadata，原Plan零值拒绝未失效。不将这两项归为旧健康/CI根因。


C1开发反馈收敛：真实ELF测试文件由原formatter/Go1.27.2构造，未执行binary；不是两份
已审生产release/同control/native兼容证明。实际SQLite+opaque Catalog覆盖完整Load后独立
expectedSHA/Info/重复Build/目录symlink/第二binary篡改拒绝、私有投影副本、default旧Build拒、
实际Module零态可启/非零拒启、stopped ack/plan hash、audit rollback、单调3代撤回再加不复活、
approval与catalog版本耗尽全回滚。审计计数首次红为测试漏原writeAudit的`tunnel.`前缀，
修正查询保真实审计合同；原error和失败日志保留，不冒产品审计漏写。

实际受影响检查（Go1.27.2、race/count=1、GOPROXY/GOSUMDB off、无PG DSN）：
- 原窄组合9顶层：8通过/1目录审计计数失败；其16子项全通过。修正后仅目录治理1项重跑
  通过，并加双version overflow回滚断言；不重跑其它已绿包。
- CLI负例再强化为调用真实run+有效owned SQLite，避免nil DB使错误输入也假绿；仅该CLI1项
  重跑通过，含plan/apply单JSON、stale、未知/重复/超长JSON、symlink和多余flag拒绝。
- 最终逐来源共9顶层均已通过：tunnel5（目录1/旧approval reset1/schema约束1/permission1/
  real-index drift1含8子项），agentartifact1含8子项，migrate1，starterctl1，defaultoff1。
- Python原delivery snapshot AST 8/8，通过精确table闭包/完整行hash/四条defaultoff拒绝；
  syntax/diff/gofmt检查通过。PG最小grants预置catalog单例COUNT=1消费者同步，但本批未执行PG。

源码消费者包括新表SELECT-only、旧approval catalog_revision=0默认映射、Schema有限状态核验、
restore全行与defaultoff精确库存、原PG grants缺SELECT/禁DML和单例只读计数、离线CLI严格flag；
原0020及以前迁移/Hello兼容/单Bundle Load/业务角色/人类会话/所有human身份不改。
owned TempDir由Go testing原finally清理；本批0新受管build/PG/fixture/Docker/browser/native/CI/
preview，0push，未对现有人验执行迁移/apply/轮换/refresh。完整gate/RSS/真实PG与双Build
wire尚未运行；非零catalog目前故意不可运行，下一独立actualInfo全接线前不开放兼容。
本checkpoint供9c之后独立源码review，不自行宣称review通过或完整P3完成。


## P3-C2 私有actualInfo与可信catalog实际wire

前置d550 C1仅源码两轴0：Standards亲跑迁移1/manifest1+8子项/Python8/diff；Spec只亲跑
迁移1（其余只读receipt）。root核scope/code/receipt SHA。现有receipt已追加sourceReview和
previousSHA，非双Build/PG/native/RSS/full验收。本切片不改健康UI、journal/2slot或manager。

C2-01 Module仅接完整Load的opaque Catalog；其current Info必须等于control实际Build，且DB
非零revision/digest/完整manifest精确匹配。未配置catalog仍原零态exact-current；不放宽
Hello.Compatible。两个Bundle共享<=32MiB，不同时额外加载单Bundle，不按请求复制binary。
C2-02 模块私有选择从原ReadHello逐一对受信Info精确解析，不接受header自报Info或公开
可写descriptor为信任。实际连接固定实际Hello+catalog修订，101 ACK仍只从私有绑定造。
C2-03 approval捕获/最终事务/发布CAS、重连恢复/lease、业务初查与最终fence、probe/
diagnostics/health共用私有catalog与actualInfo；catalog revision/digest在DB最终重核、批准
保存catalog_revision，连接证明同修订。变更撤旧批准，撤回再加旧Module/旧proof不能复活。
网络不持DB/Module锁，不在内存CAS内读DB。默认下载/安装配置仍选当前受信Bundle，不能从
HTTP指定旧版本；两份Bundle选择仅控制面静态配置和受信连接，不从任意请求path选择。
C2-04 运行装配提供静态operator catalog文件入口，复用C1严格有限JSON/Load，不允许与
单Bundle配置同时加载；无livewatch/自动seed/migrate，目录变化需停机apply+受控重启。
C2-05 窄真实WSS：默认拒previous/伪metadata；两份完整测试ELF经Load后各自连接/验证/
恢复及诊断/健康；错身份/ACK/nonce/gen、DB mismatch、auditrollback、迟到publication拒，
原R5/R6/R8/健康权限与探针断言不减。测试ELF不冒两正式release/原生升级，未执行待检binary。

权限矩阵不变，schema使用0021既有catalog_revision，无新迁移/权限key/HTTP写入口；runtime
仅catalog SELECT，operator仍停机ack/hash/单调revision/audit。部署配置新增可选静态catalog
文件，与旧单Bundle互斥；默认行为不变。原global16/site8/pending/2s/单验证/下载2/32MiB和
5GiB/8GiB预算不变。开发命令Go1.27.2 offline/noPG `go test -race -count=1` 仅新catalog-wire
与受影响握手/恢复/health/finalfence/静态runtime配置小集；diff/gofmt。0受管build/PG/fixture/
browser/native/preview/full/CI/push/root动作。所有oldhuman、40939与父dirty保留，不apply它们。


C2实现收敛：opaque Catalog增加Current/精确Bundle lookup，只返回原私有immutable snapshot；
Module的runtimeAgentCatalog私有pin捕获current、两份对象、DB revision/digest/完整manifest。
严格ReadHello逐一对受信Info验证后，实际Info从受信Bundle重新赋值；header只有待核声明，
不放松全局Compatible，不把返回的可写descriptor当授权。共享JSON文件读取迁到agentartifact，
CLI/静态runtime复用同一8KiB/regular/非symlink/单fd校验；runtime的agentCatalogFile与旧单Bundle
目录互斥，current必须本control Build，DB清单必须完整相等。下载仍仅current/原并发2。

批准capture/final都在原治理锁下核catalog；批准和私有connection binding/proof写catalogRevision，
actualInfo仍在Hello私有绑定，site/gen/nonce/完整target/Authority ABA原比较不减。恢复、原lease、
业务初查/watch后最终fence、probe/diagnostics、手工与持久委托health最终锁均同一pin/actualInfo。
网络零DB/Module锁；audit事务提交后SQL重读当前批准，再内存nonce/gen/catalogRevision CAS，
不在Connections mutex内读DB。后来的非法live目录变化仍受DB业务最终fence/原lease拒绝；
支持的操作合同始终先stop/drain再apply/restart，无livewatch。新postcommit反例故意只在owned
SQLite违反停机前提模拟竞态，不授权在human环境live apply。

实际红绿与命令归属（logs私有0600，不导出raw remotedialer/auth正文）：
- 新原wire链先红：非零目录在C1 NewModule启动处明确Unavailable，0实际Agent握手。
- 接线后current通过、第二Build批准后拒发布；有限actual SQL对照确认安全proof相同，但
  GORM UPDATE自动UpdatedAt与返回对象不同。新增重读只比较原approval version/safety hashes，
  actual Source/Build/capability/tenant/site/gen仍由同SQL精确约束；timestamp不是第二授权版本。
  该新比较过严不是历史CI/cold/截图根因；临时有限对照callback已从源码移除。
- Go1.27.2 `-race -count=1`、GOPROXY/GOSUMDB off、unset PG：受影响四包组合22顶层+21子项
  全过（tunnel18、edge1含10 ACK子项、runtime2、CLI1）；没有机械重跑健康全套/容量100k。
- 后继仅受影响4顶层+2 worker子项重验通过：两种实际Agent同一control各自WSS准入/固定目标/
  诊断/probe/手工health/真实业务GET/短断线新nonce恢复；previous另真实专用委托worker采样+保存。
  owned测试只把委托created_at设为已到期（沿既有worker测试），未改原5min/1inflight/真实网络，
  不冒真实五分钟或七天观察。并核健康final selector拒伪Source，原503/204存储失败语义保留。
- 最终授权顺序微收口仅重验3顶层：原完整权限/Authority ABA、新真实auditrollback及postcommit
  catalog撤回/再加拒late publication，均过。逐来源去重23顶层/21子项；非core11/OIDC9分母。
- 静态runtime互斥配置、合法CLI单JSON/过期计划/有限reader、默认拒previous/伪Source、完整
  WSS固定protocol/旧path/nonce由server生成、错ACK Build/Source/capability/非法nonce、old cleanup/
  generation/Source/Build/catalogRevision publication负例及原并发2取消下载均实际通过。
- gofmt/diff/消费者检查通过。未新增schema/permission key/dependency/CI selector/timeout/预算。

测试均in-process真实TLS/WSS/ACL固定loopback HTTP目标和owned SQLite；测试ELF只静态校验，
未执行待检binary，不能冒两份已审正式release/同control原生升级、目标TLS专项或RSS测量。
所有Agent/Module/worker/socket/http server/TempDir/SQLite按原finally关闭/join；0受管release/
Docker allocation/PG/browser/native/new preview/CI/push，所有human/40939/P1/父dirty保留。
本C2固定后只供d550..新HEAD独立review。正式双release/native、PG/RSS、journal/2slot、manager
与完整local/fullCI仍后续，旧历史unknown不关闭，不称P3完成。


### C2 0f8 手工健康授权顺序 P2：限定修复

固定d550..0f8原两轴：Standards0 findings，Spec1 P2未通过；双方仅亲跑Go1.27.2 offline/
noDSN/race/count1两顶层、0子项（ConnectionProofCatalogRevision/ModuleDefaultCatalog），非缓存；
Standards另diff，均前后clean。未冒实施者23+21为reviewer亲跑。原receipt已追加实际review及
previousSHA，保0f8原来源blocked，不作状态源码commit。此为明确错误语义回归，无越权网络/
写证据，非历史CI根因，正常stop/apply通常不触发。

限定scope只health_manual.capture/commit授权与catalog顺序+实际SQLite/原HTTP adapter窄回归。
AC-C2-P2-1：独立health.check同SQL授权/资源scope先核，再checkCatalog；无权仍403，自己有权
但catalog失配仍409；同租户foreign owner/foreign tenant仍404，不先泄露catalog变化。
AC-C2-P2-2：最终提交先同SQL重新授权（撤权Forbidden），再catalog/原Authority/资源/连接与
approval/nonce/gen/actualInfo fence，不移出治理事务、不删除比较；拒绝不写样本、不当storagefault。
AC-C2-P2-3：真实SQLite+原route/DTO/send映射与实际Service先红后绿；正常有权匹配状态保留。
失配仅在本次owned测试内模拟私有stale revision，不加载ELF/受管release，不声称完整catalog/
网络/浏览器验收。权限矩阵/schema/HTTP错误映射/健康路径/原2s与所有资源预算0变更，scheduler
不扩。命令Go1.27.2 offline/noDSN `go test -race -count=1`仅本新两测试与必要原窄反馈，gofmt/diff；
不PG/ELF/managedbuild/browser/full/CI/native/preview/push/root，不journal/slots/manager。
所有9c/40939与oldhuman/P1/父dirty/原0f8保持归属，固定独立修复commit仅0f8..新源复核。


本次actual红：2顶层均失败，7子项中4红/3绿；HTTP原route+Module+DTO+send实际无check键409，
foreign owner/tenant也409；最终撤权Service为ErrAdmissionChanged。修复只移动两块checkCatalog：
capture在原lockHealthApplication授权/完整资源scope成功后；commit在原permission/Authority/
site-agent-app scope重新核对后、approval/profile/capacity之前。检查仍在原governance事务，
catalog读取无FOR UPDATE，不新增反向锁；所有原DB/nonce/gen/actualInfo/approval fence保留。
HTTP映射/路由/独立key/scheduler未改。最终同一命令Go1.27.2 offline/noDSN/race/count1的2顶层+
7子项全部通过，非缓存；gofmt/diff通过，不额外重复旧23+21或健康全包。

覆盖边界：第1项实际Gin Routes→health_http→Module.checkApplicationHealth→SQLite capture→
原send；身份为既有live DB fixture Principal，未运行浏览器/真实token中间件。正常有权匹配
返回200 deferred（无已连接Agent，非健康成功），失配有权409/无权403/foreign scope404；
零样本、未占network gate。第2项是原syntheticHealthProof DB-fence-only fixture，正常有权匹配
真实SQLite提交1样本；随后失配有权Changed/实际send409，最终撤权Forbidden/实际send403，
拒绝不新增样本且storageFailed=false。没有模拟HTTP最终提交全网链或冒真实目标采样。
失配只改变本次owned私有pin的revision，DB零态不改，不加载Bundle/Agent ELF。原Go cleanup
成功关闭/join1个Module及worker、两个owned SQLite/TempDir；所有human与0f8证据不变。
无PG/Agent ELF/受管build/browser/native/preview/full/CI/push/宿主root动作。仅0f8..本修复供
两轴微查，原C2 Spec blocked保留，修复尚不自行称独立review通过。


## P3-C3 双slot人工升级：接口接缝与journal基础

ed1授权顺序微修两轴0，原0f8 Spec P2关闭；双方亲跑新2顶层7子项非缓存，Standards另diff；
root只读diff/receipt。现有receipt已追加repairReview+previousSHA，原blocked保留，不状态commit。

本轮先集中早审新增record/layout与本机“当前接受”证据接口，同时实际实现独立journal原子IO/
纯断点恢复判断；重大root切换/新机器HTTP接线等早审具体决策后再实装，不用stub声称已升级。
C3-01 只stage/switch/显式rollback/discard/recover；排除manager/新UI/自动升级/新平台/签名服务。
C3-02 原Ubuntu24 Linuxamd64/root/systemd门禁、UUID固定根/低权服务/16MiB/最多2binary slots、
单instance flock、expected deployment+journal version、精确closed-content owner/nofollow不减。
C3-03 rollback只换binary，当前ACL/CA/credential保持；不能直接复用旧slot unit/config或改旧hash。
C3-04 journal固定格式/UUID/版本/二slot SHA/有限phase，每次0600临时完整写/fsync/rename/父dir
fsync；原error可unwrap但普通Error只有限code，unknown先status，不重放注册/写入/start。
C3-05 status联合journal、真实unit+deployment记录/PID身份：不一致blocked，不能“取最大版本”
或猜active slot；staged旧binary可继续，其它中断只明确恢复动作，不自动重试。
C3-06 本轮只owned TempDir真实IO+状态/模板/命令构造；原真实native双release A→B→坏B回A、
新PID/nonce/业务访问/exactcleanup/platformrestore留独占runner，不能冒本地root/native证明。
权限：不新增业务role key；root本机操作与控制面业务权限独立。Starter DB schema/迁移/grants0。
原5GiB/8GiB、16MiB/2slots、原service操作15s/status5s、网络原2s与容量不增，不开队列/worker。
验证拟Go1.27.2 offline/noDSN race/count1仅edgeservice新journal/决策及原纯helper、CLI输入构造；
不ELF/release/PG/Docker/browser/preview/native/full/CI/push/宿主root。所有human与父dirty保留。

### 已核真实冲突与拟冻结接口（早审，不是已接线）

实际v1：slot内含starteredge/edge.json/control-ca.pem/service.json/preparation.json；readRecord
逐slot校验ConfigSHA/CAHash，renderUnit同时把ExecStart和-config指向同slot。因此“拿旧unit
切回A”会恢复旧ACL/CA；不能作为安全rollback实现。Config admission digest实际排除文件路径，
但绑定CA bytes/规范ACL/ControlURL，可显式迁移CA路径而不偷偷改变安全内容。

建议v2分离：binary仍/opt/starteredge/<id>/<slot>/，严格closed-content只有binary/slot.json/
preparation marker；独立安全集固定/etc/starteredge/<id>/edge.json+control-ca.pem（root:专用gid
0640，目录0750），凭据仍/var/lib/starteredge/<id>/<当前private credential name> 0700/0600。
新增该固定/etc namespace的deployment.json（root0600）和journal/（root0700，upgrade.json
root0600）。不是caller可选install root，不让旧binary/slot携带的config成为回退输入。

Deployment v2：Format/InstanceID/Version/UID/GID/CurrentSlot/PreviousSlot、SecurityVersion/
ConfigSHA/CAHash/CredentialName；Slot v2只绑定完整原agentartifact.Descriptor及SlotID/InstanceID。
unit v2由固定id+binarySlot渲染，-config永远固定/etc路径；unit/record不是跨目录原子二文件，
journal只有在两者全部校验+fsync成功后才能前进published，混合状态一律blocked，不猜。

v1不startup自动转换，旧Install/Status/注册语义先保留。拟显式service-adopt-layout在inactive/
expectedVersion/本机确认/旧readRecord完整通过时把当前安全集复制到新固定路径，校验相同
有效ACL/CA/credential引用；不轮换或覆盖credential，不改旧slot记录冒hash。只v2可执行C3，
v1先提示明确迁移；迁移本身亦须原子journal/unknown，不在该阶段隐式start/replay。

### 本机previous“仍被当前control接受”的可信输入缺口

当前只有C2私有catalog和101 ACK，existing diagnose不携credential且只证401/路由可达；历史
本地目录副本不能证明最新接受。复用101 preflight会与仍在线旧Agent同ID连接冲突，且ACK
不带catalog revision/digest，不能在stop前安全判断。提案一个固定machine-auth GET接缝：
/api/starter/tunnel/agent/catalog；复用原AuthenticateAgent凭据/live启用gen，仅同既有control
虚拟host+TLS；Module再核私有catalog与DB，返回<=8KiB finite format/AgentID/generation/
catalogRevision/digest/最多2份descriptor。无目标/内部地址/配置/secret/role/任意URL，不写DB/
发业务proof，不新增人类Principal、通用AuthorizeAs或远程ACL/执行能力；本机helper使用当前
安全集CA/SNI/ControlURL、当前credential，一次2s无proxy/redirect/no-store读取，失败即停。

本机stage/switch/rollback每次都重新读此受信TLS输入，不能复用磁盘receipt；operator可提供
expected catalogRevision/digest做版本确认，但它们不是信任来源。slot B完整agentartifact.Load
后descriptor必须等于本次live catalogue对应项，current/rollback A同样实时复核；目录撤回A或
网络未知拒绝rollback/start。catalog在本机检查后再变更，C2新WSS/DB fence仍拒业务；本机
running从不声称admitted。该新增机器只读接口/权限边界需早审，不先接线。

CLI拟最小字段：service-adopt-layout -instance -version -approve-local-acl；service-stage
-instance -version -bundle-directory -binary-sha256 -catalog-revision -catalog-digest；switch/
rollback/recover还需精确-operation UUID/-journal-version，recover仅明确有限resume动作；
discard只已核owned/nonrunning/非current且非本candidate的oldPrevious UUID/SHA，绝不自动腾slot。

### journal固定schema、锁序与A→B→A

journal v1固定InstanceID/OperationID/Version（phase写入CAS序号）/ExpectedDeploymentVersion/
TargetDeploymentVersion、Operation=upgrade|rollback|adopt、CurrentSlot/CandidateSlot及两SHA、
SecurityVersion/ConfigSHA/CAHash、CatalogRevision/Digest、Phase。无URL/路径/credential/环境正文。
原instance flock先取得→检查owner/closed内容和expected versions→（每次bounded live读后）
文件IO→fsync→rename→fsync；无DB锁，所有root命令固定路径/有限参数，未知不自动重放。

A(V1,安全S1) stage B只占第2slot，journal staged，旧A继续；stop确认旧PID身份结束写old-stopped；
原子unit与deployment目标B(V2,Previous=A,S1)分别发布全部核验后published；daemon-reload确认
reloaded；start新PID/exe身份确认candidate-started，本机仅running，控制面新nonce另验证。
后来安全集更新到S2时，rollback是新operation B→A(V3,S2)，只改binary指针，仍读当前固定
S2 ACL/CA和当前同一private credential；绝不读A旧slot配置。A若不在live目录则停，不降信任。

| journal/现场 | 只读判断与下一步 |
| --- | --- |
| staged + unit/record A + exact A running或inactive | staged，旧A可继续；可显式switch或丢本candidate |
| old-stopped + unit/record A +确切旧PID结束/MainPID0 | explicit resume或经最新catalog核对rollback |
| old-stopped混合 A/B unit/record，或PID未知 | blocked，明确inspect，不能猜任一slot或自动重放 |
| published/reloaded + unit/record B +MainPID0 | candidate未启动；显式recover，先核catalog/安全修订 |
| candidate-started + unit/record B +新PID/exe B | local running，不冒业务admitted；管理面核对 |
| 任何phase与unit/record/PID/安全修订/closed-content不一致 | blocked，保foreign/原error，0自动动作 |

journal IO内部seam只接受已打开的私有目录FD与已持原instance锁；生产factory只从canonical id
固定根且UID/GID0校验创建，不能传root/owner覆盖。owned TempDir测试仅构造同私有FD adapter，
不改原生产guard；真实IO/fsync/rename与fake metadata/PID纯判断证据分别归属。


### C3修订02：关闭adopt两槽/中断与cancel-stage设计缺口（待原两轴复核）

固定原snapshot d0664c... 两轴只读早审：Standards0阻断，Spec2 P2；0测试/资源，不是源码通过。
原proposal已保留在上一节及固定私有snapshot；**以下修订覆盖其adopt同槽/闭包与candidate丢弃
矛盾，旧proposal表不作当前执行合同**。相应actual review追加既有receipt/previousSHA，不状态commit。

#### P2-1：显式v1 A→v2 A2，不覆盖旧record/hash，不超过两slot

1. 起点v1 current A+oldPrevious P：必须先维护停A（原显式service-stop，不是adopt隐式stop），
   精确readRecord/closed-content/owner/hash证明P非current且非running，显式discard P（复用原
   CleanPreparation有限删除且先补完整记录核验），确切目录不存在+父dirfsync后才可adopt。
   P未知/foreign/满两槽时拒adopt；不复制A成第三槽。
2. `service-adopt-layout -instance -version V -operation UUID -approve-local-acl`要求原A inactive，
   完整静态验证A Descriptor/SHA/ELF/Go/stamp与旧5文件closed-content并捕获逐文件SHA/size/
   mode/UID/GID/dev/ino以及目录稳定identity。先持久journal `adopt-planned`，钉A→新UUID A2、
   相同binary SHA、旧unit/record版本/hash、旧config rawSHA、CAbytesSHA、相同规范runtime安全
   digest；凭据仅固定当前引用，不复制/存secret/hash，不写旧record。A2完整3文件复制校验后
   `adopt-slot-copied`，仍仅A+A2两slot。
3. 固定安全集复制到/etc/starteredge/<id>，new config仅CA路径换固定位置，旧/new rawSHA分别
   记录；通过同一规范runtimeMetadata只读摘要证明ControlURL/规则/CAbytes/credential引用语义
   相同（路径排除），CA原字节同hash。全部文件正确owner/mode/fsync后`adopt-security-copied`。
   该步骤不得修改A旧文件；unknown先status，未确认不得出版unit。
4. A inactive/PID身份确切结束；unit v2与deployment V+1各自安全原子发布并校验两者匹配A2、
   固定安全集/摘要后`adopt-published`。任何混合一律blocked，不因为A2可读就猜active。
   daemon-reload确认后`adopt-reloaded`，0start/enable/credential操作。
5. 写持久`legacy-cleaning`意图，唯一cleanup对象是本operation旧v1 A、目录identity和5个已捕获
   精确file proof。每次显式recover只验remaining为该closure子集：明确NotExist才可视已清，
   其它error/extra/symlink/owner/hash/inode变化均保留blocked；不再用已部分清掉的readRecord
   猜所有权。固定文件逐个remove、preparation marker最后、rmdir非空拒、父dirfsync。
   旧A确切不存在且A2/新安全集/unit/record仍匹配才`adopted`终态，留下A2一槽供B。

journal有限增量字段：旧/新config rawSHA、runtime安全digest、旧PID+process身份hash及两unit
hash；cleanup proof最多5个固定文件enum/size/mode/UID/GID/dev/ino/SHA（无路径/正文/secret），
旧目录只比较稳定identity不比较size/nlink。必要新安全集和unit/deployment发布后状态均有限。

| adopt持久phase | 完全known现场与显式恢复；其它均blocked |
| --- | --- |
| adopt-planned | A旧5文件/unit/record不变且inactive；A2 absent或仅本operation preparation子集；显式完成A2复制，不start |
| adopt-slot-copied | A不变+A2完整；新安全集absent或本operation精确已知子集；显式完成固定安全复制并核两个摘要 |
| adopt-security-copied | A不变+A2及新安全集完整，旧unit/record仍A；显式出版；unit/record混合则blocked不猜 |
| adopt-published | 新unit/deployment均A2且inactive；显式reload，未知结果先status，已加载完全相符才明确confirm-reloaded |
| adopt-reloaded | A2/unit/record/loaded配置全相符且inactive；显式开始legacy-cleaning意图，不能start |
| legacy-cleaning | 当前A2与安全集全相符；旧A remaining exact proof或absent，显式继续有限清理/finish-adopt |
| adopted | 旧A absent，仅A2一binary slot，部署V+1；可以后续显式stage B；不自动start或称admitted |

多文件混合/未知PID/unknown stat始终停。旧A partial只在legacy-cleaning已经持久化后按proof恢复；
旧record hash从不重写；marker最后清理，即使marker已去且rmdir前中断也须journal proof+空目录
identity重核，非无条件删。初始私有journal目录为空但无intent时只能显式重新plan/adopt并完整核A，
不能继续未知复制。v1 root动作遇本instance未终结迁移/未知journal目录必须status先行，不绕过。

#### P2-2：显式cancel-stage，不与oldPrevious discard混淆

`service-cancel-stage -instance -version V -operation UUID -journal-version J -slot B -binary-sha256 SHA`
只接受同operation的staged、deployment仍current A/version V、candidate B非running/noncurrent，
且固定3文件完整closure/hash/owner与已保存的stage proof匹配。先write/fsync `cancelling`意图，
再逐个清本candidate固定文件（marker last）/rmdir/parentfsync，B absent且A/unit/record安全集不变
后write/fsync `cancelled`终态。中断只允许同operation/expected journal version的显式recover
继续remaining proof；额外文件或未知error保留blocked；不rm-f/RemoveAll/递归扫。

cancelled不增加deployment version，journal CAS版本继续单调，下次显式stage C用新operation，
当前仍A且已腾空一槽，不逼switch B。oldPrevious discard仍单独动词、不得删current/本candidate。
rollback选择的是已保留previous，candidateOrigin=previous，不当新stage B删；其staged abort只
终结计划保留previous，不做文件删除。adopt中断只走上表显式recover，不复用cancel-stage绕清理。

#### 两项接线前提进一步冻结

machine catalog GET完整复用machineSecret拒query/Cookie/Origin/x-token、唯一Bearer/header预算，
Module begin/finish/drain/原deviceGate容量；不能只AuthenticateAgent便认为边界齐备。返回有限
AgentID/gen/revision/digest/已Load descriptors，no-store，无secret/业务proof。客户端仅当前安全集
CA/SNI/ControlURL/credential，fresh固定GET2s，无proxy/redirect/retry/额外probe；响应有限严格
schema，C2最终fence处理TOCTOU，保存的receipt不能再次作为授权。此新route尚未接线。

**catalog revision0必须有限upgrade_catalog_not_configured拒升级/rollback远程批准**，不由
actualInfo合成不存在的完整descriptor，不扩默认exact-current；v1本地adopt仅复制原已完整验证
binary、保持安全语义且0start，可以独立于远程升级目录做。需要完整非零目录才可stage/switch/
rollback，实际previous仍要每次live核；该早审闭合前不实现特权迁移或新machine HTTP。

journal低风险实现将覆盖两套有限phase、cancelling/cancelled以及新operation部署版本保持，
真实owned IO/断点decision不冒root系统调用/native功效。固定根/锁/原error/预算/所有human不变。


C3 revision2 deeb2642...早审两轴0：Standards无新阻断，Spec原2P2关闭/无新确定阻断；root
全文核SHA，均仅只读snapshot，0测试/源码变更/资源。已追加现有receipt/previousSHA，原d066
Spec2blocked历史保留。此为设计合同核验，不冒实现/native/完整P3通过。继续journal源码checkpoint，
machineGET与v2特权layout/lifecycle仍独立后继，不在当前journal IO测试中偷偷运行。


### C3-J：journal/有限断点开发checkpoint（review base ed1a9db5）

范围是已有edgeservice内部journal值/持久化/有限status决策、两种精确remaining-proof清理原语与
私有v2 unit模板；尚未接CLI、machine GET、v2 adopt执行器或任何系统服务动作。
权限key/schema/grants/HTTP/DDL/deps/toolchain变化均0。生产入口只允许canonical instance固定
/etc/starteredge/<id>/journal、原Ubuntu24/root门禁及instance flock；测试仅私有owned目录FD。
默认v1单位模板字节保持；v2模板始终使用当前固定安全配置，回退不选旧slot配置/CA/credential。

- C3-J01：8KiB canonical journal，固定UUID/摘要/版本/有限phase，CAS拒迟到/跳阶段/同operation
  换pin；adopt-planned→adopted、staged→cancelling→cancelled以及previous-origin只终结不删。
  cancelled不增部署版本，新stage须新operation/slot；catalog0不允许upgrade/rollback。
- C3-J02：新0600文件完整写/fsync，初始独占link不覆盖、后继在原锁下CAS rename、父目录fsync；
  严格目录/文件UID/GID/mode/dev/ino/nlink和canonical JSON。未知临时/foreign/篡改保留拒绝。
  完整.next或首次link别名可显式核对，先确认物理状态再发布phase；不会stop/reload/start或重放。
- C3-J03：legacy五文件或candidate三文件闭包/逐文件proof/marker last/rmdir与父fsync；仅明确
  NotExist视为已清。目录比较稳定identity，额外文件/symlink/更换owner/hash/缺marker仍拒。
  仅未来固定路径执行器核持久intent与unit/record/PID后可调用；本批不声称已接特权清理权限。
- C3-J04：status纯决策要求unit/record/安全修订/PID对应；已验证缺席或有限准备与unknown分开。
  早期A2/固定配置不存在时不虚构现场SHA；已有完整输出提示显式confirm而非盲目再复制。
  terminal adopted/cancelled允许后来明确start/restart的现场，但running仍不等于admitted。

实际红绿（私有日志在原reports，原错误/准备失败不覆盖）：
1. 原私有v2 wrapper复用v1渲染，真实模板断言红：config仍指旧slot；改成共享渲染内的固定安全
   路径，v1精确字节黄金SHA和原低权unit约束保留，原unit检查绿。
2. adopt缺席真实决策红：缺A2 SHA被当身份未知；修为有界已验证准备/缺席事实，旧legacy config
   与新config分别核对，未知不推进；该新例和受影响pending/phase小集3顶层绿。
3. 最新原命令：Go1.27.2，GOPROXY=off/GOSUMDB=off，无DSN，
   `go test -race -count=1 -v ./internal/starter/tunnel/edgeservice -run
   'Test(Upgrade|ServiceUnit|ServicePreparation|ServiceCleanup)'`，实际选19顶层+53子项全部通过；
   不是全package。此前原3项LocalService/RootHelperEnvironment/Unit检查亦绿，未机械重跑。
   另077子进程真实IO4项绿；测试owned TempDir由原testing finally清理，无活跃fixture/系统资源。
4. 两次测试准备编译错误（readOnly返回值个数、缺席字段未插入）均0测试，单列在原日志；后继
   正确编译取得上述真实红/绿，不把准备失败当产品红。gofmt/diff check通过。

证据边界：真实owned文件IO/fsync/rename/link及预构造持久断点，不是断电/kill/native root或
正式两release升级证明；PID/metadata断点是纯输入判断。原error经Unwrap/Is保留，出版后sync
失败返回失败且不删已出版winner，不能将未知视pass。machineSecret路由/2s TLS客户端、v2
布局迁移/当前安全集执行/旧v1动作fence、loaded-unit核验及root清理授权仍后继独立切片。
本批0受管release/PG/Docker/browser/native/preview/full/CI/push；所有既有人验/P1/父dirty原样。
完整P3 final仍需同最终HEAD完整verify+显式ownedPG/适用专项/完整CI与独立review，不挪窄绿。


### C3-M：固定machine catalog GET与单次TLS读取（review base cc155354）

实施范围：已有routecontract的第三个有限machine只读入口、Module内部完整machineSecret与
begin/finish/drain/deviceGate2、AuthenticateAgent实时generation与原DB catalog pin；
固定GET /api/starter/tunnel/agent/catalog，no-store且<=8KiB。无business proof、secret或新权限key。
响应仅当前AgentID/generation/catalog revision/digest/完整已Load descriptors。零catalog返回
upgrade_catalog_not_configured；DB不匹配拒绝，不从actualInfo伪造descriptor。默认disabled路由
与host隔离消费者同步，CRUD Route.Validate不扩匿名入口。schema/grants/DDL变化0。

C3-M01完整机器边界/错误方法与非console host拒绝；C3-M02已认证无catalog有限拒绝、
有catalog严格DBpin且generation绑定；C3-M03有限canonical DTO/digest/descriptor校验；
C3-M04本机仅从当前Config+private credential读取，fresh单次GET2s，严格CA/SNI、无proxy/
redirect/retry/额外probe；输出为本次操作只读快照，旧receipt不作下一操作授权。C3-M05 drain/
取消与容量退出原handler，测试真实loopbackHTTPS，不root/syscall/正式二进制执行。

预测/停止条件：route旧console fallback不能提供受认证catalog；无key/坏Bearer/撤回generation必须
先拒绝，不泄漏catalog；catalog0与DBpin变化必须不同有限拒绝；坏CA/异主机/redirect/超界或
不匹配metadata拒绝，单次请求无retry。仅受影响Go offline/noDSN/race/count1与diff；失败先
原私有首错，不新build/fixture框架/PG/Docker/browser/native/full/CI/push。v2 CLI/lifecycle仍未
接线，C2最终fence处理TOCTOU，fresh GET不等同admitted。所有human/P1不变。


### C3-J repair：old-stopped可显式取消，不被迫出版B（base7197d682）

固定7197原source review实际结果保留：Standards0（亲跑6顶层16子项+diff），Spec1P2
（静态0tests）；root确认old-stopped没有合法abort但status承诺rollback，不能记整体通过。
本微修只journal有限transition/status及原ownedIO/状态测试：old-stopped的upgrade/new-slot
可先durable cancelling再精确清候选/终结cancelled；rollback/previous-slot只终结cancelled，
没有删除previous的权限。部署仍V、A与当前安全摘要不改；adopt/版本CAS/closed proof不放宽。
状态提示explicit_resume_or_abort_switch；cancelled且inactive可后继独立explicit start A或新stage，
active old-stopped直接start仍blocked。纯本机abort不查远程catalog，因此B撤回不会逼publishB；
restart仍必须由后继执行器核当前安全集/live信任/PID，不把旧receipt当授权，0自动start/replay。

真实红：2顶层4子项，old-stopped取消写journal返回ErrService/status仍承诺无合法rollback。
修复后最小受影响选择Go1.27.2 offline/noDSN -race-count1：8顶层35子项全过，含2新顶层4子项，
其它是原phase/CAS/physical mismatch/terminal restart/pending confirm/remaining closure反馈。
真实IO把取消意图与终态读回、部署版本保持；普通owned candidate FD精确清理与previous文件
保留；生产root-owned journal proof未为测试放宽，尚未接特权执行器，不冒native集成证明。
原TempDir finally成功，原Error/未知与foreign拒绝保持，无fixture/系统资源。
权限/schema/HTTP/budget/deps均0变化。修复commit只本段+3个journal文件；工作树已授权machine
GET后继dirty保留不纳入本commit，测试在该开发树仅执行本journal小集，源边界明确记录。
0ELF/release/PG/Docker/browser/native/preview/full/CI/push。复核仅7197..repair固定源，不重审C2。


C3-J repair review父确认：固定cc155两轴均0新finding、原Spec P2关闭；双方各亲跑2顶层4子项
Go1.27.2 offline/noDSN/race/count1非缓存，Standards另diff。原7197 Spec1blocked历史及
previousSHA保留在既有私有receipt，非rootexecutor/native/freshtrust证明，不状态commit。

#### C3-M实际实现/验证收口

- Module只在console固定GET提供机器只读目录；machineSecret原拒hint/唯一Bearer/64KiB
  header预算全部复用，另拒bare query；原deviceGate2/begin/finish/root drain/2s socket guard，
  AuthenticateAgent实际查当前DB generation后比较原opaque runtime catalog DB pin。不增加新
  机器身份、角色或business proof；catalog0有限not-configured，失配拒绝而不生成descriptor。
- wire DTO独立于opaque Catalog，8KiB strictJSON/无额外字段/无duplicate/canonical编码，
  AgentID/gen与本机当前private credential精确匹配；完整descriptor清单/digest由原manifest
  规则再核。返回projection不能构造已Load Bundle或修改runtime pin。
- edge ReadCatalog当前config要求显式CA；HTTPS证书/SNI/credential、single fresh GET2s，
  无proxy/redirect/retry/附加probe、不写credential。只读snapshot每次重新GET，历史文件非授权。
  网络/读取error用有限Error文本、原cause保留Unwrap/Is；未知schema不返回原正文/地址。
- 入口消费者同步：TunnelHosts三machine handler参数、HTTP host/GET405与CRUD注册拒绝；
  默认disabled路径404（即使optional tables已全drop）。未注册成普通Gin匿名business route。

实际反馈：原host入口控制红1顶层（catalog落console而非新handler）；未钉CA红1顶层（不应
  fallback系统roots），后严格要求显式CA。首次多包检查中tunnel新测试误引用不存在Approved
  字段属编译准备0tunnel tests，其他包6顶层28子项已绿；修正测试按Proof值比较。后HTTP批次
  测试把原capacity429误预期503，只有断言预期错误，生产gateway映射与门槛未改。
最新同源窄命令：Go1.27.2、offline/noDSN、race/count1，
`go test -race -count=1 -v ./internal/starter/tunnel/agentartifact ./internal/starter/tunnel/edge
 ./internal/starter/tunnel ./internal/starter/routecontract ./internal/starter/runtime -run
 'Test(CatalogResponseExact|ReadCatalog|MachineCatalog|TunnelHostAssembly|TunnelDisabledDoesNotRequireTablesSecretsOrEntrypoints)'`
实际10顶层39子项全部通过：strictDTO17子项；真实loopbackHTTPS current credential/catalog
绑定、9种machine拒绝、default0有限拒绝、DBpin失配、真实generation变化/credential撤销；
原capacity429；Module实际认证SQL Promise barrier中drain取消/socket join/slot释放；客户端
redirect/截断/超界/错身份/unknown/no-store9子项，取消/真实2s截止/坏PEM/SNI拒绝4子项；
fresh两次请求计数与projection副本不修改pin/credential；disabled/host消费者。gofmt/diff通过。

容量边界如实保留：connect原deviceGate token持有至WSS结束，两个占满时catalog也返回原429，
不会自动断开其它Agent或新增池/重试/提高预算；后继CLI须明确呈现capacity，不能把读取失败
当旧receipt仍有效。该限制不是本次测试失败/新权限，源复核时显式检查此预算行为。
测试使用原小型marked ELF fixture静态Load作为两Bundle输入，不执行待检binary，不是正式
双release/native/root证明。真实测试服务器/SQLite/TempDir均原finally关闭清理，0managed
allocation/正式release/PG/Docker/browser/newpreview/native/full/CI/push。所有既有人验不变。
v2固定路径安全集、adopt/root CLI、loaded-unit/PID、旧v1未终结journal绕过防护与restart
freshtrust仍后继切片，不把只读GET或J通过当已接线；完整P3验收保持待最终固定源原合同。


### C3-M05容量合同修订：短请求共用注册容量4（base5c108c72）

固定5c source review：Standards hard0/smell0但设计容量P2=1；Spec同一P2/其它新问题0。
Standards实际4顶层4子项、Spec3顶层0子项，offline/noDSN/race/count1非缓存；双WSS容量
问题是双方静态生命周期追踪，不冒之前真实双WSS测过。既有receipt保previousSHA与blocked历史。
父纠正早审reuse deviceGate遗漏长生命周期：原connect将gate2持有至WSS结束，正常2在线
设备使fresh catalog恒429，不是暂时拥塞；本段覆盖上方C3-M05/revision2的旧容量约定。

限定变更：catalog与原注册enroll共享现m.enrollment短机器容量4，deviceGate2只保长WSS
原职责；不添池/增总额/队列/retry/自动断连接。两入口只共享容量、互不共享权限或动作。
原machineSecret/lifecycle/2s/no-store8KiB/DBpin与TLS客户端不变，unknown不读旧receipt授权。
权限/schema/DDL/grants/HTTP DTO/timeout预算变化0，0rootexecutor/journal改造。

真实红绿出口：同一个control的两条已接受真实WSS占满deviceGate2、旧A持续在线，旧实现
fresh严格TLS GET429红；修复后GET成功且精确agent/gen/revision/digest，前后两binding/nonce/
原broker session不变，第三connect仍429。4个实际catalog请求在原SQL barrier持短池，第5
catalog及enroll均429；取消释放一个、新短请求可入，明确失败/正常返回/drain最终池0。
只原marked ELF静态Load+窄Go race/count1、diff，单次红后集中绿，不重跑全10+39；所有
inprocess fixture/HTTP/SQLite/TempDir原finally精确清理，不执行待检binary/宿主root。
0managedrelease/正式双build/PG/Docker/browser/preview/native/full/CI/push，所有human/P1保护。


C3-M05实际红绿收口：原5c实现下，两条实际accepted Agent（同control/current+previous
两份原marked ELF静态Load metadata）均占deviceGate2，fresh ReadCatalog真实返回有限错误，
整case红。原客户端不投影HTTPstatus，429归因为该现场固定容量分支的源码映射，不伪称
原日志采到了status字段。修复只换GET获取/释放m.enrollment4，原connect/注册行为不变。
修后同两条WSS未stop/rotate/换nonce，A/B各fresh ReadCatalog成功并精确匹配AgentID/gen/
revision/digest；前后binding与两个broker session均不变；第三实际WSS连接尝试仍429。
仅证明已有broker连接保留，不冒实际业务访问/正式双Build/native证明。

另四个真实TLS GET在原GORM认证SQL barrier持短池（非fake token），第5 GET与原enroll
POST都429；取消一个请求后槽位归还，新真实GET可进入；放开剩余请求按默认catalog0
有限拒绝并最终enrollment0；early401也不漏槽。原drain用实际SQL barrier确认取消/join，
最终短池/长池均0。原短pool429/DBpin失配/gen变动/credential撤销9个子项仍绿，未删旧oracle。
实际命令：Go1.27.2 offline/noDSN/race/count1，`go test -race -count=1 -v
 ./internal/starter/tunnel -run
 '^TestMachineCatalog(FreshReadWhileTwoActualAgentsKeepTheirWSS|AndRegistrationShareFourActualShortRequests|DrainCancelsAndJoinsOriginalModuleRequest|ActualLoadedBundlesFiniteHTTPBoundariesAndLiveFences)$'`。
实际4顶层9子项全部通过，非缓存；未重复10+39或J/health/全套。gofmt/diff通过。
所有inprocess Agent goroutine/Module/HTTPS/SQLite/TempDir原finally成功，只有本次私有
log/receipt保留；0其它资源/managedrelease/PG/Docker/browser/native/CI/full/push。此仅容量
修复源码候选，等原两轴限定5c..repair核验；旧5c共同设计P2归属保留，不称已通过native/P3。


### C3-E最短原生执行链（review base a3fb2023，后继原生proof前checkpoint）

按deeb已审设计落实：明确inactive v1 A→samebinary v2 A2/原record不改→fresh已Load候选B
stage→switch B→显式rollback A2。所有version/operation/journal CAS在原instance flock内；
前后读真实unit/loaded ExecStart/User/Group/NeedDaemonReload/MainPID/proc出生与exe身份。
固定/etc安全集与当前private credential不随binary slot回滚；catalog每stage/switch/rollback
单次当前TLS GET2s/精确revision+digest+descriptor，拒绝时不重试/沿用receipt。

E01 v2 deployment/slot/固定安全路径有限closed-content，<=2slot，原v1单位字节不改；adopt
旧P满槽先显式原cleanup，adopt不隐式stop/start。E02 journal durable phase与unit+record
分别publish/fsync，混合/未知blocked，status不是授权。E03 stage现有bundle全原Load；
switch/rollback只binary，stop确切旧PID后publication/reload/新PID核验，running非admitted。
E04 staged/old-stopped cancel新slot先cancelling/proof markerlast；previous只终结，legacy
cleaning显式recover仅固定known remaining proof；未知不自动写。E05 原v1写动作见本instance
未终结/未知journal不能绕过；必要v2 status/start/stop/uninstall消费者有限接线。

CLI仅现starteredge有限本机命令/显式instance+双version+operation，root门禁/固定命令参数/
过滤env、总15s/status5s、16MiB/2slots不变；no可变installroot/执行回调/通用workflow。
本批schema/DB权限/grants0，local v2 record/layout是显式opt-in非startup迁移。演进consumer
是原serviceRecord/unit/CLI/cleanup以及后继native fixture新/etc namespace absence证据。
先owned IO/纯规范值与命令构造/非法输入不触host小回归，不在本机执行systemctl/useradd/
固定root写入，不自行release/native/PG/Docker/browser/preview/full/CI/push。原生两正式制品/
同control/访问/nonce/exactcleanup/platformrestore须源码固定审后专用runner一次proof。
后续更多crash断点矩阵/显式oldPrevious discard/manager在最短native反馈后扩，不伪称完成。


#### C3-E实际checkpoint与边界

C3-M a3fb两轴原设计P2关闭/新增0：双方仅实际1顶层0子项双WSS+fresh TLS（非缓存），短池4
和取消只静态核；Standards另diff。已追加现有receipt repairReview/previousSHA，不冒全套亲跑。

本次执行器落实固定root内的v2 deployment.json（版本/current/previous/安全修订/固定配置CA
SHA/安全digest/credentialName/UIDGID）和binary-only slot.json+marker；新/etc命名空间只显式
adopt创建，v1老record/配置/CA从不改写。adopt要求旧P先由原显式cleanup移除，仅A时复制同
SHA A2，稳定安全配置仅CA路径迁移，effective digest与CAbytes/credential引用相同；0start。
后继stage从本次fresh机器目录选精确Build+SHA+完整descriptor，再原Load完整bundle，<=2slot；
switch每次fresh目录/版本钉住，旧PID出生身份结束后unit与record各自CAS/fsync、reload确认
loaded ExecStart/User/Group/FragmentPath/无DropInPaths，启动后核/proc exe/inode/UIDGID/
出生身份；显式rollback也同样，只改binary指针、保当前安全集与凭据，running非admitted。

CLI已接service-adopt-layout/stage/switch/rollback/cancel-stage/upgrade-status/upgrade-recover，
显式instance+operation+deployment/journal双version及相应catalog pins；原service-status与
start/stop/restart/uninstall识别已opt-in v2，v2 start/restart另fresh核当前binary接受目录。
原v1 Install/Enroll/CleanPreparation遇本instance任何迁移namespace（含未知/未终结）拒绝，
不绕过journal；原v1无namespace时行为和unit字节保留。uninstall仍只退unit、保UID/配置/数据，
不冒最终namespace cleanup完成。Result仅新增omitempty journalVersion/operationID，原v1
结果不增加字段；现Stage/Code有限细分本机阶段/叶失败，原cause不输出但保留可unwrap。

本地IO/纯值反馈而非native功效：
- 真实owned目录FD原路径被替换时，初版publishLayout仍发布到旧FD，新增原红1顶层；修后
  FD+路径稳定identity在前/发布前核对，独占新目标、expected-byte CAS、0600临时完整写/
  fsync/rename/父sync，foreign/symlink/hardlink/原error/context都保留，未知不误清winner。
- 实际模型反例：journal已reloaded、start结果丢失但record/unit/新PID已确知时，旧status
  无合法confirm，新增原红1顶层；只补原reloaded→candidate-started合法transition的显式
  metadata确认。CLI recover重新读取物理facts+fresh catalog（钉原修订）后才提交，不再start；
  mixed/旧PID未结束仍拒。未更改Type=simple/超时、未靠猜测sleep修真实进程。
- Go1.27.2 offline/noDSN/race/count1开发窄集最终20顶层20子项通过（9个新V2/1新CLI加
  受影响原模板/元数据/journal/输入安全小集）；最终公共input validator搬到跨平台共享与
  loaded DropInPaths细化后，只定向3顶层0子项再过，不机械重跑全部J/M/health。
  原编译检查exit0/0tests；全部都是普通owned TempDir IO/内存规范值/固定命令构造/无效CLI
  拒绝，除原metadata测试自有loopbackTLS外无网络执行器。系统show/proc解析输入是样本，
  不是读取真实特权service；没有运行systemctl/useradd或任何固定root写入。

拟专用runner的最短实际旅程（尚未执行，不冒通过）：v1 A stop→adopt samebinary A2→显式
start A2（当前非零目录接受A）→stage受信B→switch B/读新PID→有权control verify/实际访问→
显式rollback A2（当前目录仍接受A，安全集/credential不回滚）→按C2新nonce/实际访问核对。
每步使用实际status返回的双版本/operation，示例计数不替代现场。坏B失效后不自动fallback，
明确fresh核previous后rollback；whole native lifecycle+exactcleanup+/etc新namespace最终缺席/
platformrestore要在后继原生fixture消费者同步后，以两份正式已审release同control证明。

本checkpoint只最短主链+已持久legacy-cleaning/cancelling精确remaining-proof recover，以及
新PID已知的明确confirm；adopt-copy中途未知/完整.next映射、多文件混合、stage未publish的
partial、更多crash矩阵仍blocked保留（不会自动修复/清除），后继native最短反馈后再扩。
v2 oldPrevious明确discard尚未接，此时满槽stage有限拒绝、绝不暗删或第3槽；后继范围单列。
root source review前不把本执行器当可交付native/P3。所有新owned测试原finally成功，0受管
release/正式双build/PG/Docker/browser/preview/nativeCI/full/push，所有human/P1/父dirty不动。
影响属runtime/文件身份/执行安全，完整P3候选最终仍按原矩阵full verify+显式ownedPG/适用
specialist/完整CI+源码/体验review；本次窄检查不代替，只为尽早独立审后原生proof。


### C3-E双finding修复（review base2a013c19）

固定2a早审实际：Standards1P2 cause传播（亲跑4顶层0子项+diff）；Spec1P2副作用前slot/journal
pin（亲跑2顶层0子项），双方offline/noDSN/race/count1非缓存、前后clean；均无native/ELF/host，
root已读确认。原blocked/receiptSHA/previousSHA保留，不能记完整源码通过或值测试等同服务证明。

仅修这两风险：journal require/read与strictFile等已有限包装IO错误原样返回；确认缺席/内容
错误另语义拒绝。集中私有guard校验完整已读slot值与journal current/candidate UUID/SHA、
new-slot创建op（previous-origin保历史op），按phase核当前deployment已指current或candidate；
在fresh接受前和stop/publication/reload/start等每个副作用前重读/核pin，不靠最后inspect报错。
不新workflow/可变root/systemctl hook，不改native预算、TLS fresh/完整descriptor/owner/safety
规则；原正常rollback安全集保留。权限/schema/grants0，后继nativefixture研究保留独立不混入。

红绿出口：真实owned journal closedFD/读取错误经生产require seam仍errors.Is/As命中原cause、
有限Error不含secret，缺record/语义错仍拒；纯已验证slot值模拟catalog仍接受的A替换B、current
SHA变化、new-slot错op等必须在guard拒，previous历史op及正常switch/rollback为正例。无Root
路径开放，不伪称系统调用counter实测，实际顺序由本次源码+后继单次native proof佐证。
仅必要Go窄race/count1/语法/diff；0ELF/root/native/managedbuild/PG/Docker/browser/preview/full/CI/push。

本次实际：`c3-executor-finding-pair-red.log`两新增顶层均红（journal经executor丢closedFD
cause；原未pin的已验证slot值接缝接受替换）。修复后同两项绿；补齐语义坏record拒绝与五个
phase的替换/currentSHA/new-op负例后，最终只跑edgeservice窄集，Go1.27.2 offline/noDSN
`-race -count=1 -v -run '^TestV2(ExecutorJournalAndSafetyReadRetainFiniteIOCause|SwitchSlotIdentityRejectsAcceptedReplacementAndKeepsPreviousHistory|OwnedPublicationCASNoReplaceContextAndOriginalCause|SwitchValuePreservesCurrentSecurityAndCredentialOnRollback|AdoptValuePreservesCAACLControlAndPrivateCredentialReference|UnacknowledgedStartCanBeExplicitlyConfirmedWithoutReplaying)$'`
6顶层13子项非缓存全过，diffcheck通过。最终日志`c3-executor-finding-pair-final.log`。

实现边界：requireRecord统一缺席拒绝与原有限IO错误传播；readSafetyV2是生产固定root
reader调用的私有FD接缝，没有配置root/owner放宽；同一C3-E范围的strictFile、closedLayout、
readDeployment/readUnit/readSystemd/observe已包装错误在调用方先原样返回，旧v1通用错误
策略不改。readSwitchSlots按阶段校验双slot完整读取结果、journal SHA/UUID/创建op和当前
unitSHA；loadedSwitchCurrent再比实际loadedCurrent返回的slot，而不是忽略它。fresh接受
前及stop/publish/reload/start前各读此接缝，status/recover同用slot绑定；rollback保历史
创建op与当前安全材料。纯值回归包括所有五阶段，不是系统服务副作用counter实测；owned
journal与FD错误、CAS/no-replace为真实临时文件IO，未知/语义错仍拒。原finally清理临时
目录及FD成功，无新增宿主/受管资源；native proof输入/namespace清理的既有只读准备保留。

### C3-N 最短专用原生proof入口（base a813；开发阶段0特权执行）

a813两finding微审关闭：Standards亲跑cause1顶层0子项+diff、Spec亲跑slot1顶层13子项，
均固定clean/offline/noDSN/race/count1非缓存；只IO/值与源码顺序，非系统counter/native。
现receipt保2a两个blocked与本repairReview/previousSHA，不新增状态提交。

本切片只现agent-native runner/fixture/严格receipt/新namespace exactcleanup消费者，权限与
schema0；不扩executor/manager/UI/恢复矩阵。AC-C3-N01保原native7stage与150s/90s主链、
20s cleanup、5s restore、原15分钟job，新增独立case同等时限串行而非挤入原case；N02
control/candidate B用本轮完整shared release；A用同固定已审HEAD原正常受管build producer
完整生成一次，source/mode/toolchain相同、BuildID/stamp/SHA不同，不冒功能版本不同。
两份均原loadArtifact完整manifest/inventory/SHA后，再原LoadCatalog完整静态Load；单个
A构建沿原锁/5GiB/8GiB，私有产物只登记一次，无重制manifest/markedELF/替换binary。
N03真正offline plan/apply后同control接受B+previousA，v1A→stop→samebinaryA2 adopt→
fresh startA2→stage/switchB→新PIDnonce/verify/访问→fresh rollbackA2→新PIDnonce/访问，
安全config/CA/credentialhash全程不回滚；running/admitted独立核对。N04初始与最终/etc/
starteredge双父/UUID/deployment/安全集/journal缺席独立证明；known terminal/partial闭包
按本次UUID/op/marker/hash/identity清理、未知保留，unit/UID/group/lock/state与platform
恢复仍严格AND；runner销毁不能算cleanup。N05只无特权JSON/命令构造/ownedIO/decision
回归与语法/diff；本阶段不构建A/B、不下载、不PG/Docker/browser/preview/native/full/CI/push。

准备构建A在Go测试计时之外，旧case与新case各原`go test -timeout=150s`，原job15分钟
不增加；每个真实case先90s主操作、finally20s精确cleanup+5s平台恢复。`go test -timeout=150s`管test binary而不含Go编译；
余35s是静态Load/报告准备/退出的余量，不冒编译也被该150s约束。Go编译与完整A producer
在test计时外、仍都受原15分钟job deadline与原受管budget限制；不足则环境/构建失败，
不跳旧case或扩预算。
所有旧human/P1/父dirty排除。首次真实proof只在固定此源review后原专用Ubuntu24 job运行；
开发检查不是原生通过。环境准备失败0case与实际服务红独立归属，首错不自动重跑。

入口已实现：原`verify-agent-native.mjs --artifact ... --upgrade`先完整执行原case与原native/
platform oracle，才同manager artifacts目录正常build一次A，再串行单选新增原生case。
caseCount按实际原case+新case计，A producer失败新case0，原cause不被报告写失败盖掉，
原releaseBuildEvidence有限再投影，不复制error.message/raw。两个artifact complete loader
先行，Go再原LoadCatalog每份完整静态验证且仅保两份共享snapshot（不多留一对ELF buffer）。
B的候选输入仅两文件byte-exact投影，仍绑完整父release的manifest/SHA；无新manifest或
额外release export，A只原producer登记一次。新native结果与raw-Go/platform放原attempt的
upgrade子目录，原upload只取普通result/native/platform JSON，不导出raw-Go/buildlog。

新增case实际计划动作：v1A注册/run/pending→stop→B CLI显式adopt同SHA A2→fresh startA2→
指定verify与实际GET→stageB且核A2原PID/nonce/连接未断→fresh switchB→新PID/nonce/
低UID/no-new-privs/无cap+verify/访问→fresh rollbackA2→新PID/nonce+verify/访问。目录version
来自实际Module/DB pin，不靠协议相同兜底；控制面沿原Go-test冻结源码Module/WSS/TLS/SQLite
夹具，BuildInfo精确来自完整B，不冒额外starterd B进程/PG/浏览器验收。B阶段及回退阶段
都比当前config/CA/credential bytes hash，adopt另比有效安全摘要；slot观测1/1/2/2（历史
UUID共3个不等于同时3槽）。有权actor用原真实DB角色/Service，非新增万能身份旁路。

清理只固定UUID/已记录creation-op/已校验A或B descriptor：每个slot三文件closed proof，
本operation生成marker/slot与binary hash；/etc安全集/deployment/journal完整受限JSON读取，
先原生产status/uninstall完整校验再精确树清理。每次unlink前复核全部remaining files与闭包
目录，marker每slot最后删；单层rmdir及父fsync、实际UID/GID/dev/ino/mode/nlink/bytes核对，
无rm-f/RemoveAll。这里只全known terminal允许fixture精确清理；staged/old-stopped先用原
显式cancel、cancelling/legacy-cleaning仅原精确remaining-proof recover，更多partial/混合/
未知保留failed/unconfirmed，不自动start/reload或猜删。新/etc父最终缺席单独AND原unit/
slot/account/group/lock/state清理与原platformrestore；无额外namespace时才可恢复0777。
≤10文件/6目录，清理原20s，不为文件扫描扩时或自动retry；真实性能待专用runner。

开发检查范围：Go新4顶层0子项为slot/marker历史op边界、真实owned file hash/metadata/
symlink变化、partial/未知journal不授权清理、固定路径/closed-tree负例；不是root syscall。
Node原4+新4共8项：双Build/source/toolchain绑定、原150s单case命令、严格receipt/分母/
namespace/平台AND、原正常managed producer的固定失败stub（不执行真实build），非空
0case有限failure记录与原Error恒等/不retry/任意secret拒绝。Go1.27.2 offline/noDSN
-race-count1，Node24；syntax/diff。YAML parser本机不可用，保原job结构只加Node窄检查和
同入口--upgrade，供源码review核接线；不宣称已跑workflow。最终本片影响runner/root清理
安全，仍须后续同finalHEAD完整verify/ownedPG及适用专项/完整CI，当前只是开发反馈。
本候选footer `ci-lanes: agent-native`仅规划审后唯一专用诊断，不改selector/预算，不push。

最终开发出口：Go新4顶层0子项全过（非缓存/race/count1/offline/noDSN），Node8/8（旧4
+新4）全过无skip，三个脚本node--check及gitdiffcheck0。日志`c3-native-fixture-ready.log`
与`c3-native-receipt-ready.log`保私有，源码/日志SHA写现有checkpoint receipt。新namespace
额外记录before全absent、完整owned capture后prepared全verified-owned、after全absent；
不是权限不足当不存在。v1A运行及每次新版本连接都先实际读pending，再显式verify，不用
running冒admitted。准备代码收敛，真实双release生产、systemd/PID/nonce/访问/精确清理和
20s性能尚未执行；不能用本次值/ownedIO或fake-producer单测替代。所有旧human/P1未动。

### C3-N 实际执行分母微修复（base c4fc；0 native）

c4审查Standards0+Node8/diff；Spec1P2：Go命令前caseCount=1提前（Node8及Go纯值2顶层
0子项亲跑），无原生/ELF/资源；现receipt保原review与previousSHA，原来源不改。
本批仅计数producer/parent消费者/Node测试与broker就绪谓词；权限/schema/预算0变化。
N01从精确target+package的raw-Go run事件确定0/1；无run的准备/编译失败0，真实进入后
失败1；重复/错目标/错package/坏流为明确invalid且count=null，不能伪造正常分母。
父总数只能原已执行1加已确定新0/1；invalid保原已执行1、总数unknown，不为[0,1]猜。
成功仍原完整native/平台严格AND（另须唯一run），原error/stdout/rawSHA/cleanup不变。
生产command/capture与普通publisher有限接缝上做固定失败/JSON回归，不伪造完整manifest
或生成真release来绕producer准备。captureConnection同时等broker.HasSession，保原10s/
pending/verify，无sleep/重试，不把此正常就绪收紧说成已复现native红。不重跑Go/J/M/E，
仅受影响Node+语法/gofmt/diff，固定同一个实质commit微审；无下载/构建/PG/Docker/browser/
native/full/CI/push/root，所有human/P1/父dirty不动。

本次实际红绿：提取原命令尝试计数边界后，固定Go准备失败stdout无target run的ordinary
结果与父计数、坏流精确归属两项均红（c3-native-count-red.log，2/2 failed）；修后该2项
绿，再补真实run后失败/成功及错目标/pkg/重复/坏JSON仍重抛原Error。最后原+新Node
`node --test scripts/verify-agent-native.test.mjs scripts/verify-agent-native-upgrade.test.mjs`
11/11无skip（旧8+本次3），日志c3-native-count-focused.log，syntax3/diff0。没有生成或
伪造完整manifest/release，只调用与生产相同的capture/publisher/parent计数seam；编译失败
JSON与空stdout0，精确run1；异常流null/invalid并保父originalCaseCount=1、总数unknown。
有限result不含任意Output/原错误正文，raw字节/RawSHA与cause原对象不变；成功加唯一run
要求，其它native/平台proof原判据不减。broker谓词只加原HasSession；本次gofmt/静态核该
一行，不跑Go，不称已复现原生过渡红。owned unit TempDir清理成功，实际native=0。

### C3-R 显式previous退役与已知准备恢复（early interface，base d81）

证据收口：原唯一run49500776986选release/native通过，expected partialgate红。root在同
immutable artifacts各额外受控传输一次后完成普通收据恢复；原EOF和summary dbc1bc...归档
保留，updated summary/receipt接previousSHA。两个case各实际1/总2，平台均restored，原/
upgrade/native/manager cleanup全success；CI Source f91ee...与local ee914...分记不跨Build。
A b18643fa...、B ae8fd17d...同reviewed源码/toolchain不同真实stamp/binary；正常升级/显式
rollback成立，不冒坏候选/全crash/全AC36/P3/fullgate。rawGo未导出/未伪造events重放；
runner strict oracle与root普通/平台二次复核分别归属。本次不再下载/重跑native。

R01主要任务：已A→B→A的当前A2可继续服务；operator明确退役unused B previous后可stageC。
R02不能删B后仍让deployment.previous或terminal journal把B当存在；双version、同instance
flock、完整current/previous slot/descriptor/hash/marker/op/目录身份、loaded-unit/PID先核。
R03只本机维护；不改current binary/config/CA/credential/业务approval，不自动stop/start/
reload，不扩大2slots/16MiB/15s(status5s)/5GiB/8GiB；root动作仍仅后继专用VM。本开发阶段
只值/ownedIO，未审不接特权入口。权限/API/schema/grants0；本机journal有append兼容字段
/新枚举，旧CLI遇新记录严格拒绝，不静默接受；非新数据库迁移/第二manager。
R04已知stage完整文件子集与完整.next只提供明确恢复动作；partial bytes/foreign/未知inode/
混合final unit+deployment一律blocked，不把recover变自动发布/重启/自愈。

**固定C3-R接口与顺序（550初稿+root具体修订；源码待独立复核）：**

1. CLI新增固定`service-discard-previous -instance I -version V -journal-version J
   -operation O -slot B -binary-sha256 SHA_B -approve-discard-previous`；不存在/空previous
   拒。复用原status/recover；discard是已批准本机unused对象退役，不因B被catalog撤回而
   无法删除，不借历史catalog给current start授权，后续stage/start仍fresh目录原合同。
   从原known terminal(candidate-started或cancelled previous-origin)构造意图，明确按各自
   before/after角色核current/previous与旧journal一致。nonrunning证据为原单实例systemd
   loaded ExecStart只指current、真实MainPID/exe/UID/GID匹配current或明确inactive0；再
   新增一次固定只读`/usr/bin/pgrep -U <已验证d.UID>`，stdout最多1024bytes/16个规范PID。
   exit0必须恰好只含MainPID(若active)，exit1且stdout严格空才是明确无进程(若inactive)；
   其它exit/解析/额外PID一律unknown拒绝。维护中的每个解绑/清理边界重核同UID进程事实，
   不kill/枚举任意外部路径，不增deadline或自动重试；工具缺失有限拒绝不安装。terminal
   有previous旧PID/birth时另核它已结束。这个新增只读OS接缝在早审前不执行或接root。
2. Journal复用固定fields，新增Operation=discard-previous、CandidateOrigin=retained-previous；
   CurrentSlot/SHA=A2，CandidateSlot/SHA=B；CurrentUnitSHA==CandidateUnitSHA=当前unit，
   仅此维护operation允许相等。Security/Credential不变；V→V+1只因previous元数据改变。
   CleanupDirectory/Files钉完整B三文件proof。OldPID/birth捕获本次current运行事实以防
   维护期间unit/进程被换；新op/双version CAS，原terminal j不可原地抹pin。

   | phase | durable deployment | 可明确执行/恢复的唯一动作 |
   | --- | --- | --- |
   | discard-planned | V/currentA2/previousB | 显式解绑previous；完整CAS写V+1/A2/empty |
   | discard-planned但已精确新record | V+1/A2/empty | 显式confirm-detach，仅journal推进 |
   | discard-detached | V+1/A2/empty | durable discard-cleaning意图 |
   | discard-cleaning | V+1/A2/empty | 原remaining proof精确B清理/markerlast/父fsync |
   | discarded | V+1/A2/empty，B明确absent | terminal保B墓碑；后续新stageC合法 |

   B只在解绑已持久且cleaning意图持久后删；status不再要求已删B存在，而要求墓碑proof
   完整absence。新stage以A2为current、d.Version=V+1，从discarded开始新op；不能错把
   维护j.Candidate B当成运行current。current合法后续restart仍fresh，但active discard
   journal期间其它v1/v2变更不绕过。不同inode/混合/仅部分解绑未知保持blocked。
3. Stage当前先copy完整候选再写staged意图，存在无journal孤儿的真实缺口。新增私有
   StagePreparation(optional/omitempty；旧record canonical字节不变)保存完整descriptor及
   预计算slot.json/marker bytes hash。`stage-planned`先持久UUID/op/预期内容，再创建dir；
   `stage-owned`持久dir dev/ino/UID/GID/mode后才写marker/binary/slot。mkdir之后但dir身份
   未durable的孤儿仍unknown，不能因名字像本次UUID就删。显式recover只对该sealed目录
   中0或完整预期文件子集继续；完整文件须精确SHA/size/mode/owner/nonlink/marker绑定，
   读到截断字节/foreign extra/missing marker却有其它文件就blocked，不盲重写。
   收齐三文件proof后才staged（原switch合同）。显式cancel在durable cancelling中冻结
   实际已确认的subset proof：非空仍markerlast；空dir仅封闭empty+原dir identity专门
   rmdir，不放松现有markerlast规则。未知不自动清；fresh catalog/source pin仍在恢复
   copy/进入staged前重核，withdrawn B可纯本机cancel，不授current start权。
4. 完整.next只承认原固定文件名`.next-O`、journal预先记录的before/after deploymentSHA、
   unitSHA和对应root directory identity。新增PublicationPreparation(optional/omitempty)
   承载这些限定hash/identity；不从未知temp反推授权。仅finals全old的已known physical
   状态、complete temp恰好为本operation预期新bytes时，显式recover先durable
   publication-next-cleaning(冻结临时文件inode/hash/种类+resumePhase)，精确unlink/fsync后
   回到原准备phase，让operator重新选switch/discard；不在recover里重发publish/reload/
   start。已经全new可仅确认原相应journal phase，不重放写；unit/deployment混合仍blocked。
   不接受partial temp bytes/foreign op/额外未知文件。旧journal无该预先pin不推测恢复。
   单phase状态与resume只固定old-stopped或discard-planned，不新通用workflow解释器。

接口审期间独立低风险实现：用既有v2 deployment/journal/slot值算退役后record，仅改version+
previous，保全部security/current；ownedFD实测同record CAS、陈旧expected/已改内容拒，及
封闭partial准备分类/完整.next SHA+目录/文件身份拒绝。不是生产root执行授权；早审闭合
后再接私有原executor和消费者，小批集中回归，不提前root/CI/manager/UI/新preview。

C3-R designReview(固定snapshot550dab4e...): Standards0阻断，Spec1P2：stage-owned
缺binary时普通recover无字节来源；均只读、0tests/resources，不记实现通过。root已规定
修订合同：新增固定service-stage-resume，同instance/op/deployment+journal版本及显式bundle
目录(可选binarySHA必须等sealed CandidateSHA)。只有stage-planned/stage-owned；原Load
完整检查operator重传bundle，expected完整Descriptor/metadataSHA从原intent取得，逐项相同
且fresh catalog revision/digest/批准相符才补missing文件，不exec待检binary、不存源path。
ordinary recover只确认/精确清理，不能copy。撤回/换pin/foreign/截断/mixed拒resume，known
本地cancel仍保留；seal只新增真实inode/fileproof，不更新approved内容/安全/current/op/dir。
.next按真实deployment.json.next-O与starteredge-I.service.next-O派生，kind/op/目录/oldnew
rawSHA预pin；allold仅清complete temp回原phase，allnew仅confirm，mixedunknown blocked。
本修订直接据此实现原私有executor，原设计P2待后继独立源码review核合同关闭。

**C3-R本次实现出口（原设计Spec P2待源码独立复核）：**

- R05 `service-stage-resume`只带显式Bundle目录/原instance、operation、双version及可选
  同SHA；普通`recover`不收目录、不copy。原`agentartifact.Load`后共用完整Descriptor
  比较，原sealed metadata SHA不变；fresh目录必须仍是原revision/digest。slot首次意图
  先durable，mkdir/父fsync/diridentity durable后才写marker、binary、slot；只有complete
  预期prefix可补缺，未知孤儿/截断/foreign/mixed保留。普通recover只能对齐全文件封seal。
- R06 `discard-previous`固定确认+exactslot/SHA，维护中不stop/start/reload、不GET旧目录作
  删除许可。真实loaded-current/UID/PID/birth及固定pgrep约束在解绑/清理边界复核；本次
  开发只检查命令对象/解析，不执行pgrep。V+1 detach先于durable cleaning，再原markerlast
  精确清B，终态discarded保墓碑。后继stage以A2 current开始，不能按旧CandidateB错位。
- R07 publication只检查固定kind/name/op及预pin的目录、old/new rawSHA。allold+complete
  temp先durable next-cleaning再unlink/fsync，回原phase；allnew只confirm，mixedblocked。
  system unit目录只对本instance reserved `.next` namespace拒foreign，不触别的unit；
  单次inventory最多512，超限有限拒绝。删除成功但fsync未知后，显式recover重核缺席并
  fsync后才终结；所有版本预留按剩余写次数有界，不在半途默许溢出。
- R08 同步固定CLI flags/usage、原native私有journal consumer的精确可选字段与terminal
  discarded、prepare阶段显式cancel入口；不改原nativecase/7stage/oracle/count/timeout。
  这不等于已亲跑新native链，原d81两case成功仍仅原source/budget的正常升级/回退。

权限矩阵/API/DB schema/grants均0变更；本机root专用命令仅显式operator，固定roots/UID与
Ubuntu24原门禁不变，无通用root/path注入、无新hook/runner/manager。开发命令只现成Go
1.27.2，`GOPROXY=off GOSUMDB=off`、unset DSNs，`go test -race -count=1 -json`针对
edgeservice本次维护/准备/原受影响journal+switch fence、cmd/starteredge选项和tunnel原
native journal纯consumer；gofmt/diffcheck。实际分母与日志SHA放现receipt；首个新增测试
自身误以terminal phase初始化journal被CAS拒（测试构造错误，非产品红）已改为真实顺序
写各phase，不冒原故障复现。所有owned TempDir原finally精确结束，0fixedroot/pgrep/
服务/ELF构造/managedbuild/PG/Docker/browser/preview/native/full/CI/push；全部人验保留。

本轮源码自查另收口terminal discarded的PID语义：维护期间严格捕获的currentPID；终态后
可按原fresh目录授权显式restart同current，不将墓碑变永久旧PID锁。新增共享生产predicate
纯值正负例，未执行进程查询或重启。native私有journal consumer对新可选字段严格schema，
Stage完整元数据仍对CandidateSHA/运行Go版本，NextCleanup/非terminal不获得fixture清理权。

### C3-RN — 现有原生upgrade proof追加维护闭环

固定431源码review：Standards0/smell0（实际新4顶层0子项）；Spec0新增、原550输入P2
源码关闭（实际新3顶层0子项），均Go1.27.2/offline/unset两DSN/race/count1/noncache，
fixed431前后clean；仅ownedIO/值/命令对象，非pgrep/root/native。原blocked/proposal与
previousSHA保留现receipt，root已无force移除专用review树。

scope仅现有`--upgrade`case/有限report消费者与精确cleanup接线；不改production executor、
新runner/manager/第三Build或协议。原A/B同完整reviewed Source/toolchain、独立真实Build，
原7stage、旧case+新case分母、90s执行/20s清理/5s restore、Go150s/job15min及2slots不变。
权限/API/DB schema/grants0；root只后继专用Ubuntu24 runner，本开发0系统动作。

RN01 原A→B→A2 rollback/新PIDnonce/重新准入/真实访问原断言全部保留。
RN02 同A2仍运行且原WSS/准入不变，显式discard-previous B；真实deployment V4→V5、
previous清空、B明确absence、最多2槽；安全集/credential保持，不重装/轮换。
RN03 同完整B bundle新operation/新slot C再次stage，仍currentA2/V5；原B墓碑不混作current。
真实访问/同PIDnonce/原批准不变；显式cancel-stage只清C，明确absence且current继续访问。
RN04 普通report新增有限maintenance observations：只在实际完成对应物理检查与访问后追加，
无预写passed/stage/count。strict oracle在原7stage/4PIDnonce/原counts与全部cleanup/platform
合同之外严格AND新增4观察；缺失/错版本/身份/重复slot/旧B当current/假absence均拒。
RN05 固定pgrep正常成功通过实际discard命令路径取证；额外进程拒绝本次不造通过（只有431
纯值回归/源码边界），明确not-exercised。不额外启动低UID进程/kill。stage-resume缺字节/
.next中断、坏候选/crash矩阵与终态stop-start未纳本批，不加production fault hook或扩大root
写，不拿正常proof替代这些未验项。最终CI若超时/准备失败/cleanup未知照实failed、不重试。
RN06 原finally精确处理维护中断：known discard-detached/cleaning仅原显式recover；未知/
partial/foreign仍保留拒删。stage/cancel已有精确proof不松，最终namespace/platformrestore
仍严格AND，runner销毁不算cleanup。所有原人验/P1/父dirty/evidence保护。

本开发仅Node24原native安全消费者定向、Go1.27.2 offline/noDSN/race/count1新有限projection/
命令值/closed cleanup消费者（不调用live nativecase），gofmt/diffcheck。固定source后父仅审
新proof增量，再另安排唯一native CI；本阶段不push/CI/build/下载/PG/Docker/browser/full。

开发反馈：新maintenance消费者先在旧strict schema实红（1项），随后两原native Node文件
12/12绿、0skip/cancel；Go现成1.27.2 offline/noDSN/race/count1亲跑新3顶层+原journal
terminal/closed cleanup2顶层共5/5、0子项/noncache。只是JSON/值/固定命令对象与编译，
没有实际Go-native执行或pgrep。未重跑431的33+53；原case/event计数器、producer、workflow、
timeout与platform oracle零改。固定源码交独立review，真正维护链结果待后继专用runner。

### P3-D — 原manager有限tunnel preview生命周期

本切片AC63–68；权限/API/DB schema/grants0。只现Environment/Dataset/Process/
TunnelResources/TunnelMaterials/preview-tunnel及原integration消费者；普通profile行为不变，
只tunnel(local)与既有tunnel-oidc。不做P4/P5 profile/新manager/公网自动配置/重seed。

D01 up不更新已有Source/Build/fixture；status/routes只读检查身份，URL、processes-ready、
完整ready、显式smoke分别呈现。public无operator route固定not-configured，私有密码显式取。
D02 stop前核完整owner/容器fullID/immutable image/network/endpoints/mount/environment/PID，
保Dataset ID+PG systemIdentifier/OID/账号+runtime env/agent credential/CA/端口/URL。
D03 recover只既有容器start，绝不走startTunnel/seed/CREATE ROLE/install/生成CA。前置重核
PG文件/目录identity、初始schema/grants快照及真实ledger、私有静态materials来源；已启动
agent才恢复其原启动步骤，未注册agent不轮换/不假启动。浏览器仅按原有NSS/APT路径重启。
D04 refresh先完整load候选+协议/fixture输入/ledger/grants兼容，失败build在停旧前拒；schema
不兼容needs-offline-plan，复用原显式迁移治理，不自动migrate。所有动作保持原2slot/原预算。
D05 兼容refresh更换execution组件而保PG/IdP/网络与所有安全材料；失败原实现能精确回旧，
未知mixed/root/对象缺失blocked，不由descriptor反推信任或重置身份；连续第二次可做。
D06 exactdestroy同时覆盖pending新旧execution refs，foreign/unknown不删；原日志私有。
完整风险切片含CLI/manager/strict私有material消费者、负例、原integration可执行接线，一次
源码审后再一次new-owned真实主链；本开发0build/PG/Docker/browser/CI/人验/宿主root。

**需root早核的真实挂载/发布接缝（同期继续独立status/recover实现）：**

- 旧路径：每component `/fixture` 只读绑定
  `<instance>/private/tunnel-components/<component>`；各`/release/<binary>`逐文件只读绑定
  原`<BuildA>/release/<name>`，PG `/var/lib/postgresql/data` 与agent `/agent-state`分别绑定
  `<instance>/private/tunnel-data/pg-X`、`.../agent-X`。现有stop保容器，但/tmp为tmpfs会消失；
  recover必须原固定touch启动步骤/原有CA/NSS，不能重新调用seed或以空dataDir建PG。
- 新路径不增可变release目录、不覆盖原artifact：保PG/IdP/front/browser/echo等fixture锚点
  BuildA及容器不变，仅starter-control/a/b与agent-a/b五个execution容器按原固定component
  recipes重建，`/release/...`改绑完整已校验BuildB；`/fixture`、可写agent-state与全部env值
  原样沿用。固定recipes仍在原模块代码，不新增可接受任意command/root/path的配置。
- 私有lifecycle seal在原`private/tunnel/lifecycle.json`：静态material receipt原SHA/owner/
  mode/nofollow/封闭目录+preflight mount/env，mutable目录dev/ino/UID/GID/mode与合法已存在
  agent credential rawSHA、PG身份/ledger、原启动状态；descriptor只有限状态/摘要，不存
  新secret。stop前只能核原来源，不能把未知现状hash后当可信。recover重建maps也只从
  这个已核原receipt和private config取环境，不放宽生产source/owner/信任。
- 切换：先候选/全部五components固定计划通过→durable refresh intent(old/new SourceBuild
  与refs)→停五旧execution→逐个完整label/fullID精确退役并记日志→按固定recipes用原
  material/env挂B创建，所有ref在mutation前durable→实际source/static probe成功后发布
  current BuildB；若失败，只在所有新对象exact退役后重建旧五组件A。混合/未知则保存
  recovery-required，明确不自动猜。停旧之前artifact/ledger不合绝不动旧；无自动SQL。
- fixture Anchor A仍有不可变二进制bind，必须加进原retention live refs，不能被新
  previousBuild覆盖后GC。每component记录实际artifact引用并完整load；不会把所有容器
  冒同Build。Agent升级后nonce/admission可能重新待验证，不能把processes-ready称业务ready；
  explicit smoke/有权verify单列，不自动轮换有效credential或补权限。

P3剩余事实（非本切片新功能）：
| AC | 当前事实/待证明 |
| --- | --- |
| 36 | 两正式Build升级/显式rollback/退役再stage-cancel真过；坏候选/中断真实proof未全 |
| 37/39 | 已有SQLite/WSS/worker/窄PG来源各自保留；PG+restore/finalHEAD完整验收待最终源 |
| 40 | 1h/24h/7d历史与趋势文案已实现；实际连续3次失败/恢复仍待证明，非7日SLA观察 |
| 63–68 | 本P3-D manager闭环开发中，旧各human仍独立保留不接管；公网未配置单列 |

**Root固定04d905快照设计核验（非独立源码/runtime通过）已吸收：**
- D04前置实际逐一读control/a/b PG systemIdentifier+business/owner/app OID、<=256条
  checksum ledger、app最小table/column/advisory/schema/connect grants与非owner/DDL；固定
  原fixture/protocol/recipes及grant/迁移源一致才兼容，否则停旧前明确offline-plan或new-allocation。
  所有恢复/rollback再次核原三库，不用普通Dataset占位对象、不自动SQL。
- D02 seal在原up完成时钉operator config/material/runtime-source原receipt SHA；恢复maps仅
  原私有receiver值，不读Docker Env倒灌。静态闭包与PG/agent-state mutable目录分离，后者
  pin dev/ino/UID/GID/mode；credential须原格式/32byte canonical secret/AgentID/gen且真实
  control+site当前接受才记录，保文件身份，无register/rotate。只恢复已证start marker。
- D05全过程refreshing/current未发布，component独立实际Build（fixture永远A）；三starter
  instance/Source/Build/asset identity及原canonical TLS HTML/JS完整hash全过才current提交。
  smoke是独立显式本地登录/context并logout，不冒准入或业务健康；OIDC不回退本地认证。
  中途失败先原错误私有记录→精确退新→重核旧ledger/原plan→重建旧5；rollback不明保
  recovery-required、原首错和rollback失败分别保留，不返回假全ready。
- D06沿原create-intent先存unique operation/name/component/labels/recipe/Source计划，fullID
  返回即bind/save；pending/active/retired角色有journal/phase，非由Docker list接管。原GC refs
  加fixture锚点、各component及current/previous/pending/rollback journal，含stop状态。
- 原64 processProof cap不变：同component/current fullID/phase只留最新物理proof，旧事实
  原runtime私有日志留存；preflight同样单component active值+历史文件，retired log不无限
  append active descriptor。正常第二次stop/recover/refresh纳本次生产接缝回归与真实入口。

实际入口/消费者：`preview-tunnel up|status|routes|stop|recover|refresh|smoke|destroy`，非up
均精确instance/allocation；pending刷新恢复另带operation。通用start/reset/migrate对tunnel
明确拒绝，不能拿普通Dataset路径重seed/自动DDL。status/routes实际核retained事实，异常
为blocked/unknown；URL配置、processes、static、explicit smoke四项分开，public始终
not-configured，无DNS/Host/信任改动。原普通profile分支行为保留。

原`preview.integration.mjs --tunnel --artifact A/manifest.json --candidate-artifact B/manifest.json`
增加有限可执行支路：两份完整load的真实输入、全新test allocation/owned source+browser依赖，
原TunnelBrowser login/seedEdges一次→保留project/账号/credential/CA/端口→stop/recover两次→
兼容refresh B再refresh A（fixture锚点A始终不变）→分别显式有权verify与真实target访问→
坏artifact停旧前拒→原exactdestroy/browserSource/worktree finally。此代码尚未实际执行；
它不改core11/OIDC9/nativecase或选择器、超时、预算、原suite分母，也不拿stub算真实生命周期。

开发验证只Node24 `--test scripts/tunnel-lifecycle.test.mjs`及受影响原mount/profile/identity/
preview tests、`node --check`全部本批mjs、`git diff --check`。新12顶层/0子项含原receiver
复建/硬链symlink权限篡改拒、三PG读序与独立失配、兼容拒绝停旧前、80次有限identity库存、
锚点retention、CLI分派、两次refresh+重复stop/recover真实producer（资源方法stub）、部分
create清退+原error、rollback失败/精确operation恢复、stop publication的HostConfig/live区别。
最初PG stub把grants SQL中的table名误当ledger查询导致1红，为测试stub分支错误，修为精确
SELECT前缀后绿；不伪称产品故障。现101/101受影响组合已过（新11时口径），新增stop
binding后新文件12/12另列，不累加冒113个独立项。原组合含owned临时文件/子进程检查，
非Docker/PG/browser/native/ELF/managedbuild/CI；所有临时对象t.after结束。最终新增量固定
后交两轴，仅审f2c..本checkpoint；实际new-owned生命周期与全P3最终localPG/fullCI仍未跑。

收口自查新增一项必要来源约束：原`TunnelResources.exec`固定register成功及start marker调用点
只记录已真实control/site接受的当前credential来源；读取/记录不明只令command私有记录为
unconfirmed，不改原命令exit/原负例执行。首次stop绝不把手工放入的有效credential、任意
现状marker当新信任；缺原register/start来源、文件更换或当前generation已撤销均在停旧前拒。
新第13项owned文件+原producer回归实际覆盖，所用control应答是域方法stub，未冒WSS证明。

lint边界准确披露：现成ESLint8第一次未设置flat开关，配置被当旧YAML解析，属命令准备错误，
0产品测试；设`ESLINT_USE_FLAT_CONFIG=true`后新增/相关7文件0error。其余5个既有修改文件
逐一以`git show HEAD:<file>`同配置stdin作baseline比对：原24项/当前24项（旧unused解构/导入、
empty及extra-semi），新增0；没有为此改全局规则/清理无关旧代码，不冒这5文件lint全绿。
12个本批mjs语法检查通过。最终新增量归新source，不把前次native两Build/partial成功搬来验收。

### P3-D 微修 — 实际 verify DTO 与 historical old Bundle pin

原8ef两轴源码结果：Standards1P2、Spec1P2，去重仅一项（integration verify空DTO）；双方
各Node24同13/13、0skip/cancel，仅owned/stub，不合并26项，不冒runtime通过。root另只读
要求原rollback exact-old合同补全manifest/file inventory+artifactSHA pin；该项是root明确
落实已有设计，不伪记两位共同finding或已发生root事故。原8ef blocked与previousSHA留receipt。

本修复权限/API/DB schema/grants/预算0变更：原refresh integration status循环保最后一次
实际online=true数据，VerifyInput只取其中agentVersion>=1/approvalVersion>=0安全整数，
不从旧site对象/默认值推算，缺失/非法不发写。每Agent verify仍单次POST，有效旧版本交后端
409、无权403原样拒绝，不补版本/重读/自动重放；原GET轮数/100ms与业务断言不变。仅把原
调用段抽同模块小函数供真实producer安全回归，主integration使用同一个函数，不新wrapper。

rollback重载仍原loadArtifact，额外逐项比较原j.oldBuild的artifactSHA256/完整manifest与
原buildId/SourceHash/revision；在构造资源/读取DB/retire/create前拒自洽新manifest漂移。
不放松loader、不新增trust source、不重写旧pin；正常rollback和原primary Error语义保留。

新增2顶层/10子项，连受影响原partial-create/rollback-failure2顶层，定向共4顶层/10子项
（TAP14，非完整文件全部项）：实际humanRequest→page.evaluate接缝取在线17/4和合法17/0，
拒missing/0，保并发stale409/403单写与request原Error；owned文件实际Load接受自洽改server/
其它文件/新增inventory后，原rollback函数在任何资源域方法/manager save前拒绝。原13
检查内容未删改；其余未选不计执行，不再机械跑旧组合101。先原空DTO实红与合法真实journal
old-pin反例红，后同接缝绿；第一轮只改出helper尚未替换成功的空DTO红也保留，不伪称额外
runtime首错。所有fixture只是JSON/ownedIO/域方法stub，不执行待检binary，不构造ELF。

本批仅受影响Node小集、3mjs syntax/flat ESLint与diff；0managedbuild/PG/Docker/browser/
资源/budget/native/full/CI/push，原human/P1/父dirty不动。固定8ef..修复交findingowner+
Standards微核后，才唯一new-owned真实生命周期，不再早审不变设计或扩新功能。

### P3-D PG applied-lineage consumer 修复

原唯一e12运行初次up在liveTunnelDatabases报invalid retained ledger；14实际容器启动/
browser PID ready已取，browser driver/login/seed/维护动作0，原finally与窄标签复核无剩余
容器/network，不能归环境原因或算业务browser失败。两真实同源e12制品A8634d3d7/Bf179e53e
与Source40ca50de保持immutable，本轮终态SHA627e66a0...及原Error/cleanup各自归属保留。

scope仅同一Node consumer的PG canonical expected lineage与解析closed checks、现有测试。
权限/API/schema/grants/超时/预算0变更；不自动SQL/seed/migrate，原三actualDB systemID/OID/
最小grants保留。PGLEDGER01 从完整已Load manifest确认唯一v2 postgres baseline+全部flat
SQL（除0004）；sqlite/legacy仅发行库存，禁止applied；无21/23数目硬编码阻追加迁移。
PGLEDGER02 checksum逐项、seenSet拒duplicate、最终seen==expected；未知/非canonical路径/
错误dialect/legacy/缺失/坏checksum/不匹配拒。PGLEDGER03 三DB均消费新谱系、任一DB坏拒；
保持256行有限预算。测试接缝已由本条用户明确确认：原liveTunnelDatabases完整读/解析路径。

先保留A/B完整manifest/source与其真实迁移文件，按Go walkCurrent已核选择独立构造合法PG
ledger，只是metadata+SQL应答stub，非恢复已丢原SQLrows/非PG实测。提交测试从checkout
真实migrate文件及原发行rglob元数据算法构造，无/tmp专属路径、不以新parser造自身expected。
仅新+受影响Node小集、syntax/lint/diff；0Go/ELF/预算/build/PG/Docker/browser/CI/新资源。
原e12 actual红不重写、不启动第二fixture。固定小patch后仅此缺口源码微核。

本轮便宜反馈：保留的两份真实e12 A/B分别经原loadArtifact加载，按各自保留Source迁移
文件独立构造Go walkCurrent的PG合法谱系，原consumer均invalid retained ledger实红；修后
同两个输入、同读取/解析函数control/a/b均绿。提交的checkout可移植正例也先红后绿，原
发行递归SQL库存算法与Go filesystem筛选独立于新consumer，不伪称旧runtime rows已恢复。
新consumer对完整manifest先确认合法checksum/finite路径、唯一postgres baseline，再逐库
按原SQL读取有限257行；只去psql单个末尾换行而不trim任意空白，seenSet全version去重、
逐项checksum和最终size/membership闭包。原256行上限保留；无总数21/23硬编码。

新4顶层33子项+受影响原三库/重复生命周期2顶层，定向6顶层33子项TAP39绿，0skip/cancel；
其它原项未选不计。负例覆盖三个库任意一个sqlite/legacy/unknown/nested/duplicate/missing/
badSHA/mismatch、点段/空白，及发行库存坏路径/坏类型/缺baseline；canonical追加项正例
确认不会因原库存总数拒绝。旧人工最小stub补postgres baseline，不删除任何原断言。
这仍只是Node consumer/metadata/SQL应答stub，不冒PG/容器/真实维护链通过。

**只读reuse评估：现有原入口支持，不改guard。** `verifyTunnelLifecycle` load A/B并比较两
输入recipes；`checkoutSource(repository,...,build.source.commit,build.source)`从当前Git对象库
取显式e12，精确bytes/mode检查；`prepareRun`核该新checkout clean/e12/fingerprint40ca，
`startTunnel→verifyTunnelSource→verifyFrozen`继续原全闭包；browserSource也从这个e12
checkout snapshot/install，不从新manager工作树伪造runtimeSource。`assertTunnelCandidate`
对A/B原source inventory和原manifest比较，未要求caller manager脚本HEAD等于runtime
commit；不存在需放宽的阻断。本修只改外部Node ledger consumer/测试/任务记录，Go/web/
fixture安全输入未变；当前未改原integration/任何guard、未改两份manifest。
后继若root安排reuse诊断：固定新manager HEAD/SourceHash/脚本SHA单独记intent/receipt，
运行输入仍明确e12/40ca及原A/B真实Build，不标新HEAD release或最终验收。只允许原一次
new-owned integration，原所有load/source/recipe/owner/TLS/预算/cleanup仍执行；本轮评估
0真实资源/重建/重跑，当前先交仅e12..本修复增量源码核验。

### P3-D management-side fixed Source metadata probe

原lowports唯一a80+e12运行：三库真实ledger/grants返回并生成seal，原commands输出hash与
独立canonical期望匹配；14容器/browser PID ready实际成立，但新增wget exec在OCI启动阶段
127，driver/login/维护0。原120次是已有readiness内部循环，不是人工重跑；私有stdout截断
只证OCI exec无法启动命令，不推HTTP/auth/完整ENOENT。本红与旧ledger/highport红独立留存。

按root明确选定范围，仅现lifecycle/resources及原Node tests：SP01 管理侧内置node:http读取
三个已核owned starter-control/a/b端点/固定8080/__starter/preview，源自可信receiver/config
和实际同fullID预期network/IP；无任意URL/Host配置/认证头/body/query/redirect/proxy/fallback。
SP02 请求前后完整owner/fullID/immutable image/实际PID+StartedAt/endpoints fence；读中
替换拒，response200+JSON type+强限额8KiB与instance/revision/source/build/assets逐项精确。
SP03 3s子请求/原readiness上界不增，永久错identity/source/JSON/status/大小/endpoint立即拒，
只有有限启动暂不可达沿原readiness/cancel语义；原Error/cause私有保留，不造观测/结果平台。
SP04 原canonical TLS/browser身份与HTML/JS核验保留；本请求明确来自同Docker主机manager，
不声称仍在execution容器内，不改变host network mode/主机发布/bridge连接，也非业务代理/
WSS/TLS证明。不安装wget、不改镜像/Go fixture/原两Build，不增sidecar/host生产监听。

权限/API/schema/预算/CI0变更。确认测试接缝仅原resource方法/原lifecycle producer+owned
loopback HTTP：先旧wget依赖红后新producer实际HTTP metadata绿，wrong组件/IP/owner/
Source/instance/JSON/oversize/timeout/redirect/proxy/读中身份变化拒，永久错无120次吞错；
测试临时owned listener精确finallyclose，不开放生产URL或可变root hook。0预算/真实fixture/
PG/Docker/browser/build/native/CI/新制品；所有human/P1/父dirty与空lowportsstate和历史红保护。

本增量开发结果：原producer在受控外部命令exit127边界先红；新
`node --test scripts/tunnel-source-probe.test.mjs` 9顶层+33子项=42/42绿，
`node --test --test-name-pattern='real lifecycle producer|partial candidate creation|failed rollback remains|first stop never' scripts/tunnel-lifecycle.test.mjs`
仅所选4/4绿，其它旧项未选不计。实际HTTP监听只用本次owned loopback ephemeral port；
宿主8080已有监听，不碰其服务，测试仅在http.request边界把已断言固定8080请求映射到
owned端口，Docker/proc inspection为既有方法stub，不冒Linux固定IP/Docker真实主链证明。
3s真实HTTP超时、proxy/global-agent拒用、取消/原Error及sealed Error、流中断、完整身份
变化和永久错误单次请求均覆盖。所有owned listener/临时目录由原test finally精确关闭清理。
5文件node --check与diff通过；ESLint新代码/两个测试及lifecycle无新增问题，environment
旧2项与resources旧1项（no-empty/no-extra-semi）在git show a80原字节同样存在，保持原样，
不称全lint绿。完整localPG/fullCI/真实生命周期仍未执行；最终安全验收矩阵不豁免。

### P3-D Source probe fixed Host and inspection deadline repair

原fe固定源码review：Standards0/smell0，Spec2 P2 blocked，不记整体通过；双方各亲跑
同9顶层33子项42/42（重叠不加84），owned HTTP真响应，Docker/proc stub；未覆盖实际
console Host路由/挂起inspection。原a699 runtime失败和fe来源/receipt SHA均保留。
SP05 仅从原receiver STARTER_PUBLIC_URL、该component原origin及固定有限域名一致值派生
唯一Host authority；只加headers.Host，IP仍是原物理owned endpoint:8080。Host/origin
与原配置纳入前后pin，迟到变化拒；不改生产TunnelHosts/TLS/browser/业务授权。
SP06 原60s/HTTP3s/120不增；同local截止与global任务取消同时传入本probe的只读network/
container/proc/endpoints检查；等待原owned子进程取消后close，禁止Promise.race遗留后台。
复用core既有取消/withCleanup生命周期，必要局部signal组合与spawn退出等待，不建新框架。
原primary Error/次生identity失败/semantic立即拒/有限startup暂不可达分类保持。

测试仍原resource producer+owned HTTP/Node child seam：先Host421红与前后fence挂起取消红，
再合法各component Host、错Host/origin/迟到配置、前后inspection局部取消及global取消、
cleanup忽略已取消global但保local和原Error回归。只新/受影响小集+syntax/lint/diff；
权限/schema/API/DDL/grants/预算0变化，0预算/fixture/PG/Docker/browser/build/native/CI，
不动原两immutable e12 A/B/空lowportsstate/全部human/P1/父dirty。不称源码修补已证Docker。

本批定向红绿：旧fe请求被owned HTTP Host路由421实际拒，前/后inspection子进程在
缺signal时均自然退出而非取消，所选4项预期exit1。修后原Source probe文件13顶层+
41子项=54/54；新/原owned runner取消仅所选2/2；受影响lifecycle仅所选4/4。HTTP
服务实际拒IP/foreign Host；分别观察control/edge-a/edge-b固定authority。局部总截止
传到前后原inspection，真实owned Node child完成SIGTERM处理/close后才拒；global
取消在local仍未取消时有效，withCleanup忽略global但不忽略显式local；原23exit/cause
和HTTP primary/次生failure保持。Docker/proc仍stub，非真实Docker生命周期通过。
core原run的native spawn signal会在close前发AbortError，且local原覆盖global，因此
本点必要小修只组合既有信号、沿既有exact-owned进程组取消并等close，不加新框架/队列。
7文件syntax/diff通过；ESLint原core3/containers1/resources1在git show fe原字节复现，
新增0，不称全lint绿。真实fixture/预算/PG/下载/构建/CI/各human等均0新增动作。

### P3-D authorized retained business snapshot consumer

原fcb+e12唯一实链：三PG guard/三组件Source/canonical TLS/static均实际通过，login与
seedEdges返回后，integration额外POST control projects得到403，未进stop/recover/refresh；
14+5容器/7network、browser scratch/source exactcleanup成功，历史summary 0fefe194...保留。
root按同字节identity.go control分支与projects/service.go核定，这是consumer选错授权
对象，不是生产授权bug；不称已恢复丢失DB role rows。AC65并不要求control项目模块。
DB01 用初次seedEdges已经真实创建的2site/4application，经原Alice humanRequest按ID GET
保存有限业务快照；逐项核id/tenantId/ownerId/title/enabled及app.siteId/publicHost/targetURL，
不以count替代值、不补缺字段默认值；剔除online/admission/时间等应变字段。
DB02 每次stop/recover后用新context原Alice显式登录、只读核对；每次B→A refresh后同样
核对。seedEdges只初次1次，额外只有GET/必要登录，不reseed/rotate/自动verify；原独立
刷新后verify/真实访问仍保留。原三DB/account/credential/CA/端口continuity断言不减。
DB03 新驱动移除无权projects成功写/读路径，以更强的真实authorized site/app内容断言替代，
不赋projects.*或切governor，不改生产/fixture权限。原403仍保旧历史而非改判passed。
权限/schema/API/DDL/grants/预算0变化；只现integration小函数/原request seam + Node小集。
原DTO取自tunnel.models Record/Site/Application、http.go GET资源/:id、service.GetSite/
GetApplication的read/owner范围；本轮0真实browser/PG/Docker/fixture/build/download/CI。
先原projects成功断言在无projects权fixture stub下红，再GET快照绿；改id/owner/target/
name/缺项/403/404均拒，无写/补权/重放；所有human/P1/父dirty和e12两制品不动。

开发实际：旧consumer同接缝POST遇403→200断言预期红；新readTunnelBusiness实际被
integration调用，原humanRequest/page.evaluate接缝新4顶层22子项=26/26，受影响原
verify版本/单mutation1顶层7子项=8/8，合计5顶层29子项34/34，非真实HTTP/browser。
2JS lint/syntax/diff通过。已只读核identity/models/http/service与e12运行输入字节相同，
且原保留seedEdges创建DTO的全部所选字段存在/类型匹配；这不是新增GET或丢失DB角色查询。
初次private business-snapshot.json保存有限值；每次恢复额外原Alice登录与6个GET、
每次刷新原Alice登录后6个GET；预期happy链seedEdges1、readonly额外登录2，刷新verify
原动作不改。本轮0新资源/构建/下载/预算/PG/Docker/browser/native/CI，真实新consumer
链仍待fixed源码review后另行安排；不把已知输入修复当stop/recover/refresh已通过。

按root最新收敛方式，本批普通consumer不再逐commit重做两轴仪式；root直接核受影响diff，
最终candidate独立review/localPG/fullCI不减。已把剩余stop/recover→两refresh→按ID业务
GET→显式status版本verify→transport访问→badartifact→finally的API/DTO/权限/材料/state
消费者沿源码连贯核查；没有新增权限、seed、写重放或材料恢复入口。
同批确定一处状态投影遗漏：recover全部原identity/Source/static guards过后仅置state ready，
local readiness仍残留stop的not-ready。原lifecycle producer新断言实红后，仅在原成功提交点
同步local=ready（1行，无guard/信任/清理/取消行为改变）；原选中正常循环1项绿。
此为有限剩余主旅程一致性修复，非扩功能或恢复矩阵；不为它新增环境/build/专项review。

### P3-D retained CDP readiness authority consumer

原c080+e12实链D01/初始六GET确过，stop实际过，首次recover在browser内裸fetch
127.0.0.1:9223/json/version原120次全exit1；未记录HTTP status，不追称实际抓到421。
root已核同字节Go browserCDP只接受原material hosts[0]=127.0.0.1:slot+200，consumer
自动Host9223不匹配。CDP01 仅由原sealed browser-cdp材料、active registry slot+200、
原browserEndpoint三者一致的有限authority生成一条固定browser内Node HTTP GET命令。
仍127.0.0.1:9223/json/version，不提供caller URL/Host/headers/proxy输入，不改Go/TLS/
CA/原publisher/owner/source检查；原120/500ms readiness保留，单请求有限并保原任务取消。
CDP02 实际命令producer接owned ephemeral HTTP：旧Host被等价guard拒，新Host确实发送
并200；错material/slot/endpoint/原Error拒。生产不连宿主新增端口，不引工具/runner/observer。
本轮仅lifecycle producer/原Node tests/012，权限/schema/预算0；0fixture/预算/build/download/
PG/Docker/browser/native/CI，e12 A/B及human/P1/父dirty/历史红全保持。

本批实际：旧命令producer在owned HTTP等价Host guard返回421（单次旧fetch child内部
实际两次421，非真实c080 HTTP状态复原）；新固定Node http命令收到200且server记录的
Host正是原authority。新4顶层5子项9/9+受影响原lifecycle正常循环1/1=5顶层5子项10/10；
wrong wire Host仍421，material/registry slot/endpoint漂移在任何request/publication前拒，
原registry/publication Error对象不变。2JS lint/syntax/diff绿。测试只child transport重定向
到owned ephemeral endpoint，命令原地址仍browser内127.0.0.1:9223，未触宿主9223/19310。
原task取消仍经resources.exec/core owned child，原120/500ms readiness不改；HTTP只加
3s子请求与64KiB读取硬界、agent:false/proxyEnv:{}，不打印响应正文、不重试/redirect。
当前仅普通consumer修复，由root核受影响diff，不另派两轴/不新增验收框架或真实运行。

### P3 remaining-AC proof batch (after manager491 + runtimee12 diagnostic)

Scope: existing core UI case AC40 real three-unhealthy/one-healthy observations,
existing native --upgrade AC36 bad-bundle and controlled stopped-candidate rollback,
and original preview-manager CI tunnel lifecycle wiring. No production auth/API/schema,
permission matrix, time/resource budget, case title/count or selector changes. Fixture-only
health sequence GET/HEAD uses each echo instance's bounded first-three-503 then200;
four health-own keys are granted explicitly by the real governor audited role API,
never startup auto-grants. Manual checks only; no accelerated/background sampling.
Experience owner remains root. Old human previews/evidence are excluded from all actions.

| AC | Implemented / actual proof | Remaining final-head proof |
| --- | --- | --- |
|31|Independent status/unknown recovery; b86/9c root maintenance and original real WSS recovery tests|Final core11/OIDC9 and fresh-source manual recovery; no old proof relabel|
|32|Rename/routing binding service semantics; safety_revision TestGatewayRoutingBindingSurvivesRenameButNotTargetChange; original UI stale-version coverage|Final regression; no claim root separately renamed site/agent under live streams|
|33|Safety revisions withdraw old contexts; actual WSS late-response/nonce/profile/role ABA tests; health config retains business proof|Final core/health regressions and strict source binding|
|34|Service enrollment rotation/revocation tests and original native registration/config repair; target-only generation semantics|Final original native/core cases; no implicit rotation in this new proof|
|35|Existing config/CA/ACL validation + native original config-fix/restart and actual WSS ACL-restart-pending tests|Final original native case remains required, separate from new stopped-candidate proof|
|36|Two complete approved builds, seven native stages/four PID+nonce and repeat-use discard/stage/cancel passed f2c native partial49515762040; ownedIO journal/lock/unknown and WSS trust negatives|Add complete bad-bundle rejection with current unchanged and explicitly stopped B→fresh rollback A2. Not natural crash/all interruption recovery|
|37|Append-only migrations/restore consumers and narrow SQLite/PG foundation evidence|Final explicit ownedPG and real backup/restore/drill on final source|
|38|Real loopback WSS 204/503/401, TLS/redirect/ACL, auth/final fences; 9c actual health config/check|Final original actual WSS health suite; new four-check UI proof supplements it|
|39|Bounded samples/delegation/worker and SQLite/PG foundation narrow checks; 9c real history/root UI|Final ownedPG/grants/restore and sample bounds/owner/UTC checks; no seven-day observation claim|
|40|HealthPanel 1h/24h/7d/trend/storage-state UI; 9c actual healthy history|Same profile/routing/connection three actual503 then200 in original UI case; SFC result/trend state for unknown/deferred/storage-failure (not browser fault injection); final release required for new fixture path|
|63|Existing Environment finite tunnel profile, manager491/runtimee12 actual lifecycle|Final preview-manager same branch; no third manager/new profile|
|64|Manager491/runtimee12 actual process identity, three metadata Source probes, canonical TLS/static separate readiness|Final new-source two-build --tunnel run; public not-configured stays separate|
|65|Manager491/runtimee12 2recover/2refresh/30businessGET, data/credential/CA/URL preserved, no-stop bad-artifact negative|Final same-source two-build lifecycle via existing preview-manager; old negative's exact exception was not retained|
|66|Private strict TLS only; public route not-configured|Approved public domain/ingress absent; not claimed P3 public/P4 acceptance|
|67|Independent two-edge/account/permission/actual accesses in original core/OIDC; maintenance9c and manager491/e12 diagnostic|Final full suites plus new health history; shared/MFA restricted profiles outside this P3 slice|
|68|Humans retained under exact owner-stop; native/manager diagnostic cleanup/platform proofs|Final head full cleanup, no stop/reseed of existing humans|

Native inactive rollback is already supported: loadedCurrent accepts verified inactive
systemd facts; planBinaryChange→switchBinary keeps fresh catalog/slot/journal guards.
Existing service-stop provides explicit stopped candidate without changing production.
Source tests: actual echo httptest; actual HealthPanel SFC/driver consumers; native JSON
strict oracle tests and owned-value fixture helpers; syntax/lint/diff. No resource/build/CI
in development. Fixed batch gets root affected-diff review; only new privileged/trust
boundary requires targeted review. Later one diagnostic native+tunnel CI, then same final
HEAD complete local verify with explicit ownedPG plus applicable restore/fullCI/gate.
Stop on concrete failure; do not silently replay checks, weaken oracle or add a framework.
P3-D passed diagnostic remains manager491/runtimee12, not this source's release proof.

Concrete consumers: continueAgentSetup calls healthSequence after original access/install.
Original governor role-preview/PATCH adds only four own keys; Alice logs in explicitly.
Echo-a four manual HEAD checks pin profile/routing/status plus owned PID/start and original
bounded connection-event stream. Real history responses/IDs drive all three windows;
schedule remains not-configured. Storage-fault browser injection is not claimed: existing
actual Module/WSS + new SFC state cover historyStored=false. New driver filename alone
joins existing finite error attribution; no broader file/message/URL/operation exposure.
Native owned corrupt copy keeps original manifest: original Load and actual stage_bundle
refuse before current/journal/slot/PID/nonce/access/safety change. Valid B is explicitly
stopped, then existing fresh-catalog rollback produces new A2 PID/nonce/verify/access.
Original7stages/4connections/4maintenance observations remain strict AND; failureRecovery
adds finite AND, not a new case or deadline. No executor/trust/cleanup implementation change.
Preview-manager retains all original commands, then shared A + one normal managed B,
signed NSS/artifact validation/original --tunnel branch. No native cross-job artifact.
Final tunnel restore, postgres snapshot/mutant, delivery restore and fresh-postgres stay required.

Development only: actual echo httptest red200-vs405→green1top race/count1. Native missing
failureRecovery consumer red→mandatory AND green. Distinct Node21: native14 + health3 +
finite attribution1 + actualSFC1 + CI graph/image2 (no repeated counts). Native Go compile
only0tests, no systemd proof. JS syntax8/diff/affected lint passed; native producer retains
exact original no-unsafe-finally baseline135→142, not declared full lint green. YAML parsed
with installed eslint js-yaml (PyYAML unavailable, no install). Logs/checks in existing private
remaining-ac-proof directory. No PG/Docker/browser/fixture/managedrelease/native/CI/push/root calls.
httptest was in-memory; Node test temporary files cleaned; new native TempDirs not executed.
No historical red/unknown cause or earlier Source/Build proof moved to this source.

### Final onboarding screenshot preparation

The single aff/CI-B local diagnostic reproduced original1440 fullPage timeout10012ms;
same page/geometry bringToFront24ms then one diagnostic screenshot196ms succeeded.
DOM visibility/focus stayed true: this is empirical screenshot preparation, not a proven
background/font/product cause; elapsed-time recovery remains a competing explanation.
Only the original three-width driver loop changes: viewport → await bringToFront →
original overflow assertion → original single fullPage screenshot. No retry/catch,
popup close/reload/font/animation change;1440/390/320,10s/180s/retry0 and all case counts stay.
The original diagnostic error/counts remain retained. This reversible driver adjustment
uses syntax/flat lint/diff only, no mirror unit test or new resource/build/CI in development.
Final same-HEAD full CI/local ownedPG/restore and independent final diff review remain due.
