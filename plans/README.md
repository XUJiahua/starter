# Starter 实施计划与验收记录

当前行为从 [Starter 维护手册](../docs/starter/README.md) 接手。任务管理在 GitHub Issue/PR；
只有跨阶段、独立验收或设计需要的计划与证据保存在此处。

## 当前产品与待续边界

| 文档 | 状态 |
| --- | --- |
| [012 内网应用接入、交付与运维](012-tunnel-product-delivery.md) | A–E 主线由 PR #81 合入 main 64964e9a，PR/main 完整 CI、共享 native 部署、实际用户/维护旅程、独立审阅与清理完成；P6 受限变体及 AC73–AC78 单列后续，不宣称全支持 |
| [012 验收矩阵](012-ACCEPTANCE.md) / [源码与证据归属](012-SOURCES.md) | 固定源、技术/体验/资源证据及保留边界；历史 blocked、零执行和未支持变体不得改为通过 |
| [013 人工 Demo 架构与实施证据](013-HTTP-DEMO-ARCHITECTURE.md) | 保留共享入口、独立服务和人工体验的架构历史与交付记录；当前操作见 [Demo 手册](../docs/starter/tunnel-http-demo.md) |
| [014 Agent 注册简化](014-tunnel-agent-registration.md) | 一次性注册码、固定中控地址和站点目标范围的设计与验收条件，进度见 [PR #88](https://github.com/XUJiahua/starter/pull/88) |

012 的其他设计、执行和 P6 验证记录继续保留原路径；以全局验收矩阵和实际 PR/CI 判断状态。
不从历史记录推断当前尚未合并或已部署。

## 已完成阶段

[历史归档](archive/README.md)链接固定 main 原件和现有交接归档。
原始验证证据、合同直接引用的历史 ledger 及机器消费的基线/用例映射不移动、不修改。
