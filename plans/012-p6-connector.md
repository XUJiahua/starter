# 012 P6 基础切片 · 固定 Realm 的只读预检

integrationBase 为 origin/main `c2f1f02b3d9d1d75788148fe01d9f1a66cdc1560`。
012 §6.1–6.2 的产品依赖仍为 P3 + P4 → P5 → P6。本次只从 main 的
oidchttp / oidcclient → Agent 独立包 → 自有合成 HTTPS IdP 做进程内预检，
不堆叠 PR #61、#62、#63，不改变已有 SDK 登录路径或启用任何 profile。

## 范围与权限

|主体|允许|拒绝|
|---|---|---|
|受信部署装配方|显式批准一个 caller、专用随机密钥摘要、部署、client、业务 Realm、精确 IP/端口、CA 和策略|默认关闭、开发策略、未批准地址、master、通配符|
|匹配全部绑定及专用密钥的进程内调用者|触发一次固定预检，只收成功或有限错误|自选 URL、方法、头、正文、重定向、代理、管理和凭据操作|
|浏览器、外部请求、其他调用者|无|无网络入口，无基于 Host、用户、设备或角色的隐式授权|

密钥是独立的 32 字节随机能力凭证，由装配方分发。它不充当用户凭据、client
secret 或网络来源认证。预检不证明 client 在 IdP 已注册。无 schema、迁移、种子、
生产配置、路由、日志、持久状态或 UI 变化。

## 验收与诊断

1. AC51/53/57 子集。未启用、错调用者/密钥/部署/client、非规范 issuer 或策略不允许时零请求。
2. AC55/57 子集。只允许该 issuer 的 discovery 和 certs 两次 HTTPS GET。
   核对真实 Host、SNI、CA、原 issuer、固定 Realm 各端点和公开签名密钥。
   错 CA/主机、重定向、错位端点、非公开密钥或超限响应均失败关闭，错误不带原文。
3. AC58/59 子集。每个实例最多一个在途调用，无排队。总时限 5 秒，每响应至多
   1 MiB，响应头最多 32 KiB。取消、超时、出口失败后需显式再次调用，关闭取消并等待在途结束，
   不重放或接受迟到成功。只使用本测试创建的回环随机端口和临时密钥，测试结束关闭。
4. 首次反馈用合成 IdP 统计真实 TLS 请求的次数、地址和动作。如发生额外请求或失败
   未关闭，按请求阶段核查绑定与传输，不增时限或自动重试。

不验收交互主题/版本、密码、表单、token、callback、jar、来源会话或网络隔离。
P4 共享入口与同入口 SSO (AC61)、无手机/额外安装的 OTP 终端渠道 (AC56) 仍阻塞，
AC54、完整 AC51–62、P5/P6 及 P7 均未交付。公网 P5 不作受限 profile 证据。

定向验证用 `cd server && go test -race -count=1 ./internal/starter/{oidchttp,oidcclient,tunnel/edge/oidcconnector}`。
涉及认证传输，干净固定 HEAD 使用独占一次性 PostgreSQL 跑 `bash scripts/verify.sh`、
`python3 scripts/verify-snapshot-mutant.py --out "$P/mutant-$SHA"`、`node scripts/test-e2e.mjs --suite oidc --source "$SHA"`
和 `node scripts/preview-cleanup.mjs`。记录实际执行、清理、独立复核与完整 CI starter-gate。
