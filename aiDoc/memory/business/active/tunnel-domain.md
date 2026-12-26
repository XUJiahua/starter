# 隧道泛域名接入一期

需求来自 [goodloris/starter#7](https://github.com/goodloris/starter/issues/7) 及评审后的实施请求，体验负责人 john.xu。

平台在模块页保存后缀、自检和启停。自检未通过或构建不含正式 Agent 时只能显式选择管理模式。自检结果与模式分开保存，重启不会自动开放访问。租户从接入向导或站点创建应用，系统分配带随机标识的不可变地址，删除后可读部分冷却七天。只允许受信任应用共用后缀，控制台与应用分离可注册域。现有受审入口保留独立的目录审批。升级时暂停旧入口，按原生效范围重新审批。自定义域名、存量应用整体换址、简化 Agent 注册后续处理。

## 补充范围与验收

同一源代码在 Linux ARM64 和 Linux AMD64 分别原生构建、验证和发布。Apple Silicon 本地使用独占 Linux ARM64 环境。每个发布包提供同架构 Agent，跨架构原地升级、模拟器验收、在共享主机安装服务均不在本期范围。用户在当前架构启动环境、校验发布包，再按页面给出的平台安装 Agent 并打开应用。遇到架构不符时重新选择匹配的发布包。

| 操作者 | 权限边界 |
| --- | --- |
| 平台管理员 | 沿用模块管理权限，不能代替租户授权 |
| 租户成员 | 沿用站点、设备、应用和连接的实时权限范围 |
| 发布与测试人员 | 仅使用独占环境与固定来源，特权服务验证限独占原生 CI 主机 |

本次补充不改数据库、授权键和租约预算。原一期验收继续适用。

1. 原生构建、开发启动与重放能识别两种 Linux 架构，拒绝不支持的平台和混用。
2. 校验清单、各可执行文件、Agent 描述、下载和升级的架构与身份。
3. 逐架构固定 PostgreSQL、Keycloak、Playwright 镜像及签名 NSS 依赖，拒绝跨架构替换。
4. 两种原生环境通过隧道、OIDC、真实进程重启、长连接撤权和服务安装升级回退，保留现有身份断言。单独核查长连接在撤权前的可用性。
5. 两种架构纳入完整 CI 和 starter-gate，保留独立源码及体验复核。
6. 文档覆盖环境启动、产物选择、排障和原生验证。
7. 本地容器登录时不应出现租户成员字段解析错误。角色名称继续仅供本人查看，平台账号列表只见角色数量，沿用现有查询和授权逻辑。通过 identityadmin 回归及一次性 Keycloak 验证。
8. 恢复构建、重放、切换、重置与迁移审批都要绑定完整发布清单和来源。同架构互换合法包或仅替换 starterctl 后，即使 starterd 未变也要拒绝旧审批。用 `node --test scripts/preview.test.mjs` 和 `node scripts/preview-migrations.mjs --artifact …` 验证。

交付回归补充

首次双架构运行 [51912746883](https://github.com/XUJiahua/starter/actions/runs/51912746883) 在 `c287f199` 完成了两种原生发布。evolution 的三个传输测试仍写入文本代替可执行程序，缺失平台信息。ARM64 上单独执行 `python3 -m unittest discover -s scripts/tests -p test_ci_fresh_package.py -v` 复现了相同三例。停止旧候选，保留原始失败。传输夹具改用同一套离线 Go 样本，增加异架构替换且重算摘要的拒绝测试，再跑完整 Python 回归和新提交的全量验收。

[51913254043](https://github.com/XUJiahua/starter/actions/runs/51913254043) 的两种原生发布、Agent 服务与 Keycloak 已完成。浏览器准备和交付分配在业务操作前失败，Compose 的环境文件检查也失败，旧候选已停止。诊断固定源、镜像和平台，分别比较 Compose 与 Docker API 版本，依据失败字段确定修复。Compose 2.38.2 需要真实存在的环境文件。Docker 28.0.4 的 API 1.48 将公共配置未声明的 User 和 WorkingDir 显示为空串，新版省略。仅等价处理这一种表示，保持其他字段、非空值、层、架构及所有摘要检查。用 `node --test scripts/tunnel-images.test.mjs scripts/tunnel-http-demo-shared.test.mjs scripts/browser-apt.test.mjs`、两代客户端的实际镜像及 PostgreSQL 最小授权复核，重新运行双架构完整门禁。

执行 `bash scripts/verify.sh`、PostgreSQL 专项、`node scripts/preview.mjs build` 和 `replay`、`node scripts/verify-artifact.mjs`，以及原生 CI 中的 tunnel、tunnel-oidc、共享入口、agent-native、交付恢复和下游验证。
