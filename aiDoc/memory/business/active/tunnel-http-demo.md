# HTTP 内网应用人工 Demo

用户于 2026-12-20 确认并要求记录和实施：公网证书集中由 Cloudflare 管理；
Agent 主动 WSS、公网浏览器 HTTPS；同机 cloudflared → 中控/Keycloak 使用受控
HTTP/WS；Keycloak 使用固定公网 HTTPS issuer；内网业务目标 HTTP；各端 PG
通过私有 Unix socket + SCRAM，不为人工 Demo 自建证书。

持续人工部署与测试 fixture 分开。既有 fixture/lifecycle/retire-stop 不降级，
旧预览/数据/证书不原地改写；Starter 不管理 CA/证书文件，TCP DSN 的 sslmode 由部署选择。没有实际切换与
公网三 RP 回执时，不把新部署包生成或本地 consumer 通过写成公网已上线。

任务/AC/权限/Schema0/验证：[013 任务](../../../../plans/013-HTTP-DEMO-ARCHITECTURE.md)。
维护说明与版本化图：[HTTP Demo](../../../../docs/starter/tunnel-http-demo.md)。

## 当前范围收敛（2026-12-21）

主线是已有内网HTTP应用的接入、安装上线、统一登录、权限、诊断维护与持续可用预览。
浏览器直接访问公开Keycloak；“只有Agent能访问IdP、浏览器也不可达”的P6单列后续，
不再阻断当前主线。IdP算法/复杂MFA策略和旧预览证书续期不作项目待办。

PR80的标准共享原生OIDC代码已由PR81补齐普通Demo正式接线、实际体验与维护收口；
沿原生成器、普通发布制品和批准配置交付七服务，不依赖另一套管理器、测试producer
或目标Starter/DB。当前主线A–E已完成，旧架构/范围/失败与未验证事实保留，不改记通过。

## 已交付状态（2026-12-22）

[PR81](https://github.com/XUJiahua/starter/pull/81)已合入main64964e9a，与验收源f65cf327同tree；
[PR CI](https://github.com/XUJiahua/starter/actions/runs/50861371980)及
[main CI](https://github.com/XUJiahua/starter/actions/runs/50875436069)均成功、starter-gate通过。
本地17阶段/60例、同源发布27例、native初装/升级2例与独立源码/体验审阅完成。
实际公网接入、裸JIT后本地授权、A/B原生SSO与读写隔离、附件/WS/SSE、取消、诊断恢复
和维护后再使用通过；读超时恢复与原始失败分别保留，不承诺全程无中断或完整逻辑恢复。

预览保持已验收f65普通发布build ef896d93，不把merge SHA重标为运行制品；私有owner、
账号、停止/恢复与本轮闲置资源清理见[运维交接](../../../../docs/starter/operations.md#当前主线与共享原生sso交付收口2026-12-22)。
固定版本、实际证据与后续边界见[012收口](../../../../plans/012-tunnel-product-delivery.md#当前交付收口2026-12-22)
及[最终验收](../../../../plans/012-ACCEPTANCE.md#当前主线最终验收状态2026-12-22)。
P6受限变体与AC73–AC78仍为后续扩展，不列当前主线功能待办；本记忆保留为现行架构参考。
