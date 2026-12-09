# Starter 前端应用

入口 `/#/starter`，五业务模块及 `/#/starter/access` 静态角色入口在同一Vue共享布局。
`web/src/starter/modules/index.js` 显式导入本地descriptor，一份声明派生路由、导航、工作台与标题。
代码声明不是授权：server capabilities 给出逐namespace最终 E(key)、依赖交集动作、委派profile和管理资格。
entry只投影最终动作；不从membership scope、旧authority、manager提示或角色名字猜权限。
零数据member仍可有管理入口，platform角色可无tenant；平台权限不会产生tenant数据入口。

唯一当前生成格式是starter-bundle/v4、startergen/v4、tenant-permissions-v1；没有旧reader/receipt兼容。
安装还需显式Go Catalog/registry/config、starterd模块列表与PG grant。权限不因生成或导航安装自动授予。
当前各CRUD页面分别按read/create/update/delete最终范围控制，不把可更新等同可删除。
角色编辑用逐key矩阵与完整holder预览，binding未改项保留，dormant重审批显式选择；行政profile只读。

session/controller是唯一凭据写入口；业务client独立于旧Axios singleton。外部Cookie无效不回退；
任何同session迟到401整体失效，旧session响应不能写token/清新会话，非401迟到view响应丢弃。
未知退出结果锁定请求并串行重试，不能自动发替代认证；保留原unknown-auth恢复流程。

/me与/capabilities共同提交。普通刷新/改名不重挂载；实际权限/动作范围/委派fingerprint变化清除保护视图。
503/网络失败保留草稿并锁定提交；409保留输入，用户刷新再预览。mutation不自动重放。
导航守卫在dirty确认后才共同提交URL/tenant/history/tabs/storage，tenant来自有效namespace动作投影。
角色页namespace选择同样经过导航守卫，无第二套active-role。标签保留入口，不缓存业务数据。

原动态菜单、active-role、旧插件/API页面及旧布局链已删除；共享frame/header/aside/tabs已提取到真实消费者。
许可证、署名、上游品牌与固定版权浮条不再是项目级不可改保护项，web/openDocument.js也不因此永久锁定；后续按用户任务维护。历史签收哈希保留，不为调整这些内容重连旧产品。
真实浏览器覆盖主题、320/390/1280/1440响应式、键盘、200%文本、迟到响应/unknown-auth和角色/成员/Keycloak。

隐藏详情页可声明 `hidden: true, navOwner: 'StarterExampleList'`。owner必须是同模块存在的可见无参数静态入口，不能指自身、隐藏页或另一条归属链；重复name/path和跨模块引用拒绝。详情保留自己的entry检查，owner无权时不显示其面包屑链接。侧栏owner使用aria-current=location，真正当前入口使用page；面包屑当前项是非链接文本。导航、title和标签沿静态页面源，原有tenant/dirty/session guard不变。

生成页面与项目、客户、附件页面共用 `useCrudPage` 与 `StarterCrudView`（见[视觉系统维护](visual-system.md)的组件目录），编辑容器为ElementPlus公开top label的模态抽屉。EntityId可用键盘展开完整ID并复制原字节，以status文本反馈；缺失显示明确回退，不调用跨租户用户目录。

公共展示接口、应用品牌、图标/状态/表格与真实大字读屏的重放入口见[视觉系统维护](visual-system.md)。视觉层不读取token或重新加载membership；modal状态只暂停预览提示轮询，不改变导航/认证/权限guard。


当前默认业务页（customers/projects/workorders/attachments）以真实 RouterLink 进入可寻址详情 `/<module>/:id`，保留 tenant 和查询/页位置；≥64rem 时详情为列表旁的非模态面板，以下为整页。普通列表由服务端返回授权范围内 data+meta（limit、offset、hasMore、count、countCapped），显示真实行范围、有上限的总数与hasMore；手机使用卡片与可见的排序控件，全部字段在详情可达。表单使用错误汇总与行内错误、分组帮助、字段定位、显式409版本对照和unknown写入锁，有修改时关闭先确认。

页面声明 `sharedView: true`（仅可见入口页，覆盖其 navOwner 隐藏详情）后，路由 meta.view 为入口名：同一视图内的查询变化和列表↔详情移动不重挂载组件，旧响应由页面内请求序号丢弃；视图或 tenant 变化仍开启新 view epoch，权限 fingerprint 变化仍清除保护视图，dirty 草稿离开前仍确认。只对自身监听路由变化的页面开启；members、access、home 不声明。成员与角色页继续专用管理流程，两语言文本不改变提交值/账号/角色/权限。

传送到 body 的表单弹窗在公开根 class 上按动态视口限制高度并内部滚动；008-B不接入常驻版权浮条，也没有专属品牌留白。语言只在全局入口切换，编辑容器内不放语言选择；时间保持完整ISO/timezone可获取。

应用品牌为普通源码 `web/application.json`，同时提供初始HTML与Vue当前名称/副标题/两主题Logo/About，详见[品牌维护](application-branding.md)。不存在运行时品牌API或管理后台。
