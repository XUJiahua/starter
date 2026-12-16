# 012 P6 · 固定 SDK 后通道

从 origin/main `c2f1f02b3d9d1d75788148fe01d9f1a66cdc1560` 建分支，快进到
integrationBase [PR #64](https://github.com/XUJiahua/starter/pull/64)
`36e3b1854ab27b77f78382194111aa22b10bfe78`。复用其固定 TLS、安全拨号、绑定约定
和测试 fixture。只读 RealmTransport 仍只接受两个 GET。无 PR #61 或 P5 产品代码依赖。

012 §6.1 的实际路径为 oidcauth.Start/Callback、AuthenticateReference 与 refresh
→ providers.Runtime → oidcclient → OAuth2、go-oidc、ZITADEL → 固定 HTTPS IdP。
主线已有 state/nonce/S256、token 验证、逐请求 introspection、续期租约/CAS 及异常撤销。
通用 oidchttp 网络策略缺少固定 SDK 动作、client、回调和调用归属限制。
唯一新装配入口为 `oidchttp.Policy.OpenBackchannel`，返回的能力只交给一个 SDK 实例。仅在自有
fixture 的独立 providers.Service 装配专用传输，保留主线构造、登录及授权行为。

|主体|准入和凭据归属|限制|
|---|---|---|
|受信部署|显式批准单一 caller、部署、client、专用随机能力密钥摘要、issuer、地址、CA、回调和模式|配置不从请求解析；只读预检配置不能打开后通道|
|应用 SDK|每实例绑定一个获批调用者，专用能力凭证只在进程内装配时核查。应用 vault 持有独立 client secret，SDK 用 Basic|连接器只留摘要。传输期间可见认证材料，进程属于可信边界。不得记录原文或转给别的 client|
|浏览器、非匹配调用者|无|无入口、无可选目标或通用代理。网络来源认证与跨进程分发未交付|

1. AC51/55/57 子集。固定 HTTPS、CA/SNI、地址及 Realm，回调仅允许 HTTPS 下的
   `/api/starter/auth/oidc/<provider-uuid>/callback`。只允许 GET certs、固定回调和 PKCE 的
   POST code 换码，以及按批准模式二选一的 introspection 或 refresh。拒绝错密钥、错 client、
   非规范表单、错路径、额外字段、管理动作、跳转、超限或取消的请求。
2. AC58 子集。每实例单一在途，拒绝排队，5 秒请求总时限；表单 ≤16 KiB，响应 ≤1 MiB，
   响应头 ≤32 KiB。Close 取消并等待在途操作，拒绝迟到成功及再次准入。
3. AC55/59/60 子集。自有合成 OP 以原应用流程验证 code、签名和逐次检查。无 introspection 的
   独立 fixture 才测 refresh，轮换成功后模拟上游已处理但响应丢失，观察一次请求、旧会话撤销、
   再用旧会话零请求、显式新登录恢复。不把无端点模式用于 Keycloak 降级。
4. 首次反馈核对 OP 动作计数、TLS Host/SNI、回调和会话结果。若不符先定位 SDK 编码及实际调用，
   不放宽校验或重试。限自有回环动态端口、一次性数据库与合成身份，按 owner 清理。

首次实测在换码后识别到 go-oidc 读取 JWKS 必带的 `Cache-Control: no-cache`，
仅该 GET 允许此固定头。一次真实 SDK 回调和两次会话认证共换码 1 次、
读取公钥 1 次、introspection 3 次。独立 refresh fixture 在第二次轮换由 OP 处理后
丢弃响应，原会话随即撤销，旧会话再用不发请求，显式新登录仍绑定原账号。
取消测试只在读完请求后阻塞响应，使 HTTP/1 服务端可观测对端断开。

无生产 profile、配置入口、路由、表单代理、用户密码采集、schema、迁移或权限变化。
合成 OP 的前通道仅在测试内存执行，预置合成提供方记录不证明在线配置交付。真实网络隔离
(AC54)、OTP 终端渠道 (AC56)、P4 人类来源绑定及同入口 SSO (AC61) 仍阻塞。完整依赖
P3 + P4 → P5 → P6 不变。未交付跨进程认证、真实 KC 受限交互或 P7。

定向用 `cd server && go test -race -count=1 ./internal/starter/{oidchttp,oidcauth,tunnel/edge/oidcconnector}`。
按认证传输风险，干净最终 HEAD 用独占 PG 跑 `bash scripts/verify.sh`、
`python3 scripts/verify-snapshot-mutant.py --out "$P/mutant-$SHA"`、
`node scripts/test-e2e.mjs --suite oidc --source "$SHA"`、`node scripts/preview-cleanup.mjs`，
并核全量 CI、starter-gate 和独立源码复核。
