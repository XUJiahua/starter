# HTTP 内网应用人工 Demo

本页是持续人工演示的简化部署入口。它使用普通发布包中的 `starterd`、
`starterctl`、`starteredge` 和标准 Docker Compose；不把测试用 `tunnel-fixture`
及它的七组短期 CA 当作人工环境。既有严格 TLS fixture 继续独立验收。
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
- 每端 PG 关闭 TCP listener，分别挂载自己的 `/run/starter/postgresql` Unix socket；
  socket 目录归本任务 OS owner，socket 权限 0770，仍执行 SCRAM 密码验证。
  app、owner、operator 是独立 DB 角色。app 不持 owner/operator 密码，也不挂载他端 socket。
  普通生产 TCP DSN 的 `verify-full` 要求不变。
- 不创建私有 CA/leaf，不使用 `noTLSVerify`，不改 OIDC introspection、Secure Cookie、
  租户/owner/逐键授权、Agent 准入或业务审计。公网证书由 Cloudflare 管理。

## 准备新的私有部署包

仅适用于 Linux/amd64、非 root OS owner、同机部署及合成数据。先使用已验证、
同源 ordinary release；构建与验证见[生产交付](production-delivery.md)。需要 Docker
Compose 和已批准的专用 Cloudflare Tunnel；生成器不创建 tunnel/DNS，也不读其凭据内容。

1. 将 `deploy/starter/tunnel-http-demo.example.json` 复制到任务私有目录，填写四个
   唯一 HTTPS origins、全新 `starter-demo-*` project、两个空闲 loopback 端口、
   专用 tunnel ID 和私有 connector 凭据路径。只接受标准 443 或 8443。
   `idpIngressSubnet` 是 /27 边界上的私有 10.x.x.x/29；相邻两个 /29 用于 A/B。
   创建前用 Docker network inventory 核对这三个子网无冲突，不能修改既有网络。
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
control 另执行 tunnel grants；不在 app 的启动命令中自动迁移或 seed。
init 只接受空库首管理员，临时密码分别位于私有 `credentials.json`；首次登录轮换。
已有数据时再次 init/安装的拒绝必须保留，不能 reset 或重写 ledger 换绿。

控制台入口目录另走原有明确 offline plan/apply：

```bash
docker compose -f compose.json run --rm ctl-control tunnel-entry-plan -plan /config/entry-catalog.json
# 阅读上一步 plan 的精确 sha256、origin 和两条 entry；确认本 project 的 app 尚未启动。
docker compose -f compose.json run --rm ctl-control tunnel-entry-apply -plan /config/entry-catalog.json -plan-sha256 <reviewed-sha256> -ack-stopped
docker compose -f compose.json up -d app-control app-a app-b idp
```

应用与 PG、IdP 数据持久目录均在新 root 的 `state/`。Compose 不默认启动 Agent，
没有获批注册材料时不能通过 dummy credential 令其伪在线。

## 专用公网入口与 Keycloak

先运行本机 HTTP/Source/端口/进程归属检查，以及
`cloudflared tunnel --config /private/new-demo/cloudflared.json ingress validate`。
四个 DNS hostname 指向已批准的同一个专用 tunnel，配置引用其私有凭据文件；
不要借用共享 tunnel/connector。切换既有公网入口前须另核 owner、原 config、回退与数据保留。
新的 connector 用受管持久终端以前台进程运行，保留 exact PID/start/argv/config SHA。
四个公网入口均为正常公网 DNS/TLS；不能用 skipTLS/hosts/私有 CA 冒充公网验收。

Keycloak 初始化导入一个新业务 realm、三个独立 confidential clients 和合成人员。
客户端初始 `redirectUris=[]`，post-logout URI 为空，故尚不能完成 RP 登录。
这是有意的 fail-closed 状态，不用通配符猜测在线 provider 的 UUID。

1. 通过未公开的本机管理入口办理新 realm 管理；公网 admin/master 仍固定拒绝。
   使用私有 `credentials.json` 的 client ID/secret 与 realm。中控和 A/B 的平台管理员
   各自在本端在线测试并保存相同 issuer、独立 client。公网 egress/DNS/TLS 不可达就停止；
   不改用后门 HTTP issuer 或关闭 introspection。
2. 从各端 provider 返回的确切 callback 地址，在 Keycloak 逐 client 登记单一 redirect URI、
   单一 Web Origin，以及 `<origin>/api/starter/auth/logout/callback` 的精确 post-logout URI。
   保留 S256、audience/introspection mapper，禁用 implicit/direct grants/service accounts。
3. 真实浏览器登录 control/A/B，办理各端独立成员和角色；例如 A 可写、B 只读。
   外部人员不会因为 realm role 或同邮箱而继承本地业务权限。

Keycloak 代理模型参考[官方边缘 TLS 终止](https://www.keycloak.org/server/hostname#using-edge-tls-termination)。
Realm、SDK、Cookie 和统一退出边界仍见[OIDC](oidc.md)。

## Agent 注册与 HTTP 目标

在控制台为本端创建站点/设备、按当前 UI 批准凭据并下载一次性注册材料。
将它以 0600 存到新 root 的 `enrollments/a.json` 或 `b.json`，不要输出其内容。

```bash
docker compose -f compose.json run --rm register-a
docker compose -f compose.json run --rm register-b
docker compose -f compose.json --profile agents up -d agent-a agent-b
```

两端 Agent 只可访问本端私有 /29 中的 `app-a.internal:8080` 或 `app-b.internal:8080`。
在控制台创建目标 `http://app-a.internal:8080` / `http://app-b.internal:8080`，
映射到新 entry，显式探测准入后打开。对浏览器仍是 A/B 的公网 HTTPS，目标无需装证书。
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
