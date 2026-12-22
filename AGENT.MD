# Agent-native Enterprise Starter

本仓库交付 Go/Gin/GORM + Vue 3/Element Plus 的独立 Starter，Go module 名称为
`github.com/XUJiahua/starter/server`。
许可证、署名、品牌及固定版权浮条按用户任务维护，不是项目级不可变保护项。

先读 `AGENTS.md`、`docs/starter/README.md`、`architecture.md`、`operations.md`。
认证变更还须读 `docs/starter/oidc.md`。业务参考实现是
`server/internal/starter/projects` 与 `web/src/view/starter`，生成使用离线 startergen。

- 在从 origin/main 创建的独立 worktree 开发，使用一次性数据库；禁止直接推 main。
- 实施前记录 scope、排除项、编号 AC、权限矩阵、schema 影响与验证命令。
- 业务服务接受 context，使用 identity.FromContext；只通过构造注入访问数据库。
- HTTP 适配器与 runtime 负责认证装配。禁止业务服务依赖 HTTP claims、global 或工具包。
- 身份必须经签名/会话验证和实时启用账号查询；租户选择不等于成员授权。
- tenant/owner 条件在分页前生效。DTO 显式列字段；owner/tenant 由服务赋值。
- update/delete 检查 version；业务写入与审计同事务。平台角色不绕过 tenant/owner 上限。
- schema 使用追加式、checksummed 离线迁移；生产启动不建表、不 seed。
- 导航与模块在代码声明；数据库管理账号、可读 ID 租户、成员、角色（权限→范围）与分配，平台/租户在线治理。
- permission keys/动作依赖在代码声明；AuthorizeAll 一次快照返回交集 Decision，前读和写复用。
- 创建/编辑/分配涉及的完整角色不得超出自身逐键范围，不能修改自己的分配；内置角色不可编辑，持有角色的矩阵/启停/删除受限（含暂停分配）。
- 全局身份锁、版本与事务审计保护每租户最后启用所有者和最后可登录平台管理员；平台不隐式进入租户，显式指派需原因/来源。只有空库首位管理员离线 init，无 Manager/profile/generation。
- 多 OIDC provider 在线配置、加密只写 secret、issuer 不可变、仅停用；有 introspection 逐请求，无则验证 ID token + 短会话 + refresh。精确 issuer/sub JIT 只建裸账号，不按 email/username 关联，不信外部角色/直连 token，无效外部 Cookie 不回退本地凭据。
- 保持生成模板精确重放与独立固定验收；不得跳过适用安全测试换绿。
- 响应遵循 `aiDoc/frontend-backend/starter-contract.md`；业务列表为 data 数组，使用 limit/offset。
- 不直接读取 node_modules 实现；查官方文档、锁文件或项目调用。
- 项目规则保持简短稳定；业务需求与决策按主题写入 aiDoc/memory 并更新索引。
- 默认按 `AGENTS.md` 的 Default execution workflow 分阶段执行：开发跑受影响检查，候选冻结后跑交付验证；不要求用户反复声明。
- 最终本地验收按根 `AGENTS.md` 矩阵及 `docs/starter/operations.md`：纯文档检查 diff/链接/一致性；有限 CI 事件/命令接线与说明政策变更，且不改变验证执行与安全行为时，运行受影响 Node 回归和可用的现有语法/接线检查。
- 业务/auth/schema/运行时/构建身份/资源隔离清理/case或receipt安全断言/runner执行行为变化仍须完整 `bash scripts/verify.sh` 及适用 PostgreSQL/Keycloak/生成/delivery/evolution 等专项；工具脚本不一概豁免。混合取更严要求，不确定默认完整本地验收。
- 在现有任务/PR 记录选择理由、实际命令/结果与未覆盖项；所有 PR 仍须精确最终 HEAD 的全部适用完整 CI/starter-gate 与 merge 前独立源码 review，完整 verify 入口和 CI 执行不变。
- 许可证、署名与品牌维护见 `aiDoc/relations/licensing-and-branding.md`；不设原样保留或必须展示的默认保护。

旧动态管理产品、Casbin/active-role 切换和在线生成链已退役。当前 access 模块提供本地动态角色；密码/OIDC 同一本地 Principal 同权，不信任外部角色。只支持当前新安装和后续追加迁移；历史 SQL/contract 仅保留字节证明，不能伪造 ledger 或自动 drop 数据。
