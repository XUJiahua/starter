# Contributing

从 origin/main 创建独立 Git worktree，在分支上提交 Starter 改动；不直接推送 main。
提交前记录范围、排除项、验收标准、权限矩阵、schema 影响和验证命令。

保留 Go/Gin/GORM 与 Vue 3/Element Plus。业务模块参考
server/internal/starter/projects 与 web/src/view/starter；只使用离线生成与迁移。
完整工程和安全规则见 [AGENTS.md](AGENTS.md)。

先运行 `bash scripts/verify.sh --plan` 查看影响和诊断建议。在本机原生 Linux 架构上按需
[预检和预热](docs/starter/operations.md#原生预检与依赖预热)，运行 `--quick` 与最小复现。
仅已有 PR 且需要远端诊断时使用 [ci-lanes](docs/starter/testing.md#诊断用部分-cici-lanes)。

集中修复后冻结干净提交，按 [验收矩阵](docs/starter/operations.md#验证时机) 核对
`bash scripts/verify.sh --local` 的范围。高风险或不确定时执行完整 `bash scripts/verify.sh`
和适用专项。在现有任务或 PR 说明 SHA、选择理由、命令、耗时、未覆盖项和风险。
合并前须有精确最终 HEAD 的完整 CI 链接、绿色 `starter-gate`、独立源码审查和适用体验验收。
本地快速检查和部分 CI 只供诊断。

遵守 [Apache License 2.0](LICENSE)。
