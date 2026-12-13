# Starter 交接历史快照（2026-12-06）

本文件正文冻结于下述早期基线，旧身份模型、计数、待办和未实现状态不代表当前产品。
接手使用 [Starter 总览](README.md)、[架构](architecture.md)与[操作](operations.md)。
后续实验与合并事实见[交接归档](../../plans/archive/starter-handoff/README.md)；原协调入口为 [Issue #14](https://github.com/XUJiahua/starter/issues/14)。

## 当前交接状态（2026-12-06，Asia/Shanghai）

代码与验证基线：`b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa`；这是已合并 PR #20 的 main。此处记录代码状态，不表示已部署。

- #1–#13、#15、#16、#19、#20 已合并。#19 提供统一业务应用，#20 提供独立运行时与受限本地 RBAC。
- [该 main 的实际 CI](https://github.com/XUJiahua/gin-vue-admin-v2/actions/runs/47656515587)：**14/14 成功**。main 受保护，必须通过 starter-gate。
- 工具链：Go 1.27.2+、Node 24、pnpm 10.34.8；唯一当前锁为 pnpm-lock.yaml。
- 已有项目、工单、客户、私有附件、成员、角色与授权 UI。导航静态声明，服务端实时授权。
- starterd 独立运行并嵌入 Vue；starterdev + Vite 用于开发。旧后台聚合器、Casbin/active-role、动态菜单、插件及旧在线生成/MCP 产品已退役。
- 当前生成 bundle/基础格式 v3、策略 tenant-permissions-v1；有限 CRUD 生成，8 文件精确重放，固定 28 + 独立 14 角色断言。两当前下游共 84 项。
- 本次核对的 main 生产依赖 audit 为 0；完整树仅 1 项开发依赖 moderate。扫描是指定时点证据，发布前重跑。
- 尚未验证真实使用者、真实业务交付效率、目标 staging/生产容量或 SLA。

## 目标、背景与职责

基于 gin-vue-admin，使用 Go/Gin/GORM + Vue 3/Element Plus 和上游 Go module 名称，交付方便开发者和 Coding Agent 使用的企业应用底座。许可证、署名与应用品牌按用户任务维护，不设项目级不可改或必须展示保护。普通源码、显式权限、追加迁移、Git/PR/CI 是交付载体。

远期体验可以是业务人员对话表达需求、查看预览并批准发布。**完整对话平台并非当前已批准的下一阶段建设任务，也不是 Starter 的交付前置。** 用户提出了其复杂度疑问；当前建议先复用已有对话/Coding Agent 工具和代码托管/CI流程，保留技术人员审阅与部署职责，再用真实试点判断哪些步骤值得自动化。此建议尚不表示平台建设授权。

Starter 负责业务运行时、业务权限/审计、离线工具和验证/交付契约。会话管理、Agent 调度、多用户执行沙箱、应用版本预览服务及发布控制面尚未实现；本轮不新增这些服务。

## 已交付能力

1. 身份与权限：本地密码/OIDC 统一到本地 Principal/DB 角色；不信任外部角色。逐 key 允许范围合并后与 membership 上限、动作依赖求交；单 SQL 快照 Decision 同时约束前读与写，分页前应用 tenant/owner。
2. 动态业务 role/矩阵/binding UI，固定离线行政 profile，受限委派；自我提权/最后管理员/旧代次绑定保护、版本/预览校验与事务审计。Manager 独立授权。
3. 共享 access 与 audit 包，五模块和生成器执行同一边界；业务写入、版本检查与审计同事务。旧“公共授权/审计待抽取”不再是准确待办。
4. 统一工作台、模块导航、主题与共享布局、独立客户端和会话/视图状态隔离。工作台是业务应用入口，不是应用构建器。
5. 唯一当前安装模型、离线开户/身份绑定/授权/追加迁移；无历史产品接管、旧角色导入或旧 receipt/lock 兼容承诺，不自动 drop。
6. 真 PostgreSQL/Keycloak/浏览器、有效 receipt 的 owner/漏 read/漏 role 缺陷对照、并发授权反例、非 root 只读容器、最小 PG 权限与独立库恢复演练。

文档入口：[总览](https://github.com/XUJiahua/gin-vue-admin-v2/blob/b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa/docs/starter/README.md)、[角色](https://github.com/XUJiahua/gin-vue-admin-v2/blob/b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa/docs/starter/roles.md)、[演进](https://github.com/XUJiahua/gin-vue-admin-v2/blob/b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa/docs/starter/evolution.md)、[生产交付](https://github.com/XUJiahua/gin-vue-admin-v2/blob/b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa/docs/starter/production-delivery.md)。

## 证据能证明什么、不能证明什么

- 当前两个下游有真实业务代码/新权限/追加列迭代；用于底座更新的 fixture 只增加说明文档。不能据此宣称任意核心/schema 升级零业务 diff。历史 112/112、7 文件、membership-v1 与旧 npm 数字不作为当前指标。
- [独立库存实验 #18](https://github.com/XUJiahua/gin-vue-admin-v2/pull/18) 仍为 Draft / DO NOT MERGE，非当前 main 成果：冻结 80 项，3/80 → 79/80 → 80/80，用满两轮修复；缺陷对照检出 1/1。该实验整体 [CI](https://github.com/XUJiahua/gin-vue-admin-v2/actions/runs/47538671320) 实际 12/14 失败（evolution、starter-gate）。不证明首轮稳定、无人交付或生产效率。
- verifier 会执行候选代码，明确不是恶意代码沙箱；隔离 worktree/CI 不等于多用户 Agent 执行平台。
- 发布脚本和恢复演练不等于目标环境上线。限流/HA/容量/告警/RPO/RTO仍待真实部署验证。
- 依赖/包体测量是指定 SHA 和工具链的记录，不是运行性能或生产 SLA。

## 后续顺序（建议，未自动启动实施）

- [ ] 选择一个真实消费者与业务流程；至少覆盖超出 CRUD 的状态流转/跨实体规则，提前冻结业务验收和角色矩阵。
- [ ] 用现有 Coding Agent + 当前 Starter 完成交付，记录人工介入、返工、耗时与维护成本；若继续库存题，应适配当前契约并保留独立领域 oracle，不直接合入旧实验。
- [ ] 有目标后建设最小 staging：starterd + PG、域名/TLS、secret 引用、备份目标及责任人，验证 E2E/撤权/恢复/回退和观测。
- [ ] 试点暴露重复步骤后，再补薄脚本、预览链接与审批入口；仅在多用户隔离、任务恢复、凭据/配额等成为实际需求时，评估独立控制面。
- [ ] 按实际业务另立对象存储、复杂流程、外部角色同步、容量/HA等任务，不预先扩建通用平台。

## 接手与验证

从 origin/main 新建独立 worktree；先读 AGENT.MD、AGENTS.md、docs/starter/{README,architecture,operations}.md。开发使用一次性数据库；真实凭据不进入仓库/Issue。

主要入口：`bash scripts/verify.sh`；PG/Keycloak/delivery/evolution 按 operations.md 与当前 CI 的真实参数执行。升级目标使用接手时审阅的完整 SHA。PR 通过全部适用 gate 后仍需源码 review，合并与部署按任务授权执行。

## 先采用的轻量交付路径（建议）

业务人员在已有对话工具中描述需求和反馈；技术人员维护规格、运行 Coding Agent、审阅 PR 与组织发布。
Agent 使用仓库既有契约和脚本，测试通过后产出可运行版本；预览先由技术人员建立隔离测试环境并提供链接。
这一步接受技术人员参与，不宣称业务人员已能全程自助。

| 职责 | 优先采用 |
| --- | --- |
| 对话、代码修改 | 现有对话/Coding Agent 工具 |
| 需求与可追溯版本 | 业务规格、Issue、普通 Git/PR |
| 业务边界与验证 | Starter access/audit、现有 verifier 与 CI |
| 预览、上线与恢复 | 明确环境上的脚本与技术人员审阅操作 |
| 后续自动化 | 只封装试点中反复出现且边界明确的步骤 |

不在当前业务进程中嵌入 Agent，也不为本阶段重新实现聊天界面、通用调度器或工作流引擎。
若后续确认需要业务人员自助，再单独定义最小预览/审批入口；多用户执行前必须补足可信执行隔离、凭据与资源边界。
