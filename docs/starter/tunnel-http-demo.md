# HTTP 内网应用人工 Demo

本页是持续人工演示的简化部署入口。它使用普通发布包中的 `starterd`、
`starterctl`、`starteredge` 和标准 Docker Compose；不把测试用 `tunnel-fixture`
当作人工环境。
本文及生成包不表示当前公网预览已切换；旧 allocation、数据和证书不原地改写。

![HTTP 内网应用简化目标架构](images/tunnel-http-demo.svg)

## 连接与信任

- 浏览器使用公网 HTTPS。每个 Agent 主动向中控公网域名建立 WSS，验证系统 CA
  与主机名，并继续使用自己的设备凭据。公网 TLS 在 Cloudflare 终止；之后经过
  加密 Cloudflare Tunnel 和同机 HTTP/WS 到 Broker，不称作单一端到端 TLS 会话。
- cloudflared 仅转发到本机 `127.0.0.1` 的中控与 IdP 端口。目标 A/B 不发布
  宿主端口，Agent 仅按本端私有网段、精确服务名和 8080 端口访问 HTTP 目标。
  HTTP 最后一段限定在受控内网；不能据此把任意企业网当作可信。
- Keycloak 对浏览器及 control/A/B 使用同一个固定公网 HTTPS issuer。
  后端 HTTP 只接同机专用连接器；只信任隔离 ingress 网关的 `/32` 代理地址。
  生成的公网 ingress 仅允许本次业务 realm 与静态资源，拒绝 admin/master/其他路径。
  此 Demo 使用单节点 Keycloak 的持久 dev-file 存储，不作为生产 IdP 的数据库建议。
  固定镜像需要 `task UID:0` 才支持 UID 非 1000 的启动构建；这是容器内 image group，
  进程 UID 仍是非 root owner，capabilities 全丢弃且 no-new-privileges；其余进程使用 owner UID/GID。
- 每端 PG 关闭 TCP listener，分别挂载自己的 `/run/starter/postgresql` Unix socket；
  socket 目录归本任务 OS owner，socket 权限 0770，仍执行 SCRAM 密码验证。
  app、owner、operator 是独立 DB 角色。app 不持 owner/operator 密码，也不挂载他端 socket。
  普通生产 TCP DSN 的 `sslmode` 由部署选择。
- 不自建证书，不使用 `noTLSVerify`，不改 OIDC introspection、Secure Cookie、
  租户/owner/逐键授权、Agent 准入或业务审计。公网证书由 Cloudflare 管理。

## 准备新的私有部署包

适用于原生 Linux AMD64 或 ARM64、非 root OS owner、同机部署及合成数据。Compose 以本机架构选择已固定的子镜像，发布包必须匹配。先使用已验证、
同源 ordinary release；构建与验证见[生产交付](production-delivery.md)。需要 Docker
Compose 和已批准的专用 Cloudflare Tunnel；生成器不创建 tunnel/DNS，也不读其凭据内容。

1. 将 `deploy/starter/tunnel-http-demo.example.json` 复制到任务私有目录，填写四个
   唯一 HTTPS origins、全新 `starter-demo-*` project、两个空闲 loopback 端口、
   专用 tunnel ID 和私有 connector 凭据路径。只接受标准 443 或 8443。
   `idpIngressSubnet` 是 /27 边界上的私有 10.x.x.x/29；相邻两个 /29 用于 A/B。
   创建前用 Docker network inventory 核对这三个子网无冲突，不能修改既有网络。
   公网 IdP 的两次 live 检查若受往返时延影响，可在本次可信输入显式设置
   `"gatewayAdmissionMilliseconds":5000`；仅接受整数2000..5000，缺省仍为2000。
   这是整个准入/排队/fence的单次总预算，不为各阶段重置；每次lease初始授权与续验
   仍最多2秒，租约和队列容量不变。它不能保证高延迟IdP可用，也不缓存授权结果。
   旧发布包不具备本字段时准备阶段拒绝，既有owner/config不会原地重写。
2. 验证 release 后，输出到**不存在**的仓库外绝对路径：

   ```bash
   node scripts/verify-artifact.mjs --source <exact-commit> /release/manifest.json
   node scripts/prepare-tunnel-http-demo.mjs \
     --config /private/demo-input.json --artifact /release/manifest.json \
     --out /private/new-demo
   ```

   目录 0700、文件 0600；生成器拒绝覆盖、非 canonical 输出和放入源码/release 的秘密。
   `owner.json` 记录 project/source/build/artifact 与初始配置哈希；不是旧 Environment
   allocation 的 descriptor 或停止授权。stdout 只报告 prepared-not-started，不输出密码。
   发布文件复制到新 root 的 `release/`，逐文件重验 SHA/模式后只读挂载；Demo 重启
   不依赖测试 manager 的临时 build/cache，也不受其未引用 artifact GC 影响。
3. 阅读私有 `owner.json`、`compose.json`、`cloudflared.json`。在输出目录执行
   `docker compose -f compose.json --profile operator --profile agents config --quiet`。
   不把非 quiet 的 Compose config、inspect 或 `credentials.json` 贴入日志/PR，
   它们可能包含环境秘密。先检查端口、subnet、精确 project、只读 release mount 和目录归属。

## 显式安装和开户

若宿主机到公网 IdP 的直连路径不稳定，可在输入配置中显式增加
`"oidcEgressProxy":"http://192.168.1.10:7890"`，替换为本次部署可达的受信同机代理地址。
生成器将它写入三个 RP 共用的 `config/oidc.json` → `ssrf.egressProxy`；只有包含对应
受审代理传输代码的 ordinary release 才接受该选项，旧制品在创建输出目录前拒绝。
缺省不设置，仍保持原先的直连配置字节和策略哈希。

浏览器代理只影响前端请求，不能代替此服务端设置。该选项只支持无凭据 HTTP CONNECT
代理、规范的本机/私网 IPv4 与显式端口；不从系统环境自动继承，Docker 内不能把
`127.0.0.1` 当作宿主机。目标的全部 DNS 地址仍校验，CONNECT 固定到已验证字面 IP，
原 IdP 的 Host、TLS 主机名/证书、SSRF、原有超时与连接限制保持。代理不是新的 IdP，
不修改 issuer、client、回调或外部账号绑定。私有管理 curl/API 继续明确禁用环境代理。

Agent 的公网 WSS 出口是独立路径。可显式设置 `agentTunnelProxy` 为同样封闭的
本机/私网 IPv4 HTTP CONNECT 地址，生成器只把它写入两个 Agent 配置的
`tunnelProxy`。它仅作用于 `run` 的固定 control WSS 连接；注册、本地目标连接和
`diagnose` 仍沿原路径，不继承系统代理。WSS 原 URL、Host/SNI、公开根证书校验、
bearer、hello/ack 和握手预算不变；目标 ACL、2 秒准入窗口和凭据也不变。
配置安全指纹纳入非空代理设置，变更后仍须正常验证准入，不重新注册或改写凭据。
缺省输出字节和旧指纹保持；请求该选项时，旧制品在创建输出目录前拒绝。
代理可见 control authority 和 TLS 元数据，不能代替控制台证书身份；路径改善需
用实际 WSS/HTTP 目标结果验证，不能由一次浏览器或 OIDC 请求成功推断。

以下命令均在新输出目录运行。只启动本次新 project 的资源；生成器不调用这些动作。
官方 PG16、Keycloak26 镜像使用仓库批准的不可变 digest，不执行 latest/tag。
不提供清库、销毁卷或接管旧数据的快捷操作。

```bash
docker compose -f compose.json up -d --wait pg-control pg-a pg-b
docker compose -f compose.json run --rm install-control
docker compose -f compose.json run --rm install-a
docker compose -f compose.json run --rm install-b
docker compose -f compose.json run --rm ctl-control init -username demo-admin -display-name Demo -password-env STARTER_DEMO_BOOTSTRAP_PASSWORD
docker compose -f compose.json run --rm ctl-a init -username demo-admin -display-name Demo -password-env STARTER_DEMO_BOOTSTRAP_PASSWORD
docker compose -f compose.json run --rm ctl-b init -username demo-admin -display-name Demo -password-env STARTER_DEMO_BOOTSTRAP_PASSWORD
```

install 使用 owner 执行 checksummed 离线迁移，再由 operator 明确执行 runtime grants，
中控与 A/B 均执行同一个 runtime-grants.sql。应用启动时不迁移、不 seed。
init 只接受空库首管理员，临时密码分别位于私有 `credentials.json`；首次登录轮换。
已有数据时再次 init/安装的拒绝必须保留，不能 reset 或重写 ledger 换绿。

本示例使用已批准的固定入口。普通泛域名部署请按[在线向导](tunnel.md#由平台管理员启用)操作。本示例使用以下离线计划。

```bash
docker compose -f compose.json run --rm ctl-control tunnel-entry-plan -plan /config/entry-catalog.json
# 阅读上一步 plan 的精确 sha256、origin 和两条 entry；确认本 project 的 app 尚未启动。
docker compose -f compose.json run --rm ctl-control tunnel-entry-apply -plan /config/entry-catalog.json -plan-sha256 <reviewed-sha256> -ack-stopped
docker compose -f compose.json up -d app-control app-a app-b idp
```

中控启动后由平台管理员到“平台 → 模块”填写原因并启用受审入口。
应用与 PG、IdP 数据持久目录均在新 root 的 `state/`。Compose 不默认启动 Agent，
没有完成注册时不能通过 dummy credential 令其伪在线。

## 专用公网入口与 Keycloak

先运行本机 HTTP/Source/端口/进程归属检查，以及
`cloudflared tunnel --config /private/new-demo/cloudflared.json ingress validate`。
四个 DNS hostname 指向已批准的同一个专用 tunnel，配置引用其私有凭据文件；
不要借用共享 tunnel/connector。切换既有公网入口前须另核 owner、原 config、回退与数据保留。
新的 connector 用受管持久终端以前台进程运行，保留 exact PID/start/argv/config SHA。
四个公网入口均为正常公网 DNS/TLS；不能用 skipTLS/hosts/非公网受信证书冒充公网验收。

Keycloak 初始化导入一个新业务 realm、三个独立 confidential clients 和合成人员。
客户端初始 `redirectUris=[]`，post-logout URI 为空，故尚不能完成 RP 登录。
这是有意的 fail-closed 状态，不用通配符猜测在线 provider 的 UUID。

1. 先用中控本地首管理员完成改密、显式租户/角色授权，并按下一节注册 Agent、创建目标、
   映射 entry、探测准入。此时不要求 A/B 已有 OIDC provider，不依赖外部人员先登录。
2. 为 control/A/B 配置同一个 issuer 和独立 client：控制台可用正常平台页面；
   **A/B 的首次管理使用下述本机私有 HTTP API 路径**，不要求先经公网进入 A/B。
   隧道网关会过滤 x-token，不能把目标的本地 token 当作公共网关管理凭据。
   所有配置仍调用真实登录/改密/平台 provider test+save，绝不直接写 provider 表。
   公网 egress/DNS/TLS 不可达就停止；不改用 HTTP issuer 或关闭 introspection。
3. 从各端 provider 返回的确切 callback 地址，在 Keycloak 逐 client 登记单一 redirect URI、
   单一 Web Origin，以及 `<origin>/api/starter/auth/logout/callback` 的精确 post-logout URI。
   保留 S256、audience/introspection mapper，禁用 implicit/direct grants/service accounts。
4. 只有 Agent/目标已准入、provider/client 精确回调已登记后，才做真实浏览器 control/A/B
   登录。办理各端独立成员和角色；例如 A 可写、B 只读。
   外部人员不会因为 realm role 或同邮箱而继承本地业务权限。

### A/B 的首次私有管理路径

该路径仅供本机 owner 操作，不增加公开路由、长期转发器或目标 host port。
在新输出目录用 `docker compose -f compose.json ps --all --quiet app-a` 得到本次精确 ID；
用 `docker inspect` 私下核对 project/source/build/component labels、release 与本端 socket
mount，再从该容器的 `NetworkSettings.Networks` 读取本端私有 IP。不能自行选择未知 IP。
下例的 `<owned-A-IP>`、Host 与 Origin 必须来自这次核对和 owner.origins.a。

先在 0700 私有工作目录准备 0600 JSON：login 是本端初始 `{username,password}`；
change-password 是 `{currentPassword,newPassword}`，新密码不得与旧密码相同。
所有 curl 响应重定向到新 0600 文件，不把口令/token 放在 argv、history 或控制台。
**每次私有请求用 `curl -q` 禁用默认 .curlrc，再显式使用 `--noproxy '*'`**，避免环境 HTTP_PROXY/ALL_PROXY 将口令、
client secret 或 x-token 发到代理；此要求也适用于下面的 IdP 管理请求：

```bash
umask 077
curl -q --noproxy '*' --silent --show-error --fail-with-body \
  -H 'Host: app-a.example.com' -H 'Origin: https://app-a.example.com' \
  -H 'Content-Type: application/json' --data-binary @/private/a-login.json \
  http://<owned-A-IP>:8080/api/base/login > /private/a-first-login-response.json
```

从该成功响应的 `data.token` 写入私有 `/private/a-first-session.curl`：
`header = "x-token: <真实 token>"`。用 `curl --config` 读取它，而不通过命令行传 token。
带同样 Host/Origin/Content-Type，POST `/api/starter/auth/change-password` 和改密 JSON。
改密会撤销旧会话；使用新密码重新 POST `/api/base/login`，从新的成功响应建立
`/private/a-session.curl`，之后操作只使用新会话。

provider-test JSON 为：
`{issuer,clientId,clientSecret,scopes:["openid","profile","email"]}`，前三项从本次
私有 credentials/owner/realm 读取。依次执行真实平台 API：

```bash
curl -q --noproxy '*' --silent --show-error --fail-with-body --config /private/a-session.curl \
  -H 'Host: app-a.example.com' -H 'Origin: https://app-a.example.com' \
  -H 'Content-Type: application/json' --data-binary @/private/a-provider-test.json \
  http://<owned-A-IP>:8080/api/starter/platform/providers/test > /private/a-provider-test-response.json
curl -q --noproxy '*' --silent --show-error --fail-with-body --config /private/a-session.curl \
  -H 'Host: app-a.example.com' -H 'Origin: https://app-a.example.com' \
  -H 'Content-Type: application/json' --data-binary @/private/a-provider-save.json \
  http://<owned-A-IP>:8080/api/starter/platform/providers > /private/a-provider-save-response.json
```

save JSON 的 `id`/`checkId` 必须分别来自刚才成功 test 响应的 `data.providerId`/
`data.checkId`，并设置 `name`、`allowJit:true`、`displayNameClaim:"name"`、
`emailClaim:"email"`、`emailVerifiedClaim:"email_verified"`、明确 `reason`。
新建的 `expectedVersion` 为 0；测试回执仅 5 分钟有效，失败/过期不自动重放。
读成功 save 响应中的 provider ID，精确 callback 为
`<owner.origins.a>/api/starter/auth/oidc/<provider-ID>/callback`。
B 重复同一流程，使用 B 自己的 IP、Host、账号、client、请求/响应与 session 文件，
不复用 A 的凭据。后续本地管理员权限操作也走该明确私有 API，或先给经过真实 OIDC
登录的账号显式办理平台/租户授权后，使用其正常页面；不按邮箱合并账号。

Keycloak 的管理也仅走本机 loopback API（`curl -q` 后显式 `--noproxy '*'`）或明确禁用代理的
官方 kcadm。固定公网 hostname 下不能假设
`http://127.0.0.1:<idp-port>/admin` 的浏览器跳转能绕过公网 admin 拒绝。
例如 owner 可在私有 form 文件中提供 `grant_type=password&client_id=admin-cli` 与本次
bootstrap 管理员账号/口令（URL 编码），向本机
`/realms/master/protocol/openid-connect/token` 获取真实管理 token；HTTP Host 为本次 IdP
公开 host，并由本机受信来源携带 `X-Forwarded-Proto: https`。
token 保存到 0600 curl config 的 Authorization header。先 GET
`/admin/realms/<本次 realm>/clients?clientId=<本次精确 clientId>`，必须恰好一项且
clientId/realm 与私有输入一致，保存其真实 Keycloak client UUID。保留返回的 client
字段，只向 `/admin/realms/<本次 realm>/clients/<该 UUID>` PUT 精确
redirectUris、webOrigins、`post.logout.redirect.uris`。不改 master/default、不放开公网
admin/其他 realm，也不把管理 password grant 打开到三个业务 client。

Keycloak 代理模型参考[官方边缘 TLS 终止](https://www.keycloak.org/server/hostname#using-edge-tls-termination)。
Realm、SDK、Cookie 和统一退出边界仍见[OIDC](oidc.md)。

## Agent 注册与 HTTP 目标

先在中控创建两个站点及各自的设备和应用。目标分别为 `http://app-a.internal:8080` 和
`http://app-b.internal:8080`，映射到各自的公网入口。核对 `config/edge-a.json`、
`config/edge-b.json` 中的中控 HTTPS 地址与本端私有 /29、服务名和 8080 端口。
在新 root 的终端中设置下列**非秘密设备 ID**，值取自对应的设备卡片。
后续重新创建容器时也要提供这两个 ID。不得将注册码写入环境或 Compose 文件。

```bash
export STARTER_AGENT_A_ID='替换为站点 A 的设备 UUID'
export STARTER_AGENT_B_ID='替换为站点 B 的设备 UUID'
# 分别运行以下命令。核对设备 ID 和中控地址后，在网页生成对应的码，按终端提示粘贴。
docker compose -f compose.json run --rm register-a
docker compose -f compose.json run --rm register-b
# 两端都确认已保存后再启动
docker compose -f compose.json --profile agents up -d agent-a agent-b
```

两个注册命令需要交互终端。请逐台操作，注册码两分钟有效。轮换前先停止对应的
`agent-a` 或 `agent-b`，核对注册记录后只为该设备签发新码。再次登记和启动后，
在网页刷新连接，显式验证准入再打开应用。公网入口仍是 HTTPS，内网 HTTP 目标无需装证书。
准入、设备/target/version、entry/fence、连接与应用权限均走原路径。
目标自己的登录/业务会话独立，不能把 control connect 等同于目标项目权限。

## 验收与保留

至少核对：新 exact Source/Build、无 PG TCP listener/公网发布、独立 socket 与 SCRAM
正反例、未登录拒绝、A 写/B 拒写、设备撤权、目标越界、原生 KC 登录/统一退出/重新登录、
admin/master/其他 realm 拒绝、fresh process 重启后保留数据。记录每条命令的实际结果，
没有真实公网和三 RP 回执不能报告已替换现有人验。

自动化部署 consumer 入口：
`node scripts/verify-tunnel-http-demo.mjs --artifact /release/manifest.json --out /absolute/new-private-report`。
它新建一次性专用 Compose project，真实检查 socket/SCRAM、离线安装、嵌入 UI/登录/
改密、HTTP 目标、Keycloak 固定 issuer、PG 重启保留；只按 exact ID/labels/mount 停止
并删除自己的 disposable 容器和空网络，保留私有报告及测试数据目录。
报告明确 `publicCloudflare=not-run`、`realThreeRPOIDC=not-run`，不以局部 consumer
测试冒充公网浏览器验收。该 consumer 已接入 preview-manager CI。

停止时只对匹配 `owner.json` 且经完整 ID/labels/mount/config 核对的本 project 执行
标准 Compose stop，先停专用 connector/Agent，再停应用/IdP/PG，保留数据和配置。
不使用 down -v、prune 或对旧 Environment allocation 套用 Compose；旧分配继续遵守
其原 lifecycle/retire-stop/provenance。未来再次启动也须先核原 root、镜像与配置，
不能自动把坏目录当空库初始化。

### 协议 2 的成组更新

Sync 快照带最高成功接收的 CONNECT 水位，仅核对水位内的连接，避免延迟空快照
关闭新建 HTTP 请求。controller 与两端 Agent 须同批使用 `starter-tunnel/2` 的
普通发布制品，并按原 catalog/config/build 准入步骤明确批准；wire1/wire2 双向
拒绝，不自动降级。更新不更换既有注册凭据或数据库；credential hash domain 仍为
`starter-tunnel/1`，它与当前 wire 版本不是同一合同。先核发布 manifest/身份，
保留旧配置与数据，再在维护窗口协调替换两端，重新证明正常连接和业务响应；
不能把 wire1 的绿色验收或旧批准声明为 wire2 的验证。

## 共享业务入口：正式 local/native 两阶段接线

此流程使用同一个普通发布包中的 `tunnel-issues`，不依赖测试 producer、自建证书或另一套
Starter/PG。目标只监听私网 HTTP:8082。`local` 为独立合成口令；`native` 为目标自己的
标准 HTTPS OIDC code flow，两者互斥。现有独立三 RP 模式及其命令保持不变。

### 先建真实站点，再绑定入口

新 root 仍先运行上面的 `prepare-tunnel-http-demo.mjs --config --artifact --out`。
共享模式的第一阶段**只启动** `pg-control`、执行 `install-control` / 空库首管理员 `init`，
先仅审阅并应用 `/config/site-bootstrap.json` 的 B 入口，保留 A 给后续共享配置。
不要应用包含 A 的独立目录，也不启动 A/B Starter、PG 或 Agent。

```bash
docker compose -f compose.json run --rm ctl-control tunnel-entry-plan -plan /config/site-bootstrap.json
docker compose -f compose.json run --rm ctl-control tunnel-entry-apply -plan /config/site-bootstrap.json -plan-sha256 <reviewed-sha256> -ack-stopped
docker compose -f compose.json up -d app-control idp
```

由平台管理员到“平台 → 模块”启用受审入口。此时只创建站点，不要在 B 创建应用。
后续应用共享目录时会停用 B。

用正常控制台治理创建租户/成员/角色，再以有权限的主体创建两个真实站点，记录服务器
返回的 UUID。平台身份不自动获得租户权限。可以沿用现有受认证 API；不得直接写站点表、
运行 fixture `shared-sites` 或杜撰 UUID 假装完成治理。此时没有 target application，
控制台能独立工作，故无需先启用共享入口或借用目标会话。

为 `native` 准备本次 realm 的确切 `sub`；同名、email 或 realm role 都不用于授予权限。
合成人员与本地角色由 owner 明确管理。新建 0600 输入，例如：

```json
{
  "format": "starter-http-demo-shared/v1",
  "mode": "native",
  "sites": {
    "a": {"siteId": "<真实站点A UUID>", "tenant": "alpha", "subjects": {"<确切sub>": true}},
    "b": {"siteId": "<真实站点B UUID>", "tenant": "beta", "subjects": {"<确切sub>": false}}
  },
  "allowedIdpIPs": ["<该公网IdP DNS的全部当前IPv4/IPv6结果>"]
}
```

`true` 是目标 A 的 writer，`false` 是目标 B 的 reader；不是网关 connect 权限。
`local` 输入改为 `"mode":"local"`，删除 `subjects` 和 `allowedIdpIPs`；生成器分别产生
各目标 writer/reader 合成口令，存于新 child 的私有 credentials 文件，不混入 OIDC 配置。

在同一版本 checkout 执行现有命令的第二种形式：

```bash
node scripts/prepare-tunnel-http-demo.mjs \
  --deployment /private/new-demo \
  --shared /private/shared-input.json \
  --out /private/new-demo/shared
```

仅写新的直接子目录 `shared/` 或 `shared-<有限名称>/`，已存在/半成品/symlink 输出拒绝；原 owner、Compose、数据、凭据和
材料不改。校验原 owner 文件 hash、发布包/source/build 和目标二进制/脚本来源；旧的
无此实现发布包拒绝。生成器不联网、不调用数据库/IdP、不创建站点、不启动或批准服务。
新 owner 记录 base owner SHA 和新私有文件 hash；后续操作须一起核对，不能接管其他 root。

默认固定复用 `origins.a` 为共享业务 origin，两个租户分别按站点路由；`origins.b` 的 DNS
和专属 ingress 保留，未获 catalog 授权时拒绝。不新增 hostname、通配回调或代理公开入口。
两个目标各自拥有独立 client/secret，精确 callback 为
`<origins.a>/_starter/oidc/callback/<真实siteId>`。`client-a.json/client-b.json` 为明确的
IdP 管理登记输入；用本次 realm 的正常 operator 私有管理路径创建两个新 client，保留
S256、audience、禁止 direct/implicit grants。不要向 client URL 追加任意 ctx 参数，
不要改为通配 redirect，不把 client secret/token 放 argv 或公开日志。

### 正常离线批准与实际启动

所有第二阶段命令显式使用 `/private/new-demo/shared/compose.json`，它保持原 project 名和
绝对受管 mounts。先看 `ctl-control tunnel-entry-plan -plan /config/entry-catalog.json`，
确认返回的 `sharedEntryDigests` 与共享 Compose 中 app-control 的 `STARTER_SHARED_ENTRY_DIGESTS` 完全一致，并逐项审阅 site/tenant、
HTTP target、build/script 和两个 client。未匹配则停止，不能修改 pin 绕过。

只停止本 project 的 `app-control`（若已运行 Agent 也必须按精确归属停止），然后用同一
共享 Compose 执行原 `tunnel-entry-apply -plan /config/entry-catalog.json -plan-sha256 <已审sha> -ack-stopped`。
完成原 reset/session 失效合同后启动 `app-control issues-a issues-b`。持续服务共五个；
再按原流程完成两个 Agent 注册和 `--profile agents up -d agent-a agent-b`，合计七个。
`pg-a/pg-b/app-a/app-b` 不在此 Compose 中；不启动多余 PG，也不重复 init 已有 control。

回到控制台“接入内网应用”，选择已批准共享入口和已有站点，目标分别为
`http://issues-a.internal:8082`、`http://issues-b.internal:8082`。使用新 `edge-a/b.json`
的精确 host/port/subnet ACL；注册、在线、实际探测和显式验证准入分别核对。
然后验证共享 A/B 原生登录、独立角色、页面/业务/退出/取消及诊断恢复。

若配置 `oidcEgressProxy`，native Go 目标只使用这个显式私有 IPv4 HTTP CONNECT 出口；
浏览器与 Agent 出口仍分别配置。DNS 所有结果必须属于 `allowedIdpIPs`，CONNECT 使用
已校验 literal IP，目标 TLS 仍按公网 issuer 系统根/SNI 校验，原 3s/5s 预算与逐请求
introspection 不变。DNS 变化须由 operator 重新核对并准备新绑定：输入 `entryId` 必须取当前 shared owner 的确切
entryId，沿用真实站点，写新 `shared-next/`，逐项审阅完整 catalog/pin/client 后按正常
停机/offline apply/reset 合同换用新 Compose；原绑定保留供审核/回退，不能原地覆盖。
更换版本或 realm 的数据迁移另按正式备份/恢复合同，不接管其他 root。不得继承环境代理、
不改用私网 HTTP issuer。不得把宿主机探针当成实际应用命名空间连通证明。

目标事项/会话/匿名附件是进程内合成数据，重启后丢失；不要承诺此示例的持久恢复。
control PG 和 Agent credential 持久目录仍为 base root 的受管 state，备份/恢复沿用已有合同。
切公网前核精确 owner/source/端口/专属 connector 和当前健康新架构回退；正常公网旅程和
独立体验验收通过才交付。升级/回退不运行自动迁移、seed、全局 prune 或数据接管。
