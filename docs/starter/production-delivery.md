# 生产交付

主服务 `starterd` 内嵌 Vue dist，使用 scratch 镜像。可选的内网 Agent 另有 [Dockerfile.edge](../../deploy/starter/Dockerfile.edge)。
不发布独立前端/Nginx镜像；CentOS7二合一、旧server镜像及其Compose/Kubernetes模板已退役。
`make build` 生成发布包。`make image` 和 `make images` 都会先执行 build 再构建中控镜像，须使用新的或空的输出目录。
开发使用 Vite 代理 Go API，无需 Nginx。生产 HTTPS 由部署平台的网关/负载均衡等入口终结，
不要求安装 Nginx；可信代理规则仍需按实际入口配置。详见 [部署入口](../../deploy/README.md)。

`starterd` 是独立的生产业务进程。固定 production、PG、/api、header-only 本地 opaque 会话、
嵌入前端及已启用Starter模块，不加载上游开发启动器、管理员工具、HTTP迁移或默认账号。
只读schema检查通过才监听；离线操作继续使用 `starterctl` 与独立owner凭据。

## 可选隧道部署

隧道默认关闭。生产发布镜像自带 `starteredge` 与 `starteredge-artifact.json`，
启用时核对同批构建标识、平台和 SHA。解包运行时两者须与 `starterd` 放在同一受保护目录。
只读发布包同时提供 Agent 配置样例 `tunnel-edge.example.json` 和版本清单。

部署人员按常规设置 `STARTER_PUBLIC_URL`、数据库和身份等基础参数。控制台使用
`https://console.example.com` 时可将 `*.apps.example.net` 的泛解析、证书与
HTTPS 443 入口指向同一中控。保留原始 Host 和挑战路径，关闭该路径的缓存和重定向。
无需额外的应用域名文件、逐个注册 DNS 或执行隧道专用授权。平台管理员在
“平台 → 模块”保存后缀、检查入口并启用。详见[隧道向导](tunnel.md#由平台管理员启用)。

部署通常是一个中控部署、每个内网站点一个独立 Agent，以及已有目标应用。
Agent 无需安装数据库、Vue 或另一套 Starter；目标应用无需由 Starter 生成。
多实例中控/HA 并非这份部署说明的承诺，须另按实际拓扑验证连接归属和容量。

为 Agent 准备本版匹配的发布包、系统证书信任和本机 ACL。网页提供注册命令和单独复制的
两分钟一次性码。注册与 WSS 只使用 `STARTER_PUBLIC_URL` 的规范 HTTPS origin。
入口代理须保留原始 Host、WSS 升级和 101 响应中的协议、ACK、`X-Starter-Edge-Target-Scope`
单值头。该范围头上限 4096 字节，验收时使用完整规模的目标集。中控与 Agent 同批更新，
历史注册材料与运行凭据不能复用。部署及停机轮换见[注册与运行](tunnel.md#4-运维人员注册并运行-agent)。

控制台与每个应用的公网入口使用不同 hostname 的 HTTPS，入口代理需保留实际
Host/Origin 并支持 WSS/WS/SSE 和流式传输。TLS 可以在部署入口终结；不要求
`starterd` 或每个内网应用自行终结公网 TLS。Agent 主动出站连接中控，内网目标
可为 HTTP 或 HTTPS；后者须使用公网受信 CA 签发的证书，按系统信任库验证，不能跳过证书验证。
不提供自有 CA 配置；无公网受信证书的目标在受保护内网使用 HTTP。
HTTP 目标的 Agent 到应用这一段仍是明文。目标自身登录方式及公网 base/回调
需另核对，尤其是网关过滤 `Authorization`/`x-token` 的适配限制，见[目标应用登录](tunnel.md#目标应用与独立登录)。

全新数据库使用常规安装。已有当前库在停机窗口执行主线追加迁移至
`0028_tunnel_catalog_reapproval.sql`，重新执行同源 `deploy/starter/runtime-grants.sql`。
保留的受审入口目录、旧角色扩权和健康委托按需另走 operator plan/apply。完成
[责任分工、兼容边界、升级/回退/备份恢复与人工验收步骤](tunnel.md#首期可交付范围的责任人与人工验收)。
恢复备份到独立目标后必须先执行 `starterctl tunnel-restore-reset` 再启用服务；共享入口的受审合作应用与标准公网 native SSO 已提供，部署与范围见
[HTTP Demo](tunnel-http-demo.md)及隧道手册；受限浏览器不能直达公网 IdP 的 P6 场景
仍为后续扩展，不是普通公网接入的前置条件。

## 可选的独立网关

默认只运行一个 `starterd`，不设 `STARTER_RUNTIME_ROLE` 或设为 `combined`。
需要隔离 Agent 长连接、应用流量和后台探测时，可把同一版 `starterd` 分成
一个 `core` 和一个 `gateway`。两个进程仍共用身份库和数据库容量。
站点侧的 `starteredge` 保持不变。需要受审共享入口及其进程内退出联动时保留
`combined`，拆分模式拒绝 `STARTER_SHARED_ENTRY_DIGESTS`。

先按下文准备同一套 PostgreSQL、离线迁移、授权和认证设置。两个进程的
`STARTER_PUBLIC_URL`、认证模式、密钥、受信代理与控制台地址须一致。
只在各自私网监听，例如核心使用 `STARTER_LISTEN=127.0.0.1:8080`，网关使用
`STARTER_LISTEN=127.0.0.1:8081`。运维令牌分别配置。网关需保留 Agent 发布目录或已核对的目录文件。
为核心预留最多 10 个数据库连接，网关最多 11 个，其中 1 个为固定会话。
必须直连 PostgreSQL 或保持后端会话绑定，禁止使用事务级或语句级连接池。
数据库加固后需确认能读取 `pg_catalog.pg_locks`，网关还需能调用两个整数参数的
`pg_try_advisory_lock` 和 `pg_advisory_unlock`。无需额外建表或放宽业务表授权。

入口代理先匹配主机，再按完整路径段匹配。保持原始 Host、路径、查询串、Origin、
Cookie、账号条件头和升级握手，沿用上文的 TLS 与 WSS 要求。拒绝其他主机，禁止
故障时把请求转发到另一角色或自动重放写入。

| 主机 | 路径 | 目标 |
| --- | --- | --- |
| 已配置应用域及自检主机 | 全部路径，包括 `/.well-known/starter-tunnel-check` | gateway |
| 控制台 | `/api/starter/platform/modules` 及子路径 | gateway |
| 控制台 | `/api/starter/tenants/:tenantID/tunnel` 及子路径，租户占一个路径段 | gateway |
| 控制台 | `/api/starter/tunnel/agent/enroll`、`/api/starter/tunnel/agent/connect`、`/api/starter/tunnel/agent/catalog` | gateway |
| 控制台 | 其他页面、登录、OIDC 回调、个人信息、治理和普通业务 | core |

分别用控制台的规范 Host 直连两个私网监听器，检查 `/api/health`、
`/readyz` 和带 `X-Starter-Observe-Token` 的 `/metrics`。前两项分别检查进程存活
与该角色所需的库、迁移和权限。另从平台模块页确认启用决定、实际运行状态和
入口自检结果。仅管理记录、未启用或恢复失败时，即使服务就绪也不会开放应用访问。

### 切换、故障与回退

1. 核对发布清单、入口规则、当前模块状态和回退配置。安排维护窗口，停止接入新流量，
   排空并停止旧进程，确认旧连接已退出。切勿并行运行合并模式和拆分模式。
2. 分别用 `STARTER_RUNTIME_ROLE=core` 和 `STARTER_RUNTIME_ROLE=gateway` 启动。
   检查两个监听器，再按上表切流。验证普通登录与业务、模块状态、租户权限。
   若已开放访问，还需验证 Agent 重连、应用访问与撤权。切换本身不改变启用决定。
3. 独立网关从启动到关闭持有同库同安装的会话锁，模块停用时也拒绝第二个网关启动。
   连接丢失时，监测循环检测到异常后拒绝新流量并关停网关。核心继续服务普通业务，
   刷新能力时收起不可用的隧道入口。确认原进程已退出、数据库可用后再重启网关。
   如果记录已启用而实际未运行，检查日志、域名与制品，必要时在平台模块页停用后重新自检及启用。
4. 回退时同样先排空并停止两个进程，恢复原代理规则，用同一发行包启动单个
   `combined`，复查入口、状态和连接。无需回滚库。会话锁只防独立网关重复启动，
   无法隔离网络分区中的旧进程，也不约束合并模式或之前的版本。这里不提供无损迁移、
   多副本调度或自动故障切换。

## 旧版隧道入口复核

升级前备份数据库，记录旧部署真正生效的入口和目录版本，停用模块并停止 HTTP 进程。
旧版由部署清单与数据库目录共同约束。迁移 0028 无法从库内推断原范围，会停用未配置泛域名后缀的已启用模块及所有已启用目录入口，
清除空 slug 应用的票据和网关会话。保留应用、站点、设备、原入口 ID 和绑定，
不会替租户分配新地址。旧配置文件及其环境变量应从部署中移除。

- 继续保留原地址时，采用升级前实际放行的交集，不能直接照搬全部数据库入口。
  原先仅通过部署清单配置的存量应用，须逐个核对主机及应用版本并补齐显式映射。
  不能核实时保持停用。按[入口目录操作](tunnel.md#旧入口审批)执行
  `tunnel-entry-plan` 和 `tunnel-entry-apply`。检查共享入口摘要。
  平台管理员复查后再启用，重新验证设备准入，核对未获批 Host 仍返回 404。
- 没有存量应用且无需旧入口时，可直接从模块页配置独立泛域名，完成自检再启用。

全新安装不需要以上复核。后续重复运行迁移不会覆盖已确认的审批。

## 下载与校验

[GitHub Releases](https://github.com/XUJiahua/starter/releases) 的每一版都带中文变更记录、
`release-manifest.json` 和 `checksums.txt`。选择与主机架构匹配的原生包和可选的镜像包。
以下示例在空目录下载正式版，并以该版受信源码中的校验器验证原生包。需要 GitHub CLI、
Linux、Node 和 Go，工具链见[操作手册](operations.md)。保留程序的可执行权限。

```bash
set -eu
umask 022
version=0.1.0
case "$(uname -sm)" in
  'Linux x86_64') arch=amd64 ;;
  'Linux aarch64') arch=arm64 ;;
  *) exit 1 ;;
esac
name="starter_${version}_linux_${arch}"
gh release download "v$version" --repo XUJiahua/starter \
  -p "$name.tar.gz" -p "${name}_images.tar.gz" -p checksums.txt -p release-manifest.json -p CHANGELOG.md
sha256sum --check --ignore-missing checksums.txt
tar -xzf "$name.tar.gz"
git clone --depth 1 --branch "v$version" https://github.com/XUJiahua/starter.git source
node source/scripts/verify-artifact.mjs --production --source "$(git -C source rev-parse HEAD)" "$PWD/$name/manifest.json"
```

核对发布记录的提交、各架构 Build ID 与清单摘要。归档内的 `SHA256SUMS` 验证解包文件，
外层 `checksums.txt` 覆盖所有附件（自身除外）。校验和不能证明来源。
`starter-production/v1` 只允许固定分发文件，保留与主服务摘要绑定的可选 `tunnel-issues` 示例，
排除预览模式和验收夹具。不要将生产包传给预览管理器。按下文使用包内的
`starterctl` 及同目录的 `runtime-grants.sql` 安装或升级，再部署服务。

镜像有两种获取方式。下载的镜像包可直接导入本机 Docker，无需访问 GHCR。

```bash
docker load -i "${name}_images.tar.gz"
docker run --rm --network=none "starteredge:v$version-$arch" version
# 主服务镜像为 starter:v$version-$arch
```

也可按版本或发布清单中的不可变索引摘要从 GHCR 拉取，Docker 自动选择平台。
私有包要求先使用有读取权限的账号登录 GHCR。

```bash
docker pull "ghcr.io/xujiahua/starter:v$version"
docker pull "ghcr.io/xujiahua/starteredge:v$version"
```

### 校验签名与组件

从采用签名流程的新版本开始，每个架构另附三份 SPDX JSON。文件名前缀为上文的
`$name`，后缀为 `.spdx.json`、`_starter.spdx.json`、`_starteredge.spdx.json`。
Syft 分别扫描已解包的原生目录和两套交付镜像。清单仅覆盖产物中可识别的组件，
不保证还原所有打包前的前端依赖。历史版 v0.1.0 没有这些清单和签名。

使用支持 `gh attestation verify` 的 GitHub CLI，在解压或导入之前校验 GitHub Artifact
Attestations 中的 Sigstore 签名与构建来源。预先从已审查的版本标签确认完整的
`RELEASE_SHA` 和 `RELEASE_TAG`。在只含该版下载的空工作目录执行以下 Bash 命令。

```bash
set -eu
verify=(gh attestation verify --repo XUJiahua/starter
  --signer-workflow XUJiahua/starter/.github/workflows/release.yaml
  --source-ref "refs/tags/${RELEASE_TAG:?}" --source-digest "${RELEASE_SHA:?}")
"${verify[@]}" checksums.txt
sha256sum --check --ignore-missing checksums.txt
"${verify[@]}" release-manifest.json
# 也可对单个归档或 SPDX 文件执行相同校验。下面校验两套镜像的多架构索引。
for i in 0 1; do
  ref=$(node -p "const x=require('./release-manifest.json').images[$i]; x.name+'@'+x.digest")
  "${verify[@]}" "oci://$ref"
done
```

## 发布新版本

仓库管理员在确认主线合并提交和该提交的完整 Starter CI（包括 `starter-gate`）后，
从审核过的 SHA 推送一次新标签。支持 `vX.Y.Z` 和 `-alpha.N`、`-beta.N`、`-rc.N` 后缀。
若该提交的主线门禁显示 `reuse` 或 `docs`，先在 Actions 中为 main 手动运行
Starter CI，确认完整矩阵和门禁通过且运行 SHA 与待发布提交一致。
下面的变量需要显式设置为待发布版本与已核准的完整提交。

```bash
set -eu
git fetch origin main
git merge-base --is-ancestor "${RELEASE_SHA:?}" origin/main
git tag -a "${RELEASE_TAG:?}" "$RELEASE_SHA" -m "Starter $RELEASE_TAG"
git push origin "refs/tags/$RELEASE_TAG"
```

[Starter Release](../../.github/workflows/release.yaml) 只在新版本标签推送时发布。
仓库设置应限制 `v*` 仅管理员可创建、不可更新或删除，`release` 环境只允许这些标签。
镜像推送和汇总作业获得 Packages 写权限。独立签名作业只写 OIDC 令牌和来源证明，
发布作业需要 Packages 和 Contents 写权限。签名绑定所有附件、校验文件与两个镜像索引摘要，
上传前重算清单并与签名阶段的摘要核对。
使用仓库的 `GITHUB_TOKEN`。首次发布前核对同名包是否存在、Actions 写入授权与可见性。
GHCR 新包通常默认私有，公开分发需要在包设置单独调整。派生仓库按小写仓库全名和附加
`edge` 后缀生成镜像名，需自行配置相同的标签保护和发布环境。

工作流分别在 Linux AMD64 和 ARM64 构建并重放正式包，在一次性数据库验收后推送候选镜像。
聚合索引后两种 CPU 分别按摘要拉取，再验证镜像文件、Agent 版本、离线安装、就绪和登录。
GoReleaser 将变更记录、归档、清单和校验和上传至草稿。首版单独说明，后续从上一个适用的
Starter Release 沿主线汇总 PR 与提交，按 PR 标签或标题分类，列出合入主线的 PR 作者。
正式版取低于目标版本的最高正式版作基线，预发布也考虑较低的预发布版本。
升级提示列出新增 SQL、授权脚本差异、基础及隧道契约标记变化和声明的不兼容变更。
跨多版升级还应复核中间版本、完整对比和[数据库与升级](#数据库与升级)。
程序重新下载核对草稿全部附件后设置精确版本镜像，
公开 Release，最后更新适用的浮动标签。生产部署建议固定摘要。
两个原生作业随后匿名下载本架构和共享附件，核对发布作业提供的校验文件摘要，
检查版本标签、索引和子摘要，再按索引摘要拉取两套镜像。

- 正式版按版本顺序更新 `vX.Y`、`vX` 和 `latest`。预发布不移动这些标签。相同提交多次发版时，
  `sha-<完整提交>` 保持最早的镜像，按具体版本选择带对应版本标识的镜像。
- 同一 SHA 只有文档检查或复用 PR 证据时，在该主线提交上手动运行完整 Starter CI。在完整检查成功后，
  对原发布运行选择 **Re-run failed jobs**。手动执行 Starter Release 只做无上传演练。
- 跨 GHCR 和 Releases 的操作可能部分成功。记录原运行、步骤、Tag、提交、摘要及草稿状态，
  先诊断失败原因。确认输入未变后只恢复同一运行失败的步骤，已有附件或精确镜像必须匹配。
  只补缺失的草稿附件，拒绝覆盖已发布版本。候选镜像使用 `run-*` 标签，不能用作部署版本。
  如源码或构建输入需要修正，通过 PR 交付新提交与新版本，保留原始记录。
- 若签名后 PR 元数据或版本基线变化，核对差异并确认该版尚无草稿、发布或精确镜像标签，
  再从原运行的 `attest` 开始重跑及其下游。若已有草稿，应先恢复原输入，禁止重写。
  若仅 `public` 失败，Release 已对外可见。核对附件、包可见性和索引，修复访问问题后
  只重跑失败作业。不要移动版本标签或覆盖已发布文件。

### 清理过期候选

在 Actions 手动运行 [Review expired release candidates](../../.github/workflows/release-cleanup.yaml)，
留空 `confirmation` 只读预览。核对摘要、包、版本 ID、候选标签和来源运行。
仅考虑版本和失败、超时或取消的原运行均超过 30 天、仅有一个匹配当前尝试的
`run-*` 标签、所有尝试均能确认跳过 `publish` 的候选。已发布、可见草稿、历史不完整、
多标签、其他索引及 OCI 引用所指的版本均保留。即使只读令牌看不到草稿，进入过发布作业的
运行也会保留。GHCR 删除的是整个包版本，无法用此操作安全剥离共享摘要上的单个标签。

需要实际删除时，先暂停其他写入，取得删除授权，选择包含此流程的受保护版本标签重新预览，
核对非空计划并在同一标签输入该计划的 SHA-256。执行作业还需要 `release` 环境和包管理权限。
工作流与正式提升串行，每次删除前重新检查，遇到差异停止。外部写入与删除无法原子化，
中断后先重新预览。索引删除后，孤立的子摘要要在下一次计划中单独复核。

## 原生发布包

每个发布目录只有一个目标。使用独占 Linux 主机和本机 Docker Engine，
同一提交的两个目标分别构建和重放。选择与部署主机匹配的目录。

| Linux 内核 | `manifest.json` 的 target | CI 交付包 | Agent 描述中的 goarch |
| --- | --- | --- | --- |
| x86_64 | `linux/amd64` | `starter-shared-embedded-amd64` | `amd64` |
| aarch64 | `linux/arm64` | `starter-shared-embedded-arm64` | `arm64` |

部署前从受信的 CI 或审核记录取得提交、构建 ID 和清单摘要。对照已验证的清单后，
使用该提交的 `scripts/verify-artifact.mjs`。从 CI 下载文件丢失执行权限时可以加
`--restore-modes`。脚本先核对源文件清单、工具链、文件摘要、ELF 架构和每个 Go
程序内嵌的命令路径、编译版本、目标与构建设置，还会核对 Agent 的描述与版本信息。
校验和只能证明与给定记录一致，不能证明记录来源。

控制面、Agent 和升级前后的候选必须同架构。不要从两个目录拼装程序、重标记异构镜像、
跨架构复用已安装的 slot 或把 AMD64 的验证回执用于 ARM64。需要迁移机器类型时保留
原实例和备份，重新准备匹配的独立环境和准入审批。

## 构建与运行

下面的运行命令采用本地密码模式。执行 `docker run` 前先完成[数据库与升级](#数据库与升级)中的安装或迁移、初始化及授权。
使用 mixed 或 oidc 时，还须显式传入认证模式和两把密钥对应的环境变量。使用配置文件时只读挂载该文件，
并把 `STARTER_OIDC_CONFIG` 指向容器内路径。详见[认证配置](oidc.md#部署与在线配置)。

```bash
set -eu
(cd web && corepack pnpm install --frozen-lockfile)
# 在干净的独立工作树构建，输出目录须为空或不存在。
bash scripts/build-starter-release.sh
node scripts/verify-artifact.mjs --source "$(git rev-parse HEAD)" starter-release/manifest.json
target=$(node -p "require('./starter-release/manifest.json').target")
test "$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}')" = "$target"
(cd starter-release && docker build --platform "$target" -t "starter:review-${target#*/}" .)
(cd starter-release && docker build --platform "$target" -f Dockerfile.edge -t "starteredge:review-${target#*/}" .)
# 用secret manager注入下列环境变量，不写入镜像、仓库、命令行或日志。
# STARTER_DATABASE_DSN: PostgreSQL URL，运行账号，sslmode由部署选择；不接受sslrootcert/sslcert/sslkey。
# STARTER_OBSERVE_TOKEN: 独立随机32..256字节。
# STARTER_PUBLIC_URL: https://实际域名，无尾斜杠；STARTER_LISTEN: 0.0.0.0:8080。
docker run --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  --env STARTER_DATABASE_DSN --env STARTER_OBSERVE_TOKEN \
  --env STARTER_PUBLIC_URL --env STARTER_LISTEN -p 127.0.0.1:8080:8080 "starter:review-${target#*/}"
```

TLS反向代理须覆盖全站，保持Host/Origin。默认不信任转发IP；仅在需要时以
`STARTER_TRUSTED_PROXIES` 指定可信代理CIDR，入口代理必须覆盖外部传入的转发头。
`STARTER_AUTH_MODE` 选择 local/oidc/mixed；本地密码应急开关是部署级设置，页面不能关闭。
`STARTER_OIDC_CONFIG` 是只读、<=32KiB 的部署设置文件，只包含 session/provider-secret 密钥环境变量名、SSRF 白名单等，不能声明 provider。
提供方在平台页面测试连接并保存后运行时生效；secret 加密入库、只写不读。密钥来自部署 secret，独立于 observe token。
完整字段和轮换要求见 [OIDC](oidc.md)。TLS 验证使用镜像内系统信任库，不需要可写 uploads 或数据库目录。
`STARTER_LOOPBACK_TEST=1` 仅容许 listen/public/DB 都是 loopback、HTTP+sslmode=disable 的隔离测试。
本地会话最长 1 小时，首次改密受限会话 5 分钟；OIDC 无 introspection 时默认 15 分钟再续期、绝对上限 8 小时。
本地退出撤销当前会话。在 Starter 停用账号或提供方后，各实例在后续请求中检查撤销状态。IdP 侧的变更另按提供方能力处理，有 introspection 时逐请求验证，否则在短会话到期续期时检查。详见[失效边界](oidc.md#登录与生命周期)。
登录验证码与限流计数保存在单实例内存；公网入口还需部署侧限流，容量/DoS与高可用不在本阶段承诺内。

## 数据库与升级

TCP 数据库的 `sslmode` 由部署选择；Starter 不管理证书文件，DSN 中的 `sslrootcert`、
`sslcert`、`sslkey` 均拒绝。同机部署另支持唯一封闭的 Unix socket
形式：`postgres://app:<private-password>@/business?host=%2Frun%2Fstarter%2Fpostgresql&sslmode=disable`。
URL authority 必须为空，host 只能是该固定绝对目录；不接受 TCP host/hostaddr、备用
host、port、service、重复参数或 TLS 选项混用。该连接不经过 TCP/TLS，而由本端
受保护的 socket 挂载与 SCRAM 身份验证保护；公网 origin 仍必须 HTTPS，不启用
`STARTER_LOOPBACK_TEST`。持续人工示例见[HTTP Demo](tunnel-http-demo.md)。

使用独立owner与app角色，app必须NOSUPERUSER/NOCREATEDB/NOCREATEROLE/NOINHERIT/NOBYPASSRLS，
且不拥有数据库/schema/表、不属于owner角色。专用库public schema归owner，PUBLIC无CREATE。
新空库用owner执行 `starterctl install`；已有当前库仅追加migrate，不接管历史产品schema。新库按[初始化说明](account-provision.md)用 `-driver pgsql` 创建首位平台管理员。用 owner 执行授权脚本后再启动 HTTP 服务，其他账号和租户在线管理。

```bash
psql "$OWNER_DSN" -v ON_ERROR_STOP=1 -v app_role=your_app_role -f deploy/starter/runtime-grants.sql
```

这是专用库的固定权限清单，会撤销app在public现有表/sequence上的权限再重授。
owner 由部署 secret 隔离，不注入 HTTP 容器。运行账号按固定清单管理当前账号/凭据、租户、成员、角色/分配、provider、外部身份与会话；业务与身份审计只能 INSERT/SELECT，迁移 ledger 与导入证明只读。
服务层独立检查逐 key 授权、范围、版本、最后所有者/管理员和事务审计，数据库权限不能替代这些检查。
迁移 0012 只替换空的旧体系，旧账号/授权/业务数据非空即拒绝，不自动 drop 数据。
整库恢复必须包括当前身份体系全部表、审计、session 与密钥引用，不能只比较行数；恢复后真实登录、角色和业务行为须重新验证。

先备份，再离线迁移/权限变更，再启动新版本。旧二进制拒绝未知migration；回退须使用
与当前ledger兼容的构建，或在独立目标恢复备份，经确认后切换；没有自动down/删表脚本。

## 运行接口

| 接口 | 行为 |
| --- | --- |
| / | 真实嵌入前端，默认业务登录，无自动授权 |
| /api/health | 独立liveness，不访问数据库 |
| /readyz | 2秒预算，DB/ledger/各store必需权限检查，按runtime-grants.sql区分硬删除/软删除；不要求客户/附件物理DELETE，失败只返回503 unavailable |
| /metrics | 独立X-Starter-Observe-Token；无业务会话替代，代理不得公开注入此token |
| 所有请求 | 服务端X-Request-ID，合法traceparent关联；脱敏method/匹配route/status/时长JSON日志 |

指标标签只使用有界method、注册route pattern、status，无tenant/owner/URL参数。
traceparent仅作为关联信息，不参与身份/权限。请求ID不接受客户端覆盖。
进程内计数器重启归零，仪表值按采集时刻读取。不会把 trace 发往外部采集器。
数据库与治理指标不带账号、租户、操作名、表名或 SQL 标签，读取指标无需占用数据库连接。

| 指标前缀 | 观察内容 | 排查方法 |
| --- | --- | --- |
| `starter_db_pool_` | `max_open_connections`、`open_connections`、`in_use_connections`、`idle_connections`、`waits_total`、`wait_seconds_total` | 使用数接近上限且等待持续增长时先检查连接占用、慢事务和数据库容量 |
| `starter_governance_lock_` | `attempts_total`、`acquired_total`、`acquisition_failures_total`、`waiting`、`held`、`wait_seconds_total`、`held_seconds_total` | 等待锁的数量上升时，结合一段时间内持有秒数与成功取得锁的次数增量检查临界区耗时 |

锁的等待从执行 PostgreSQL 单例行锁或 SQLite `BEGIN IMMEDIATE` 开始计时，排除连接池排队。
取得锁后计时至事务提交或回滚结束。未取得锁的失败含取连接失败，业务拒绝或回滚仍计入已取得锁。
同一应用实例内，HTTP 和后台任务经 `identitystore.Locked` 的调用共用计数。
所有未知静态路径返回404，不将任意路径重写成index；CSP限制同源脚本/连接与禁止嵌入。

```bash
# 明确选一个tenant或-global-audit，最多100条，按created_at/id游标读取。
STARTER_DATABASE_DSN="$AUDITOR_DSN" starterctl audit-read -tenant example -limit 100
STARTER_DATABASE_DSN="$AUDITOR_DSN" starterctl audit-read -global-audit -after-event UUID -limit 100
```

## 验证与恢复演练

必须检查：backend/postgres/frontend/keycloak/generated/admin-boundary/members/attachments/provisioning/customers/delivery与starter-gate全部通过。

`scripts/verify-delivery.py` 只在显式隔离CI容器执行：固定测试库/角色、真实release与
非root只读容器、最小权限拒绝、事务audit故障回滚、schema故障readiness、
pg_dump/pg_restore到另一测试库、原账号登录/附件字节/身份与授权/审计核对。
浏览器直接访问该生产构建，无Vite。制品保留manifest/SHA256SUMS、演练报告、合成备份与日志。
备份含账号hash和会话数据；真实环境须独立加密/访问控制/保留策略，不能照搬公开CI制品上传。
发布脚本固定SOURCE_DATE_EPOCH/trimpath/buildid；同一依赖/工具链/Linux架构可重放构建，
系统CA证书包随构建环境变化并在manifest明确哈希，不宣称跨操作系统完全一致。
CI验证不等于实际环境上线：仍需目标基础设施、域名/TLS、secret引用、真实映射、备份目的地、
资源/容量与运行责任人，以及人类review/合并。普通 CI 不向镜像库发布。Tag 发布不执行生产迁移或部署。
