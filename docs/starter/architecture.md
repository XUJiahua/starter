# 架构与边界

发布单元按 Linux AMD64 和 ARM64 分开。相同 Source 在各自原生主机上构建，
服务端、控制工具、独立 Agent、测试程序和镜像共享同一目标架构。
构建、制品校验、预览启动与服务安装分别核对平台。Agent 的目标架构是既有
准入身份的一部分，切换架构需要新的发布和独立环境。见[原生发布包](production-delivery.md#原生发布包)。

生产入口 server/cmd/starterd，本地 server/cmd/starterdev；internal/starter/runtime 组合服务、认证和 HTTP。没有 initialize/global/系统服务聚合器，离线 starterctl/startergen/starterverify 不作为 HTTP 工具暴露。技术栈与仓库 Go module 名称不变。

默认采用模块化单体。可选的 [独立网关](production-delivery.md#可选的独立网关) 复用同一发行包和 PostgreSQL。
核心负责页面、登录与普通业务。网关独占平台模块开关、隧道管理、Agent 和应用流量。
两个角色各自验证访问者。核心只在能力查询时用库中启用决定与同一数据库会话持有的归属、运行标记决定是否显示隧道入口。
标记不参与授权。网关退出不触发核心接管连接。

五个身份概念：UUID 账号、可读 ID 租户、成员、角色（权限→范围）、分配。平台内置平台管理员，租户内置所有者和自定义角色；账号与租户在线创建，只有空库第一位平台管理员离线 init。详见 [身份设计](identity-design.md)。

identitystore 持久化和统一锁；identityadmin 实现授权/生命周期保护/事务审计；passwordauth 验证密码和 opaque 会话；oidcauth/providers/oidcclient/oidchttp 组合成熟 OIDC/OAuth 库、在线 provider、加密及 SSRF 策略；identityhttp 是严格 DTO/Origin/会话边界。业务只接受 context，经 identity.FromContext 读 Principal，构造注入 DB，不依赖 HTTP claims、global 或生成工具。

身份仅来自已验证会话及实时启用账号。精确 issuer/sub 默认 JIT 裸账号，不按 email/username 绑定，不信任外部角色，外部 Cookie 无效时不回退本地 header。provider 有 introspection 逐请求检查，无端点用已验证 ID token + 默认 15 分钟短会话 + refresh；失效边界与代价见 [OIDC](oidc.md)。

租户参数仅选资源；数据库实时验证启用账号、租户、成员、启用角色和分配，平台不隐式绕过。每键多角色取并集，再与动作 requiredKeys 的范围取交集。AuthorizeAll 一条 SQL 读取全部依赖，同一 Decision 约束前读、写入和返回。无成员上限、Manager、profile、generation 或 active-role。

项目、工单、客户和附件使用相同的 [CRUD 权限定义](../../server/internal/starter/access/catalog.go)。
下表以项目为例。每个动作独立授权，缺任一依赖键即拒绝。

| 操作 | 必需权限 | 允许的范围 |
| --- | --- | --- |
| 列表、详情 | `projects.read` | own 仅本人，tenant 为本租户 |
| 新建 | `projects.create` | 只有 own，记录归当前账号。创建权限不授予列表读取权 |
| 更新 | `projects.read` 和 `projects.update` | 两者均为 tenant 才能改他人记录，否则仅本人 |
| 删除 | `projects.read` 和 `projects.delete` | 两者均为 tenant 才能删他人记录，否则仅本人 |

tenant/owner 条件在分页前生效，无权限 403，范围外单条 404，列表空数据为 []。DTO 拒绝未知/重复字段及尾随 JSON；owner/tenant/ID 由服务赋值，更新/删除检查 version。记录写前统一 UTC 微秒精度，owner 展示与后续读取一致。业务写入和审计同事务，审计故障回滚，不存 token 或正文。

治理写入使用 settings 单例锁（PG FOR UPDATE、SQLite BEGIN IMMEDIATE），锁内重读授权、检查版本、可授完整矩阵和自己的分配保护，保护所有租户至少一位启用所有者及平台至少一位可登录管理员，和审计同事务。平台指派仅显式零角色加入/固定所有者，保留原因和来源；平台管理员只能看平台治理审计，不能直接读租户业务审计。

离线 checksummed 迁移只追加，生产启动只检查不建表/seed。0012 替换旧身份表，已有任意应用数据时拒绝，开发旧库重建；不兼容接管旧模型、不改历史 SQL 字节、不伪造 ledger。业务导入仍须显式 tenant/owner 和哈希证明。详见 [schema](schema-lineage.md)。

撤权下次授权检查生效，已通过检查的并发请求可能完成，无跨 HTTP/DB/IdP 线性 fencing。前端在 web/src/starter/modules 代码声明路由/导航，v4 capabilities 决定展示；隐藏导航不构成授权，epoch/视图保护、未知写入不自动重试仍保留。

## 源码入口与请求边界

手写模块的 HTTP/DTO 适配与业务服务位于 `server/internal/starter/<module>/http.go`
与 `service.go`；生成模块在 `modules/<module>/`，由
[模块注册表](../../server/internal/starter/modules/registry.go) 显式接线。
前端页面在 [web/src/view/starter](../../web/src/view/starter)，业务 API 封装在
[web/src/api/starter](../../web/src/api/starter)，静态声明在
[web/src/starter/modules](../../web/src/starter/modules)。
业务模型显式使用 UUID、tenant/owner 与 version，不继承旧 global 模型；
非 HTTP 调用也必须提供可信 Principal，服务独立检查账号仍启用，禁止信任调用者字符串。
`access.Guard`、`starter/audit` 和 `identitystore` 分别提供业务授权、业务审计、
身份快照与身份写锁；新业务服务不依赖 projects 的私有实现或旧闭包。

以 `PATCH /api/starter/tenants/:tenantID/projects/:id` 为例：
前端提交标题与版本；runtime 验证凭据及 live 账号状态；HTTP adapter 校验显式 DTO；
projects 服务从 context 取得 Principal 和 read/update 交集 Decision，将同一范围施加到前读与写；
数据库检查 version 并原子提交写入与审计。未认证 401，缺权限 403，范围外单条 404，
409 保留草稿并读取新版本对照；结果未知不得自动重放写入。
API 及查询契约见 [接口契约](starter-contract.md)，实现位置和测试见 [模块索引](module-index.md)。
生成/安装流程见 [离线生成](generator.md)。

每个已安装 CRUD 模块在静态清单中同时声明权限、数据表、服务与路由。
权限目录包含未启用模块，HTTP 路由与数据库表权限检查只选择已启用项。
内置业务开关相互独立。PostgreSQL 下 `/readyz` 在核对迁移后将各表所需操作逐项绑定、合并查询，
隧道另查其表权限与专用约束。任何缺项使服务暂时未就绪，恢复权限后重新检查；
`/api/health` 只表示进程存活。检查不会自行改表或增加权限。

## 可选边缘隧道

平台在 `starter_platform_modules` 保存后缀、验证结果、控制台地址和启停状态。
验证使用随机 Host、一次性响应、固定 HTTPS 端口与经过检查的 DNS 地址，提交前再次检查权限和版本。
控制台只处理自己的 Host。泛域名只识别单层应用地址，后续检查精确主机名、版本、会话和实时范围。
已审核的共享示例沿用独立目录，不能与平台后缀混用。受限管理模式只有记录管理，
不会创建机器连接、网关或健康任务。停用时应用和机器请求均不可用。

完整启用后，`starterd` 同时承载隧道管理与应用网关。每个内网站点的独立
`starteredge` 用一次性注册码通过 HTTPS 登记，主动出站建立 WSS 通道。
登记、凭据和连接均绑定设备及 `STARTER_PUBLIC_URL` 的规范 HTTPS origin。
中控在每次握手时下发本站点启用应用的目标范围。Agent 先校验本次连接允许的
host 和端口，再按本机批准的 CIDR/host/ports 限制访问。范围改变会断开旧连接。
当前每个站点对应一个未删除 Agent，可有多个应用。目标是已有 HTTP/HTTPS 服务，
无需运行另一套 Starter；验收中的边缘 Starter 只是验证独立业务身份的示例。

浏览器到控制台/应用公网入口使用 HTTPS；TLS 可在可信部署入口终结。
中控到 Agent 的通道使用 WSS；Agent 到目标应用可为 HTTP，或使用公网受信证书、按系统信任库验证的 HTTPS。
HTTP 目标的最后一段仍是明文，须在本机或适当受保护的内网使用。

持续人工 Demo 使用[独立部署入口](tunnel-http-demo.md)：公网 HTTPS/WSS 在
Cloudflare 终止，经加密 Tunnel 到专用 cloudflared，再接同机 HTTP/WS 中控和
固定公网 HTTPS issuer 的 Keycloak；Agent 访问 HTTP 目标，各端 PG 通过独立
受保护的 Unix socket + SCRAM 连接，不自建证书。Starter 不管理 CA 或证书文件，
所有 TLS 验证使用操作系统信任库；TCP 数据库的 `sslmode` 由部署选择。后续人工预览统一采用此架构，旧预览退出服务与回退选择；
历史数据和验收证据按[退役记录](operations.md#人工预览架构与旧环境退役2026-12-21)保留。

中控使用主线 local/oidc/mixed 及实时成员、逐键 own/tenant 授权，不依赖 Keycloak。
管理、设备凭据、探测与连接分别授权；connect 不授目标业务权限。控制台、网关、
目标应用会话独立，应用与控制台须使用不同 hostname。现有代理过滤
`Authorization`/`x-token` 和身份提示头，保留符合策略的目标 Cookie；只依赖这些
被过滤头的目标认证需要单独适配，不能假定目标本地令牌会自动透传。
安装、操作与具体兼容边界见[隧道手册](tunnel.md)。
