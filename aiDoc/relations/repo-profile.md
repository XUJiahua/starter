# 仓库概况

Go 模块为 `github.com/XUJiahua/starter/server`。Go 版本见 [go.mod](../../server/go.mod)，
前端脚本和 pnpm 版本见 [package.json](../../web/package.json)。当前要求 Go 1.27.2+、Node 24、pnpm 10.34.8 和 Python 3。

| 用途 | 入口 | 数据和运行环境 |
| --- | --- | --- |
| 本地开发 | [dev-linux.sh](../../scripts/dev-linux.sh) 或 [双终端启动](../../README.md#本地启动) | starterdev 与 Vite，临时 SQLite |
| 独立预览 | [preview.mjs](../../scripts/preview.mjs) | 嵌入 Vue 的 starterd，独立 PostgreSQL 数据集 |
| 发布 | [构建脚本](../../scripts/build-starter-release.sh) | 原生 Linux AMD64 或 ARM64，分别构建和验证 |
| 离线运维 | [starterctl](../../server/cmd/starterctl) | 安装、迁移、检查、初始化及受审导入，使用独立凭据 |
| 内网站点 | [starteredge](../../server/cmd/starteredge) | 向中控发起出站连接，按本机策略访问目标 |

[服务端](../../server/README.md)和[前端](../../web/README.md)分别列出源码入口。
发布前核对[生产交付](../../docs/starter/production-delivery.md)中的最小授权、制品身份和恢复流程。
