# 交接分支历史归档

2026-12-13。归档来源 `docs/starter-handoff-closeout`，已提交末端
`8bbac60aeded7df918e18f10eb460403599d4978`，另含该工作区未提交的协调资料。
整理基线为 main `12549e95c75d84a3ce117a2c1dd0d67e9f7b8c10`。
用户授权保全原件、筛选独有结论、关闭旧 [PR17](https://github.com/XUJiahua/starter/pull/17)，退休该协调分支。

这里保存历史实验与决策，不是当前产品规范或待实施清单。
当前行为以 [Starter 总览](../../../docs/starter/README.md) 为入口；旧身份模型、旧工具链、
早期未合并状态和资源地址不向当前代码恢复。

| 内容 | 阅读入口 |
| --- | --- |
| 004/005 实验结论与证据边界 | [实验经验](experiments.md) |
| 006–011 的产品与协作决策 | [决策摘要](decisions.md) |
| 原件路径、长度与 SHA256 | [来源清单](sources.json) |
| 后续协作偏好 | [长期记忆](../../../aiDoc/memory/long-term/visible-progress-and-validation.md) |

## 保留与恢复

原工作区、旧分支及任务外部资源保持原状。私有持久备份包含完整来源分支历史的
`history.bundle`、36 份文档快照 `documents.tar.gz`、非忽略未提交状态、
tracked/staged/unstaged binary patches 与逐文件 `manifest.json`。
Git bundle 校验与 tar 内每个文件的 SHA256/size 校验均通过。
忽略文件、数据库、预览、密钥和外部证据没有复制或清理；这不是数据库备份。

恢复资料由原 operator 私有保管。需要还原时，先把 bundle 克隆到新的恢复目录，
再将文档快照解包到独立目录，按 manifest 核对后选择性恢复；禁止覆盖当前 main。
原件中未提交的后续账本包含过时中间状态，不能整批当作产品说明发布。
本归档只校验文档备份，不重新证明原外部证据可用、数据库可恢复或历史测试可重跑。

重复的 006–011 实施账本、视觉原型日志、框架迁移估算和早期隧道可行性调查保留在私有备份，
当前 main 已有对应实施记录与维护文档。004/005 原始设计与报告同样完整备份；
此处只迁入可独立阅读的结论，避免带入宿主私有链接和旧执行命令。
