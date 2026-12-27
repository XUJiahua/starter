# Starter 前端

Vue 3 与 Element Plus 应用。使用 Node 24 和 [package.json](package.json) 指定的 pnpm。
首次运行按[根目录说明](../README.md#本地启动)同时准备后端和 Vite 代理。Docker 开发容器只热更新 `web/src`。

从 `web/` 执行前端检查：

```bash
corepack pnpm install --frozen-lockfile
corepack pnpm run test:state
corepack pnpm run lint:starter
corepack pnpm run build
```

构建先验证模块和品牌声明，再生成 `dist/`。正式嵌入与制品校验见[生产交付](../docs/starter/production-delivery.md#构建与运行)。
`corepack pnpm run test:e2e` 默认只运行 app，需先按[预览手册](../docs/starter/preview.md)准备独立环境。
套件选择与覆盖范围见[测试说明](../docs/starter/testing.md)。

- [页面声明](src/starter/modules/index.js)和[注册表](src/starter/modules/registry.js)决定路由与导航。
- [业务页面](src/view/starter)调用[接口封装](src/api/starter)，遵循[会话与视图规则](../docs/starter/frontend-application.md)。
- [共享组件](src/components/starter)和[视觉系统](../docs/starter/visual-system.md)负责通用交互。
- [应用配置](application.json)维护[品牌](../docs/starter/application-branding.md)和可选页面标签栏。
