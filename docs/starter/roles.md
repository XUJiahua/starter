# 角色与授权

平台内置固定“平台管理员”；每租户内置固定“租户所有者”，可建“租户管理员”等自定义角色。角色是权限键到范围的映射，业务键仍为 `<模块>.<动作>`，创建仅 own，读取、更新、删除可选 own/tenant；管理键用 tenant 或 platform。没有 deny、active-role、行政 profile、Manager、generation 或成员上限。

唯一可授规则：创建、编辑、分配或撤销涉及的完整角色权限不得超过自己拥有的逐键范围。编辑比较完整旧/新矩阵；分配只检查 changed 项，但检查完整角色。不能修改自己的分配。持有角色（包括暂停分配）不能修改其矩阵、启停或删除，可改名称/说明；删除仅限无任何持有人的自定义角色。内置角色不可编辑。

业务 AuthorizeAll 在一个 SQL 快照读取实时账号、租户、成员、角色及全部 requiredKeys；逐键并集后按依赖取交集，一个 Decision 复用到前读、变更和返回。平台授权独立判断，永不隐式进入租户。

页面按模块和动作展示双语矩阵，选项取决于该键允许的范围。超范围选项可见但禁用并解释；相同上限在表头或行首说一次，例外才逐格标注。管理权限以当前语言的名称为主，原始键次要显示。保存前预览所有受影响成员，包括停用成员；成员分配在成员抽屉预览后保存。有权限即可直接管理其他人，无须第二管理员审批。

所有治理写入先取得全局身份锁（PG 行锁 / SQLite BEGIN IMMEDIATE），锁内重读权限、检查 version/assignmentVersion，保护最后平台管理员/最后租户所有者及可用平台登录路径，再与审计提交。账号停用跨全部租户检查并列出需交接租户。平台指派是明确操作，只能零角色加入或固定所有者，不能换取任意业务矩阵。

API：`/starter/tenants/:tenantID/roles`、`/role-preview`、`/members/:mid/assignments`。权限目录由 `/starter/identity-catalog` 提供，capabilities 为 v4 spaces/actions/permissions，仅供 UI，不能代替服务端判断。权限键及动作依赖见[基础权限目录](../../server/internal/starter/access/catalog.go)和[模块注册表](../../server/internal/starter/modules/registry.go)。
