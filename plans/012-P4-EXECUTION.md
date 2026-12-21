# 当前修订（2026-12-21）

实施与体验负责人为当前 root，独立 Standards/Spec 双轴 review。隔离分支
`feat/tunnel-shared-entry-revision` 从 `origin/main` `62c2b536` 创建；正常合入旧
PR61 `b6f16d57`，不改写旧提交。下文旧执行结果仅为各自旧 source 的历史证据。

## 本次范围与排除

修复同一 canonical 来源不同浏览器共享页持有关系；每 ctx 独立 HttpOnly page-proof
加既有 group cookie，chooser/resolve/fence/dial/响应全部核验 active page。主体只来自
原服务端 canonical reference + live auth，不从 cookie/ctx 派生。保留原 entry bearer
语义，不声称隔离同 origin 恶意脚本。只做受审合作 Go 示例，不重试 restricted IdP
前通道、不改当前公网 Demo、旧数据、DNS、connector。现有预算/授权/TLS 不放宽。

当前已建立独立开发PG：task `starter-p4-dev-20261221`、loopback41000，凭据只在私有0600文件；与当前9容器Demo完全分离。开发入口编译/迁移/原shared、SQLite及真实PG shared/logoutpending/grants race已通过，最终门禁尚未启动。

## 编号验收

1. 同一来源的两个浏览器各持不同合法 ticket 只能打开自己的新 context/jar；错、缺、
   重复 proof/跨 ctx/deployment/source 均在 broker dial 前拒绝。
2. 同浏览器甲乙并行首次进入、复制逻辑深链、刷新/后退/根选择继续正常；目标 jar 私有，
   不把 gateway/page cookie 转发目标；撤权/版本/源退出原合同保留。
3. 用户明确选择：点击“取消登录”后新请求与迟到 callback 立即禁用；直接关闭 tab 按
   原短期限失效，不新增 heartbeat。已有流仍按原 ≤10 秒 lease，已提交业务写不回滚。
4. 同源固定空体 POST 只缩减本页 authority，无 IdP/Agent/target 依赖；先在页锁内标
   cancelling/清 jar，再使用原有有界准入做精确 gateway session 删除+能力取消审计同事务。
   满载/DB 失败返回 unconfirmed，保留同证明显式重试及原 TTL/额度；成功才确认并清 cookie。
   成功移除后再次取消为 gone，无重复审计，不宣称 unknown page 已完成持久清理。
5. 不改变主线历史迁移0001–0023，旧从未合主线的P4迁移改为追加0024；同步所有 schema/
   grants/reset/restore/artifact 消费者；wire2 与 credential hash domain1 保持。
6. 候选冻结后 exact HEAD full local +新 owned PG/适用专项/完整 CI/gate/独立 review；
   source/build/预算/体验证据分列，旧失败与未覆盖项不冒通过。

## 权限矩阵与 schema

原 operator/维护者/来源用户/目标用户权限矩阵见下文，普通访问不变。新增取消只允许
持有服务器绑定 group+page proof 的同源浏览器撤销其精确页能力；不冒充重新认证主体，
不增加业务访问或一般匿名代理。runtime沿原最小权限写session/audit，无新增DB角色。
0024追加已有entry/application/ticket的共享字段与索引，无新session表；内存proof不恢复。

## 验证命令与资源

开发先跑 `(cd server && go test -race -count=1 ./internal/starter/tunnel ./internal/starter/runtime ./internal/starter/migrate)`、
`(cd examples/tunnel-issues && go test -race -count=1 ./...)` 与受影响 Node consumer 回归。
完整交付用 `bash scripts/verify.sh` + disposable `STARTER_TEST_POSTGRES_DSN`；原
`tunnel`/`tunnel-shared`/`tunnel-oidc` 发布制品套件、grants/restore/native及完整CI。
具体候选/新资源绑定在启动前登记。不得复用当前 Demo 数据或改其9个容器/connector。

## 本轮开发反馈与候选验证计划

- 正常merge整合提交d4c22e56，四个真实冲突按意图保留；compile/migrate/e2e配置/
  shared/AC60定向通过，历史0001–0023逐字节未改，P4仅新增0024。
- 跨浏览器回归在原d4实现实证红：相同canonical来源、不同合法ticket能枚举原页；
  每ctx proof修正后同浏览器复制/并行first-entry可用，错缺重复proof在真实HTTP
  gateway调用canonical verifier前拒绝，目标cookie不出私有jar。
- SQLite shared/race、真实新owned PG shared/logoutpending/grants/migrate与新取消
  边界均通过；取消审计失败删除回滚，页保持禁用，满载先禁用不增额度。
- 独立Standards风险切片无阻断；Spec发现503重试HTML的no-referrer会破坏严格
  原生POST Origin，固定结果HTML改same-origin，其余Origin规则不变。
- 实际runtime/两个示例进程/真实WSS/Chromium旅程14.48秒通过：独立浏览器隔离、
  一次test-owned取消审计失败503→原生按钮显式重试200、取消后迟到callback401、
  B继续、原CRUD/复制/历史/WS/SSE/文件和320/390/1440；root已查看窄屏及取消页。
  两次此前失败原日志保留：第一回新增“取消登录”使旧name登录模糊selector冲突，
  第二回增加有限状态记录定位后改exact selector，无产品写入自动重放。
- 发布拓扑容量probe原只携带group cookie，已同步精确的本页proof；slow-reader
  producer封闭接受独立模式一枚cookie、共享模式指定两枚，拒其他/重放重复字段。
- 受影响Node185项+75项、示例race、web build/lint、license6项通过；最终full尚未
  启动，旧证据不作新HEAD交付证明。候选冻结后新短root `/tmp/p4f-20261221`、
  独占fresh PG loopback41000、slots41001/41003（backend41101/41103、CDP41201/41203），
  创建前再次核空闲；disk模式、CI=true，完整verify+snapshot/PG/grants/restore/发布
  tunnel/shared/OIDC/native/CI/gate，顺序执行浏览器与Docker网络生命周期。
  所有新临时资源精确清理；当前Demo9容器/connector/旧数据不动。最终结果记同PR。

## 正式门禁反馈后的集中修复范围

3f83dfbe 的本地 full 在 backend 失败：四个PG辅助连接消费者要求URL DSN，任务误用
驱动支持的keyword DSN，已只修私有环境并在原四case真实PG/race通过；不修改产品或
消费者接受面。原CI50734951363的postgres在既有ReadCatalog取消case失败，保留日志。
目标仅修正该只读调用在“HTTP已返回、后续校验前取消”竞争中丢失context cause的问题。
不改TLS/CA/SNI、凭据、SSRF、代理、两秒预算、重试次数、目录/升级准入或schema。

开发单次原cancel case100次未复现，不能据后续绿称历史flake；私有test-owned overlay
在真实TLS ReadCatalog的Do返回后、协议校验前保持barrier，取消后释放，确定性红：
responseReturned=true/doError=false/parentCancelled=true/readSentinel=true/cancel=false/
fixedMessage=true。只证明当前可重复缺口，与CI有限字段相符，不反推旧历史唯一根因。
修复前新增同HTTP消费边界回归：只提取私有HTTP完成/解析函数用于真实TLS客户端测试，
不暴露自定义transport配置；统一在调用返回前保留原cause并合并已观察到的context cause，
错误公开文本保持固定、取消后不返回可用Observation。先红后绿并回归原四类错误路径，
随后集中新exact HEAD full/PG/发布拓扑/CI；不重跑原CI或自动重放产品写入。

---

# 012 P4 共享业务入口

实施与体验负责人 Astra 6.3 high，独立审阅 root。分支 feat/tunnel-shared-gateway，
origin/main c2f1f02b 与 Draft PR60 72ec8821 显式合入后的 integrationBase
为 baccbc7a3268fdb260bd22bc6e9783240e00eca5，仅审阅其后增量。

## 范围与旅程

按 [AC41–50 原表](012-ACCEPTANCE.md) 交付受审 Go 事项应用。来源用户从控制台
打开甲乙两个部署，在同一浏览器各自登录目标，交错操作同号事项，复制深链、刷新、
返回后仍看见正确标题和数据。单页退出、过期或撤权后回控制台明确重开，另一页继续写。
未知写入先查结果，禁止自动重放。检查键盘及 320、390、1440。体验走查和技术结果分列。
排除任意网站脚本隔离、通用重写、自建来源认证、生产部署、合并、HA。P5–6 才验真实
KC、SSO、受限 HTTP 与 OTP，P7 综合收口。

- AC41 双进程、独立数据、双站点 WSS 和单 HTTPS origin。
- AC42 同号 CRUD、历史、复制与无上下文根选择。
- AC43 来源与目标 cookie、CSRF 隔离。
- AC44 session、用户、入口、部署、修订、过期与撤权错配，实测业务拨号。
- AC45 本包仅本地交互绑定与重放，KC 部分保留。
- AC46 单页与来源撤销范围、旧流十秒、恢复后重建。
- AC47 显式 URL、表单、导航、静态与私有文件、relay/callback 调用。
- AC48 WS、SSE、流式上传下载及摘要与撤权。
- AC49 复测断线、取消、容量、慢请求、CPU/RSS/p95，保留原限额。
- AC50 独立站点、HTTPS、身份过滤与原 11+9，另计共享 1 例。

## 权限与数据

|主体|允许|拒绝|
|---|---|---|
|离线 operator|停机 plan/apply 批准固定入口、租户站点目标与示例版本|自动迁移旧应用到共享|
|租户维护者|原 setup 三项 read 与相应 create/update 交集、父 scope 和版本|越权复用、任意共享目标|
|来源用户|canonical 验证、connect 与依赖同快照、每页复核权限版本|匿名、跨会话、平台绕过|
|目标用户|独立业务登录，读者只读，写者凭 CSRF 与版本写|来源自动授予业务权限|

0022 追加入口审批数据与部署标识，独立 hostname 唯一、共享每入口每租户唯一。
不增加 runtime 授权。消费 ticket 与会话创建沿原事务审计，提交成功才发布内存页。
P1 未冻结共享预算。初拟 32 页、每来源 4 页、300 秒且不超来源期限，单页 8 Cookie
合计 8 KiB，重启失效。验证前不视为批准值。沿用 global16、edge8、pending16、
2 秒总准入、8 秒 lease/2 秒续租、32 MiB 上传，无新排队 worker。

## 验证

先在原 module 测试接缝验证真实注册、WSS、verify、双部署浏览器，区分测试身份与
生产 canonical。执行 `(cd server && go test -race ./internal/starter/tunnel ./internal/starter/migrate ./cmd/starterctl)`、
`git diff --check`、示例测试及受影响 Node 检查。涉及运行时和 schema，固定最终 SHA 后
以独占 STARTER_TEST_POSTGRES_DSN 执行 `bash scripts/verify.sh`、PG restore、原生专项、
同制品的 tunnel、tunnel-shared、tunnel-oidc、完整 CI 与 starter-gate。
[验收矩阵 I.2–I.3](012-ACCEPTANCE.md) 列出开发、发布拓扑及逐套收据命令。
仅用专属临时数据库与生命周期，未执行项不得视为通过。

开发反馈：第一轮目录回归发现已停用入口由 Forbidden 变 NotFound，已恢复并单跑
TestEntryCataloguePreservesLegacyAndRevokesBinding 通过。两站点真实 WSS 准入成功后，
初次 Chromium 准备误用未声明的 playwright，改用锁定 @playwright/test 并独立启动通过。
首个登录等待超时。假设 no-referrer 使原生 POST 的 Origin 不匹配，或目标拒绝 CSRF，
或页面定位不符。仅记录方法、状态、有限网关阶段和 Origin 匹配布尔，分别修正响应策略、
凭据绑定或 driver，不放宽校验。

原生登录 POST 403，浏览器 Origin 匹配为 false。共享业务页改用 same-origin，
保持原入口 no-referrer 及转发前去 Referer，未放宽 Origin 判定。第四次新环境运行
TestSharedBrowser 通过（3.154s）。每站点独立 Go 进程、实际 HTTPS 注册、两条 WSS、
指定 verify、SQLite passwordauth 登录与 AuthenticateReference，测试直接调用 Launch，
浏览器仅固定本次证书 SPKI。甲乙交错新增、同号状态、复制、甲退出后副本拒绝、
乙继续写及另一同人 session 旧页 401。已查看 320/390/1440，窄屏可操作。未证明原
生产控制台 Capture/入口按钮、完整 TLS 拓扑或 KC。401 不足以证明无拨号，下一步在
实际 broker dial 入口增加单一私有计数，正例须递增、拒绝组须不变。

新增拒绝组最初走 Playwright APIRequestContext，未使用 Chromium 的专属证书固定，
握手 EOF。改为同一 Chromium 新页导航。第六次新环境通过（3.145s），缺、错、替换
ctx/deployment 与同人另一来源旧页拒绝组 broker 拨号增量零，正例累计至少十次。
原 TestModuleRealGatewayWSSSSESurviveBusinessTimeoutAndLiveRoleRevocation 与目录
停用回归同时通过（36.941s）。后续仍需完整流、预算、撤销、目录及迁移消费者、
根选择、helper 与管理 UI、真实发布拓扑以及所有最终门禁。未冻结候选。

浏览器改接 runtime.NewApplication、实际 Vue dist 与原 control login helper，首次进入
control-login 超时。原 runner 在登录前固定中文显示偏好，当前漏此步骤。按原调用链
补回并只记录 HTTP 状态/是否提交登录与页内中文输入就绪，分离本地化、认证与工作台。

## 生产接线与本地纵向反馈

体验：补齐原 presentation 后在 Vue 登录、选择空间、验证站点并点击“打开应用”，走
runtime.NewApplication 的 Capture/Verify。两进程各持独立数据和口令，两个真实 Agent
HTTPS 注册并建立 WSS。浏览器只信任本次临时证书的公钥。根入口用键盘选择、返回和
前进，刷新/复制页同号事项、状态、删除、再次新建及只读页已走查。亲看 320、390、
1440 与选择页，窄屏按钮自然换行，无水平溢出。环境随测试销毁，不是持久人工入口。

技术：第 13 轮 SQLite TestSharedBrowser 9.835s 通过。两页本地 relay 并发后乙先甲后
callback，错 state 与重放拒绝。该交互只验证目标自身的合成口令和一次性绑定，不计
KC 结果。只读写、跨页 CSRF、过期 version 拒绝。甲/乙各有原生 WS、SSE，交错上传
和下载分别验部署、字节与 SHA256。甲退出或撤销后旧流 ≤10s，重新批准旧页仍拒，
乙继续写。第二次同人登录无法借用前次页，退出该来源不影响原乙流。缺失、错配、
重复引用、未知路径与撤权页实测共享 broker dial 增量为零，认证本身可以访问后端。
承载域只出现来源 Cookie。页面超时使用有界 timer，Drain/Close 停止并 join；held DB
与实际 WSS 健康请求未返回时的超时测试均通过。发布时构建固定示例二进制，摘要链入
starterd，静态脚本摘要进入 plan、DB 与 operator pin。错误示例摘要阻止启动，Agent
探测与代理响应再核兼容声明，不当作远端主机证明。上轮独占 PostgreSQL 定向 race
覆盖 tunnel/runtime/migrate，三包通过，starterctl 筛选未命中；已核库容器销毁。
新增并发压力假设是浏览器单 origin 的 HTTP/1.1 连接池会掩盖真实队列。用实际浏览器
WS/SSE 占双 edge，并在同一业务 origin 以临时 CA 和同来源独立 TLS 连接量测原
edge/global 拒绝阶段、等待数和耗时。若未命中预期阶段，先区分客户端连接排队和
真实 admission，不能提高预算。保留原容量专项独立验收。

第 14 轮 shared-capacity 首个 429 断言得到 503。代码中 watch 与父准入共用绝对
deadline，父先到期时返回 context.DeadlineExceeded，gateway 只在 global 阶段映射为
容量。统一在 edge 等待也仅将「准入已超时、存活 lease 未取消」归容量，并保留原 cause。
用 edge_admission + 约 2 秒、并发乙 200 区分该路径和目标故障；全局等待单独核实。

第 15 轮通过（13.509s）。甲 8 条占满，甲等约两秒返回 429 edge_admission，乙
200；双 edge 各 8 条时，17 个全局竞争中 16 等待约两秒，1 个立即拒，均 429。
释放后重新成功，声明超限而不发 body 得 413，部分上传中止后同页新传输及摘要验证通过。
尚未据此判定冷启动、原 manager 资源采样或整套门禁完成。

独占 PG 第四轮 runtime 18.772s 通过，tunnel 在旧慢 body 关闭测试 panic，库已清。
堆栈 Module.Close 在没有共享页时也提前读取 m.service.db，原测试专门构造无 Service
的 admission 模块。把取 DB 移到确有已发布 quota 需退还的分支，先回归原 timeout/drain
两子例，随后按原 PG 边界验证实际 session 和预留归零。

慢 body 的 timeout/drain 原测试 race 单跑 4.568s 通过。PG 第五轮同边界 race 通过
（tunnel 20.526s、runtime 18.093s），包含真实提交后取消与 Drain、audit rollback、
双页及容量。已核该独占 PG 容器不存在。示例 `go test -race ./...`、定向 lint、
`bash scripts/verify-backend.sh --format-only` 通过。vet 检出跨包 SharedRoute 未使用
字段名，已改为显式构造。接下来在干净开发提交用原 preview build + verify-artifact
核发布输入与文件模式，同步检查原 PG grants，未触发最终 verify/CI。

开发提交 7c401d35 的原 preview build 和 verify-artifact 通过，Build
5b4a5b89-14cd-4874-a35c-491de9c9636d。独立 verify-tunnel-grants.py 原用例通过，
已删专属容器和网络。复用原 prepare-browser-apt --from 验证公开包，独立 manager。
下一段使用原 test-e2e 增加显式 tunnel-shared profile，保留原两个 suite。目标是同一次
release、原最小权限 PG、独立进程与网络、实际 CDP 浏览器完全同一业务 origin。示例
部署按各自隔离网络绑定固定私有地址，只有受审进程收到该部署口令。若组合失败按原
阶段和首个失败边界定位，不靠重复启动或业务重发。

e268511a 通过 preview build/verify-artifact，examples 的实际依赖仅 gorilla/websocket
v1.5.4-0.20250319132907-e064f32e3674 和 x/net v0.60.0，均与发布许可清单相符。
原 suite --list 命中一项，相关 Node 183 通过。首次 manager 在第一个 issues 容器启动前
拒绝 recipe，0 用例。Docker 实际 Cmd 为 null，构造默认 []，同一检查也阻止首次 cleanup。
核准从未启动的精确 ID、标签、镜像、命令、挂载与环境摘要，使用原 removeOwned 和
closeRun 定点清理全部资源并核 absence。改为显式 serve 且二进制拒其他命令，原校验
不放宽。下轮区分进程 preflight 与真实浏览器组装，保留失败原记录。

038db60a 原 release/verify-artifact 与 manager 16 容器夹具准备、发现一项均通过。
在真实 Vue 选择两个已批准位置并保存配置、独立 CLI 注册和验证、进入两页、收两次
relay 303 后，错误 state 导航返回 Chromium ERR_HTTP_RESPONSE_CODE_FAILURE，未获状态；
该轮不认 403。假设无正文错误导航被 Chromium 当作加载故障，改为在真实业务页以
同源 fetch 禁止跟随重定向，逐项断言状态；正向仍是浏览器导航。fixture-close、
browser-source-release 与 checkout 回收成功。新容量验证沿用原 PID1、进程身份和
采样逻辑。真实 32 MiB 附件被慢读时替换，再检查旧文件释放。直接基准为同 edge
echo 的相同字节，同步要求真实私有下载绝对 p95 也 ≤100ms，避免不同端点掩盖回退。

91552a58 实际发布诊断的错页与重放 fetch 均得到 403，反序成功。
同号写入、角色、版本、CSRF、复制和三宽度后，180s 用例总限时耗尽。原进度、
截图及只读 CDP 显示选择页已完成、history 长度 3，未进入流测试；未确定阻塞调用。
验证假设为历史恢复没有新 load 通知；改为真实 history.back/forward 后各 5s 内
断言实际内容和精确 URL，同时给上传、流建立分段限时，以区分业务失败。总时限、
原 11+9 和所有容量门槛不变。原用例资源清理成功。CI 保持 core 先完成原收据核验。

1fa1fd17，release Build 18f1805b-56a3-4dd7-87fe-2e2cce790b85，artifact
6947b3f29b5ddf3cd7732ce1e447cfb6026ea62189228c026a84fab3e6c53c0b。
原 manager run a0fe77ce-43f5-49e6-8e20-6209cb8ed84f，16 容器 7 网、
两独立 tunnel-issues、原 Vue、发布控制器与两 Agent 的 tunnel-shared 1/1 通过
103.74s。验收私网内精确 HTTPS origin、真实 WSS、同号交错、反序回调及错页/重放、
键盘根选择和历史、文件摘要、WS/SSE、断线重连、单页退出/B写、撤权重授、
同人换来源/注销和禁用。亲看 320 与选择页，标题、空间、任务和后续动作清楚。
慢读 60s 与替换、双 32MiB、200 次 1KiB 私有下载 p95 19ms，直达同 edge echo
0.177601ms；83 次控制器与两 Agent 联合 RSS 与保守峰值 132730880B，最多 83
goroutine。清理成功，4 分配均 destroyed 且专属容器网络均 0。混有最早准备失败
空 index 的开发 home 被 ci-suite-evidence 拒绝。保留所有失败，最终使用新 home。
独占 PG 定向 race TestShared*（含新增 catalog ABA）tunnel 16.072s、runtime
18.412s，PG 已移除。go version -m -json 的实际依赖 gorilla/websocket
v1.5.4-0.20250319132907-e064f32e3674、x/net v0.60.0 都有同版本许可，新增
release 闭包硬校验，许可单测 6 通过。旧结果不代表新 HEAD。

继续验证满载假设：独立来源真实登录，填满 32 个已登录的页，每来源第 5 个及
全局第 33 个须拒绝，容量前后查原会话占用，退出释放。本轮若失败按登录、页配额、
原有请求、PID1 资源或清理的原边界定位，不调高预算或重放写入。

44ee45a8，Build b30a1073-5843-4aaa-bada-d22d90d600d7，release SHA256
60ed70bc9d64114b20f6d0a4bd1c2159f2f0bbf1d517008f56c00a729c45728c，
同一 manager 独立新分配的原 tunnel-shared 1/1 用时 130.273s，清理成功。
32 页通过真实来源和目标登录填满，来源第 5、全局第 33 均 429，慢读和两路上传
前后各有 32 个活跃会话，退出其中一个来源后 30。116 次采样 RSS/HWM 最高
133152768B，最多 81 goroutine；200 次私有下载 p95 15.7ms，直达 0.155ms。
沿用原容器 CPU、内存、PID 限额。32 页是 P4 受审示例上限，单页 jar 名称仅四个，
本地登录稳定持有两个，8 条/8 KiB 为拒绝上限，未按虚构 Cookie 填充。
独立站点、原冷启动和 KC 仍须分别按对应套件验证。

收口新增原生表单错误后经 GET 返回当前页、主动检查当前部署的 API 与 WS/SSE
并关闭。真实 Chromium 错口令、旧版本删除冲突和返回后列表、按钮交互用时
14.333s 通过，320/390/1440 已查看。独占 PG 加 race 的 TestShared*
tunnel 26.832s、runtime 17.577s 通过，已核容器销毁。额外 HTTP 准入测试
使用真实套接字与测试身份，对错用户、入口、路由修订、过期、来源引用检查 401
及零业务拨号。发布拓扑不插入计数器。测试身份结果不代替真实登录链。
CI、原生、恢复和全量本地只认最后冻结的 HEAD。环境预检曾把独立 restore
命令误作 browser suite，零用例；按实际三个 suite 预检与签名依赖准备通过。

## PR #61 限定维护（起点 80287c7ad359556e0e9d353ac5fe67fd175856f9）

沿用 #60 堆叠与上列 integrationBase。本次只做开发自检。原 worker 两次被平台
网络安全风险检查中止，保留事实，不读取旧会话或重试被拦截工作。其余 P4–P7 暂停。
共享页面会话、Cookie、授权、身份、租户及网关信任边界的独立审阅发现仍开放。
不操作 HTTP18280、其他人工/P1 资源或任何预览，不复建 review802。

1. M1 示例原生 POST 按动作白名单拒绝未知与重复字段，无副作用；正常登录、
   新增、读取、状态、删除、退出及 CSRF 拒绝保持原合同。
2. M2 共享慢读命令失败或解析失败须保留原错误，后续观察失败不得覆盖；
   用本地合成失败核对错误对象及完成顺序，不改变真实负载、限时或阈值。
3. M3 对照 suite 注册、spec 和 CI 接线校准命令与分母，分列开发、发布拓扑和
   最终门禁，保留历史失败及 unknown。

沿用上表权限矩阵，未登录者可提交登录、读者只读、写者仍需原 CSRF 与适用版本；
operator、维护者、来源用户无变化。无 schema、迁移或授权变化。计划仅执行
`(cd examples/tunnel-issues && GOPROXY=off go test -count=1 ./...)`、
`node --check scripts/runtime-env/tunnel-capacity.mjs`、
`node --test scripts/tunnel-capacity.test.mjs`、本地文档链接/分母核对与
`git diff --check`。运行时与验证行为变更仍需完整最终验收，本次按用户限定
不做构建、发布拓扑、full verify、专项或 CI，不推送或合并。

### 限定维护结果

- M1 开发回归。改前 `(cd examples/tunnel-issues && GOPROXY=off go test -count=1 -run '^TestNativeForm' ./...)`
  退出 1，重复 csrf 在登录、新增、状态和删除得到 303，退出得到 200。
  改后上述示例全包命令退出 0（Go 1.27.2），五个动作的未知字段、重复字段及
  正常登录至退出、错误 CSRF 和过期版本已用 httptest 核对。gofmt 检查无输出。
- M2 开发回归。上述 Node 24.22.0 语法检查和单测均退出 0，合成测试 5/5。
  命令与解析失败由原异常向上传递，核对双方先后失败、单方失败和正常值。
  未改变 60 秒慢读、双 32 MiB、采样与预算。本次没有实测负载或浏览器体验。
- M3 本地 Python 静态核对两文档 14 个相对链接、AC01–78 唯一有序、注册表、
  spec 展开分母及 CI job/制品/收据命令均通过，`git diff --check` 退出 0。
  正式发布拓扑本次执行 tunnel 0/11、tunnel-shared 0/1、tunnel-oidc 0/9，
  21 例全部未覆盖。独立 grants、restore、PG、原生、完整本地与 CI 门禁、
  starter-gate 和本增量独立审阅均未执行，无新 CI 链接。

上文 TestSharedBrowser 为开发测试，需显式 STARTER_SHARED_BROWSER=1。
1fa1fd17 和 44ee45a8 的各 1/1 仅属于各自发布制品的共享套件，不能证明当前
增量或修复后的慢读错误路径已在发布拓扑通过。保留准备失败、超时及未确认原因
（unknown），不从后续通过反推原因。共享 OIDC、受限网络与最终验收仍未证。
