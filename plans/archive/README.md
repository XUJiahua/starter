# 历史设计、决策与验收归档

当前行为以 [维护手册](../../docs/starter/README.md) 为准；在 [当前计划](../README.md) 查尚未实施事项。
本页将已完成/已被替代的文档从日常维护中移出，保留 Git 中固定原件，
不改写历史 SHA、验收分母、结果、失败或未覆盖项，也不重新证明外部资源存在。
每个链接指向可达的 main 历史提交 `cc637de512fc80fb786143975c4edffc061c4afd`，可按原路径、行号和字节恢复。
不需要复制整份历史文件或建立第二个状态系统。例如：
`git show cc637de512fc80fb786143975c4edffc061c4afd:plans/001-starter-frontend-application.v1.md`。

- [交接分支原有归档](starter-handoff/README.md)（含独有实验、来源与私有备份边界）。
- [009 执行账本](../009-LEDGER.md) 与 [有界传输证据](../009-BOUNDED-TRANSPORT.md) 因
  `contracts/advanced/remotedialer-starter-patches.json` 及受精确来源校验保护的
  `server/third_party/remotedialer/PATCHES-starter.md` 引用而保留原路径、原字节，仅作为历史证据。
- [原始验收证据](../evidence/)、`010-BASELINE.json`、`010-COVERAGE.json`、
  `010-evidence/`、`PREVIEW-CASE-MAP.json` 保持原位、原字节；
  不把本次清理解释为重新执行任何历史测试。
- 012/P6 和 013 等后续计划及当前产品证据保留在 [plans](../README.md)。
- 原需求记录中的待办仅代表其记录时点；尚未立项的建议不恢复为任务，
  需核对当前实现后在 Issue/PR 单独决定。

## 001–003：前端统一、独立化与授权替换

- [plans/001-starter-frontend-application.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/001-starter-frontend-application.md)
- [plans/001-starter-frontend-application.v1.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/001-starter-frontend-application.v1.md)
- [plans/002-parent-verification.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/002-parent-verification.md)
- [plans/002-starter-cleanup-inventory.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/002-starter-cleanup-inventory.md)
- [plans/002-starter-cleanup-scope.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/002-starter-cleanup-scope.md)
- [plans/003-REVIEW.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/003-REVIEW.md)
- [plans/003-starter-roles-and-oidc.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/003-starter-roles-and-oidc.md)
- [plans/CLEANUP-EXECUTION.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/CLEANUP-EXECUTION.md)
- [plans/CLEANUP-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/CLEANUP-LEDGER.md)
- [plans/CLEANUP-ROLE-IMPACT.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/CLEANUP-ROLE-IMPACT.md)
- [plans/CLEANUP-SECURITY-MAPPING.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/CLEANUP-SECURITY-MAPPING.md)
- [plans/EXECUTION.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/EXECUTION.md)
- [plans/REVIEW.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/REVIEW.md)

## 005–008：预览、默认体验、视觉及产品化

- [plans/005-sustainable-preview-and-e2e.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/005-sustainable-preview-and-e2e.md)
- [plans/006-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/006-DECISIONS.md)
- [plans/006-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/006-LEDGER.md)
- [plans/006-starter-default-experience.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/006-starter-default-experience.md)
- [plans/007-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/007-DECISIONS.md)
- [plans/007-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/007-LEDGER.md)
- [plans/007-starter-visual-system.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/007-starter-visual-system.md)
- [plans/008-B-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-B-DECISIONS.md)
- [plans/008-B-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-B-LEDGER.md)
- [plans/008-B-R1.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-B-R1.md)
- [plans/008-B-TEST-MAPPING.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-B-TEST-MAPPING.md)
- [plans/008-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-DECISIONS.md)
- [plans/008-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-LEDGER.md)
- [plans/008-R1.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-R1.md)
- [plans/008-branding-and-login-update.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-branding-and-login-update.md)
- [plans/008-starter-product-experience.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/008-starter-product-experience.md)
- [plans/PREVIEW-AC.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/PREVIEW-AC.md)
- [plans/PREVIEW-EXECUTION.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/PREVIEW-EXECUTION.md)
- [plans/PREVIEW-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/PREVIEW-LEDGER.md)
- [plans/PREVIEW-R1.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/PREVIEW-R1.md)
- [plans/PREVIEW-R2.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/PREVIEW-R2.md)

## 009–011：隧道、CI、壳层及其他历史验收

- [plans/009-ACCEPTANCE.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-ACCEPTANCE.md)
- [plans/009-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-DECISIONS.md)
- [plans/009-starter-tunnel-module.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-starter-tunnel-module.md)
- [plans/010-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/010-DECISIONS.md)
- [plans/010-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/010-LEDGER.md)
- [plans/010-ci-throughput.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/010-ci-throughput.md)
- [plans/011-DECISIONS.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/011-DECISIONS.md)
- [plans/011-LEDGER.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/011-LEDGER.md)
- [plans/011-R1.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/011-R1.md)
- [plans/011-R2.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/011-R2.md)
- [plans/011-starter-shell-simplification.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/011-starter-shell-simplification.md)
- [plans/LOCAL-VERIFICATION.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/LOCAL-VERIFICATION.md)
- [plans/ui-attribution-policy.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/ui-attribution-policy.md)

## 交接、原型与需求记录

- [docs/starter/handoff.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/docs/starter/handoff.md)
- [docs/starter/identity-prototype-notes.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/docs/starter/identity-prototype-notes.md)
- [aiDoc/memory/business/active/starter-frontend-application.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-frontend-application.md)
- [aiDoc/memory/business/active/starter-handoff-followup.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-handoff-followup.md)
- [aiDoc/memory/business/active/starter-identity-tenancy-redesign.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-identity-tenancy-redesign.md)
- [aiDoc/memory/business/active/starter-identity-tenancy-retro.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-identity-tenancy-retro.md)
- [aiDoc/memory/business/active/starter-only-cleanup.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-only-cleanup.md)
- [aiDoc/memory/business/active/starter-product-experience.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-product-experience.md)
- [aiDoc/memory/business/active/starter-ui-modernization.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/starter-ui-modernization.md)
- [aiDoc/memory/business/active/tunnel-http-demo.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/active/tunnel-http-demo.md)
- [aiDoc/memory/business/done/tunnel-domain.md](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/done/tunnel-domain.md)
