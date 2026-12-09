# 离线模块生成与独立验收

生产只编译普通Go/Vue源码，不读取manifest、不运行生成器。离线startergen/starterverify使用
starter-crud/v2 manifest、tenant-permissions-v1、startergen/v5与starter-bundle/v5；只读写一种当前格式。
支持1–12个必填受限string/enum/integer/boolean字段；指针DTO区分null/缺失和0/false，未知/重复/尾随JSON拒绝。

每候选生成9个普通文件：Go service.go/http.go/permissions.go、追加SQL、Vue API/view/静态module descriptor、规范manifest、显式seed计划。
permissions.go声明Spec：CRUD key、read/update/delete依赖。服务用身份context与单SQL AuthorizeAll/单Decision，
tenant/owner在分页前；update/delete前读和写相同交集、version与事务审计。无平台/角色/manager隐式绕过。

```bash
(cd web && corepack pnpm install --frozen-lockfile)
(cd server && go build -o /tmp/startergen ./cmd/startergen && go build -o /tmp/starterverify ./cmd/starterverify)
# 输出必须不存在；候选和报告位于源码外，source须clean tracked。
/tmp/startergen -manifest contracts/modules/workorders.json -out /tmp/reviewed-workorders-candidate
/tmp/starterverify -repo "$PWD" -candidate /tmp/reviewed-workorders-candidate -report /tmp/reviewed-workorders-report.json
```

bundle含完整文件清单和SHA，输出确定性、无时间戳；拒绝额外/缺失/符号链接/公共覆盖，重复生成逐字相同。
verifier独立定义allowlist/import边界，复制tracked源码到隔离scratch，不能导入global/claims/generator/MCP到业务。
新迁移必须追加，已有文件只允许精确相同；已演进模块按普通Git diff修改，不能重新生成覆盖业务代码。
历史SQL字节/checksum保留；九文件数量本身不是安全证明。

固定28项硬上限之外，独立14项role suite检查逐模块/key、无role、read依赖双向交集、跨role并集、撤权、DB故障fail closed。
真实签名JWT/live账号/member/roles/HTTP/审计参与，未运行/skip/编译失败不能通过。
有效receipt的owner/漏read/漏role变异体必须由行为断言拒绝；transport hash完整不等于安全。
PG另外运行两连接barrier混合快照反例和split-key mutant，无sleep或READ COMMITTED假设。
前端经独立SFC编译/lint，再由真实应用构建/浏览器验证。

安装审阅候选后显式提交并接线：

1. Go modules/registry.go的Routes与Catalog同时注册Spec，config接受新模块，starterd真实模块列表显式启用。
2. 前端modules/index.js导入静态descriptor，复用Layout/导航/上下文，不加全局auth例外。
3. 追加SQL并明确新表runtime PG grant；离线迁移，不在HTTP startup写schema。
4. access计划列出新key与显式role分配；默认新key无权，membership/grant/seed本身不赋模块权限。
5. 业务自定义动作在Spec列全部requiredKeys；一次AuthorizeAll返回交集Decision约束前读和写，UI用最终actions。

如新增activate读取旧对象，定义NAME.activate(write)与read+activate依赖；不可先Get再另取宽写权限拼接。
当前下游演练真实验证缺新key403→审阅role更新→成功、foreign-owner404、stale409与审计故障回滚。
不接受历史receipt或冻结旧工具伪装新验证；当前manifest/receipt仍需完整hash校验。

`seed`保留有限离线membership变更（ack-shared-policy）；只变租户数据上限，不创建role、Manager或账号，
要求租户已显式bootstrap、目标live账号，适用最后管理员保护。权限来源与管理员流程见 [角色](roles.md)。

## 默认展示声明与安装预检

当前manifest中每个enum必须声明完整 `enumLabels` 映射（1–60字符普通文本；禁止控制符、HTML/模板分隔符）；额外/缺失key拒绝。稳定key继续用于API、DTO与SQL，caption只静态生成进Vue文本。未知回包保留原值并提示，不能默认为合法值。可选 `displayField` 只允许引用已声明非enum string；展示顺序优先该字段，未声明保持字段顺序及明确ID。无需wrapper或调用端props。当前格式仍为starter-crud/v2、bundle/v4，不提供旧缺caption输入的兼容reader。

生成的 Vue 页面是基于 `StarterCrudView` 与 `useCrudPage` 的显式薄页面（字段、列、校验、filters 均为生成代码，无运行时 schema 解释）：`displayField` 始终为链接到详情的主列（未声明时显示“模块 · ID 前缀”），其后为 `presentation.columns` 中的其他字段与更新时间；整数右对齐，超过 200 字符的字符串在列表截为两行、编辑用多行输入；`query.filters` 变更即应用；多分组时详情按组加标题；字段超过 8 个时编辑抽屉占满宽度。descriptor 为列表入口声明 `sharedView: true`。列表 meta 含 `count`/`countCapped`：由 `listquery.Page` 在同一授权、过滤后的查询上以 `LIMIT 1001` 子查询计数，固定验收的 query 检查断言计数排除其他 owner 与租户。v4 bundle 与报告不再接受，须用 startergen/v5 重新生成。下游命令（如 activate）通过 `#detail-actions` slot 与 `extraMenu` 扩展，见 `scripts/verify-fresh-application.py`。`contracts/examples/fieldmatrix.json`（10 字段、3 组，含负数范围、2000 字符文本、枚举与布尔）由 `scripts/verify-generated.sh` 生成并通过 28+14 验收。

新模块独立verify通过后，从干净下游生成只读安装计划（输出目录必须不存在且在源码/候选外）：

```bash
python3 scripts/module-install.py plan --repo /absolute/downstream --candidate /absolute/candidate --verification /absolute/report.json --out /absolute/new-plan
# 审阅plan.json、installation.patch、单独pg-grant-review.sql与待批准key。
python3 scripts/module-install.py doctor --repo /absolute/downstream --plan /absolute/new-plan/plan.json --stage source
git -C /absolute/downstream apply --check /absolute/new-plan/installation.patch
git -C /absolute/downstream apply /absolute/new-plan/installation.patch
python3 scripts/module-install.py doctor --repo /absolute/downstream --plan /absolute/new-plan/plan.json
```

plan核对受验候选完整hash、28+14+12查询项通过、相同source commit、所有tracked source hash、当前有限公共接线形状、迁移追加及文件冲突；未知结构要求人工审阅。plan/doctor都不连接DB、执行SQL/seed/role或改变源文件。patch仅新增候选九文件与五处明确接线；本工具没有apply引擎，git apply前应核source commit/hash并审阅。doctor检查完整allowlist/source hash，并从计划原commit重算受支持五处接线的预期hash，拒绝空清单、其他模块路径与伪造接线hash；缺项/漂移返回非零。`generated`、`installed`、`authorized`是三个独立状态：安装通过仍将DB/授权标unknown。显式迁移、PG权限和业务角色/profile审批及live验证仍属operator；membership与Catalog不构成授权。

可选 `fields[].enumTones` 只把真实enum key映射到 `neutral|info|success|warning|danger`；允许部分声明，缺项统一neutral，非enum连空map也拒绝。不接受颜色/CSS/class/HTML/表达式，不影响值验证、存储、排序或权限。生成页直接消费公共StatusBadge、PageContainer、IconAction及Starter作用域tokens；未知值仍显示原值且不会选成合法项。示例workorders/qualitytasks显式声明色调，inventory保持无枚举的第二种形状。


当前 v2 展示/查询声明要求 `locales.zh-CN/en-US` 完整提供模块/字段/分组普通文本、每个 enum 的 caption；中文标签与原静态字段声明一致。`query.search` 仅允许普通 string，`query.filters` 仅 enum/boolean，`query.sort` 为字段或 id/createdAt/updatedAt 的有限白名单且含 id。`presentation.columns` 为有序字段子集，`groups` 精确覆盖所有字段一次（1–4组）。字段帮助由业务说明和编译的类型/长度/范围约束组成；缺键、重复引用、未知字段或非法资源均拒绝。API 与数据库值不随语言变化。

生成页直接提供列表链接、隐藏只读详情、显式返回、真实服务端查询和分页 metadata、分组表单、字段定位、版本冲突对照与未知写入锁。无 enum 形状同样提供详情和 boolean 过滤；未知 enum 保留原值、阻止非法提交，服务端继续独立校验。生成后不需要补写详情 fixture。当前 `starter-verification/v2` 报告绑定模块格式/generator/bundle、来源提交与候选 hash，必须固定28、独立role14和新增query12全部通过；安装器拒绝旧报告及遗漏/skip检查。


`starterverify -report /private/report.json` 为每次执行创建独立日志目录（0700）：配置Environment时位于 `STARTER_PREVIEW_HOME/runs/independent-verifier-*` 的加密出口family；独立CLI没有该环境时使用同级 `/private/report.json.private/`，完整Go JSONL/编译日志0600保留，普通报告仅记录固定检查与安全失败摘要；失败与清理不删除原始命令输出。日志目录已存在则拒绝覆盖。默认产品下游脚本同样将各命令完整输出留在其新私有out/commands，不把截断摘要当完整raw。
