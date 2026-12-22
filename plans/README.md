# Starter 设计与实施记录

接手以 [Starter 总览](../docs/starter/README.md)及当前维护手册为准。
原交接分支的 [实验与决策归档](archive/starter-handoff/README.md)保留 004/005 结论、006–011 合并事实与证据边界。

## 当前产品实施计划

| 文档 | 状态 |
| --- | --- |
| [012 内网应用接入、交付与运维：当前计划](012-tunnel-product-delivery.md) | 当前主线A–E已交付：PR81合入main64964e9a，PR/main完整CI成功；正式共享native部署、实际用户/维护旅程、独立审阅与清理完成。P6受限变体及AC73–AC78仍单列后续 |
| [012 全局验收矩阵](012-ACCEPTANCE.md) / [源码与证据归属](012-SOURCES.md) | 页首分列固定源技术/体验/资源证据及保留边界；当前标准公网主线完成，不把历史blocked、零执行或未支持变体改记通过 |

以下早期设计的历史基线 `b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa`；2026-12-06。
统一业务应用已由 [PR #19](https://github.com/XUJiahua/gin-vue-admin-v2/pull/19)交付，
独立运行时/受限本地RBAC已由 [PR #20](https://github.com/XUJiahua/gin-vue-admin-v2/pull/20)交付；
[该main CI](https://github.com/XUJiahua/gin-vue-admin-v2/actions/runs/47656515587)为14/14成功。
[早期交接](../docs/starter/handoff.md)保留为历史快照；接手使用 docs/starter 当前维护文档；以下方案与review保留设计过程，不代表尚未实现。

| 文档 | 状态 |
| --- | --- |
| [前端应用方案 v2](001-starter-frontend-application.md) | 历史设计；统一应用已交付，当前实现以frontend-application.md为准 |
| [v1 快照](001-starter-frontend-application.v1.md) | 保留独立审查行号，不作为实施版本 |
| [独立审查记录](REVIEW.md) | v1 request changes → v2 Ready；含剩余风险 |
| [独立运行时/RBAC方案](003-starter-roles-and-oidc.md) | 已交付设计；当前行为以architecture.md、roles.md为准 |
| [独立化执行与证据](CLEANUP-EXECUTION.md) | 五里程碑及验收记录；PR #20已合并 |

早期计划的纵切/页面模板/独立下游路径保留在设计文档；后续不再按旧拆分重复实施。
当前建议先做真实业务试点，复用现有对话/Coding Agent与Git/PR/CI，不预先建设完整对话平台。
