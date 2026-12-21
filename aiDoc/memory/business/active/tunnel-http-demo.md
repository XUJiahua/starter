# HTTP 内网应用人工 Demo

用户于 2026-12-20 确认并要求记录和实施：公网证书集中由 Cloudflare 管理；
Agent 主动 WSS、公网浏览器 HTTPS；同机 cloudflared → 中控/Keycloak 使用受控
HTTP/WS；Keycloak 使用固定公网 HTTPS issuer；内网业务目标 HTTP；各端 PG
通过私有 Unix socket + SCRAM，不为人工 Demo 管理七组短期私有 CA。

持续人工部署与严格 TLS 安全测试分开。既有 fixture/lifecycle/retire-stop 不降级，
旧预览/数据/证书不原地改写；现有 TCP DSN 的 verify-full 仍保持。没有实际切换与
公网三 RP 回执时，不把新部署包生成或本地 consumer 通过写成公网已上线。

任务/AC/权限/Schema0/验证：[013 任务](../../../../plans/013-HTTP-DEMO-ARCHITECTURE.md)。
维护说明与版本化图：[HTTP Demo](../../../../docs/starter/tunnel-http-demo.md)。

## 当前范围收敛（2026-12-21）

主线是已有内网HTTP应用的接入、安装上线、统一登录、权限、诊断维护与持续可用预览。
浏览器直接访问公开Keycloak；“只有Agent能访问IdP、浏览器也不可达”的P6单列后续，
不再阻断当前主线。IdP算法/复杂MFA策略和旧预览私有CA续期不作项目待办。

PR80已交付标准共享原生OIDC代码并通过完整门禁；持续普通Demo的shared/native部署
接线与当前版本真实体验尚需完成。普通制品已含`tunnel-issues`；优先扩已有生成器与
批准配置，不引入另一套管理器、测试producer或目标Starter/DB运行依赖。
当前执行顺序与完成标准：[012当前计划](../../../../plans/012-tunnel-product-delivery.md)。
旧架构/旧范围/失败与未验证事实作为历史保留，不改记通过。
