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
