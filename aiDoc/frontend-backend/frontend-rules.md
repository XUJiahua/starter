# 前端改动检查

- 在[模块声明](../../web/src/starter/modules/index.js)注册页面。隐藏详情页用 `navOwner` 指向同模块可见入口，
  详情独立检查读取权限。仅在页面自行监听路由变化时启用 `sharedView`。
- [注册表](../../web/src/starter/modules/registry.js)先检查 `enabledModules`，再按当前空间的动作筛选入口。
  允许创建的账号未必能读取列表。权限变更后重新加载上下文。
- 使用[会话控制器](../../web/src/starter/session/controller.js)管理凭据。相同会话的 401 使会话失效，
  旧会话响应不得覆盖新会话。离开有改动的页面先确认，丢弃旧视图的迟到响应。
- 列表读取服务端的 `data` 与 `meta`，按 `hasMore` 翻页。变更失败按[请求边界](boundary.md)处理。
  表单提供字段提示、错误定位和键盘操作，双语文案不改变提交值。
- 复用[前端应用](../../docs/starter/frontend-application.md)和[视觉系统](../../docs/starter/visual-system.md)中的组件。
  在真实页面走查登录、切换空间、操作、失败恢复与返回路径，区分模拟故障和真实请求。

开发命令见 [web/README](../../web/README.md)，最终验收见[操作手册](../../docs/starter/operations.md#验证时机)。
