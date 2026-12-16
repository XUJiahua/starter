# 012 P6 · Agent 隔离验证

从 origin/main `c2f1f02b3d9d1d75788148fe01d9f1a66cdc1560` 建分支，显式快进至
[PR #65](https://github.com/XUJiahua/starter/pull/65) integrationBase
`79a1dd113427ceeddc841206dc0efb98ee12081c`，复用 #64 固定 TLS 和 #65 SDK 后通道。
无 #61 或 P5 产品实现依赖。完整交付仍依赖 P3 + P4 → P5 → P6。

控制应用与网关同进程。原 oidcclient.Introspect → ZITADEL RFC7662 → 内层 mTLS
→ remotedialer WSS → Agent 本地固定处理器 → OpenBackchannel → 独立 HTTPS 合成 OP。
只有测试二进制装配该路径。专用测试设备使用原出站 WSS 和受限本地拨号，不注册业务目标。

|主体|凭据与准入|拒绝|
|---|---|---|
|任务 owner|一次性私有签发，按角色用 stdin 分发，仅可执行文件只读挂载|签发私钥、其他角色私钥、请求正文不得写入公共证据|
|控制应用|唯一 SDK 客户端证书绑定本次部署、调用者和 client，独立合成 secret 与 token|无直连、重试、目标选择、登录或用户授权|
|WSS 设备|独立随机设备凭证只建立当前 WSS，连接器仅本机可达|设备身份无 SDK 准入，不代表用户|
|Agent 连接器|校验 SDK 身份，专属能力和 secret 摘要，仅固定 Realm 单一 introspection|其他动作、伪造身份、错误 secret、撤销后请求不得触达 OP|
|合成 OP|专用 TLS 密钥和独立 client 注册，核对来源、Host、SNI 及合成材料|无用户密码、管理路由或真实账号|

1. AC54 前置。两个受管内部网络，应用、网关、浏览器侧各独立网络命名空间。核对网络 ID、
   地址、无端口发布，并从三处直拨同一存活 OP 的数字 IP 和端口。只接受网络不可达或超时，
   仅 Agent 可直达并正常验证 TLS。失败先查实际网络成员、服务就绪和 socket 类别。
2. AC55/57 子集。原 SDK 的固定 POST 经真实 WSS 到 Agent，合成 OP 核验一次请求。
   错凭据与撤销负测由 OP 计数交叉确认。无环境代理、任意目的地或 TLS 例外。
3. AC58 子集。单在途，沿用 5 秒操作、16 KiB 表单、32 KiB 响应头与 1 MiB 响应上限。
   关闭后不得再出站。原执行和 cleanup 分列，按 manager、allocation 和完整资源 ID 清理。
4. 环境与验收脚本专用，无生产开关、schema、迁移或权限变化。未验证真实浏览器、Keycloak、
   业务设备注册和撤销、交互登录、MFA/OTP、P4 来源会话或 AC61。不得据此启用受限 profile。

定向用 `node scripts/verify-oidc-isolation.mjs` 和
`cd server && go test -race -count=1 ./internal/starter/{oidchttp,tunnel/edge,tunnel/edge/oidcconnector}`。
固定候选按认证和资源隔离风险跑独占 PG `bash scripts/verify.sh`、
`python3 scripts/verify-snapshot-mutant.py --out "$P/mutant-$SHA"`、
`node scripts/test-e2e.mjs --suite oidc --source "$SHA"` 和 `node scripts/preview-cleanup.mjs`，
核对精确 HEAD 的完整 CI、starter-gate 与独立审阅。

首次隔离试验先建立 OP 监听。Agent 完成证书校验，其他三处直拨均失败。该阶段尚无
SDK 请求，保留 OP 计数未满足的开发记录。接线后核到三处均为 network-unreachable。
错误设备凭证在 WSS 握手返回 401。缺证书、同 CA 签发但未批准的 SDK 证书、错 secret 和
关闭后调用均未到达 OP。唯一批准调用由 OP 核验 Agent 来源、Host、SNI、client 和合成 token。
原 WSS 只批准 Agent 自身回环固定端口。内层 SDK 证书按叶证书摘要绑定，外层是单独的设备凭证。
签发端保留在任务边界内，CA 私钥不序列化，进程退出后清理各角色输入。普通 CI 只追加
`oidc-isolation-result.json`。该试验无共享业务负载，不证明混合负载容量、生产故障恢复或人类身份。
