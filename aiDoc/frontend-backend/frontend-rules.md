# Starter 工程索引

遵循 [AGENT.MD](../../AGENT.MD) 与 [AGENTS.md](../../AGENTS.md)。
当前可执行入口与验证命令见 [README](../../README.md) 和 [操作手册](../../docs/starter/operations.md)。
业务范例为 server/internal/starter/projects 与 web/src/view/starter；HTTP装配在 internal/starter/runtime，认证在 localauth/externalauth。
服务通过context Principal与实时数据库授权，DTO显式字段，写入与审计同事务。前端使用Vue3/Element Plus和代码声明模块导航。
UI 约束、共享组件目录、设计 token 与已确认交互决策见 [视觉系统维护：AI 底座 UI 规范](../../docs/starter/visual-system.md#ai-底座-ui-规范)；新增或修改页面前先读。
历史平台教程已退役；不可从旧平台角色推断租户或manager权限。历史schema与显式导入证明仍保留。
