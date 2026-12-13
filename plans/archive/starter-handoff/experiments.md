# 004/005 实验经验

这是 2026-12-07 实验记录的整理，来源文件与内容摘要哈希见[来源清单](sources.json)。
本次没有重跑历史测试；以下 PASS、审查及 CI 均归原固定源码，不代表当前 main。

## 004：模块复用成立，默认成品与适配后的结果要分开

底座冻结于 `b1fe4e6f28c833450c38dcab9b7f9512b0cf4eaa`。
原样生成 A0 `a0372f5a7f51ce0a89ed66f51e5cc416a88d421c` 为 9/10，
英文枚举 low/medium/high 是明确失败；账号裸标识、UUID 密度、大字表单还有体验观察。
最终巡检应用增加领域状态、完成命令、服务器时间与终态规则。
共享核心修改和公共框架复制均为零，但业务接线、权限、迁移与中文展示适配仍有成本。

H1 `3bfd4f269f8b8a80ef7f99704ab3faaff3268324` 为 37/38，详情页侧栏没有当前项。
H2 `6d543f39ae150696bfefcd64f6b82806bb12fabb` 改用合法的可见静态详情入口后为 38/38，
包含 18 UX、14 AUTH、6 DEL；修复使用 1/2 轮，Standards/Spec 均批准。
隐藏详情的自动导航归属后来成为公共能力改进方向，不能据此改写 H2 已满足原规格的结论。

原记录包含独立固定 28+14、完整 verify、真实 PG/Keycloak/生产 TLS、原生 200% 与 Orca 路径。
不同验证分母保持独立；复用 H1 的缺陷对照明确归 H1，不称 H2 重新执行。
候选没有 GitHub CI，也没有合并或部署。一个实现者、一个合成业务不能证明任意领域开箱交付，
没有完整成本对照，不能推导效率提升百分比。

### 恢复教训

PGDATA 使用 tmpfs，停止容器后数据目录释放；“容器还在”不等于数据库仍在。
评价侧留有逻辑/物理备份与 pg_verifybackup 结果；实现侧 A0/H1/H2 dump 的哈希及
pg_restore --list 通过，但没有实际独立数据库恢复。升级库终态和部分备份后的变化未捕获。
后续冷存验证只证明文件层重建一致，不能补称数据库恢复已通过。

结束资源前，应把不可丢数据恢复到独立目标并核对，再审阅清理；备份目录清单不是恢复演练。
本次归档没有接管或操作这些原资源，也未复验它们现在的状态。

## 005：预览就绪、版本一致和测试通过分别证明

固定源码 `84824aaea7112545a0c83f08419f3c107b780821`，
[PR22](https://github.com/XUJiahua/starter/pull/22) 已合并为
`8855674f77adacb8b04f71dedb8a0e013ca4f112`。
原 push [47711136249](https://github.com/XUJiahua/starter/actions/runs/47711136249)
与 PR [47711143487](https://github.com/XUJiahua/starter/actions/runs/47711143487)
分别记录 17/17；不将其套用到 merge commit 或当前 main。

- Preview instance 关联开发工作区并拥有独立 Dataset；refresh 保留数据，reset 显式新建。
- Source snapshot 是完整选定源码；Build 是由它构建的制品。分支名或 HTTP200 不能证明运行版本。
- Dataset 包含账号、授权、业务数据与外部身份关联。Test run 对明确 Source/Build/Dataset 留独立结果。
- readiness、正常任务、故障注入、mock、严格 TLS 与人工评审分别记录；生产制品和开发 fixture 不混用。
- 失败诊断留在 owned 私有目录，CI 加密导出；cleanup 后仍须能取回诊断，凭据与原始 trace 不公开。

Standards/Spec 最终批准，修复使用 2/2 轮。早期 readiness 过早回收、仅 API 授权、
故障注入误标 live 和失败诊断落在清理路径外的问题已在当轮闭环，不再列作待开发能力。
正常 69 case 与严格 TLS/下游/故意失败控制分列；外层留存控制通过不能把内层故意失败改成业务通过。

### 不能被后来绿灯覆盖的边界

早期部分 raw/trace 因 cleanup 或上传失败丢失；新源码的新执行不能追认找回旧证据。
公网/DNS 未配置、宿主未物理重启、005 真人键盘/读屏验收未完成，不能借用 004 Orca 或本地 TLS 负例替代。
原本地完整 verify 曾因空间预算中止，最终 CI 通过不改写该失败。
历史部署方式和命令不作为当前操作指南，使用[预览](../../../docs/starter/preview.md)与
[测试](../../../docs/starter/testing.md)手册。
