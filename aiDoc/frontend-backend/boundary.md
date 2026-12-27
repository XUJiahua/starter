# 请求边界

以更新项目为例，生产请求为 `PATCH /api/starter/tenants/:tenantID/projects/:id`。

| 层次 | 责任 |
| --- | --- |
| [前端](../../web/src/view/starter/projects.vue) | 使用当前空间和记录 ID 选择资源，提交标题与当前版本。 |
| [运行时](../../server/internal/starter/runtime/starter.go) | 挂载路由和认证中间件，验证凭据与实时账号状态。 |
| [HTTP 适配器](../../server/internal/starter/projects/http.go) | 校验路径和显式 DTO，拒绝伪造的 owner、tenant 等字段。 |
| [服务](../../server/internal/starter/projects/service.go) | 从上下文读取身份，按 `projects.read` 与 `projects.update` 的范围交集约束前读和写入。 |
| 数据库 | 版本条件防止覆盖并发修改。业务更新和审计同事务，失败时一起回滚。 |

未认证返回 401，缺权限返回 403，有读取权限但记录超出范围时返回 404。
409 时保留草稿，读取新版本供用户核对。网络中断时先核对实际结果，禁止自动重放写入。
更多参数及错误结构见[接口契约](starter-contract.md)。
