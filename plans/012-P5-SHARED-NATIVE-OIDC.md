# P5 标准 HTTPS 共享入口原生 OIDC

基线 `origin/main=e674ee9e3cf47e5aba3d1795c4002cb473cc00b3`；隔离分支
`feat/tunnel-shared-native-oidc`。用户已授权按优先级实施、独立审阅和门禁通过后合并。
当前 source385/build71 的人工 Demo、旧数据归档、DNS/connector、父 worktree 不改。

## 范围与排除

只扩展受审合作 Go 事项示例：标准 HTTPS、一个固定 Keycloak 26.8.3 Realm，control/A/B
独立 client 与本地权限。浏览器直接访问原生 IdP，不代理登录 HTML、密码、OTP、Cookie，
不建立服务端 KC SSO jar。Realm 浏览器 SSO 可被各 client 正常授权复用；不加 prompt=login、
password grant、身份头、共享 token、第二 issuer 或匿名 gateway 路径。

受限网络前通道已有阻断，本轮不运行、改名或换路重试；P6/restricted 的 AC54/61 不认领。
普通独立 origin、P4 local、AC60 和主线 identity/tenant-owner 合同保持。只提供固定受审
示例的 OIDC 模式，不将任意网站或未知主题自动纳入兼容支持。

## 编号验收

1. control 原生认证一次后，同一浏览器共享业务 origin 的 A/B 仍各完成自己的 code+S256、
   nonce/state/issuer/aud/azp/subject/expiry 验证；正常 Realm 策略下不重复输密码。
   记录实际 flow/password/OTP 次数，不强制跳过 reauth/consent/MFA。
2. 每个应用配置独立 secret 与精确固定 callback；target 不从请求选择 issuer/client。
   SDK 使用与主线同版本成熟 OAuth/OIDC/JOSE 库；固定有界 HTTPS、CA/SNI/DNS/实际
   socket 校验，无环境代理/任意重定向。每个受保护目标请求保留 RFC7662 检查。
3. 共享入口 operator 批准非秘密 issuer/client/route + 精确 build/script 摘要。只有正常
   canonical auth/connect/device/fence 后的已绑定 app 登录响应能登记一次 pending；
   回调在拨号前核 browser group+page proof、state、固定 callback 与 source/page/app/
   routing/deployment/host/expiry，全部原 fence 保留；缺失/错误/过期/重放/取消拒绝。
4. callback 不把 ctx 塞入通配 redirect URI：Keycloak 只登记固定站点路径，网关从已登记
   的随机 state 找回服务器绑定页，再内部映射到该 RP 的固定消费入口；不信任查询身份。
   flow 在所有 fence 后、首次拨号前原子消费，未知结果不自动重放。
5. target 身份仅来自成熟 SDK 已验证 issuer/sub，目标本地角色由 operator 明确种入。
   A 读写/B只读、未映射人员无业务权限；外部 role/email/username 不授本地权限。
   A/B 并发反序、跨页/浏览器/client、取消/迟到回调、本地退出及远端 inactive 单独验证。
6. 点击取消先禁用精确页、按原事务删除+审计确认；直接关闭 tab 仍短期 expiry。
   新 pending 内嵌于原32页且每页至多一个，目标 pending≤8、session≤64；page/session
   保留原≤5分钟，local/native pending 均≤原60秒，并受page/source期限夹紧。
   不新增 worker/heartbeat/流量槽位/授权缓存或延长 deadline，秘密不出有限公开回执。
7. 真实新 owned 标准 HTTPS/WSS/KC/Chromium shared 旅程先验证，再冻结候选；
   exact-source full local +新 owned PG/适用专项/完整 CI/gate/独立 Standards/Spec 与体验
   审阅通过后合并。旧失败/环境失败与本地、CI不同制品分别记录，不借旧绿或改断言。

## 权限矩阵与 schema

| 主体 | 可做 | 不可做 |
| --- | --- | --- |
| operator | 离线批准固定 shared entry 的 issuer、每 route client、callback、build；注入独立 secret/CA与精确 issuer/sub 本地角色 | HTTP 请求选 IdP/secret、扩大现有 connect/membership、隐式迁移旧 entry |
| 来源用户 | 原 canonical 身份下打开已授权页、明确发起/取消本页登录 | 从 Cookie/ctx/query 提交身份、借其他 browser/page 的 pending 或私有 jar |
| 目标 RP | 使用自身 client 验证其 code/ID token/introspection，按本地角色执行业务 | 接受 control token/外部角色作为本地授权、重用其他 client 的 code/session |
| IdP | 按固定 Realm 策略原生认证并签发本 client 结果 | 经本适配模块访问管理接口/任意上游 |

Schema 预期0：复用0024已有 operator JSON，新增可选且封闭的非秘密批准字段；空值旧编码
不变，真实变更须重新 plan/apply 与 pin。历史0001–0024字节不改，无新表/grants/DB角色。
网关 pending 为原页内存的一部分，随原取消/失效/重启/reset 生命周期消失，不恢复旧信任。

## 测试职责收敛（用户追加范围）

用户要求测试专注本项目能力，不反复认证第三方模块。保留原11/1/12与新增3个case，
调整内部步骤，不删除项目的认证、授权、撤权、回调、并发、取消及故障恢复断言。

1. 旧标准OIDC不再测试KC暴力破解锁定阈值、错误OTP和改密后的重复认证；原生必要动作
   只作一次回调兼容冒烟，必须继续证明真实认证后bare JIT、不因外部角色获得成员权限。
2. 禁用IdP用户后必须拒绝本项目业务访问；KC是否保留原SSO行只作有限观察，不硬编码
   其数量/原ID。显式清理、重新认证和原本地权限仍须验证。
3. 远端不可变镜像来源在本次runner准备阶段验证。仅当前进程内按固定digest复用成功
   证明，每次allocation仍重读源码原始元数据并核本地digest/imageId/config/RootFS；
   并发准备合并、失败不缓存、不跨进程或任务持久复用，不能用本地镜像掩盖来源失败。
4. AC45/56/62以本项目回调/隔离/SDK兼容合同为准，KC主题/OTP算法/设备和策略管理
   不再构成隧道功能待办；历史复杂MFA实验及失败仍保留，不改记通过。

权限矩阵沿用上表；测试operator仅操作新owned合成Realm/镜像，业务身份权限不变。
本增量Schema0，无生产认证、SQL、TLS、安全预算、现行预览或资源清理行为变更。
开发验证：镜像准备/本地身份/并发和失败回归、实际compatibility与lifecycle入口回归、
受影响Node与lint。最终包含case与runner行为变更，按严格矩阵执行同一冻结HEAD
完整verify、新owned PG/适用OIDC发布专项、完整CI及独立review后合并。

首候选c029的CI在既有NSS准备测试中暴露假Docker的非Docker ID（`fixture`）与新本地身份
检查不一致；同例本地已红复现。只修测试consumer为从冻结config计算的真实格式ID，
保留原签名、下载错误分类、cleanup及脱敏断言；不放宽镜像验证。旧CI/本地诊断保留，
旧本地full安全停止后再冻结新候选，未完成的阶段不得记为通过。

同一旧CI的preview-manager又暴露实际integration consumer在分配前漏传fixture；
其后创建的原本就是`tunnel-local/v1`。补齐此精确调用参数，新增真实导出入口/原校验器
回归，未知fixture仍拒绝；不放宽配方/来源/迁移/grants检查。4071本地full经官方runner
取消清理后停止，已执行的阶段和取消分别留痕；收齐旧CI后集中修复再冻结，不修改旧回执。

旧evolution的SQLite隧道全包耗尽600秒时当前case仅运行3秒，不判为该case死锁。
新增12条真实HTTP负例的SQLite/race独立测量为40.208秒，原来逐例重复完整建库/授权/
Agent注册。仅复用这些case不修改的账号/站点/Agent基线，各例仍新建module/page/grant/
pending与真实TLS socket，并逐例drain/join；保留12条拨号前401/零dial断言，不延长
任何测试或生产截止。性能测量只能证明成本变化，旧CI的完整归因与最终全包结果分开。

该局部优化后完整SQLite包仍在600秒总预算用尽（超时case仅刚开始），说明尚不足以
解决整包成本。进一步仅在隧道测试helper中缓存一次由真实offline migrator与canonical
governance初始化、关闭连接后的空白平台SQLite字节（进程内≤16MiB）；每例先复制到全新
私有DB，再原样检查迁移并创建全新业务principal/tenant/assignment。没有认证会话或设备
进入基线，密码参数与生产初始化不变；PG路径与通用testutil.Open的空库语义不变。
新增实际副本隔离、checksum篡改不串库、fresh people、FK/单连接与原空库语义回归。
这是测试准备复用，不是生产认证/身份缓存；完整SQLite与PG/CI仍须验证。

集中开发回归：完整SQLite隧道包在原10分钟预算内通过（290.379秒、311个测试条目含
子用例）；真实owned PG定向9.202秒通过；17个受影响Node文件382/382通过。
独立审阅未发现本批基线隔离或生命周期caller阻断。上述为冻结前开发结果，最终HEAD
完整verify/新PG/实际发布浏览器及CI仍另行执行并绑定，不能把旧c029的成功job挪作新绿。

968候选CI的fresh-verify在preview-tests失败，公开回执未保留原具体断言；使用该次实际
下游source.bundle复现，普通022模式四文件全套通过，沿用CI诊断wrapper的077模式时
既有lifecycle inventory负例在loader提前报artifact file mode mismatch。仅把新增extra.txt
的实际mode明确设为其原manifest已声明的0644，保留严格loader接受自洽制品、原rollback
pin拒绝变更与零资源操作断言。修后077的98项全部通过；这是确定性测试准备缺陷，
不反推旧CI唯一根因、不改变原wrapper私有权限或生产loader。原CI自然终态和失败记录
保留；旧本地full经官方runner取消并清理后停止，已通过阶段与取消分别记录，不记全绿。

5fa准备时本地preview-tests的173项均通过；随后预算前检的du在并行制品构建清理时失败，
未进入tunnel-http-demo测试体/后端PG或发布旅程。保留环境失败，最终制品准备与full
改为顺序执行，避免同一scratch目录并发变动；不修改du或预算校验。最终静态检查另去掉
新增shared-sites测试helper末尾多余空行，无行为变化。该轮不认领完整本地通过。

## 实现 seam

网关只做受信响应→随机 state→原页的往返关联，不验证/签发目标身份；目标示例自己组合
成熟 SDK。认证 Location 仅在精确 relay 响应接受，严格核固定 issuer 的 auth endpoint、
client、callback、code/S256、nonce/state 和封闭参数；不允许任意跳转。目标回调消费
与 session 发布前重核页、flow 与期限；不在全局业务 mutex 中执行网络调用。
同页重发起须作废旧 pending，反序旧响应不得覆盖新状态；不同页互不影响。
已授权 relay 发出前由网关分配 attempt generation；仅仍为 current 的对应响应可登记，
不以 RP 时间戳、响应先后或 state 排序决定新旧。callback claim 另有本请求标识，
续验只认该请求，其他请求重放拒绝；未知拨号/换码结果不恢复 pending。
网关清掉调用者副本后注入单一 attempt/deadline 排序元数据，目标本身拒绝旧代次，避免
独立WSS请求反序到达RP时旧begin废弃新flow；该元数据不声明用户/权限，不代替CSRF、
RP的完整OIDC校验或私有flow cookie。
目标响应及Agent探测另核固定 authentication mode，批准native的入口不能展示local口令
页面或反向降级。静态operator profile缓存同一完整批准配置，identity仍每请求live检查。
generation 的唯一建立点是正常授权/fence 后、转发精确 POST /relay 前；pending 及已claim
flow 同时绑定当前 generation、entry/config digest、完整 page/source/app。新 relay 同时作废
两者；旧 callback 即使已在换码，返回的 jar/session Cookie 也不得写回。state 在同host/
固定callback命名空间唯一，碰撞拒绝，不遍历后取首项。新固定 callback 独立进行有界
闭集 query 解析，正确 state 绑定的 IdP error 也只消费一次并返回固定失败页；不得把
KC code/iss/session_state 塞进原≤256字节的 local callback 解析器。
网关 pending 截止在 relay 转发前取 `min(page/source expiry, now+60s)`，早于或等于
目标本次60秒 flow 截止，不借目标响应延长时间。长于此期限的用户动作须明确重新发起。

取消不联系目标或 IdP，只撤销本页网关能力。已经转发的 SDK 调用若在取消传播前完成，
目标可能保留其自身原限额/短期内的孤立 session；网关锁内丢弃所有迟到 Cookie/jar/pending，
不让取消页复活，不能把网关确认冒充目标/IdP session 已清零。RP 发布前仍须重核自身
flow generation、期限和请求 context；另行检查、取消或删除目标状态不在本动作承诺内。
配置 OIDC 后启动/发现失败即失败关闭，绝不回退演示口令。

## 验证命令与证据

新增fixture使用独立 `tunnel-shared-oidc/v1`（17个固定组件），不改原14/15/16组件profile。
离线entry先批准未来站点UUID；浏览器真正完成control JIT并明确治理后，任务专用CLI才
为该已认证账号按原Guard权限、在同事务创建这两个固定ID的站点与审计。没有预造外部账号、
会话或fake浏览器identity，不修改已有owner；入口HTTP仍由原API办理setup/设备准入。
两个目标各有独立0600配置与secret，分别仅接本站egress；原local profile拒绝这些IdP材料。
该显式新夹具seed不会出现在生产命令或HTTP中。

原发布分母core11/shared1/OIDC12保留；新增 shared native OIDC 单列完整分母，正常SSO、
合成MFA兼容性冒烟与隧道并发负例单列3个case：standard、mfa-compatibility、interleaved。
用户于本轮进一步明确：MFA是Keycloak能力，不应作为隧道自研功能。mfa-compatibility仅
保留一条原生页面→共享RP回调兼容性冒烟：A完成Keycloak自己的必要动作，B再以独立code
复用Realm SSO。只读核对新owned Realm的client subject，不实现/重验OTP算法、
设备注册或Keycloak的多标签策略。普通standard仍要求一次密码，兼容性冒烟的额外认证
另列。旧AC45中的并发MFA复杂实验继续标为未验证并保留历史；按用户追加范围，
它不再作为当前隧道功能的完成前置。
普通flow并发/反序、state/nonce/PKCE绑定、跨页/浏览器/来源、取消/重放/过期仍为必过项。
早期实验性required-actions stress case及所有失败/unknown保留，不能以新冒烟通过改写它。
测试callback barrier的登记与有界等待分开：普通flow触发前登记，触发后开始原10秒
等待；等待超时仍保持迟到callback直到清理，不静默放行。生产flow原60秒截止不变。
Playwright route仅处理重定向链首个URL，故测试只对已owned的A/B页面用Chromium Fetch
Request阶段保持业务callback，原URL/headers/body不改，IdP密码/OTP页面不拦截；会话均
disable/detach。真实浏览器双loopback重定向回归接入verify的tunnel-components及CI frontend，
纯状态/脱敏回归接入CI tunnel。普通standard SSO分支不启用拦截。
不能把合成OTP渠道说成真人方案。

开发：真实 HTTP gateway 拨号计数、SQLite/新 owned PG/race 的 pending/fence/cancel
负例；示例模块 race+成熟 OP/KC 测试；受影响 artifact/profile/material/fixture/脱敏 Node
回归；原 P4 local 和独立 OIDC 保留。新增 shared native OIDC suite 独立分母与 case inventory，
接入原 full CI 的发布制品和 suite-evidence，不把 mock/code-only 测试计为真实浏览器通过。

最终：`bash scripts/verify.sh`，`STARTER_TEST_POSTGRES_DSN` 指向新一次性 PG；
snapshot/grants/delivery/restore/OIDC/共享发布套件和完整 CI/starter-gate。具体私有 root、
端口/预算、clean SHA/build/sourceHash、单次命令与环境恢复预算在执行前另记同任务。

依据：[OIDC Core](https://openid.net/specs/openid-connect-core-1_0.html)、
[Keycloak redirect URI](https://www.keycloak.org/docs/latest/server_admin/index.html)、
[go-oidc verifier](https://pkg.go.dev/github.com/coreos/go-oidc/v3/oidc)。
精确 redirect 匹配不能用含动态 ctx 的通配替代；go-oidc Verify 不代验 nonce，由 RP 显式核验。
