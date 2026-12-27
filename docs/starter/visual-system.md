# Starter 视觉系统维护

Starter 使用 Vue 3 和 Element Plus。E+ 从登录入口延伸到工作台、业务页和管理页。原型仅作视觉参考，生产页面读取真实品牌、会话、权限、模块和业务数据。原 V2 层级参考提交 `e9c589ccc452e66b56ed42a8072ba67917058085`。

## AI 底座 UI 规范

Starter 的下游主要由 AI 编码代理基于生成器和共享组件构建，UI 规范按此定位约束。标注“目标”的条目不代表已实现，现行行为仍以本文其余段落及实际产品验收为准。历史现代化需求见[归档](../../plans/archive/README.md)。

### 约束

1. 现代化只落在共享组件和生成模板中，不做逐页打磨；新生成的模块自动获得同样体验。
2. 组件种类少、一种场景一个组件，用法记入下方目录。新增共享组件必须同时更新目录。
3. 颜色、间距、圆角、阴影和字号只使用 `.starter-application` 内的语义 token（`style/starter-application.scss`），页面不写字面颜色或零散尺寸。新 token 在首个消费者合入时定义，不预先添加未使用的变量。
4. 视觉可简化，语义不可少：收起的说明仍以 `aria-describedby` 关联；隐藏的 ID 保留“复制 ID”；菜单内每个动作有完整可访问名称。可访问性树同时是读屏、Playwright 和 AI 代理的操作接口。
5. 结果可验证：改动由 module-quality、native/Orca 与固定验收覆盖，不依赖动画时序或难以断言的状态。
6. 不引入重量级运行时依赖；Vue 3 与 Element Plus 保持为唯一 UI 栈。

### 页面组织

CRUD 页面采用“组合式共享组件 + 生成器输出的显式薄页面”：表格、筛选栏、编辑容器和行菜单是共享组件，字段、列与组合方式写在模块页面代码中。不建立运行时解释 schema 的通用 CRUD 组件，行为保持在代码里，便于 AI 定位修改和人工评审。

### 组件目录

列表/详情/编辑由 `useCrudPage`（`web/src/starter/crud.js`）和 `StarterCrudView` 组合；页面只写字段、列、校验和模块差异。

| 场景 | 组件 | 约定 |
|---|---|---|
| 公共入口 | `StarterEntry` | 登录、首次改密和未知地址共用品牌、语言、主题、关于和响应式面板。传入标题、可选说明和表单或返回操作 |
| 品牌插画 | `WorkspaceArtwork` | 入口和工作台共用的装饰性 SVG，忽略指针操作并从读屏树隐藏。品牌名和图标仍由 `ApplicationBrand` 读取应用声明 |
| 管理列表 | `IdentityTable` | 传入可读行、稳定键、区域名、列标题和空状态。每列和操作用具名 slot 显式渲染。小屏共用同一组数据和交互控件 |
| 管理详情 | `IdentityDrawer` | 以标题和默认插槽呈现成员、角色、平台账号、租户、提供方及审计详情。再次打开回到顶部，键盘焦点环绕时使目标可见。 |
| CRUD 页面状态 | `useCrudPage` | 列表、可寻址详情、编辑、409、结果未知、删除、复制 ID；旧请求按序号丢弃；`useCrudFields` 生成字段 id 与 ARIA 关联 |
| CRUD 页面骨架 | `StarterCrudView` | slot：`cell-<key>`、`query`、`before-list`、`detail`、`detail-actions`、`editor`、`compare`（带 `changed` 字段列表）、`create`；`extraMenu` + `menu` 事件扩展行菜单 |
| 列表 | `StarterDataTable` | 原生 `table`；`columns` 为主列 + 1–2 个业务列 + 更新时间；排序按钮在表头，仅当前列带 `aria-sort`；整数 `align: 'end'`，长文本 `clamp`；<50rem 变卡片 |
| 搜索与筛选 | `StarterListQuery` | `role=search` 具名地标；输入 300ms 后自动查询（替换历史），Enter 立即查询；规则在 `?` 提示中并以 `aria-describedby` 关联；筛选放默认 slot，变更即应用 |
| 排序 | `StarterSortSelect` | 搜索栏提供排序字段和方向切换，表格中的可排序列也支持点击表头 |
| 分页 | `StarterPager` | 范围与总数以 `status` 播报（“第 1–20 条，共 57 条”，超过上限为“共 1000+ 条”；列表无计数时显示“还有更多”）；上一页/下一页由 `hasMore` 决定 |
| 行菜单 | `RecordMenu` | 触发器名称含记录名（“X”的更多操作），≥44px；编辑、复制 ID、删除（危险项分隔） |
| 详情 | `StarterRecordDetail` | 路由 `/<module>/:id`。宽屏用详情面板或抽屉，窄屏有整页返回链接。打开时焦点到标题，Esc 返回原行，当前行标记 `aria-current` |
| 新建/编辑 | `StarterRecordEditor` | 模态抽屉；错误汇总（`role=alert`，链接到字段）与行内错误并存；409 并排对照，按钮写明后果；结果未知锁定；有修改时关闭（Esc/遮罩/关闭/取消）先确认；编辑客户时先聚焦联系方式，其他表单聚焦首个可编辑字段 |
| 页面骨架 | `PageContainer` | 必填 `title`，可用 `title-suffix` 显示有权限读取的记录总数，另有 `actions`、`filters` 和默认 slot |
| 双栏与表格 | `useWorkspaceLayout`、`WorkspaceSplitter`、`WorkspaceDetailHost` | 维护可见记录、分栏宽度、详情焦点与表格抽屉 |
| 记录标记 | `RecordMark` | 项目、附件、工单用文件夹、文件、票据图标，其他图案按记录 ID 稳定映射。图案只作装饰，记录名始终保留 |
| 跨页选择 | `WorkspaceCheck`、`WorkspaceBatch`、`useWorkspaceSelection` | 仅客户与内置工单启用。本页全选支持半选，勾选范围与操作结果分别播报。读取和写入使用模块已有 API |
| CRUD 反馈 | `StarterCrudFeedback` | 在当前可交互的页面或详情抽屉内呈现保存结果、错误、批量进度结果和人工核对入口 |
| 表单按钮区 | `FormActions` | 表单底部动作组 |
| 图标动作 | `IconAction` | 必填 `label` 与静态 `icon`，可选 `disabled`/`loading`/`pressed`，至少 44px |
| 空/无结果/禁用/无权 | `EmptyState` | `kind`: empty、no-results、disabled、forbidden |
| 页面级反馈 | `Feedback` | `kind`: info、success、error；`actions` slot；`dismissible` + `dismiss` 事件 |
| 状态标签 | `StatusBadge` | `label` + `tone`（neutral、info、success、warning、danger），含义来自业务声明，不从颜色推断，标签文字始终可见 |
| 负责人 | `OwnerName` | 服务端 `owner`：显示名、“未命名成员”或“前成员” |
| 冲突差异 | `ChangedMark` | 409 对照中不同的字段显示“已变化”文字，不只靠颜色 |
| 实体 ID | `EntityId` | 首 8/尾 6 摘要，键盘展开与复制原值 |
| 时间 | `RecordTime` | 完整值在 `datetime` 与 `title`；`list` 时 1 天内显示相对时间，之后显示短日期 |
| 窄屏低频工具 | `ToolsDisclosure` | 必填 `label`。用于公共入口，登录后导航工具始终可见 |
| 账号菜单 | `AccountMenu` | `name`、`busy`；`logout` 事件；默认 slot 放设置（语言） |

### 全站入口、导航与管理

- `style/starter-application.scss` 提供浅色、深色和系统高对比主题，加载 `_starter-shell.scss`、`_starter-pages.scss` 和 `_starter-workspace.scss`。导航、弹窗和抽屉沿用统一的语义颜色、焦点和控件尺寸。
- 登录方式由服务端返回。读取失败时保留品牌、语言、主题、关于及重试入口。只有明确允许本地密码时才获取验证码并显示密码表单，不预填账号或密码。外部登录与首次改密继续使用已有会话流程。
- 展开时侧栏容纳空间、全局工具和分组导航。登录后超长品牌名最多显示三行，链接名称和提示保留全文，固定高度的布局为导航预留可滚动空间。中等宽度可折叠为图标，手机通过抽屉访问导航。切换视图回到新页面开头，同一业务视图的查询与详情往返保留上下文。工作台从有权限的模块声明构建入口。
- 成员、角色、平台账号、租户、身份提供方和审计使用 `IdentityTable`。容器不超过 52rem 时按记录显示带字段名的卡片，保留原列标题和授权操作。权限矩阵按模块排列，继续显示可授权上限及不可授原因。
- 审计的双日历适用于宽屏。窄屏使用本地起止时间输入，调整宽度保留已填时间和未配对的单端时间。请求仍按所选日期的时区偏移转成 UTC，含起不含止。
- 个人账号、租户设置、平台模块和边缘隧道保留专用信息区和业务步骤。长标识、角色名及未知枚举值可换行。完整标识仍可用键盘展开和复制。

### 列表、详情与编辑规则

- 列：记录名称为主列并链接到详情（有 `displayField` 时始终显示，即使 `columns` 未列出）；其后为 manifest 声明的业务列，最后是更新时间。不显示 ID 列，ID 通过行菜单“复制 ID”与详情“记录信息”获得。
- 默认排序为更新时间倒序（模块不支持时用 ID 升序）；URL 中的排序优先。
- 类型显示：整数右对齐并使用表格数字；布尔显示“是/否”文字；枚举用 `StatusBadge`，未知值显示“未知<字段>（原值）”；超过 200 字符的字符串在列表中最多两行、详情中保留换行。
- 详情：业务字段在前，多分组时按组加小标题；所有者、时间、版本、ID 收在“记录信息”。
- 编辑容器：默认 36rem 抽屉；字段超过 8 个时抽屉占满宽度、内容限宽 48rem（生成器按字段数输出）。
- 成功反馈：页面内 `Feedback`（`role=status`）写明动作与记录名，带“查看”链接（当前已在看该记录时省略）；可手动关闭，同一视图内导航时清除；不使用自动消失的 toast。
- 删除确认写明记录名；附件等模块可替换动作名称（撤销）。
- 共享视图：列表入口页声明 `sharedView: true` 后，查询变化与列表↔详情移动不重挂载页面（搜索框焦点和滚动保留），视图或租户变化仍开启新 view epoch；只对自身监听路由变化的页面开启。

### 业务列表与 E+ 布局

`StarterCrudView` 和 `useCrudPage` 统一承载项目、客户、附件、内置工单和后续生成模块。浏览器只保存布局与分栏宽度偏好，记录与勾选留在当前视图。

- 项目、客户、业务附件和工单共用布局偏好。默认双栏，宽屏预览当前页首条记录。切换成表格时，宽屏使用详情抽屉。打开具体记录后 URL 可分享。
- 其他生成页默认展示清单声明的表格列，宽屏点开记录后显示非模态详情。可以切到双栏，按模块单独记住布局。查询字段、列和编辑器仍由清单及原样生成代码提供。
- 低于 64rem 时详情独占一页，不超过 50rem 时列表用卡片。高度足够时分页在滚动列表外，短屏和放大文字时页面可自然滚动。
- 分隔条可拖动，也可用左右键、Home 和 End 调整，双击或 Enter 复位。焦点位于列表时按 `/` 查找，在记录链接上按上下键移动。详情内用左右键浏览相邻记录，可跨页。标题后按 Tab 到编辑按钮，也可按 E 编辑。输入控件内保留原键义。Esc 先退出编辑，再返回原行。
- 详情先显示业务字段和负责人。记录信息提供完整时间、版本、记录与所有者标识。详情读到新版本会同步到列表。当旧列表晚到且客户端无法验证筛选与排序时，向服务端再核对一次。再次收到更旧的版本时显示读取错误。记录已删除或失去读取权限时，移除旧预览并重新读取可见范围。项目、附件及其他生成模块保存后重新读取服务端列表，附件保留上传、预览、下载、重命名和撤销等专用操作。

### 客户与内置工单的 E+ 布局

以下能力只在 `customers` 和 `workorders` 开启。新增模块采用共享布局不会自动获得导出或批量写入。

- 保存后若仍符合当前查询，更新原行。排序键变化时提示“已保留原位置”，可用“重新排序”读取服务端顺序。变更筛选、翻页或刷新也会重新读列表。
- “全选本页”只作用于当前页。同一查询允许跨页勾选，查询条件、身份、权限范围或租户变化时清空。复制和导出 CSV 前逐条重读所选版本，遇到变化或无权时停止。仅输出业务字段和负责人显示名，保护可能被电子表格解释为公式的值。
- 只有所有选中工单均可修改时才能批量改状态。确认前核对所有版本并列出当前状态，跳过目标状态相同的记录。每条修改使用现有版本检查和独立审计事务。首次失败后停止，已完成的修改保留。遇到未知结果，先查看该记录，再明确结束核对。系统不会自动重放写入，也不提供批量删除。
- 批量操作期间请保持页面在前台。页面转入后台会停止后续步骤，已发送的修改仍可能完成。撤权后同账号、同租户且页面仍可读时，仅保留已修改、跳过、未执行的数量及停止原因。
- 每一步核对本地登录凭据。支持外部登录时，逐条读取、确认、写入、交付文件或剪贴板内容前还会通过 `/starter/me` 复核账号与认证方式。这两个模块的工作区业务请求另带[账号一致性条件](starter-contract.md#请求账号一致性条件)。即使其他标签页在复核后切换了 Cookie，服务器也会拒绝换号后的请求。原页面清除选择和草稿，提示重新登录并核对已提交的修改。已完成的修改保留，新账号会话不受此拒绝影响。

### 已确认的交互决策

已实现（UI 阶段 1）：

- 编辑容器统一使用抽屉；语言只在全局入口切换，编辑容器内不再放置语言选择（011 SH08 的语言验收改为“全局切换后编辑器跟随”）。
- 列表显示有上限（1000）的计数，计数在租户、owner 与查询条件过滤之后计算，只用于显示；翻页仍由 `hasMore` 决定。
- 列表/详情/编辑按上方规则实现，并由 `contracts/examples/fieldmatrix.json`（10 字段、3 组）在 `verify-generated.sh` 中做生成与验收。

UI 阶段 3–6 已实现：

- 控件：`--starter-control-height`（2.75rem）、`--starter-control-radius`、`--starter-control-padding-inline` 与 `--starter-control-font` 统一输入、原生下拉与按钮；原生 select 隐藏系统箭头、绘制同一箭头，高对比模式回退系统外观。
- 登录后可切换当前空间、刷新权限、切换主题、查看关于及打开账号菜单，语言在账号菜单中切换。侧栏分“业务”“管理”，详情有返回链接或分栏面板。
- “已打开页面”标签栏默认关闭，`web/application.json` 的 `navigation.openPageTabs` 开启；权限变化清理失效标签。
- 工作台卡片由模块注册表生成：名称、`descriptions` 一句说明、有创建权限且未关闭快捷创建的模块显示“新建”入口；不显示数量。
- 记录负责人显示本租户显示名，已撤销成员显示“前成员”，从不显示用户名或邮箱；成员页显示名称并标注“（你）”，自我撤销前端隐藏、后端拒绝。
- 授权矩阵为模块×动作网格，用户角色分配显示三步位置。
- 附件拖拽、多选、逐个上传与进度；仅图片与 PDF 预览，由服务端按文件头判定。
- 详情标题只出现一次（h2，页面 h1 为模块名）；搜索规则为可展开说明；冲突对照标出不同字段；页面主体填满视口高度。

验收修订（端到端走查后）：

- 确认框保持 28rem 宽、按钮间距 .75rem；放弃修改的确认默认聚焦“继续编辑”，“离开”为危险描边按钮。
- 登录错误只在表单内显示一条；未启用验证码时不提“验证码”；用户名不预填。
- 字段规则：说明只写限制（如“最多 200 个字符。”），错误用一句话说明要怎么填，不重复说明；字段默认必填，只给选填字段加“（选填）”。
- 范围用词全站统一：无权限 / 仅自己的 / 本租户全部 / 整个平台；范围由角色的逐键矩阵表达，成员没有独立数据范围上限。
- 添加成员按显示名/邮箱搜索全局账号，并可在同一步选择初始角色；已有成员进入详情。成员抽屉提供角色分配、原因与影响预览；停用暂停分配、启用重新检查后恢复、移除删除分配。内联开户与账号搜索的权限及隐私边界见 [成员](members.md)。
- 角色与授权：长说明收进“使用说明”；预览以可读列表展示（模块 · 动作：范围，附权限键），超范围项禁用并解释。内置角色与持有角色的矩阵只读；分配自己的角色只读。打开矩阵时滚动并聚焦标题；窄屏角色表为卡片。完整规则见 [角色](roles.md)。
- 附件：文件大小用 KB/MB；重命名成功提示“已重命名”；图片预览有最小展示区并显示原始尺寸。窄屏导航按钮为三线图标。

008-B应用与登录共用StarterViewport，使用完整100dvh的业务滚动port，不再接入旧版权浮条注入或专属 brand clearance 观察器。普通焦点滚动让整个动作进入视口，表单和确认框按动态视口限制高度。没有按文案删除DOM、透明遮挡或伪造授权码。按钮高度/间距只作用于公开el-button和自有控件，避免改变EP内部关闭按钮尺寸。

`style/starter-application.scss`只在`.starter-application`内提供语义tokens和Element公开变量；header自然高度，不以固定顶栏或隐藏页面横溢修复布局。PageContainer有标题、说明、actions和实际filters slot。辅助动作使用IconAction（必需label/静态icon，至少44px，hover和focus提示）；关键业务动作保留文字。StatusBadge只接label和五种有限tone，状态含义来自业务声明，不从颜色推断。EntityId默认显示首8/尾6的紧凑摘要，键盘展开完整值并复制原字节；浏览器拒绝复制时提供已聚焦、全选的只读原值文本框。

桌面列表保留完整语义table与具名键盘滚动区域；CRUD 列表（含008的customers）在窄屏使用名称、业务列、时间与行菜单的语义卡片，所有字段由真实详情链接访问，不能以横滚作为唯一手机体验。两种呈现消费同一授权查询结果，仅当前视口的呈现进入可访问树；不产生第二份请求或跨上下文缓存。行动作收在RecordMenu，EntityId默认摘要与复制同排，展开保留完整原值，不固定行高或裁掉大字内容。详情按实际字段在页面slot中书写，不建立运行时解释schema的通用CRUD/工作流解释器。当前只有有限下游详情fixture需要分组，未建立无实际复用的InfoSection。

“关于应用 / About this app”从登录/业务公共chrome可达，使用原生dialog.showModal；浏览器负责背景隔离、Esc与焦点返回。内容为当前应用声明的普通文本、版本和可选资料链接，不请求身份、不导航或改变epoch。PreviewVersion在about、drawer、业务表单及确认框期间暂停轮询，原dirty/auth保护保持。没有强制上游营销链接、BottomInfo、文件头或LICENSE原文字节消费。

007原声明展示迁移的历史验收记录：BottomInfo SHA25609b479e0b68faaf12a69369f463d66fac66f698ccc709680a19e4f94895f6c0f；web/openDocument.js SHA256001068112885228707497c6c437c8edee801037451c44061cd03c009b6501f77；根LICENSE SHA25625e83ca2ef06529725e603261ffac6dd522a1fadbf65351ce4027da9b85de40a。这些是历史制品的签收字节；008-B没有更改三者源文件，但新About不再导入这些内容。历史签收报告保持，不把旧展示断言套到新需求。

验证（精确Source/Build/run结果见任务台账；命令本身不代表通过）：

```sh
(cd web && corepack pnpm run test:state && corepack pnpm run lint:starter && corepack pnpm run build)
node scripts/test-e2e.mjs --suite module-quality --source FULL_COMMIT
python3 scripts/verify-default-experience.py --out NEW_PRIVATE_DOWNSTREAM
node scripts/verify-native-default.mjs --help
node scripts/verify-native-default.mjs --artifact PRIVATE_MANIFEST --repo DOWNSTREAM --out NEW_PRIVATE_REPORT
# 仅使用operator提供的本任务私有Pulse server/sink/source/库路径；不继承其runtime覆盖XDG。
node scripts/verify-native-default.mjs --artifact PRIVATE_MANIFEST --repo DOWNSTREAM --out ANOTHER_PRIVATE_REPORT --orca
```

module-quality保留真实CRUD/ID、chrome/About与剪贴板拒绝/异常展示任务，新增008-B生产品牌和实际404回退任务；安全业务分母独立。旧版权存在/预留区/强制原文断言的新要求映射见[历史用例映射](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-B-TEST-MAPPING.md)。下游qualitytasks继续使用原样生成文件与独立安全验证，不手补页面。原生Firefox实际textZoom=2、fullZoom=1与14→28等几何另记；CSS字体放大与DSF不能替代。Orca先原生HTML校准，再核实际SPEECH OUTPUT和非静音monitor录音，正常结束后读取已刷新的完整日志。读屏使用本任务私有Orca配置，显式选择实际可用的Mandarin（latin as English）语音并核实际输出中的cmn，不能把默认英文音频或非静音本身当作中文朗读通过。mock/fault/live/strict/native/人工review分开，不以截图存在或ARIA树代替任务。

008共享语言层使用zh-CN/en-US有限文本资源；LanguagePicker不改变session/viewEpoch、tenant或输入值。组件库locale/document.lang同步，字段错误/公共反馈不依赖服务器原始msg。登录页使用 ToolsDisclosure 收纳窄屏工具。应用顶栏保留独立操作按钮。关于文本及可选链接来自当前应用的有限双语声明。完整逐模块迁移与native/Orca证据仍按008账本单列，不以此文档声称验收完成。
