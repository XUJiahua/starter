# HTTP 内网应用人工 Demo 架构

## 范围与决策（实施前记录）

用户已确认并要求实现：内网业务目标均为 HTTP，公网浏览器和 Agent 仍使用
HTTPS / WSS；TLS 在 Cloudflare 边缘终止，Cloudflare Tunnel 加密连接到同机
cloudflared，再由受控本机 HTTP / WS 转发到中控和 Keycloak。Keycloak 对浏览器
和所有 RP 使用同一个固定公网 HTTPS issuer。中控和示例 RP 各自通过受权限保护、
独立挂载的同机 PostgreSQL Unix socket 访问自己的数据库。设备凭据、目标准入、
账号/成员/角色、逐请求 introspection、Origin/Cookie、审计及授权均保持。

实现放在从 `origin/main` `76263e82` 创建的独立 worktree
`tunnel-http-demo-architecture` / `feat/tunnel-http-demo-architecture`。
原 dirty worktree 和运行中的预览不修改。

人工部署与严格 TLS fixture 分开：新增从已验证 ordinary release 生成的有限
Demo 部署包，使用标准 Docker Compose 与现有 starterd/starterctl/starteredge，
不复制业务/auth 实现、不再创建 CA、不复用 e2e fixture 作为持续人工环境。
既有严格 TLS/过期/SNI/PG TLS 测试和旧 Environment allocation/lifecycle 保留。
生产 TCP 数据库仍要求 verify-full；新增只针对明确固定 Unix socket 的受限连接形式，
不是对 TCP 关闭校验。安装/首管理员初始化/grants 是显式离线动作，不放入 HTTP 启动。

## 排除与切换边界

- 不修改历史 migration/checksum、SQL schema、业务授权或外部身份协议。
- 不添加 skipTLS/noTLSVerify、HTTP public issuer、环境代理回退或自动重试。
- 不改现有 fixture 安全门、retirement journal/provenance，也不改旧数据/CA/凭据。
- 不改 DNS、既有 tunnel/connector、运行中预览或共享服务；新的部署先在 owned
  disposable 环境验证。实际公网切换必须有 exact 新 source/build、origin、owner、
  管理路径隔离、回退与浏览器回执，不能以配置生成成功冒充已经切换。
- 不扩展 P4、restricted P6、AC61、Front/Back-channel logout 或全局十秒承诺。
- 云端凭据不进入源码/CI；没有真实公网连接时明确报告未验收该边界。

## 编号验收标准

1. 文档和版本化 SVG 记录入口、Agent 主动出站、HTTP 最后一段、Keycloak 固定
   issuer、PG socket、本机隔离与 TLS 的实际终止点，并区分目标/当前运行版本。
2. 离线部署入口严格验证有限配置、四个唯一 HTTPS origins、source/release、独立
   owner 目录、loopback 发布端口及明确代理信任；未知/重复/无效输入在输出创建前拒绝。
3. 生成包没有私有 CA/leaf、TLS sidecar、PG TCP listener 或 TLS 跳过选项；
   公网 WSS 使用系统 CA。control、A、B 各有独立 socket、runtime/owner/operator
   账号与数据，secret/config/owner 文件 0600、目录 0700，不输出原始密码/DSN。
4. starterd 接受封闭的 Unix socket DSN，并真实连接到专用 PG；非 socket
   `host` 覆盖、hostaddr、备用 host、重复参数、畸形路径和普通 TCP TLS 降级继续拒绝。
5. Keycloak HTTP 仅由同机连接器抵达，对外 issuer 仍 HTTPS；明确受信代理地址，
   公网 ingress 仅公开业务 realm/resources，admin/master/未知路径固定拒绝。
   新 provider 仍在线测试/save，客户端精确 callback/PKCE/audience 边界不变。
6. 初始化/grants/账号、Agent 注册/run、目标 HTTP 和权限配置都有可执行的显式入口；
   app 不持有 owner/operator 密码，Agent 不持有 DB/IdP 管理密码，不自动注册未知设备。
7. 配置 consumer/Compose 真实解析、socket+SCRAM 真实 PG 正反例、应用嵌入启动与
   HTTP 目标路径通过；严格 TCP TLS/旧 fixture 和相关 Node/Go 回归保持。
8. exact clean HEAD 运行完整 verify.sh、disposable PostgreSQL 及适用 OIDC/生成/
   delivery 等门禁；记录 source/build、实际命令/结果和未覆盖项。真实 full CI 的
   starter-gate 与独立 review 未满足前不宣称可合并；未切换前不宣称新预览已上线。

## 权限矩阵与 schema

| 主体 | 可访问 | 明确不可访问 |
| --- | --- | --- |
| 主机 operator | 新 owned 输出、release、显式离线安装/grants/首管理员 | 既有 allocation/共享服务/生产数据库 |
| starterd runtime | 本端 app 账号/socket、加密密钥和公开 HTTPS IdP | owner/operator DB 密码、他端 socket、IdP 管理凭据 |
| starteredge | 本端设备凭据、批准的 HTTP 目标、公网 WSS | 数据库 socket/口令、管理 API、其他站点目标 |
| cloudflared | loopback 中控/IdP 入口、当前专用 tunnel credential | PG/Agent 私钥、管理面公网转发 |
| 普通用户 | 经原认证与租户/owner/逐键授权的应用 | 管理面、外部 roles 自动授权或认证回退 |

Schema0：不增加/修改 SQL 表、索引、迁移或权限 key。仅增加明确 Unix socket
部署连接形式、离线部署配置/私有输出和人工操作说明。

## 验证命令与证据

- `node --test scripts/tunnel-http-demo.test.mjs`：闭集输入、输出归属/机密与 Compose consumer。
- `(cd server && go test -race ./cmd/starterd)`：DSN transport 正反例与既有启动/auth 配置。
- 新 owned PG 的实际 socket/SCRAM/最小权限/嵌入 starterd 初始化与 HTTP 启动，
  仅用 fresh root、端口、容器/网络和独立凭据，结束保留证据、精确清理自有临时运行资源。
- `bash scripts/verify.sh` + `STARTER_TEST_POSTGRES_DSN`：同源 full 与 PG。
- 受影响现有 tunnel/profile/material/lifecycle/origins/attribution 与 OIDC 回归。
- `git diff --check`、文档链接、exact release verify 和自动 full CI。

本页随实现与实际结果更新；尚未执行的命令不得写为通过。

## 开发反馈与正式验证入口

- 架构与部署说明落在 `docs/starter/tunnel-http-demo.md`，版本化 SVG 同目录 images；
  本地准备入口 `prepare-tunnel-http-demo.mjs` 不启动 Docker/DNS/connector。
- Node 配置/隔离/机密/真实 Compose consumer 7 项通过；与原 tunnel profile、
  mount、lifecycle、public origins 合计 128 项通过。CI/receipt/本地验证接线 87 项通过。
  `go test -race -count=1 ./cmd/starterd` 通过，普通 TCP TLS fail-closed 测试保留。
- 第一轮普通发布构建 `e89913c9` / build `a326b8f2-2c23-4703-8058-bd925207e39f`。
  它仅用于开发反馈，不挪作最终候选同源验收。原失败与私有日志保存在
  `/tmp/shd-8a37/consumer-1..6/`：缺失 RepoDigest（同 digest 正式 pull 后恢复）、
  宿主 release 0775 与 Agent bundle 的严格目录检查、Node fetch 未实际传递 Host、
  改密撤销旧会话、Docker internal-only bridge 未发布 loopback IdP 端口。前述失败
  与环境/harness 分开记录；修复不放宽 bundle/TCP TLS/auth/改密语义。
- 最后一轮开发 consumer-6 passed/cleanup success：socket/SCRAM 错密拒绝、未知
  Host 421、嵌入 UI/真实登录改密后新登录、app Unix socket、PG 无 TCP network、
  HTTP 目标、实际 IdP loopback publication、HTTP 后端下固定 HTTPS issuer、重启
  cluster/account 不变。之后新增发布文件自有复制与哈希校验，最终候选需重新验证。
- 正式 consumer：`node scripts/verify-tunnel-http-demo.mjs --artifact <exact-final-release>
  --out <fresh-private-report>`，已接入 preview-manager CI，只有有限 result.json 上传。
  它明确 `publicCloudflare=not-run` 与 `realThreeRPOIDC=not-run`，不得作为真实公网三 RP 通过。
- 最终 full 预备环境：`/tmp/hdv-4c91`，task `hdv-4c91`、owned PG16 container
  `hdvpg-4c91` / volume `hdvpgd-4c91`、端口 42400、slots `[42301,42303]`；
  端口起点 bind-free，DSN 仅在 0600 私有文件。结束精确清理本次资源、保留 report。
- 当前 host 观察到 IPv4 forwarding disabled，未更改 sysctl/Docker/代理/网络配置。
  这属于 Docker 容器公网 egress 的部署前提；真实 WSS/public issuer 出网与公网切换
  仍须明确检查，不能据本机 consumer 成功推断已满足。
- `645812f5` 首次完整 verify 在 module-install 固定 wiring pin 失败：新增 socket
  transport 后 `server/cmd/starterd/config.go` 的新 SHA 为 `4f3b4047...259c5`，旧
  installer/fixture 仍持 `7b2140fb...99925`。现同步受审固定 digest 和精确 fixture
  副本，不改为动态接受；原两项 module-install 测试通过。原完整失败日志保留，
  集中修复后重新固定 HEAD 执行完整门禁，不挪用此前已过阶段。

## 独立审查收敛（Standards / Spec）

- Standards：固定 Unix DSN、socket/secret/角色隔离、发布复制和 exact cleanup 审查
  无代码 finding；新增私有 curl 文档存在环境代理泄露路径 P1。现所有私有调用明确
  `curl -q --noproxy '*'`（包括改密、provider 和 IdP 管理），真实 loopback proxy/
  target canary 对照证明继承代理会收到合成 secret、显式 no-proxy 不会；Node 8/8。
  独立复核确认 P1 关闭，未改 host proxy。
- Spec：首次 A/B 配置早于隧道准入的运维顺序 P2 已关闭。文档先 control bootstrap/
  Agent/target，再通过可执行的私有真实 HTTP API 完成 A/B 登录、改密、新登录、
  provider test/save；随后登记精确回调并浏览器验收。明确 public gateway 过滤
  x-token，不伪造目标 token 透传。Keycloak 查询精确 clientId、恰好一项后仅 PUT
  返回的 client UUID，不向 collection PUT。独立复核确认 Spec finding 全关闭。
- Keycloak arbitrary UID 实验：同一 pinned image、network none、cap-drop ALL/NNP，
  `1001:1001` 的 build 权限失败，`1001:0` 通过。实现沿用原 fixture 的非 root
  owner UID + 容器内 image GID0，明确 dev-file；其余 runtime 仍 owner UID/GID。
  不授 capability、host root 或跨组件挂载。CI 必须重新验证最终 head。
- `74294247` 完整本地 backend（真实 PG/race）通过，随后 e2e-dev-suites 在
  fixture-prepare 零 case 阶段失败：本任务只预检了 423xx，漏将空 registry 默认
  `[31601,31602]` 配置为预检 slots，碰到既有 listener。`registry.instances=[]`，
  无 allocation/产品 case；未停既有 listener。失败日志保留，原专用 PG/volume 已
  精确删除。最终使用新短 root、新 PG，在空 registry 的 manager lock 内先配置
  bind-free slots，再固定 HEAD 完整运行，不能将旧阶段绿挪作最终结果。

剩余运行时验收状态以本任务 PR 的 exact HEAD/实际 CI 和私有报告为准；此文档不预写通过。

## 运行时发现：公网 IPv4 socket 策略适配（实施前补充）

用户要求继续部署后，`3a13e615` 的新本地三个 PG/socket 应用及 Keycloak 已启动，
真实登录/强制改密/租户与角色治理完成；旧数据保留。临时 ingress 仅增加新 realm，
保留所有旧规则。三个 RP 的首个 provider test 在 control 处以
`issuer_unreachable` 拒绝，未保存 provider。有界续接仍失败，不能以普通 HTTPS
请求成功代替受保护 SDK 成功。现已恢复原 ingress 的精确配置/argv，并验证 ready；
新本地环境保留用于红→绿反馈，没有注册假 Agent 或直接写 provider/身份 SQL。

同 Go1.27.2、同 app-control 网络命名空间的真实 safeurl 传输层诊断返回
`safeurl.AllowedIPError`。确定性离线对照进一步证明：将原 socket blocklist 的
`::ffff:0:0/96` 交给 `net.ParseCIDR`，库得到的 `net.IPNet` 是 `0.0.0.0/0`，
误拦 `8.8.8.8` 与实际 Cloudflare IPv4。外层 `netip.Addr.Unmap` 的 policy 则
正确判断这些公网地址；原 CI private-target fixtures 无法发现这个默认公网适配缺口。
证据保存在新 owned root 的私有 `reports/`，原 `3a13e615` 全绿事实不改写。

本次范围仅修正 netip policy 到 safeurl socket CIDR 的表示适配，并补正确共享
configuration seam 的确定性回归；保留成熟库实际 socket 检查。外层完整 blocklist、
IPv4/IPv6 私网/回环/链路本地/metadata/保留地址拒绝、DNS 重绑定 socket 校验、
无环境代理/重定向、HTTPS/证书/主机名验证和所有超时/响应上限不变。不通过私网
白名单、固定 Cloudflare IP、禁用 IPv6 或 TLS 校验解决公网误拒绝。

新增 AC9：库实际消费的 CIDR 配置不把 canonical 公网 IPv4 扩成 deny-all；
mapped 公网 IPv4按相同公网 IPv4 处理，mapped 私网与保留地址仍拒绝；现有真实
socket deny/TLS/redirect/response-bound 回归保留。用实际 RP provider test/save 与
后续三 RP 旅程证明运行时反馈，不将外部网络暂时通过当作根因证明。

权限矩阵同上、Schema0/依赖0，不改身份、角色、DB grants、迁移或 callback 合同。
开发先执行 `go test -race -count=1 ./internal/starter/oidchttp ./internal/starter/oidcclient
./internal/starter/providers ./internal/starter/oidcauth ./internal/starter/identityhttp`，
记录同一确定性新用例的红→绿；集中复核后冻结新 SHA，再运行完整 verify.sh、
新 disposable PG、实际 ordinary artifact/HTTP consumer、完整自动 CI/starter-gate。
新运行时仅使用新验证源/制品；旧代码/失败证据/数据/原 ingress 保留。

开发反馈：同一新用例先在未修配置下红（真实 safeurl Config 把多个公网 IPv4
判入 `0.0.0.0/0`），修复后 `oidchttp` 全包及 `oidcclient/providers/oidcauth/
identityhttp` 的 `-race -count=1` 通过。新增实际 DialContext 拒绝 canonical/
mapped loopback 的反馈；测试不访问公网、不使用 private-target 例外掩盖默认策略。
原入口已按原配置 SHA 与完整 argv 恢复于新受管终端，ready200；原/new数据库
均保留。新 SHA 的完整 local/CI 与实际 provider 红→绿尚待后续执行，不预写通过。

## AC10 — Agent 显式公开根证书 bundle

`a76bb190` 的 full local（17 stages/60 cases）与 full CI `50605271844`
均通过；实际 provider test/save 3/3、公网8项入口检查通过。真实两台 Agent
均完成正常注册（generation2），但 `run` 以固定 `invalid edge configuration`
退出。现有 `runtimeMetadata` 要求绝对 `CAFile` 并将确切 trust bundle 哈希
纳入 hello；注册路径接受空值，故原 exporter 的空 `caFile` 未被注册覆盖发现。
原失败、已成功凭据及配置原字节保存在 owned root 私有报告，不重注册凑绿。

本次最小范围：exporter 将 `caFile` 指向已经只读挂载、受 ordinary manifest
校验的 `/release/ca-certificates.crt`；这是同一系统公开根证书 bundle，
不是创建内部 CA/leaf。不修改 Agent metadata、TLS、配置哈希、ACL、准入或重试；
不添加证书生产者、SQL、依赖或权限。权限矩阵及 Schema0 同上。

新增验收 AC10：导出的 register/run 共用正确绝对公开 bundle，匹配同一只读
release mount/SSL_CERT_FILE，不生成或依赖私有 CA。先用 exporter 回归留红再修；
真实已有凭据保持 agentId/generation/secret 不变，经正常 run/status/verify 验证
上线和 HTTP 目标。运行时只修正这一个已诊断配置项，更新 owner 哈希并留原值；
最终冻结新 SHA 后仍运行完整本地/new owned PG/full CI，不挪用 a76 的绿色结果。

验证命令：`node --test scripts/tunnel-http-demo.test.mjs`、相关 preview/tunnel
Node 回归、`bash scripts/verify.sh`（新独占 PG）、同源 ordinary artifact verifier、
真实 HTTP consumer 与 owned 公网三 RP/Agent 旅程；保留所有失败与源/driver/制品区分。

## AC11–AC14 — 显式 OIDC 出站代理（实施前集中记录）

`c205dfbd` 的实际原生登录已到达 IdP，应用仍拒绝。隔离的正常认证组合复现中，
token 响应完整、JWKS 和 ID token 校验通过，随后 introspection 已写请求但在
3 秒响应头边界超时。原先一条 callback-rejected 日志不能区分这些阶段；私有
Go overlay 保留原错误与认证规则，仅给出了该次复现的有限阶段证据，不反推所有历史失败。
同一固定 JS 的直连/代理/直连对照为两次 30 秒不完整、代理 5 秒完整；浏览器代理
只影响前端，现有服务端 `Proxy:nil` 明确不读取继承的环境代理。

范围：部署策略增加可选 `ssrf.egressProxy`；只接受规范的本机/私网 IPv4、显式端口的
无凭据 HTTP CONNECT 代理地址。在线 provider/请求不能指定代理，缺省仍直连。
Demo 生成器通过可选 `oidcEgressProxy` 输出该策略，不复制系统环境代理或具体主机地址。
不增加 SOCKS/代理认证、通用转发器、重试、超时放宽、后台 worker、SQL/迁移/权限键。

- AC11：默认策略哈希/直连行为兼容；未知/非规范/公网/域名/携带凭据或路径的代理配置
  在启动或生成前拒绝，错误固定且不泄露输入。
- AC12：目标 URL、全部解析地址和实际 CONNECT 目的仍受现有 SSRF 规则约束；二次
  解析若重绑定到私网或包含非法地址，在连接代理前拒绝。CONNECT 使用已验证的字面 IP，
  原 Host 与 TLS ServerName 保留，不把目标 DNS 委托给代理，也不关闭证书/主机名验证。
- AC13：真实 CONNECT + 正常可信 TLS 的集成回归验证 SNI、Host、目的 IP、原始
  请求不被改写/不向代理发送目标认证信息；拒绝 DNS 重绑定、混合非法地址、错误证书、
  代理拒绝与环境代理替代。保留 5 秒总预算、3 秒 TLS/响应头、响应上限和连接数。
- AC14：受控的同命名空间实际端点对照先证明显式路径可用；冻结候选后完整 local/PG/
  ordinary consumer/full CI/独立 review，最后实际新 Demo 原生三 RP。代理成功不改写旧
  直连失败；任何诊断构建、普通制品及公网验收结果分别绑定。

权限矩阵补充：仅部署 owner 选择可信的同机/私网代理；代理可见 CONNECT 目的 IP、
端口及 TLS 元数据（可含 SNI），认证与 token 数据仍在原主机名 TLS 内。应用身份、租户/owner、
IdP client/nonce/签名/introspection、审计与设备规则不变；Schema0/依赖0。
验证：Go `oidchttp/oidcclient/providers/oidcauth/identityhttp` race、真实 CONNECT/SNI/
重绑定/脱敏、Demo Node 白名单回归；在集中修复后选择一次完整 `verify.sh` 与 full CI。

## AC15–AC17 — 独立 Agent WSS 出口（实施前记录）

`b9796144` 已通过同源 local17/17、E2E60/60、full CI50640177149/starter-gate，
且实际公网原生 control 登录完成换码、Verify、introspection、会话及 `/me`200；
未隐式获得租户。独立 Agent 准入首次在2秒返回 `target_http_unavailable`：目标
收到真实 HEAD 并0.2ms 返回200，但请求已接近2秒窗口。Agent 本地诊断87ms/200，
一次只读 WSS diagnostics 仍2022ms/503。原失败保留，不扩大准入时限或重复准入凑绿。

新增范围仅为 Agent 运行时可选 `tunnelProxy`、Demo 可选 `agentTunnelProxy`。
复用同一封闭本机/私网IPv4无凭据HTTP代理地址解析；不继承环境、不代理本地目标、
不改 enrollment/本地 diagnose、ACL、凭据、WSS TLS/主机名、协议/ack 或重连预算。
代理提供 CONNECT 到配置的 control authority；control URL 仍为 owner 的固定 HTTPS
配置，校验及原 TLS trust 不变。此字段只控制 WSS 路由，不能授予目标权限或身份。
不修改全局网络、connector 协议、DNS、TLS 校验、2秒准入、数据库/迁移/依赖。

- AC15：缺省配置序列化与安全 digest 保持；非空代理进入真实 hello/本地 relocation
  安全 digest。未知/非规范/公网/域名/凭据/路径代理在解析/启动前拒绝；无环境替代。
- AC16：真实 CONNECT + TLS + WebSocket/hello/ack 验证原控制台主机及 bearer 仅在
  TLS 内到达，代理不见 bearer；坏证书/代理拒绝/取消保持失败，既有身份和目标 ACL 不变。
- AC17：新 ordinary artifact 在同 owned 数据/原 generation2 凭据上做一次有界 WSS
  路径对照，分别记录 driver/source/build/config 和第一次失败；不预先声称代理改善。
  集中源码审查、定向 race/Node、最终同 HEAD local/PG/full CI、实际三RP验收仍必须。

权限矩阵：部署 owner 选择可信出口；Agent 仅对自己的既有 controlURL 连接，目标仍
由原 ACL 决定，代理可见 control authority/TLS 元数据但不能改变 TLS 身份。Schema0、
权限键0、依赖0；默认 enrollment/diagnose/下载配置保持原合同。所有 b979 绿色与真实
control 回调证据独立保留，不挪作后续源验收。先恢复原公网入口并保留新 Demo 数据。

## AC18–AC20 — 固定前端资源的传输表示（实施前记录）

C33 保持冻结，完整 local 已 exit0，独立 CI 50648516310 尚在自然收尾；新切片在
C33 的独立子 worktree 开发，不把后续源码写入 C33 的验收。实际公网 control
原生 callback 与 Agent A/B 正常准入已经通过，三 RP UI 首次失败于 A 的主 JS
加载，不能认领三 RP 完成。固定 1,374,412 字节 JS 的原文路径测量有 30 秒未收齐、
持续推进至第29.2秒1,310,720字节且前缀完全一致，以及26.1秒完整结束并全哈希匹配。
这证明本次是明显慢传且存在完整传输，不证明公网/credit 的唯一根因。只读33次
Linux SOCK_DIAG 观测无本地 CONNECT TCP 重传、sndbuf/rwnd-limited 累积；不外推
代理之后的网络。原失败与每次不同观测目的、预算和制品归属独立保留。

范围：仅 `webui` 已枚举、受信的固定 JS/CSS，在注册路由时由 Go 标准库预生成
可复用 gzip 表示，按 Accept-Encoding 选择，减少公网/WSS 必须传送的静态字节。
不改 JS/CSS 内容、构建 asset hash、HTML、认证/API/用户数据；不新增全局压缩中间件、
secret 混合压缩、依赖、SQL、权限键、buffer/credit/队列/超时/connector 协议或网络配置。
这是一项静态传输优化，不把它称为已定位/修复历史 WSS 流控根因。

- AC18：有利的固定 JS/CSS 支持 gzip；解码后与原始受信文件逐字节一致；
  不接受/显式禁用 gzip 的客户端收到原文；质量权重、大小写、通配符、多行和
  重复显式禁用有测试。两种表示均不可接受时406，不发送不被接受的表示。
- AC19：Vary: Accept-Encoding、原 MIME/CSP/cache 合同及当前枚举404边界保持；
  Content-Length 对应所选表示，HEAD 与 GET 表示头相同且无正文。HTML/API/图片/
  字体/文本不进入压缩；预生成表示不受 Cookie/query/身份输入影响。
- AC20：先在实际 webui HTTP 入口留红，再验证 gzip/identity 同源字节、HEAD、
  拒绝与隔离回归；独立源码 review。集中冻结新 SHA 后完整 local/owned PG/full CI/
  ordinary artifact verifier + HTTP consumer；实际新 Demo 固定大资源与三 RP
  原生浏览器仍须真实验证，不能以压缩比/单资源成功替代登录和权限验收。

权限矩阵：固定静态资源仍按原公开枚举供所有客户端读取；动态业务的身份/租户/
owner/角色/会话/introspection/设备/目标准入及审计完全不变。Schema0/权限0/依赖0。
验证命令：`go test -race -count=1 ./internal/starter/webui`，受影响 startup/runtime
回归、原 fixed-WSS 大正文正确性回归，`bash scripts/verify.sh`（全新 owned PG）、
最终 exact HEAD 自动 full CI/starter-gate 与受控普通制品的真实浏览器旅程。
标准协商依据 RFC9110 §12.5.3；只改变固定资源 HTTP 表示，不改变加密或身份边界。

## AC21–AC23 — Starter 共享静态依赖的请求突发（实施前记录）

D16 ordinary 的压缩传输已真实完整通过；focused 原生 control→A 诊断进一步记录了
A callback302、固定 `#/starter` 落点及 RP Cookie 签发。随后主 JS/CSS 完成，工作台
有14个静态依赖，其中12个在2ms内发起；两个小 JS先收到503，才出现浏览器
`ERR_ABORTED`。同刻网关现有事件为 `edge_admission:gateway_deadline` 和
`fence_authorization.control_session:gateway_control_identity_unavailable`，
`authorization_context=deadline`。这是公网 IdP 延迟下，请求突发竞争现有2秒准入/
新鲜 fence 与8个 per-site slot的实际边界；不把先前status0或parent_cancelled
单独当作根因，也不称回调、Cookie或gzip失效。

D16源码及正在运行的最终门禁保留不改；该改动在其独立子worktree开发，集中
反馈收敛前不启动下一批完整门禁。D16本地第一次完整命令在backend遇到测试环境
DSN格式错误（初始GORM可读，但派生peer测试需要URL）；原日志保留。仅临时env改成
文档的URL后四个最小复现通过，一次有界环境恢复完整重试通过16阶段后在generated固定300秒预算失败；workorders CRUD/roles与前7个query已通过、第8个query开始后被总预算终止，未证明单query死锁；保留原始事件且不扩预算、不自动重跑。不是新源码修复。

新增范围仅Vite8/Rolldown发布分包：把本应用共享的启动/状态/权限/布局/组件依赖
归为少量共享chunk，保留业务页面的动态路由切分及vendor边界。用真实production
build的公开output图检查必需JS依赖闭包、编码大小和入口；不只测配置字符串。
不做全局单一巨大bundle，不改变框架、代码身份、路由/权限、API调用语义或现有依赖版本。测试显式声明锁中既有PostCSS 8.5.34为devDependency，使用其公开解析API；无新增运行时依赖或版本升级。
不新增ETag/缓存策略、IdP结果缓存、客户端认证/业务重试或网关白名单，不调整
2秒准入/实时introspection/fence/lease、8个slot、socket/credit/队列/buffer或TLS/代理。

- AC21：真实发布图中路由入口的必需JS闭包不超过4个，请求数留出CSS和bootstrap API
  的余量；保留业务页面分割，不把全部路由拉进入口。记录前后实际文件/闭包数、
  最大及总gzip字节；改变执行顺序或产生循环初始化时必须通过检查，不能忽略告警凑绿。
- AC22：实际匿名页面加载无提前业务/租户API或业务写入；登录/空间/角色/权限/导航/
  logout状态逻辑不变。真实构建回归先在D16留红再修；state/lint/build与既有浏览器
  覆盖保持，不降低断言或增长预算。性能指导优先有限共享分组，保留懒加载的业务页。
  f265开发检查发现分包会重排全局CSS（14个选择器序列不同），该普通开发制品保留、
  未部署。追加同源码的真实默认分包/新分包CSS对照，原逐字节断言先留红。样式归组后
  同一选择器/条件内的声明和值/优先级顺序已一致，独立组件块仍会重排，因此将
  不必要的文件字节相等改为公开PostCSS AST的声明多重集、同选择器覆盖顺序及
  at-rule定义/层声明顺序一致。它须继续拒绝原14项真实差异；跨选择器的级联
  不能仅凭AST认领等价，另须真实production light/dark及页面几何验证。
  CSS本已全局合并，不把样式模块当作提前加载的业务页面脚本。
- AC23：新ordinary同源制品在原owned Demo保留全部数据/角色/provider/realm与
  generation2凭据，原时限一次focused control→A SSO验证实际峰值请求、可用工作台、
  `/me`200、必要资源完成及无对应准入/fence失败。成功后才继续真实三RP与完整
  local/new owned PG/full CI/普通制品consumer/独立源码审查。失败分类并停止，
  不把低请求数本身当作最终通过，不把D16或C33绿色挪用。

权限矩阵/Schema/生产依赖：0变更；仅测试显式声明既有锁定PostCSS。只组织原已公开固定资源，所有网关请求仍完整
实时校验，业务仍依据原身份和DB动作。保护全部旧/共享/主人验分配与父dirty worktree。
验证：`node --test scripts/static-request-graph.test.mjs`（web目录，真实Vite build）、
`pnpm run test:state`、`pnpm run lint:starter`、`pnpm run build`，实际产物及匿名/原生
focused浏览器；收敛后的完整门禁入口及矩阵与前述相同。

## AC24–AC26 — 统一退出的连接发起人与资源 owner（实施前记录）

b5 普通制品的 focused control→A 已通过（峰值6、工作台可用、/me200、对应网关
窗口无准入/fence失败）。真实三RP随后完成三端JIT/显式授权、A写/B403、本地退出与
SSO返回，首次统一退出POST则RP200而网关503，原失败与新成员授权回执保留。
只读DB证明同租户、路由版本/host匹配且未过期，但连接发起人的gateway session
owner与管理员创建的Application owner不同。现有Record误要求两者相等，Verify/
Consume同样按发起人owner查应用；普通正常connect权限已支持此合法租户内委托。

范围：仅修正已授权、可信broker-bound统一退出pending的两个不同归属。gateway
session hash继续绑定原发起人及其不可变会话记录；pending现有owner_id明确绑定
Application资源owner，Record用可信当前Application校验，Verify/Consume都以该
资源owner匹配pending。旧成功pending必为同owner，因而无需历史数据改写或迁移。
不添加匿名路径、不重放外部token、不跳过IdP校验/当前授权/fence/device/target，
不改变业务tenant/owner权限、schema/grants、状态时限/单次消费或正常logout合同。

- AC24：真实服务Launch/ConsumeEntry/AuthorizeGateway先证明bob在同租户获明确
  tenant级connect授权后能连接alice应用，未授权及其他主体通过普通
  AuthorizeGateway使用该cookie仍拒绝；固定callback仍按原cookie+单次state联合
  能力授权，不声称重新认证当前浏览器操作者；
  可信RP200 observer在旧代码先红，修后可record/verify/consume，不依赖平行计数模型。
- AC25：pending同时绑定原gateway session hash与实际Application owner；其他会话/
  host/tenant、伪造Application owner、资源owner漂移、路由/停用/过期/重放继续拒绝。
  SQLite与全新owned PG race验证；不把发起人当成资源owner，也不放宽业务访问。
- AC26：冻结修复新源并独立review；新普通制品保留原数据/角色/现有成员/凭据后，
  先验证此前失败的委托连接统一退出边界，再按同源实际三RP与完整local/PG/full CI/
  artifact consumer矩阵收口。新full需另登记新SHA，不启动已预备的b5 full计划。
  不自动重跑b5旧case凑绿，不抹历史503；后续成员必须按已有明确回执与live值重核。

权限矩阵：普通角色仍须现有read依赖+connect及成员硬上限；只有已经由网关正常
授权/转发到绑定app的精确POST响应能建立pending，callback仍需原有效gateway
cookie、固定query、服务端一次性state、设备与target/fence。Schema0/权限键0/
依赖0；不改已有迁移字节。验证：新增delegated-owner真实服务/observer红绿，
全部logout/pending/gateway定向race与真实PG、broad受影响Go；其余最终矩阵同前。

## AC27–AC28 — 原撤权 case 的失败留痕（实施前记录）

946 普通制品的真实公网三RP旅程15步通过；本地full17阶段、60开发case及三个
生成模块全部通过。CI50665388959自然失败：backend runner在checkout时失联，
零Go测试；tunnel-oidc为11通过/1失败，account case没有浏览器报告，原错误缺失。
同一CI普通制品在新owned环境仅一次原account case通过（两侧先持续在线35秒，
再按原10秒撤权要求通过、cleanup成功），不能反推旧CI原因或认领其已修复。

范围仅为测试失败保留：七个原撤权case复用既有runReportedCase，保留首个错误，
report失败仍关闭browser；原登录/seed/撤权步骤与断言不变。复用既有checkpoint
记录固定login/seed阶段及a/b创建、注册、连接、准入、完成边界，并在原CI有限
artifact中保留tunnel-browser-progress.json。不上报raw错误/URL/cookie/token/材料，
不新建生产observer、通用日志框架或失败重试。不声称解决旧CI未知根因。

- AC27：通过实际spec注册和case回调的回归，注入body与report/close同时失败，
  证明原首错不被覆盖、close恰好一次；旧入口先红，复用既有runner后绿。
- AC28：阶段记录在工作前落盘，来源/build绑定保持；worker提前终止时仅保留已
  观察阶段，不伪造case成功或后续步骤。所有原12case/原预算/零重试保持。

权限矩阵/Schema/依赖：0变化。仅新owned测试环境，主Demo与旧/共享/父dirty受保护。
验证：node --test scripts/tunnel-attribution.test.mjs、既有CI wiring/证据测试、
真实原account case一次同源反馈；集中review后再登记最终固定源完整local/PG/CI，
不重跑旧失败CI、不将局部通过替换旧红。CI基础设施失败与case未知分别保留。

## AC29–AC33 — 延迟 Sync 的因果边界与资源清理（实施前记录）

1298 的完整 local/CI 结果保留；后续 B 稳定列表检查观察到 active session 内
stream_read/sync_removed。真实 WSS 确定性诊断已红：Agent 在 CONNECT 前采集的
空 Sync，延迟送达后误删更新的 HTTP stream，完整响应失败。本修复不反推所有历史
公网失败根因。新 worktree 自 origin/main 76263e82 创建并正常合入原已审候选。

范围：单向 Agent→controller Sync 的现有 connID header 改为非负因果水位，
原 ID payload 和容量不变；快照在 session 锁内同时读取最高成功 admitted ID 与
活动 ID，删除仅限水位以内的缺失项，完整验证后才原子变更。保持唯一串行 Sync
producer。wire protocol/发布准入 metadata 明确升为 2，旧新两向拒绝，无降级；
credential 的 starter-tunnel/1 hash domain 不变，不换凭据/数据。

- AC29：真实 WSS 延迟空快照与实际 socket Sync 回归先红后绿，新 CONNECT 保留、
  完整 HTTP200/精确 body；真正 stale 仍清理，存活 sibling 不受影响。
- AC30：水位不来自 nextConnID 初始哨兵或当前活动 max；最后 stream 关闭后保留，
  admission 失败不推进。zero/equal/advance 合法；未来/回退/负值/越界/坏 payload
  整帧拒绝且无部分删除，Agent 拒绝反向 Sync；CONNECT/Sync 交错及 Close 保持。
- AC31：controller/Agent 握手、agentmeta/release/artifact/fixture/provenance 消费者
  同步 wire2；凭据域与窗口/queue/socket/deadline/fence/auth/schema/grants 不变。
- AC32：固定新源，nested race/vet、受影响主模块/Node/provenance 后独立审查，
  最终 exact HEAD 完整 local + disposable PG + full CI + ordinary consumer；再以
  正常明确准入流程协调 controller/两 Agent 更新，保留数据/凭据并验证 B 稳定列表。
  当前 PR74 merge hold，不挪用1298旧绿；授权允许最终绿且review通过后合并。
- AC33：用户授权清理不用资源；先核 exact owner/inventory/consumer，清理独占
  disposable scratch 和确实不用的 runtime。当前 HTTP18290/FAA 服务及数据保留、
  先准备迁移；retired-stopped 的数据/证据/provenance 保留，不绕过终态 guard
  强删容器/网络，不 prune 共享缓存/镜像，不动 private/shared/父 dirty worktree。

权限矩阵：无新增身份/权限；正常 gateway/principal/connect/device/target/fence 全保留。
Schema0/新依赖0。源码变更不直接发布至运行 Demo；协议升级须双端同版并正常批准。
验证入口：nested go test -race -count=1 ./...、go vet ./...；主模块 tunnel/edge
定向 race；受影响 Node artifact/lifecycle/preview 测试；verify-tunnel-provenance.py；
最终 bash scripts/verify.sh + STARTER_TEST_POSTGRES_DSN 专项 + 完整 CI。浏览器与
Docker 网络生命周期串行；不自动重跑业务写入或旧失败。
