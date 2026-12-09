# Starter UI/UX 现代化

## 基本信息

- 提出日期：2026-12-09
- 当前状态：`active`
- 需求类型：前端体验 / 生成器 / 少量后端 DTO
- 优先级：高
- 需求文件：`aiDoc/memory/business/active/starter-ui-modernization.md`

## 用户原始意图摘要

基于一次完整的账号走查，修复已接受的问题清单，并让 UI/UX 达到现代水准；前提是本项目作为赋能其他 AI coding 项目的底座。

## 影响范围

- 后端：成员列表返回显示名；业务记录返回本租户内的 `ownerDisplayName`；列表上限计数；后端拒绝撤销自身成员资格。
- 前端：共享组件、四个默认模块页面、导航与顶栏、成员与授权页、附件上传。
- 文档：`docs/starter/visual-system.md`（AI 底座 UI 规范）、`generator.md`、`frontend-application.md`、`testing.md`。
- 插件 / 模块：startergen 模板升级为 v5，不保留 v4 兼容（当前无下游依赖）。

## 涉及对象

- 模块：projects、customers、workorders（生成）、attachments、members、access。
- 接口：成员列表、业务列表 meta、业务详情 DTO、成员撤销。
- 页面：`web/src/view/starter/**`、`web/src/view/layout/**`。
- 配置：标签栏开关（应用配置）。

## 已确认约束

- UI 规范见 `docs/starter/visual-system.md#ai-底座-ui-规范`，六条约束为验收依据。
- 页面组织：组合式共享组件 + 生成器输出显式薄页面，不建运行时 schema 解释器。
- 语言只在全局入口切换，编辑容器内不重复放置（变更 011 SH08 对应验收，见 `plans/011-DECISIONS.md`）。
- 负责人在本租户成员范围显示显示名，不返回用户名或邮箱；已撤销成员显示“前成员”。
- 添加成员仍输入 ID，提交前不回显；错误与不存在 ID 结果不可区分。邀请制作为后续需求，不在本次范围。
- 列表计数设上限，超出显示“上限+”，授权过滤先于计数。
- 主导航为侧栏与面包屑；标签栏默认关闭并保留配置开关（变更原“标签保留入口”）。
- 自我撤销成员资格：前端隐藏且后端拒绝。
- 阶段 1 设计 C+：宽屏原生表格（表头排序、单一更新时间列、无 ID 列、行菜单）；300ms 自动搜索 + Enter；可寻址详情 `/<module>/:id`，≥64rem 为列表旁非模态面板，以下为整页；新建/编辑为模态抽屉；成功反馈为页面内可关闭提示，不用 toast。
- view epoch 只在视图或租户变化时推进；列表入口以 `sharedView: true` 显式开启（仅对自身监听路由变化的页面）。
- `displayField` 始终为生成列表的主列，即使 `presentation.columns` 未列出（原“列子集无名称列 + 查看详情链接”行为改变）。
- 有修改时关闭编辑器（含“取消”）先确认。
- 阶段 2：计数上限 1000，meta 新增 `count`、`countCapped`；行与计数为两条独立语句（方案 A，仅展示用，并发写入时可能差几条）。生成器与 bundle 升为 v5，不兼容 v4。
- 每阶段一个 PR，从 origin/main 独立 worktree 开发；保持 module-quality、native/Orca、28+14 固定验收通过。

## 当前进展

- 阶段 0（规范、需求记录、截图基线）：draft PR XUJiahua/starter#36，分支 `feat/ui-guidelines-baseline`，基线源 `793c212b`。
- 阶段 1（共享 CRUD 组件与四模块迁移）：分支 `feat/ui-shared-crud`，叠在阶段 0 之上。`useCrudPage`/`StarterCrudView` 等组件见 visual-system 组件目录；projects、customers、attachments 改为薄页面，生成模板改为输出薄页面并重新生成 workorders（仍为 startergen v4 / bundle v4，版本升级留在阶段 2）；新增 `contracts/examples/fieldmatrix.json` 进入 `verify-generated.sh`；e2e、Orca/native 与下游 fixture 断言已按新结构更新，需在 CI 上确认。
- 阶段 2（有上限的计数、生成器 v5）：分支 `feat/ui-generator-v5-count`，叠在阶段 1 之上。

## 后续待办

- 阶段 1 遗留（P2，未纳入）：详情中名称重复显示；搜索规则改为可聚焦的展开说明；冲突的字段级差异；视觉层级打磨；fieldmatrix 的 CI 浏览器 lane；窄屏详情页同时出现模块 h1 与记录 h1。
- 阶段 3：导航分组、顶栏收拢、标签栏开关、模块注册表驱动的工作台。（基线核实：全新会话下手机导航抽屉默认关闭，无需修改。）
- 阶段 4：成员显示名、负责人显示名、自我撤销保护、授权矩阵网格与分步分配。
- 阶段 5：附件拖拽/进度/安全预览；核查各模块窄屏卡片（基线核实：projects、customers 已有卡片列表）。
- 阶段 6：替换剩余原生控件，视觉收尾与基线对比。
- 后续独立需求：成员邀请制。

## 更新规则

- 同一需求始终维护在同一个文件中
- 新信息优先补充到对应段落，不要另起一份重复记录
- 只有需求状态变化时，才在 `active/` 与 `done/` 之间移动文件
