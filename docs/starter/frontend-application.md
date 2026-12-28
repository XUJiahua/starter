# Starter 前端应用

嵌入式发布只公开受信清单中的固定静态文件。固定 JS/CSS 在路由注册时预生成有利的
gzip 表示，按 `Accept-Encoding` 协商并返回 `Vary: Accept-Encoding`；解码后的
字节与构建清单一致，缺省及不接受 gzip 的请求保留原文。GET/HEAD 的长度对应所选
表示，HEAD 不发送正文。HTML 保持 `no-store`；认证/API、用户内容、图片和字体不
进入此压缩路径，不使用会混合会话数据的全局压缩中间件。

发布分包把共享启动、状态、权限和布局代码集中到共享块，第三方依赖独立分组，
业务页面按功能目录保留懒加载。真实 production 构建图回归限制每个路由的必需
JS 闭包至多4个，为有界网关的CSS与bootstrap API保留余量；分包不改变实时鉴权、
准入时限或slot数量。构建保留源执行顺序，浏览器另验匿名加载无提前业务请求。

入口 `/#/starter`，业务、成员、角色与平台治理入口在同一Vue共享布局；角色页为 `/#/starter/access`，平台账号、租户、身份提供方、模块与平台审计页面位于 `/#/starter/platform/*`。
平台管理员在 `/#/starter/platform/modules` 配置入口。租户用户从 `/#/starter/tunnel` 进入边缘隧道，接入向导与站点详情归属该入口。仅管理模式的限制见[预览手册](preview.md#应用泛域名预览)。
`web/src/starter/modules/index.js` 显式导入本地descriptor，一份声明派生路由、导航、工作台与标题。
代码声明不是授权：`starter-capabilities/v4` 给出 `spaces`、`enabledModules` 和 `fingerprint`；每个 space 包含平台/租户身份、最终逐键 permissions 与依赖交集 actions。
entry只投影该空间的最终动作，不从成员关系、外部角色、旧authority或角色名字猜权限。注册表先检查 enabledModules，再筛选当前空间动作；权限变更后重新加载上下文。
零数据成员仍可有明确管理权限；平台账号可无租户成员关系，平台权限不会产生租户业务入口。

唯一当前生成格式是starter-bundle/v5、startergen/v5、tenant-permissions-v2；没有旧reader/receipt兼容。
安装还需显式Go Catalog/registry/config、starterd模块列表与PG grant。权限不因生成或导航安装自动授予。
当前各CRUD页面分别按read/create/update/delete最终范围控制，不把可更新等同可删除。
角色编辑使用逐key矩阵与受影响成员预览；编辑比较完整旧/新矩阵，分配仅检查 changed 项的完整角色，均不得超出操作者自身范围。
内置角色不可编辑，持有角色（含暂停分配）不能修改矩阵、启停或删除；不能修改自己的分配。成员停用暂停分配，启用重新检查后恢复，移除删除分配。版本与保护规则见 [角色](roles.md) 和 [成员](members.md)。

session/controller是唯一凭据写入口；业务client独立于旧Axios singleton。外部Cookie无效不回退；
任何同session迟到401整体失效，旧session响应不能写token/清新会话，非401迟到view响应丢弃。
未知退出结果锁定请求并串行重试，不能自动发替代认证；保留原unknown-auth恢复流程。
首次改密和本人改密由服务端撤销原会话。改密成功后若退出未确认，登录页保留改密成功提示，只允许主动重试结束会话。其他标签页已切换本地凭据时，要求刷新核对，禁止替新会话退出。
外部关联回调在发出完成请求前标记当前历史记录。已打开页签只保存常规账号地址。切换页签、权限刷新重挂载、请求失败和页面重载都不能重新提交。结果未知时当前页面锁定账号变更，仍可退出。成功后回读身份资料再移除回调参数，历史状态仅供显示和防重，身份和授权仍由服务端校验。

/me与/capabilities共同提交。普通刷新/改名不重挂载；实际权限/动作范围fingerprint或enabledModules变化清除保护视图。
503/网络失败保留草稿并锁定提交；409保留输入，用户刷新再预览。mutation不自动重放。
导航守卫在dirty确认后才共同提交URL/tenant/history/tabs/storage，当前空间来自有效spaces动作投影。
角色页租户选择同样经过导航守卫，无第二套active-role。标签保留入口，不缓存业务数据。

原动态菜单、active-role、旧插件/API页面及旧布局链已删除；共享frame/header/aside/tabs已提取到真实消费者。
许可证、署名、上游品牌与固定版权浮条不再是项目级不可改保护项，web/openDocument.js也不因此永久锁定；后续按用户任务维护。历史签收哈希保留，不为调整这些内容重连旧产品。
真实浏览器覆盖主题、320/390/1280/1440响应式、键盘、200%文本、迟到响应/unknown-auth和角色/成员/Keycloak。

隐藏详情页可声明 `hidden: true, navOwner: 'StarterExampleList'`。owner必须是同模块存在的可见无参数静态入口，不能指自身、隐藏页或另一条归属链；重复name/path和跨模块引用拒绝。详情保留自己的entry检查，侧栏标识归属入口，详情通过页面内返回链接回到列表。导航、title和标签沿静态页面源，原有tenant/dirty/session guard不变。

接口响应与错误处理以[接口契约](starter-contract.md)为准。页面支持字段提示、错误定位和键盘操作；在真实页面走查登录、切换空间、操作、失败恢复与返回路径，区分模拟故障和真实请求。

生成页面与项目、客户、附件页面共用 `useCrudPage` 与 `StarterCrudView`（见[视觉系统维护](visual-system.md)的组件目录），编辑容器为ElementPlus公开top label的模态抽屉。EntityId可用键盘展开完整ID并复制原字节，以status文本反馈；缺失显示明确回退，不调用跨租户用户目录。

[标识展示](visual-system.md#长标识与核对)只使用当前响应中可见的名称、归属和角色。成员行的账号取 `accountId`，不能用成员记录 `id` 替代。短码只帮助辨认，选择值、提交、审计筛选、复制和路由均使用原值。不得从角色名推断身份或权限，也不额外请求其他空间的目录。

公共展示接口、应用品牌、图标/状态/表格与真实大字读屏的重放入口见[视觉系统维护](visual-system.md)。视觉层不读取token或重新加载membership；modal状态只暂停预览提示轮询，不改变导航/认证/权限guard。


当前默认业务页（customers/projects/workorders/attachments）以真实 RouterLink 进入可寻址详情 `/<module>/:id`，保留 tenant 和查询/页位置；≥64rem 时详情为列表旁的非模态面板，以下为整页。普通列表由服务端返回授权范围内 data+meta（limit、offset、hasMore、count、countCapped），显示真实行范围、有上限的总数与hasMore；手机使用卡片与可见的排序控件，全部字段在详情可达。表单使用错误汇总与行内错误、分组帮助、字段定位、显式409版本对照和unknown写入锁，有修改时关闭先确认。

页面声明 `sharedView: true`（仅可见入口页，覆盖其 navOwner 隐藏详情）后，路由 meta.view 为入口名：同一视图内的查询变化和列表↔详情移动不重挂载组件，旧响应由页面内请求序号丢弃；视图或 tenant 变化仍开启新 view epoch，权限 fingerprint 变化仍清除保护视图，dirty 草稿离开前仍确认。只对自身监听路由变化的页面开启；members、access、home 不声明。成员与角色页继续专用管理流程，两语言文本不改变提交值/账号/角色/权限。

传送到 body 的表单弹窗在公开根 class 上按动态视口限制高度并内部滚动；008-B不接入常驻版权浮条，也没有专属品牌留白。登录页可切换语言，登录后从账号菜单切换，编辑容器内不放语言选择；顶栏保留“当前空间”原生下拉框与刷新、主题、关于；侧栏按模块 `group` 分为“业务”“管理”；“已打开页面”标签栏默认关闭（`web/application.json` 的 `navigation.openPageTabs`）；工作台按模块注册表显示业务快捷行和管理链接，支持快捷创建且有创建权限的模块提供“新建”入口（`?create=1` 打开编辑器）；时间保持完整ISO/timezone可获取。

应用品牌为普通源码 `web/application.json`，同时提供初始HTML与Vue当前名称/副标题/两主题Logo/About，详见[品牌维护](application-branding.md)。不存在运行时品牌API或管理后台。
