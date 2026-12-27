# Starter 模块边界

Starter 基于现有 Go/Gin/GORM 与 Vue/Element Plus 栈，遵循 `AGENT.MD` 的范围定义、
`AGENTS.md` 的交付/安全约束及 `docs/starter/` 的阶段契约。

## 入口与依赖方向

- 手写 CRUD 模块将路由和 DTO 解码放在 `server/internal/starter/<module>/http.go`，服务在同包 `service.go`。生成模块位于 `modules/<module>/`。
- 服务接受 context、通过 `identity.FromContext` 获取 Principal、构造注入数据库；不依赖 Gin、JWT claims 或 global。
- `server/internal/starter/runtime/starter.go` 负责认证 middleware 和服务组合，`modules/registry.go` 显式注册生成模块。
- 前端入口为 `web/src/view/starter/`，接口封装为 `web/src/api/starter/`，静态 descriptor 在 `web/src/starter/modules/` 显式注册，派生路由与公共应用导航；主入口 `/starter`。
- 生产入口 `cmd/starterd`；迁移、空库首位管理员初始化与导入等离线操作在 `cmd/starterctl`；生成与验收是独立开发工具。

这些入口替代 legacy 的 enter.go/ServiceGroupApp 组合方式，保留 HTTP adapter → Service → Model/DB
的职责分离。业务模型显式定义 UUID、tenant/owner、version，不继承旧 global 模型。
禁止运行时建表/seed；migration 追加且带 checksum，新表权限必须显式变更。

## 认证与业务授权

HTTP adapter只在凭据验证/live启用账号后注入Principal。项目、工单、客户和附件复用 `access.Guard`，
AuthorizeAll一次SQL获取全部requiredKeys一致快照，单Decision约束tenant/owner前读与写、分页前过滤。
角色逐 key 允许并集与 requiredKeys 依赖取交集，启用账号/租户/成员是硬边界，平台角色不绕过租户。
identityadmin 在线管理账号、租户、成员、角色和分配；只能授出自己拥有的权限及范围，不能修改自己的分配或持有角色的矩阵。最后所有者、可登录平台管理员与审计在同一锁事务保护。
密码/OIDC使用同一账号与数据库角色。外部角色不授予权限，不按邮箱/用户名绑定；有 introspection 的 provider 逐请求检查，无此端点则短会话与 refresh 续期，失效或外 Cookie 无效均不回退本地凭据。
业务审计在 starter/audit，身份审计、快照与串行写锁在 identitystore；Guard 在 access，业务服务不依赖 projects 旧闭包。
非HTTP入口仍须明确可信Principal来源，服务独立live检查；禁止信任调用者字符串。

## 接口与验证

接口说明遵循 [Starter 接口契约](../frontend-backend/starter-contract.md)。以 projects 为参考，生成模块按
manifest → 离线 candidate → 独立 verifier → 普通源码 PR 交付；固定验收不替代真实领域规则。
参见[架构](../../docs/starter/architecture.md)、[生成](../../docs/starter/generator.md)、[生产交付](../../docs/starter/production-delivery.md)和[下游演进](../../docs/starter/evolution.md)。
