# HTTP 内网应用人工 Demo 架构

## 范围与决策（实施前记录）

用户已确认并要求实现：内网业务目标均为 HTTP，公网浏览器和 Agent 仍使用
HTTPS / WSS；TLS 在 Cloudflare 边缘终止，Cloudflare Tunnel 加密连接到同机
cloudflared，再由受控本机 HTTP / WS 转发到中控和 Keycloak。Keycloak 对浏览器
和所有 RP 使用同一个固定公网 HTTPS issuer。中控和示例 RP 各自通过受权限保护、
独立挂载的同机 PostgreSQL Unix socket 访问自己的数据库。设备凭据、目标准入、
账号/成员/角色、逐请求 introspection、Origin/Cookie、审计及授权均保持。

实现放在从 `origin/main` `76263e82` 创建的独立 worktree
`tunnel-http-demo-architecture` / `feat/tunnel-http-demo-architecture`。
原 dirty worktree 和运行中的预览不修改。

人工部署与严格 TLS fixture 分开：新增从已验证 ordinary release 生成的有限
Demo 部署包，使用标准 Docker Compose 与现有 starterd/starterctl/starteredge，
不复制业务/auth 实现、不再创建 CA、不复用 e2e fixture 作为持续人工环境。
既有严格 TLS/过期/SNI/PG TLS 测试和旧 Environment allocation/lifecycle 保留。
生产 TCP 数据库仍要求 verify-full；新增只针对明确固定 Unix socket 的受限连接形式，
不是对 TCP 关闭校验。安装/首管理员初始化/grants 是显式离线动作，不放入 HTTP 启动。

## 排除与切换边界

- 不修改历史 migration/checksum、SQL schema、业务授权或外部身份协议。
- 不添加 skipTLS/noTLSVerify、HTTP public issuer、环境代理回退或自动重试。
- 不改现有 fixture 安全门、retirement journal/provenance，也不改旧数据/CA/凭据。
- 不改 DNS、既有 tunnel/connector、运行中预览或共享服务；新的部署先在 owned
  disposable 环境验证。实际公网切换必须有 exact 新 source/build、origin、owner、
  管理路径隔离、回退与浏览器回执，不能以配置生成成功冒充已经切换。
- 不扩展 P4、restricted P6、AC61、Front/Back-channel logout 或全局十秒承诺。
- 云端凭据不进入源码/CI；没有真实公网连接时明确报告未验收该边界。

## 编号验收标准

1. 文档和版本化 SVG 记录入口、Agent 主动出站、HTTP 最后一段、Keycloak 固定
   issuer、PG socket、本机隔离与 TLS 的实际终止点，并区分目标/当前运行版本。
2. 离线部署入口严格验证有限配置、四个唯一 HTTPS origins、source/release、独立
   owner 目录、loopback 发布端口及明确代理信任；未知/重复/无效输入在输出创建前拒绝。
3. 生成包没有私有 CA/leaf、TLS sidecar、PG TCP listener 或 TLS 跳过选项；
   公网 WSS 使用系统 CA。control、A、B 各有独立 socket、runtime/owner/operator
   账号与数据，secret/config/owner 文件 0600、目录 0700，不输出原始密码/DSN。
4. starterd 接受封闭的 Unix socket DSN，并真实连接到专用 PG；非 socket
   `host` 覆盖、hostaddr、备用 host、重复参数、畸形路径和普通 TCP TLS 降级继续拒绝。
5. Keycloak HTTP 仅由同机连接器抵达，对外 issuer 仍 HTTPS；明确受信代理地址，
   公网 ingress 仅公开业务 realm/resources，admin/master/未知路径固定拒绝。
   新 provider 仍在线测试/save，客户端精确 callback/PKCE/audience 边界不变。
6. 初始化/grants/账号、Agent 注册/run、目标 HTTP 和权限配置都有可执行的显式入口；
   app 不持有 owner/operator 密码，Agent 不持有 DB/IdP 管理密码，不自动注册未知设备。
7. 配置 consumer/Compose 真实解析、socket+SCRAM 真实 PG 正反例、应用嵌入启动与
   HTTP 目标路径通过；严格 TCP TLS/旧 fixture 和相关 Node/Go 回归保持。
8. exact clean HEAD 运行完整 verify.sh、disposable PostgreSQL 及适用 OIDC/生成/
   delivery 等门禁；记录 source/build、实际命令/结果和未覆盖项。真实 full CI 的
   starter-gate 与独立 review 未满足前不宣称可合并；未切换前不宣称新预览已上线。

## 权限矩阵与 schema

| 主体 | 可访问 | 明确不可访问 |
| --- | --- | --- |
| 主机 operator | 新 owned 输出、release、显式离线安装/grants/首管理员 | 既有 allocation/共享服务/生产数据库 |
| starterd runtime | 本端 app 账号/socket、加密密钥和公开 HTTPS IdP | owner/operator DB 密码、他端 socket、IdP 管理凭据 |
| starteredge | 本端设备凭据、批准的 HTTP 目标、公网 WSS | 数据库 socket/口令、管理 API、其他站点目标 |
| cloudflared | loopback 中控/IdP 入口、当前专用 tunnel credential | PG/Agent 私钥、管理面公网转发 |
| 普通用户 | 经原认证与租户/owner/逐键授权的应用 | 管理面、外部 roles 自动授权或认证回退 |

Schema0：不增加/修改 SQL 表、索引、迁移或权限 key。仅增加明确 Unix socket
部署连接形式、离线部署配置/私有输出和人工操作说明。

## 验证命令与证据

- `node --test scripts/tunnel-http-demo.test.mjs`：闭集输入、输出归属/机密与 Compose consumer。
- `(cd server && go test -race ./cmd/starterd)`：DSN transport 正反例与既有启动/auth 配置。
- 新 owned PG 的实际 socket/SCRAM/最小权限/嵌入 starterd 初始化与 HTTP 启动，
  仅用 fresh root、端口、容器/网络和独立凭据，结束保留证据、精确清理自有临时运行资源。
- `bash scripts/verify.sh` + `STARTER_TEST_POSTGRES_DSN`：同源 full 与 PG。
- 受影响现有 tunnel/profile/material/lifecycle/origins/attribution 与 OIDC 回归。
- `git diff --check`、文档链接、exact release verify 和自动 full CI。

本页随实现与实际结果更新；尚未执行的命令不得写为通过。
