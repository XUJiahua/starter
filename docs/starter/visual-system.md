# Starter 视觉系统维护

Starter沿Vue3/ElementPlus实现已批准V2的层级。参考固定提交e9c589ccc452e66b56ed42a8072ba67917058085；原型只作视觉来源，内存数据、研究切换与假搜索不进入生产。当前账号、tenant、面包屑、标签、权限刷新、退出、认证未知恢复及PreviewVersion仍由原controller提供。

## AI 底座 UI 规范

Starter 的下游主要由 AI 编码代理基于生成器和共享组件构建，UI 规范按此定位约束。本节是现代化改造（需求记录见 `aiDoc/memory/business/active/starter-ui-modernization.md`）的目标规范；标注“目标”的条目在对应阶段合并前，现行行为仍以本文其余段落为准。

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

| 场景 | 组件 | 约定 |
|---|---|---|
| 页面骨架 | `PageContainer` | 必填 `title`；`actions`、`filters`、默认 slot |
| 列表筛选区 | `ListToolbar` | 必填 `label`，渲染为具名 `search` 地标 |
| 行内操作 | `RowActions` | 统一间距的动作组 |
| 表单按钮区 | `FormActions` | 表单底部动作组 |
| 图标动作 | `IconAction` | 必填 `label` 与静态 `icon`，可选 `disabled`/`loading`/`pressed`，至少 44px |
| 空/无结果/禁用/无权 | `EmptyState` | `kind`: empty、no-results、disabled、forbidden |
| 页面级反馈 | `Feedback` | `kind`: info、success、error；`actions` slot |
| 状态标签 | `StatusBadge` | `label` + `tone`（neutral、info、success、warning、danger），含义来自业务声明，不从颜色推断 |
| 实体 ID | `EntityId` | 首 8/尾 6 摘要，键盘展开与复制原值 |
| 时间 | `RecordTime` | 完整 ISO/时区始终可获取 |
| 窄屏低频工具 | `ToolsDisclosure` | 必填 `label` |
| 账号菜单 | `AccountMenu` | `name`、`busy`；`logout` 事件 |

### 已确认的交互决策（目标）

- 编辑容器统一使用抽屉；语言只在全局入口切换，不在编辑容器内重复放置，切换语言仍不清除草稿。
- 记录负责人在本租户成员范围内显示显示名，不返回用户名或邮箱；已撤销成员显示“前成员”，ID 经 `EntityId` 可得。
- 添加成员仍输入账号 ID，提交前不回显账号信息；错误 ID 与不存在账号返回不可区分的结果。
- 列表显示有上限的计数（超过上限显示“上限+”），授权过滤先于计数；无精确总数时保留上一页/下一页。
- 主导航为侧栏与面包屑；“已打开页面”标签栏默认关闭，作为应用配置开关保留，权限变化时清理失效标签。

008-B应用与登录共用StarterViewport，使用完整100dvh的业务滚动port，不再接入gva-vite-svg生产版权浮条或专属brand clearance观察器。普通焦点滚动让整个动作进入视口，表单和确认框按动态视口限制高度。没有按文案删除DOM、透明遮挡或伪造授权码。按钮高度/间距只作用于公开el-button和自有控件，避免改变EP内部关闭按钮尺寸。

`style/starter-application.scss`只在`.starter-application`内提供语义tokens和Element公开变量；header自然高度，不以固定顶栏或隐藏页面横溢修复布局。PageContainer有标题、说明、actions和实际filters slot。辅助动作使用IconAction（必需label/静态icon，至少44px，hover和focus提示）；关键业务动作保留文字。StatusBadge只接label和五种有限tone，状态含义来自业务声明，不从颜色推断。EntityId默认显示首8/尾6的紧凑摘要，键盘展开完整值并复制原字节；浏览器拒绝复制时提供已聚焦、全选的只读原值文本框。

桌面列表保留完整语义table与具名键盘滚动区域；008的customers在窄屏使用名称、联系方式、时间与实际允许动作的语义卡片，所有字段由真实详情链接访问，不能以横滚作为唯一手机体验。两种呈现消费同一授权查询结果，仅当前视口的呈现进入可访问树；不产生第二份请求或跨上下文缓存。RowActions统一有间距的动作及合理目标宽度，EntityId默认摘要与复制同排，展开保留完整原值，不固定行高或裁掉大字内容。详情按实际字段使用普通Vue分组，不建立通用CRUD/工作流解释器。当前只有有限下游详情fixture需要分组，未建立无实际复用的InfoSection。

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

module-quality保留真实CRUD/ID、chrome/About与剪贴板拒绝/异常展示任务，新增008-B生产品牌和实际404回退任务；安全业务分母独立。旧版权存在/预留区/强制原文断言的新要求映射见plans/008-B-TEST-MAPPING.md。下游qualitytasks继续使用原样生成文件与独立安全验证，不手补页面。原生Firefox实际textZoom=2、fullZoom=1与14→28等几何另记；CSS字体放大与DSF不能替代。Orca先原生HTML校准，再核实际SPEECH OUTPUT和非静音monitor录音，正常结束后读取已刷新的完整日志。读屏使用本任务私有Orca配置，显式选择实际可用的Mandarin（latin as English）语音并核实际输出中的cmn，不能把默认英文音频或非静音本身当作中文朗读通过。mock/fault/live/strict/native/人工review分开，不以截图存在或ARIA树代替任务。

008共享语言层使用zh-CN/en-US有限文本资源；LanguagePicker不改变session/viewEpoch、tenant或输入值。组件库locale/document.lang同步，字段错误/公共反馈不依赖服务器原始msg。ToolsDisclosure在窄屏集中低频工具，账号/tenant/品牌/preview仍可见，展开暂停预览提示轮询；桌面工具保持原位。关于文本及可选链接来自当前应用的有限双语声明。完整逐模块迁移与native/Orca证据仍按008账本单列，不以此文档声称验收完成。
