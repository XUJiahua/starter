# 租户成员

成员是全局账号与一个租户的关系，含启停状态、版本和来源。成员没有权限范围上限；有效角色的逐键并集提供权限，动作 requiredKeys 再取交集。无有效成员或账号则拒绝，平台不绕过此检查。

查看需 members.read；添加、停用、启用、移除需 members.read/manage，变更保留或删除的完整角色须在操作者可授范围内。查看分配需 `assignments.read`、`members.read` 和 `roles.read`，变更还需 `assignments.manage`。添加时指定初始角色、重新启用或移除仍有角色分配的成员，也需要完整的分配变更权限。不能修改自己的分配、停用或移除自己。每租户至少一名启用账号、启用成员持有的启用内置所有者，停用租户不豁免此约束。

添加时按显示名/邮箱搜索全站账号（`accounts.search`、`members.read`、`members.manage`），结果只有账号 ID、显示名、邮箱、是否已在本租户。明确接受可发现全站人员的隐私代价，以最小字段、查询长度、分页、限流及无查询正文的安全日志控制。可同一步选初始角色，已有成员进入详情，不重复添加。内联开户仅 local/mixed，需 `accounts.create`、`members.read`、`members.manage`，取消加入保留裸账号并提示。

成员详情为抽屉：角色多选、变更原因、影响预览、停用/启用和移除。超范围选项可见但禁用并说明，自己的分配只读。停用保留并暂停分配，启用时重新检查后恢复；移除删除分配，重新加入不恢复。平台指派仅零角色或固定所有者，必须原因和审计；成员页保留“由平台指派”及指派者/时间/原因，后续普通编辑不擦掉来源。

## 成员接口

生产路径以 `/api/starter/tenants/:tenantID/members` 开头。`:mid` 为成员 UUID，区别于全局账号 UUID。
[路由](../../server/internal/starter/identityhttp/http.go)与[请求字段](../../server/internal/starter/identityadmin/members.go)如下。

| 方法与相对路径 | 用途 | 参数 |
| --- | --- | --- |
| GET 集合 | 列出成员 | 查询参数 `limit`、`offset` |
| POST 集合 | 添加成员 | `accountId`、`roleIds`、`reason` |
| PATCH `/:mid` | 启停成员 | `enabled`、`version`、`assignmentVersion`、`reason` |
| DELETE `/:mid` | 移除成员及分配 | `version`、`assignmentVersion`、`reason` |
| GET `/:mid/assignments` | 读取分配 | 路径中的成员 ID |
| PUT `/:mid/assignments` | 更新角色集合 | `roleIds`、`memberVersion`、`assignmentVersion`、`reason` |

角色 ID 数组最多 100 项，不能重复。授权、变更、最后所有者检查和审计在同一事务中完成。
版本冲突或操作将移除最后一名启用所有者时返回 409。保留草稿，核对最新状态后再提交。
