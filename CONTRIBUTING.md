# Contributing

从 origin/main 创建独立 Git worktree，在分支上提交 Starter 改动；不直接推送 main。
提交前记录范围、排除项、验收标准、权限矩阵、schema 影响和验证命令。

保留 Go/Gin/GORM 与 Vue 3/Element Plus。业务模块参考
server/internal/starter/projects 与 web/src/view/starter；只使用离线生成与迁移。
完整工程和安全规则见 [AGENTS.md](AGENTS.md)。

按根 [AGENTS.md](AGENTS.md) 和 [operations.md](docs/starter/operations.md) 矩阵选择最终本地验收；精确最终 HEAD 的全部适用完整 CI/starter-gate 和独立源码 review 要求不变。需要完整本地验收时，运行 `bash scripts/verify.sh`，并完成改动涉及的临时 PostgreSQL、OIDC Keycloak、
固定生成验收、真实下游、嵌入交付和升级验证。PR 写明 commit SHA、实际命令/结果、
CI 链接、未覆盖验收项和风险。starter-gate 通过后仍须独立 diff review；本地验证不代替 CI。

遵守 [Apache License 2.0](LICENSE)。
