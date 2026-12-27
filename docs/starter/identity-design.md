# Starter 账号、租户、角色与 OIDC 设计记录

状态：**身份重设计已进入当前主线；本文保留已确认决定及实施前事实，不再是待实施提案。** 当前行为从 [架构](architecture.md)、[账号初始化](account-provision.md)、[成员](members.md)、[角色](roles.md) 和 [OIDC](oidc.md) 接手。
在线创建租户、临时密码与审计呈现以[第 16 节修订](#16-身份体验修订2026-12-11identity-ux-polish)为准。当前平台模块和租户创建请求见[接口契约](starter-contract.md)。

原设计日期：2026-12-10。原设计基线：`eff01b57f6d4a77cf9a967d0da818e11fb1e15d5`；实施前复核：`e18f6afb`（upstream/main），合并提交 `bb9634a9`，分支 `feat/identity-tenancy-redesign`。C1–C8、通用OIDC G1、在线provider管理及P1/P2、交互I1–I8（含slug/抽屉修订）是当时已确认的设计决定。

下文的“当前”“拟新增”“尚未实现”、旧源码路径及库/工具链版本均须按所在设计日期或基线理解，不能覆盖当前维护文档。实际schema以追加迁移及当前catalog为准；[SQL 草案](identity-schema-draft.sql) 不在迁移目录，不能作为安装脚本执行。[需求与阶段记录](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-identity-tenancy-redesign.md) 保留实施过程。后续隧道认证/共享入口的新增边界另见 [隧道手册](tunnel.md)。

## 1. 范围与事实核对

用户现已授权按本文实现、追加迁移、测试、冻结预览、推送分支并开草稿PR；不自动合并或部署，不导入生产数据。预览使用新临时库，先检查18891/28187空闲；不使用18888–18890、28180–28186。原型目录从最终产品提交删除。沿用用户指定的既有 worktree/分支。后续保留 Go/Gin/GORM、Vue 3/Element Plus 和仓库 Go module 名称。

历史设计时已读取当时的根 Agent 规则及 `docs/starter/` 下 README、architecture、operations、members、roles、account-provision、oidc。

| 核对项 | 基线代码证据与结论 |
| --- | --- |
| 开户与临时密码 | `server/internal/starter/accountprovision/provision.go`、`localauth/login.go`：开户是离线计划；登录只暴露 login/captcha，无在线开户/重置/首登强改。拟新增能力，不能复用现有 proof 充当生命周期状态。 |
| 租户 | `server/internal/starter/migrate/sql/0010_access_roles.sql`、`access/models.go`：只有 access namespace，无带显示名的租户实体。 |
| 四重成员条件 | `access/guard.go`、`access/membership.go`、`access/service.go`、`members/service.go`：live account/member、keys、profile、Manager 都参与；0005 先建 Manager，0010 再加 profile/generation。 |
| 平台能力 | `access/catalog.go` 和 `contracts/access/platform-example.json`：仅平台 roles/bindings 读写，不开户、不开租户。`0004_platform_admin.sql` 还留有历史 `starter_platform_admins` 表；它不是当前平台租户旁路，不应将表存在误认为现有功能。 |
| 单管理员限制 | `access/service.go` 的 `writeRole/writeBindings`：不能新增/恢复自己的绑定，不能增加本人所持共享角色的权限。第二人不是所有写入的审批流，而是当前自增业务权的必需交接方式；旧代码允许撤销自己的 binding，新设计按用户约束改为所有自己的分配修改均拒绝。 |
| 停用成员 | `access/models.go`、`access/membership.go`：旧 generation 使原绑定不复活；新需求明确反转为暂停/恢复，不保留兼容分支。 |
| 固定 28 与角色 14 | `acceptance/crud.go`、`acceptance/roles.go`：28 项是数据边界，14 项是独立角色语义；不能把 14 项误当成 Manager/profile 管理测试。 |
| OIDC | `server/internal/starter/externalauth/session.go`、`bindings.go`、`runtime/starter_oidc.go`：已有多issuer、精确绑定、逐请求introspection、实时账号检查和加密access token，无refresh。新设计默认JIT、mixed自助关联，重新关联前先解绑删旧会话，不采用generation。 |
| 通用OIDC事实差距 | `server/internal/starter/externalauth/config.go:143`附近强制introspection URL通过SafeURL，且固定RS256和openid scope。当前不能声称任意OIDC IdP可用；G1拟按能力处理端点、配置claims/scope/认证方式与安全算法，并增加refresh分支，尚未实现。 |
| 在线provider与SSRF差距 | `server/config/starter_oidc.go`、`runtime/starter_oidc.go`当前从配置列表/secret环境变量构造固定provider；`externalauth/config.go`的SafeURL接受一般HTTPS，不检查私网/DNS解析地址。新在线输入面不能照搬该检查，需DB权威、成熟安全client、每次建连防护与热生效。 |
| Keycloak 失效证据 | `web/tests/oidc.spec.js` 的 disabling 用例已有“停用后下一请求拒绝”证据；不能据此声称删除、所有种类 logout 或任意 IdP 都同样即时，也不等于会同步修改本地账号/成员。 |
| 租户ID现行字符规则 | `server/internal/starter/access/catalog.go:21`、`projects/service.go:29`一致使用`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`；本次用户确认保留该规则，将前版拟用UUID改为可编辑初始slug、创建后锁定。 |
| 邮箱事实偏差 | `migrate/sql/v2/0001_accounts_postgres.sql` 的 `sys_users` 无 email；`oidc.md` 已说明历史 matching-email 用例实际是同名未绑定拒绝。后续要补真正邮箱碰撞测试。 |

### 1.1 合并后复核（实施前）

对照 `git log eff01b57..e18f6afb` 及对应 diff，身份/旧授权结构与以上核对一致，无须改变已确认决定。需保留的新事实：

- `projects/service.go`、`customers/service.go`、`attachments/service.go`、`modules/workorders/service.go`及`generator/templates/service.go.tmpl`：create/update成功后补齐owner展示，写响应与后续read一致；`acceptance/crud.go`第03项已直接比较两份完整表示。替换账号查询时不得退回缺owner的写响应。
- 同上服务的写入时间统一 `time.Now().UTC().Truncate(time.Microsecond)`；update重读持久化值，保证PostgreSQL微秒精度一致。生成模块与下游命令同样遵守。
- `scripts/module-install.py`与`fixtures/module-install/source/web/src/starter/modules/index.js`已更新wiring基线；`verify-fresh-application.py`使用当前`#compare="{ record, changed }"`插槽。后续身份入口修改需同步精确fixture/pin，不能回滚上游修复。
- `scripts/preview-case-map.mjs`按title/project/networkMode完整比较新增用例来源，`runtime-env/results.mjs`保留来源；原28/14验收与既有UI安全断言不因重设计减项。
- 平台租户列表每行只留“租户详情”；“将自己加入租户”“指派自己为所有者”移入详情，授权与审计规则不变（本轮用户确认）。

## 2. 五个概念与两层

| 中文名称 | 定义与边界 |
| --- | --- |
| 账号 | 内部仅用UUID的应用访问记录，可有本地凭据或外部身份；登录方式不决定权限。OIDC人员由IdP管理，可先有无成员/角色的裸账号；显示名/邮箱是可空资料快照。username只属于可选本地密码凭据。保留deleted_at墓碑，无在线硬删。 |
| 租户 | 独立业务空间，有不可变 ID、可改显示名与启用状态。ID为服务端按显示名生成、不可编辑且创建后不可变的可读slug，沿用`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`（基础部分≤90位，冲突后缀`-`+6位十六进制）；精确区分大小写，见第16节。显示名不唯一；不从slug推导成员资格。 |
| 成员 | 账号加入某租户的关系，仅含启用状态和来源；没有数据范围、Manager 或成员上限。 |
| 角色 | 某一层的“权限键 → 范围”集合；同一租户共享角色，不能跨租户引用。无行政/业务角色两套规则。 |
| 分配 | 把角色授给账号；租户分配必须依附成员。多角色逐键取并集，没有 deny、角色继承或 active-role。 |

权限、登录凭据、审计、version 是上述对象的属性/技术记录，不再引入 profile、委派对象、Manager、generation 或 namespace 产品概念。

- 平台层只提供内置“平台管理员”，拥有平台管理权限，无租户业务权限。本期不做自定义平台角色，数据结构可表达固定平台角色。
- 每租户内置不可编辑的“租户所有者”，显式包含本租户全部管理与已安装业务键；可有多位。新增模块须经安装变更显式扩充内置角色矩阵，不使用运行时 `*`。
- “租户管理员”“只读成员”等是可编辑的普通租户角色。默认可提供创建模板，模板不是另一种授权来源；管理员删掉某业务键后也失去授出它的能力。
- 普通成员可以没有任何分配，此时只能看到自己的账号、成员状态和无业务权限提示。
- 账号 ID 是 UUID，业务 owner 仍可用 `gva:<uuid>` 的内部 subject 表达，避免无关地重命名所有业务列；该前缀不代表信任旧平台角色或 token。

### 2.1 权限键与权限矩阵

业务键沿用 `<模块>.<动作>`；平台管理采用独立模块前缀，不能和租户键互换。

| 层 / 模块 | 权限键（本期完整集合） | 范围与依赖 |
| --- | --- | --- |
| 平台账号 | `platform.accounts.read/create/update/resetPassword/manageIdentities` | 仅platform；写依赖read。create/resetPassword仅local/mixed本地凭据；update管Starter启停与本地资料；manageIdentities只提供外部解绑，不手工绑定/转移。 |
| 平台租户 | `platform.tenants.read/create/update/addMember/assignOwner` | 仅platform；写依赖read，create/addMember/assignOwner另依赖platform.accounts.read；addMember仅建零角色成员，assignOwner为固定所有者治理例外。 |
| 平台分配 | `platform.assignments.read/manage` | 仅 `platform`；manage 依赖 read + accounts.read；只分配/撤销内置平台管理员。 |
| 平台审计 | `platform.audit.read` | 仅 `platform`；平台治理与身份事件，不读取租户业务审计正文。 |
| 身份提供方 | `platform.providers.read/manage` | 仅platform；manage依赖read。测试/新增/编辑/启用/停用均需manage，响应无secret明文或密文。部署应急开关/主密钥/SSRF白名单不可由这些键改动。 |
| 租户信息 | `tenant.read/update` | 仅 `tenant`；update 依赖 read，update 仅改显示名，平台负责整体启停。 |
| 成员 | `members.read/manage` | 仅 `tenant`；manage 依赖 read；可增、停用、启用、移除，但分配变化还需 assignments.manage。 |
| 租户找人/本地开户 | `accounts.search/create` | 仅tenant；均依赖members.read/manage。search按显示名/邮箱搜索全站账号；create仅local/mixed建本地凭据账号并加入本租户；不管理已有全局账号身份/状态。 |
| 角色 | `roles.read/manage` | 仅 `tenant`；manage 依赖 read；管理键也可以放进自定义角色。 |
| 分配 | `assignments.read/manage` | 仅 `tenant`；read 依赖 members.read + roles.read，manage 再依赖 assignments.read。 |
| 租户审计 | `audit.read` | 仅 `tenant`；本租户治理与业务审计，返回脱敏字段。 |
| 项目 | `projects.read/create/update/delete` | read/update/delete 支持 own/tenant；create 仅 own；update/delete 依赖同模块 read。 |
| 客户 | `customers.read/create/update/delete` | 同上；phone 不能经盲写响应泄漏。 |
| 附件 | `attachments.read/create/update/delete` | 同上；content/download 依赖 read；owner/tenant 由服务赋值。 |
| 工单及后续生成模块 | `workorders.read/create/update/delete`、新增模块声明键 | 同 CRUD 约定；requiredKeys 仍由代码编译声明，禁止动态字符串决定执行检查点。 |

表中斜线表示逐一列出的独立键，例如 `platform.accounts.read`、`platform.accounts.create`，不表示通配符。角色允许保存缺 read 的单键以表达显式矩阵，但能力由 requiredKeys 交集决定；页面提示缺失依赖，不暗中补授权限。

| 主体 | 账号与租户管理 | 成员与角色 | 业务数据 |
| --- | --- | --- | --- |
| 平台管理员，未加入租户 | 查全部账号/裸账号、暂停Starter访问、解绑；local/mixed另可本地开户/重置 | 开租户、零角色加入或指派所有者；不浏览完整租户成员/角色 | 无 |
| 租户所有者 | 搜索全站账号、本地开户（local/mixed）、改租户名 | 本租户全权限，可分配所有者给别人 | 本租户已安装模块完整权限 |
| 自定义租户管理员 | 只按实际键；开户不能接管已有账号 | 同时具备操作键且目标权限不超过本人 | 只按实际矩阵，无头衔加成 |
| 普通成员 | 自己的资料与凭据 | 不具有管理能力，除非明确授出相关键 | 多角色并集与 requiredKeys 交集 |
| 停用账号/成员 | 停用账号不能认证；停用成员不能进入该租户 | 分配保留但不生效 | 无；其他启用租户不因成员停用受影响 |

## 3. 授权判定与保护规则

### 3.1 业务判定

1. 入口先验证本地凭据或 OIDC 会话，再查唯一、启用且未删除的账号，才向 context 写入 Principal；服务仍接受 context，使用 `identity.FromContext`。body/header/query 中的账号、角色、scope 不能成为 Principal。
2. tenant ID 只选择资源。必须同时命中启用租户、启用成员和同租户有效分配、启用角色；平台分配不参与租户查询。账号或租户停用优先拒绝。
3. `E(k) = max(该成员所有有效角色的 k 范围)`；无该键等于 none。没有 membership read/write 上限。own < tenant；platform 与 tenant 不在同一个大小序中。
4. 一次 `AuthorizeAll` SQL 读齐账号、租户、成员、角色与所有 requiredKeys 的同一快照。动作结果为各键范围交集，任一缺失拒绝。一个 Decision 供前读、写入和返回复用，tenant/owner 条件先于分页。
5. own 是“获授权成员本人的记录”，不是把授权人的记录交给别人。授予比较的是范围级别 own ≤ own，不是两人的实际行集合包含；不支持指定第三人 owner 的范围表达式。create 始终写当前租户、当前账号 owner，禁止 body 伪造。
6. 无动作权 403；已获动作权但单资源超范围 404；未登录/无效会话 401；存储/IdP 故障 503。保留 DTO 白名单、严格 JSON、版本冲突 409、事务审计与分页协议。

### 3.2 唯一日常授予规则

所有普通角色创建、编辑、分配都满足：**具备该管理操作的 requiredKeys，且授出的每个键本人拥有、范围不超过本人；不能修改自己的分配。** 管理键不等于代授能力；本人多角色有效并集就是唯一可授边界，不再维护另一张委派上限。

- 创建角色：完整新矩阵 ≤ 本人 E；编辑角色：完整旧矩阵和新矩阵都 ≤ 本人 E，防止低权管理员接管高权角色。分配/撤销：所有 changed 项对应的完整角色矩阵 ≤ 本人 E；未改分配不要求重新覆盖。允许降权操作，但不借此越级管理高权角色。
- 禁止通过角色间接改自己：本人持有该角色分配（包括停用成员下暂停的分配）时，不能修改其矩阵、启停或删除；只改名称/说明可行。可复制为新角色后分配给别人。平台管理员和所有者角色本身不可编辑/停用/删除。
- 分配给自己、撤销自己的分配、改变自己成员启用状态、移除自己均拒绝；普通开户操作不能连带授自己角色。日常所有者已经具有全量权限，不再需要第二人替他增加业务权。其他管理员没有的权力仍须向所有者取得，这是边界，不新增审批流程。
- 恢复成员会恢复其全部分配，必须在事务内检查每个保留角色的完整矩阵 ≤ 操作者 E，且需 assignments.manage；不能用停用/启用绕过授予检查。恢复账号/租户由全局治理执行，属于恢复被冻结权限，不修改分配，页面展示影响摘要并审计。
- 停用/移除别人同样检查其全部角色与成员管理键（移除还需 assignments.manage），不能通过这些入口删除更高权者；没有分配的成员只需 members.manage。停用不改分配，移除删除全部分配。移除后重新加入创建新成员 ID，原分配不会复活。
- 编辑共享角色考虑全部持有人，包括暂停的分配；提交返回影响人数；仅同时拥有 members.read 与 assignments.read 时返回成员明细，roles.read/manage 不隐含人员或分配读取权。version 冲突保留草稿。角色矩阵一次替换，不能靠多次局部改动避开完整矩阵检查。
- 人员离职不递归撤销其过去授予别人的权限；这些是本租户持有的分配。审计可追溯，平台/所有者可以清理。否则将重新引入难理解的委派链。

### 3.3 显式治理边界（C1 已确认）

“平台没有租户业务权”与“平台可把自己指派为所有者”意味着不能把日常同层授予规则按字面用于所有治理操作。以下是用户要求能力所必需的**显式例外**，不可暗藏在 Guard 中：

| 入口 | 被持有的权限 / 建立的事实 | 限制 |
| --- | --- | --- |
| `starterctl init` | 操作员建立第一位平台管理员 | 初始化只成功一次，首次用部署允许的本地入口建账号；provider后续仅页面管理。无HTTP管理员bootstrap、手工sub绑定或非空平台接管。 |
| 平台页面开租户 | platform.tenants.create 建立租户、内置角色、首位成员与所有者分配 | 完整单事务；必须指定启用账号；没有“先建无所有者租户”中间态。 |
| 平台页面“加入租户” | platform.tenants.addMember 为选定UUID建立零角色成员 | 只创建新成员，不恢复暂停分配/代授自定义角色；目标可为本人，记录平台来源和原因。 |
| 平台页面“指派所有者” | platform.tenants.assignOwner 授出固定租户所有者角色 | 只允许新增/恢复所有者，不可代授任意租户自定义角色；目标可为本人。需填写原因、版本确认，写明将获得全量业务权。 |

上述治理操作记录明确action/source，不伪装为平台已拥有`projects.*`。C1已确认：指派自己为所有者是日常“不能修改自己的分配”的显式在线例外；平台也可只建零角色成员等待租户授权，不能顺带恢复旧分配或代授自定义角色。

平台来源的成员与所有者分配都标记“由平台指派”，包含首次/最近指派者、时间、原因和审计链接；租户成员页持续可见，即使后来普通编辑也不抹去来源。成员移除后重新加入可查历史审计；同一成员暂不支持清除来源标记。租户所有者可移除平台加入的人（包括该租户的一个所有者），仍遵守至少一名所有者保护。

### 3.4 最后管理员、并发与审计

- 平台至少一个**账号启用、未删除且有平台管理员分配**的人；每租户（包括停用租户）至少一个**账号启用、未删除、成员启用且有内置所有者分配**的人。不能用自定义等价权限矩阵冒充所有者计数。外部 IdP 的实时可用性不能成为本地事务可保证的事实。
- 启停账号/成员、删除分配、移除成员均检查提交后的计数。平台停用账号若使任一租户零所有者，整体 409，返回平台可见的需交接租户 ID/显示名，不披露业务；界面仅显示名称并链接租户详情，ID只在详情显式展示/复制。先在线指派继任者，再停用。
- 推荐首版所有身份/租户/角色/分配写入串行锁一个既有平台设置行；PostgreSQL `SELECT ... FOR UPDATE`，SQLite `BEGIN IMMEDIATE`。锁后重读操作者、目标、版本、全部受影响计数；账号停用和跨租户写均用同一锁顺序。牺牲管理写并发换取可靠简单；业务 CRUD 不拿这个锁。
- version 是普通乐观锁，非 generation。成员、角色、账号、租户独立 version；每位成员另有分配集合 version，替换/移除/重新启用时递增，避免并发覆盖。单事务验证 version、授权、全部计数、写变更与审计。初始化也使用该锁。不存在“先检查再另外提交”。
- 登录/自助关联先在锁外完成密码验证或远端OIDC交换、按provider能力检查，发会话前锁内重读账号、凭据/绑定version与flow发起会话。变化则拒绝；并发重置/解绑不能签发旧凭据会话。G1续期以会话version/租约串行处理，提交前同锁重验；网络不占治理锁，普通读和退出不拿治理写锁。
- 审计写失败则全部回滚，禁止成功响应后异步补审计。认证失败另记脱敏安全日志；它不伪装为事务成功事件。
- 撤权在下一次服务授权检查生效；已通过检查的请求可能完成，不承诺跨请求、数据库与 IdP 线性一致。业务关键写仍以既有单 Decision 约束前读/写，不把角色存在性缓存到 token。
- 平台不提供租户硬删，本期只停用/启用。硬删账号、业务 owner 重分配、账号合并均排除，避免审计与历史归属悬空。

## 4. 典型使用流程

1. **首次安装**：离线install/migrate后，以mixed（或先local）且allow-local-password-login=true运行`starterctl init`建立首位本地平台管理员，首登强改密码。进入“平台→身份提供方”测试/保存首个IdP，mixed下自助关联并实际验证外部登录后，才按部署政策切oidc/关闭本地入口。init不认邮箱/显示名、不输入sub、不创建IdP人员；只成功一次，全部审计。零provider时不凭空提供外部入口，也不把任何首次JIT者自动升管理员。上一版“纯oidc先JIT再init”因P1的首次配置闭环被本流程覆盖。
2. **开租户**：平台按显示名/邮箱找到已有启用UUID（含裸账号），或在local/mixed先建本地账号；服务端按显示名生成slug，输入首位所有者后原子建立完整集合；基础slug已占用时在同一治理锁事务内追加随机短后缀（第16节），API不接受客户端ID。OIDC人员先在IdP存在并登录，无外部开户按钮。
3. **组建团队**：所有者建自定义角色；有accounts.search者搜索全站显示名/邮箱，选UUID加入本租户。local/mixed也可内联开户：先全局创建裸账号/凭据，再将其选中并显式提交加入；初始roleIds需assignments.manage及可授边界，添加与初始分配同事务失败全回滚，但已创建账号保留为裸账号，页面明确提示。同名/邮箱不自动选中或合并。
4. **日常授权**：矩阵展示可授范围，提交分配集合version原子替换changed项，服务端锁内重算。平台普通加成员只给零角色，业务权限由租户授予或显式所有者指派产生。
5. **停用与移除**：成员停用暂停、启用重验后恢复、移除删分配，保留业务owner和审计；账号停用只停Starter访问，不改IdP人员；租户停用保留结构。最后管理员/所有者与审计保护保持。
6. **本地密码**：仅local/mixed建立本地凭据，正常创建必填唯一username；临时密码由服务端crypto/rand生成（第16节），24小时有效，首登5分钟受限改密会话，完成后撤旧会话重登。密码12–72个UTF-8字节，无控制字符、bcrypt保存；租户不能重置已有全局凭据，外部账号无本地reset。
7. **外部登录/自助关联**：默认JIT裸账号，未加入租户显示“尚未加入任何租户，请联系管理员”；mixed本地用户从“我的账号”重新验密码并完成独立外部flow才关联。误建裸账号先平台解绑再自助关联，不搬旧成员/角色。多个provider从首版可选。

## 5. OIDC 串联（Keycloak 为例）

C3/C4/C6、G1和在线provider管理已确认。无预绑定或手工输入sub；provider只在平台管理，部署配置只保留全局边界。

### 5.1 人员权威、部署模式与多个 IdP

**外部 IdP 管人员与外部凭据，Starter 只管应用访问和授权。** OIDC 的本地账号是 `(issuer,sub)` 对应的 UUID 访问记录，不是另一套人员目录。Starter 的 enabled 只控制 Starter 访问，不修改 IdP 用户状态。local/mixed 仍可管理本地密码凭据，不把这项能力扩展成外部开户。

| 模式 | 开户 / 登录 / 管理 | 边界 |
| --- | --- | --- |
| local | 部署开关允许时本地密码登录；平台/有accounts.create的租户管理员可建本地账号，临时密码由系统生成 | 不开放外部登录；数据库可以保留provider，页面管理不等于启用外部登录模式。 |
| oidc | 登录页列出所有 providers；首次外部登录默认 JIT 裸账号，平台看全部账号并将人加入租户 | **不提供开户、密码设置/重置或手工绑定**；人员创建、密码、资料修改都在 IdP。停用只停 Starter 访问。 |
| mixed | 本地入口与所有 provider 入口并列；首次外部登录同样默认 JIT；本地密码用户可从“我的账号”明确关联外部登录 | 平台/租户开户仅创建本地账号与本地凭据；无本地凭据的外部账号不能通过 reset 偷加本地登录方式。 |

首版不调用 IdP Admin API，不实现双向人员同步、外部组授权或自动关联同名人员。已确认 C5 不做 SCIM、事件监听、周期对账或组/角色映射；这不取消 JIT 与本地访问暂停。严格oidc且部署关闭本地应急入口时，IdP故障没有本地密码旁路；mixed 的外部用户被停用也不会自动禁用其已经存在的本地登录方式。

**一开始就支持多个 IdP**：每个provider有独立UUID、名称、精确issuer、client ID、数据库加密secret与callback，登录页完整列出。provider id/issuer 不重复；同一 issuer 的多个不同 client 若要并用需另行定义 pairwise sub 语义，首版拒绝重复 issuer。provider id 不是身份键，稳定身份仍是 issuer/sub。一个 Starter UUID 可经明确自助关联拥有多个 issuer 的身份；相同 sub 在不同 issuer 下绝不合并。

部署配置草案（P1已确认：**不含providers、client ID或client secret**；身份提供方只在平台页面管理）：

```yaml
starter:
  auth:
    mode: mixed                      # local | oidc | mixed
    allow-local-password-login: true # 部署级本地登录/应急开关，页面不可关闭
  oidc:
    public-base-url: https://app.example.com/api
    session-key-env: STARTER_SESSION_KEY
    provider-secret-key-env: STARTER_PROVIDER_SECRET_KEY
    session-ttl-seconds: 900
    max-session-seconds: 28800
    ssrf:
      allowed-https-ports: [443]      # 额外端口也必须由部署明确允许
      allowed-private-targets: []     # 仅部署可设FQDN+端口+CIDR组合白名单
```

`mode`决定产品提供的认证/开户能力：local不开放外部登录；mixed外部登录与本地开户并存；oidc不提供开户/密码重置。部署级allow-local-password-login另行控制已有本地凭据能否登录：在oidc中显式打开时仅作应急入口，不恢复页面开户/重置。默认mode=local、该开关=true；选择严格外部认证时显式设oidc/false。local/false无登录方式，启动拒绝。这个开关只由部署变更，不能被provider页面修改；外部Cookie无效时仍禁止自动回退，必须主动退出后选择本地入口。

provider新增/编辑/启停提交后运行时生效，不重启；改变部署mode/应急开关/密钥/SSRF白名单才属于部署配置变更。数据库可以暂时零个provider，不能要求启动时预先配置一个。首次安装必须先用local或mixed且允许本地登录完成init，再登录平台在线创建首个provider、成功关联验证，最后按部署政策改为oidc或关闭本地入口。不得为解首次安装循环另加provider YAML、离线provider导入、默认公网IdP或自动首位管理员。

每个provider独立UUID、名称、精确issuer、client ID、加密secret、首次裸账号开关（缺省true）、claims映射及固定callback。相同issuer全库唯一，包括停用项；issuer创建后不可改，换IdP新建provider，历史绑定不能按名称/邮箱迁移。首版支持至少两个provider，并分别测试。某provider关闭自动建裸账号只拒绝未知pair的普通登录，不影响已绑定账号登录；mixed明确自助关联仍按双重证明规则执行，不偷偷JIT。

### 5.2 首次登录：默认创建裸账号

1. 用户选择 provider，完成 Authorization Code + S256 PKCE、一次性 state/nonce 与 ID token 验证；G1 有 endpoint 分支还在建立会话前 introspect。全部通过才查**精确 `(issuer,sub)`**。
2. 已绑定到启用、未删除 Starter 账号时，使用原 UUID 和本地授权。账号停用不能另建替身绕过；已解绑身份走第 5.3 节，不自动 JIT。
3. 从未见过该pair且provider.allow_jit=true（默认）时，同事务创建裸UUID、身份关联、验证资料快照与审计，**不创建成员或任何角色**。allow_jit=false则拒绝未知pair普通登录，不建立半账号；已绑定登录及明确self-link按各自规则。并发首次登录只收敛为同一账号。
4. 无平台分配、无租户成员的用户固定落在“**尚未加入任何租户，请联系管理员**”页，可查看自己的 UUID、可空显示名/邮箱和退出；mixed 的本地用户可在“我的账号”发起自助关联。无成员不等于无权登录。

OIDC 账号**没有 Starter username**，不生成随机用户名，也不把 preferred_username/email 当身份。账号内部始终只用 UUID。username 仅存在于可选本地密码凭据中：OIDC-only 为无凭据行/NULL；本地登录必须有符合规范的唯一 username。相同邮箱/用户名来自另一个 issuer 仍生成另一个 UUID，这是明确选择；搜索看到同名行不意味着可合并。

### 5.3 mixed 自助关联、平台解绑与误建裸账号

“我的账号 → 添加外部登录”仅接受**已经通过本地密码登录的正式会话**，OIDC-only、强改密码会话不能借此新建本地凭据或接管另一个账号。

1. 近期重新验证当前账号本地密码（推荐5分钟窗口），固定本地 session hash、account UUID、凭据 version 和 provider；新建 purpose=link 的一次性服务端 flow。不能仅凭现有浏览器 Cookie 判定本地密码已验证。
2. 独立外部state/nonce/S256 PKCE回调验明provider的issuer/sub，服务端在flow保存加密的短期验证结果并标记callback已消费。返回“我的账号”后，页面自动以原本地x-token调用complete接口；它必须匹配发起session，防GET回调无法带本地header时错误使用另一个账号。浏览器不传targetAccountId/sub，不展示额外人工审批。
3. complete在治理锁内重读账号、密码version、同一本地会话、重新验证时限与外部pair：未见过或平台明确解绑的身份才可绑定给发起账号；本账号为幂等，其他账号409。完成/过期删除flow；同一callback或complete不可重放，切换账号不能完成旧flow。不会自动转移或搬成员/角色。
4. 成功只增加登录方式、更新已验证资料快照与审计，保持本地 UUID、成员、角色不变。link 回调不得错误进入 JIT 创建另一账号；purpose=login 的回调也不能当 link 使用。

平台保留**解绑**入口（需 manageIdentities、原因、version）：删除该身份全部 Starter 会话，将稳定身份记录置 unlinked/account_id=NULL，并保留 issuer/sub 唯一记录和审计。旧草案“关闭后永不再关联”已废弃；已解绑 pair 的普通登录拒绝 JIT，提示从本地账号发起关联，避免解绑后下一次登录又误建裸账号。只有再次完成上面双重验证才能关联到另一 UUID；平台没有输入 sub 的绑定/直接转移接口，不支持其他账号合并。

误建裸账号处理：用户先登录外部得到裸 UUID；平台核对后解绑，用户再以目标本地账号登录并自助关联。旧裸账号只要没有任何成员/分配且失去最后登录方式，可在同事务停用并标注“已解绑，无登录方式”，保留记录和审计；不复制/删除业务数据。一般账号失去最后可用方式则409，先完成替代方式；尤其不能借解绑撤尽最后平台管理员/所有者。平台解绑不能自动复活或启用旧账号。并发 JIT/解绑/link 必须同锁并重验绑定 version；旧会话不能在新关联后换用新账号。

### 5.4 页面操作与人员查找

| 操作 | local / mixed 的本地凭据 | oidc / mixed 的外部身份 |
| --- | --- | --- |
| 创建 | 在线创建本地凭据裸账号；租户内联开户再显式加入当前租户，取消加入保留裸账号 | 不提供外部开户/手工sub绑定；由IdP建人，首次登录JIT裸账号。 |
| 重置密码 | 只重置已有本地凭据，首登强改；租户管理员不能重置已有全局账号 | 不显示外部重置按钮；去IdP管理，不调用Admin API。 |
| 停用账号 | 暂停该UUID全部Starter访问并撤会话，分配保留 | 完全相同；不改外部人员enabled，不影响其他应用。 |
| 添加登录方式 | mixed本地用户明确自助关联外部身份 | 外部账号不经平台密码重置获得本地方式；多IdP可经本地会话逐一明确关联。 |

**搜索规则已覆盖旧“仅完整用户名添加”决定。** 平台账号列表可见全站账号（包括裸账号、停用账号和解绑保留记录），按显示名/邮箱搜索，选中 UUID 后直接加入指定租户。平台加入仅建立零角色成员，来源“由平台指派”；要给所有者必须另走已确认的专用治理入口。平台不能任意代授租户自定义角色。

租户管理员具有 `accounts.search`（依赖 members.read/manage）时可按显示名/邮箱搜索**全站账号**，不以已加入某租户为前提；页面只显示**显示名、邮箱、是否已在本租户**。响应另外带不可作为凭据的 accountId UUID 用于提交选择，不显示 username、sub、provider、全局停用状态、其他租户或角色。搜索本身不创建成员或授权；添加必须提交选中的 UUID，由服务锁内重验启用状态/成员与权限。已在本租户包含其停用成员；不把搜索中的 inTenant 标志当写入时事实。全局停用/无法加入统一返回冲突，不因搜索能见就可加入。

显示名/邮箱来自每次成功外部登录的**已验证声明快照**（字段按provider配置，可缺失为NULL），仅显示/搜索，不用于匹配身份、授权、找回密码或邀请；email_verified也不是身份凭据。每个身份保留快照，账号显示投影取最近成功登录的那一份（确定性时间/ID排序）；missing claim 会清空该份值，不回退成用户名或另一个人的邮箱。账号投影同事务刷新，解绑后按剩余身份重算，没有则清空；本地新账号可填写本地显示名/可选邮箱，但外部成功登录后其展示由验证快照驱动，不接受管理员覆盖外部资料。相同邮箱允许多个账号，结果必须分行，不做去重合并；缺失全部资料仍可在平台完整列表以UUID行占位识别，租户搜索不会因此捏造名字。

搜索是已确认的便利性/隐私取舍：有权限的租户管理员可以枚举跨租户人员目录及邮箱。需有限q（2–100字符）、字面子串匹配、limit/offset（最多100/页）、限流、安全日志与最小返回字段；不提供未登录目录、无限导出或成员/权限推断。账号/身份目录与业务记录隔离；**不再声称租户对全站人员存在性保密**。

### 5.5 G1 已确认：通用 OIDC 与按能力检查

目标是通用接入符合所选安全profile的 OIDC IdP，Keycloak只是集成例子，不把“Keycloak introspection 特定字段/RS256-only”当作OIDC定义。保留成熟库、Authorization Code + S256、精确issuer/aud/azp、签名、expiry/iat、nonce/state、可用时at_hash验证；安全签名算法白名单与client认证方式按provider支持配置，不接受alg=none，不把任意URL/token视为可用IdP。多租户Entra部署使用明确tenant issuer，不能接受未约束的动态issuer。发现/交换/续期/introspection保持超时与不跟随重定向，不向重定向目标泄漏client secret。

当前 `server/internal/starter/externalauth/config.go:143` 附近把 discovery 中 introspection URL 与 auth/token/JWKS 一起强制校验；缺失便失败。实施需改成：必需端点仍检查可信HTTPS（开发仅loopback），introspection **存在时才要求合法且可用**；字段缺失不是启动错误。端点声明后不合法/故障不得降级到无端点模式。配置secret/客户端认证失败同样不降级。mode由部署决定，provider及已测试metadata在DB；会话固定当时provider认证revision/能力策略，安全配置变化须撤会话，不由请求选择较弱分支。

| provider 能力 | 建立与后续检查 | 失效代价 |
| --- | --- | --- |
| 有 introspection_endpoint | 登录验证ID token并introspect；之后**每个受保护请求**都introspect，无active缓存，照常实时查Starter账号/绑定/成员/角色。默认不保存refresh，到期重新登录 | IdP返回inactive后当次401；网络故障503，无外部Cookie到本地token回退。已通过检查的并发请求可能完成。 |
| 无 introspection_endpoint（如Google/Entra此类接入） | 登录时验证ID token后建默认15分钟短会话；周期内凭本地opaque会话与实时Starter状态，不逐请求验证外token。到期必须refresh成功才开下一周期；未获refresh token则到期重新发起OIDC登录 | **IdP停用后最长一个会话周期才失效**是部署目标，前提为停用/撤销已传播且IdP在下一次refresh/新认证时拒绝；不是逐请求失效。若IdP仍允许续期，可能跨越多个周期，不能宣传15分钟硬保证。 |

无endpoint分支每个周期最长 `min(配置TTL,该次token响应中有效的expiry)`；首次还受已验证ID token expiry约束，不能按每次业务请求滚动延长。建议保留当前60–3600秒配置边界，默认900秒。到期入口可由受保护请求中间件触发续期（写请求需先验证Origin），但在成功前**不执行原业务操作**；显式refresh接口同样先校验Cookie/Origin，只能用服务端已存token，不能提交外部token作为凭据。Cookie的opaque定位符可保留到绝对到期，expires_at之外仅允许尝试续期而非访问业务；必须再设absolute_expires_at（部署级推荐8小时），达到后删除会话并重新登录。

默认 scope 按 provider 能力推荐：连接测试发现有 introspection_endpoint 时为 `openid profile email`，无端点时追加 `offline_access`。省略 scopes 表示采用该默认值；管理员显式提交的列表（包括移除 offline_access）保留原样。回执及保存候选绑定最终推荐列表，页面展示测试后生效的列表。Keycloak 普通 refresh token 不需要 offline_access，有端点路径不默认申请它。Google 等还可能要求 `access_type=offline` 或 `prompt=consent`，须按 IdP 文档设置连接选项。ZITADEL 测试 OP 验证推荐默认值取得并轮换真实 refresh token，也独立验证管理员显式使用最小 scope 导致缺失的路径；不篡改 OP 签发规则。

连接测试只做 discovery/JWKS，无法在没有人员授权时证明 refresh token 获取；无端点测试/保存页明确解释这一限制及所需额外参数，保存后须实际登录核实。每次成功的无端点登录，在登录事务内保存 provider 的最近续期观察 `renewal_status`（unverified/available/unavailable）与观察时间，并写 `provider.renewal_observed` 审计，不存 token。列表与详情对 unavailable 明示“无法续期，会话到期即需重新登录”；available 仅表示最近登录取得 refresh token，不保证其他人员或未来续期。连接变更或重新启用重置观察，纯名称编辑保留；观察不改变配置 version/auth_revision、不参与授权或有效性判定。新增追加迁移0013，历史0012字节不改。

首次登录后 `/starter/me.externalSession` 只返回检查方式、是否可续期和本周期到期时间；缺失 refresh token 时所有页面（含裸账号）立即提示到期重登。仍允许当前短会话，无失败宽限；展示不返回 token、密文或定位摘要。

refresh token只存服务端AES-GCM密文，AAD绑定session hash/provider/身份；不进浏览器、日志、审计。只在无endpoint分支按provider要求申请续期权限（有些用offline_access，有些需要access_type=offline等受控固定参数），不保证每次登录都返回refresh；缺失不能伪造“已续期”。Google的refresh获取条件并非所有IdP通用，见[Google OIDC文档](https://developers.google.com/identity/openid-connect/openid-connect)。

同一会话续期以version/CAS和限时refresh租约串行化，远端调用在锁外；成功后锁内重验原session未删、账号/身份版本、租约owner、有效期，保存轮换后的密文和下一周期，审计后才放行。并发请求不重复消费一次性refresh；租约超时、响应丢失或轮换结果未知，不盲目重试旧token，结束会话重新登录。Starter停用/解绑/退出若先提交，续期不能重建被删会话。

续期invalid_grant/拒绝或验签/身份不符即删会话并401；网络/上游故障当次503且**不放行过期会话**，结束本地会话要求重登，无失败宽限或本地JWT回退。返回新ID token时验证签名、issuer/sub/aud仍对应原身份，iat/exp有效，返回auth_time须对应原认证；nonce可缺失，返回时须匹配原nonce。协议允许refresh响应不含ID token：保留原验证身份，可信token端点成功响应延长应用会话，不声称验证了新ID token，资料也不从未验证access token解析。见[OIDC Core §12.2](https://openid.net/specs/openid-connect-core-1_0.html#RefreshTokenResponse)。

通用introspection按[RFC7662](https://www.rfc-editor.org/rfc/rfc7662)校验active与可用的token绑定声明，不能要求所有IdP都返回当前Keycloak组合iss/sub/client_id/aud/exp；若provider不能提供可验证的client/subject绑定，需要适配profile与测试，不能静默删除绑定校验。为避免冒充“任意IdP零配置保证”，上线需记录discovery、认证方式、scope/claims与撤权实测。IdP停用能否使refresh失效及传播时间取决于其策略；[Entra撤销说明](https://learn.microsoft.com/en-us/entra/identity/users/users-revoke-access)区分应用会话、token与同步，支持上述条件边界。

这不是增加SCIM/事件/组同步：Starter账号enabled仍由平台管理，外部人员停用不自动改本地状态；mixed已有本地密码仍有效。需要严格一处停用所有方式应选oidc并验证IdP撤权/续期行为，或另案增加生命周期同步。

### 5.6 资料、多 issuer、退出与运维

- claims映射每provider独立配置，默认name/email/email_verified；缺失、类型不符的可选值为空并记脱敏诊断，不导致无资料人员被拒绝登录；有限长度/控制字符清理且按文本渲染防XSS。必需iss/sub/aud/exp不允许通过映射改名或省略。
- 同sub不同issuer建立独立账号，跨issuer同邮箱也不关联；关联只能经mixed本地账号的双重证明流程。停用或删除IdP人员不会清除Starter分配/业务owner/审计；裸账号和残留记录由平台看到，不做自动授权清理。
- 浏览器仅有opaque HttpOnly外部会话Cookie，数据库保存会话hash与AES-GCM加密access/可选G1 refresh token，密文绑定session/provider/身份；生产__Host-、Secure、SameSite=Lax、Path=/，Cookie写请求精确Origin；本地管理仅显式x-token，不接受开发Cookie代替。无效外部Cookie不自动尝试本地凭据，用户须显式退出后再选登录方式。
- C7已确认：本地用可撤销opaque x-token，正式默认1小时，无隐式续期；强改密码会话5分钟只许change-password/logout。外部续期是G1新增的能力分支，不改变本地会话策略。
- 退出Starter只删当前会话和本地token/Cookie，不退出全局SSO（本地退出原语义）；账号停用/本地改密与重置撤所有Starter会话，解绑撤该身份会话，也删refresh密文。失效/过期Cookie仍可在精确Origin检查后幂等清理。现有独立切片新增**显式 RP-Initiated Logout（统一退出）**：仅在当前外部会话 live 且 provider discovery 提供合法 `end_session_endpoint` 时，签发服务端一次性 state（`starter_oidc_logout_states`，绑定 profile/provider/发起时 auth_revision/account/session 摘要/服务端5分钟 TTL/单次消费与原子 audit），返回标准 `client_id` + 固定 `<PublicBaseURL>/starter/auth/logout/callback` + 随机 state 的 IdP 原生 URL（不存/不发 `id_token_hint`），回跳经严格单 `state` 查询/state Cookie/事务绑定校验后删除精确当前会话并写 `session.logout` scope=unified 审计；不支持或失败保留本地退出并明确 unsupported/failed。仍不提供 front-channel/back-channel logout 或“全局≤10秒”承诺，不提供 P4 同源/受限前通道；回跳只是浏览器关联和本地清理证明，不签名证明 OP 全局退出。
- IdP停用最后所有者不受本地事务控制；绝不为凑人数放行失效会话。平台可显式指派其他可用UUID，建议多位管理员但不强制第二审批。oidc模式全部provider同时不可用时需IdP/部署恢复，不提供非空库init绕过。

### 5.7 平台在线管理身份提供方（P1/P2已确认）

新增“平台 → 身份提供方”。内置平台管理员持有 `platform.providers.read/manage`（manage依赖read）；普通租户角色不能获得这些键。页面提供新增、编辑、启用/停用、连接测试，**无物理删除**。基本字段为名称、issuer、client ID、client secret、是否允许首次登录自动建裸账号、显示名/邮箱/email_verified声明字段；可选高级字段为scope、受支持token端点认证方式/算法白名单与续期所需的固定参数。不得允许任意请求头、任意HTTP目标、租户/角色映射或任意OAuth参数覆盖state/nonce/PKCE/redirect_uri。

**测试与保存**：

1. 新增、连接字段编辑、重新启用先对连接候选做连接测试，所有网络复用第5.8节安全client：discovery返回issuer必须与输入精确一致，必需端点和可选introspection端点均验URL；抓取并用成熟JOSE库解析JWKS，至少一把可用且符合算法策略的公钥，拒绝畸形、仅私钥/对称密钥、空集合及超限响应，保留TLS校验。只返回脱敏通过/失败与能力摘要。**discovery+JWKS通过不证明client ID/secret或具体管理员能登录**，UI明确标注需实际登录验证，不能虚报“凭据已验证”。
2. 成功测试产生5分钟、操作者绑定、一次性checkId，保存服务端加密候选与经过校验的metadata，包含原provider version、部署SSRF策略指纹及连接候选HMAC；失败不保存provider或有效check。secret可在本次输入，编辑省略表示保留旧值，空串不等于清除或已设置。测试不把输入secret发给discovery/JWKS站点。
3. 保存提交checkId（需要时）/expectedVersion、非连接字段与reason。连接字段为issuer、client ID/secret、scope、端点认证方式/算法/续期参数与已验metadata；名称、审计原因、allowJit及可选显示声明映射为非连接字段。新增/连接变化/启用必须持有有效checkId；锁内重验权限、连接候选HMAC/版本/策略、issuer不可变/唯一和防锁死，写provider/审计并消费check。纯非连接编辑无需重新测试或checkId，但仍带expectedVersion；锁内将提交的所有连接字段与当前DB逐项比较，确实未变才保存，不能相信浏览器“没有变化”。名称/原因等改变不使已通过的连接测试失效；连接变化、过期、并发编辑或失败不得保存。启用一律重新测试。
4. 停用是独立的本地撤销操作，不是保存一份新连接配置：只需版本、原因与防锁死，**不依赖失联IdP再次通过网络测试**。它不能借机更改issuer/client/secret/端点；新增、连接字段变更和启用仍严格测试后保存，纯非连接编辑按上一步校验。这使故障provider可以下线，不以远端响应决定能否撤销信任。

**secret只写不读**：

- 用环境变量提供的32字节密钥进行标准库AES-256-GCM加密；与会话密钥分开配置。数据库存nonce/密文与key ID，AAD含provider UUID、不可变issuer、用途及加密格式版本；每次加密随机nonce。API/页面/审计/连接测试响应均不返回明文或密文，仅 `secretConfigured=true` / “已设置”。清空输入不会删除既有secret；轮换显式输入新值，审计只记secretChanged。
- 密钥缺失/格式错误或解密失败不得跳过验证；涉及该provider的测试/登录失败，不能降级到匿名或本地。密钥本身不入数据库、配置文件或Git；旧key保留到所有ciphertext离线重加密完成，轮换只做受控重加密，不改issuer/绑定。只保存key ID不是返回secret。provider配置/测试仓储关闭SQL参数日志，错误、追踪、浏览器草稿均不带secret；提交后清空密码输入。

**运行时与停启**：

- DB是provider权威。登录列表、登录开始/回调、每次OIDC会话认证和续期都读当前enabled与认证配置revision；进程内SDK/JWKS缓存只按provider UUID/认证revision索引，不能缓存“启用即放行”。每个进程下一次请求都按DB见到提交；无需控制器、消息广播或重启。DB不可用则503，不用过期配置继续授权。SDK重新discovery时要核对已测试的端点快照，端点漂移须重新测试保存，不能绕过配置审阅；相同JWKS URL的正常公钥轮换由成熟库更新，仍走安全transport。
- 普通version用于编辑冲突；`auth_revision`仅为技术缓存/凭据变更标记，涉及client ID/secret、端点、认证方式、scope/算法等变化才递增。不是恢复成员权限的generation。此类变更撤销该provider全部session/flow，并要求重新认证；名称、JIT开关和claims映射不扩权，普通version增加、待完成flow失效，已验证会话不因改名称被强制退出，资料映射在下次成功登录应用。
- P2：停用原子设置enabled=false、删除该provider所有会话（含refresh租约/密文）和login/link flow，绑定/历史资料/审计保留。停用后列表不展示入口，直接访问旧callback或续期均拒绝，已经通过检查的并发业务请求可能完成。重新启用通过新测试与保护后恢复入口/原绑定，旧会话绝不复活。没有DELETE API，也不重用provider UUID或重复创建相同issuer绕过停用。

**防锁死**：

- 锁内检查提交后至少一个启用、未删除、持有平台管理员分配的账号有**当前部署允许的登录方式**：本地路径要求部署开关允许、username/hash存在且临时凭据未过期；外部路径要求账号有bound身份、对应provider启用，并曾成功验证该provider当前auth_revision。当前已登录session本身不算未来可登录路径，连接测试通过不算人员登录证明。
- 停用provider、解绑/停用平台管理员、移除其最后凭据都用同一治理锁和这一规则；两provider同时停用的竞争至多一个可成功。会使最后路径失效的操作409、返回最小治理提示，不能在页面关闭本地部署开关来绕过。
- 编辑唯一外部登录路径的client ID/secret等也会使原认证证明过期，所以要求另一个已经可登录的平台管理员路径（可为同账号的另一provider，或部署允许的本地应急凭据）。先验证备用，再轮换；不把一个尚未实际登录成功的新provider计入兜底。仅改名称/claims无需此凭据轮换限制。
- “可登录”在本地只能证明路径与历史验证成立，不能保证远端用户未被禁用、IdP此刻可用或密钥未被外部轮换；不对每次停用在锁内向所有IdP发网请求。部署关闭本地应急开关时须预检并实际验证备用登录；此开关变化不是页面权限能拦截的。所有provider故障时通过部署重新启用**已有**应急本地凭据恢复，不允许非空库init接管或免密登录。

新provider的信任边界：平台管理员可引入新的认证源，但只能为该源首次成功登录建立裸UUID。不能指定existingAccountId、默认tenant/role、外部组映射；不同issuer即使声称相同sub/email/名称也不能接管既有绑定。平台新增或改配置仍是高信任操作，全部审计；真正得到既有UUID只能通过原本地凭据+外部验证的自助关联，不按声明“像同一人”猜测。

### 5.8 SSRF与出站HTTP边界

- 生产issuer与discovery的每个authorization/token/JWKS/introspection等端点只允许HTTPS；拒绝userinfo、fragment、畸形/非HTTP URL，issuer还拒绝query；端口缺省443，其他端口须部署明确允许。不因为顶层issuer看起来安全就信任metadata内的URL。开发仅保留现有development loopback HTTP例外，不允许production或公网HTTP、任意私网HTTP；TLS始终验证证书。
- 默认拒绝IPv4/IPv6私网、loopback、链路本地、未指定/多播、保留/非公网目标及云metadata地址；处理IPv4-mapped IPv6、混合A/AAAA和DNS别名。**每次解析与实际建连都检查**，默认任一解析地址不合规便拒绝；连接时验证真实目标IP防DNS rebinding，不能先校验域名再交给另一个默认client重解析。
- 内网例外只能来自部署 `allowed-private-targets`，每项精确FQDN+端口+CIDR（IP字面量同样限定），不能由平台页面编辑，不能用单个host通配或全网CIDR放开所有metadata访问。白名单不会关闭TLS；loopback HTTP仅development例外。每次请求仍受白名单与IP策略约束，测试时的公网IP不能永久豁免后续DNS结果。
- 禁止服务端跟随3xx重定向，包括跳去内网；也不向新origin转发client secret/Authorization。token、refresh、introspection、JWKS自动轮换与在线测试**共用同一安全transport**，禁用未经审核的环境HTTP_PROXY/HTTPS_PROXY，避免代理绕过拨号检查。客户端授权重定向只去已验的authorization endpoint，callback/return URL由Starter固定。
- 复用safeurl等维护活跃的SSRF库，并通过SDK可注入的`*http.Client`/transport适配（库选型见第14节），不能只在页面保存时做一次URL正则。标准库`net.Dialer.Control`为已核实的替代接入点，策略接线是胶水，不能另造一套URL/HTTP/TLS栈。对DNS/建连/TLS/总请求设超时，discovery/JWKS响应≤1MiB，限制连接数与解压后读取量；失败返回脱敏错误并审计测试结果。

## 6. HTTP API 草案

路径省略 `/api`。沿用 `{code,data,msg}`、真实 HTTP 状态码、列表 data 数组与 limit/offset；可用现有 meta.hasMore，无 total。受保护响应 `Cache-Control: no-store`。默认 body ≤16 KiB（角色 ≤64 KiB），拒绝未知/重复字段与尾随 JSON，列表 limit 1–100，offset 0–100000。认证密码请求 ≤4 KiB；不记录其正文或参数。

| 方法 / 路径 | 输入与行为 | 权限 |
| --- | --- | --- |
| GET /starter/me、/starter/capabilities | 当前账号、平台能力、启用租户 ID/显示名；capabilities 新协议不含 profile/Manager/generation | 正式登录；仅自己的上下文 |
| POST /starter/auth/login | username、password、captcha；返回正式或强改密码会话、expiresAt、nextAction | auth.mode 允许 local；统一失败信息、IP/用户名速率限制 |
| POST /starter/auth/change-password | currentPassword、newPassword；正式或强改会话，完成后重新登录 | 当前账号本人；OIDC-only 拒绝 |
| POST /starter/auth/logout | 本地退出：撤销当前会话，Cookie 精确 Origin，失效 Cookie 亦可清理 | 原语义不变，无业务返回，幂等；不联系 IdP |
| POST /starter/auth/logout/unified | 统一退出发起：请求严格 Origin、无 query/body 重定向/issuer/provider 输入；先走现有 live/introspection 认证，只有启用且 revision 匹配 provider 的 discovery `end_session_endpoint` 才签发服务端一次性 state 并返回 IdP 原生 logout URL；失败/不支持不清本地会话 | 不存 `id_token_hint`/原始 state 日志；无管理员代退/IdP API；provider 不支持明确 409 `unified_logout_unsupported`；本地会话只在成功回跳清理 |
| GET /starter/auth/logout/callback | 固定回跳：完整 query 只允许单一 state、校验 HttpOnly state Cookie；不调用 Authentication/introspection；事务内校验 state 未过期/未消费/profile/provider/auth_revision/session 绑定，条件删除精确会话 + 同事务审计；session-absent 只清理消费不写成功审计 | 固定 `/#/login?loggedOut=1` 仅 completed；失败/过期/重放/session-absent 固定 `/#/login?logout=failed`；无开放重定向/反射，不支持 front/backchannel |
| GET /starter/auth/providers；GET /starter/auth/oidc/:provider/login、callback | 多provider白名单；普通callback默认JIT；link流程由服务端purpose区分，不能按回调参数选择账号 | 第5节验证；无手工sub输入 |
| GET /starter/account；POST /starter/account/external-login（body providerId、password） | 我的UUID、可空资料、登录方式；POST currentPassword近期重验，生成绑定本地session/账号的link flow并返回授权URL | 仅mixed本地密码正式会话；密码/发起会话version固定，不能传targetAccountId/sub |
| POST /starter/account/external-login/complete | 回调返回后页面自动提交，以一次性flow句柄定位服务端已验证结果，不收外部身份/声明 | 同原发起x-token与flow Cookie/Origin，重验版本/期限后原子关联并消费flow，切账号拒绝 |
| POST /starter/auth/refresh | 仅G1无introspection分支，以已有Cookie定位服务端refresh密文；不接收外部token | 精确Origin、会话租约/CAS、未绝对到期；成功才延长，失败不放行 |
| GET /starter/platform/identity-providers[/:id] | provider配置、enabled/JIT/claims/版本与能力摘要；secret仅secretConfigured布尔 | platform.providers.read；无secret明文/密文、无部署密钥/白名单值 |
| POST /starter/platform/identity-providers/test | 连接候选：id?/expectedVersion/issuer/clientId/clientSecret?及有限scope/认证/算法/端点参数；编辑省略secret为保留；成功checkId五分钟有效，不绑定名称/原因/JIT/显示声明字段 | platform.providers.manage；同一安全HTTP client测试discovery/JWKS，失败无可保存receipt |
| POST /starter/platform/identity-providers；PATCH /:id | expectedVersion/name/allowJit/claims/reason及checkId?；新增/连接变化必须checkId，连接候选取服务端测试记录；仅非连接编辑可无checkId，锁内比对连接未变。issuer不可改，启用独立入口 | platform.providers.manage；锁内版本/防锁死/审计，失败不部分保存，无需重启 |
| POST /starter/platform/identity-providers/:id/enable | 测试成功checkId/expectedVersion/reason重新启用 | platform.providers.manage；防锁死与审计，原绑定保留，旧session不复活 |
| POST /starter/platform/identity-providers/:id/disable | version/reason，本地撤销、删该provider全部session/flow | platform.providers.manage；最后可登录平台管理员检查；无DELETE/issuer修改/部署开关API |
| GET/POST /starter/platform/accounts；GET /starter/platform/accounts/:id | GET全部账号含裸账号，按显示名/邮箱q搜索；POST username/displayName/email?/temporaryPassword仅建本地凭据 | platform.accounts.read/create；POST仅local/mixed；oidc不注册开户 |
| PATCH /starter/platform/accounts/:id | enabled/version只影响Starter；本地来源账号可改本地资料，OIDC快照只由登录更新；不能变ID/username/外部身份 | platform.accounts.update；停用/启用及最后持有人保护 |
| POST /starter/platform/accounts/:id/reset-password | temporaryPassword/version；仅已有本地凭据，返回无密码 | platform.accounts.resetPassword；仅local/mixed，无凭据拒绝，不能凭reset给外部账号加本地方式 |
| GET /starter/platform/accounts/:id/identities；DELETE /identities/:bindingID | GET来源最小摘要；DELETE reason/version解绑并撤相关会话；无POST/replace/transfer | read / manageIdentities；最后方式保护及误建裸账号例外，第5.3节 |
| GET/POST /starter/platform/tenants；GET /:id | POST displayName、initialOwnerAccountId、reason（含id字段即400）；服务端生成id并在事务内保证唯一；GET /starter/platform/tenant-id-preview?displayName= 仅预览基础ID（不预留）；GET列表UI只呈名称/成员数/状态，详情呈ID及复制；返回租户版本 | platform.tenants.read/create |
| PATCH /starter/platform/tenants/:id | displayName、enabled、version；拒绝id字段/改名ID，保留最后所有者 | platform.tenants.update |
| POST /starter/platform/tenants/:id/members | accountId/reason/tenantVersion；新建零角色成员并标记由平台指派，不恢复既有分配 | platform.tenants.addMember；现有成员409，不借此调整权限 |
| POST /starter/platform/tenants/:id/owners | accountId、reason、tenantVersion；原子加入/恢复成员并新增固定所有者分配，可指派自己 | platform.tenants.assignOwner；治理例外 |
| GET/PUT /starter/platform/accounts/:id/assignments | GET 平台角色集合及 assignmentVersion；PUT roleIds、assignmentVersion，只能固定管理员角色，不能改自己 | platform.assignments.read/manage |
| GET/PATCH /starter/tenants/:tid | GET 租户 ID/显示名；PATCH displayName/version | tenant.read/update |
| GET /starter/tenants/:tid/account-search | q按显示名/邮箱字面搜索全站，data元素仅accountId/displayName/email/inTenant；UI只显示后三项 | accounts.search + members.read/manage；限流/有限分页，无其他租户/角色/凭据字段 |
| GET/POST /starter/tenants/:tid/members | POST选中accountId，可附roleIds；锁内重验启用账号后加入，重复409 | members.read/manage；附角色需assignments.manage与可授边界 |
| POST /starter/tenants/:tid/accounts | username/displayName/email?/temporaryPassword；仅创建全局裸账号与本地凭据（无成员/分配），UI再选中并调用members添加；无roleIds，取消加入保留账号 | accounts.create + members.manage；仅local/mixed。账号/凭据/创建审计同事务，不接受provider/sub；加入/分配另行验权 |
| PATCH/DELETE /starter/tenants/:tid/members/:mid | PATCH enabled/version/assignmentVersion；DELETE 带同版本删除成员与全部分配 | members.manage；恢复或删除分配需 assignments.manage，执行第3节边界 |
| GET/POST /starter/tenants/:tid/roles；PATCH/DELETE /roles/:rid | name、description、permissions；修改/删除带 version；builtin 只读 | roles.read/manage 与完整矩阵边界 |
| GET/PUT /starter/tenants/:tid/members/:mid/assignments | roleIds、assignmentVersion、memberVersion；一次原子替换 changed 项，不能本人 | assignments.read/manage |
| GET /starter/platform/audit；GET /starter/tenants/:tid/audit | 受限事件类型、resource、时间筛选；无密码/token/外部原始声明 | platform.audit.read / audit.read |

搜索便利性已由用户确认：租户管理员可发现跨租户人员目录，结果不泄露其他租户归属/角色/登录方式。q为2–100字符字面子串，分页/限流，无未登录搜索与导出；提交选中UUID仍实时验权，不信任inTenant。未知/全局停用等添加失败统一“无法加入该账号，请联系平台管理员”，已是本租户成员409明确提示。tenant/member/account/role路径ID都要重新查归属。

roles删除要求无分配（包括暂停），否则409列出本租户受影响者。账号无在线硬删；外部显示名/邮箱仅成功验证的声明更新，本地username仅用于密码登录。解绑一般须保留替代登录方式；无任何成员/分配的误建裸账号可失去最后身份并同事务停用保留记录。last-admin/owner计数也检查当前模式下可用登录方式，但不声称远端人员实时启用。

## 7. 页面清单

继续用 `web/src/view/starter` 和现有模块注册；平台与租户在共享布局下分组，不新建另一套前端框架。

| 页面 | 核心操作与必要反馈 |
| --- | --- |
| 登录 / 首次修改密码 | 列出每个provider，按模式提供本地入口；受限会话只显示改密；OIDC没有开户/重置。 |
| 我的账号 / 尚未加入租户 | UUID、可空资料/来源、退出；裸账号显示“尚未加入任何租户，请联系管理员”；mixed本地用户可重验密码后添加外部登录。 |
| 平台 · 账号 | 全部账号含裸账号，显示名/邮箱搜索并直接选租户加入；Starter启停、身份解绑与平台分配；local/mixed另有本地开户/已有凭据重置，无手工sub绑定。 |
| 平台 · 身份提供方 | 新增/编辑/启停、测试连接后保存；名称/issuer/client ID/只写secret/JIT开关/声明映射。secret仅“已设置”，issuer创建后只读；无删除。展示防锁死/测试失效/版本冲突，保存即时生效；不能改本地应急开关。 |
| 平台 · 租户 | 列表只显示名称/成员数/状态，详情显示并复制不可变slug；开租户/首位所有者/零角色加入或指派所有者；平台来源和原因可追溯，不在此查看业务数据。 |
| 平台 · 审计 | 账号、租户与指派追踪；指派记录链接回租户/账号，不泄漏租户业务。 |
| 租户选择 / 无权限 | 多租户选空间；无成员或无业务权仍可进入自己的账号信息和获准管理入口。 |
| 租户 · 成员 | 显示名/邮箱搜索全站账号，结果只显示名称/邮箱/本租户是否已有，选UUID加入；local/mixed可本地开户；启停/移除/分配，显示“你”/所有者/平台指派。自身分配控件禁用。 |
| 租户 · 角色与授权 | 同一矩阵展示业务和管理键、范围；自定义角色 CRUD、成员角色集合、变更影响。内置所有者只读；本人持有角色的权限编辑禁用。 |
| 租户 · 设置与审计 | 显示名修改、治理与业务事件；权限受 tenant.update/audit.read。 |

页面隐藏按钮只是可用性，服务端独立检查；冲突保留草稿供核对，未知提交结果不自动重放。本地密码输入默认隐藏、提供显示/隐藏按钮。临时密码由服务端生成，仅在本次创建/重置的成功响应中返回一次；前端完整展示一次并可复制，关闭/导航/退出后清空，不能再次查询，读接口与审计都不含明文。普通密码提交后清空，不下载含密码计划；provider secret始终只写、读接口仅返回“已设置”。

### 7.1 已确认的最终交互规则（I1–I8）

本节合并[原型交互说明](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/docs/starter/identity-prototype-notes.md)，以本节为后续产品页面规范；原型只是独立假数据验证，不接后端、不进入最终PR。已确认的八项不再列为待决定。账号UUID、tenant slug各司其职，任何显示名/slug/邮箱都不是授权证明。

1. **当前空间**：平台与租户共用顶栏下拉。平台仅对平台管理员显示；租户仅列本人启用成员资格的启用租户，以显示名呈现。平台管理员开租户不自动进入，需显式零角色加入或指派所有者（含本人）、填写原因、审计并在成员页持续显示来源。非平台用户不出现平台入口。正式路由仍独立验权，切空间不等于获权。
2. **裸账号**：显示“尚未加入任何租户，请联系管理员”、可空显示名/邮箱、UUID与复制；手动刷新成员资格。浏览器visibilitychange由hidden转visible时自动检查一次，仅正式会话、裸账号当前落地页发起，不轮询，不把普通focus事件当触发；请求合并，失败保留当前页并允许重试，不自动回退凭据。发现一个启用租户进工作台，多个由用户选择；强改密码状态不能访问该刷新接口。原型中外部管理员添加只是待刷新假数据，不借该按钮直接跳过刷新。
3. **开租户与详情**（2026-12-11修订，见第16节）：服务端按显示名生成slug，表单只读展示预览与创建结果，不可编辑。id作为真正租户主键，创建后锁定；显示名可重名及改名。列表仅名称/成员数/状态，ID仅在创建表单、创建结果和租户详情内显示并可复制，不在列表或空间选项旁重复。初始所有者精确选账号UUID，表单缺失不提交。路径按此slug查租户，再独立验证成员。
4. **授权矩阵**：业务模块×读取/新建/修改/删除，管理项使用中文说明为主、原始键为次要小字；完整中文清单为查看/修改租户信息、查看/管理成员、搜索/新建账号、查看/管理角色、查看/管理角色分配、查看审计记录。超范围选项保留、禁用并说明原因。所有业务格上限相同就在矩阵标题/表头说明一次；行上限相同在行首说明一次；只有个别例外在格下标注。新建列与其他列控件对齐，不用重复小字撑开单元格；新建own限制集中说明。缺read的requiredKeys依赖提示不自动补授。本人持有角色不可改矩阵/启停/删除，内置所有者完全只读。
5. **添加成员与内联开户**：按显示名/邮箱搜索全站，仅显示显示名、邮箱、是否已在本租户；已是成员不可重复添加，包括停用成员。选人和多选角色同表单，角色可空。local/mixed可先创建全局本地裸账号，再返回添加表单选中并提交加入；取消添加明确保留裸账号，不能伪称开户回滚。OIDC无开户/重置。目录空结果给下一步建议，搜索不创建账号；失败不丢选择。加入与初始分配同事务，已有裸账号不因后续失败被删。
6. **成员抽屉与预览**：成员详情采用业务详情一致的右侧抽屉（桌面700px以内，手机不超过视口），显示多选角色、停启/移除及平台指派者/时间/原因。自己的角色与停用/移除控件禁用并解释。保存角色分配先显示当前→目标角色、受影响成员与停用分配状态；角色矩阵保存先显示逐键差异与全部持有人（含暂停），用户确认才提交，能够返回修改。409最后所有者/版本冲突保留草稿，先交接再刷新；403越权不自动补角色。停用确认说明暂停/恢复，移除确认说明删除分配/重新加入不恢复、账号/记录保留。确认框沿用28rem。
7. **身份提供方**：列表/新增/编辑/停启，无删除，issuer创建后不可改。连接测试覆盖discovery/JWKS，进行中/失败/成功明确；新增、真正连接变化或重新启用须新鲜测试，名称、审计原因、JIT、可选资料声明映射等非连接字段改变不重测，也不使连接receipt失效。保存时独立验证这些字段并锁内比对连接版本；不能凭前端标记跳过测试。secret只写，旧值只显示已设置，留空保留；不会因加显示密码按钮而回读secret。停用独立本地撤销，填写原因、撤会话保留绑定，防锁死409保留表单，不依赖远端再次通过测试。
8. **我的账号与密码**：账号UUID/资料来源/绑定列表可查看；mixed且本地密码正式会话可近期重验本地凭据→选provider→外部回调→同发起会话完成关联，失败可重试，409已属他人不合并。密码默认隐藏，提供显示/隐藏（aria-pressed/明确可访问名称），不改变secret只写规则。开户或重置临时密码成功后，服务端生成的临时密码只在该次成功响应中返回，前端在成功面板完整展示一次、可复制，提示24小时/首登强改/安全告知；关闭、导航、退出即清空且不可再查，不写storage/日志/审计/截图产品遥测。创建失败不弹成功明文页。首次登录只允许改密/退出，成功撤旧会话并重新登录；退出仅退出Starter。平台账号停用造成零所有者时409列需交接租户名称，链接租户详情而非在列表泄露/重复ID；身份解绑仍按第5.3节保护，无直接转移。

外部关联成功后，“我的账号”刷新服务端身份来源快照，再移除一次性 `link=ready` 回调参数。页面重建后保留本次成功提示；刷新不重复执行绑定完成请求。提示只用于展示，不替代服务端双重证明与归属校验。退出后旧外部 Cookie 必须被拒绝；无效外部 Cookie 即使伴随有效本地会话也不得回退。

## 8. Schema 草案与迁移建议

独立 [SQL 草案](identity-schema-draft.sql) 使用 PostgreSQL 与 SQLite 共有语法；租户字符CHECK使用两者支持的双参数trim/substr，见[PostgreSQL字符串函数](https://www.postgresql.org/docs/16/functions-string.html)、[SQLite核心函数](https://sqlite.org/lang_corefunc.html)。账号、成员、角色、provider等资源UUID由服务生成；租户主键单独为VARCHAR(100) slug，所有tenant_id外键/审计列同步100，不另设UUID/别名表，不依赖数据库扩展。时间由服务以 UTC 写入；SQLite 每连接开外键。SQL 不带 DROP、seed 或 AutoMigrate，不应直接当真实迁移执行。

| 对象 | 拟用表 | 主要约束 |
| --- | --- | --- |
| 账号/本地凭据 | starter_accounts、starter_password_credentials | 账号只有UUID，显示名/email可空且非唯一；username唯一性只在可选本地密码凭据表（列可NULL，无值不能本地登录），正常本地开户必填；密码hash/must_change/expiry分离。 |
| 身份提供方/测试记录 | starter_oidc_providers、starter_oidc_provider_checks | provider UUID/issuer唯一、issuer服务端不可变，secret仅密文+key ID，enabled/JIT/claims/metadata/版本；成功测试receipt绑定actor/连接候选/版本/策略，短期加密、一次消费，非连接编辑不需要新receipt，无物理删除API。 |
| 租户/成员 | starter_tenants、starter_tenant_members | slug主键/所有tenant_id为VARCHAR(100)，字符CHECK/精确唯一；成员FK，每租户账号唯一，成员 ID 不复用；分配集合 version。 |
| 角色/矩阵 | starter_roles、starter_role_permissions | tenant_id 空只允许固定平台管理员；租户内名称、builtin 唯一，权限范围形状检查；编译目录进一步限制键。 |
| 分配 | starter_platform_assignments、starter_tenant_assignments | 同一个“分配”概念的两种物理表，避免 NULL 多态 FK 绕过；平台复合 FK 强制 platform 角色；租户复合 FK 同时绑定成员/角色的 tenant。 |
| 外部身份/会话 | starter_external_identities、starter_sessions、starter_oidc_flows | issuer/sub唯一；解绑保留身份行、account_id=NULL，不再JIT；双重验证后可自助关联。flow区分login/link且固定发起账号/本地会话/验密证据。G1已确认，记录refresh策略/密文/期限/CAS租约，provider版本与身份归属复合FK确保不能串用。 |
| 锁与初始化标记 | starter_identity_settings | 固定 singleton 行，带初始化完成时间；仅内部锁/配置，不是新的授权对象。 |
| 治理审计 | starter_identity_audit_events | actor、目标、tenant、source、reason、before/after 的脱敏结构；无账号/成员 FK，移除后仍可追溯。业务 audit 原表保留。 |

SQL中成员保存platform_appointed_*，普通编辑不能擦掉平台来源。复合FK阻止跨租户角色分配；不能靠CHECK保证跨行最后所有者、“不改自己”、JIT零授权或自助关联双重证明，必须锁内服务验证。解绑先删旧会话，再清身份account_id；重新关联更新version，不搬旧账号成员/角色。账号资料投影与身份声明快照同事务更新，搜索仅用投影；B-tree不承诺子串搜索加速，先限制分页/频率。G1密文AAD、refresh租约重验/未知结果结束会话也属服务边界，不把DDL当完整安全证明。

provider与身份通过(provider_id,issuer)复合FK关联，会话再以provider/身份/账号复合FK锁定归属；provider认证revision在每请求检查而非静态FK，便于安全变更后保留绑定但撤会话。成功实际登录/自助关联才写authenticated_auth_revision用于防锁死；测试receipt不生成该证明。issuer不可改/禁止删除、加密格式/SSRF、审计与跨行最后登录路径计数均是锁内服务不变量，SQL本身不是这些规则的替代。两种数据库草案共15表。

### 8.1 C2 已确认：追加一次破坏性迁移，旧开发库重装

保留已发布迁移原字节与 ledger checksum，在实施当时的末尾追加一个新迁移；当前基线末尾为0011，因此可能是0012，以实际合并基线为准。该迁移建新表并删除旧授权/开户证明/旧会话表；**没有旧授权自动翻译或双读兼容**。

- 迁移前显式离线工具检查：若旧账号/授权/业务表存在任何实际数据，拒绝执行并说明“请备份并重建专用开发库”；不能把旧权限静默丢掉后让业务数据失主。用户已同意旧开发库重装，不等于授权删除不明数据库。
- 全新安装会先执行历史链，再追加迁移删除空的旧表；这有短暂冗余，但遵守 append-only。旧 ledger 仍真实记录原 checksum。迁移后 production startup 检查新 catalog，不启动 seed。
- 移除旧 `starter_access_*`、`starter_memberships`、`starter_membership_managers`、历史 `starter_platform_admins`、`starter_account_provisions`、旧 `starter_identity_bindings/starter_oidc_sessions/starter_oidc_flows`；旧 `sys_users/jwt_blacklists` 在新账号/会话链上线后删除。业务表、业务 audit 与 migration ledger 保留定义。最终 DROP 顺序在真实迁移前基于 FK catalog 核对，本草案不执行删除。
- install/migrate 与 init 分离；init 创建内置平台角色和第一个分配，开租户事务创建内置所有者矩阵。新模块显式安装更新所有者矩阵并写审计/版本，不能生产启动补权限。
- 不迁移旧业务数据。未来若确有保留需求，须另做显式 account/tenant/owner 映射与 backfill 验收，不复用旧管理员身份猜测归属。

用户已确认追加方案，不重写历史链或append-only规则。“破坏性”仅指新迁移替换空旧结构，不授予自动删除非空数据库权限；历史备选不作为实施分支保留。

## 9. 审计事件与威胁模型

事件至少包含eventId、UTC时间、actor（或operator:init）、认证方式、tenantId、action/resourceId、requestId/traceId/spanId、source/reason和脱敏before/after。issuer/sub仅在有权身份审计中可见；目录搜索可返回邮箱，但审计不附其他身份或搜索结果全集。业务正文、密码/hash、cookie/access/refresh token、verifier与secret不入审计。治理审计保留矩阵和分配变更；搜索日志只记调用者/当前租户/时间/结果数等，不抄邮箱查询明文。

| 类别 | 必备事件 |
| --- | --- |
| 初始化 | identity.initialized |
| 账号 | account.created/updated/enabled/disabled；password.temporary_set/changed；identity.self_linked/unlinked；account.jit_created；identity.profile_updated（仅来源/时间和变更字段，不抄邮箱正文） |
| 租户 | tenant.created/renamed/enabled/disabled；tenant.member_appointed/owner_appointed（含平台来源、原因/本人标记） |
| 成员 | member.added/disabled/enabled/removed |
| 角色与分配 | role.created/updated/disabled/enabled/deleted；assignment.granted/revoked；builtin.catalog_updated |
| 会话 | session.login/logout/revoked；统一退出在成功回跳事务写 `session.logout` 且 metadata `scope:"unified"`、providerId/providerAuthRevision，state `audit_event_id` 等于该审计行 id；强改会话建立/完成；G1 session.refreshed、provider.renewal_observed（无端点实际登录的非敏感续期观察）；自助关联发起/失败、账号搜索、登录失败、已解绑身份拒绝与IdP故障另入脱敏安全日志，无token/raw state或目录结果全集 |
| 身份提供方 | provider.created/updated/enabled/disabled、provider.secret_rotated、provider.test_succeeded/failed；成功保存/停启及receipt消费同事务审计；只记secretChanged、metadata/候选摘要，不记secret密文、输入或JWKS私钥 |

同一复合操作记录父事件与必要子事件，全部同事务。平台来源既写全局治理事件，也供该租户审计检索（同一 event tenantId 可索引，无需两份不一致副本）。JIT 创建与身份绑定同事务，Cookie 只在提交成功后发出。

| 威胁 | 防护与验收重点 |
| --- | --- |
| 权限提升 | 完整旧/新矩阵 ≤ actor E；管理键不代替可授边界；禁止本人分配及本人持有角色矩阵变更；暂停后恢复重验全部角色；DTO 拒 forged scope/profile/builtin。 |
| 跨租户 | tenant FK 与复合分配 FK；实时成员；授权后分页；Decision 前读/写复用；别租户 ID 返回范围外，不能凭角色 ID 越界。 |
| 平台越权 | 平台角色不进入tenant Guard；平台加成员零角色，所有者只走专用入口/原因/持久标记/审计。平台可解绑，但不能输入sub绑定或搬权限；local/mixed平台仍可重置本地密码，代管风险需审计，不能声称绝无账号代入可能。 |
| 账号枚举与隐私 | 已确认允许有accounts.search的租户管理员按名称/邮箱搜索全站目录，暴露人员存在性和邮箱，可能批量枚举/跨租户画像。接受便利性代价；最小字段、有限查询/分页、限流/安全日志，无匿名目录/导出/其他租户角色；不能再声称防枚举已解决。名称/邮箱可同名/变更/不可信，选择UUID时需人工核对，搜索不授身份或权限。 |
| 外部身份劫持 | 精确issuer/sub唯一，不按email/用户名关联；login/link purpose隔离，link固定本地会话/近期验密/凭据version和外部state/nonce/PKCE；已占用pair拒绝而非覆盖，平台解绑先撤会话；重关联不搬原账号权限。JIT零授权、外部角色忽略、直连外token拒绝、无效Cookie不回退。 |
| 并发撤尽所有者/管理员 | 所有治理写同锁后重读、提交后计数、version与审计同事务；PostgreSQL barrier 两连接竞争证明至多一个成功，SQLite实际写事务证明不产生零人。 |
| CSRF/会话窃取 | HttpOnly/Secure、Cookie写精确Origin；本地显式header；会话hash/加密access及G1 refresh token、密文AAD、短TTL/绝对期限；改密/解绑/停用撤销。续期在业务写前验Origin，轮换CAS、租约与删除优先防旧会话复活。 |
| 管理员已撤权仍提交草稿 | 提交时锁内重算全部权限，不信任 capabilities/前端预览；角色/成员/集合 version 冲突，失败不写成功审计。 |
| 临时密码滥用 | 凭据仅限改密、短期到期、密码12–72字节且bcrypt保存；服务端随机生成、管理员不能自选；仅本次成功响应返回并页面完整显示/复制，关闭清空，无明文读回；首登完成前无业务且新密码不得等于临时密码；管理员可知初始密码是代管的明确边界。 |
| IdP故障/外部最后所有者失效 | fail closed；本地计数不假装知道远端状态；平台显式指派恢复，建议多位持有人；mixed本地可用性与企业离职语义明确。 |
| G1无introspection撤权延迟 | 周期内不查IdP，默认最多15分钟才强制续期；停用后的单周期失效依赖IdP拒绝refresh及传播，不能宣称通用硬保证。续期失败不放行业务，无refresh则重登；测试延迟/轮换/并发/网络未知结果。 |
| 新增恶意IdP接管旧账号 | issuer唯一且不可改、provider无物理删除，新provider JIT只产裸UUID；既有email/sub/名称不能触发合并或默认租户/角色。修改label不转移绑定，只有已验证本地凭据+外部flow才能明确关联。平台引入新的信任源是有审计的高权操作，不因“管理员配置”就放开业务。 |
| provider输入触发SSRF | 保存测试/运行时所有出站路径共享成熟安全client；HTTPS、实际DNS/拨号IP检查、保留/metadata地址阻断、重定向禁止、代理禁用，私网只按部署白名单。新开一个HTTP client绕过安全transport即验收失败。 |
| client secret泄漏或越库替换 | 数据库AES-GCM/AAD/key ID、密钥环境注入、API只给布尔；SQL/请求/错误/审计无明文或密文、前端不持久化。篡改归属/密文/nonce须失败；连接测试不把secret发到discovery/JWKS目标。 |
| 管理员锁死与停用竞争 | 单治理锁检查提交后真实配置允许的管理员登录路径；endpoint测试不等于用户认证证明；停用provider或轮换唯一登录路径不依赖当前session兜底。页面不能关闭部署本地应急开关；并发两provider停用不能撤尽，远端用户不可用仍是外部故障边界。 |
| 热配置旧缓存或receipt重放 | DB enabled/auth_revision实时检查，cache只复用匹配版本；测试receipt绑定操作者/完整候选/版本/部署策略/期限，一次消费；停用删flow/session，网络返回后重验防复活；端点漂移需重测。 |

## 10. 实施时需要改写的契约与文档

本阶段不改以下现行规则；确认后实施要一次更新，不在代码里保留旧语义：

| 位置 | 改写内容 |
| --- | --- |
| 当时的根 Agent 规则（历史） | 取消旧授权概念，写入唯一授予规则/治理例外/最后所有者与provider防锁死。G1将“never skip introspection”改为按endpoint能力，保留无外token/无角色信任/无邮箱关联/不回退。新增“先核对已有依赖，优先成熟活跃库，自己写限胶水和Starter规则”，依赖变更记录许可/门禁；仍保留事务/单快照/离线迁移/完整验收。 |
| 根 README / README-en、docs/starter/README、operations | JSON bootstrap改init+在线团队治理；local/mixed仅本地开户，首次用部署允许的本地入口init、在线配置provider后验证外部登录，再按部署切mode/应急开关；默认裸账号/账号搜索/自助关联/多IdP。删除精确用户名加成员和手工sub绑定说明。 |
| architecture / members / roles / account-provision / oidc | 五概念、真实租户、线上治理；oidc.md改JIT/自助关联、按能力续期、claims、多IdP。删除YAML provider/client-secret-env、启动固定装配和可物理删除路径；补在线provider测试/加密/SSRF/热更新/防锁死/P1本地初始化、P2停用保留、secret轮换恢复与库接入。 |
| 当时的模块边界及接口契约（历史） | 新服务/DTO/Principal边界；新capabilities协议与API；不含profile/Manager/代次/preview hash。 |
| schema-lineage / legacy-schema / legacy-data-inventory | 新追加替换迁移、空旧结构条件、非空拒绝、明确无数据兼容与后续显式映射。 |
| generator / testing / production-delivery / evolution / handoff | 新fixture、固定28/14映射、账号UUID与可选本地username、session/flow/配置/最小DB权限、两provider及G1无introspection OP、下游演进/备份恢复。不得把Keycloak证据当作任意IdP承诺。 |
| contracts/access 样例及现有 plans | 旧plan不再是支持路径；移除生产文档入口。历史证据保留历史标识，不篡改旧报告宣称新语义已通过。 |

退役平台、plugin、在线工具、旧 Casbin 路由继续不注册。本设计的新平台 API 只注册本文的有限身份治理能力，不恢复上游管理产品。

现行规则此刻保持有效；上述是已确认的实施清单，本阶段没有修改AGENTS.md、oidc.md或运行代码。C5不做外部生命周期/组同步，不等于取消本地访问检查或支持从外部角色直接授权。

## 11. 测试影响与固定验收调整

### 11.1 固定 28 项：保持编号与边界，不再用成员 read/write 上限造数据

`server/internal/starter/acceptance/crud.go` 的 fixture 改为显式账号、租户、成员、角色与分配；底层 setup 不依赖退休计划。固定边界不删项、不合并进角色测试。

| 编号 | 保留的语义 / 调整 |
| --- | --- |
| 01–02 | 匿名 list/create 拒绝；改为新会话认证入口。 |
| 03–04 | 服务指派 tenant/owner、字段持久化；不变。 |
| 05–06 | owner-only / tenant 列表；用角色 read own/tenant 表达，不用 membership ceiling。 |
| 07–09 | 外租户 get/update/delete；不变，加入真 tenant FK fixture。 |
| 10–12 | 同租户其他owner get/update/delete拒绝；改角色 own。 |
| 13 | 租户 reader；只分配 read tenant 角色。 |
| 14–16 | 只读 create/update/delete拒绝；不变。 |
| 17 | 平台管理员没有成员/角色时不能绕过；再加显式指派后阳性（新增专项，不篡改原断言）。 |
| 18 | live revocation；用停用成员/撤角色分配证明，新增启用恢复阳性与移除重加不恢复。 |
| 19–25 | mass assignment、version、atomic audit、audit failure rollback、严格字段、分页边界、scope先分页均保留。 |
| 26–27 | disabled/deleted account；26用新账号状态，27在隔离存储fixture设置新账号deleted_at，证明有会话/分配也不认证，不用26的重复停用代替删除语义（首版无在线删除）。 |
| 28 | 非法resource输入；不变。 |

### 11.2 独立 14 项角色断言：保持独立，不拿生成器测试代替

`acceptance/roles.go` 的 14 项仍成立，重写 setup/故障注入目标；删除 `f.grant(...tenant,tenant)` 的成员上限预设。并发 snapshot mutant 继续必须能被杀死。

| 编号 / 原名 | 新模型的断言 |
| --- | --- |
| 01–04 member_without_role_* | 启用成员没有分配仍不能read/create/update/delete。 |
| 05 mutation_without_read | 有update/delete无read拒绝。 |
| 06 read_own_write_tenant | read own 与 write tenant 交集 own，不能操作别人。 |
| 07 read_tenant_write_own | 交集 own。 |
| 08 readonly_role | 只有read的角色不能写。 |
| 09 binding_revocation | 名称可保留历史编号，语义改为assignment撤销下一检查生效。 |
| 10 role_disable | 停用角色失效，启用由非本人且有边界的管理员执行。 |
| 11 service_direct_scope | 直接服务调用仍检查scope，不依赖HTTP。 |
| 12 service_direct_missing_read | 直接服务删除缺read拒绝。 |
| 13 role_store_failure | 新role_permissions/分配查询故障返回503，不能默认allow。 |
| 14 other_module_range | 其他模块tenant范围不能放大本模块own。 |

另外新增独立管理专项：唯一授予规则正反例、跨角色并集可授、完整旧/新矩阵、本人分配/共享角色、暂停恢复/移除、跨租户FK、最后管理员/所有者、账号全局停用涉及多租户、平台指派持续来源、全站目录搜索权限/隐私字段、JIT与自助关联、临时密码强改、双provider和G1续期、审计回滚。28/14不覆盖这些新风险，不能以数量未变宣称已验收全体系。

浏览器列表回归必须逐一覆盖每个已启用业务模块（项目、客户、工单、附件）：显式授权成员得到列表200和实际表格/空状态，无无权或未启用提示；未授权模块导航隐藏且直达/API拒绝。仅入口或标题可见不算列表成功。前端仅消费 v4 spaces/permissions/actions/enabledModules，不使用旧 /me.memberships 或模块布尔能力。矩阵也须展示生成模块声明的非CRUD动作，仍按完整角色和自身逐键范围校验。

### 11.3 本地 dev 与 disposable Keycloak/CI

- `server/internal/starter/e2e`、`testfixture`、`runtime/*test.go`、`access/*test.go`、`localauth`、`externalauth`、`migrate`、starterctl fixtures 全面换模型；业务模块仍使用注入Guard与同一Decision，不在各模块复制新授权规则。
- `web/tests/members.spec.js`、`roles.spec.js`、`oidc.spec.js`及provisioning用例覆盖local/mixed本地开户、oidc无开户/重置、JIT裸账号、平台搜索并入租户、租户目录最小字段与授权；通过mixed自助关联实现同UUID同权，保留外部角色不授权、即时本地撤权、Origin和无回退。不再写开户/access计划或手工sub绑定。
- 一次性 Keycloak realm/client/user 仍由 runner 按精确 owner 创建/清理。每个 live case 独立 Dataset/persona/realm/client，随机凭据只在私有文件，不从外部 issuer/生产导入。禁止长期服务和复用用户预览；端口由 runner 在保留端口外分配。
- 开发 local 模式不依赖容器；需要OIDC再启动专属 disposable Keycloak。业务 client 保持 confidential + Standard flow + S256，禁用 password grant，显式aud mapper；Admin API凭据仅属于测试控制面，用于停用/删除外部用户，不进Starter运行配置。
- 增加local/oidc/mixed入口/路由拒绝；默认JIT并发只一UUID、无username/成员/角色、未加入提示；同邮箱不合并、停用不JIT替身；claims缺失可空/成功登录刷新/搜索不认身份；仅local/mixed本地开户，username只在凭据表。平台与租户目录权限/返回字段/限流、平台普通加入零角色有来源。
- mixed自助关联覆盖近期本地重验、flow purpose、同一发起session、过期/重放/切账号/密码版本变化、pair已占用409、已解绑不再JIT、误建裸账号解绑后重关联、旧session全部失效、不搬成员/角色；审计失败全部回滚。OIDC-only不能通过reset/link获得本地凭据。
- **至少两个provider首版真实可选**：独立issuer/client/secret/callback与claims映射，同sub/同邮箱不同issuer分别建号，错误secret/issuer/audience与跨provider state不可混用，登录页两入口；local/mixed明确关联后同UUID，不按email合并。
- 固定镜像digest新增：Keycloak停用、删除、用户logout、realm sign-out、token撤销分别测已发token下一请求与时间；上游故障503、无JWT回退；短TTL到期；Starter退出不等于SSO退出。记录实际失效时效，不通过弱化断言掩盖语义变化。
- **CI除Keycloak再加无introspection的轻量测试OP**（推荐ZITADEL OP现成实现的fixture接线，Dex为备选；不自写OP或靠关闭Keycloak检查冒充）。不需外部Google/Entra凭据。验证发现元数据无endpoint可启动；有endpoint非法/故障不降级；短周期用受控时钟推进，续期成功/拒绝/无refresh/可无新ID token/轮换/并发CAS/租约丢失/停用或解绑竞争；默认15分钟与绝对期限；安全存储不漏token；claims缺失、多provider登录与link语义均运行。
- production embedded与development OIDC分开交证据；Cookie/Origin、access及G1 refresh密文、IdP停止后有endpoint当次503与无endpoint周期边界分别断言。G1无endpoint的“停用后下周期拒绝”必须由测试OP和各部署IdP证明，不能宣传为通用硬保证。不增加应用Admin API/SCIM/group mapper/事件监听。
- provider浏览器专项：平台测试后新建/编辑/启用/停用、只读secret“已设置”、issuer只读、无删除、JIT开关对新/旧pair及self-link的不同语义；检查失败/过期/参数变更/并发版本/重放/跨actor receipt不能保存；连接测试不假冒客户端实际登录证明。
- 安全client专项覆盖DNS rebinding、IPv4/IPv6/mapped、混合DNS、私网/loopback/link-local/metadata、重定向/代理与白名单；discovery内token/JWKS/introspection跨host、SDK缓存JWKS刷新和refresh全路径不得绕过。用受控resolver/transport与disposable TLS目标，无第三方探测；生产内网Keycloak/OP fixture仅白名单精确自有FQDN/端口/CIDR，不关闭TLS。
- PostgreSQL barrier验证两provider并发停用与账号/绑定变更不会撤尽平台登录路径；测试本地应急开关不同值、仅当前session不足兜底、client secret轮换需备用已验证路径。两实例读同一DB，提交后都拒绝旧auth_revision；停用/网络回调/续期竞争不复活，重新启用保留绑定但必须新登录。
- provider密文/AAD错误、key缺失/轮换、SQL/trace/错误/审计无secret、API不返密文、备份恢复带密钥管理分别验收；依赖transport适配、成熟OP而非自研、许可证与新go.sum专项按第14节执行。fixture创建provider也走平台测试/保存路径，不恢复隐藏YAML入口。
- 生成模板、模块重放、fixed verifier、receipt mutant 与 catalog检查、最小PG权限/备份恢复、两应用evolution都随schema和auth变化更新；保留代码独立测试方向，不能让模板自己认证自己。

本阶段仍不做产品实现：文档diff/相对链接/路径一致性、SQLite内存SQL草案（含slug字符边界/外键）仅辅助设计；独立假数据Vue原型在28186运行build与统一Playwright点击/截图，不连接产品后端。未运行完整产品verify、PG、Keycloak或真实OP，不能当作实现/安全验收。

后续实施候选冻结后必须运行（命令沿用现有入口，不引入新控制层）：

```bash
git diff --check
bash scripts/verify.sh
# 使用明确的一次性 PG DSN，不能用未设 DSN 的 skip 代替：
(cd server && go test -race -count=1 ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev)
python3 scripts/verify-snapshot-mutant.py --out /absolute/new-external-report-directory
node scripts/test-e2e.mjs --suite oidc --source "$(git rev-parse HEAD)"
```

完整命令的环境、fixture与报告目录沿用 [operations](operations.md)、[testing](testing.md)；generated、readme/fresh/runtime、delivery、evolution 专项按各现有入口运行，未跑不可声称通过。实际命令/结果写在同一需求记录/后续PR。完整精确最终HEAD CI、starter-gate 和独立源码审阅仍是实施交付要求；本阶段不推送故无新 CI 链接。

## 12. 编号实施验收标准

| 编号 | 可验证标准 |
| --- | --- |
| AC01 | P1首次安装用部署允许的本地入口init首位管理员，再在线配置/关联验证provider，之后可切严格oidc；无provider YAML/离线维护/默认IdP、不输入sub、不自动升管理员；并发/重复init不能接管。 |
| AC02 | local/mixed在线本地开户、三模式在线开租户/选所有者；oidc无开户/重置；平台可搜索裸账号并零角色加入租户，有来源/审计，失败无半成品。 |
| AC03 | 租户slug/显示名与账号UUID可用：slug由服务端生成、不可编辑、现行字符规则、冲突追加随机短后缀、创建后锁定，列表无ID、详情复制；账号表没有username，username仅可选本地凭据；OIDC资料可空且非身份；无角色成员无业务权，平台无成员不读业务。 |
| AC04 | 创建/编辑/分配完整矩阵不超过本人有效并集；超键、超范围、跨层或跨租户拒绝。 |
| AC05 | 本人分配变更、本人成员启停/移除、本人持有角色矩阵变化拒绝；所有者无需第二管理员即可管理全租户。 |
| AC06 | 平台指派所有者（含自己）必须走专用入口；原因/来源/审计与租户标记保留；普通租户Guard无平台旁路。 |
| AC07 | 最后启用所有者/平台管理员不能被并发撤尽；账号停用跨多个租户原子检查；PG与SQLite均有证据。 |
| AC08 | 停用暂停全部分配、启用恢复且重验可授范围；移除删除分配，重新加入不复活；无generation。 |
| AC09 | 租户本地开户仅local/mixed并只入本租户；不能操作已有全局凭据/身份/状态。按名称/邮箱搜索全站账号，结果只显示名称/邮箱/是否在本租户，UUID仅选取；权限、分页/限流、隐私代价有证据。 |
| AC10 | 临时密码只能改密、首登强改、到期与重置撤会话；密码默认隐藏可显示，临时密码由服务端随机生成、仅成功响应返回一次，页面一次展示复制/关闭清空且无明文读回；正式会话/受限会话不可混用。 |
| AC11 | local/oidc/mixed路由与配置一致；外部账号无本地reset；切模式不产生凭据；首版两个provider独立secret/client/issuer/callback和登录入口，不能串用。 |
| AC12 | oidc/mixed默认issuer/sub JIT只建裸UUID，无username/成员/角色；未入租户页可用；并发唯一、邮箱/用户名碰撞不关联、外部角色不授权；资料可空且每次成功登录刷新。 |
| AC13 | 有endpoint每请求introspect且live-account，故障不降级/不回退；直连外token拒绝，Origin/PKCE/nonce/state/TLS通过。无endpoint可启动，短周期/refresh/无refresh重登、密文/轮换CAS/租约/绝对期限与失败关闭独立验收。 |
| AC14 | Keycloak撤权时效固定digest证据；G1无endpoint测试OP验证下周期拒绝/续期失败、无新ID token、网络未知与并发撤会话不复活；部署失效承诺注明前提。mixed本地离职边界与退出仅Starter清楚。 |
| AC15 | AuthorizeAll同SQL快照、单Decision、分页前scope、requiredKeys交集；原固定28项与独立14项逐项通过，snapshot/owner/missing-read/missing-role变异体仍失败。 |
| AC16 | 所有治理/业务变更与相应审计同事务；版本冲突不丢更新；日志/审计无凭据或业务正文；平台身份代管可追踪。 |
| AC17 | 追加迁移保留历史checksum，对非空旧数据拒绝；新空库两种数据库安装成功；启动不建表、不seed；最小PG权限/备份恢复通过。 |
| AC18 | 前端平台账号/租户、租户成员/角色授权及模式登录可用，键盘和读屏可操作；文档/生成/离线工具不再依赖旧计划。 |
| AC19 | 退役legacy/plugin/在线生成路由全身份继续未注册；新平台有限API不恢复上游产品。 |
| AC20 | 完整verify、适用PG/Keycloak/生成/delivery/evolution与精确HEAD CI/starter-gate通过，独立源码review；未覆盖项、风险、SHA与证据逐项报告。 |
| AC21 | mixed本地用户近期重验密码+外部验证后，用同一发起x-token完成关联；purpose/回调重放/账号切换/凭据变更/已占用pair/审计回滚拒绝；无手工sub绑定或跨账号权限合并。 |
| AC22 | 平台解绑撤旧会话、保留unlinked唯一记录，普通登录不再JIT；无成员/分配裸账号可停用保留，双重证明后重关联到另一UUID；有权账号最后登录方式/最后管理员保护不绕过。 |
| AC23 | 平台provider新增/连接字段变更/启用必须先discovery+JWKS测试；失败/过期/连接候选变化/跨actor/版本冲突/receipt重放不可保存；纯非连接编辑无需receipt，但锁内重验连接未变/版本/权限；成功保存与审计/一次消费同事务、无需重启。 |
| AC24 | provider secret环境主密钥AES-GCM，key ID/AAD/nonce正确；API/页面只显示已设置，明文/密文不进入响应/日志/审计/浏览器存储；缺key、篡改与轮换有明确失败/恢复证据。 |
| AC25 | issuer创建后不可改且全库唯一（含停用），新provider/JIT只能建裸UUID，不能靠同sub/email/名称接管账号；JIT开关不阻止已有绑定或明确self-link，不产生默认成员/角色。 |
| AC26 | 默认HTTPS、全出站路径DNS/实际IP/重定向/代理检查，拒绝私网/回环/link-local/metadata及IPv4-mapped绕过；部署内网白名单精确有限，开发loopback例外不泄漏到production。 |
| AC27 | provider无物理删除API；停用立即撤其全部session/flow并保留绑定，live检查覆盖两实例/cache/在途refresh；重新启用须测试，旧会话不复活。 |
| AC28 | 停用/关键凭据编辑后至少一位启用平台管理员仍有部署允许且已验证的登录路径；仅有当前session/连通测试不算兜底；并发停用不撤尽，页面不能修改本地应急开关。 |
| AC29 | provider仅DB/页面权威，无providers/client-secret-env YAML；热生效区分普通version/auth_revision，新增/连接变化/启用先测试，名称/原因/JIT/可选显示声明单独修改不重测；保存/停用与失败审计清楚；实际客户端secret/人员验证不被discovery成功冒充。 |
| AC30 | 依赖按第14节复用/锁定且记录许可与传递影响；SDK的所有HTTP路径使用安全client，OP/加密/密码/PKCE/限流由成熟库实现，仅胶水与Starter规则自写；新增依赖完整安全/许可门禁及fixture通过。 |
| AC31 | 第7.1节I1–I8最终页面交互可用：空间入口、裸账号手动/visibilitychange刷新、成员抽屉与分配预览、中文权限/统一上限/对齐、内联开户取消保留裸账号、一次密码清空；1440/390无溢出，服务端与页面规则分别验收。 |

以上是后续实现标准，本阶段不声称已满足。设计阶段D01–D06见需求记录。

## 13. 已确认决定与阶段边界

以下以本次用户确认覆盖上一版草案，不再将C1–C8当开放问题：

| 决定 | 已确认内容 | 明确代价 / 边界 |
| --- | --- | --- |
| C1 | init/开租户/显式指派所有者的治理例外，可指派自己；原因/标记/审计 | 平台不能隐式读业务；普通加成员仍零角色。 |
| C2 | 追加替换迁移；非空旧数据拒绝，旧开发库重装 | 保留历史checksum，不重写迁移链。 |
| C3 | IdP管外部人员，Starter仅应用访问/授权；oidc无开户/密码重置，停用只停Starter | local/mixed的本地凭据开户仍在线；不代理Admin API。 |
| C4 | oidc/mixed默认JIT裸UUID，零成员/角色、无Starter username、未入租户提示；不按邮箱/用户名关联 | 可能出现同名/同邮箱多个UUID，不自动合并。 |
| C5 | 无外部组映射、SCIM、事件或周期对账 | mixed本地密码不会随IdP停用；有endpoint逐次introspection，G1能力分支已确认。 |
| C6 | 无手工sub预绑定；mixed本地用户近期验密+外部验证自助关联；平台可解绑误建裸账号后再自助关联 | 不提供平台直接绑定/转移，不搬成员/角色；复杂账号合并排除。 |
| C7 | 本地opaque x-token、受限改密会话；默认只退Starter；现提供显式 RP-Initiated 统一退出（无 ID token hint、固定回调、服务端单次 state、IdP 原生确认），仍无 front/back-channel logout/P4 同源/受限前通道 | G1为无endpoint的外部会话提供refresh，不影响本地策略；其他 RP 剩余期实测，不承诺全局≤10秒。 |
| C8 | 单治理写锁、固定内置平台管理员，无自定义平台角色 | 管理写吞吐与平台权限细分受限，未来按需求扩展。 |
| 账号查找（补充确认） | 平台全部账号含裸账号；租户管理员按名称/邮箱搜索全站，界面只显示名称/邮箱/本租户是否已有；选择UUID加入 | 接受跨租户人员存在性和邮箱可枚举，权限/最小字段/限流只降低滥用，不承诺隐藏目录。 |
| 多IdP（补充确认） | 首版至少两个provider可独立配置secret/client/issuer/callback并列登录，测试两条完整路径 | 同sub/邮箱不同issuer不合并，资料映射独立。 |

**G1已确认**：通用OIDC按provider能力选择逐请求introspection或登录验证+短会话/refresh，支持声明字段映射，CI有无endpoint OP。保留停用失效时效的IdP前提，不能以无endpoint为由移除本地实时账号/权限检查。

| 本轮决定 | 已确认内容 | 设计边界 |
| --- | --- | --- |
| 在线provider管理 | 平台新增/连接变更/启用先测试，纯非连接编辑不重测；启停运行时生效；secret加密只写不读，issuer不可改；SSRF与防锁死、审计 | 测试只证明discovery/JWKS，不证明具体人员/客户端secret能登录；停用独立本地撤销，不依赖失联IdP再次通过测试。 |
| I1–I8 | 顶栏空间、裸账号手动/visibilitychange刷新、系统生成只读slug/详情复制（第16节修订）、禁用超范围、取消保留裸账号、成员抽屉/影响预览、仅连接变化重测、密码显隐/一次成功复制，详见第7.1节 | 用户全部确认；已授权产品实施，原型最终删除。 |
| P1 | provider仅页面管理，部署只留mode/本地应急开关/主密钥/SSRF等全局边界 | 首次安装先本地初始化平台管理员，在线配IdP后切部署模式；不另加YAML或离线provider维护。 |
| P2 | provider不可物理删除，停用撤其全部会话/flow，绑定保留，重新启用需测试 | 历史会话不复活，issuer全库唯一，停用不能通过新建同issuer绕过。 |
| 库选型 | 先复用现有成熟库；候选维护/许可/awesome-go有日期与主来源，自己写仅胶水和Starter规则 | 选型不等于安装或源码安全审计；新go.mod/许可影响见第14节，本阶段不改依赖。 |

G1的“停用后最长一个周期”必须以IdP下一次续期拒绝及其传播为前提；如果IdP仍发token，协议无法提供通用15分钟硬保证，需部署测试/更强同步另案。每次Starter本地状态/角色检查、无效Cookie不回退等保护仍保留。

用户已批准实施。G1及P1/P2、I1–I8不再待确认；按第12节验收、独立安全评审、冻结预览，推送并开草稿PR，不自动合并或部署。

## 14. 库选型（核实日期：2026-12-10）

原则：优先仓库已有、成熟且仍维护的库。**自己写只限依赖注入/HTTP适配/持久化接线，以及Starter特有的授权判定、最后管理员/所有者、防锁死、审计与部署策略**；不另写OIDC Provider、JWT/JOSE验证器、OAuth交换/refresh/PKCE算法、密码哈希、加密算法或限流算法。可组合标准库不等于另造协议栈。

### 14.1 已有依赖与复用顺序

实读 `server/go.mod`：直接依赖已有 `github.com/coreos/go-oidc/v3 v3.22.0`、`golang.org/x/oauth2 v0.36.0`、`github.com/golang-jwt/jwt/v5 v5.2.2`、`golang.org/x/crypto v0.46.0`；`github.com/go-jose/go-jose/v4 v4.1.8`为间接依赖。还已有Gin v1.10.0、GORM v1.31.1、google/uuid v1.6.0、base64Captcha v1.3.8，以及既有SQLite/PostgreSQL驱动与zap；本期不替换这些基础设施。Gin已间接引入validator/v10 v10.24.0。现有 `externalauth` 已用go-oidc/oauth2和标准库AES-GCM；`localauth/login.go`已有bcrypt/验证码但尝试计数是自建进程map，不能宣称已有成熟限流器。

`web/package.json`已有Vue ^3.5.31、Element Plus ^2.13.6、Axios 1.22.0、Pinia/Vue Router；本次provider表格/表单/密码框/状态/错误处理用这些已有能力，不引入前端OIDC SDK、crypto包、另一个表单框架或客户端secret持久化。以上是仓库声明版本，不是声称所有已锁版本都等于最新发布。

### 14.2 能力、推荐与备选

| 能力 | 推荐与理由 | 备选 / 边界 |
| --- | --- | --- |
| OIDC客户端、discovery、ID token/JWKS验证 | **复用coreos/go-oidc/v3**，当前生产路径已使用；所有网络必须注入安全HTTP client，精确issuer与算法策略由配置/成熟verifier共同执行 | ZITADEL RP也是完整成熟实现，但不为重写客户端而平行接入两套；golang-jwt是通用JWT库，不替代OIDC语义验证。 |
| 保存前JWKS连通/结构校验 | **现有go-jose/v4**解析JSONWebKeySet/公钥、复用其验证能力；与go-oidc实际验签共用算法策略 | 若实现直接import，则由indirect提升direct；不手工解析RSA/EC参数或以HTTP200代替公钥校验。 |
| RFC7662 introspection | **ZITADEL oidc/v3/pkg/client/rs.Introspect**，库已有RFC7662请求/响应与可注入HTTP client，应用只做账号/sub/client绑定与错误码策略 | 若经依赖审查发现不支持所需client认证方式，可用标准net/http/url.Values/json做窄HTTP接线并复用oauth2认证配置；不是自行实现签名/协议框架。现有go-oidc没有可复用的introspection API。优先成熟helper，避免继续扩写旧手工协议代码。 |
| refresh续期 | **复用x/oauth2 TokenSource/Token/Config与成熟token端点处理**，应用管加密存储、会话期限、版本/CAS、轮换未知结果 | 不能拿每进程TokenSource mutex当跨实例锁；OIDC refresh的新ID token仍由go-oidc按规范验证。ZITADEL RP续期为备选，不另起OAuth交换实现。 |
| PKCE/state/nonce | **x/oauth2.GenerateVerifier、S256ChallengeOption、VerifierOption；crypto/rand、sha256/subtle**处理随机数/散列/比较；go-oidc验证ID token | state与发起会话/flow持久化属于Starter接线；不能只调用库生成随机数就省略state/nonce关联，也不自己推导PKCE变体。 |
| 会话存储、opaque token | **已有GORM+现有DB**；标准crypto/rand生成至少32字节随机token，sha256仅存摘要，http.Cookie已有安全属性 | google/uuid只作资源ID，不替代会话secret；不为本期引入Redis或cookie认证框架，跨实例撤销仍靠同一DB。 |
| 密码哈希 | **已有x/crypto/bcrypt**，保留12–72字节边界及首登强改流程 | x/crypto/argon2可作未来有明确成本参数的迁移方案，本期不并行两种hash或手写KDF。 |
| provider secret、access/refresh及link证明加密 | **标准crypto/aes + cipher.NewGCM + crypto/rand**，已有同类实现，密钥环境注入、nonce随机、AAD固定用途/归属，envelope仅接线 | Tink Go提供更完整keyset/AEAD管理，但本期不为单一加密用途增加其依赖；若后续引入KMS再评估。不得自创AES模式或复用nonce。 |
| SSRF HTTP client | **优先doyensec/safeurl**的URL/IP/CIDR和DNS rebinding防护，配置Starter白名单/禁止重定向/代理策略 | 必须先证明其底层`*http.Client`/transport能注入go-oidc、oauth2、ZITADEL RS全部网络路径，不能包装Do后又被SDK绕过。标准net.Dialer.Control/ControlContext的实际建连IP检查是明确备选，配合net/url、net/netip与http.Transport；只写部署策略胶水，不自造解析/TLS栈。库默认值不是本项目完整SSRF策略。 |
| 登录限流/防暴力破解 | **x/time/rate**的成熟token bucket，按可信IP+用户名/账号及provider管理/test分别限流；有限TTL/bounded map和Gin中间件仅接线；现有captcha为附加控制 | didip/tollbooth是更完整HTTP中间件备选；ulule/limiter支持存储适配但维护较慢不首选。多副本需网关统一预算或现有共享存储适配，进程内配额不能宣称集群强限流；不能用永久账号锁定制造DoS。 |
| 输入校验 | **已有Gin binding/validator/v10 + net/url/net/netip/标准JSON**，复用 `server/internal/starter/httpinput/json.go` 的严格字段/重复键/尾随JSON约定 | validator标签只校验结构/长度，不替代issuer精确比对、SSRF、可授边界或最后持有人。直接import validator时提升direct，无需新校验框架。 |
| 无introspection测试OP | **ZITADEL oidc/v3/pkg/op及其官方example的存储/路由接线**，与RS helper共用一项新增module；标准OIDC/签名/授权码/refresh逻辑由库实现，fixture只管测试人员、受控时钟、拒绝注入与去掉可选端点 | Dex作为更接近部署的容器备选但较重；oauth2-proxy/mockoidc较轻且仍更新，但读到其go.mod额外引go-jose/v3，README带历史jwt-go时钟示例，PKCE/rotation能力需实测，不仅凭名字认定完全覆盖。不得为了fixture自己写一个OP。 |
| 前端 | **现有Vue/Element Plus/Axios即可**；用标准密码输入、提交清空、secretConfigured布尔展示、服务端testId/版本冲突反馈 | 前端不解析/保存外部token和client secret，不新增OIDC SDK；仍有真实API/浏览器验收。 |

能力核对的主来源：[safeurl README](https://github.com/doyensec/safeurl#readme)列出allow/block IP/CIDR与DNS rebinding能力；[ZITADEL RS](https://pkg.go.dev/github.com/zitadel/oidc/v3/pkg/client/rs)公开Introspect/WithClient；[官方OP example](https://github.com/zitadel/oidc/tree/main/example/server)提供服务与测试存储接线。Go实际建连钩子见[net.Dialer](https://pkg.go.dev/net#Dialer)。这些是API/能力依据，维护时间另见下一表；本阶段未实际安装或跑兼容性验证。

### 14.3 每个候选的维护、许可证与awesome-go核对

按用户要求，**所有候选合并一条只读命令**查询公开GitHub `repos/<owner>/<repo>` 与 `releases/latest`；没有GitHub Release时在同一命令查询默认分支最新commit。未携带token、未写文件、未改本机配置。awesome-go README只取一次（435,693 UTF-8字节），在内存按完整仓库URL匹配；“未收录”只表示当时README无候选条目，不是质量结论。所有下列仓库API均返回archived=false；有release日期不等于完整源码review/无漏洞。无Release不杜撰“最新tag”，commit时间与pushed_at不混写。

[awesome-go](https://github.com/avelino/awesome-go)为MIT目录，本次默认分支最新commit为[48d987d0，2026-12-09](https://github.com/avelino/awesome-go/commit/48d987d081edbd39fe998a927de38926858f20b3)。下面的“是”均为库条目URL匹配；标准Go仅有Projects/wiki参考链接，**不计库收录**。版本为本次API所报latest release，设计不因此自动升级已有go.mod。

| 仓库（推荐/备选/既有） | 最近发布；无Release则默认分支提交 | 许可证 | awesome-go库条目 | 判断 |
| --- | --- | --- | --- | --- |
| coreos/go-oidc（复用） | [v3.22.0 · 2026-12-03](https://github.com/coreos/go-oidc/releases/tag/v3.22.0) | Apache-2.0 | 否 | 近期发布；继续客户端主路径。 |
| golang/oauth2（复用） | [0f01e821 · 2026-11-06](https://github.com/golang/oauth2/commit/0f01e8215572819016fac21b005f5f32ba407798)，无Release | BSD-3-Clause | 是 | Go维护模块，复用已锁v0.36.0，不把无Release写成无维护。 |
| golang-jwt/jwt（既有） | [v5.4.0 · 2026-11-30](https://github.com/golang-jwt/jwt/releases/tag/v5.4.0) | MIT | 是 | 仍维护；已有v5.2.2并不因此自动升级，也不替代OIDC验证。 |
| golang/crypto（复用） | [f33c338f · 2026-12-09](https://github.com/golang/crypto/commit/f33c338f61b1cad377791ecdce4b6579c668a2cc)，无Release | BSD-3-Clause | 否 | 维护活跃，bcrypt/可选argon2同一module。 |
| go-jose/go-jose（间接转直接候选） | [v4.1.9 · 2026-11-05](https://github.com/go-jose/go-jose/releases/tag/v4.1.9) | Apache-2.0 | 是 | 现有v4.1.8优先复用，版本更新另验。 |
| tink-crypto/tink-go（加密备选） | [v2.9.0 · 2026-10-16](https://github.com/tink-crypto/tink-go/releases/tag/v2.9.0) | Apache-2.0 | 否 | 有近期发布，功能成熟但本期无需额外keyset框架。 |
| doyensec/safeurl（SSRF首选） | [v0.2.6 · 2026-11-30](https://github.com/doyensec/safeurl/releases/tag/v0.2.6) | Apache-2.0 | 否 | 近期发布，须实测SDK transport适配与IPv4/IPv6/DNS策略。 |
| golang/time（限流首选） | [fb013b3d · 2026-08-19](https://github.com/golang/time/commit/fb013b3d305a26f5ef5350a6eaffc7c87a200383)，无Release | BSD-3-Clause | 否 | 稳定维护模块；实施按兼容工具链选具体tag，不能把commit时间当tag。 |
| didip/tollbooth（限流备选） | [ec58223b · 2026-12-03](https://github.com/didip/tollbooth/commit/ec58223bbc082f3084b5928ae05fd5299274b5ad)，无Release | MIT | 是 | 有近期提交；本期不同时装两种限流器。 |
| ulule/limiter（限流备选） | [v3.11.2 · 2023-05-24](https://github.com/ulule/limiter/releases/tag/v3.11.2)；仓库最后push 2024-12-10 | MIT | 是 | 维护频率较低，不能仅因收录就首选。 |
| go-playground/validator（既有） | [v10.30.6 · 2026-11-02](https://github.com/go-playground/validator/releases/tag/v10.30.6) | MIT | 是 | 近期发布；复用Gin已带v10.24.0。 |
| dexidp/dex（fixture备选） | [v2.46.1 · 2026-10-21](https://github.com/dexidp/dex/releases/tag/v2.46.1) | Apache-2.0 | 否 | 活跃服务项目；可固定镜像digest，非默认runtime库。 |
| zitadel/oidc（RS/OP推荐） | [v3.55.1 · 2026-12-08](https://github.com/zitadel/oidc/releases/tag/v3.55.1) | Apache-2.0 | 是 | 近期发布且有客户端/OP实现；只接所需helper，保留现有主客户端。 |
| oauth2-proxy/mockoidc（fixture备选） | [e06ed0b7 · 2026-11-03](https://github.com/oauth2-proxy/mockoidc/commit/e06ed0b7cb7fe12812dffdd18d66938bbd328a6a)，无Release | MIT | 否 | 非归档、近期提交；有TLS/时钟/refresh配置，但依赖面与PKCE覆盖须另核实。 |
| gin-gonic/gin（既有） | [v1.12.0 · 2026-02-28](https://github.com/gin-gonic/gin/releases/tag/v1.12.0) | MIT | 是 | 当前继续使用仓库锁定v1.10.0，不借任务换框架。 |
| go-gorm/gorm（既有） | [v1.31.2 · 2026-06-25](https://github.com/go-gorm/gorm/releases/tag/v1.31.2) | MIT | 是 | 使用既有v1.31.1做事务/存储接线。 |
| google/uuid（既有） | [v1.6.0 · 2024-01-23](https://github.com/google/uuid/releases/tag/v1.6.0)；最后push 2024-11-14 | BSD-3-Clause | 是 | 稳定且未归档，更新慢；仅资源UUID，不作为认证secret。 |
| mojocn/base64Captcha（既有） | [v1.3.8 · 2025-01-09](https://github.com/mojocn/base64Captcha/releases/tag/v1.3.8)；最后push 2025-09-29 | Apache-2.0，API报NOASSERTION后[人工核对LICENSE](https://github.com/mojocn/base64Captcha/blob/master/LICENSE) | 是 | 仅附加验证码，不等价于限流；既有版本不变。 |
| golang/go（标准库） | [87163380 · 2026-12-10](https://github.com/golang/go/commit/871633803c7abdaeb256f398004618734bf8e04a)，无GitHub Release | BSD-3-Clause | 不适用 | HTTP/TLS/net/rand/AES-GCM/json/sync均随Go维护；仍按本仓库Go1.26.10+验证。 |
| vuejs/core（既有前端） | [v3.5.47 · 2026-12-03](https://github.com/vuejs/core/releases/tag/v3.5.47) | MIT | 否/非Go库 | 现有Vue可完成表单，无新增框架。 |
| element-plus/element-plus（既有前端） | [2.14.9 · 2026-11-27](https://github.com/element-plus/element-plus/releases/tag/2.14.9) | MIT | 否/非Go库 | 复用已有组件，不为最新发布升级。 |
| axios/axios（既有前端） | [v1.22.0 · 2026-12-02](https://github.com/axios/axios/releases/tag/v1.22.0) | MIT | 否/非Go库 | 复用现有HTTP封装，secret不进storage。 |

### 14.4 go.mod、许可证与实施边界

推荐新增生产依赖候选为 `github.com/doyensec/safeurl`、`github.com/zitadel/oidc/v3`（RS helper并共用其OP fixture）、`golang.org/x/time`；对go-jose/v4和validator/v10若直接import，改为直接依赖。实施时按工具链兼容性固定tag/pseudo-version并记录go.sum；ZITADEL OP只编译到测试/fixture入口，不注册到生产路由，不依赖其example默认secret或默认端口。设计阶段不运行go get/tidy；下列14.5记录已授权实施阶段的实际依赖变化。若某首选的SDK兼容性不成立，先更新此选择/验收与依赖差异，不悄悄改成自研协议实现。

新增Apache-2.0（safeurl/ZITADEL）与BSD-3-Clause（x/time）带来发布包中的许可证/NOTICE/版权文本核对与保留工作；间接依赖变化需生成精确依赖清单、许可证扫描和安全门禁证据，不能用本表替代完整传递依赖审计。当前根LICENSE实读为Apache-2.0，本期不修改项目许可证或品牌，不把awesome-go收录或API的SPDX标签当作法律兼容性结论。Tink、Dex、mockoidc、tollbooth/limiter均是备选，未选用不进入go.mod；采用Dex镜像时记录镜像digest与随镜像许可证，而不是宣称零依赖。

实施验证应新增：安全client确实覆盖所有SDK网络路径（含JWKS缓存刷新和refresh），JWT/JWK算法/nonce错误由成熟库拒绝；fixture OP真正省略introspection metadata并覆盖code+PKCE+refresh（不重写OP）；限流器IP/用户名维度、代理可信配置、TTL/内存界限和多实例限制；依赖锁定/许可/安全门禁。数据库授权、最后所有者、provider防锁死和事务审计仍由Starter规则独立验收，库不能替它证明。


### 14.5 实施锁定与兼容性记录

实施选定safeurl v0.2.6、ZITADEL oidc/v3 v3.55.1、x/time v0.15.0。优先复用原go-oidc/Gin/GORM版本，未升级它们。ZITADEL的go.mod要求oauth2 v0.38.0、go-jose/v4 v4.1.9、x/crypto v0.53.0和x/text v0.44.0，由此带动x/net/sys/sync最低版本；保留原因/精确清单/实际测试记在需求记录与PR，不用强行降级破坏MVS要求。之后不再使用-mod=mod，默认与readonly测试检查go.mod/go.sum稳定。

safeurl兼容性已核对源码：URL检查在WrappedClient.Do、建连检查在其Client.Transport。SDK直接注入后者并在外层RoundTripper做部署URL与全DNS结果检查，真实socket仍由safeurl检查；全部SDK注入同一HTTP client，不用另一个默认transport。ZITADEL RS接受ResourceServer接口与可注入HTTP client；client_secret_post采用库的FormAuthorization接线，RFC7662编解码仍由rs.Introspect负责，无自研协议替换。实际行为测试/成熟OP fixture仍须验收。

实施依赖清理：默认 `go mod tidy` 删除源码不再使用的 golang-jwt/jwt/v5，以及无直接源码用途的旧 indirect require；完整变化与测试闭包校验更新见 [运行依赖](runtime-dependencies.md)。使用默认和 readonly 模式测试，`go mod tidy -diff` 应无差异。

兼容标记：身份替换移除了旧成员范围上限，生成服务的授权语义因此升级为 `tenant-permissions-v2`，foundation compatibilityMajor 从4升5；manifest 字段格式仍为 starter-crud/v2。仅当前新库/当前下游，不提供旧 policy reader 或自动迁移/授权。所有当前示例与精确重放同步；历史 plans 字节保留。

### 退役标识符守卫清单

以下历史名称只用于拒绝回归及明确的负控测试。守卫扫描生产源码和测试，迁移历史SQL保留原字节；不提供路径通配例外或行内豁免。CLI负控从本清单读取，迁移负控从历史SQL读取，避免测试再次固化退役接口。Cookie名与加密密钥字节数以 `identitystore/contract.go` 为唯一产品来源。

<!-- starter-retired-identifiers -->
```json
{
  "oldMeField": "memberships",
  "retiredCookieName": "starter_session",
  "identifiers": [
    "starter_session",
    "sys_users",
    "member-manager-grant",
    "access-apply"
  ],
  "retiredCommands": [
    "access-check",
    "access-apply",
    "account-check",
    "account-apply",
    "grant",
    "seed",
    "bind",
    "unbind",
    "member-manager-grant",
    "member-manager-revoke"
  ],
  "oldCapabilityFields": [
    "memberManagement",
    "attachments",
    "customers",
    "projects",
    "workorders",
    "members",
    "managedTenants",
    "namespaces"
  ]
}
```
<!-- end-starter-retired-identifiers -->

## 15. 独立评审后确认的收敛规则（2026-12-11）

本节补充第5节认证、第7节页面及第12节验收，不改变权限矩阵或schema。

- 首登临时密码和正式密码修改均拒绝新密码与当前密码相同：HTTP400、`identityCode=password_unchanged`，就地提示“新密码不能与当前密码（含临时密码）相同”。拒绝不写凭据、不撤会话。
- 已认证会话的改密/添加外部登录近期复验，当前密码错误为HTTP400、`identityCode=invalid_current_password`，页面显示“当前密码不正确”，保留表单、所选provider和会话。登录/真正会话失效、外部Cookie失效仍401，不允许回退。首登会话仍受限，不能用/me访问正式数据。
- 账号显示名和邮箱取最新成功外部登录/关联的已验证ID token快照（按profile_seen_at、身份ID排序）；“ID token已验证”不等于“邮箱已验证”。外部邮箱只有对应`email_verified=true`才参与平台账号目录和租户添加成员的邮箱搜索匹配。false、缺失或非布尔值视作未验证；仍可按显示名找到账号，邮箱展示标“未验证”，不能据此自动关联。各provider字段映射照旧；本地管理员录入邮箱没有IdP验证声明，保持可搜索，不冒称外部已验证。解绑后重新投影剩余最新绑定快照。验证标记为查询投影，不新增数据库列。
- 平台指派停用成员为所有者会恢复其既有暂停分配；同事务`tenant.owner.platform.assign`审计的after含`restoredRoles`（恢复生效的自定义角色ID、名称，按ID排序，未恢复为空数组）。停用角色不因成员恢复而启用；审计失败整体回滚。
- `verify.sh`无`STARTER_TEST_POSTGRES_DSN`时显式列“NOT RUN”：PG compound snapshot/barrier、并发最后所有者、runtime-role grants/readiness，不将SQLite结果算作PG通过；专用CI命令/执行保持。
- 退役标识符词法守卫追踪capabilities别名、别名链和解构读取，带真实CLI别名变异负控。它仍不是语义安全分析器，运行时v4协议校验与源码评审不可替代。

新增验收AC32–37及本轮范围/排除/验证见[需求记录](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-identity-tenancy-redesign.md)。其余评审P2仅后续草稿，不混入本轮修复。

## 16. 身份体验修订（2026-12-11，identity UX polish）

本节覆盖前文冲突处；未提到的规则不变。

- **租户 ID 由系统生成**：`identityadmin.TenantSlug` 把显示名转为可读 slug：汉字转无声调拼音（每字一节，用连字符分隔；多音字取 go-pinyin 默认读音），拉丁字母经 NFKD 去变音后转小写 ASCII，其余字符连续段转为一个连字符，去首尾连字符，基础部分截至 90 位；无法转写时为 `tenant`。`CreateTenant` 在治理单例锁事务内检查唯一，基础 ID 已占用时追加 `-` 加 6 位 crypto/rand 十六进制，最多尝试 8 次，失败返回 503，不 panic。HTTP DTO 不含 `id`，严格解码使带 `id` 的请求 400。只有进程内一次性测试 fixture 可以预设 ID，冲突返回 409 `tenant_id_taken`。`GET /starter/platform/tenant-id-preview` 需 platform.tenants.read+create，仅返回基础 ID 与是否会加后缀，不预留。新增依赖 `github.com/mozillazg/go-pinyin` v0.21.0（MIT，无传递依赖），替代第7.1节“不为中文拼音引入依赖”的决定。
- **临时密码由系统生成**：新建本地账号与平台重置密码时服务端用 crypto/rand 生成 24 位密码，至少含大写、小写、数字和符号各一，排除易混淆字符（0/O、1/l/I）和引号、反斜杠、空格。DTO 不含 `temporaryPassword`，带该字段的请求 400。明文只在本次成功响应中返回（`Cache-Control: no-store`），读接口、日志和审计都不含明文。离线首位管理员 `starterctl init` 仍由运维通过环境变量提供临时密码。平台管理员不能重置自己的密码（403 `self_reset`，因为重置会撤销本人会话），应在“我的账号”修改。首登仍强制改密，且新密码不得等于临时密码。
- **请求关联 ID**：`runtimehttp.Correlation` 中间件对每个请求生成 requestId/traceId/spanId 并写 `X-Request-ID`/`traceparent` 响应头，不依赖 Operations 开关。客户端 X-Request-ID 不被信任；只采用格式合法的 traceparent trace ID。Operations 只额外提供指标、日志与 readyz。
- **审计快照投影**：数据库保留完整 before/after；响应中 role.* 事件的快照需租户 roles.read 才返回，平台与无 roles.read 的调用者看到的 restoredRoles 只是数量 `restoredRoleCount`。
- **审计可读字段**：审计列表增加 `actorAccountId`、`actorLabel`、`resourceLabel`（kind/name/detail），只是展示，不参与授权。平台审计：有 platform.accounts.read 时显示人员显示名和本地用户名（无用户名时用已验证或本地邮箱）；租户名需 platform.tenants.read，提供方名需 platform.providers.read。租户审计：本租户成员显示名可见，邮箱需 members.read；非成员只有持有 accounts.search+members.read+members.manage（全站目录权限）时才显示名称和已验证邮箱，否则不显示；不返回用户名；角色名需 roles.read。成员详情的“由平台指派”指派者按同一规则显示。筛选参数：`actor`（账号 UUID）、`action`（事件码）、`from`/`to`（RFC3339，含起不含止）、`resourceId`。界面按浏览器时区显示时间，悬停显示 UTC。
- **原因码**：错误响应保留 HTTP 状态与原 msg，另带 `identityCode`：409 默认 `version_conflict`，并区分 `identity_already_linked`、`already_member`、`account_disabled`、`role_disabled`、`role_in_use`、`role_name_taken`、`unlink_last_login`、`tenant_id_taken`、`last_owner_or_admin`、`last_login_path`；400 区分 `search_length`、`range_invalid`、`password_policy`、`issuer_policy`、`endpoint_policy`、`issuer_mismatch`、`issuer_immutable`、`connection_invalid`；503 `issuer_unreachable`。原因码不含标识符、输入或远端响应。
- **业务记录 403/404**：缺少动作权限时在读取记录前返回 403，与记录是否存在无关；有动作权限但记录不在租户或负责人范围内返回 404。两者都不泄露其他记录是否存在。业务 API 的 `msg` 保持面向开发者的英文，界面按 `error.key` 本地化（中/英），不在服务端按语言拼接文案。
- **角色预览**：`unusableKeys` 列出缺少依赖、单独不产生任何可用动作的权限键（如只有 update 没有 read）。仍允许保存，不自动补授；界面明确警告。
- **账号视图**：`/starter/me` 增加 `tenantRoles`（本人所属租户、成员/租户状态、本人角色名）与 `platformRoles`。平台 `GET /platform/accounts/:id/tenants` 只给租户名、状态、是否所有者、是否平台指派与自定义角色数量，不给租户内角色名。平台账号列表和详情显示本地用户名，平台目录可按本地用户名搜索；租户目录搜索不变。
- **导航**：打开不可进入租户的链接时提示“链接中的租户不在你可进入的空间中”，并说明实际打开的空间。重定向发生在页面发出任何业务请求之前。
