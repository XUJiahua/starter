# Starter 接口契约维护

适用于 `/starter` 业务 API、对应 Vue 页面/接口封装与离线生成模板。
旧动态管理接口与 Swagger 链已退役；当前 Starter 接口以维护文档、源码和实际 HTTP 验收为准。

## 已实现的公共协议

- 路由可带 router-prefix，专用 starterd 固定 `/api`；示例路径省略该前缀。
- JSON 响应沿用 `{ code, data, msg }`；成功 code=0，列表的 data 直接为数组。有限查询列表在顶层追加 `meta={limit,offset,hasMore,count,countCapped}`，不使用旧 total/page/pageSize；治理接口按其真实 DTO 返回。
- 列表使用 limit（默认20，1–100）、offset（默认0，0–100000），SQL scope 在分页前生效。
- 服务端指派 tenant/owner；请求显式 DTO，拒绝未知字段与多段 JSON。各模块的重复键、大小、类型和校验要求以其 adapter/契约为准。
- 更新/删除必须带 version；冲突使用 HTTP 409，权限与数据错误使用真实 HTTP 状态码。
- 本地凭据、外部 Cookie、Origin、注销等规则见 `docs/starter/oidc.md` 与 `production-delivery.md`；
  专用 starterd 本地认证为显式 x-token，不以 legacy role 替代业务 membership。

## 文档来源与变更要求

Starter 当前不以 legacy Swagger 扫描结果作为业务接口目录，不要求为匿名 adapter 机械补充无法生成定义的注释。
当前审阅依据为以下版本化文档、manifest 和实际 HTTP 验收：

| 模块 | 接口/安全说明 | 自动化证据 |
| --- | --- | --- |
| projects 与 /me | docs/starter/operations.md、architecture.md | server/internal/starter/runtime/identity_redesign_test.go、server/internal/starter/identityhttp/auth_test.go、server/internal/starter/projects/service_test.go、web/tests/starter.spec.js |
| 生成工单 | docs/starter/generator.md、contracts/modules/workorders.json | server/internal/starter/acceptance/workorders_test.go、verifier、web/tests/generated.spec.js |
| 成员与 capabilities | docs/starter/members.md | server/internal/starter/runtime/starter_members_test.go、web/tests/members.spec.js |
| 客户 | docs/starter/customers.md | server/internal/starter/runtime/starter_customers_test.go、web/tests/customers.spec.js |
| 附件 | docs/starter/attachments.md | server/internal/starter/runtime/starter_attachments_test.go、web/tests/attachments.spec.js |
| 外部认证 | docs/starter/oidc.md | server/internal/starter/oidcauth/service_test.go、server/internal/starter/oidcclient/client_test.go、web/tests/oidc.spec.js |

变更 API 的 PR 必须同步说明：功能、HTTP 方法/路径、路径/查询/body 参数及类型、响应与错误码、身份来源、
tenant/owner 或平台/租户治理权限及可授范围、Cookie 写操作 Origin、版本冲突、大小限制和迁移/兼容影响。
生成模块还须更新 manifest（仅含实际支持字段）、模板、精确重放与独立验收，不以生成器自身测试代替权限测试。
文档与实现不一致必须在 PR 中解决，不能仅更新前端调用方式。

上述文档和 manifest 不是 OpenAPI schema，不能声称已能自动生成客户端。
机器可读取的 OpenAPI 定义仍是后续独立交付：需覆盖真实 DTO、认证、错误码与前缀，并增加 schema/HTTP 一致性检查；
生产不开放 Swagger UI 不影响将来离线发布定义。


## 当前 Starter capabilities v4

`/starter/me` 与 `/starter/capabilities` 返回 `Cache-Control: no-store`。
`/me` 返回当前账号及成员资料；capabilities 的 `format=starter-capabilities/v4`，包含
`enabledModules: string[]`（当前进程实际启用的模块 ID）、`spaces` 和 `fingerprint`，不再使用
旧 memberManagement/managedTenants/attachments/customers 能力字段。两条请求均成功后才提交上下文；它们不是权限凭证或线性一致快照。
Starter 客户端独立于 legacy Axios 副作用；sessionEpoch 裁决凭据/401，viewEpoch 裁决业务视图。
静态 descriptor 和模块显式安装不改变服务实时 tenant/owner/role 授权。

capabilities format=starter-capabilities/v4，spaces 包含平台或租户空间、逐 key permissions 与依赖交集 actions。
账号 UUID 与成员资格来自 /me；客户端按最终动作与 fingerprint 投影，不从旧 authority、外部 roles 或显示资料推导授权。
角色用自身 version，分配用 memberVersion/assignmentVersion；预览列出变化及受影响成员，提交重新检查，不使用 Namespace revision/profile/generation。
本地 opaque token 只通过 x-token；OIDC 外 Cookie 遵循 Origin、provider 能力检查和 live-account，无效不回退。见 identity-design.md 的 API 与页面约定。

## 当前产品查询与详情

GET `/starter/tenants/:tenantID/customers` 保持data数组，顶层追加meta={limit,offset,hasMore,count,countCapped}，无total。
count仅为当前授权且过滤后的最多1000行计数，countCapped表示超出上限；翻页依据hasMore，不能将count当精确全表总数。
limit默认20/1–100，offset默认0/0–100000；q默认空、1–100Unicode码点、UTF8、无控制符/边缘空白，字面子串仅搜索name，区分大小写；SQLite instr/PostgreSQL strpos同义。
sort允许id（默认）/name/createdAt/updatedAt；direction只asc（默认）/desc；非id排序追加同向id。
未知/重复query与非法值HTTP400；不接受tenant/owner提示。授权Decision及tenant/owner过滤先于查询/limit+1，hasMore不能包含不可见记录。
HTTP路径、read/create/update/delete权限与身份边界不变；GET单条仍read、范围外或删除404，无授权403。
新增错误error={key,field?}，key为invalid_request/invalid_field/unauthenticated/forbidden/not_found/conflict/unavailable/internal；field为当前模块编译声明的业务字段；customers为name/phone，projects为title。
表单400可定位字段；409草稿保留，显式读取对照并确认采用版本后才允许保存，不自动重放写入。不新增schema或授权。

projects 和 attachments 列表同样提供有限查询与 meta：q 分别匹配 title/name，sort 为 id/title或name/createdAt/updatedAt，方向与边界同上。附件大小/摘要字段可读取但不接受任意查询列。GET详情、附件content及原版本/事务审计边界不变，未新增schema。

生成模块采用 crud/v2、bundle/v5、generator/v5；有限 search/filter/sort 在声明时编译，enum/boolean过滤为 `filter.<field>=<raw value>`。每个过滤独立AND，字符串查询在声明列间OR，所有scope前置；无可搜索字段时拒绝非空q，无过滤字段时拒绝filter参数。生成静态list/detail/form及两语言字段/帮助/分组/caption，数据值不翻译。unknown结果（网络丢响应/不带稳定应用拒绝key的网关5xx）锁住原草稿，不自动重试；显式读取核对与人工确认结束后才能开启新草稿。

## 隧道入口

`GET /api/starter/platform/modules` 返回启停状态、实际运行状态、版本、域名及最近检查。
`POST /api/starter/platform/modules/tunnel/domain` 仅接收 suffix、version、reason。
`POST /api/starter/platform/modules/tunnel/state` 接收 enabled、version、reason 和显式
managementOnly。两项写入要求 platform.modules.read 和 platform.modules.manage，
均写平台审计。检查失败可保存，不能授权公网访问。状态切换后重新读取 capabilities。

`GET /api/starter/tenants/:tenantID/tunnel/domain` 使用 tunnel.sites.read，返回 suffix 和
managementOnly。泛域名下两个创建入口均允许可选 slug，服务端分配完整 publicHost。
同请求重放保持同一地址。创建冲突从 tunnelCode 区分 slug_taken 和 slug_cooling，
不自动重发。修改显示名称不改变地址。详见[隧道手册](tunnel.md)。

### Agent 注册与范围

以 `/api/starter/tenants/:tenantID/tunnel/agents/:id` 为前缀。`POST /rotate` 与
`POST /revoke` 都只接受 `{version}`。签发、撤销与 `GET /registration` 需要
`tunnel.agents.credential` 及读取依赖。签发只返回一次
`{tenantId,siteId,agentId,version,generation,controlOrigin,expiresAt,token}`。
核对只返回 `{state,agentVersion,generation,controlOrigin,agentEnabled,siteEnabled,expiresAt?}`。
登记结果与站点、设备启用状态取自同一快照。任一停用时停止复制并隐藏启动指引。
浏览器将签发响应编码为 `se1.<base64url>`，按设备单独复制命令与两分钟有效的码。
核对和复制前读取登记状态，结果未知时先核对，不重放写入。关闭、过期或权限边界变化时清空码。

机器端 `POST /api/starter/tunnel/agent/enroll` 只收 `{tenantId,siteId,agentId,token}`，
一次性返回 `{agentId,generation,secret}`，不接收人员身份。准备配置、运行凭据和 WSS
固定到 `STARTER_PUBLIC_URL` 的规范 HTTPS origin。WSS 的 `101` 响应包含单个
`X-Starter-Edge-Target-Scope`，绑定本次 nonce、设备、代次与站点安全修订。
只有中控范围与本机 ACL 均许可时才能拨号。目标变更后重新建立连接并验证。
本版只支持新注册流程。[设计与验证](../../plans/014-tunnel-agent-registration.md)

## 租户创建

以下路径包含生产前缀。字段定义见[租户服务](../../server/internal/starter/identityadmin/tenants.go)，
路由见[身份 HTTP 适配器](../../server/internal/starter/identityhttp/http.go)。

- `GET /api/starter/platform/tenant-id-preview?displayName=...` 需要 `platform.tenants.read`
  和 `platform.tenants.create`。返回的 `data.id` 是基础名称，`data.suffixed` 表示该名称已占用。预览不保留名称。
- `POST /api/starter/platform/tenants` 还需要 `platform.accounts.read`。请求只接受字符串
  `displayName`、`initialOwnerAccountId` 和 `reason`。显示名 1–100 字符，首位所有者须为启用账号的 UUID。
  提交 `id` 会被拒绝。服务端持锁生成唯一 ID，必要时追加随机后缀，创建租户、内置所有者角色、
  首位成员及分配并写入审计。使用响应中的实际 ID，后续改名不改变 ID。
