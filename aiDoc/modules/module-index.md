# 模块索引

下表的后端路径相对 [server/internal/starter](../../server/internal/starter)，页面相对
[web/src/view/starter](../../web/src/view/starter)，浏览器测试相对 [web/tests](../../web/tests)。

| 功能 | Go 包 | Vue 页面或目录 | 浏览器测试入口 |
| --- | --- | --- | --- |
| 项目 | `projects` | `projects.vue` | `starter.spec.js` |
| 工单 | `modules/workorders` | `generated/workorders.vue` | `generated.spec.js` |
| [客户](../../docs/starter/customers.md) | `customers`、`customerimport` | `customers.vue` | `customers.spec.js` |
| [私有附件](../../docs/starter/attachments.md) | `attachments`、`attachmentimport` | `attachments.vue` | `attachments.spec.js` |
| [成员](../../docs/starter/members.md)与[角色](../../docs/starter/roles.md) | `identityadmin`、`identityhttp`、`access` | `members.vue`、`access/` | `members.spec.js`、`roles.spec.js` |
| [账号与租户](../../docs/starter/account-provision.md) | `identityadmin`、`identitystore`、`passwordauth` | `identity/` | `provisioning.spec.js`、`identity-journey.mjs` |
| [外部身份](../../docs/starter/oidc.md) | `providers`、`oidcauth`、`oidcclient`、`oidchttp` | `identity/providers.vue` | `oidc.spec.js` |
| [边缘隧道](../../docs/starter/tunnel.md) | `tunnel`、`tunneldomain`、`runtime` | `identity/modules.vue`、`tunnel/` | `tunnel.spec.js`、`tunnel-oidc.spec.js` |

[基础权限目录](../../server/internal/starter/access/catalog.go)与[模块注册表](../../server/internal/starter/modules/registry.go)
共同定义服务端权限。[前端声明](../../web/src/starter/modules/index.js)决定页面组织。
新增表还需核对[迁移目录](../../server/internal/starter/migrate/sql)和[运行账号授权](../../deploy/starter/runtime-grants.sql)。
