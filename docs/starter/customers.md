# 租户客户与显式旧数据导入

[starterdev](../../server/cmd/starterdev/main.go) 与 [starterd](../../server/cmd/starterd/config.go)
均已启用客户模块。先完成[离线安装或迁移](schema-lineage.md)，再切换到有权限的租户空间，
从“客户管理”进入 `/#/starter/customers`。旧 `/customer/*` 路由不再注册。

| 操作 | 所需权限 | 有效范围 |
| --- | --- | --- |
| 列表和详情 | `customers.read` | own 仅本人，tenant 为本租户。先过滤再分页。 |
| 新建 | `customers.create` | 仅 own，服务端指定当前账号为负责人。 |
| 修改 | `customers.read` 与 `customers.update` | 两键范围的交集。 |
| 删除 | `customers.read` 与 `customers.delete` | 两键范围的交集。 |

在[双栏与表格布局](visual-system.md#客户与内置工单的-e-布局)中，按名称查找后可逐条浏览详情。编辑已有客户时焦点先到联系方式。保存后仍符合当前搜索条件的记录保留原位置，可按“重新排序”恢复服务端顺序。

表格支持跨页勾选。复制或导出 CSV 使用 `customers.read` 逐条核对版本和可见范围，只输出客户名称、联系方式与负责人显示名。遇到记录变化时请刷新后重新选择。导出文件包含联系方式，请按所在组织的数据处理要求保管。

API为`/starter/tenants/:tenantID/customers`：GET列表（limit1..100、offset0..100000）、POST创建；
`/:id`提供GET详情、PATCH修改、DELETE软删除。POST仅name/phone；PATCH加version；DELETE仅version。
列表支持 `q` 按名称区分大小写做字面子串搜索，`sort` 可选 id、name、createdAt、updatedAt，`direction` 可选 asc、desc。按顶层 `meta.hasMore` 翻页，详见[查询契约](starter-contract.md#当前产品查询与详情)。

未知/重复/大小写别名字段、无效UTF-8、空名称、控制字符与超限内容拒绝；name1..200字符，phone0..64字符。
两字段均不默默trim，UI编辑框提交时明确trim。phone是可选联系方式文本，不声称验证真实手机号。
服务端赋UUID/tenant/owner与版本；修改/删除当前version不匹配409，不覆盖较新记录。

每次服务调用检查Principal、唯一启用未删除账号、启用租户/成员及本地角色。AuthorizeAll在单一SQL快照内逐键取允许范围并集，再按requiredKeys取交集；成员关系不含数据范围上限。范围外ID返回404，未授权tenant403，认证无效401。
写操作要求显式 `x-token` header 或通过 Origin 验证的 OIDC 会话。业务变更及actor审计同事务，审计故障全部回滚。
客户页面还对每次业务读写发送[账号一致性条件](starter-contract.md#请求账号一致性条件)。其他标签页切换账号或登录方式后，服务端拒绝旧页面请求并返回 412。
写入使用请求体。名称搜索词会进入 URL 查询串，部署时避免记录原始查询串。表格与确认框按文本展示。
删除保留tombstone和原字段，不是物理擦除；没有恢复入口。备份和历史页的保留/销毁仍由部署策略决定。

## 从exa_customers导入

旧sys_user_id/sys_user_authority_id只作为人工审阅提示，不能推断tenant。离线导入采用一条旧行到一条新客户的显式计划，
不会改写旧表，也不自动创建账号、授权或把一个旧ID重复分配到多租户。
先停旧客户写入、备份并在隔离副本演练；先准备目标账号及启用的目标租户成员关系及 `customers.read` 权限。

```bash
cd server
# STARTER_DATABASE_DSN使用operator凭据，先完成migrate/check。
go run ./cmd/starterctl customer-import-scan -driver pgsql -after-id 0 -limit 100
# 按nextId继续，直到items为空。scan不输出姓名/电话，只输出ID、历史owner/role提示、valid及sourceSha256。
```

scan只读且分页有界；读取姓名最多201字符、phone最多65字符来识别超限，绝不截断成可导入值。
invalid行不返回可用hash，需另行审阅修复/排除，不能猜测修正或跳过源漂移。
对valid行，sourceSha256涵盖ID、姓名/联系方式（包括NULL区别）、历史owner/role及UTC规范化创建/修改时间。
无效时间不能被默默哈希为空。scan不是全数据备份；操作员仍需用受控只读SQL核对真实客户身份与归属。

制作严格JSON计划（最多1MiB、1..100项，legacyId不可重复）：

```json
{
  "format": "starter-customer-import/v1",
  "sourceId": "legacy-customers-v1",
  "entries": [{
    "legacyId": 1,
    "sourceSha256": "<64 lowercase hex from the reviewed source scan>",
    "tenantId": "alpha",
    "ownerId": "gva:<existing-enabled-account-uuid>"
  }]
}
```

sourceId为字母开头的小写字母/数字/下划线/连字符，最多100字符；ownerId 必须为 `gva:<uuid>`，其中 UUID 为规范的非零账号 ID。
计划不携带姓名/电话，也不允许编辑源内容；目标复制经过源hash验证的值。
check再次验证源和目标owner的启用账号、成员关系和读取权限，只输出ID、状态与计划hash，不写库：

```bash
go run ./cmd/starterctl customer-import-check -driver pgsql -plan /secure/customer-plan.json
go run ./cmd/starterctl customer-import-apply -driver pgsql -plan /secure/customer-plan.json \
  -plan-sha256 '<exact-raw-planSha256-from-reviewed-check>'
```

apply精确绑定原始计划（空白变动需重新审阅），在PG事务部署锁及源行共享锁下重验新项；SQLite单operator执行。
所有新客户、import ledger、审计整批原子。源姓名、联系方式、历史owner/role或时间变化/删除即拒绝；不会只匹配ID就继续。
相同映射重复执行不再写入；改sourceId/归属/源hash不能重新分配已导入ID。
后续业务编辑不被覆盖；目标软删除返回already_deleted且不复活；缺失目标/范围漂移拒绝，不做自动修复。
即使重放也要保留可核验的源行并满足目标owner当前读取授权。业务后续编辑不要求旧来源跟随更改。

迁移后可关闭旧开发工具并归档源库的只读副本；不要删ledger或手改它来实现转租户。
一致性备份包含目标客户/tombstone、import ledger、audit和业务migration ledger；无自动down migration。
本实现仅演练disposable源行，没有为真实用户猜测tenant或执行真实数据迁移。

## 验收

20项真实路由矩阵验证身份、tenant/owner、只读、无平台或成员管理权限绕过、DTO、版本、分页、Cookie、禁用/撤权、审计回滚与边界。
导入测试验证只读scan/check、不输出联系资料、源各字段漂移、整批失败、幂等、保留业务修改及删除、计划/缺目标异常。
SQLite和PG16均验证。客户浏览器套件使用真实计划导入的初始记录，验证ownerCRUD/切租户/只读/无平台数据权限/版本冲突；
真实Keycloak额外验证客户Cookie操作和Origin拒绝。原套件、生成重放与全部Go/lint/build继续进入starter-gate。

当前业务角色与动作依赖见 [角色](roles.md)。update/delete 均要求read，最终范围同快照取交集，不能通过返回旧记录泄露phone/metadata。
离线导入是operator显式数据映射；它不创建成员或授予业务角色，成员与分配须另行在线治理，不恢复旧管理产品。
