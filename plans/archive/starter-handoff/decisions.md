# 后续产品与协作决策

2026-12-13 通过 GitHub PR 元数据核对合并状态；没有重跑原验收或复核全部外部证据。
本表是实施历史，当前能力以维护手册和源码为准。

| 主题 | 保留的决策 | 已合并成果 |
| --- | --- | --- |
| 006/007 默认体验与视觉 | 枚举展示元数据、主字段、完整 ID 辅助展示、大字表单、详情导航归属及离线安装 plan/doctor 应进入公共路径，避免每个业务重复修补；视觉统一直接在 Vue/Element Plus 完成 | [PR23](https://github.com/XUJiahua/starter/pull/23)，2026-12-07，867f41b2 |
| 008 产品化 | 完整业务任务、中英文与配置化应用品牌一起验收；可操作增量尽早展示 | [PR25](https://github.com/XUJiahua/starter/pull/25)，2026-12-08，e2557821 |
| 009 可选隧道 | 可选模块与底座独立；中控访问和目标业务授权分开，默认关闭且不把已有应用接入等同于再部署一套 Starter | [PR26](https://github.com/XUJiahua/starter/pull/26)，2026-12-12，d023dc1b |
| 010 CI 吞吐 | 同时记录关键路径、runner 总执行和排队时间；提速不等于总资源消耗下降。文档快速通道保持失败关闭，未执行不能记为通过 | [PR28](https://github.com/XUJiahua/starter/pull/28)，2026-12-08，d5f51093 |
| 011 壳层精简 | 租户入顶栏、账号入菜单、版本入关于、保留详情返回与草稿保护；菜单回焦和快速键盘交接须检查实际任务时序 | [PR33](https://github.com/XUJiahua/starter/pull/33)，2026-12-08，de0bc4b4 |

上表日期均为 UTC 合并日期。旧账本的 Draft、blocked、未合并和中间故障状态只描述对应时点。
尤其 009 的旧诊断不是当前待修清单，不能仅据其中间红例判定已合并产品仍有相同缺陷。

早期 006–011 的身份配置沿用当时的 Manager/profile/generation 方案，
后续 [PR41](https://github.com/XUJiahua/starter/pull/41) 已替换身份体系。
本归档不恢复旧授权模型或旧 OIDC 接线，当前阅读[架构](../../../docs/starter/architecture.md)与
[身份设计](../../../docs/starter/identity-design.md)。

React/Next.js 迁移调查是历史成本粗估，没有迁移 spike，也没有实施授权；不将估算当承诺或路线。
早期隧道调查已被实现和[现行手册](../../../docs/starter/tunnel.md)覆盖，不恢复其过时工具链与授权假设。

后续最有价值的验证仍是不同形状的真实业务：超出 CRUD 的跨实体或状态规则、实际使用者和明确部署目标，
记录手工接线、生成后修改、首次失败、修复轮数和维护成本。
这只是建议，不启动新实验、平台、框架迁移或部署。
长期协作要求见[可见进展与适度验证](../../../aiDoc/memory/long-term/visible-progress-and-validation.md)。
