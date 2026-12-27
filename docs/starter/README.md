# Agent-native Enterprise Starter

独立 Go/Gin/GORM + Vue 3/Element Plus Starter。许可证、署名与应用品牌按[当前维护规则](../../aiDoc/relations/licensing-and-branding.md)及用户任务维护，不设项目级原样保留或必须展示保护。
提供项目、工单、客户、私有附件与成员管理，使用一套代码声明导航。账号、租户、成员、角色（权限→范围）与分配在页面管理，实时查库授权。

## 按任务开始

- **试用应用**　[启动本地环境](../../README.md#本地启动) → [首次进入租户](../../README.md#首次进入租户) → [分配角色](roles.md)。
- **开发业务**　[开发与交付工作流](development-workflow.md) → [模块与测试索引](../../aiDoc/modules/module-index.md) → [接口契约](../../aiDoc/frontend-backend/starter-contract.md) → [前端](../../web/README.md)与[后端](../../server/README.md)。
- **验证变更**　[独立预览](preview.md) → [本地验收矩阵](operations.md#验证时机) → [测试分层](testing.md) → [CI 分流](ci-throughput.md)。
- **准备发布**　[部署入口](../../deploy/README.md) → [原生发布包](production-delivery.md#原生发布包) → [数据库与升级](production-delivery.md#数据库与升级)。

## 维护文档

[支持范围](roadmap.md)区分现有能力和后续扩展。
当前行为从本页维护文档接手；[早期交接](handoff.md)为历史快照，
后续实验、合并事实和证据边界见[交接归档](../../plans/archive/starter-handoff/README.md)。

| 能力 | 维护文档 |
| --- | --- |
| 任务生命周期、Agent 职责、并行开发与交付 | [开发与交付工作流](development-workflow.md) |
| 原生环境、按影响验收与分层反馈 | [预检与预热](operations.md#原生预检与依赖预热)、[验收矩阵](operations.md#验证时机)、[诊断与计时](testing.md#诊断与反馈效率) |
| 认证、租户/owner与事务审计 | [架构](architecture.md)、[OIDC](oidc.md) |
| 身份与页面规则 | [已确认设计](identity-design.md) |
| 在线开户/授权、离线首位管理员初始化与迁移 | [操作](operations.md)、[账号创建与初始化](account-provision.md)、[当前schema](schema-lineage.md) |
| 业务页面与成员管理 | [前端应用](frontend-application.md)、[成员](members.md)、[客户](customers.md)、[附件](attachments.md) |
| 离线生成、CRUD 28项/角色14项/查询12项独立验收 | [生成](generator.md) |
| 历史字节证明与显式业务导入 | [SQL存档](legacy-schema.md)、[数据归属](legacy-data-inventory.md) |
| 角色、矩阵与受限委派 | [角色](roles.md) |
| 独立下游与底座升级 | [演进](evolution.md) |
| 嵌入交付、最小PG权限、备份恢复 | [生产交付](production-delivery.md) |
| 可选边缘隧道、独立 Agent 与已有内网应用接入 | [使用与运维](tunnel.md)、[高级模块接入](advanced-modules.md) |
| 公网 TLS + HTTP 内网应用的持续人工 Demo | [架构与部署](tunnel-http-demo.md) |
| 品牌、主题与可访问性 | [应用品牌](application-branding.md)、[视觉系统](visual-system.md) |
| 依赖门禁 | [运行依赖](runtime-dependencies.md) |

旧管理控制台、Casbin/active-role、插件、在线菜单/生成器与旧MCP退役；平台与租户权限独立，平台不隐式进入租户。
只保留一个当前模型，新安装与后续追加迁移不读取历史兼容模式。历史SQL字节保留，不自动drop或导入旧授权。
仅空库首位管理员离线 init，其余在线治理；旧身份、授权、业务或导入数据非空时 0012 替换迁移拒绝，开发库重建。

默认页面、主题、图标、关于与许可及原生大字/读屏维护见[视觉系统](visual-system.md)；枚举caption/有限tone与主字段声明、只读安装plan/doctor见[离线生成](generator.md)。
