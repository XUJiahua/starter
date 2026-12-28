# 可选隧道

普通应用使用平台在线配置的泛域名。下文还保留了受审入口目录、共享示例和
[012 交付计划](../../plans/012-tunnel-product-delivery.md)的验收记录。
共享示例有独立的信任和登录协议，普通应用无需准备该示例。

本页说明用户使用、应用接入与部署运维。实际使用前须核对当前 Source 的完整验收与审查证据；
不能仅凭本页或历史 Source 的通过结果部署。独立验收状态见
[合同](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-starter-tunnel-module.md) 与 [账本](../../plans/009-LEDGER.md)。
高级模块接入流程见 [advanced-modules](advanced-modules.md)。

控制台、应用网关与内网上游是不同边界。公网 Origin/Host 由已验证后缀和
服务端分配的地址确定。网关校验精确 Host、应用版本和实时授权，不能由请求 Forwarded/X-Forwarded-* 选择。
内网上游可使用 HTTP 或 HTTPS；HTTPS 按其固定目标名以系统信任库验证证书。转发的
HTTP Host 与 Origin 保持应用的公网地址，让目标的回调及 CSRF 校验按部署公网 base 工作。
Cookie 按 hostname 隔离，换端口不构成隔离；中控与应用不能共用 hostname。

## 功能与部署关系

隧道让获授权用户从统一公网入口访问指定内网 HTTP/HTTPS 应用。
内网 Agent 主动建立到中控的 WSS 通道，应用请求经中控和 Agent 到达目标；
内网无需为此开放公网入站端口。Agent 本机规则只允许已批准的 CIDR、host 和 ports，
中控保存一个目标地址不会自动扩大 Agent 的本机访问范围。

- **中控**：由平台管理员启用隧道的 `starterd`，管理站点、设备、应用及访问授权，并承载应用网关。
- **站点与 Agent**：站点表示一处获批准的内网接入。当前每站点只允许一个未删除 Agent，
  一个站点可有多个应用；内网只需独立 `starteredge`，无需另装数据库、Vue 或中控。
- **目标应用**：已有的内部网站、管理后台或 HTTP API，可以继续运行原有程序，
  无需安装 Starter、改用本仓库框架或由生成器重新生成。接入前仍需检查下文的认证与公网 base 适配。

核心隧道支持主线本地账号与 opaque 会话，不依赖 Keycloak。
需要企业统一登录时，可按主线 local/oidc/mixed 与提供方能力配置 OIDC。
验收中的“独立 Starter A/B”只是目标应用示例，用来检验独立身份、数据库与真实业务操作；
“传输诊断 A/B”是普通 HTTP 服务。两者都不是要求用户部署的业务应用模板。
本模块面向 HTTP/HTTPS、WS/SSE 和流式请求，不提供通用 VPN、SSH 或数据库端口代理。

## 哪一段需要 HTTPS

人工持续 Demo 的简化架构、版本化图和部署入口见
[HTTP 内网应用 Demo](tunnel-http-demo.md)：Cloudflare 公网 HTTPS/WSS、同机
HTTP/WS 后端、HTTP 目标和独立 PG Unix socket；不原地修改已有 allocation 的证书、数据或生命周期。

| 连接段 | 当前要求 |
| --- | --- |
| 浏览器 → 中控控制台/API 公网入口 | HTTPS；可由可信网关/负载均衡终结 TLS |
| 浏览器 → 应用公网入口 | HTTPS；由中控应用网关提供访问入口，hostname 与控制台分离 |
| Agent → 中控 | Agent 主动建立 WSS，正常校验证书与中控名称 |
| Agent → 内网应用 | HTTP，或使用公网受信证书的 HTTPS |

例如，用户打开 `https://workorders-0123456789abcdef.apps.example.net`，内网目标可以仍是
`http://app.internal:8080`。公网 HTTPS 不要求内网应用安装证书；WSS 保护中控至
Agent 的传输，Agent 至 HTTP 目标这一段仍是明文，应放在本机或适当受保护的内网。
需要保护这一段时选用 HTTPS，目标须出示公网受信 CA 签发的证书；Starter 只使用系统信任库，不提供 CA 文件配置。

普通 Starter 页面开发预览可以使用 HTTP；完整隧道预览仍需 HTTPS，包含入口 URL
校验和 Secure 网关/目标 Cookie。仅把入口换成 HTTP 不能完成真实“打开应用”流程。
中控证书须被浏览器和 Agent 所在系统的信任库认可；Agent 不提供单独 CA 配置。
不能把测试用的跳过校验做法写入生产配置。

## 从接入到日常使用

### 1. 部署人员准备入口

使用[完整发布包](#独立-agent-与发布配置)，按常规流程执行一次离线迁移和
`runtime-grants.sql`。中控公网地址取自 `STARTER_PUBLIC_URL`。例如控制台使用
`https://console.example.com`，为 `*.apps.example.net` 准备 DNS、受信任的泛域名
TLS 证书和指向同一 `starterd` 的入口路由。保留原始 Host，外部使用标准 HTTPS 443。
代理需支持 WSS、流式响应和长连接，不能把应用域名重定向到控制台。
新增应用沿用该泛域名，无需改 DNS、证书、配置文件或重启服务。

#### 由平台管理员启用

1. 内置平台管理员进入“平台 → 模块”，填写应用域名后缀，例如 `apps.example.net`。
   不含协议、星号、端口、路径或末尾的点。填写变更原因，点击“保存并自检”。
   后缀与控制台必须使用不同的可注册域名。保留应用期间锁定后缀，防止已有回调、
   设备授权和用户会话换址。停用且没有存量应用时才可更换。受审入口目录与泛域名互斥。
2. 服务端对新随机主机做绝对 DNS 查询，拒绝包含内网、回环或特殊用途地址的整组结果，
   仅对固定 IP 的 443 端口建立校验证书和主机名的 TLS 连接。请求固定路径
   `/.well-known/starter-tunnel-check`，不带用户凭据，不跟随跳转。仅当前进程在检查期间
   可对完全匹配的 GET 返回一次独立随机值。自检最长 6 秒，不占用治理写锁。
   这是服务端回访，不能证明所有用户所在网络或全部 DNS 后端都可达。

   | 检查停在哪一步 | 排查方式 |
   | --- | --- |
   | DNS | 核对泛解析和所有 A/AAAA 记录，移除非公网地址，等待传播后重新自检。 |
   | TLS | 检查证书有效期、信任链及泛域名覆盖范围。 |
   | 入口路由 | 核对 443 端口、原始 Host 和路径，关闭重定向及拦截挑战的登录页。 |
   | 当前实例 | 检查反向代理目标是否为当前进程，禁止缓存挑战响应。 |

3. 四项通过后，确认启用。未通过也可保存设置并重试；本地 HTTP 只记录无法验证。
   如须先整理记录，显式确认“仅启用管理”。该模式只开放站点、设备和应用管理，
   没有网关、Agent 注册或连接、探测和健康任务。需先停用、重新自检并通过，再确认开放访问。
   自检结果与启用模式独立保存。缺少正式 Agent 构建标识时，即使自检通过，也只能
   管理记录。更换镜像或重启不会自动开放访问。切换到有权限的租户空间即可接入应用。

首次安装默认停用，不创建 worker、broker 或设备连接。控制台只接受配置的 authority，
未知 Host 返回 404。启停立即生效，停用会断开活动连接，保留业务记录。
`starter_platform_modules` 使用同一版本保护后缀、自检和启停。重启恢复已保存的决定；
控制台地址改变、制品损坏或受审目录不符时网关保持关闭。平台管理员可停用、排除故障
后重试。备份恢复的离线信任重置会停用泛域名入口并清除验证结果。
同一安装只能有一个进程持有隧道连接。默认由单个中控进程持有，也可在 PostgreSQL 上采用
[独立网关](production-delivery.md#可选的独立网关)。共享入口仍需单进程。

查看使用 `platform.modules.read`，保存、自检和切换还需 `platform.modules.manage`。
每次提交重查权限和版本，平台审计分别记录 `module.domain`、`module.enable` 和
`module.disable`。平台权限不授予任何租户数据范围。

停机期间可使用 operator DSN 预填后缀。离线命令不能伪造网络检查结果，启用公网前
必须通过在线自检。已验证且未改变的配置可以离线启停，进程下次启动生效。

```sh
starterctl tunnel-domain -suffix apps.example.net
# 完成在线验证后，以下命令可在后续停机维护时使用
starterctl module-disable -module tunnel -reason "maintenance"
starterctl module-enable -module tunnel -reason "resume"
```

### 2. 租户授权人员分配权限

用户先有启用账号与当前租户成员关系，再按主线逐键角色授予动作和 own/tenant 范围。
以下是职责划分示例，不是新增内置角色或自动授权：

| 职责 | 需要明确授予的动作 |
| --- | --- |
| 查看站点与资源 | `tunnel.sites.read`，以及相应的 `tunnel.agents.read`、`tunnel.applications.read` |
| 维护站点、设备、应用 | 相应资源的 read/create/update/delete；创建与父站点检查仍按服务规则执行 |
| 生成注册码、轮换或撤销凭据 | 设备/站点读取依赖及独立 `tunnel.agents.credential` |
| 探测目标 | 应用/站点读取依赖及独立 `tunnel.applications.probe` |
| 打开应用 | 应用/站点读取依赖及独立 `tunnel.applications.connect` |

只读不自动包含凭据、探测或连接权限，管理权限也不自动代替 connect。
平台管理员没有租户业务绕过；own/tenant 范围与所有动作依赖通过同一授权 Decision 求交。

### 3. 维护人员创建站点、设备和应用

登录控制台，在顶栏“当前空间”选择租户，进入“边缘隧道”：

1. 点击“新建站点”，填写可识别的名称，例如“上海办公室”。
2. 进入站点详情，点击“新建设备”，为该站点的 Agent 命名。
3. 点击“新建应用”，填写名称和目标，例如 `http://app.internal:8080`。目标必须满足
   Agent 本机批准的 CIDR、host 和端口。也可直接从“接入内网应用”一次创建所需资源。
   地址前缀留空时按名称生成，中文转为拼音。可在创建时指定 1–46 位小写 ASCII 字母、
   数字和连字符，首尾不能是连字符。拒绝 `xn--` 前缀和 `www`、`api`、`console`、
   `admin` 等保留名称。服务端在可读前缀后附加 16 位随机十六进制标识，形成
   `<前缀>-<标识>.<后缀>`。名称在整个部署内唯一。改名不换址，删除后可读前缀冷却
   7 天，之后复用仍分配全新主机名，旧链接和旧浏览器存储不会转给新应用。
   当前不提供逐应用自定义域名、存量应用批量换址、路径前缀代理或多副本同步。

站点、设备和应用的启停是各自的状态；保存成功不等于设备已连接或目标已可达。
编辑、删除及凭据操作使用当前版本，遇到版本冲突先“刷新详情”，不要重复提交旧表单。

### 4. 运维人员注册并运行 Agent

1. 完成下载校验、系统证书信任和主机 ACL 审批。选择前台运行或已安装并停止的 systemd 实例。
   站点和设备都要启用。中控的 HTTPS 地址由 `STARTER_PUBLIC_URL` 决定。
2. 在接入向导或站点的设备卡片点击「生成注册码」。已有凭据时先停止旧进程，再确认「轮换注册」。
   **确认轮换会立即废止旧凭据、旧码并断开原连接**。授权人员与主机运维可以分工。
3. 选择运行方式，复制页面上的一行命令，在目标 Linux 主机执行。先核对终端显示的设备 ID 和
   HTTPS 地址。出现隐藏输入提示后，再复制两分钟内有效的一次性注册码，粘贴并回车。
   浏览器无法复制时可手动复制已选中的内容。只通过获准的私密渠道交接注册码。
4. 主机确认保存成功后，在网页「关闭并清除」，自行清理系统剪贴板。另行启动 Agent，
   刷新连接状态。连接待验证时由有权人员执行「指定验证并准入」，最后由有连接权限的用户打开应用。

注册码用完、过期或关闭弹窗后无法取回。关闭只清除当前页面，不撤销已签发的码。
需要使泄露的码失效时应立即撤销或轮换凭据。结果不明时先「核对注册记录」并检查本机代次。
服务器已登记只说明服务器已提交。本机保存、进程运行、WSS 在线、准入和目标健康要分别核实。

### 5. 业务用户打开应用

登录控制台，选择获授权的空间和站点，点击相应应用的“打开应用”。
系统检查独立 connect 权限后，以短期、绑定当前会话/应用/host 的入口票据打开新窗口。
浏览器需允许本站打开该窗口；不要把入口 URL 当作长期书签或分享给他人。
目标有自己的登录时，用户继续完成目标登录。控制台会话、网关访问会话和目标业务会话独立。

### 6. 日常停用、轮换与故障处理

登记和启动前请核对站点与设备是否都已启用。任一停用时，向导隐藏启动命令，弹窗核对后清除注册码。
请由具备相应更新权限的人员在站点列表编辑并启用站点，或在站点详情编辑并启用设备，再重新读取配置。停用站点会断开连接，保留有效凭据。
停用设备会撤销原凭据和未使用的注册码，重新启用后需重新注册。

维护人员可按授权停用站点/设备/应用、撤销设备凭据，或按当前版本重新签发注册码。
先停 Agent，核对设备和本机状态，再轮换并在同一路径重新注册。核对凭据代次后单独启动并验证。
本地成员/角色/账号与会话变化由实时授权和租约检查处理；远端 IdP 撤权时效见
[主线身份与撤权时效](#主线身份与撤权时效)，不对所有提供方承诺统一10秒。

| 现象 | 首先检查 |
| --- | --- |
| 看不到站点/按钮或返回403 | 当前空间、启用成员、所需 read/动作键与 own/tenant 范围；不要靠隐藏按钮判断服务端权限 |
| Agent 离线 | Agent 进程、中控 WSS 路由/证书、当前凭据是否已撤销或换代 |
| Agent 在线但目标不可达 | 内网服务监听、DNS、Agent 本机规则、目标端口与 HTTPS 证书是否公网受信、名称匹配 |
| 新窗口被阻止 | 浏览器是否允许本站弹窗；从控制台重新发起获授权访问 |
| 入口失效或要求重新登录 | 控制台会话/账号/权限和一次性票据状态；重新登录后从应用入口发起 |
| 创建/注册结果不明 | 先刷新并核对实际状态；注册按明确轮换流程恢复，不自动重放写入 |

## 目标应用与独立登录

目标应用自行决定业务身份与权限。中控 connect 只授予到指定应用的访问通道，
不把控制台账号变成目标管理员，也不注入可信 tenant/owner/subject。
网关过滤 `Authorization`、`x-token` 及身份提示头，过滤控制面/网关保留 Cookie；
允许的目标 Cookie 按应用 hostname 隔离，返回的 Cookie 去除 Domain 并加上 Secure。

因此，不能假定任意已有应用无需适配。仅依赖被过滤的 Authorization/Bearer、Basic
或 x-token 头认证的目标，当前不能直接透传该认证方式；需先确认合适的独立目标认证方案。
当前 Starter 的本地登录是 header-only opaque 会话，作为隧道目标时不能假定它的
x-token 会穿过网关。边缘 Starter 的独立 OIDC/Cookie 登录有单独验收，但 OIDC
和 Keycloak 都不是所有目标应用的要求，也不能为消除这个限制而放通控制面身份头。

使用 Cookie/OIDC 的目标仍需把公网 base、绝对重定向、callback 和 Origin/CSRF 配置为
批准的应用公网地址。若目标也是 Starter，它有自己的数据库、账号/租户/角色和提供方
配置；中控与目标使用独立 client 与精确回调。具体部署设置见 [OIDC](oidc.md)。

## 登录 Cookie

控制台与边缘 Starter 使用同一套固定的登录 Cookie 名（`__Host-starter_oidc`、
`__Host-starter_oidc_flow`）；网关使用独立保留名 `__Host-starter_gateway`，并在转发前
剥离、拒绝上游覆盖。网关删除上游 Set-Cookie 的 Domain 并强制 Secure，使响应设置的
Cookie 仅发送给当前应用主机。换端口不能隔离 Cookie。此处理无法阻止应用中的
JavaScript 自行写入父域 Cookie。仅将互相信任的应用放在同一后缀下，敏感 Cookie
建议使用 `__Host-` 前缀。启停模块不会改变控制台登录 Cookie。

## 独立 Agent 与发布配置

发布目录含 `starteredge`、`starteredge-version.json`、`SHA256SUMS`、
`tunnel.json`、`tunnel-edge.example.json`、统一的 `runtime-grants.sql`、第三方许可与补丁清单。
Agent 不要求安装中控、数据库或 Vue。先在受信 clean SHA 源码 checkout 以只读方式核对
整包清单，再对已验证 release 运行以下离线命令：

```sh
# 在受信 clean 候选源码 checkout；只读校验 manifest/Source/文件 SHA 与模式，不写源码或 release
node scripts/verify-artifact.mjs --source "$(git rev-parse HEAD)" /absolute/release/manifest.json
# 以下均为整包校验通过的 release 内二进制；不连接 DB/网络，不修改文件
/absolute/release/starterctl advanced-check -manifest /absolute/release/tunnel.json
/absolute/release/starteredge version
```

`starterctl advanced-check` 校验已编译高级模块声明 `starter-advanced/v1`
（`tunnel.json`），不是发布清单 `manifest.json`；`starteredge version` 的
revision、sourceHash、buildId、平台与 protocol/capability 须与
`manifest.json`/`starteredge-artifact.json` 一致。`verify-artifact.mjs` 是受信源码
checkout 中的离线预检工具（不加 `--restore-modes`/`--repo` 时只读），不是独立 release
的运行前置；release 启动仍须已完成的离线迁移/grants、配置、证书与密钥引用。

1. 控制台使用 `STARTER_PUBLIC_URL`，按[在线启用步骤](#由平台管理员启用)配置泛域名。
   设备独立凭据不使用用户 token。
2. 中控采用主线 local/mixed/oidc 身份治理：OIDC 提供方由在线检测及保存流程配置，
   使用与边缘独立的 client、公网 callback、数据库、provider-secret/session vault key。
   JIT 只创建裸账号，租户成员和逐 key 的 own/tenant 角色须显式治理；没有 Manager/profile
   或旧 membership 数据范围兼容。网关只保留可信内部 session hash，不保存原 token。
   隧道表已纳入主迁移和统一的最小运行授权，无独立安装步骤。
3. 在中控创建站点、设备和应用。优先用向导下载非秘密配置。`tunnel-edge.example.json`
   仅展示字段，使用时须将 `agentId`、凭据路径中的 UUID 和 ACL 替换为真实批准值。
   `controlURL` 必须等于当前中控规范 HTTPS origin，包括非默认端口，不含路径和尾斜杠。
   本机配置由 root 或运行用户所有，禁止组及其他用户写入。核对系统信任库、主机名和时间。
4. 前台运行时，将配置放到当前运行用户的 `~/.config/starteredge/AGENT_UUID/edge.json`。
   如设置 `XDG_CONFIG_HOME`，则用它代替 `~/.config`。把 `credentialFile` 改为该用户
   私有目录中的绝对路径，先创建这个目录并设为 `0700`。以下示例的 UUID 与地址由网页填好。
   先在已校验的发布目录运行第一行，按终端提示输入注册码，确认保存后单独运行第二行。

   ```sh
   ./starteredge register -instance AGENT_UUID -control-origin 'https://console.example.com'
   ./starteredge run -instance AGENT_UUID
   ```

   自选配置路径时，两条命令均可追加 `-config /absolute/edge.json`。仅在受控自动化中
   显式向注册命令追加 `-code-stdin`，通过私有管道交付一行注册码并关闭写端。
   不能使用普通文件重定向，也不要把码放进命令参数、环境变量、URL、配置、日志或截图。
5. 运行凭据为 `0600` 普通文件。注册和轮换在同一私有目录内原子发布。已有凭据仅在
   设备与中控地址相同、新代次更高且旧 Agent 已停止时允许替换。链接、未知内容、权限异常
   或其他实例的文件都会阻止注册。中断后先核对登记状态与正式文件，勿直接采用临时文件。
   Agent 主动出站，不开放公网入站。
6. 目标应用继续运行原程序，不要求另装 Starter。若目标也是使用 OIDC 的 Starter，
   使用自己的数据库、OIDC client、准确公网回调/Origin 与精确 issuer/sub 身份治理。
   默认 JIT 只创建裸账号；中控 connect 不授边缘业务权限，不按 email/username 或外部 role 自动绑定。

`Dockerfile.edge` 可在同一发布目录构建独立 scratch 镜像；配置与凭据由
只读/可写的精确挂载提供。Agent 需要到中控的 WSS 出站路由及到批准内网目标的路由；
仅选择 OIDC 的中控或目标应用另需各自到提供方的路由，Agent 本身不登录 IdP。
不能用任意 IdP 反代补足网络前提。所有应用流量由中控解密并转发，部署者须信任中控并按冻结预算验收容量。

### 中控下发的访问范围

中控与 Agent 需使用本版批准的构建及 `starter-edge-admission/2` 能力，旧凭据和旧注册文件无法使用。
WSS 升级的 `101` 响应必须保留单个 `X-Starter-Edge-Target-Scope` 头以及协议和 ACK 头。
单个范围头上限为 4096 字节，反向代理应为完整响应头留出额外空间。中控读取当前站点
启用的应用，按有效 host 和端口生成去重摘要，绑定设备、代次、站点安全修订和本次连接 nonce。
站点最多保存 32 个未删除的应用。没有启用目标时可以建立管理连接，但不能向任何目标拨号。

Agent 先核对本次范围，再执行本机 host、CIDR、端口与 DNS 校验。中控授权不能扩大本机 ACL。
同目标的多个应用共享拨号端点，应用访问仍按每个应用和用户分别授权。变更目标地址或启停目标
会使原范围失效并中断活动流。等待 Agent 重连，再对整站启用目标发起验证。
只更新显示名称不改变范围。范围丢失、重复、绑定失配或无效时应检查代理和构建版本。

### 注册前的本机预检

`starteredge diagnose` 读取本机配置，不读取或创建运行凭据，因此尚未注册、控制面离线时
也能检查一个明确的内网目标。先准备本机批准的 host/CIDR/port 规则；这个命令不会替你
扩大 ACL、修改 DNS 或注册设备：

```sh
starteredge diagnose -config /etc/starteredge/edge.json -target http://app.internal:8080
# HTTPS 目标以系统信任库验证。
starteredge diagnose -config /etc/starteredge/edge.json -target https://app.internal:8443
# 不给 target 时，只预检中控 TLS 及受保护 WSS 路由的匿名响应。
starteredge diagnose -config /etc/starteredge/edge.json
```

输出固定 `starter-edge-diagnostic/v1` JSON，含本次本机生成的关联 ID、阶段、有限 code、
nextAction 和静态建议。默认不含内网地址、路径、原异常、响应正文或秘密；本地操作者
显式 `-details` 才包含最多8个 DNS 答案，含详情的输出应仅保存在其私有文件中。
控制端只接受规范 HTTPS origin。`starterd` 可在受信入口后提供 HTTP，
Agent 通过该入口的 HTTPS 和 WSS 连接中控。目标可使用 HTTP 或 HTTPS origin。
两类地址均不得包含任意路径。默认输出 `online:null`、`healthy:null`，
预检成功后仍需核对注册、准入与应用健康。

目标预检使用与 Agent 转发同一 DNS/ACL 判定，任何混合允许/禁止答案都在拨号前拒绝；
用批准的同一解析集 pin socket，不再解析第二次。总截止5秒、响应头最多8193字节、不带
Cookie/Authorization、不跟随重定向、不使用环境代理。HTTPS 正常验证 CA 与 hostname。
目标返回401/503仍可为 `target_reachable`，只有 HTTP 可达，不能据此宣称业务登录成功。
无目标的预检返回 `control_authentication_required` 时，仅表示 TLS 正常且该路由要求认证，
**尚未完成已认证 WSS 握手**；继续按注册、运行服务和控制台设备状态核对真实上线。

注册命令的有限输出用于判断失败阶段。机器交换只发起一次，不跟随重定向。
若交换尚未开始，修正实例、配置、终端或目录问题后再操作。若已开始交换但响应不明，
先从网页核对当前代次和登记状态，再从主机核对凭据。若当前代次已经存储，可继续启动。
服务端已登记但凭据丢失或写入失败时，先停机再显式轮换。禁止盲目重试原注册。
本机预检不授予在线诊断或访问权限。

## 固定准入预算

声明中的 `pendingRequests:16` 是预准入等待请求名额，`admissionMilliseconds:2000`
是从网关 handler 到达开始的默认单次绝对截止。可信部署配置可显式设置
`STARTER_GATEWAY_ADMISSION_MS` 整数2000..5000；留空保留默认，越界启动拒绝。
机器合同1.1.0另声明 `maxAdmissionMilliseconds:5000`。客户端、header、provider和租户
不能选择或增加预算。这不是监听层总 TCP 连接保证。保留 global16 已准入请求、edge8
活跃转发流与 pending16 等待名额；全局等待、chooser/cancel、边缘等待、初次认证与
watcher 后的 live fence 共用一个绝对截止，不能为各阶段重置预算。
每次初始lease授权及续验仍独立最多2秒，续验周期/租约上限不变；较长准入可与续验
重叠，任何失败均取消并join，不能据总预算5000声称单次IdP可以耗时5秒。
满额、超时或取消在拨号前拒绝，
不预读 body，不另建队列 goroutine。拒绝慢 body 时中止读取，避免 HTTP 隐式 drain
留住已退出记账的 handler。停止时取消并 join 等待者；活跃会话继续使用独立授权租约。
这些名额的 header/socket/handler 内存和 workers 纳入原 RSS/worker 预算。
准入截止不是时延通过线；仍须实测新增HTTP p95<=100ms、双边缘冷启动/长流/上传及饱和。

## 有限资源观测

Unix/Linux Agent 的显式 `run` 命令接收 operator 对本 Agent 进程发送的 SIGUSR1，
输出单条 `status:resources` 的时间与当前 Go goroutine 数；不输出配置、身份、
凭据或栈。仅有一个容量1的合并信号队列与退出时 join 的 status worker，计入
原 worker 预算；register/version 不启动它。非 Unix 平台此信号观测未支持。
中控沿原 observe-token 保护的 metrics 提供 `starter_go_goroutines`。这些数是
采样观测，不能代替 worker/连接 Close 验证或冒称连续峰值。

## 恢复目标的显式信任隔离

先将备份恢复到独立、停机的本部署目标，核 schema/checksum 与完整行摘要，
再操作该目标的 operator DSN。不得启动恢复的中控 HTTP/worker 后才清旧信任。

```sh
# DSN 由目标部署的私有 secret 环境提供；该命令作用于本部署所有租户。
starterctl tunnel-restore-reset -driver pgsql -ack-stopped
```

这与会话重置的 `identity-sessions-reset` 是不同命令。恢复命令在同一事务
失效全部本地/password_change/OIDC session、pending login/link flow、
provider check、全部 launch/gateway session、未删除
设备的运行凭据和注册材料，递增设备 generation/version，写三类审计。
只输出行数与审计 ID；任何子步骤、计数溢出或审计失败均回滚。站点、应用、
设备 ID、tenant/owner、目标与启停标记保留；不改 schema/default grants，
不在启动/HTTP 自动执行，不接受 tenant/subject 等容易误解为范围的额外参数。

不再采用本地 JWT 或依赖换签名 key 隔离旧会话。必须保留 provider-secret vault key 的
可解密性；如独立轮换，按主线受控迁移流程重新加密，不能盲换 key 破坏提供方配置。
数据库备份不能推断备份点之后的账号、外部身份、角色和成员撤权；启用前按独立批准的
最新账号/授权计划核对这些状态，不按邮箱或 IdP 角色自动补绑定。恢复命令不结束
IdP 的全局 SSO，也不代替该核对。

核对成功后再配置、启用新中控；旧设备文件不能重连。每个设备须经有独立
credential 权限的用户读取新版本，按恢复后的身份、代次和中控地址准备主机，显式轮换并重新注册。恢复库若与原主机代次冲突，使用新的空私有目录或新主机，严禁降低代次检查。
停用模块保留业务表/拓扑；重新启用仍需显式配置、离线 grants 和正常证书验证。
`-ack-stopped` 是停机事实声明，不是进程发现或网络与数据库原子性的保证。

### 独立恢复演练门禁

```sh
node scripts/verify-tunnel-restore.mjs --artifact /absolute/release/manifest.json
```

此门禁沿用 Environment 的原 Dataset 分配、身份核验和 finally 清理，创建两个
全新且独立的 PostgreSQL 容器；不使用 race/minimum 库。先逐表核整库摘要和
迁移 checksum，再执行实际 release `starterctl tunnel-restore-reset`。
恢复 oracle 使用受控签名 OIDC provider 检验标准/中控两种 session、flow 与
可信 handle 的旧值拒绝；它不是新增真实 Keycloak 验收。实际 release starterd
另验证旧 opaque 本地会话401、新批准本地会话200、默认关闭无机器入口且数据
保留；显式重新批准后真 TLS/WSS 注册与 HTTP 访问仍可运行。真实 Keycloak、
两个隔离边缘、容量及完整 required CI 分别报告，不能互相替代。

原始 dump、私有 context、批准清单与日志只留在任务私有目录；普通 CI 制品只
包含白名单结构化摘要。`testExit`、产品断言和逐资源 cleanup 状态独立，不用
清理成功掩盖产品失败。CI 同时保留 push 与 PR 两个事件的必需运行，不主动
取消尚未完成的旧运行。

## 主线身份与撤权时效

人类 API 和网关可信内部引用调用同一 canonical passwordauth/oidcauth 路径，保留
实时账号/提供方状态、introspection 或短会话 refresh/CAS。网关引用的固定外层截止
使用 session 的 absoluteExpiresAt，不把可续期的短 TTL 当成固定会话寿命。
本地账号、租户/成员、角色/分配和 provider 停用以及退出仍按原 live lease 检查及时生效。
支持 introspection 的提供方每次按主线验证；仅 refresh 的提供方可能直到短会话到期
续期时才观察远端撤权，不能对这类远端变更承诺10秒。失败或不确定续期按主线拒绝，
不回退旧身份。正式 Keycloak fixture 的 introspection 前提须由实际配置证明。

本轮基线包含主线0012/0013，隧道原 SQL 字节移到0014，0015显式清除并重建临时
网关信任记录以采用 opaque 会话类型，0016追加固定 OIDC profile 字段。旧身份数据库
不受兼容迁移支持；按主线新 lineage 使用全新可丢弃开发库，不对旧任务数据库自动改写。

## 应用优先接入保存（012 P1）

“边缘隧道 → 接入内网应用”可指定应用地址前缀、填写内网 origin 并选择
新/已有接入位置。保存会在一个事务创建应用和必要的站点/设备，不生成注册材料，
不证明设备在线/目标可达。以后从同一URL的非秘密请求标识或“最近保存的接入”继续。
保存响应未知时先核对原请求，不自动重发或另建ID；已保存配置可显式读取当前版本后
修改标题/目标。材料、探测、connect仍分别授权；共享事项应用有单独的离线批准步骤，受限认证不在此流程内。

以下目录计划仅适用于保留的受审入口和共享示例。普通泛域名部署跳过该流程。
默认 website-independent，原独立网站 hostname 唯一和每站点单 Agent 保留。
新0017只加表/nullable引用，不自动改旧应用。旧行须在停机窗口明确映射；映射保留
ID/tenant/owner/目标/启停，推进版本并清理相关旧入口/网关会话；失败事务回滚。

### 旧入口审批

旧版本升级先按[部署手册](production-delivery.md#旧版隧道入口复核)核对原范围。
[迁移 0028](../../server/internal/starter/migrate/sql/0028_tunnel_catalog_reapproval.sql) 停用已启用的目录入口和无泛域名后缀的已启用隧道模块。
存在这两类记录之一，或存在未删除且 slug 为空的应用时，写入一次 `module.catalog_reset` 平台审计。
清理票据和网关会话按应用的空 slug 匹配，包含已软删除的应用。
只有重新审批的精确 Host 才会参与恢复。私有目录文件示例如下，UUID 替换成实际值。

```json
{"consoleURL":"https://console.example.com","entries":[{"id":"00000000-0000-4000-8000-000000000001","publicHost":"issues.example.com"}],"mappings":[{"applicationId":"00000000-0000-4000-8000-000000000002","applicationVersion":1,"entryId":"00000000-0000-4000-8000-000000000001"}]}
```

每份目录最多批准 64 个入口和 256 项映射。停用行仍保留，历史与当前入口合计不超过
256 个，超限会在生成计划时拒绝。这个上限不适用于在线分配的泛域名应用。
只有空库或已全映射的库可省略mappings；所有live未映射旧应用必须显式列入，不能按标题猜测。
catalog是完整批准集合，省略已有入口会停用它并失效对应网关信任；同ID authority不可改，
禁用入口不能通过编辑旧应用换到未登记的 Host。运行时仅加载已审批且启用的行。

```sh
# 先备份、离线追加 migrate 并重授 runtime-grants.sql；DSN只由私有环境提供。
starterctl tunnel-entry-plan -driver pgsql -plan /private/entry-catalog.json
# 审阅返回的sha256/数量；停止本部署全部HTTP/worker后：
starterctl tunnel-entry-apply -driver pgsql -plan /private/entry-catalog.json \
  -plan-sha256 REVIEWED_SHA256 -ack-stopped
```

plan绑定规范catalog及实际入口/应用完整快照，数据库或文件变化须重新审阅；返回摘要、数量及已批准共享入口的 sharedEntryDigests，
不输出凭据/目标正文。apply有事务锁/审计；ack-stopped是操作员确认，不是自动进程发现。
HTTP最小角色只SELECT入口目录，不能INSERT/UPDATE/DELETE；setup可SELECT/INSERT/UPDATE，
不授DELETE。确认记录随业务引用保留（包括软删除），不按TTL忘记后重新执行原创建请求。
目录模式只允许数据库中已批准并启用的精确 Host，服从入口启停与版本绑定。

新增有限HTTP接口位于`/api/starter/tenants/:tenantID/tunnel`：

| 方法/路径 | 输入/结果 |
| --- | --- |
| GET domain | 当前后缀和 managementOnly 状态，需 sites.read |
| GET entries | 目录模式已批准入口 data 数组，需 sites/agents/applications.read 交集 |
| GET setups | limit 1–100、offset 0–100000；当前Decision scoped记录数组 |
| POST setups | requestId/title/targetURL，泛域名可填 slug，目录模式必填 entryId，两者互斥；已有siteId+parentVersion、agentId+agentVersion可选；不接owner/tenant/publicHost |
| GET setups/:id / setup-requests/:requestId | 查记录或确认本人的原创建请求，返回setup/site/agent/application/nextStep，无材料/凭据 |
| PATCH setups/:id | title/targetURL/version/applicationVersion；当前应用update与read交集，两个版本同时检查 |

新位置/设备分别额外检查原create键，复用对象检查ID/version/父scope；不扩大任何角色。
保持code/data/msg envelope、400非法DTO、401未登录、403无权、404不可见/删除、409版本或原请求内容冲突、
429容量、503不可用。独立credential/probe/connect不隐含。详见[首包记录](../../plans/012-P1-EXECUTION.md)。


## 指定连接准入与安装准备（012 P2）

保存后向导按下载与本机准备、注册上线、指定验证与访问三步进行。
制品下载需要 `agents.artifact`，签发、核对与撤销需要 `agents.credential`，
验证需要 `agents.verify` 及全部启用应用的 read/probe，访问还需 connect。
缺权时交接资源 ID，由有权同事完成相应步骤。已有owner新增key只用离线
`tunnel-owner-permission-plan/apply -tenant ...`，apply需ack-stopped及精确plan-sha256；
自定义角色不自动授予，已有较小range不扩大。

发布镜像自动读取 `/usr/share/starter/agent` 中的同批制品，解包运行时从 starterd 所在目录读取。HTTP 不能选择路径/
URL/版本。构造核实际平台/GoInfo/Source/Build/protocol/capability/SHA与唯一完整stamp，
冻结≤16MiB单份快照，最多2并发/15秒。ReleaseStamp只是兼容声明，信任来自受信manifest
和精确binary SHA。浏览器缺WebCrypto时要求本机核SHA，不伪称已校验。DNS目标不猜宽
CIDR，必须本机确认；单目标样例不能覆盖已有其他批准ACL。

先完成下载校验、ACL 与服务准备，再生成两分钟内有效的注册码。以下为 systemd 首次安装流程。

```bash
# 在私有目录中按向导核对本批次的架构、完整 SHA256 和配置 ACL。
# APPROVED_ARCH 和 APPROVED_SHA256 分别来自已审核的清单和 Agent 描述。
set -eu
case "$(uname -sm)" in
  'Linux x86_64') test "${APPROVED_ARCH:?}" = amd64 ;;
  'Linux aarch64') test "${APPROVED_ARCH:?}" = arm64 ;;
  *) exit 1 ;;
esac
test "$(dpkg --print-architecture)" = "$APPROVED_ARCH"
printf '%s  %s\n' "${APPROVED_SHA256:?}" ./starteredge | sha256sum --check -
chmod 0755 ./starteredge
# AGENT_UUID 来自向导，路径替换为已检查的实际绝对路径。
sudo ./starteredge service-install -instance AGENT_UUID -version 0 -config /absolute/prepared.json -binary-sha256 "$APPROVED_SHA256" -approve-local-acl
sudo ./starteredge service-status -instance AGENT_UUID
# 确认本机安装完成并已停止，执行页面复制的命令，按提示粘贴一次性注册码。
sudo ./starteredge service-register -instance AGENT_UUID -control-origin 'https://console.example.com'
# 确认注册结果，读取最新版本并替换 M 后再单独执行启动命令。
sudo ./starteredge service-status -instance AGENT_UUID
# sudo ./starteredge service-start -instance AGENT_UUID -version M
```

服务助手支持原生 Ubuntu 24.04 AMD64 和 ARM64。安装前需要 root、systemd 与当前
[发布包](production-delivery.md#原生发布包)架构一致。助手检查运行中 PID 1 的 ELF，
无法确认主机身份时拒绝操作。控制面和设备使用匹配的发布包，升级回退不跨架构。
固定UUID安装slot、专用低权UID、700状态目录与
600凭据。install只原子发布unit，不注册/启动；明确start启用此unit开机启动。普通同批
升级先stop并用status精确version安装，保留有效凭据、不轮换。uninstall停用并移除unit，
保留UID/slot/私有state；完整跨批升级回退矩阵由P3交付，保留slot不等于验证过回退。
Agent 以系统信任库验证中控，安装目录不含 CA 文件，配置摘要为 `starter-edge-config/2`
（control URL、规范化规则与隧道代理）。含旧 `caFile`/`control-ca.pem` 的安装没有升级路径，须重新安装。

用 `service-status` 核对当前安装 `version` 和本机凭据。`registration=stored` 时
`generation` 应与网页一致。`missing` 表示未找到文件，`unconfirmed` 表示无法安全确认，
需先查明文件、权限或所有权问题。注册不会自动启动，也不会借用网页版的设备版本启动服务。
新装及本版已升级布局均要求停止状态，且无未结束的切换、撤销或清理操作。升级进行中
先用 `service-upgrade-status` 核对下一步。完成操作后，按当前版本停止服务再注册。

```sh
sudo ./starteredge service-status -instance AGENT_UUID
sudo ./starteredge service-stop -instance AGENT_UUID -version N
# 在网页轮换后，执行当前实例的 service-register 命令。再次核对代次和安装版本后启动。
sudo ./starteredge service-status -instance AGENT_UUID
sudo ./starteredge service-start -instance AGENT_UUID -version N
```

已登记设备更换中控地址时，先停旧主机，在新地址对应的中控核对租户和设备。
前台使用新的私有目录与重新批准的配置。受保护的升级布局不支持原地改地址，
在另一台干净主机上为同一设备完成准备，再显式轮换、注册、启动和验证。
旧凭据不会发往新地址。旧主机保持停用，按原部署流程退役。

`service-clean-preparation -instance AGENT_UUID -slot SLOT_UUID`只清明确且未发布、停用
状态的准备slot；预验固定普通文件、拒绝未知项/symlink、逐个移除，不碰state或凭据。
未确认目录需本机审阅，不自动改权限或RemoveAll。

在线分pending/recovering/admitted。verify绑定服务端当前nonce、完整目标集与安全修订，
网络期无DB锁，最后重核实际授权版本/代次并事务审计，commit后CAS发布。旧nonce结果
不能绑新连接；缺全集权限整体拒绝，空集不产生证明。故障目标需本机修正或有权停用后
重验，不自动忽略；401/503可达不等于业务健康。验证者离职不撤全站批准，撤准入是显式
versioned动作，访问者仍各自canonical/liveLease。

短断线固定已批准目标集复验成功后自动恢复，不重安装/轮换或重放业务写；安全配置/
目标/代次/build变化需新验证，改名不强制重批。只读分层诊断仅diagnostics+关联read，
不需credential/write/probe；普通状态只有限code/stage/关联ID/建议，本机diagnose再核
DNS/ACL/TCP/TLS。原生服务和完整向导实际验收状态见[012 P2](../../plans/012-P2-EXECUTION.md)。

## 健康检查开发切片（012 P3）

单次健康检查与设备在线、准入、只读到达性诊断分别表达。已准入的当前连接只对已保存目标执行
配置的HEAD/GET和literal相对path，不发送业务Cookie/身份头、不跟随redirect、不读取正文；
默认200–399或显式单个200–599为预期状态。401/503可达但默认不健康，预期状态通过也不代表
用户已登录目标应用。检查在原2秒与原容量内，profile/安全目标/设备代次/nonce/批准/实时授权
变更使迟到结果失效；健康设置不代替或撤销业务准入。

接口为应用下的health-profile(GET/PATCH)、health-check(POST)、health-history(GET，1h/24h/7d)
及health-schedule(GET/POST授权引用)。四个health权限分别明确授予，旧probe/credential/verify/connect
不补权。historyStored=false表示未确认持久保存，仍保留已核实的本次观测；无权/数据源未知不显示离线。
历史保留原profile/routing修订，不能冒当前连接proof或实时健康；无样本不是成功、也不是失败。
维护接入中的“业务健康与历史”独立配置、单次检查与读取1h/24h/7d有限历史。后台仅一个
worker/一个在途检查，默认最小间隔5分钟；授权active、最近执行与最近实际样本分别显示。
无权、繁忙或存储拒绝均推进有界游标，不补跑；独立TTL每次最多清256条。停止取消并join。
当前开发切片的源码/网络测试、浏览器体验和最终验收分别记录，不能据此称完整P3已交付。

已有租户若无人持有新key，由operator在明确停机窗口审阅独立健康权限计划；不会自动修改角色：

```sh
starterctl tunnel-health-owner-permission-plan -driver pgsql -tenant alpha
# 私下核对计划、范围与roleVersion；只使用审阅后的SHA，不提供任意权限键。
starterctl tunnel-health-owner-permission-apply -driver pgsql -tenant alpha -ack-stopped -plan-sha256 REVIEWED_SHA256
```

DSN只通过私有STARTER_DATABASE_DSN环境传入。该计划仅现有builtin tenant owner缺失的四个health键，
保留已有较低范围，不修改自定义角色/成员分配，版本更新与审计同事务；旧P2三键计划不扩权。
完整状态与未执行项见[012 P3台账](../../plans/012-P3-EXECUTION.md)。

### Agent可信目录与静态运行装配（开发checkpoint）

operator可提供固定格式 `starter-edge-catalog-input/v1` JSON，含 `current` 与可选 `previous`。
每份都是 `{directory, info, sha256}`：绝对路径、非symlink且无group/other写位的目录、受信release的完整Info及
manifest批准的starteredge精确SHA。原完整Bundle校验逐份执行，不运行待检文件；
sidecar/SHA/stamp/实际Go平台/toolchain任一不符即拒。最多两份，每份16MiB、合计32MiB，
快照只加载一次，不按下载请求复制完整二进制。元数据摘要不是签名或远程attestation。

安装包下载按客户端 `Accept-Encoding` 协商 identity/gzip；gzip在可信制品通过验证后
仅预计算一次，只有比原文件小时才保留。每份额外表示小于其原16MiB快照，目录两份
原文件合计仍≤32MiB，额外压缩快照合计<32MiB；请求只创建小reader，不重复整包压缩。
描述清单的大小与SHA始终指解码后的原二进制，HTTP长度指所选表示，响应带
`Vary: Accept-Encoding` 和 `no-store`。浏览器正常解码后仍核原大小/摘要；原生HTTP客户端
须正常处理Content-Encoding或明确请求identity，不能把压缩字节当可执行文件。
此优化只用于固定批准安装包，不压缩用户资料/令牌/API；原权限、两下载槽、15秒预算、
Range/查询拒绝和取消join不变。受限链路仍无法在预算内交付时，可由有权同事从同一
受信发布包校验后在Agent主机安装，不能忽略校验、反复消费材料或自动延长预算。

离线命令 `starterctl tunnel-agent-catalog-plan -driver pgsql -plan /private/catalog.json`
只输出有限plan SHA/revision/目录digest/份数；apply另需 `-ack-stopped -plan-sha256 REVIEWED_SHA`。
先停全部deployment进程再操作，不能对live preview执行。apply与全部旧批准失效/audit一个
事务；过期计划或审计失败不改目录/旧批准，相同集合再apply也新revision。
需要显式管理已批准的多个版本时，设置 `STARTER_EDGE_CATALOG` 指向受信目录清单，取代默认单份制品。它读取同一严格operator JSON，并与DB revision/digest/完整清单
精确相符，current还必须等于本control真实发布Info。未配置仍只exact-current，已有非零目录
但未配置、两份清单错配或旧Module跨revision均拒绝。没有livewatch；先停/drain旧进程，
离线apply，再受控重启；撤回再加不能复活旧批准。没有放松全局Hello.Compatible，也没有新增
HTTP修改目录或自动兼容/回退能力。
实际hello/101ACK/批准/恢复/lease/诊断/health均使用同一私有受信版本选择，批准保
catalog_revision；下载/安装说明只给当前Bundle，不提供请求选旧版本入口。两份snapshot共享、
每份原16MiB合计32MiB，下载仍原并发2。C2窄真实WSS测试不替代两份正式release/原生升级、
RSS与最终PG/fullgate验收，native升级/slot journal仍后续独立范围。

## 首期可交付范围的责任人与人工验收

本节覆盖已合并的 P1–P3 本地核心流程、标准 HTTPS OIDC 三端/独立 client/权限/退出边界、
P4 受审合作 Go 示例的共享入口本地核心，以及已经实际验证并保留运行的 owned HTTP/公网人工预览。
PR #80 已补齐标准HTTPS合作示例的共享原生OIDC与同入口SSO；必要动作仅作原生回调
兼容冒烟，不认证Keycloak的MFA内部策略。P6受限浏览器前通道单列后续扩展；
持续人工Demo的shared/native正式部署接线与完整体验仍需按
[当前执行计划](../../plans/012-tunnel-product-delivery.md)完成。
旧 `plans/012-INTEGRATION-DELIVERY.md` 的 b885 OPEN 表仅为历史，不决定当前状态。已审 AC60 标准 HTTPS/next-request introspection 边界已随 PR #72 合入 main（见下）；实际生产部署前仍须核对部署版本
精确 SHA 的完整门禁、独立源码 review 与适用运维前置。

### 责任分工

| 责任方 | 负责动作 | 不承担/不能替代 |
| --- | --- | --- |
| 部署 operator | 核对发布 manifest/Source/Build；停机窗口执行离线迁移、统一 runtime grants、按需执行受审入口 catalog、provider/已批角色权限计划；配置公网域名/TLS/入口路由与密钥引用；执行恢复前 `tunnel-restore-reset` | 不能通过 HTTP/tenant API 登记入口或扩大 ACL；不代用户验收业务权限 |
| 租户所有者/治理人员 | 在线创建/停用成员、角色和逐键 own/tenant 分配；授予需要的 credential/probe/verify/connect/diagnostics/health 键；配置健康监测委托 | 不绕过 Authorization/版本/审计；不把平台管理员身份带入租户 |
| 应用接入维护者 | 从“接入内网应用”保存 setup/资源、查看非秘密进度、维护站点/设备/应用、指定验证和查看允许的诊断/历史 | 缺 credential 时只能交接并等待有权人；不猜 DNS 或越权读取目标详情 |
| 主机运维 | 在目标内网 Linux AMD64 或 ARM64 主机核验并安装 `starteredge`，保护私有文件，准备本机 ACL，执行 register/run/diagnose、人工升级/回退；维护中控 trust | 控制面不能远程改本机 ACL/文件；不得无确认绕过失败候选或使用旧凭据文件 |
| 业务用户 | 从获授权空间/站点打开应用，并自行完成目标应用登录与业务操作 | connect 不授目标业务角色；不分享一次性入口 URL |
| 数据库 operator | 备份、恢复到独立停机目标、核对 schema/ledger/最小 grants/整库摘要、执行信任重置后再启用 | 不自动回填授权、不盲换 provider vault key、不把恢复后的旧设备/会话当新信任 |
| 诊断只读/审计人员 | 使用明确 diagnostics/history/audit 读取权限查看有限事实与关联 ID | 普通 connect/状态不暴露详细内网 IP/DNS/config；平台只读不能读租户业务审计 |
| 交付与体验负责人 | 固定候选后安排技术验收与独立体验走查、记录未覆盖项；决定是否安排新的人验预览 | 不以截图/CI 绿代替真实用户旅程、权限负例或独立源码 review |

### 兼容与已验证边界

| 项 / 组合 | 已支持与验证边界 | 未支持/禁止替代 |
| --- | --- | --- |
| 控制面 + `starteredge` 构建 | Linux AMD64、ARM64 分别原生构建、重放，并在各自的 Ubuntu 24.04 原生 CI 验证 Agent 服务安装和升级。下载按所在发布包核对 Source/Build、架构、协议、能力、大小和 SHA，可信目录可登记当前版本和已审上一版。见[原生发布包](production-delivery.md#原生发布包) | macOS、Windows 原生 Agent 服务待实机验收。原地升级仅支持同架构，切换架构须准备独立环境。制品与发布包的身份须完整匹配 |
| Schema / 升级 | 新库离线 install，已有当前库追加迁移到 `0028_tunnel_catalog_reapproval.sql`，校验 ledger/checksum，重授同批 `runtime-grants.sql` | 历史 SQL 字节不改，无自动 down、删表或 HTTP 建表及 seed |
| 本地核心身份 | 主线本地账号/opaque 会话、实时授权与租约；核心不启动 Keycloak、无需 issuer/IdP secret | 远端 IdP 撤权时效不能等同本地 10 秒；OIDC 提供方必须按其 introspection/refresh 能力核对 |
| 标准 HTTPS OIDC | 独立client、精确issuer/sub、逐请求introspection（有端点时）、refresh/CAS、换密/签名键轮换与恢复；PR #72显式RP-Initiated退出，PR #80标准共享原生SSO及独立本地权限已合入。原生必要动作仅作回调接入冒烟 | P6受限前通道独立后续；不承诺front/backchannel推送、全局≤10s退出、需id_token_hint的provider或任意主题/策略；固定KC26.8.3接入基线 |
| 人工预览 / 一次性受管验收 | 后续人工预览使用[公网 TLS + HTTP 内网应用](tunnel-http-demo.md)，不自建证书；[旧环境退役与未完成清理](operations.md#人工预览架构与旧环境退役2026-12-21)分列 | 公网一层域名/DNS/证书仍须 operator 显式提供和验证，不自动更新 DNS/信任；localhost/Host 直连不能冒充公网；不得接管现有 human allocation；旧入口退役不等于旧 allocation 数据删除；官方 stop guard 拒绝不得手工绕过 |
| 共享业务入口 / 内网 HTTP | PR #78 交付本地认证，PR #80 交付标准 HTTPS 原生 OIDC，PR #81 完成共享入口的持续公网 Demo 接线与真实用户旅程。受审合作 Go 应用经 operator 批准后使用每页证明、私有 Cookie 容器、WSS、独立 OIDC client 与本地权限。见[部署与验收记录](operations.md#当前主线与共享原生sso交付收口2026-12-22) | 同源恶意脚本隔离、任意第三方网站零适配、浏览器无法直达 IdP 的 P6 场景超出此支持范围 |

### PR #70 合并与旧预览验收台账（历史快照）

本节记录旧版验收事实；后续预览已统一为[新架构](tunnel-http-demo.md)，
旧环境不再用于服务或回退，实际停机与仍被 guard 阻断的清理见
[2026-12-21 操作记录](operations.md#人工预览架构与旧环境退役2026-12-21)。
历史证书到期不是当前新架构的运行依赖。

**基线与源身份**：PR #70 已合并到 main，merge commit 为 `feebbe14c96404ed66fa755617995ad24428be50`，
其 tree 与候选 head `faa6b45f523b0077b9c348e505e2531ba8b0369e` 的 tree 相同
（`4a9a98ab60e2fac9f0d5be6f30502ecbb3647f40`）。合并后的 owned 人工预览/构建仍诚实绑定候选源
`faa6b45f...`、sourceHash `24f7314497d4ccfa1f410c9ecf96c72eb74163233390388abed2464e9cd8d76f`、
Build `f55ea997-2caf-4af9-95a3-16c3f2415e5e`；main merge commit 不是已构建 artifact 的 source，
未为新 merge commit 重跑 CI/构建。旧 b885/af37/e4 证据与其 OPEN 表只作历史，不再代表当前交付状态。
`plans/012-INTEGRATION-DELIVERY.md` 的旧 b885 OPEN 表是本轮之前的集成草稿，不应被引用为 P4/P6
完成证据；编号验收范围以 `plans/012-ACCEPTANCE.md` 及对应 PR/门禁记录为准；当前运行与退役状态以上述操作记录为准。

**本次集成准备时的仓库/运行版本快照**：PR #72（AC60）已合入 main，当时 main merge commit 为
`cc27488e1de5693083071dba084b0bf127ca3e51`，其 tree `19fc2c56ec4d5b3061e0366ab6b5b042a2def071`
与已审 `a806` tree 完全一致；原候选本地验证与 CI `50541985252` 记录保留，未为 merge commit 重跑验收/
构建或切换主人验。当时两个 owned 预览仍绑定候选 `faa`/Build `f55ea997-2caf-4af9-95a3-16c3f2415e5e`，
证书到期时间见上。AC60 已合入边界仅标准 HTTPS/next-request introspection，不扩大 P4/restricted P6/
AC61/backchannel/≤10s。PR #71 文档 head `23e57e6a...`（docs CI `50566182398` 通过）已作为本集成
祖先纳入；PR #73 在本集成准备时为存续候选，集成已验收 retire 源 `d3dc2489...` 与文档 23e 内容，
实际新候选 HEAD/CI 将另记，不能把旧 d3 绿挪用为新 HEAD。候选 `retire-stop` 是独立窄维护动作，不改变
normal stop/TLS/realm，不承诺 logical restore；实际后续合并状态、发布源与预览身份以对应 PR、发布
manifest 及运行 Source 身份为准，不得把本快照写成 main 已发布或已更新预览。

**当时的预览验收记录（历史；均固定 168h、非自动续期）**：
- HTTP 本地 18290 replacement：新 owned allocation（instance `e0b4fee5-239b-48dd-8424-59eda1dd0514`，
  allocation `342e8819-45e8-4376-87a1-cc73c63f9a2f`），source/Build 同上，6 组 CA/leaf 全部 168h、
  链/SAN/descriptor/config/seal/routes 一致，保守最早到期 **`2026-12-24T21:45:30Z`**；真实 13-step
  本地旅程（governor/alice 登录、中文内网演示应用/目标 200/1024 bytes、健康配置/检查/历史、草稿返回、
  原权限与 Agent 指定准入/目标探测）通过，wrongHost 421；旧 18290 adapter/旧入口退役，旧 14 容器数据保留。
- 公网 OIDC 7天预览：新 owned allocation（instance `da8d9970-9595-44e3-93f3-118621c467ba`，
  allocation `74edef92-b5d9-4512-9fb2-161ec91bbc3f`），新 Realm/idp 10.203.109.7，source/Build 同上，
  7 组 CA/leaf 全部 168h、链/SAN/descriptor/config/seal/routes 一致，保守最早到期
  **`2026-12-24T21:47:35Z`**；真实公网正常浏览器 profile/DNS/TLS（无 resolver/Host/fixtureCA/skipTLS）
  四端 control 200/a 401/b 401/idp 403，identity/health、allowed realm discovery 200，`/admin`、
  `/realms/master`、其它 realm 403，三 RP + 原生 Keycloak 模拟 TOTP 旅程（1 次密码、6 个独立 flow、
  A 写 200/B 403、本地 logout/SSO return/RP reentry）通过；证据为私有 receipt/owner，不把 localhost
  smoke 冒充公网。旧 af37 connector/旧入口退役，旧 15 容器/DNS 4 记录/tunnel/数据保留。切换时旧目标
  freshTLS 尚余 8615s 但采用 root 审阅的 retained-new-target-restartable 恢复策略，不将旧目标称持久
  fallback；同新目标精确重启 guard/停止步骤与私有合成账号/OTP 仅在任务私有 owner/helper（0600），不进库。
当时文档更新仅只读核对两个 owned 预览的 owner descriptor/config/lifecycle seal：当时二者仍为 `state=ready`，
绑定候选 `faa`/Build `f55ea997...`，保守 `certificateNotAfter` 仍分别为 `2026-12-24T21:45:30Z` 与
`2026-12-24T21:47:35Z`；7 天是固定有效期而非自动续期，未更改时间/CA/数据/route/connector/host 进程，
也未为文档更新执行浏览器或网络 smoke。

### 当前验收台账（2026-12-22）

当前标准公网主线已由[PR81](https://github.com/XUJiahua/starter/pull/81)交付，main
`64964e9a…`与验收源`f65cf327…`同tree；[PR CI](https://github.com/XUJiahua/starter/actions/runs/50861371980)
及[main CI](https://github.com/XUJiahua/starter/actions/runs/50875436069)均30success/docs skipped/gate success。
本地17阶段/60例、发布11+1+12+3共27例、native初装+升级2例、实际公网主旅程/维护与
独立审阅已完成。[当前计划](../../plans/012-tunnel-product-delivery.md#当前交付收口2026-12-22)、
[完整证据](../../plans/012-SOURCES.md#当前主线交付证据2026-12-22)与
[运行交接](operations.md#当前主线与共享原生sso交付收口2026-12-22)分别记录源码、制品和预览；
预览快照为f65源/build ef896d93、七服务，未把merge SHA重标为已构建制品。

下列source385普通预览段落是PR81之前的历史证据，后面的AC状态表已按当前交付更新。
当时普通HTTP架构Demo绑定source `385da1f2...` / local build `71c40732...`，
本地 sourceHash `f1d404ba...`；对应代码经 PR #74 合入 main `ce2a5ee0...`，其后
PR #75/#76 仅更新文档与旧资源处置记录，没有重建或重标运行二进制。

- 固定 source385 的本地 full：17/17 stages、60 次 E2E execution / 95 个实际 case，
  snapshot mutant 和适用专项通过；[PR full CI](https://github.com/XUJiahua/starter/actions/runs/50709478289)
  30 jobs success、docs skipped、starter-gate success；main ce2 的
  [独立自动 full CI](https://github.com/XUJiahua/starter/actions/runs/50716885935)也已通过。
- source385 CI 普通制品 build `4f1af30f...` / sourceHash `c459055d...` 与运行中的
  local build `71c40732...` / sourceHash `f1d404ba...` 分开绑定，不挪用 SHA、build 或源码模式。
  CI 实际 tunnel 11/11、tunnel-oidc 12/12（12 个独立 Dataset）、native original+upgrade
  2 个实际 case 均通过，cleanup 回执匹配；不是用 skipped 或 prepare-only 计数。
- 当时source385普通公网旅程一次执行 **15/15 步通过**：7个有效code/PKCE flow、2次密码提交、0次OTP、0个静态资源失败；A写200、B写403，列表/刷新稳定；退出隔离、统一退出KC1→0及actual B RP401、重新登录权限保持。该轮浏览器、等待器、3个本地管理会话及7个IdP operator会话清理，原9容器/connector未变；不是PR81新预览的验收回执。
  浏览器/服务端 OIDC/Agent WSS 使用既有显式代理；正常公网 DNS/TLS、系统信任、原 20s
  认证动作/60s 静态等待预算保持，不声称无代理直连问题已解决。

| AC | 当前状态 | 证据/边界 |
| --- | --- | --- |
| AC01–AC20（P1 接入/权限/事务/向导） | 已合入范围通过固定门禁及实际共享原生主旅程 | f65本地/PR CI、main649 CI与运行制品分列；旧b885 OPEN表不作为当前状态 |
| AC21、AC23–AC30、AC35（安装材料/诊断/本机配置） | 已合入范围通过固定门禁及适用专项 | Source/Build、平台/protocol/capability/SHA 和本机 ACL/诊断边界保留，不扩大实际平台支持 |
| AC22、AC36（原生 systemd 安装/人工升级回退） | Linux/amd64 独占CI runner原生验收已实际通过 | f65 initial/platform/upgrade与cleanup通过；升级、回退、淘汰旧槽及再准备/取消后访问保持；未在共享宿主/etc安装，不扩大其他平台实机支持 |
| AC31–AC34、AC38–AC40（维护/健康/历史/升级） | 已合入范围通过固定门禁；适用预览验证 | 含真实 WSS/取消、健康/历史/权限合同；不等同 SLA 或完整七天实测 |
| AC37（整库恢复/信任隔离） | 已合入范围通过固定门禁与 release 专项 | delivery/restore/evolution 的独立源绑定证明；旧数据归档不是 logical restore 通过 |
| AC41–AC50（共享入口/WSS页面隔离） | 合作示例local/native及正式共享部署已交付 | PR78/80能力由PR81装配并实际验证；每页证明/jar/取消/回调/fence保持，准入默认2秒、可信operator显式2..5秒共用截止，lease检查仍2秒；11/1/12/3发布例全部通过 |
| AC51、AC52、AC55、AC56（标准原生OIDC/绑定/本地权限） | 当前标准接入与实际共享公网旅程完成 | 一次密码、裸JIT后明确本地授权，每client独立code flow，A写/B实际403及隔离；不认证IdP内部策略 |
| AC53、AC54（配置选择/受限前通道） | 标准配置范围已交付；P6受限变体单列后续 | 保留历史隔离/平台阻断记录，不绕过、不改记通过；不再作为当前HTTP应用接入交付前置 |
| AC57–AC59（连接器/flow生命周期/断路） | 已合入范围通过固定门禁 | 保留批准、隔离、取消、过期及故障恢复边界；P6额外受限交互不由这些结果推定完成 |
| AC60（统一退出/远端撤销语义） | **已合入的标准 HTTPS 切片通过；完整扩展范围仍部分** | 服务端单次 state/固定回跳、无 ID token hint、IdP 原生确认、当前 RP 事务删除与审计；实际 B direct RP401与gateway401分列；远端撤销是后续请求 introspection/到期边界，不是 backchannel 或统一≤10s保证 |
| AC61（同入口SSO一次认证） | 标准HTTPS合作示例及持续公网部署已完成；受限变体后续 | PR81实际一次密码后A/B独立client正常SSO，维护后的新使用也无需新密码；不跨入口/用户/页面共享本地权限 |
| AC62（IdP/SDK集成复现与恢复） | 当前标准接入范围通过 | 固定KC26.8.3与成熟SDK；本项目换密、签名键更新、隔离及恢复留门禁；不认证任意主题、OTP设备/渠道或其他版本的IdP内部功能 |
| AC63–AC65、AC67、AC68（预览/身份/清理） | 当前标准共享native持续预览及交接清理完成 | 普通制品+Compose+exact owner、七服务、不自建证书；真实重启/原凭据恢复/下一次使用与私有交接均记录，不宣称完整restricted管理器或所有历史资源cleanup0 |
| AC66（公网固定 route/Source 身份） | 当前新架构 owned 公网预览已验证 | 保留明确域名/ingress/source/build身份；不代表其他公网路由或通用生产部署自动通过 |
| AC69–AC70（最终门禁/构建身份/专项） | PR81精确候选本地与PR/main完整CI通过 | f65/649同tree；两个CI均30success/docs跳过/gate成功，本地17阶段/60例，发布27例与native2例；不混用不同source/build证据 |
| AC71–AC72（完整交付/体验与review） | 当前标准公网主线A–E已交付 | 技术、实际公网体验、独立审阅、运维下一次使用和清理分列完成；保留读超时/UI恢复及原失败，不扩大P6或以手工重启冒逻辑恢复 |

### 旧 allocation 处置历史

下列是 PR #73 等较早轮次的停止/退役快照，不覆盖[当前完整处置记录](operations.md#人工预览架构与旧环境退役2026-12-21)。FAA/私有 OIDC 后来已停止；两个旧 HTTP 分配的28个容器已在用户明确授权后删除，原 guard 拒绝与数据证据保留。

**原始处置记录**：被替代的 old 18290、old af37 和未发布
e4 临时 allocation 的早期官方 `preview-tunnel.mjs stop` 失败事实继续作为历史保留：old 18290 缺少原注册
凭证 provenance；old af37 的 owner worktree 与 allocation source 的 browser helper pin 不一致；e4 的过期
fixture IdP operator TLS 校验失败并留下 failed normal stop seal。没有手工 kill、改 labels、destroy/reset/rm
或伪造 normal-stop 完成；精确失败/前后清单与数据保留 receipt 在任务私有交接目录。

- old af37：instance `6228ae1b-e611-4678-bc70-ba1345a67958` / allocation
  `6a3f0e6c-0db5-428b-a467-a886b08c9f34`，已由 clean driver `d3dc2489...` 的官方 `retire-stop` 一次完成
  retired-stopped（operation `d341942c-ab9b-4642-bc27-4fd40a7d4d4a`）：15 个精确容器全部停止
  （14 个 exit0 + idp exit143，无 OOM），7 个网络、slot `31604`、DB/data/material/credential/audit/seal
  保留；既有 preflight 只追加 commands 审计且保留原 register/start 条目；lifecycle/materials/
  runtimeSources/config 原 SHA 未变；`realmProof=not-observed`、`postStopLogicalRestoreVerified=false`。
- e4 temporary：instance `05a5a0c7-f35f-4c3e-8c3c-06728ad9071d` / allocation
  `a68e24d5-673f-4273-9f9c-18360a72f028`，同一官方 `retire-stop` 一次完成 retired-stopped（operation
  `5217460e-f48d-4e27-8162-8b4842db3053`）：15 个容器全部停止（14 个 exit0 + idp exit143，无 OOM），
  7 个网络、slot `31605`、DB/data/material/credential/audit/seal 保留；原 failed `lifecycle.stop`
  （`19742bb3-364e-4c2c-9466-a929ea68cb40`、lifecycle SHA `0cb1f109...`）逐字节保留，未伪造 normal-stop
  完成；commands 仅 append-only 追加，原材料/配置 SHA 未变；`realmProof=not-observed`、
  `postStopLogicalRestoreVerified=false`。
- old 18290：instance `d365337a-003a-4c83-97ef-613ef50f5592` / allocation `f2014992-4f67-4a32-b32f-2d45efe684b1`
  仍因缺少 original registration provenance 明确排除，本轮未再次调用 stop/retire 尝试（历史官方 stop 失败记录保留），也不追认当前 credential；
  其旧容器与数据保留；它不等于当前 HTTP 18290 replacement（faa7d 新 root / instance
  `e0b4fee5-239b-48dd-8424-59eda1dd0514`，见上节）。
- 新建 retire 测试专用 allocation（14 容器/7 网络/slot `34101`）是明确有意 retained，不冒 cleanup0；
  所有 protected preview、private OIDC 与共享服务不清理。`retire-stop` 是独立窄维护动作，不是 normal-stop/
  TLS/realm 修复，不承诺 logical restore；遇到官方 guard 拒绝仍只能记录确切边界并保留数据/证据，不得
  绕过 guard。

### 升级、回退与备份恢复步骤

1. **准备**：固定 clean candidate SHA；按该 Source 构建 release；在受信 clean 源码
   checkout 只读执行
   `node scripts/verify-artifact.mjs --source "$(git rev-parse HEAD)" /absolute/release/manifest.json`
   （不要加 `--restore-modes` 或 `--repo`），再对已验证 release 执行
   `/absolute/release/starterctl advanced-check -manifest /absolute/release/tunnel.json`
   （校验声明清单而非 release manifest）与 `/absolute/release/starteredge version`
   （核对版本输出与 manifest/descriptor 一致）；确认当前库/grants/ledger 兼容性和
   回滚构建可接受当前 ledger；备份数据库并核对备份目的地/权限/保留策略。
2. **离线迁移与授权**（停机窗口，operator DSN；HTTP/worker 全停）：按追加
   `starterctl migrate -driver pgsql`（或版本实际命令）→ `runtime-grants.sql` → 需要的入口 catalog plan/apply、owner 新增权限 plan/apply、
   （如适用）健康权限计划、停机 `tunnel-agent-catalog-plan/apply`。每次 plan 核对
   SHA/范围/版本后再 apply；任何审计/事务失败回滚，不自动重试。
3. **重启与上线核验**：先核对 `/api/health`、`/readyz`、`/metrics` 与最小权限；从控制台
   确认旧数据/ID/凭据代次保留；新 Agent 进入 pending 须显式指定验证通过后才承载业务；
   安全配置/目标/代次变化重新验证，纯显示改名不撤流。按[已交付用户旅程](#从接入到日常使用)
   走桌面与 390/320 窄屏，核对错误/无结果/未知结果和下一步提示。
4. **回退**：没有自动 down 迁移或 schema 降级。二进制回退必须是对当前 ledger 兼容且已
   审阅的构建；若 schema/安全边界已变，停止新版本，恢复到独立停机目标并执行
   `starterctl tunnel-restore-reset`，重新核对最新账号/授权后重注册设备、重新登录。
   旧源/设备信任不复活；provider vault key 必须可解密，不能盲换 key。Agent 人工升级失败
   先停候选、保留 previous/config/credential，再恢复已验证 previous；未知 journal/槽或
   build 不猜测、不删除 foreign 资源。
5. **备份恢复验收**：使用独立新目标（不是 race/最小权限库），逐表核对迁移 ledger、
   checksum 与整库摘要；恢复命令只作用于停机目标，之后重建网关/设备信任并走一次
   真实注册、指定验证、目标访问、健康/历史和权限撤销恢复。原失败与清理结果分别保留，
   不能用清理成功掩盖产品/恢复失败。

### 人工验收最少步骤

在固定 clean SHA 的新受管环境（不接管现有用户预览）由对应责任方按顺序核对。先按上文
在受信源码 checkout 执行整包 `verify-artifact.mjs` 只读预检，再对已验证 release 执行
`starterctl advanced-check -manifest /absolute/release/tunnel.json` 与
`starteredge version`；未通过不得进入人工验收，且该预检不替代下面旅程与独立 review。

1. 本地管理员首登→改密→建立租户/成员/角色；按职责矩阵只授予动作所需键，另用仅 read
   或只 connect 的合成账号核对 403/隐藏按钮不代替服务端拒绝。
2. 从“接入内网应用”保存草案/新资源→刷新/重开继续同一 setup→授权人查看非秘密进度→
   下载并校验同源 release→执行单行命令、粘贴一次性注册码→刷新成在线→**待验证不承载业务**→
   显式指定验证（缺权限/过期连接/目标变更被拒）→`starteredge diagnose` 核对受控
   失败→修正本机配置后重验→打开应用并实际读写目标、核对结果与审计。
3. 检查健康与有限历史：无配置/无样本不显示健康成功；401/503 可达但非默认健康；
   运行一次检查、历史/趋势与 3 次失败/恢复；存储/权限失败保留本次真实结果和
   `historyStored=false`/不可得状态。
4. 维护：改名不撤活动流/凭据；改目标/停用/撤销后旧 context/流/验证失效；轮换/撤销只影响
   目标代次；断线/重连先读回结果、不重放写入；按实际设备流程演练显式轮换与恢复。
5. 标准 OIDC 独立三端：每个 client 独立登录与退出、A 读写/B 只读/控制台本人连接；
   错误/锁定/改密/TOTP 合成、client 换密、签名键过渡与退役、远端 disable 后显式退出/
   重登；分别记录本地退出、远端 disable 与新增 RP-Initiated 统一退出边界：各端登记固定
   `<PublicBaseURL>/api/starter/auth/logout/callback`，统一退出经 IdP 原生确认页清除
   Keycloak 用户 session、返回固定登录页，并实测其他 RP 下一次请求/剩余有效期与重登；
   不提供 front/backchannel 联动，**不声称同入口 SSO**。edge 应用经隧道网关时，网关只在
   已正常授权的统一退出发起响应上记录一次性 pending 上下文（追加
   `0023_tunnel_logout_pending.sql`，绑定 gateway session/app/routing/host/state 与受信 issuedAt 顺序并限定
   ≤5min），回跳须带原 gateway cookie 且网关在 broker 拨号前校验并原子消费该 pending
   （不重跑 IdP introspection）；缺失/过期/重放/跨目标均拨号前拒绝，其他路径不获豁免。
6. 记录实际命令/退出码、精确 Source/Build、清理状态与未覆盖项；体验结论与技术验收分开
   记录，root/独立 reviewer 复核后再决定是否安排新的人验预览，旧预览仅在确认后通过适用官方动作退役
   （保留数据）或明确保留。

## 受审事项应用的共享入口（012 P4）

仅用于受信、同一构建的 Go 事项示例。共享 origin 内的脚本可以访问同源页面，
没有恶意脚本隔离保证。普通网站继续单独分配 hostname。共享入口需要两个明确的
批准步骤，默认关闭。

1. 在独立测试环境中按原权限建立租户和站点。使用同次 release 的 `tunnel-issues serve`
   在各自 Agent 所在的隔离环境分别运行。通过私有环境注入 `ISSUES_TENANT`、
   `ISSUES_CAPTION`、精确的 `ISSUES_ORIGIN`（业务 HTTPS origin），以及每部署独立、
   至少 20 字符且不同的 `ISSUES_WRITER`、`ISSUES_READER` 合成口令。默认只监听当前网络命名空间的 loopback。原隔离测试套件使用
   `ISSUES_PRIVATE_IP` 指定当前部署独占的私网 IPv4 地址和固定端口 8082。标准输出给出实际监听地址。每个进程的事项、
   匿名附件及登录态随进程结束丢弃。不要使用真实账户密码。
2. 在原 `tunnel-entry-plan` 文件中为共享 hostname 新建一个 entry，指定唯一 UUID
   和 `publicHost`，额外提供 `shared`。其中 `adapter` 固定为 `example-shared-v1`，
   `build` 取 release manifest 的 `sharedExample.sha256`，`scriptSHA256` 取
   `sharedExample.scriptSHA256`。每个 `routes` 项仅含 `tenant`、`siteId` 和
   `targetURL`，目标为该站点的实际 HTTP origin。一个租户仅批准一个固定路由。
   保留原有其他登记，检查完整 plan 后停机 apply。将返回的 `sharedEntryDigests`
   以 JSON 对象原样放入 `STARTER_SHARED_ENTRY_DIGESTS`。精确主机名只取自受审目录。运行时会比对只读目录、静态资源清单以及编入控制端的
   示例二进制摘要。目标兼容声明不能替代 operator 对站点和进程的信任。
3. 在“接入内网应用”选择共享入口、已批准的现有站点和固定目标，配置 Agent 精确
   ACL 并完成指定验证。分别从控制台打开两个应用，各自使用演示口令，核对空间标题。
   复制页沿用原上下文，直接访问根路径可选当前来源已打开的应用。退出、过期或撤权后
   从控制台重新打开；写入中断先查询结果。最长 300 秒，每个来源每个入口最多四页，
   单控制端共 32 页。重启不会恢复私有 Cookie。

事项应用只接受经过 URL helper 生成的根页面、事项 API、原生表单、登录 relay 和一次性
callback、WS、SSE、上传与下载。公开脚本仅有一个精确内容摘要路径。上传最大 32 MiB，
替换当前部署附件。示例的本地交互仅用于可丢弃验收，不提供 OIDC 或跨应用单点登录。

可在事项列表下方选择“检查实时连接”。应用核对该页的列表、WebSocket 回声和
SSE 站点名，获得一次结果或超时即关闭连接。未登录时使用本部署的演示口令。
旧表单冲突后按“返回事项应用”查看最新列表，再决定是否修改。

发布回归使用原独立测试入口 `node scripts/test-e2e.mjs --suite tunnel-shared --artifact /absolute/release/manifest.json`。
它需要与 core 同样的签名浏览器依赖和两个独立站点，增加两个可丢弃的事项进程。
共享兼容范围仅为当前 release 的受审示例。未提供公共路由时仅作私网 HTTPS 验收。


### P4 已交付本地核心与取消登录边界

[PR #78](https://github.com/XUJiahua/starter/pull/78) 已合入 main，merge
`41bc41e127235ed8c22d3c21609ce65736ec6cac` 的 tree 与冻结验收源
`0a6a7d25db3086342c21703fa217d0d36750a22e` 相同。该源本地完整验证17阶段、
60个开发 E2E、真实 PG、snapshot/grants/40-store delivery/restore、OIDC isolation
及正式 shared 发布旅程均通过；[完整 CI](https://github.com/XUJiahua/starter/actions/runs/50741145718)
为30 job success、docs skipped、starter-gate success，发布 tunnel11/shared1/OIDC12
与原生 original1+upgrade1 实际通过并清理。独立 Standards/Spec 与窄屏体验审查无遗留阻断。
旧 PR #61 已关闭为被替代，旧失败/取消运行不作新源合并证据。

CI build `6c861d6c-d5d0-474a-800a-d19f87c95691`、sourceHash
`673aefe443777756d336271704961d0520960ab43e009f17561a01370b79bfb1`、artifactSHA256
`fbe155bdaf7b23530d18caef665a396fef4014fe4fb83834cb3cfca23efa1806` 单独绑定；
本地 build279/源摘要adda92 的证据不混作 CI 制品。当前普通公网 Demo 仍为 source385/build71，
本次没有部署、刷新或切换它，也没有更改旧数据、DNS 或 connector。

共享页的来源 cookie 不是其他页的持有证明；每 ctx 另需独立 HttpOnly/Secure/
SameSite=Lax 的 `__Host-starter_page_<ctx>`。不同 ticket 仅创建新页，不授予同来源
其他浏览器已有页或其目标登录态；同浏览器复制深链仍沿用同一逻辑页。
普通请求保留 canonical live auth、connect、device、watch/fence 和预算。

登录页提供原生“取消登录”：固定同源空体 POST `/_starter/cancel-login`，验证精确
host/Origin/ctx/deployment 与两份 cookie，只撤销该服务器绑定能力、不访问目标。
先禁用该页并清私有 jar，持久删除精确 gateway session 与能力取消审计同事务后才确认。
满载/DB失败显示未确认及显式重试；旧页仍禁用，保留原 TTL 与额度，不自动重试。
确认成功后清该页 cookie；重复提交返回 gone，不冒充再次完成清理。
直接关闭 tab 仅按既有短期限，既有流仍按原 ≤10秒 lease 结束，已提交写入不回滚。
这不是 IdP/目标会话主动注销、任意同 origin 脚本隔离或 restricted 前通道支持。

### 共享示例的标准原生 OIDC 模式

这是合作示例的固定Keycloak26.8.3适配合同；代码与标准HTTPS固定fixture验收已由PR80
交付，细节见[P5执行记录](../../plans/012-P5-SHARED-NATIVE-OIDC.md)。持续Demo的部署接线与
实际体验按[当前计划](../../plans/012-tunnel-product-delivery.md)继续；配置说明不代表部署
已更新或P6受限前通道已通过。原local模式无需Keycloak，普通网站仍使用独立hostname。

operator 可在同一离线 entry 的 `shared` 追加 `oidcIssuer`（固定 HTTPS business Realm），
并为每个 route 配置不同的 `oidcClientId`；缺省都为空时沿原本地模式，部分配置、重复 client、
master Realm、非 HTTPS 或与业务/控制台同 hostname 的 issuer 拒绝。变更须重新 plan/apply
与 `sharedEntryDigests` 批准，不从 Host/query/目标响应选择 IdP。每个 client 精确登记
`https://<shared authority>/_starter/oidc/callback/<该 route 的 siteId>`，不使用动态 ctx 通配。

各事项进程通过 `ISSUES_OIDC_CONFIG` 显式读取本端0600私有JSON：`issuer`、`clientId`、
独立 `clientSecret`、精确 `callbackURL`、`allowedIPs`（固定 IdP DNS 全部结果和 socket pin）、
`subjects`（精确 issuer 下的 sub→writer布尔，本端明确读写/只读授权）；IdP 证书只按系统信任库验证。该文件不进 Git、发布制品或公开回执；native模式不同时接受
`ISSUES_WRITER/ISSUES_READER`。配置/发现失败停止启动，探测及网关响应还核准 authentication
mode，不回退本地演示口令。仍验证证书与主机名，不自动使用环境代理或跟随后通道重定向。

登录按钮原生 POST 后，浏览器直达已批准 IdP 的原生页面，凭据不交给网关；已有 Realm SSO
可按策略供 A/B 各自完成新 code/S256/nonce/state 流程，不强制重复密码，也不跳过 IdP
要求的重新认证、MFA 或必需动作。目标使用成熟 SDK 完整验证 issuer、签名、aud/azp、sub、
nonce/expiry，并逐请求 introspection；外部角色/邮箱/用户名不授本地权限，目标 session
只在进程内持有 access token，最多64个且≤5分钟，不共享给其他 client。

网关仅从正常授权/fence后的绑定目标 relay 响应登记随机 state 与原页的关联，绑定双方
同代次、entry pin、固定 client/callback。回调仍须原 group+page proof、canonical live auth、
connect/device/watch/fence；首次拨号前原子消费，旧/错/取消/过期/重放拒绝，不重放未知换码。
仅此固定 callback 使用闭集、有界 code/state/iss/session_state 或 error 解析，原业务 query
限制不变。网关生成的 attempt/deadline 元数据只用于请求排序，不声明身份；迟到响应不能
覆盖新 jar。local/native flow均沿原60秒并受来源/页期限夹紧，无新增槽位/worker/heartbeat。
取消只撤销网关页能力，不承诺已转发工作的目标/IdP session 已清零。

MFA/OTP由Keycloak实现，隧道不实现或认证其算法、设备注册及多标签策略。本切片最多做
一次原生MFA页面后的回调兼容性冒烟；主验收是每页/应用隔离、独立code flow与回调绑定、
本地权限、取消、过期及重放拒绝。按用户追加范围，AC45专注原生flow反序和页面绑定，
不再以KC复杂并发MFA策略作为隧道待办；旧实验失败和unknown保留，不改记通过。
