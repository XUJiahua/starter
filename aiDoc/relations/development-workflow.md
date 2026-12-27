# 开发与交付

1. 在基于最新 `origin/main` 的独立 worktree 运行 `bash scripts/verify.sh --plan`。
   在任务或 PR 记录范围、排除项、编号验收标准、权限矩阵、数据库影响和验证命令。
2. 使用[本地启动](../../README.md#本地启动)和专属临时库。用户可见改动先走通主要任务，
   记录体验负责人、状态及下一步。生成业务模块按[离线流程](../../docs/starter/generator.md)操作。
3. 开发时运行 `bash scripts/verify.sh --quick` 和最小复现。需要完整环境时先做
   [依赖预检](../../docs/starter/operations.md#原生预检与依赖预热)。
4. 提交后刷新基线，在干净的固定提交上按[影响矩阵](../../docs/starter/operations.md#验证时机)
   选择本地验收。`bash scripts/verify.sh --local` 检查整个分支。完整验收使用
   `bash scripts/verify.sh` 和适用专项。
5. 记录提交、命令、结果、耗时和未覆盖项。合并前检查同一提交的完整适用 CI、
   `starter-gate` 和独立评审。涉及体验时分别记录技术验收与实际使用结果。

[测试说明](../../docs/starter/testing.md)列出隔离、故障诊断与证据要求。
[CI 分流](../../docs/starter/ci-throughput.md)独立于本地选择。
