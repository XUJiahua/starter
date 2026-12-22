# 私有业务附件与 legacy 显式导入

P3-B2a 增加独立业务附件；旧 `/fileUploadAndDownload` 和静态文件仍受管理域门禁保护，
不会自动变为租户业务附件。此阶段不迁移全部 legacy DDL，也不推断任意旧业务数据的归属。

## 启用及权限

先使用 `starterctl migrate` / `check` 更新 Starter schema，再设置完整配置中的：

```yaml
starter:
  projects: true
  attachments: true
```

默认 `attachments: false`。启用后从项目页进入 `/#/starter/attachments`。
入口使用静态路由、`/starter/me` 和 `/starter/capabilities`，不依赖 legacy 管理菜单。
每次服务调用重新检查唯一、启用且未删除的账号及目标 tenant 的有效membership、角色key与read/mutation依赖交集。

| 共享 membership | 行为 |
| --- | --- |
| read=own | 列表、详情、下载仅本人附件 |
| read=tenant | 读取本租户附件 |
| read=none | 不可读取 |
| write=own | 上传归属本人；仅本人可改名/撤销 |
| write=tenant | 上传仍归属本人；可改名/撤销本租户附件 |
| write=none | 不可写入 |
| platform admin / member manager | 必须另有上述数据授权，无隐式绕过 |

| 方法 | `/starter/tenants/:tenantID/attachments` 路径 | 请求 |
| --- | --- | --- |
| GET | 空 | limit=1..100，默认20；offset=0..100000；先 scope 后分页 |
| POST | 空 | multipart，仅一个名为 file 的文件 part |
| GET | /:id | 仅 metadata，无内容及公开 URL |
| GET | /:id/content | 逐次授权、SHA/size 校验、访问审计后返回字节 |
| GET | /:id/preview | 同 content 的授权与校验；仅当文件头为 PNG/JPEG/GIF/WebP/PDF 时以 inline 返回（nosniff、sandbox CSP、CORP same-origin），SVG、HTML 等一律 400，只能下载 |
| PATCH | /:id | `{ "name":"report.txt", "version":1 }` |
| DELETE | /:id | `{ "version":1 }`；清除 blob，保留 tombstone |

写入要求显式 `x-token` 或已验证 Origin 的 OIDC 会话；环境旧平台 Cookie 不能写入。
服务端赋 UUID、tenant、owner、size 与 SHA-256，未知/重复 JSON 字段或额外 multipart 字段拒绝。
名称为1..200 Unicode字符，禁止首尾空白、路径分隔符、点路径、控制字符。
跨租户或跨 owner 的已存在 ID 也返回404；版本冲突409；审计失败500且内容/metadata变更回滚。

内容与 metadata 分表、同库事务保存，单文件 **1 byte–5 MiB**，内存有界读取。
下载固定 `Content-Disposition: attachment`、`application/octet-stream`、`nosniff`、
`private, no-store`、CSP sandbox；不提供预览或签名公开链接。Range/条件请求也先重新授权并审计。
原始响应记录的是成功授权的下载请求，不证明客户端已收完文件。

这是小附件方案：没有对象存储、大文件、病毒扫描、租户总量配额或并发上传限流。
容量规划需同时计入 DB/WAL/备份、每请求最多约5 MiB内容和导入批次最多25 MiB。
互联网部署仍需配置网关请求/并发/总量限制；含文件名的审计和元数据按业务隐私策略留存。
撤销清除在线 blob，不擦除数据库历史页、WAL或备份。

## 旧附件导入：只接受人工审阅的显式映射

源表 `exa_file_upload_and_downloads` 没有 tenant/owner。工具只读取同一数据库中的未删除行，
使用 legacy ID/key 核对，再从不可变本地快照读取内容；不抓取 URL、不修改源表、不删除源文件。
仅支持单层本地 key；S3/远程文件需先由操作员另行导出并核对可信快照。

1. 备份数据库及本地文件，停止源附件写入，在隔离环境演练。使用操作员控制的只读不可变文件快照。
   `os.OpenRoot` 限定目录并拒绝符号链接/非普通文件；工具不提供对恶意并发替换快照的沙箱保证。
2. 已有唯一启用的本地账号，在目标租户已有 own/tenant 读取 membership；工具不自动开户或授权。
3. 逐行制作计划，key 必须与源行完全一致；name 是审阅后名称。size/SHA 对实际快照字节计算。
   计划格式如下，**示意值必须全部替换**：

```json
{
  "format": "starter-attachment-import/v1",
  "sourceId": "legacy-local-v1",
  "entries": [{
    "legacyId": 1,
    "key": "old-report.txt",
    "tenantId": "alpha",
    "ownerId": "gva:<existing-local-account-uuid>",
    "name": "Reviewed report.txt",
    "sizeBytes": 123,
    "sha256": "<64 lowercase hex characters from source bytes>"
  }]
}
```

sourceId为小写ASCII标识（字母开头，字母/数字/下划线/连字符，最多100字符）。
计划为普通文件、最多1 MiB；每批1..100项，内容合计最多25 MiB；ID/key各自不可重复。
不允许路径、猜测身份、未知或重复字段。owner 为规范 `gva:<uuid>`，不是用户名、邮箱或外部 sub。

```bash
# 在 server 中；STARTER_DATABASE_DSN 指向隔离演练库或经审阅的目标库。
go run ./cmd/starterctl check -driver pgsql
go run ./cmd/starterctl attachment-import-check -driver pgsql \
  -plan /secure/reviewed-plan.json -source-root /secure/immutable-snapshot
# 审阅 JSON report 的 sourceId、逐项 attachmentId/status、planSha256；
# 将实际 planSha256 填入以下参数。apply 再校验原始计划和源字节。
go run ./cmd/starterctl attachment-import-apply -driver pgsql \
  -plan /secure/reviewed-plan.json -source-root /secure/immutable-snapshot \
  -plan-sha256 '<exact-planSha256-returned-by-check>'
```

check 不写库，可使用数据库只读角色；必须已有完整 Starter schema。
report 仅 JSON，失败返回非零，不输出成功报告或部分成功清单。
check项为 `ready` / `already_imported` / `already_deleted`；apply新项为 `imported`。
attachmentId 从 sourceId+legacyId 确定生成。apply要求原始计划 SHA（连空白变化也需重新审阅）。

metadata/blob/import ledger/audit 整批同一事务；PG用事务 advisory lock串行离线导入。
相同条目重复执行不再写入；同一 legacyId 不能换 sourceId 或归属/name/内容映射。
后续在 UI 的改名不被重放覆盖；已撤销目标不被重新导入复活。
即使重放也需要原快照、可用源行和owner当前读取授权，以完整核验输入；请保留计划/快照及报告。
若映射错误，停止导入并单独审阅修复流程，禁止手工篡改 ledger 后重新执行。

备份/恢复须把 metadata、blob、import ledger、audit 和 migration ledger 作为一致性集合。
回退应用前关闭 attachments，保留新增表；没有自动删表/down migration。
本次实现仅对 disposable fixture 执行导入，没有导入实际用户附件。

## 验收证据

`internal/starter/runtime/starter_attachments_test.go` 的32项真实路由矩阵覆盖认证、tenant/owner、只读、
实时撤权/禁用/重复账号、字段注入、5 MiB边界、下载头/Range、版本、审计回滚、内容损坏和特性开关。
`attachmentimport/import_test.go` 验证只读DB、快照输入、显式归属、重复执行/撤销、防漂移与整批回滚；
两套测试均由 postgres job 在PG16重跑。CLI另有真实命令/临时SQLite库测试。
`attachments`浏览器job覆盖导入字节、上传下载、改名撤销、tenant切换、只读、平台账号无数据权限及旧版本冲突；
`keycloak`job额外验证Cookie上传下载和Origin拒绝。所有业务附件验证纳入 `starter-gate`。

当前业务角色/动作依赖与数据硬上限见 [角色](roles.md)。update/delete 均要求read，最终范围同快照取交集，不能通过返回旧记录泄露phone/metadata。
离线导入是operator显式数据映射；它不创建成员或授予业务角色，成员与分配须另行在线治理，不恢复旧管理产品。

页面支持拖拽与多选上传：文件按顺序逐个上传，每个显示进度与结果；空文件、超过 5 MiB 与不合规文件名在发送前拒绝，上传中切换租户则停止剩余文件。图片在页面内弹窗预览，PDF 在新标签页由浏览器查看器打开；预览字节经带令牌的请求取得后以 blob URL 显示，不暴露公开地址。
