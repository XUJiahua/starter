# 011 实施范围与验收

状态：M0已冻结；首批共享组件已实现，首个真实开发预览和键盘联调已完成，正式生产/完整验收继续，尚未验收。唯一Worker延续008，无新Agent。

- 实际origin/main：`70c59cc97345eb4e1b2cfd01fcc42aaeb10cc2d0`。
- 依赖PR25固定：`94b690db3cdfca6c89cbbdddba4e80a8873d829a`；本分支从main创建，正常no-ff merge，基线`1d890ea2b5b2e7af280d15edabea55fb70104767`。
- 独立worktree `starter-shell-simplification` / branch `feat/starter-shell-simplification`；008分支、制品、预览和冻结证据不修改。PR25已由父合入main e255782；新011 PR以main为base，仅审011增量。依赖历史和原正常merge保留。
- 精确父计划 `011-starter-shell-simplification.md` SHA256 `d26a032e67e8100a6d56e20907dc1074084a6a4f62d6ef43dc4e4e537b2860e8`，保持原文。
- 用户最新协作规则来自父工作区 `aiDoc/memory/long-term/visible-progress-and-validation.md`：先可见、可点界面与前后图，再集中稳定候选门禁。明确planned/implemented/accepted/merged，界面预览附本环境专属演示账号密码。

## 范围与排除

仅共享壳层：application header、账号/工具入口、PreviewVersion/About元数据、ApplicationTabs及必要双语/消费者测试。移除独立context/breadcrumb/account/tenant/preview横栏；租户在顶栏常显；账号与退出收入可键盘操作的披露菜单；预览小标记与About完整版本/Build；紧凑下划线导航标签，保留链接/关闭/溢出。

不重做表格/搜索/列表数据，不新增自动隐藏header、CMS或配置解释器；不改认证、session/epoch、权限、API、tenant/owner规则、mutation/version/audit、Go module、schema/迁移、依赖。原危险按钮对比度、单焦点、409/unknown5xx不重放保留。

## SH01–08 / 风险与验证

| AC | 可观察结果 | 风险对应检查 |
| --- | --- | --- |
| SH01 | 独立信息横栏和专属占位真正移除；原功能有入口 | DOM/geometry及桌面390/320前后生产或真实开发截图，禁止仅遮挡 |
| SH02 | 租户值始终可见，真实切换遵守原dirty/epoch/权限规则 | beta/alpha切换、dirty取消/确认、旧请求不能恢复旧tenant；不修改navigation/context |
| SH03 | 账号键盘开关、操作、Escape焦点返回；About完整版本可达 | 真实Enter/Space/Tab/Escape、退出原锁写安全用例、About无业务请求/暂停预览 |
| SH04 | 列表无重复包屑，真实详情返回保留tenant/query/offset/tabs | 搜索/排序/offset20→anchor详情→返回/浏览器back、dirty导航守卫 |
| SH05 | 紧凑下划线tabs，可切换/关闭/溢出，焦点/触控面积保留 | 原tabs身份测试+键盘focus滚动可达及44px目标，不缩字号或裁文字 |
| SH06 | 两语言/320/390/1280/1440/长名称/light/dark/forced-colors/text200可操作 | 定向真实浏览器与原生Firefox text-only200；不机械复跑PG/TLS/Orca全集 |
| SH07 | 同视口/字体/页面状态记录header/tabs/内容起点前后差值 | 新一次性fixture同样例、桌面目标约48–60px以实测为准；不固定高度硬裁 |
| SH08 | 品牌/i18n/About pause/单focus/gap/业务行为保持 | 原branding/visual/frontend/product相关case；保留原69及独立安全分母身份 |

> UI 现代化阶段 1 变更 SH08 的 i18n 部分：编辑容器内不再放置语言选择，语言只在全局入口切换，编辑器随之切换（product-experience PX11、inventory default-shape 已改为此断言）。决策记录见 `aiDoc/memory/business/active/starter-ui-modernization.md`。

## 权限矩阵与schema

角色/tenant membership/owner/业务动作矩阵完全不变：none拒绝、own仅自己、tenant仍受membership硬上限；UI入口变化不授权。只复用现有requestNavigation/closeApplicationTab/logout调用链，不复制认证状态机。无schema、seed契约或迁移变化；早期预览用全新一次性本地开发Dataset与独立owner登记，不复用旧persona/CA/DB。

## 执行与命令

1. 首个可点增量：真实Vue/EP组件和本地开发APIfixture，提前交新预览/专属demo账号密码及前后1440/390/320截图，明确Vite开发与生产边界；不等待全CI。
2. 小改只跑受影响检查：`cd web && corepack pnpm run test:state`、`corepack pnpm run lint:starter`；现有Environment `scripts/test-e2e.mjs --suite frontend-integration,presentation,product-experience`按影响定向选择；布局/键盘/tenant-dirty/tabs/i18n实际验证，原失败与新分母分列。
3. logout入口变化只同步测试的公开账号菜单操作helper，不改原标题、请求/锁写/安全断言；新壳层case另列。
4. 收敛后固定候选、真实production build/原生text200布局检查和最终适用完整CI；Go/PG/strict/OIDC实现不变以显式字节等同性引用008证据，不机械重跑本地全集。独立审查由父安排，自动返修最多2轮，不自审APPROVE/Ready/merge/deploy。
5. 环境故障有限诊断，不盲整套重跑。公开缓存可复用，新owner state `starter-shell-simplification-11my3o3u`0700、日志/凭据0600；端口使用前bind登记，旧服务不kill、不占他人端口。

## 首批可见实现

移除context横栏；租户短标签并入顶栏且值常显；原logout逻辑不变，入口收入原生button+popover账号披露面板（不支持时有限手动fallback）；About新增完整Build；tabs保留真实router links、44px目标与横向滚动，激活时仅滚动自身，不自动导航或滚动页面。

Modern Web Guidance已先focused search/retrieve `navbar`、`css-layout`、`accessibility`、`tabs`。实际采用原生popover与受支持检测/定位fallback；页面导航不用ARIA tablist（tabs指南明确禁止用于page navigation）；min-inline-size:0、wrap与auto overflow保持原文和焦点可达，不遮挡/硬裁。npm安装客户端挂起已有限收尾；同一官方无依赖CLI tarball以registry integrity验证后直接执行，无全局安装/代理/trust修改。原37 state检查与lint已通过，不等同于布局/交互验收。

## 首个可操作增量与原断言迁移

Source `2caa53dd`真实开发预览已提供before32540/after32541和专属新demo账号密码。Worker逐张查看1440/390/320六张图，内容起点分别上移59.5/33/33px，document无横溢出；账号Enter/Space/Tab/Escape回焦、About完整开发版本与回焦实际通过。证据在本owner `first-visible-comparison.json`，Build/artifact为null，不称生产通过。

测试入口旧→新：header直接logout→账号披露后相同logout；常显account文本→打开账号面板核相同principal（不删旧会话/竞态断言）；tenant显示“当前租户”→短标“租户”，combobox accessible name仍“当前租户”；preview正文完整版本→小标记且status accessible name保留完整版本，About核完整Build；logout icon tooltip→有明确文字的44px操作及账号键盘返回，不声称旧tooltip仍存在。原69和frontend30标题/身份保留；新增011四项presentation场景另列（原presentation1→5），mocked明确分类。原生旧harness只同步公开账号入口，不套未运行结果。
