# 部署入口

正式发布在原生 Linux AMD64 或 ARM64 上完成。每个架构单独构建，Go、Node 和本机 Docker
须匹配目标。先按[生产交付](../docs/starter/production-delivery.md#原生发布包)核对工具、源码和目标架构。

## 构建并校验

在干净的独立工作树根目录运行。为每次构建选择一个新的输出目录，保留旧制品。

```bash
set -eu
release="$(mktemp -d "${TMPDIR:-/tmp}/starter-release.XXXXXXXX")"
make build STARTER_RELEASE_DIR="$release"
node scripts/verify-artifact.mjs --source "$(git rev-parse HEAD)" "$release/manifest.json"
target=$(node -p "require(process.argv[1]).target" "$release/manifest.json")
test "$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}')" = "$target"
docker build --platform "$target" -t "starter:review-${target#*/}" "$release"
docker build --platform "$target" -f "$release/Dockerfile.edge" -t "starteredge:review-${target#*/}" "$release"
```

[Makefile](../Makefile) 的 `make image` 已依赖 `build`。若只需一次构建中控镜像，可单独使用
`make image IMAGE_NAME=starter TAGS_OPT=review`，默认输出目录 `starter-release/` 必须为空或不存在。
已有发布包直接使用上面的校验和 `docker build` 步骤。重复构建到非空目录会失败。

## 运行边界

- [中控镜像](starter/Dockerfile)以非特权用户运行 `starterd`，同源提供嵌入的 Vue 和 `/api`。
  镜像带同批 Agent 及描述文件，供下载校验。离线工具 `starterctl` 从发布目录运行。
- 用独立 owner 安装或迁移 PostgreSQL，按[最小授权](starter/runtime-grants.sql)配置运行账号。
  密钥、监听地址、HTTPS 入口、健康与恢复步骤见[生产手册](../docs/starter/production-delivery.md)。
- [边缘隧道](../docs/starter/tunnel.md)默认关闭。启用访问后在内网站点单独运行
  `starteredge`，已有目标服务无需安装 Starter。持续人工示例见 [HTTP Demo](../docs/starter/tunnel-http-demo.md)。

本地开发使用[临时 SQLite 与 Vite](../README.md#本地启动)。原 CentOS 7、MySQL、Redis、
独立 Nginx 及旧 Compose/Kubernetes 部署模板已退役。
