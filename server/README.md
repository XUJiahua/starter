# Starter 服务端

从[根目录启动说明](../README.md#本地启动)创建临时库、初始化首位管理员并启动前后端。
以下路径相对 `server/`。Go 版本和模块名见 [go.mod](go.mod)。

| 程序 | 职责 |
| --- | --- |
| [starterdev](cmd/starterdev/main.go) | 本地 SQLite API。只接受回环监听地址，隧道仅支持管理体验。 |
| [starterd](cmd/starterd) | 嵌入 Vue 的生产服务，提供 UI 和 `/api`。参见[配置解析](cmd/starterd/config.go)。 |
| [starterctl](cmd/starterctl) | 离线安装、检查、迁移、空库首位管理员初始化和显式数据导入。 |
| [startergen](cmd/startergen) 与 [starterverify](cmd/starterverify) | [生成模块与独立验收](../docs/starter/generator.md)。 |
| [starteredge](cmd/starteredge) | 可选[边缘隧道](../docs/starter/tunnel.md)的内网 Agent。 |

新增业务先对照[项目服务](internal/starter/projects)、[权限目录](internal/starter/access/catalog.go)
和[运行时装配](internal/starter/runtime/starter.go)。身份与业务权限见[架构](../docs/starter/architecture.md)。

在本目录可用 `go test -count=1 ./internal/starter/projects` 检查项目包。
PostgreSQL 专项需独立测试集群和 `STARTER_TEST_POSTGRES_DSN`，见[验收命令](../docs/starter/operations.md#累计验证)。
