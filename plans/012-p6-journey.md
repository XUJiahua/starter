# 012 P6 单个 RP 的真实浏览器旅程与审查边界

从 origin/main `c2f1f02b3d9d1d75788148fe01d9f1a66cdc1560` 建独立分支。
快进至 [#66](https://github.com/XUJiahua/starter/pull/66)
`e6aacc4efd47d3d528f0c02d8e3751c7c0747d9a`（含 #64、#65），合入
[#63](https://github.com/XUJiahua/starter/pull/63)
`c3192114061ac4164409b61b9b55d6939539ba46`（含 #62 的 KC 26.8.3 和标准登录夹具）。
本地 integrationBase 为 `8a95b29248cdf1e6d7cd996a5aaf5851387cb250`，不含 #61。
012 交付依赖为 P3、P4 → P5 → P6。本轮只按 §4.1、§6.1–6.2 审查单 RP 及登录前负测。体验负责人为任务 lead。
无 schema、授权、生产入口、profile、设备规则或运行时代码变更。

## 真实调用与判定

1. AC51/53/54 前置。全新 Chromium 从 https://control.tunnel.test:8443/#/login
   点击「使用 本任务 Keycloak 登录」。选单个 control RP，不走目标 A/B。
   `web/src/view/login/index.vue` → `identityhttp/auth.go` 的 provider login →
   `oidcauth.Start` → `providers.Runtime` → `oidcclient.AuthorizationURL`。
   假设标准夹具完成配置后隔离 KC，登录会返回 302，浏览器尝试直达授权端点而失败。
   若先返回服务端错误，检查 provider 及发现路径。若收到 KC 页面，则隔离不成立，立即停止。
   不提交表单。仅检查跳转去向、client、精确 callback、scope、code、state、nonce、S256
   是否符合预期，以及是否未触发 callback、未建立 RP 身份。此项只能证实缺口。
2. AC54/55 前置。仅在自有 test allocation 完成标准私有 Realm 初始化后切换网络。
   原 operator 及在线 provider 配置需要直达 KC，初始化与销毁不计入隔离窗口。
   核对 KC 专网只含 KC 和 Agent 侧容器，检查真实存活的同一 IP/端口。
   Chromium 所在容器、front、控制应用与业务应用必须直连失败。Agent 侧核验临时 CA、
   idp.tunnel.test 主机名、SNI 和 TLS，不发认证请求。分别记录网络和浏览器结果。
   先关闭浏览器上下文，再精确恢复本次管理接口，核验 Realm/client 身份并按 allocation 销毁。
3. 待审的正向终点为隔离从启动起成立，同入口完成一个 client 授权、回调、工作台与一次
   受保护请求，逐请求 introspection 生效。裸 JIT 无成员，显式已授权合成人员才有相应范围。
   错误、取消、断线或撤销后无成功身份，下一次显式登录使用全新 flow。
   单个 HTTPS RP 只验证这一条路径。受限 HTTP、共享入口和完整 AC54/61 另行验收。

## 提交早审的信任边界（尚未实施）

| 主体 | 能力、凭据与失败边界 |
| --- | --- |
| 浏览器 | 部署预先固定唯一入口，不按 Host、转发头、查询或联网结果选 profile。首次匿名 flow 只证实浏览器连续性，不能授予用户权限。 |
| 控制 RP | 独立 starter-tunnel-control、原 issuer、精确 /api/starter/auth/oidc/{providerID}/callback、openid profile email、自身 audience。持有独立 client secret 与 SDK 私钥。每次随机 state、nonce、S256 verifier，按部署、入口、client、provider 版本与浏览器一次性 flow 绑定。 |
| 设备与 Agent | 独立 WSS 设备凭证只建通道。应用另用短期 mTLS，固定叶证书与调用者、部署、client、动作和有效代次。按次复核，拒绝过期或撤销的授权。设备、页面参数及网关均不能声明人类身份。 |
| KC 与任务 owner | 固定 26.8.3、keycloak.v2、默认 browser flow、一次性业务 Realm。只有私有初始化和清理持有管理能力。签发私钥不分发，角色密钥分开。业务 connector 无管理权限。 |

- AC55/57。配置发现走 #64 的只读约束，运行时走 #65 的固定 JWKS、code exchange 和
  introspection。#66 只有测试用 WSS 单次 introspection。需要在 `providers/service.go`
  的 Discover 与 Runtime 分别装配受约束的客户端，缓存必须随授权代次失效并关闭。
  `oidcclient.Discover` 在请求前调用 `oidchttp.Policy.CheckURL`，当前由应用本机做
  DNS 和全部地址检查。只换 HTTP transport 仍不能解决隔离启动。需在受审的固定部署中
  保留每个发现端点校验及实际拨号 IP 校验，不能跳过检查。#64 的 Check 尚未接入 Discover。
  `tunnel-environment.mjs` 当前先配置 provider 再准备 Agent，`tunnel-idp-operator.mjs`
  只认自有 public 网卡。全程隔离需要先有已批准的 Agent 通道和独立的私有初始化、销毁路径，
  不能依赖待登录用户先完成注册。配置与管理凭据不得通过业务连接器。
  SDK 在 RP 执行，保留原 issuer、签名、expiry、
  aud/azp、nonce、sub、state 与一次性 code 校验。Agent 终止内层 TLS 时可能短暂接触
  client 认证材料和 token，须明确纳入信任范围，只保留预置摘要，不能声称端到端对 Agent 保密。
  固定地址、CA、SNI 与 hostname，错证书、错目标、错 client 必须拒绝。无代理环境变量、
  自选 URL、CONNECT、管理路由、任意跳转或失败降级。未知交换或续期结果不重放。
- AC53/56/58。当前 302 直接导航到 KC。未来同入口必须单独审查固定主题、授权、静态资源、
  允许的动作、取消和回调的有限清单，未验证项拒绝。精确 Origin、CSRF、方法与类型，
  拒绝 null 来源、未知跳转和跨域资源。仅限组织自有合成测试，新增接触凭据的节点须先审。
  资源仅限固定版本清单内的只读内容。动作须按当前 flow 状态逐项核对，未经验证的动作
  返回明确的管理员处理提示。取消或到期回到原应用登录页，可显式重新开始。
  不接入真实用户。各 client 各 flow 的认证状态和 jar 隔离，与 RP 会话、业务 jar 分离，
  无持久 SSO 容器。初始单在途、flow 最长 300 秒、每操作最多 5 秒、表单 16 KiB、
  响应头 32 KiB、响应 1 MiB、jar 最多 64 项且总计 64 KiB，沿用更严的已有传输预算。
  取消、超时、退出、撤销、关闭或进程终止均终止在途工作并作废临时状态，拒绝迟到回调。
  不记录请求正文、URL、Cookie、密码、OTP、code、token、密钥或原始错误，不采集认证 trace。
- AC52/59/60。只有 `oidcauth.Callback` 验证通过并核对启用状态后才按原 issuer/sub
  建立本地会话。保留本地权限和逐请求检查，断路失败关闭。退出与远端撤销分开验证。
- AC61/62。共享目标入口的 `runtime/tunnel_auth.go` Capture 依赖已验证的 canonical
  人类会话，`tunnel/module.go` 还要 Verify 和 AuthorizeGateway。缺少已验收的来源、部署、
  页面、回调和撤销关联，必须等待 P4。不能用首次匿名 flow 或设备凭证补位。
  `oidcauth.New` 与 #65 SDKApproval 对部署回调要求 HTTPS，现有开发回环例外不适用。
  无手机、无安装的 OTP 渠道未知。错误密码、锁定、更新密码、TOTP 注册和验证需分别实测，
  不继承公网结论。排除联邦、任意主题、恢复邮件、Passkey、P4 会话改动与 P7。

## 验证

本次用私有目录和独占端口运行 `node scripts/preview-setup.mjs --suite tunnel-oidc --json`、
`node scripts/prepare-browser-apt.mjs --from "$SIGNED_INPUT"`、`cd web && corepack pnpm install --frozen-lockfile`。
用原 Environment.up(test, tunnel-oidc) 与 enterTunnelLogin 做一次受控负测，
检查网络成员、固定地址 socket 和导航结果，finally 用 closeRun 核销精确资源。
文档用 `git diff --check` 与引用一致性检查。后续若实现认证或隔离接线，冻结候选后才跑
独占 PostgreSQL 的 `bash scripts/verify.sh`、OIDC、隔离、真实浏览器专项、mutant、
完整 CI 与独立审阅。前序通过记录不移用于新 SHA。

## 首次真实反馈

登录前负测源码 `ffaf8d4981d06f2e22bad990999c451db1e1ae38`，构建
`83e1bd8a-5712-4341-be2f-65fa5decb0ea`。仅此源码实跑。使用原标准夹具和一次性本地
测试脚本，未新增 CI 用例。预检通过，复核已签名的离线 NSS 输入。标准配置阶段已核验
KC 26.8.3、keycloak.v2、临时业务 Realm 和三个独立 client。导航只选 control。

- 隔离窗口内，检查确认 KC 唯一网卡所在内部网络只有 KC 和 agent-a，无 KC 端口发布。
  browser、front、starter-control、starter-a、starter-b、agent-b 对同一数字地址端口
  的原 fixture TCP 测试均未连通。该测试只报告布尔值。agent-a 直连成功，容器内
  OpenSSL 用临时 CA、指定 SNI 和主机名校验通过。没有启动或注册业务 Agent，
  此处证明网络命名空间可达性，未经过 WSS、SDK 后通道或交互连接器。
- Chromium 149.0.7827.55 点击真实按钮，登录返回 302，唯一授权导航在 KC 域名解析处
  报 `net::ERR_NAME_NOT_RESOLVED`。client、回调、scope、response_type=code、
  state 和 nonce 存在且不同、S256 形式均符合预期。浏览器有安全的临时 flow Cookie，
  无 control OIDC 会话 Cookie。KC 响应、KC 表单 POST 和 RP 回调均为零。
  未渲染 KC 主题，未验证密码、授权码交换、签名或登录后权限。
- 浏览器关闭、网络还原和精确销毁分别成功。核验 Realm、三个数据库身份，原 15 容器和
  7 网络已清理，按 manager 查容器、网络、卷均为零。`node scripts/preview-cleanup.mjs`
  返回 success、errors=[]。原管理器按既有合同保留私有夹具材料，禁止上传。
  有限本地收据 negative-result.json 的 SHA-256 为
  `fb7ffdcd93fb897251e017a74c0998cc84c7299f4f7ef415769a53d6ff2b10ab`。

## 早审后的装配增量

本次实现 AC51、54、55、57、58、59 的启动与后通道子集，使用
`node scripts/verify-oidc-isolation.mjs --keycloak`。原无参数模式仍测合成 OP。
不新增 schema、生产开关、用户登录端点或授权。标准部署继续走直接 DNS 与安全拨号。

1. 任务 owner 在私有目录生成一次性测试设备、SDK 证书、独立 client 秘密、KC 服务证书。
   KC 26.8.3 从启动起仅挂内部网络，从本地只读导入临时 business Realm 与单个
   isolation-control client。固定 HTTPS callback 的 UUID 由受信装配预留，未开管理网络。
   本轮不导入人类凭据。无待登录人类参与 WSS 准入。网络只允许 KC 与 agent-a 两个成员。
   六个独立容器用同一数字 IP 做负测，代表角色命名空间，不冒充真实浏览器进程。
2. 复用 #66 实际 connectTunnel、单设备 WSS 和 mTLS 叶证书准入。
   新装配限 oidcisolation 构建。providers.Test → oidcclient.Discover →
   Agent 的 RealmTransport 仅 GET 原 issuer 下的 /.well-known/openid-configuration 与
   /protocol/openid-connect/certs。固定 issuer、auth、token、certs、token/introspect 逐项核对，
   包括元数据角色互换的拒绝。固定地址用原 Policy.RealmTransport 验证，Agent 在真实 socket
   重做 IP、CA 与 SNI 检查。禁止 DTO、Host、query 选择通道，header 不作身份来源。
3. 合成平台管理员只做本地 provider 治理。Test/Save 回执绑定本轮批准与部署，Runtime
   必须匹配同一 provider、版本、authRevision、client、secret 摘要、callback 和发现元数据。
   单次授权在版本变化、停用或关闭时永久退休。原 SDK 经批准的 POST token/introspect
   验证随机无效 token 返回 inactive，拒绝建立人类身份。仅表单编码，16 KiB 请求、32 KiB
   响应头、1 MiB 响应、5 秒单操作、单在途。不得接受任意上游或管理动作。
4. 浏览器清单在本增量为空。浏览器禁止访问此通道。无资源、Location、表单字段、
   Cookie 或认证正文转发，包括密码、OTP、required action。没有中间站代收密码或托管
   KC 浏览器会话。正向 Chromium 工作台、裸 JIT 与最小授权、浏览器绑定和取消仍未验收。
   仅使用 issuer 原生交互才能让用户凭据留在 IdP，现有隔离拓扑不允许浏览器直连。
5. 定向验证原/新增隔离模式、providers/oidchttp/edge 的 race、vet、diff 和清理。
   先看隔离后在线测试是否失败于发现、JWKS、保存或 SDK，只有逐段证据齐全才记通过。
   私有材料按精确归属销毁，公开结果只留阶段、计数、摘要和清理结果。

### 实际接线与开发反馈

`providers.NewIsolatedRealm` 仅在 oidcisolation 构建可见。标准 New 沿用原直接策略。
单次批准只允许本轮新建的 provider 版本 1、authRevision 1，凭据和发现文档需匹配。
固定模式不复用标准客户端缓存。改版或停用后关闭，下一代不能继承原回执和运行时。
这项测试不支持原地重新启用，下一次使用新的独占数据库和新批准。

首次开发实跑已从独立 KC 网络完成在线 Test、Save、Runtime、Start 和一次 inactive
拒绝。加入跨代次 Runtime 负例后再次通过。两次均为开发树，不计固定候选验收。
六个独立 socket 来自控制、应用 A、模拟浏览器网络，以及 starter-b、agent-b、echo-a
命名空间。它们运行测试二进制，未运行实际浏览器或成员应用。错误设备、未获准证书、
错密钥未触发有效业务操作。停用后再用旧 SDK 失败，pending flow 和 session 表计数均为零。
CI 的 tunnel-oidc 作业保存 oidc-realm-result.json，原无参数隔离测试仍在独立 tunnel 作业。
实际全量验收按本次触及认证和资源生命周期选取独占 PG 的 bash scripts/verify.sh、
python3 scripts/verify-snapshot-mutant.py、标准 oidc、两种隔离模式与完整 CI。
