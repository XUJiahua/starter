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
