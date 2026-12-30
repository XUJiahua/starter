# 操作手册

工具链 Go1.27.2+、Node24、corepack/pnpm10.34.8、Python3、Playwright Chromium。
从根 README 的全新临时 SQLite 流程开始；生产是嵌入UI的starterd，见 [生产交付](production-delivery.md)。

## 平台选择

Apple Silicon 开发用 `bash scripts/dev-linux.sh` 启动原生 Linux ARM64，AMD64 主机使用同一命令。
[本机开发](preview.md#本机-linux-开发环境)使用临时 SQLite，仅开放本地管理体验。
[真实隧道验证](testing.md#双架构原生验证)在各自原生 Linux 主机上进行，涉及 systemd 的验收
只在独占的 Ubuntu 24.04 CI 运行。部署时核对[目标架构和全部程序身份](production-delivery.md#原生发布包)。
保留旧构建的目录、数据和失败证据。切换 CPU 时重新构建并分配新环境，禁止复用另一架构的镜像、Dataset 或服务槽位。

## 当前 schema 与明确授权

仅对本任务/本应用专用空库安装，operator凭据与HTTP app凭据分离：

```bash
(cd server && go build -o /tmp/starterctl ./cmd/starterctl)
# 显式设置 STARTER_DATABASE_DSN 指向专用空库；开发验证不提供生产连接。
/tmp/starterctl install -driver pgsql
/tmp/starterctl check -driver pgsql
```

已有当前库后续用 migrate 追加，历史SQL/checksum不能改；启动只检查、不建表或seed。
不支持旧产品schema接管、双lineage互通或授权回填，不自动drop。历史文件仅保留字节证明；一次性旧fixture明确重建。
完整备份恢复到独立目标验证后才审阅切换，无自动down迁移。详见 [schema](schema-lineage.md)。

1. 新空库使用 `starterctl init` 初始化首位平台管理员。临时密码 24 小时有效，首次登录强制改密并重新登录。详见[账号初始化](account-provision.md)。
2. 通过平台页面创建账号和租户、选择首位所有者。首次外部登录只按精确 issuer/sub 创建裸账号，不按邮箱或用户名自动关联。
3. 平台权限与租户权限分开。授予或撤销角色前检查完整角色矩阵，不能修改自己的分配。详见[角色与授权](roles.md)。
4. 停用成员会暂停分配，重新启用时复核并恢复。移除成员会删除分配，重新加入时需重新授权。
5. 在平台页面配置[身份提供方](oidc.md)。有 introspection 时逐请求检查，否则使用已验证的 ID token、短会话及 refresh 续期。

迁移 0012 拒绝替换含旧账号、授权、业务或导入数据的库。旧开发库使用新的临时库重建。
客户和附件的[显式导入](legacy-data-inventory.md)仍须审阅 tenant、owner 和哈希证明。

## 可选边缘隧道的启用与使用

隧道默认关闭。全新部署沿用常规 `starterctl install` 与 `runtime-grants.sql`，
已有当前库按校验和清单追加迁移至 0028 并重授同一文件。迁移会停用已启用的目录入口以及未配置泛域名后缀的已启用隧道模块，须按[升级复核步骤](production-delivery.md#旧版隧道入口复核)核对实际范围。普通启用只需要控制台的
`STARTER_PUBLIC_URL`，保留其余常规数据库、身份和观测配置。发布镜像已带同批 Agent。
在受信源码目录执行 `node scripts/verify-artifact.mjs --source "$(git rev-parse HEAD)" /absolute/release/manifest.json`
核对发布包。可再执行 `starterctl advanced-check -manifest /absolute/release/tunnel.json`
和 `starteredge version` 核对声明及版本。

1. 部署人员将独立可注册域名下的应用泛域名，例如 `*.apps.example.net`，通过 DNS、
   HTTPS 证书和保留 Host 的入口代理指向该中控，允许 443 和 WS/SSE。
2. 平台管理员在“平台 → 模块”填写 `apps.example.net` 和变更原因，保存并自检。
   DNS、TLS、路由、实例均通过才可启用访问。未通过时可修复后重试，或显式选择仅管理。
3. 启用后无需重启即可从租户空间创建应用。停用会断开连接并保留数据，再次自检需先停用。
   仅管理模式单独持久化，重启或更换镜像后仍需管理员明确启用访问。
   维护窗口可用 `starterctl tunnel-domain -suffix apps.example.net` 预填未验证草稿。
   离线启停、自检排障和受审目录见[隧道手册](tunnel.md#由平台管理员启用)。

启停不改变控制台登录 Cookie。恢复备份另走[信任隔离流程](tunnel.md)，
恢复的泛域名需重新验证。应用启动和 HTTP 请求不执行迁移、授权或数据清理。

租户授权人员按动作分配站点/设备/应用管理、设备凭据、应用探测和连接权限。
维护人员在“边缘隧道”创建站点、设备及应用。主机准备完成后，复制页面的一行命令，
在目标终端按提示粘贴两分钟有效的一次性注册码，再单独启动 `starteredge`。
每站点仅一个未删除的 Agent。中控按已启用应用下发目标范围，本机 ACL 仍独立生效。
设备上线后需验证全部启用目标。普通用户选择空间、进入获授权站点，点击“打开应用”。
完整步骤、配置示例、轮换/撤销和登录兼容边界见[使用与运维](tunnel.md)。

目标可以是已有 HTTP/HTTPS 服务，不需另装 Starter；核心不要求 Keycloak。
公网入口用 HTTPS，私网目标可用 HTTP；目标应用自己的登录与业务权限仍独立检查。

## 人工预览架构与旧环境退役（2026-12-21）

> 以下至“原生预检与依赖预热”为历史运行记录。核对新环境请使用[当前预览流程](preview.md)或[持续演示部署](tunnel-http-demo.md)。

当时的交付状态见[PR81主线收口](#当前主线与共享原生sso交付收口2026-12-22)。本节较早
source385/9容器、FAA与HTTP18290记载均保留其当时语境，不代表现行运行版本或待续期服务。

按用户本轮决定，后续人工预览统一采用[HTTP 内网应用架构](tunnel-http-demo.md)：
公网 HTTPS/WSS、加密 Cloudflare Tunnel、同机 HTTP/WS 中控和 Keycloak、内网 HTTP
目标，以及独立 PostgreSQL Unix socket + SCRAM。不自建持续预览证书，也不把旧
fixture 证书续签或旧数据迁移列为后续预览的前置。普通生产 TCP 数据库的 `sslmode` 由部署选择。

PR #74 已合入 main（merge `ce2a5ee0034eeb8e2b587799b0d438a87dc2e0cc`）；该 merge
的[自动 full CI](https://github.com/XUJiahua/starter/actions/runs/50716885935)为 30 job success、
docs 按 full 规则 skipped、starter-gate success。操作时现行普通 Demo 仍绑定候选源
`385da1f2c2d4e72a983f07274fab3ce86326c5d8` / build
`71c40732-bd88-4735-b60b-624aaadd4cd3`，其 tree 与该 merge 相同；没有把 main SHA
改写为已有二进制的构建身份。后续实际运行版本以私有 owner、发布 manifest 和运行校验为准。

当前 source385/build71 的普通公网三 RP 旅程已补齐：一次执行15步全部通过，7个有效
code/PKCE flow、2次密码提交、0次OTP、0个静态资源失败；A写200/B写403，项目列表
与刷新稳定。本地退出、放弃/确认统一退出、实际 B direct RP401 与重新登录权限保持
均有实测；本轮会话/浏览器/等待器清理成功，原配置与运行实例未变。既有显式代理是
本次验证前提，不声称无代理直连已修复；源/制品和完整范围见[当前验收台账](tunnel.md#当前验收台账2026-12-22)。

### 共享入口本地核心交付（PR #78）

[PR #78](https://github.com/XUJiahua/starter/pull/78) 已合入 main `41bc41e1...`，
tree 与验收源 `0a6a7d25...` 相同；[full CI](https://github.com/XUJiahua/starter/actions/runs/50741145718)
30 job success、docs skipped、starter-gate success。本地完整17阶段、真实PG、60个开发用例、
正式共享发布旅程与交付恢复专项通过。CI发布 tunnel11/shared1/OIDC12、原生初装1+升级1
实际通过，精确 Source/Build 与未覆盖项见[共享入口交付边界](tunnel.md#p4-已交付本地核心与取消登录边界)。

此能力默认关闭，仅供 operator 明确批准的同构建合作 Go 示例。先按同源 catalog 离线追加
`0024_tunnel_shared.sql` 并核对统一 runtime 最小 grants；历史0001–0023字节不变。
每页独立证明与私有 jar 不恢复；该P4切片不提供同源恶意脚本隔离。标准共享Keycloak/
同入口SSO由后续PR80补齐，当前部署接线见下节。

登录页点击“取消登录”即禁用精确本页的新请求和迟到回调；精确会话删除与审计同事务成功
后才确认。满载或数据库失败保留禁用状态并明确提示未确认，可由用户原生按钮重试，
不自动重放；直接关闭标签页按原短期限失效，不保证浏览器发出关闭通知。既有流按原租约
收尾，已提交业务写入不回滚。该规则不等于主动注销 IdP/目标会话。

PR78该轮临时PG、容器、网络、卷与秘密环境文件已精确清理，报告保留；当时人工Demo为
source385/build71的9容器与原专用connector，该轮没有更新预览。后续替换见下节。

### 当前主线与共享原生SSO交付收口（2026-12-22）

[PR #80](https://github.com/XUJiahua/starter/pull/80)已合入main，merge
`f1d52e79...`与验收源`ab1a6101...`同tree；[完整PR CI](https://github.com/XUJiahua/starter/actions/runs/50789776136)
30 jobs success、docs跳过、starter-gate成功，core11/shared1/OIDC12/shared-native3共27例
全通过且清理成功。持续Demo的正式装配与真实体验随后由
[PR81](https://github.com/XUJiahua/starter/pull/81)完成，已合入main
`64964e9ac16658f3a5045eace0f251691f3a6f37`，与验收源`f65cf327…`同tree。
[PR完整CI](https://github.com/XUJiahua/starter/actions/runs/50861371980)及
[合并后main CI](https://github.com/XUJiahua/starter/actions/runs/50875436069)均成功：
各30 jobs success、docs skipped、starter-gate success；本地17阶段/60例通过。
发布27例、native初装/升级2例与独立源码/体验审阅分列见
[最终验收矩阵](../../plans/012-ACCEPTANCE.md#当前主线最终验收状态2026-12-22)。

交付时运行快照为七服务普通发布build `ef896d93-a413-4802-8c9a-19d213c97589`，源
`f65cf327bd5e8299eb39a9bbf6ce545b99648640`，根目录
`/tmp/starter-http-demo-5s-20261222`；没有把已有制品重标为merge SHA。
控制台为 `https://oidc-control.cubbber.dev:8443/`，共享入口为
`https://oidc-a.cubbber.dev:8443/`；从控制台选择Alpha/Beta站点打开应用。
版本/摘要见[交付证据](../../plans/012-SOURCES.md#当前主线交付证据2026-12-22)。

私有 `candidate/demo-account.json`（0600）提供已轮换的本地合成治理账号及原生IdP账号，
不在文档输出口令。`candidate/runtime-owner.json`、`connector-full-owner.json`和
`HANDOFF.md`记录exact资源、配置/进程绑定与停止后再启动步骤。运行前仍核实际owner与
当前状态，不从本条快照自动推定后续ready。仅运行
`python3 candidate/stop-current-preview.py`是只读预检；明确停止用其`--execute`，
先核并正常停专属connector、观察退出，再逐精确容器正常停止，保留数据/容器/网络。
该脚本只读预检已通过，未为文档收口在活预览重演停止动作。

实际接入/原生SSO、A写/B403、附件/WS/SSE、取消隔离、诊断恢复、原凭据重连及
control+PG重启后的再使用均完成。公网读超时的UI恢复与原失败保留，不承诺无中断；
示例事项是内存合成数据，手工重启不作整库逻辑恢复证明。
本次交付清理闲置HTTP运行态30容器/16空网络，临时验证PG/volume/秘密环境文件删除，
持久数据和失败证据保留；此前retained资源不冒cleanup0。
完整[A–E计划](../../plans/012-tunnel-product-delivery.md#当前交付收口2026-12-22)已收口；
P6受限浏览器场景及IdP内部策略不作本主线待办。本次文档更新不执行构建、fixture、数据库或生命周期动作。

### 旧环境处置记录

旧环境不再作为人工预览或回退目标。本轮使用已验收的 legacy driver `84150817...` 的
官方 `retire-stop`，逐分配执行一次；它支持旧制品 protocol1 的验证，未给当前 protocol2
制品验证器增加接受旧协议的例外。

| 旧环境 | 本轮实际处置 | 保留与未完成项 |
| --- | --- | --- |
| FAA 7天环境 `da8d9970...` / `74edef92...` | `retired-stopped`，15/15 容器停止；operation `6c73c91b-3a7d-466f-97fd-76e64be99004` | 数据、7 网络、slot、材料、配置、原 lifecycle seal 与审计保留 |
| 私有 OIDC `f191fc02...` / `ed63db32...` | `retired-stopped`，15/15 容器停止；operation `98b34f31-3576-4b14-a22a-ceb09b150312`；旧 8443 转发器与受管终端停止 | 同样保留数据/网络/slot/材料/证据；不是新公网 Demo 的 connector |
| HTTP18290 replacement `e0b4fee5...` / `342e8819...` | 独立旧 HTTP adapter 与终端已停；在官方退役拒绝之后，用户明确授权清理本分配，14/14 容器正常停机并删除、逐 ID 确认不存在 | 3 个 PG bind 数据目录、7 网络、配置/材料/原 lifecycle seal 与失败证据保留；不是受信 `retired-stopped` 收据 |
| 更早 HTTP 分配 `d365337a...` / `f2014992...` | 原入口已退役；在官方退役拒绝之后，用户明确授权清理本分配，14/14 容器正常停机并删除、逐 ID 确认不存在 | 同样保留 3 个 PG bind 数据目录、7 网络、配置/材料/原 lifecycle seal 与失败证据；不是受信 `retired-stopped` 收据 |

当时新架构Demo的9个容器、专用connector、DNS/ingress与共享服务不在该轮停止范围；
后续PR81替换及清理按上面的当前收口记录分列。
特别是 FAA 的旧 owner 可能引用已转交新 Demo 的 connector；只凭旧目录或 fallback 名称
不能停它。操作必须核 PID/start/完整 argv/config SHA 和实际归属。旧 host adapter/forwarder
在原进程、脚本、配置与监听归属核对后仅发送一次 SIGTERM；未强制结束容器或删除数据。

上述两个成功退役的 allocation 都只证明 exact runtime 已停止并保留材料，
`realmProof=not-observed`、`postStopLogicalRestoreVerified=false`。不声明逻辑恢复通过，
也不把保留网络、slot 与数据记为 cleanup0。缺失历史 provenance 的官方接口继续 fail closed，
最初对两个旧 HTTP 分配的 `registration-provenance-unknown` 拒绝及其回执保留。

随后用户针对这两个旧 Starter HTTP 分配的 **28 个容器明确授权全部清理**。这次是
owner 授权的操作系统资源清理，范围仅限这两个 instance/allocation 的原 28 个完整容器 ID：
在两个原 manager 的实例锁内，先核对全部 ID、task/manager/allocation/instance 标签、不可变
image、原 command/env/mount recipe 和网络归属；通过后逆序正常停机，再仅删除已停止的
精确容器。停止使用 `docker stop --time -1`，删除使用不带 force/volumes 的 `docker rm`，
逐个确认不存在，并确认两个 allocation 的容器清单为空。6 个 PG 数据目录及 marker、
14 个网络、原配置/材料/审计/lifecycle seal 保留；新 Demo 的 9 个容器、配置与 connector
前后身份一致。未执行数据库查询、迁移、注册或信任恢复。

这次清理不补造历史注册证明，也不把原 manager descriptor 改写成正常 stop/destroy 或
受信 `retired-stopped`；原 guard/代码未改。两个旧 root 仅作为 data/evidence archive，
不再作为预览/回退或可恢复服务。旧 HTTP 容器未清理项现为 **0/28**；删除完成不等于
数据已删除或逻辑恢复已验证。后文固定 168h 的预览/证书记载属于历史验收快照，不代表
当前人工预览仍依赖这些环境。

## 原生预检与依赖预热

按[预览手册](preview.md)预置独立的 0700 状态目录和构建目录。Apple Silicon 本地用原生
Linux ARM64，x86-64 用原生 Linux AMD64。在自有容器内运行多个开发夹具时使用
`docker run --init` 或受控的子进程回收器，避免退出的进程占住 Vite 锁。不要绕过锁。
需要 systemd 的路径仍在独占原生主机验收。

```bash
node scripts/preview-setup.mjs --json
# 本地完整验收包含的原生浏览器路径可提前单独检查
node scripts/preview-setup.mjs --suite app --json
# 冷环境按实际套件选择一次。此例覆盖嵌入式、隧道 OIDC 和 HTTP 演示
node scripts/preview-setup.mjs --suite embedded,tunnel-oidc --http-demo --prepare-images --warm --json
```

- 默认只探测已装工具、原生 CPU 和 Docker、目录权限与容量，无安装和下载。
  选用原生开发夹具时，预检还要求 `$STARTER_PREVIEW_HOME/tmp` 的绝对路径不超过 60 个 UTF-8 字节，
  状态目录及已有 tmp 均为本人拥有的 0700 实目录。路径太长时改用更短的任务专属目录。
  此检查不创建 tmp，纯嵌入式套件不受该长度限制。
  `capacity` 给出可用 CPU、可读时的 cgroup v2 内存上限和构建盘可用 MiB。
  选择镜像时检查 buildx，`--http-demo` 另查 Compose v2+。无镜像需求的开发套件不用拉镜像。
- `--prepare-images` 需要显式 `--suite`。同一摘要只处理一次。缓存命中也重读固定清单链、
  本机摘要、架构、配置和文件层。权限错误、镜像错配均停止。运行时仍独立核实远端清单和本地身份。
- `--warm` 独立可选，先安装好项目指定的 Go 及 Corepack 管理的 pnpm。只把依赖清单和锁文件
  放入构建锁下的私有临时目录。临时 HOME 隔离用户配置，关闭 Go 自动认证。通过公共 Go 代理下载模块并执行 `go mod verify`，用
  `--frozen-lockfile --prefer-offline --ignore-scripts --ignore-pnpmfile` 预热 pnpm。
  每次都重新核对工具、清单和锁文件，完成后删除本次临时副本。对比 `dependencies.identity`
  与 `durationsMs` 观察准备成本。摘要只标识架构、工具和依赖输入，不证明构建或测试通过。
  仓库的真实安装、测试、发布和浏览器签名包校验照常执行。
- 同一可信环境可以复用包管理器缓存。每个任务独立分配业务库、Dataset、凭据、浏览器配置、
  登录态、端口和证据目录。前端安装拒绝共享依赖目录软链接。禁止跨架构搬运构建产物、
  复用旧测试回执或共享活动预览状态。
  容量不足时串行执行重任务。只有源码、配置、工具和依赖均匹配时才能复用开发期材料。

## 验证时机

### 演练 GoReleaser

在干净的 Linux 工作树中安装[锁定的 GoReleaser OSS 和 Syft](../../scripts/release/install.sh)，
使用本机 Docker。演练不需要发布凭据。先按[原生预检](#原生预检与依赖预热)准备本机的
固定 PostgreSQL 16 测试镜像（如使用 `embedded` 套件）。其余依赖见本页开头。

```bash
tools=$(mktemp -d)
bash scripts/release/install.sh "$tools/bin"
export PATH="$tools/bin:$PATH"
make release-check
make release-dry-run
```

`make release-snapshot` 和 `make release-images` 一起生成本机压缩包、两套镜像和三份 SPDX 组件清单。
`release-dry-run` 还会在一次性 PostgreSQL 中验证真实容器登录和清理。
每次在忽略的 `starter-dist/run.*/` 下输出，保留本次路径及本地镜像标签。
复核时用 `make release-verify STARTER_RELEASE_DIR=/绝对路径/解压目录`，仅在对应提交执行。
完成后按记录清理本次输出和镜像。正式发布见[交付手册](production-delivery.md#发布新版本)。

### 本地验收矩阵

先刷新 `origin/main`，在隔离分支根目录执行以下命令。无参数 `bash scripts/verify.sh`
始终执行完整本地验收，原有 CI 的 `--part` 分片和完整门禁不变。

```bash
bash scripts/verify.sh --plan
bash scripts/verify.sh --quick
# 按开发工作流冻结并记录完整候选 SHA，再执行：
bash scripts/verify.sh --local --candidate '<已记录的完整 SHA>'
```

1. `--plan` 只输出 JSON。开发时 `quick.scope` 优先取工作区和暂存区，干净时取整个分支。
   `--quick` 执行对应的低成本检查。仍先复现已知失败。需要远端诊断时，参考
   [ci-lanes](testing.md#诊断用部分-cici-lanes) 的候选指令和依赖清单，脚本不创建提交、PR 或运行。
2. `--local` 使用当前 HEAD 与本地 `origin/main` 的唯一合并基点，检查全部提交的净差异。
   禁止指定更窄的 base、路径或套件。显式重定向 Git 仓库或索引、脏工作区、隐藏路径和诊断提交
   会被拒绝，结束时重新核对
   SHA、基点、范围和工作区。基线缺失、浅克隆、混合、空差异和无法可靠分类的变更默认完整。
   full 档必须传入事先记录的完整 HEAD SHA（`--candidate FULL_HEAD_SHA`）；缺失、无效或
   不匹配时在任何重阶段前失败，不自动降级。轻量档可不传，若传入也须匹配 HEAD。
   `--plan`、`--quick` 和 `--part` 不接受该参数。候选成熟度及记录由负责人按
   [冻结流程](development-workflow.md#4-冻结候选与最终本地验收) 确认，不由脚本判断。
3. 下表按实际影响选择。自动选择是最低要求。负责人复核数据流与消费者，纯呈现文件中的
   业务、权限或安全语义变化同样升级为完整。受影响的专项、最小复现、体验验收和独立审查仍须完成。
   已在本次固定候选内完成的相同阶段只执行一次，无需在 `--local` 的 `full` 后再跑无参数入口。
   无参数完整入口及 CI 分片保持原有语义，可用于受控诊断或人工显式升级；
   当真实语义要求升级但选择器较窄时，先记录固定候选与升级理由，运行完整入口及适用专项，
   结束时复核候选、基线和工作区。正常候选验收不得用底层入口跳过冻结记录。

| 改动影响 | 最终本地验收 |
| --- | --- |
| 纯文档 | diff、链接和一致性检查，报告运行时未执行。普通指南白名单自动选 `docs`，检查相对链接的目标文件，人工核对锚点、外链与上下文。 |
| 有限 CI 事件、命令接线或政策说明 | 仅限不改变验证执行与安全行为。人工核实后执行受影响 Node 回归、现有语法和接线检查、diff 与链接一致性检查。 |
| 独立单测 | `go-unit` 仅覆盖 display/display_test.go 和 listquery/query_test.go。运行后端格式与退役标识检查、两包 vet 和不取测试缓存的 race。 |
| 项目或客户页面静态呈现 | `pages` 仅限已有 projects.vue、customers.vue 的简单静态文字、间距或静态 class 值。运行环境检查、冻结安装、state、lint、浏览器启动、构建及 app、frontend-integration、presentation、product-experience、roles 完整套件。涉及客户页再加 customers。 |
| 共享展示组件、样式及格式化 | `web` 在上述前端检查外运行组件检查和全部 11 组开发套件。共享呈现的完整路径清单见[选择器](../../scripts/local-verification.mjs)。 |
| 业务逻辑、auth、schema、运行时、依赖、构建身份、资源隔离清理、用例或回执安全断言、执行器行为、其他混合或不确定影响 | `full` 及适用 PostgreSQL、OIDC、生成、delivery、evolution 等专项。工具脚本无整体豁免。 |

页面和共享展示验收使用本候选独立的 `STARTER_PREVIEW_HOME`。结束时复用 `ci-suite-evidence.mjs`
核对 SHA、完整用例清单、尝试和清理状态。重复或缺失回执会失败。
自动选择的 `go-unit`、`pages`、`web` 只接受已跟踪的普通文本修改。新增、删除、改名、模式变化和二进制改动均回到完整。
纯文档与有限接线的既有人工规则仍可单独应用，脚本不会自动缩小未识别的范围。
在现有任务或 PR 记录选择依据、版本、命令、退出码、耗时和未覆盖项。完整 CI 负责最终 HEAD
所有适用作业和双架构交叉验证。合并前须核对 `starter-gate` 和独立审查。
部分 CI、快速检查及以往版本结果均不得作为合并证据。

## 累计验证

矩阵要求完整本地验收时执行本节及适用专项；有限接线变更使用已有受影响入口，例如：

```bash
node --test scripts/ci-lanes.test.mjs scripts/ci-suite-evidence.test.mjs scripts/local-verification.test.mjs
git diff --check
# actionlint 已安装时使用；没有现成工具时报告未运行，不为校验另装工具链。
```

正常 full 候选的完整本地验收入口（先按上文冻结并记录完整 SHA）：

```bash
# verify.sh 自带冻结安装。Chromium 必须已安装，工具探测期间不下载。
bash scripts/verify.sh --local --candidate '<已记录的完整 SHA>'
```

无参数完整入口仅用于前述受控诊断或人工显式升级；同候选已执行上述 full 时无需重复运行。

该脚本含backend全Go vet/race/build、state/lint/Vue build、Starter/应用/角色/五模块/退役API/开户浏览器、
当前生成精确重放、固定28+独立14角色断言+query12、有效receipt owner/漏read/漏role变异体。
报告必须在仓库外，生成验收要求clean tracked源码；候选代码不是恶意代码沙箱。

PostgreSQL专用一次性集群中，账号需CREATE SCHEMA，各例创建/删除独立schema；
`cmd/starterd`的实际最小权限对照还需CREATE ROLE/CREATE DATABASE，
因此完整backend验收的DSN使用该一次性集群的测试管理员，不能使用生产runtime或普通Dataset owner账号。
测试内部单独创建受限runtime角色，并验证超额权限被拒绝：

```bash
(cd server && go test -race -count=1 -timeout=15m ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev)
python3 scripts/verify-snapshot-mutant.py --out /absolute/new-external-report-directory
```

执行前显式设置STARTER_TEST_POSTGRES_DSN；PG双连接barrier无sleep，验证单快照、split-key mutant
以及last-admin竞争。未设DSN不能用SQLite结果宣称PG通过。SQLite真入口还验证每连接FK、连接回收/事务孤儿拒绝。
15分钟是每个测试包的整包执行上限；用例内截止及生产请求、认证、租约预算不变。

浏览器使用同一 Environment/Process 生命周期；先按根 README 预置专属持久 state
和专属构建目录，再从干净 linked worktree 执行；本地磁盘使用[显式 disk 模式](preview.md)
（8GiB软件预算、至少5GiB空闲、独立0700 state/scratch，无需挂载），默认CI模式不变：

```bash
node scripts/preview-setup.mjs --json
node scripts/test-e2e.mjs --suite app,frontend-integration,roles --source "$(git rev-parse HEAD)"
node scripts/test-e2e.mjs --suite oidc --source "$(git rev-parse HEAD)"
```

缺镜像先用 `node scripts/preview-setup.mjs --suite oidc --json` 检查；只有明确准备时添加
`--prepare-images`，仅拉所选suite依赖、每镜像一次且最多120秒，不改tag/proxy/trust。
缺镜像与Docker权限/连接错误分别失败；准备原始日志留在私有state。十一个普通dev suite不需要容器镜像。
工具探测禁止下载/安装，缺本地工具需先显式准备；已缓存项目Go仍可用。Corepack冷缓存失败时可能留下空的cache/temp元目录，不等于包安装，也不宣称完全零写入。
本地verify先复用setup、格式检查和现有preview/module-install，再前端state/lint及浏览器启动检查，
之后才backend race、build和全suite。已知失败可用既有 `--case` 最小复现，selection会记录未覆盖；不能代替最终全suite。

锁定候选的本地 full 默认使用 `STARTER_VERIFY_PARALLEL=auto`。可用并行度至少 8 且可用内存
至少 12 GiB 时，后端、生成器和浏览器三组同时运行。任何一组失败都会在等齐结果后返回失败。
向并行入口发送 INT 或 TERM 时停止启动后续阶段，等待已启动的阶段运行和清理完毕后返回 130 或 143。
成功时再汇总 11 个 suite 的回执并复核候选。共享主机或磁盘空间紧张时设为 `0` 串行，
确认容量充足可设为 `1` 启用并行。无参数入口仍串行。每轮使用独立的 `STARTER_PREVIEW_HOME`。

默认 app-only，正常完整本地验收仍使用上述已记录 SHA 的 `--local --candidate` 入口。每个 live case 独立 Dataset、
persona 与进程，fixture 入口只在私有 snapshot 编译，监听端口/身份来自 descriptor；
不自行启动另一套 Vite/Go supervisor、不复用未知服务、不传外部 issuer。
`frontend-integration` 是 mock/fault UI 证据；真实开发 OIDC 与 production embedded
分别报告。下游模块与 artifact 命令见[测试说明](testing.md)。

README全新副本用verify-readme.py；当前下游用verify-fresh-application.py与verify-fresh-runtime.py；
真实嵌入最小PG/整库备份恢复用verify-delivery.py；当前两应用业务/permission/追加schema迭代用verify-evolution.py。
具体一次性资源/参数见脚本 --help 与维护文档。dependencies门禁保留完整扫描，不用skip/阈值放宽换绿。

最终同一HEAD完整CI/starter-gate必须通过全部jobs，仍需独立源码review；不自动合并或部署。

默认Dataset最低PG16与Keycloak使用明确官方镜像digest；既有旧PG17 preview证据不重标为最低PG16。新schema升版/恢复使用单独Dataset，不借race集群代替整库恢复。

### 有限 tunnel preview 维护

下述是有限 tunnel preview 测试 fixture 的维护合同。持续人工 Demo 按
[HTTP 内网应用部署](tunnel-http-demo.md)执行：Cloudflare 公网 HTTPS/WSS、同机
HTTP/WS 后端与每端 PG Unix socket，不使用 fixture 证书；生成新 owned Compose
部署包，不接管这些旧 Environment allocation，不跳过原 lifecycle guard。

`node scripts/preview-tunnel.mjs up --source <commit> --artifact <manifest>` 默认本地核心；
显式 `--suite tunnel-oidc` 沿原 OIDC fixture，不接受其它认证模式。新生命周期仅用于由本版
入口建立并记录原材料来源的 allocation；旧人验环境不会自动补 seal 或接管。
创建时另可显式传入 `--certificate-validity-hours <integer>`：缺省仍为 **12h**；人工长期保留预览使用
显式值 `168`（7天）。仅接受严格十进制整数 **1..168**，非法值、超上限或未知选项在 allocation 前拒绝。
该值用于本次新 allocation 的所有 CA 与 leaf（leaf 与 CA 同一有效窗口且不得超过 CA），并记录在受管
descriptor、私有 operator config、lifecycle seal 以及 `routes`/`status` 的 `certificateValidityHours`/
`certificateNotAfter` 供 owner 核对到期时间。该选项只在创建前选择一次；recover/refresh/status/stop/destroy
不接受该选项，也不修改既有 CA、材料、期限或 seal；无该字段的历史 allocation 仍按兼容的 12h 解释且不重写旧记录。
**7天是固定证书有效期，不是自动续期**：到期后不会隐式换 CA/材料；需另行明确审阅续留/新 allocation 决策。
平台→身份提供方的标准 HTTPS OIDC 连接如需“统一退出”（RP-Initiated Logout），除连接测试/save
取得 discovery `end_session_endpoint` 外，operator 还必须在 IdP client 显式登记固定 post logout
redirect URI `<STARTER_PUBLIC_URL>/api/starter/auth/logout/callback`（Keycloak 属性
`post.logout.redirect.uris`，逐端精确 origin，无通配/跨端）；Starter 不调用 IdP 管理 API 自动登记。
旧 provider 缺该端点时统一退出明确 unsupported、保留本地退出；需要 `id_token_hint` 的 provider 不在当前
支持承诺内，不存 ID token 绕过。统一退出只清当前 RP 本地会话并导航 IdP 原生页面，不提供
front/backchannel 同步撤销，其他 RP 剩余有效期取决于逐请求 introspection/本地到期。迁移
`0022_oidc_logout_states.sql` 及其 runtime-grants/reset/restore/catalog 消费者须随版本成组升级；
控制面 tunnel 的 `0023_tunnel_logout_pending.sql` 一次性 gateway/RP pending 上下文及其
runtime-grants/schema/verify-delivery/restore/offline-reset 消费者也须同批升级（不改变历史
0001–0022）；恢复/重置后旧 pending/consumed logout state 与旧 gateway pending 均不得复活。

以下两个 owned 人工预览是 2026-12-19 运维交付历史快照（已退出服务/回退选择；本轮实际停机与未完成项见上节；当时均按固定 168h 创建、不自动续期：
HTTP 本地预览 18290 的保守最早到期为 `2026-12-24T21:45:30Z`；公网 OIDC 预览的保守最早到期为
`2026-12-24T21:47:35Z`，逐组 CA/leaf 同窗口且链/SAN 已核验）分别绑定 PR #70 已合并的候选源
`faa6b45f523b0077b9c348e505e2531ba8b0369e`（其与 main merge commit `feebbe14...` 的 tree 相同，
运行环境 Source/Build 身份仍如实报告候选 `faa`/sourceHash/build，不把 merge commit 当作构建源或重跑 CI）。
本次文档更新只读核对 owner descriptor/config/lifecycle seal：两个预览仍为 `state=ready`、候选
`faa`/Build `f55ea997-2caf-4af9-95a3-16c3f2415e5e`，上述两个 `certificateNotAfter` 时间、CA/数据/
route/connector/host 进程均未更改；7 天是固定有效期而非自动续期，未为文档更新执行浏览器或网络 smoke。
公网预览已经真实公网 DNS/TLS 三 RP/KC 旅程验收，HTTP 预览已真实本地核心旅程验收；这些证据不把旧入口
当作健康回退，也不替代新的完整发布/生产部署验收。私有的 owner、停止/同新目标重启脚本、合成账号/OTP
与本地回执留在任务私有目录，不进入 tracked 或 PR；不得在文档/日志中公开。

旧入口的专用 connector/adapter 已先退役；被替代旧 allocation 的 DB/卷、CA/材料、日志和原始 receipt 均保留。
历史官方 `preview-tunnel.mjs stop` 失败事实继续作为历史保留：old 18290 缺少原注册凭证 provenance；
old af37 的 owner worktree 与 allocation source 的 browser helper pin 不一致；未发布 e4 临时 allocation 的
过期 fixture IdP operator TLS 校验失败并留下 failed normal stop seal。这些记录没有被删除或重写，
新的 `retire-stop` 也不是 normal-stop/TLS/realm 修复，不声称 logical restore。

**较早一轮的处置快照（历史保留，不覆盖本页 2026-12-21 记录）**：
- old af37：instance `6228ae1b-e611-4678-bc70-ba1345a67958` / allocation
  `6a3f0e6c-0db5-428b-a467-a886b08c9f34`，已由 clean driver `d3dc2489...` 的官方 `retire-stop`
  一次完成 retired-stopped（operation `d341942c-ab9b-4642-bc27-4fd40a7d4d4a`）；15 个精确容器全部停止
  （14 个 exit0 + idp exit143，无 OOM），7 个网络、slot `31604`、DB/data/material/credential/audit/seal
  保留；既有 preflight 只追加 commands 审计（原 register/start 条目保留），lifecycle/materials/
  runtimeSources/config 原 SHA 未变；`realmProof=not-observed`、`postStopLogicalRestoreVerified=false`。
- e4 temporary：instance `05a5a0c7-f35f-4c3e-8c3c-06728ad9071d` / allocation
  `a68e24d5-673f-4273-9f9c-18360a72f028`，同一官方 `retire-stop` 一次完成 retired-stopped（operation
  `5217460e-f48d-4e27-8162-8b4842db3053`）；15 个容器全部停止（14 个 exit0 + idp exit143，无 OOM），
  7 个网络、slot `31605`、DB/data/material/credential/audit/seal 保留；原 failed `lifecycle.stop`
  （`19742bb3-364e-4c2c-9466-a929ea68cb40`、lifecycle SHA `0cb1f109...`）逐字节保留，未伪造 normal-stop
  完成；commands 仅 append-only 追加，原材料/配置 SHA 未变；`realmProof=not-observed`、
  `postStopLogicalRestoreVerified=false`。
- old 18290：instance `d365337a-003a-4c83-97ef-613ef50f5592` / allocation
  `f2014992-4f67-4a32-b32f-2d45efe684b1` 仍因缺少 original registration provenance 明确排除，本轮未再次
  调用 stop/retire 尝试（历史官方 stop 失败记录保留），也不追认当前 credential；其旧容器与数据保留。它不等于当前 HTTP 18290 replacement
  （faa7d 新 root / instance `e0b4fee5-239b-48dd-8424-59eda1dd0514`，见上节）。
- 新建 retire 测试专用 allocation（14 容器/7 网络/slot `34101`）是明确有意 retained，不冒 cleanup0；
  所有 protected preview、private OIDC 与共享服务均不清理。遇到官方 guard 拒绝时仍只能记录确切边界并
  保留数据/证据，不得用手改 labels、关闭 TLS、强停或 destroy/rm 绕过。

**本次集成准备时的仓库/运行版本快照**：PR #72（AC60）已合入 main，当时 main merge commit 为
`cc27488e1de5693083071dba084b0bf127ca3e51`，tree `19fc2c56ec4d5b3061e0366ab6b5b042a2def071`
与已审 `a806` tree 相同；原候选本地验证/CI `50541985252` 记录保留，未为 merge commit 重跑验收/构建，
当时两个 owned 预览仍绑定候选 `faa`/Build `f55ea997...`。AC60 已合入边界为标准 HTTPS/next-request
introspection，不扩大 P4/restricted P6/AC61/backchannel/≤10s。PR #71 文档 head `23e57e6a...`
（docs CI `50566182398` 通过）已作为本集成祖先纳入；PR #73 在本集成准备时为存续候选，集成已验收
retire 源 `d3dc2489...` 与文档 23e 内容，实际新候选 HEAD/CI 另记，不能把旧 d3 绿挪用为新 HEAD。
候选 `retire-stop` 是独立窄维护动作（私有 journal 权威、历史 provenance/helper 校验、非强制停止与
显式同 operation resume、终态保留 data/material/网络/slot/build，不支持 logical restore），不改变
normal stop/TLS/realm；实际后续合并状态、发布源与预览身份以对应 PR、发布 manifest 及运行 Source
身份为准，不得把本快照写成 main 已发布或已更新预览。

`status|routes|stop|recover|smoke|destroy --instance <id> --allocation <id>` 复用同一 manager；
`refresh` 还需 `--source <commit> --artifact <manifest>`，只兼容替换五个 execution 组件。
停止保留数据/凭据/CA/端口，恢复不 seed/轮换；pending refresh 只能显式
`recover --instance <id> --allocation <id> --operation <operation-id>` 核对原 journal 回旧。
不兼容 ledger/grants 需另行三库 offline plan，fixture/安全输入变化需新 allocation。
URL 配置、进程/静态身份与显式本地 login/context smoke 分开，均不代表 Agent 已准入或
业务健康；OIDC smoke 沿原显式 browser suite，不降为本地登录。未批准公网 route 固定
`not-configured`，不自动改 DNS/hosts/信任；演示凭据仅从返回的私有 config 路径显式读取。

`retire-stop --instance <id> --allocation <id> [--operation <id>]` 是独立的窄退役动作，不改变
普通 `stop|recover|refresh|destroy` 合同，也不替代 destroy/GC。它只接受本版建立、owner/全 ID/
recipe/labels/mount/原目录与原始材料/注册 provenance 仍可核对的 exact owned 运行 topology；旧环境
缺少原始注册或 helper 原件/recipe 时 fail closed，不补造恢复证明，不修改原 worktree 或证书/材料。
退役动作不要求 live IdP/TLS：`realmProof` 固定 `not-observed`，不会写 realm 退场证明；初始 preflight
保存真实数据库 cluster/OID/ledger/grants、容器/挂载/目录/文件 SHA 与原始凭据证明，完成后只声明
exact 容器已观察停止以及网络/挂载/数据/材料/凭据/目录保留，明确不声称行级逻辑恢复。
停止使用 Docker `stop --time -1`（负超时=不强制终结）并对本地 CLI 等待设有限边界；不会 fallback 到
容器 kill/`docker kill`/正超时，取消只结束等待并记录 `retirement-pending`，CLI 非成功返回且必须用同一
`--operation` 显式 resume。私有 `private/tunnel/retirement.json` 是原子写入的唯一权威事实；descriptor
中的 retirement 只是有限投影，投影未写/停顿也由原 instance/registry lock 下的 journal 检查拒绝普通
mutator、slot 复用与 build GC。部分停止/重复 resume 对账已停止项且不重查已停 PG 的 SQL/PID；完成 receipt
或 journal 写入失败不会被当成成功。旧 `oldaf37` 类 role-specific helper 仅接受原 source manifest/
原 material receipt/原 preflight/staged recipe 的严格 path/owner/bytes/mode 绑定（原始 source mode 或
公开 staged 0644），任何缺失/漂移/挂载替换均拒绝。退役后 allocation 仍占用原 slot 并保留数据；正常接口
的后续恢复不支持，新 allocation 不得复用旧 slot 或收养旧数据。`status|routes` 对存在 journal 的
allocation 只读投影 journal 的顶层 state/status/readiness/nextAction/operation（不写 descriptor、不
伪造 readiness/smoke 证明）：未完成时给出可直接执行的同 instance/allocation/operation 显式 resume
命令，完成时给出 retained `retired-stopped` 状态，不回退到旧 `ready`/smoke 建议。
