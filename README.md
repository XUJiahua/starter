# Agent-native Enterprise Starter

独立企业应用 Starter，使用 Go/Gin/GORM 与 Vue 3/Element Plus。提供项目、工单、客户、私有附件，以及账号、租户、成员、角色与授权的在线管理。

平台和租户权限独立；角色为权限→范围，只能授出自己拥有的权限/范围，不能修改自己的分配。登录不会隐式授予业务访问。支持 local/oidc/mixed、多身份提供方在线配置、首次 OIDC 登录建裸账号。完整规则见 [身份设计](docs/starter/identity-design.md)。生产是嵌入 Vue 的 starterd，本地是 starterdev + Vite。

可选的[边缘隧道](docs/starter/tunnel.md)让用户从统一入口访问已有内网 HTTP/HTTPS 应用。
内网站点运行独立 `starteredge` Agent，主动出站连接中控；目标应用无需安装 Starter，
核心功能无需 Keycloak。模块默认关闭。部署人员配置泛域名和 TLS 后，平台管理员可在线自检并启用。租户创建应用时自动分配地址。
公网控制台和应用入口使用 HTTPS，Agent 到内网目标可使用 HTTP 或 HTTPS。

[文档总览](docs/starter/README.md) · [服务端](server/README.md) · [前端](web/README.md) · [部署](deploy/README.md) · [English](README-en.md)

## 下载正式版

从 [GitHub Releases](https://github.com/XUJiahua/starter/releases/latest) 下载 Linux AMD64 或 ARM64
的原生包、离线镜像包和 `checksums.txt`。主服务已内嵌前端，原生包还提供 `starterctl` 和
`starteredge`。首次部署前请阅读[校验、安装和升级说明](docs/starter/production-delivery.md#下载与校验)。

## 本地启动

**使用本机 Docker**。在仓库根目录运行 `bash scripts/dev-linux.sh`，按提示输入临时密码。
用 `firstuser` 打开 http://127.0.0.1:28187/，首次登录后修改密码并重新登录。
端口已占用时可用 `STARTER_WEB_PORT=28189 bash scripts/dev-linux.sh`。
Apple Silicon 使用原生 Linux ARM64，Intel Mac 和 Linux x86-64 使用原生 Linux AMD64。
保留当前终端，修改 `web/src` 可热更新。按 Ctrl+C 会删除本次的临时数据库。

只检查启动和首次登录可运行 `bash scripts/dev-linux.sh --check`，成功时应看到 `Native development environment passed`，随后自动清理。
[开发环境说明](docs/starter/preview.md#本机-linux-开发环境)包含其他架构、启动检查和排障。

本地两种启动方式都使用 `starterdev`。可体验隧道记录管理，注册设备、探测目标和打开应用需要[正式访问环境](docs/starter/tunnel.md#由平台管理员启用)。

**直接使用本机工具链**。

要求 Go 1.27.2+（以 `server/go.mod` 为准）、Node 24、pnpm 10.34.8（以 `web/package.json` 为准）、Python 3。仅操作全新临时 SQLite 数据库，从仓库根用 bash 执行：

```bash
cd web
corepack pnpm install --frozen-lockfile
cd ..
export STARTER_DEV_ROOT="$(mktemp -d "${STARTER_DEV_DATA_PARENT:-${TMPDIR:-/tmp}}/starter-dev.XXXXXX")"
export STARTER_DATABASE_DSN="$STARTER_DEV_ROOT/starter.sqlite"
export STARTER_LISTEN="${STARTER_LISTEN:-127.0.0.1:18891}"
export STARTER_WEB_PORT="${STARTER_WEB_PORT:-28187}"
export STARTER_PUBLIC_BASE_URL="http://127.0.0.1:$STARTER_WEB_PORT/api"
(cd server && go build -o "$STARTER_DEV_ROOT/starterctl" ./cmd/starterctl)
"$STARTER_DEV_ROOT/starterctl" install -driver sqlite
read -r -s -p 'Temporary password (12..72 UTF-8 bytes): ' STARTER_INIT_PASSWORD
export STARTER_INIT_PASSWORD
"$STARTER_DEV_ROOT/starterctl" init -driver sqlite -username firstuser -display-name '首位平台管理员' -password-env STARTER_INIT_PASSWORD
unset STARTER_INIT_PASSWORD
(cd server && go run ./cmd/starterdev)
```

保留后端终端，另开终端从同一仓库启动前端。若改过端口，在新终端设置相同的 `STARTER_WEB_PORT`，并把 `STARTER_BACKEND_PORT` 设为前面 `STARTER_LISTEN` 的端口号。

```bash
cd web
VITE_BASE_API=/api VITE_BASE_PATH=http://127.0.0.1 VITE_SERVER_PORT="${STARTER_BACKEND_PORT:-18891}" VITE_CLI_PORT="${STARTER_WEB_PORT:-28187}" corepack pnpm exec vite --host 127.0.0.1 --strictPort
```

## 首次进入租户

1. 打开[本地应用](http://127.0.0.1:28187/)（自定义端口时替换 28187）。用 `firstuser` 和临时密码登录，修改密码后重新登录。
2. 在“平台 → 租户”创建租户。要试用业务页面，可选自己为首位所有者。系统按显示名生成只读 ID，中文转为拼音，重名时追加随机后缀。
3. 在顶栏“当前空间”选择该租户，进入“项目管理”，新建一条记录并从列表打开详情。
4. 如需邀请同事，在“平台 → 账号”创建账号。系统生成的临时密码只显示一次。切回租户后，在“成员管理”添加成员并分配角色。

平台管理员进入已有租户需要显式成员关系。可在租户详情中将自己加入或指派为所有者，操作会记录来源和审计。
[停用成员](docs/starter/members.md)会暂停分配，重新启用时复核并恢复，移除成员则删除分配。
仅空库首位管理员离线初始化。旧非空开发库不能直接替换身份表，请新建一次性数据库。不要把开发配置用于生产。

OIDC/mixed 开发另设 STARTER_AUTH_MODE、两个独立 base64 32 字节 STARTER_PROVIDER_SECRET_KEY / STARTER_SESSION_KEY，再在线配置 provider；见 [OIDC](docs/starter/oidc.md)。密码/密钥不写入仓库或命令行。

## 开发与交付

- [开发与交付工作流](docs/starter/development-workflow.md)：需求、并行隔离、预览、快速反馈、正式验收、合并与发布。
- [操作手册](docs/starter/operations.md)：迁移、在线治理和验收。
- [架构](docs/starter/architecture.md)、[OIDC](docs/starter/oidc.md)：会话、租户和 IdP 边界。
- [离线生成](docs/starter/generator.md)：manifest、精确重放、固定 28 项 CRUD、14 项角色与 12 项查询断言。
- [生产交付](docs/starter/production-delivery.md)、[底座演进](docs/starter/evolution.md)。
- [边缘隧道使用与运维](docs/starter/tunnel.md)：建站点、注册 Agent、访问应用、HTTPS 边界和目标登录适配。
- [贡献规则](CONTRIBUTING.md)与[Agent 规则](AGENTS.md)。

从[开发与交付工作流](docs/starter/development-workflow.md)开始，按其中引用的验收矩阵、CI 分流和专项规则完成交付。

## 独立预览与验证环境

预览管理器使用真实嵌入 Vue 的 starterd、独立 PostgreSQL Dataset 与既有本地角色。
在同架构的 Linux ARM64 或 AMD64 独占环境中验证。每种架构有独立的
[发布包](docs/starter/production-delivery.md#原生发布包)和原生 CI。
本地可按[预览手册](docs/starter/preview.md)选择 disk 模式。以下为专用 tmpfs 方式。
先创建持久私有 state 目录（registry、最终制品、Dataset），再由有 `CAP_SYS_ADMIN`
的 operator（或 CI 的 sudo setup 步骤）在源码外预置专属构建 tmpfs。构建目录不超过
8GiB；普通 manager 不提权、不 mount、不改宿主信任或 DNS。示例构建路径必须是
你新建且拥有的空目录，不能替换其他 workspace 的挂载：

```bash
preview_state="$HOME/.local/state/starter-preview"
PREVIEW_OPERATOR_STATE="$preview_state" python3 - <<'PY'
import os,stat
from pathlib import Path
p=Path(os.environ['PREVIEW_OPERATOR_STATE'])
if not p.exists():p.mkdir(parents=True,mode=0o700)
s=p.lstat()
if p.is_symlink() or p.resolve()!=p or not stat.S_ISDIR(s.st_mode) or s.st_uid!=os.getuid() or s.st_mode&0o077:
    raise SystemExit('state owner/mode mismatch; no chmod or reuse performed')
PY
preview_build="$(mktemp -d "/dev/shm/starter-preview-build-$(id -u)-XXXXXX")"
sudo mount -t tmpfs -o "size=8G,mode=0700,uid=$(id -u),gid=$(id -g)" "starter-preview-$(basename "$preview_build")" "$preview_build"
export STARTER_PREVIEW_HOME="$preview_state"
export STARTER_PREVIEW_BUILD_HOME="$preview_build"
node scripts/preview-setup.mjs --json
make preview ARGS='up --fixture roles-basic'
make preview ARGS='status --json'
```

setup 检查不安装软件、修改 registry 或提权；缺挂载、剩余空间不足、错误 owner/权限
或工具链不符均明确失败。只有构建 scratch 在 tmpfs；精确源码快照、最终制品、registry
与 Dataset 在持久 state 中保留。停止保留 Dataset，销毁须给出实例与 allocation 两个 UUID。
完整权限、资源清理和显式测试命令见 [预览手册](docs/starter/preview.md) 与
[验证分层](docs/starter/testing.md)。dirty 预览结果不等于 exact-head CI，公网未配置不宣称公网通过。

CI 不导出原始日志、trace 或截图，它们只留在 runner 上并随 runner 销毁；公开的只有脱敏的
失败摘要和结构化结果，见[预览手册](docs/starter/preview.md)。需要深入排查时在新的任务自有环境中复现。

## 许可

项目许可文本见 [LICENSE](LICENSE)。
许可证、署名、授权提示、名称/Logo/链接及界面浮条按用户明确任务维护，不设项目级不可修改或必须展示保护；见[维护规则](docs/starter/application-branding.md#许可证署名与品牌维护规则)。
