# 部署入口

默认业务进程为 `starterd`：Vue 生产 dist 嵌入 Go 二进制，由同一个 HTTP 服务提供 UI 与 API。
可选边缘隧道另提供独立 `starteredge` Agent；目标内网应用无需安装 Starter 或数据库。模块默认关闭，启用与部署见 [隧道手册](../docs/starter/tunnel.md)。
镜像定义位于 `deploy/starter/Dockerfile`，以 `starter-release/` 为构建上下文。

```bash
# Node24、Corepack/pnpm10.34.8、Go1.27.2+，从仓库根目录执行。
make build
make image IMAGE_NAME=starter TAGS_OPT=review
```

build 先执行 frozen 安装，再编译前端并嵌入 starterd，输出 starterctl、LICENSE、manifest 和 SHA。
镜像不携带 Node、包管理器、Nginx、数据库或生成器运行服务；数据库迁移仍为显式离线步骤。
启动、最小PG权限、secret引用、健康/指标、备份恢复见 `docs/starter/production-delivery.md`。
这些命令仅构建本地制品，不代表已部署或获准迁移真实数据。

开发时分别运行 Go API 与 `pnpm run serve`，Vite 代理 `/api`，不依赖 Nginx。
生产 HTTPS 使用实际平台入口（如网关或负载均衡器），并明确 TLS、可信代理、域名、PG与secret引用；
项目不内置反向代理，也不假定某个真实主机或Kubernetes集群。

按用户明确要求，已移除 CentOS7/MySQL/Redis/Nginx 二合一部署、独立前端Nginx镜像、
legacy server镜像及依赖它们的旧Compose/Kubernetes模板，不再维护这些兼容入口。
既有部署不能直接套用旧模板；真实环境切换须单独备份、规划数据/配置并验收。
