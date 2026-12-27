# 从请求到数据

下列 Go 包位于 [server/internal/starter](../../server/internal/starter)。

1. [runtime](../../server/internal/starter/runtime) 组合服务与路由。浏览器本地密码会话通过
   `x-token` 提交，外部登录使用 Cookie。[passwordauth](../../server/internal/starter/passwordauth)
   和 [oidcauth](../../server/internal/starter/oidcauth) 验证会话并核实账号仍启用。外部 Cookie 无效时拒绝请求。
2. HTTP 适配器解析路径、查询和 DTO。业务服务通过 `identity.FromContext` 取得 Principal。
   [access](../../server/internal/starter/access) 在一次 SQL 快照中检查租户、成员、角色和分配，
   先按权限键取范围并集，再按动作依赖取交集。
3. [项目服务](../../server/internal/starter/projects/service.go)在分页前限制租户和所有者。
   更新与删除复用同一授权决定检查原记录和写入条件，并校验版本。业务写入与审计同时提交或回滚。
4. [身份治理](../../server/internal/starter/identityadmin)在身份锁内重新检查授权和版本，
   保护每个租户的最后一名启用所有者与平台最后一名可登录管理员。
5. [前端上下文](../../web/src/starter/context.js)结合当前账号与能力信息，
   [页面注册表](../../web/src/starter/modules/registry.js)按当前空间的动作决定可见入口。后端逐次授权。

可选[隧道](../../docs/starter/tunnel.md)有独立的设备准入、网关会话和目标应用认证。
平台启用模块后，租户用户仍需相应权限，连接成功后仍受目标应用自身权限约束。
