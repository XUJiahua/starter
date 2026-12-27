# OIDC 与身份提供方

通用支持 OIDC，Keycloak 是示例；从一开始支持多个 provider，登录页分别列出。外部 IdP 管人员，Starter 管账号访问状态、租户成员和角色授权。完整设计与库选型见 [身份设计](identity-design.md)。

## 部署与在线配置

| 进程 | 地址变量 | 统一退出回调 |
| --- | --- | --- |
| [starterdev](../../server/cmd/starterdev/main.go) | `STARTER_PUBLIC_BASE_URL=http://127.0.0.1:28187/api`，端口跟随 Vite | `http://127.0.0.1:28187/api/starter/auth/logout/callback` |
| [starterd](../../server/cmd/starterd/config.go) | `STARTER_PUBLIC_URL=https://console.example.com`，只填公网 origin | `https://console.example.com/api/starter/auth/logout/callback` |

生产进程自行追加 `/api`。在 IdP 端登记完整回调，避免重复拼接路径。

部署可在 `STARTER_OIDC_CONFIG` 的 `ssrf` 中显式设置
`"egressProxy":"http://192.168.1.10:7890"`（替换为受信的同机代理地址）。缺省仍直连，
不自动使用 `HTTP_PROXY` / `HTTPS_PROXY`；浏览器代理也不会自动改变此设置。
仅接受规范的本机或 RFC1918 IPv4、显式端口、无凭据 HTTP CONNECT 地址；不接受域名、
公网地址、路径、查询、SOCKS 或代理认证。Docker 内的 `127.0.0.1` 指本容器，不能用它
代替宿主机代理地址。

代理属于部署方信任范围。目标仍按原规则检查全部 DNS 结果，在建立连接时再次校验并
以字面 IP 发起 CONNECT，避免代理重新解析目标造成 DNS 重绑定。原始 Host、TLS/SNI
及证书验证、5 秒总预算、3 秒 TLS/响应头预算、响应上限、连接池和授权规则保持。
代理看不到 TLS 内的 IdP client secret / token。提供方管理和 HTTP 请求不能选择代理；
本机管理请求仍须明确禁用环境代理。修改该部署策略会改变连接测试回执绑定的策略哈希。

部署 `starter.auth.mode` 为 local/oidc/mixed，`allow-local-password-login` 默认为 true，作为本地应急开关，页面不能关闭。oidc 不提供开户/重置密码；mixed 支持从本地账号添加外部登录。先初始化首位平台管理员，在 local 下改密。准备两把独立密钥后切到 mixed，保留本地登录，在线配置 IdP 并验证替代登录路径，再决定是否切为 oidc。在线防锁死不能拦截错误的部署配置或 IdP 远程停用，部署切换须验证应急账号。

生产环境变量 STARTER_AUTH_MODE、STARTER_ALLOW_LOCAL_PASSWORD_LOGIN 控制模式/开关。`STARTER_OIDC_CONFIG` 指向不超过 32 KiB 的文件，其严格 JSON 只包含部署级 `provider-secret-key-env`、`session-key-env`、`session-ttl-seconds`、`max-session-seconds`、`ssrf` 等；public-base 从 STARTER_PUBLIC_URL 派生，不再声明 providers，未知字段启动拒绝。默认 STARTER_PROVIDER_SECRET_KEY 与 STARTER_SESSION_KEY 分别注入 base64 编码的随机 32 字节密钥，两者必须不同。secret/外部 token 加密存 DB，密钥不进 DB、日志、镜像或前端。密钥轮换按设计受控重加密，不能直接改环境变量使已有数据不可读。

平台 → 身份提供方新增/编辑/启停，issuer 创建后不可改、全库唯一，不可删除。新增、连接字段修改、重新启用须 discovery + JWKS 测试；测试只证明连接/公钥，不证明 client secret 或人员能登录。5 分钟一次性回执绑定操作者、provider/version、连接配置、密钥和 SSRF 策略。名称、声明字段等非连接字段不重测。secret 只写不读，返回“已设置”，测试/保存后清空输入。运行时读 DB，无需重启。停用立即撤全部会话/flow，保留绑定；重新启用不复活旧会话；撤掉最后可登录平台管理员路径则 409。

所有 SDK 网络路径（discovery/JWKS/code/token/introspection/refresh）注入同一安全 HTTP client。仅 HTTPS，默认拒绝解析结果中任何私网/回环/链路本地地址，实际 socket 再检查；无环境代理或重定向，有限响应和超时。内网 IdP 须部署白名单显式允许；开发 loopback HTTP 是开发例外，不能带入生产。新增 provider 只产生裸账号，不能接管已绑定账号。

## 登录与生命周期

首次成功登录按精确 `(issuer, sub)` 默认 JIT 建 UUID 裸账号，无 Starter 用户名、本地密码、成员或角色。落在“尚未加入任何租户，请联系管理员”页，可复制显示名/邮箱/账号 ID，手动刷新并在标签页重新可见时检查成员资格。绝不按 email/username 关联现有账号，不信任外部组/角色，不接受外部 token 直连业务 API。

每次成功外部登录从已验证 ID token 更新显示名/邮箱快照，provider 可配置字段，缺失为空，邮箱按配置 verified 声明约束。外部邮箱仅在配置的验证声明明确为 true 时参与平台账号目录/添加成员的邮箱搜索；false、缺失或非布尔值不参与邮箱匹配，展示标“未验证”，仍可按显示名查找。快照仅显示和搜索，不识别身份。同 sub 跨 issuer 为不同身份，同邮箱不合并，没有 sso 随机用户名。

mixed 自助关联要求正式本地会话、近期重新验证本地密码、指定 provider、外部 state/nonce/PKCE 成功回调及原会话完成确认。已绑定其他账号则拒绝，不做在线转移/复杂合并。平台可解绑误建裸账号身份，保留 tombstone 阻止普通 JIT 再建；重新关联仍走双重验证。没有管理员手填 sub 预绑定。

有 introspection_endpoint：每个受保护请求 RFC7662 introspection，失败/inactive/身份或客户端不符即拒绝。无端点：登录验证 ID token，默认 15 分钟短会话，到期用加密 refresh token 续期；DB lease/CAS 管轮换，失败或结果未知结束会话，不重放旧 refresh token，绝对期限默认 8 小时。refresh 可不返回新 ID token，返回时仍严格验签和原身份。IdP 停用延迟最多一个短会话周期的说法，以 IdP 下一次续期确实拒绝及其传播为前提；仍签发 token 时不能承诺硬 15 分钟。introspection 也依赖 IdP 撤销语义。Starter 本地停用、解绑、撤权实时查库。SCIM/事件监听/定期对账、外部角色映射本期不做。

默认 scopes 按连接测试发现的能力推荐：有 introspection 为 `openid profile email`，无端点则增加 `offline_access`；管理员可改，显式列表不被覆盖。Keycloak 有端点路径保持最小 scope；Google 等还可能需要 `access_type=offline` / `prompt=consent`，按提供方文档配置。测试回执绑定最终 scopes，页面显示采用的推荐值。

连接测试只验证 discovery/JWKS，不能证明人员授权后返回 refresh token，页面明确提示实际登录核实。每次无端点登录在同一事务记录最近续期观察并写 `provider.renewal_observed` 审计。提供方列表/详情对缺失标“无法续期，会话到期即需重新登录”；有 token 只说明最近成功登录，不保证所有人员或未来续期。连接变更/重新启用重置，名称编辑保留。观察不参与授权；追加迁移0013，不修改0012字节。`/starter/me.externalSession` 只展示检查方式、是否可续期与到期时间；缺失时全页面即时提示，不暴露 token 或密文。

ZITADEL OP fixture 在按能力默认追加 offline_access 后验证取得及轮换真实 token，并断言旧 token 失效；显式最小 scope 的测试验证缺失提示及到期拒绝。不能以密文随机变化代替实际轮换断言。

## Cookie、退出与验收

浏览器可在不同标签页间共享 HttpOnly Cookie。客户和内置工单页面在业务读写时使用
[请求账号一致性条件](starter-contract.md#请求账号一致性条件)，防止另一页换号后旧操作在新账号下执行。
网关需要透传 `If-Account-Match`，不应将其解释为身份凭据。旧页面收到 412 时仅隔离本页的旧上下文，
不会向 IdP 或 Starter 发起退出。既有认证、Origin 与逐次授权仍然生效。

本地会话为随机 opaque token，显式 x-token，DB 只存摘要，不接受旧 JWT 或本地 ambient Cookie。外部 Cookie 生产用 __Host- 前缀、Secure/HttpOnly/SameSite=Lax/Path=/；写请求校验精确 Origin。存在外部 Cookie（含空/重复/失效）不能回退本地 header。`POST /starter/auth/logout` 仍只是本地/当前端退出：删当前 Starter 会话与 Cookie，不联系 IdP，不退出 IdP SSO，也不撤销其他 RP 或本地凭据。`POST /starter/auth/logout/unified` 是显式独立的 RP-Initiated Logout：先走现有实时认证（含逐请求 introspection/refresh/live 账号），只为当前启用 provider 的 discovery `end_session_endpoint` 建立服务端一次性 `starter_oidc_logout_states`（随机 state hash、auth_profile、provider、发起时 auth_revision、account、session 摘要、服务端 5 分钟 TTL），把浏览器顶层导航到 IdP 原生 logout 页（`client_id`、由受信 `PublicBaseURL` 派生的固定 `post_logout_redirect_uri=<PublicBaseURL>/starter/auth/logout/callback`、随机 state；**不发 `id_token_hint`、不存原始 ID token**）。IdP 原生页面自行确认/结束该 Realm SSO；Starter 不代收密码/OTP/上游 Cookie、不代理页面、不新增受限网络前通道。合法回跳 GET 只接受封闭单一 `state` 查询并校验 HttpOnly state Cookie，不调用普通 Authentication/introspection；在既有 `identitystore.Locked` 事务内服务端重新校验未过期/未消费/profile/provider revision/session 绑定后，条件更新 state、条件删除精确同一 session、同事务写 `session.logout` 审计（metadata `scope=unified`，state `audit_event_id` 等于审计行 id；审计失败全部回滚），成功后清 Cookie 并跳固定 `/#/login?loggedOut=1`。过期/篡改/重复/已消费/跨 profile/provider/切换会话一律固定 `/#/login?logout=failed`，不误删新会话、不把已消费重复报成功；已独立撤销的会话回跳只原子消费 state 为 `session-absent`（无成功审计/不返回 loggedOut=1）。隧道网关不采用固定 URL 匿名放行；仅当正常 gateway 认证/connect 已授权并把精确 `POST /api/starter/auth/logout/unified` 转发到绑定 app 后，网关从该受信 broker-bound app 的 200 响应校验固定 callback URI/43 字符 state/≤5min expiry，在控制面追加迁移 `0023_tunnel_logout_pending.sql` 记录绑定既有 gateway session hash、app/routing revision、host、tenant/owner、服务端 `issuedAt` 顺序与 state hash 的一次性 pending 上下文；后到旧响应不会覆盖较新 RP state（仅严格更新 issuedAt 才 supersede，旧/同序响应 fail-closed 保留现有 pending）。`GET /api/starter/auth/logout/callback` 必须携带恰好一个有效 `__Host-starter_gateway` cookie 和闭集单 `state` query；网关不重跑 IdP introspection，但仍校验未过期 gateway session、app/site/entry/target、approved device 与 watch/fence，并在拨号前原子消费一次 pending（仅本请求 lease 可续验），所有缺失/过期/重放/跨目标错误在 broker 拨号前拒绝；app 仍独立校验服务端 RP state/session 绑定并只返回固定页面。不支持 `end_session_endpoint`（或旧 provider 未重新测试保存、端点策略不合法）时返回 409 `unified_logout_unsupported` 且不清本地会话；provider 要求 `id_token_hint` 或行为不兼容时同样 fail-closed，不保存 ID token 绕过。Starter 不提供 Front-Channel/Back-Channel Logout；统一退出只完成当前 RP 的本地清理与发起 IdP 原生退出，其他 RP 的既有本地会话不会被同步推送撤销，仍按下一次逐请求 introspection/本地到期失效（真实 Keycloak 三 RP 测试记录实际结果/剩余期，不承诺全局 ≤10 秒）。禁用账号/provider 后回跳只做本人精确绑定会话清理，不恢复身份/授权。部署须有稳定 public origin；开发显式设置 STARTER_PUBLIC_BASE_URL，例如 http://127.0.0.1:28187/api。

CI 保留一次性 Keycloak，并用 ZITADEL 成熟 OP fixture 覆盖第二 provider、无 introspection、PKCE/code/refresh/rotation/失败/并发，不自己实现 OP 协议。定向入口：`go test ./internal/starter/oidcauth ./internal/starter/oidchttp ./internal/starter/identityhttp`。浏览器 Keycloak 用 `scripts/test-e2e.mjs --suite oidc` 专项，不能用 mock UI 替代；资源准备见 [操作手册](operations.md) 与 [测试说明](testing.md)。

## 隧道下的标准 HTTPS 示例

控制台和两个目标都运行同一套 Go Starter，各自持有数据库、在线 provider、加密密钥和会话。
示例复用 `identityhttp`、`oidcauth`、`providers`、`oidcclient` 和 `oidchttp`。
OAuth2 负责 code + S256，go-oidc 验证 ID token，ZITADEL 处理 introspection。
目标的 projects 服务只读取本地 Principal。接入其他产品时由其自身的 RP 实现同等校验。
公网请求、回调和 IdP 走 HTTPS，Agent 访问示例目标也验证 HTTPS 证书和主机名。

### 配置与权限

以下是私有验收网络的示例名称。每次新建业务 Realm，issuer 固定为
`https://idp.tunnel.test:8443/realms/<realm>`，三个部署逐字使用相同 issuer。
master 仅用于一次性环境管理。真实部署替换为组织管理的稳定 HTTPS 地址。

| 部署 | STARTER_PUBLIC_URL 和唯一 Web Origin | 独立 client ID 和预期 audience | 同一合成人员的 alpha 权限 |
| --- | --- | --- | --- |
| 控制台 | https://control.tunnel.test:8443 | starter-tunnel-control | 管理自己的站点、设备、应用并 connect |
| A | https://edge-a.tunnel.test:8443 | starter-tunnel-a | 自己的项目读写 |
| B | https://edge-b.tunnel.test:8443 | starter-tunnel-b | 项目只读，直接 POST 也拒绝 |

1. 在业务 Realm 为每个部署新建 confidential client，分别生成 secret。只启用标准授权码流程，
   强制 S256，关闭 implicit、direct grants 和 service accounts。每端 scope 为
   `openid profile email`。配置 audience mapper 将本端 client ID 加入 access token
   与 introspection 响应。ID token 的 aud 必须包含本 client，多 audience 时要求匹配的 azp。
2. 逐端设置公开地址和独立密钥，按上文通过平台管理员测试并保存 provider。
   将该端唯一 redirect URI 设为 `<STARTER_PUBLIC_URL>/api/starter/auth/oidc/<本端 provider ID>/callback`。
   统一退出还要求 IdP client 显式登记固定 post logout redirect URI
   `<STARTER_PUBLIC_URL>/api/starter/auth/logout/callback`（Keycloak client 属性
   `post.logout.redirect.uris`，精确 origin，不用通配/跨端；Starter 不调用 IdP 管理 API 自动登记）。
   不允许通配符、跨端 callback 或由请求选择 issuer。内网解析的 IdP 还需精确 SSRF 白名单和受信 CA。
3. 用各端登录按钮完成实际回调，核对 issuer/sub 对应的本地账号 ID，分别办理成员和角色授权。
   仅有外部角色或控制台 connect 时没有目标项目权限。示例保留 mixed 的本地入口，
   不根据 Host、query 或 IdP 故障改选认证方式。只允许外部登录时按上文验证替代登录路径后切换 oidc。
4. 应用本地退出只清本端会话；再次点击登录会产生新 state、nonce、PKCE 和 code，
   Realm 会话仍有效时可以免输密码。需要重新认证、MFA 或 consent 时以 Realm 策略为准。
   统一退出由账号菜单显式发起，经 Keycloak 原生 logout 确认页结束该 Realm SSO；不保存
   ID token hint，不提供反向/后台退出，其他应用已有本地会话不被同步推送撤销，下一次请求
   按 introspection/本地到期处理，重入需重新密码认证。这里的共享仅限浏览器向同一个
   Keycloak 发送它自己的 SSO Cookie。独立应用不交换令牌、Cookie 或身份头，未覆盖共享入口、
   受限 HTTP 或跨浏览器 SSO。

### 版本与准入

固定 [Keycloak 26.8.3](https://github.com/keycloak/keycloak/releases/tag/26.8.3)、
[内置 keycloak.v2 登录主题](https://github.com/keycloak/keycloak/tree/26.8.3/themes/src/main/resources/theme/keycloak.v2/login)
和默认 browser flow。镜像原始 index、Linux AMD64 与 ARM64 各自的 manifest 和 config 在
`contracts/advanced/keycloak26`，执行 digest 见 `scripts/runtime-env/tunnel-images.mjs`。
这是兼容性基线。生产准入还需核对[官方发布信息](https://www.keycloak.org/downloads)和安全公告；
私有单机测试数据库、合成口令和测试域名不能用于生产。

| 场景 | 适用范围 |
| --- | --- |
| 普通密码 | 同一 Chromium 上下文，控制台 → A → B，逐端授权，统计密码与 OTP 提交，验证 A 退出及显式返回 |
| 原生认证兼容 | 固定fixture一次完成IdP原生必要动作，检查本项目回调、bare JIT及本地权限；测试进程处理合成材料，禁止公开seed或验证码接口。不重复验收KC锁定阈值、改密及错误OTP策略 |
| 强制 MFA | MFA、注册、取码和恢复由组织的IdP方案负责；本项目保留正常原生交互和组织策略，不实现其算法或终端渠道，也不把渠道建设当作隧道功能待办 |
| 其他策略 | 自定义主题、Passkey、外部联邦、邮件验证或恢复、其他 required actions、动作中途取消与过期均未认证兼容。要求这些能力时先在隔离环境扩充验证 |
| 生命周期 | Keycloak 每请求 introspection，无静默 refresh。连接异常拒绝当前请求，恢复后仍有效的会话可重新检查。inactive 会撤本地会话。无端点 refresh/轮换由独立 ZITADEL OP 验证 |
| 退出与吊销 | 本端退出、控制台退出、统一退出、远端人员停用和 Realm 全局退出是不同操作。统一退出（RP-Initiated Logout）只对发现并校验 `end_session_endpoint` 且显式登记固定回跳 URI 的 provider 提供；Keycloak 原生确认页/无 `id_token_hint` 行为以真实三 RP 测试为准，其他 provider 或需要 hint 的情况明确 unsupported/fail-closed。未提供 front/backchannel logout，其他 RP 既有会话剩余期取决于逐请求 introspection/本地到期，不承诺十秒全局退出 |

升级时核对新补丁公告和主题动作，更新镜像 digest 与原始元数据，在一次性 Realm 重跑
   `oidc`、`tunnel-oidc` 及 Go 身份测试。认证回调、本地身份/权限、
   SDK校验或撤销集成失败会阻止切换；IdP独立策略回归不替代本项目验收。
回退前确认旧补丁仍满足安全要求，从升级前备份恢复匹配版本的隔离实例验证后再切换，
不得直接用旧二进制连接升级后的数据库。

### 标准 HTTPS 的密钥维护和退出边界

适用于上面的三个独立站点和 Keycloak 26.8.3 单节点测试 Realm。由各部署的平台管理员维护本端 provider，
由 Realm 管理员维护 IdP。两者均需独立于待操作客户端的可用管理路径。普通人员只操作自己的登录和退出。
以下步骤不轮换 Starter 的存储加密密钥，也不改变本地成员、角色或 issuer/sub 绑定。

1. 逐端安排维护窗口，确认 issuer、client ID、精确回调与 provider ID。先停用本端 provider，
   再在 Keycloak 为该 client 重新生成秘密，使用受控渠道交付。使用原 provider 的新版本在线测试、
   保存并启用。连接测试仅验证 discovery/JWKS。使用专用测试账号实际重新登录并检查受保护请求和写权限后才切下一端。
   出错时保持或重新置为停用，核对密钥版本并修复。不要回填已退役的秘密或自动重放写操作。
2. 故障演练故意先在 IdP 换密，观察旧秘密导致应用受保护请求返回 503，再停用、更新并恢复原 provider。
   停用清除该端待完成流程和会话，旧会话返回 401。A 或 B 换密时另一应用仍可读。
   控制台换密影响两侧入口，恢复后需重新建立连接。每轮核验 A 本人写入成功、B 可读但写入被拒。
3. 按 [Keycloak Realm 密钥轮换说明](https://www.keycloak.org/docs/latest/server_admin/index.html#rotating-keys)
   增加更高优先级的签名键，确认活动 kid 变化，保留旧公钥用于过渡。验证新登录与仍有效的旧会话，
   等待相关 token 和 SSO cookie 到期后再退役旧键。测试专门提前退役临时 RS256 键，恢复原活动键，
   检查使用临时键的 A 被拒，B 和控制台仍有效，A 经新流程恢复。实际泄露事件须按组织策略立即撤销，
   不得恢复已泄露的键。此测试不证明分布式 JWKS 缓存会同步失效。

| 操作 | 真实检查与边界 |
| --- | --- |
| A 本地退出 | A 会话失效，B、控制台和 IdP SSO 仍可用。再次点击登录走 A 自己的新 code flow |
| 控制台本地退出 | 控制台和原入口拒绝请求。显式登录并重新打开入口后，仍在有效期内的独立 A/B 会话可用 |
| Keycloak 管理员注销该用户全部会话 | 核对服务端会话清空，控制台下一次请求拒绝。重新输入密码后重新进入，A/B 旧会话也必须拒绝，各自重新登录 |
| Keycloak 停用人员 | 控制台下一请求被拒，IdP 仍列出原会话。恢复人员前显式注销该用户全部会话并确认清空，再重新登录。仅停用不能证明注销，未发起检查的独立应用可能仍持有本地会话 |

Starter 现提供标准 RP-Initiated Logout（AC60 独立切片）：账号菜单独立“统一退出”，通过
server-issued single-use state、固定 `post_logout_redirect_uri` 和 IdP 原生确认页结束该 Realm SSO；
不保存/发送 `id_token_hint`，不要求其他 IdP 都支持无 hint 行为；不支持时保留本地退出并明确失败。
仍**未提供 Front-Channel 或 Back-Channel Logout 联动**，也不提供同步撤销其他 RP 本地会话的保证。
管理员注销只针对指定人员；每个受保护请求都查 introspection，inactive 撤本地会话，通信失败拒绝本次访问。
测试报告的 observedMs 从管理员发起操作到控制台首次观察拒绝，包含管理请求耗时，不能作为远端传播上限；
无请求时不会主动推送清除。统一退出回跳只是浏览器关联与本地清理证明，不签名证明 OP 已全局退出；真实三 RP
测试必须同时核对 Keycloak 用户 session 实际清空、其他 RP 下一次请求/剩余有效期与重新认证行为。
此 profile 登录时的会话截止取本地 TTL、access token、ID token 和绝对期限的最早值，测试 Realm 的
access token 生命周期为 300 秒。具体剩余时间以 `/api/starter/me` 的 `externalSession.expiresAt`、
及新增只读布尔 `externalSession.unifiedLogoutAvailable` 为准。无 introspection 的提供方另按上文短会话
续期合同处理。版本回退、生产多节点传播和同入口 SSO 仍需单独验收。
