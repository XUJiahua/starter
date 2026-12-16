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
- AC50 独立站点、HTTPS、身份过滤与原 11+9。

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
`node scripts/test-e2e.mjs --suite tunnel --artifact ...` 和 tunnel-oidc、完整 CI 与 starter-gate。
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
