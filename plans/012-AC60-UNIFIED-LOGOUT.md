# AC60 标准 HTTPS OIDC 统一退出（RP-Initiated Logout）集中设计

状态：独立切片设计，基线 `origin/main` `feebbe14c96404ed66fa755617995ad24428be50`
（PR #70 合并；树与候选 `faa6b45f...` 相同）。本切片不改变 P4#61 或受限 P6 的 blocked 状态，
不把统一退出当作绕过路径，不操作两个人工预览的登录会话/数据。设计先交 root 早审；常规实现/测试
按此集中边界推进，不逐 helper 停等。

## 1. 范围与明确排除

### 包含
- 通用/隧道标准 HTTPS OIDC 的 **RP-Initiated Logout**：发现可选的
  `end_session_endpoint`，由 RP 把浏览器导航到 IdP 原生 logout 页面；Starter 不代收密码、
  OTP、上游 Cookie，不做登录页/凭据中转，不新增受限网络前通道。
- 保留现有本地退出 `POST /api/starter/auth/logout` 的原语义：只删除当前 Starter 会话并清
  Cookie，不联系 IdP，不退出 IdP SSO，不撤销其他 RP/其他 Starter 会话。
- 新增独立动作“统一退出”：`POST /api/starter/auth/logout/unified` 发起 RP-Initiated
  Logout；固定回调 `GET /api/starter/auth/logout/callback` 只在 IdP 回跳并校验 state/
  会话绑定后删除当前本地会话；显式区分本地退出、来源/解绑/停用、KC 远端 disable/user logout、
  统一 logout。
- 权限、实时账号/逐请求 introspection、Origin/CSRF、state、单次使用、固定回跳、
  无开放重定向；审计记录可区分统一退出。
- 三 RP（控制台/A/B，独立 client、独立 Starter 数据库/密钥/会话）真实合成 Keycloak
  26.8.3 旅程、拒绝路径、实际剩余有效期与失败边界；单元/Go race/PG/完整本地/同源完整 CI。

### 明确排除（不得默认或暗示）
- **不实现 Front-Channel / Back-Channel Logout**，不注册反向/后台退出端点或接收 IdP
  logout token；其他 RP 的既有本地会话不会同步收到推送，其实际剩余有效期按逐请求
  introspection/本地到期合同记录与实测，不能宣称全局 ≤10 秒。
- **不实现 P4 同源共享入口/page context/jar/relay/受限网络代理**，不重试 P4#61 或平台已停止的
  受限前通道，不用统一退出绕过这些 blocked 项。
- 不新增 IdP 管理 API/SCIM/事件监听；不改 Keycloak 固定版本/主题/任意 required action 支持集；
  不改变远端停用传播只能依赖下一次 introspection/refresh 的既有前提。
- 不存 `id_token_hint`/原始 ID token；不新增数据库 schema 或迁移（理由见 §5）。
- 不改变现有本地/密码登录、外部登录绑定、JIT、权限矩阵、P4/P6 契约，不自动合并或部署。

## 2. 现有基线与术语（main 实测/代码边界）

| 操作 | 本切片前已有语义 | 统一退出切片中的声明 |
| --- | --- | --- |
| A 本地退出 `POST /auth/logout` | 删除 A 当前会话并清 Cookie；B/控制台/IdP SSO 可继续；不联系 IdP | **原样保留**，不改成统一退出，不清 IdP Cookie，不撤销 B/控制台 |
| 来源解绑/provider 停用 | 解绑撤该身份会话；provider 停用立即删该 provider 全部 session/flow 并保留绑定 | 不变；独立于 IdP 全局退出，不新增权限 |
| Keycloak 用户 logout/disable、Realm 全局退出 | 通过 IdP 管理；应用每次受保护请求 introspection；disable/logout 后下一次请求拒绝，无请求时无推送 | 不变；没有 backchannel 时不承诺主动推送/≤10 秒；记录实际剩余期限 |
| **统一退出（本切片新增）** | main 未提供 RP-Initiated Logout | 显式独立动作：本地会话在 IdP 回跳 state/绑定校验成功后删除，浏览器经 IdP 原生页面退出该 Realm SSO；不存/不代收 IdP 凭据 |
| 其他 RP 的已有本地会话 | 各自独立 DB/session；逐请求 introspection | 不在统一退出回调中直接删除；其后续请求按 IdP 新状态返回 inactive 撤销或本地到期；实际剩余期由真实三 RP 测试记录，**不支持反向后通道** |
| 逐请求 introspection | 有 `introspection_endpoint` 时每请求 RFC7662，inactive 撤本地会话，故障不放行 | 统一退出发起前仍先走现有多请求路径的实时认证；不得以本地 cookie 清空代替统一退出或掩盖 inactive |

## 3. 标准流程与安全边界

1. **发起** `POST /api/starter/auth/logout/unified`：
   - 必须精确 `Origin`（沿用现有 `originOK`），无 query/body 重定向、issuer、provider、URL
     等用户输入；请求带 query/未知 body 字段即 400，不读取任意 URL。
   - 存在其它固定 profile 的外部 Cookie 时沿用隔离规则（清理/拒绝），绝不回退 local header；
     无当前外部会话 Cookie -> 401，不清本地/不重定向。
   - 先执行现有 `oidcauth.Authenticate`：保留实时账号/绑定/provider revision/逐请求
     introspection/refresh CAS 所有检查。inactive/失效/过期拒绝且不产生 IdP 重定向；上游
     不可用返回 503 且不作本地伪造成功；本地 x-token 不是外部会话，不用于统一退出。
   - 由当前会话的 provider（请求不能指定）读取**运行时已启用且 auth_revision 匹配**的
     discovery 元数据。`end_session_endpoint` 必须存在且在连接测试/发现时已按同一
     SSRF/HTTPS policy 校验；缺失或不可用返回 409 `unified_logout_unsupported`，
     **不删除本地会话、不清 Cookie、不假装已退出**，UI 明示仅可本地退出。
   - 生成至少 256-bit 随机 `state`（43 char opaque），有效期 5 分钟。构造标准
     `end_session_endpoint` URL：`client_id=<provider 固定 client id>`、
     `post_logout_redirect_uri=<受信固定部署回跳>`、`state=<opaque state>`；不发送
     `id_token_hint`。用 URL 参数覆盖而非追加，禁止重复参数/片段/userinfo/任意 host。
   - 固定回跳 URI 只从部署受信 `PublicBaseURL` 派生：`<PublicBaseURL>/starter/auth/logout/callback`；
     不接受请求/query/body/Host/Forwarded 选择，不读取其它环境变量中的任意回跳。IdP client
     必须预先由 operator 显式登记该固定 URI（docs/运维步骤），Starter 不调用 IdP 管理 API 自动登记。
   - POST 不删除本地会话、不写成功退出审计；返回 `{redirectUrl, expiresAt}`（`Cache-Control:
     no-store`），前端只在内存中取 URL 并顶层导航 `window.location.assign`；不写 storage/日志。
     设置 `HttpOnly`、`SameSite=Lax`、`Path=/`、生产 `Secure`+`__Host-` 前缀、Max-Age 300 的
     logout state Cookie；Cookie 值绑定 `state` 与当前会话 token 摘要（不含 raw token/IdP 凭据）。
   - 若用户在 IdP 原生 logout 确认页取消/关闭或 IdP 故障，不产生有效回跳：本地会话保持、无成功
     审计/页面；用户可重试或显式选择本地退出。不会用清本地 Cookie 假装统一退出成功。
2. **IdP 原生退出**：
   - 浏览器顶层导航到 IdP `end_session_endpoint`；IdP 用自身原生页面/SSO Cookie 处理退出与可能的
     确认（Keycloak 26.8.3 在省略 `id_token_hint` 且带 `client_id`/固定回跳时展示原生确认页，需
     用户确认；真实测试记录页面行为）。Starter 不接触密码/OTP/上游 Cookie，不代理/解析 IdP 页面，
     不使用受限网络通道或 P4 同源页面。
   - IdP 验证 client 与登记 `post_logout_redirect_uri` 后，通过顶层 GET 回跳固定 callback 并附
     `state`（标准 RP-Initiated Logout 1.0）。若 IdP 不支持无 `id_token_hint`/不返回 state 或不支持
     该端点，则明确记录 unsupported/失败边界（fail-closed）；不保存 ID token 来绕过。
3. **回跳** `GET /api/starter/auth/logout/callback`：
   - 只接受 query `state`，与 `HttpOnly` logout state Cookie 精确常量时间比较；Cookie 中还包含
     发起时会话的 token 摘要 `binding`，回跳时再与当前外部会话 Cookie 的摘要逐字节常量时间比较。
     任一项缺失/不匹配/过期/重放：清除 logout state Cookie，**不删除当前会话**，只重定向固定安全页
     `<origin>/#/login?logout=failed`。不反射原始 state/URL，不记录原始 state/token。
   - 有效且绑定匹配：原子删除当前 **同一个** 外部 OIDC 会话（按 token_hash+account/profile/
     provider 精确条件），写审计 `session.logout` 且 metadata 区分 `scope:"unified"`、providerId；
     清理本地 session/flow/logout state Cookie；重定向唯一固定
     `<origin>/#/login?loggedOut=1`（无开放重定向）。
   - 回跳不依赖 IdP 二次网络，因此 IdP 不可用/账号已禁用时仍可完成本地会话删除；但 state/绑定
     校验通过前绝不清会话。会话若已在回跳前过期/被撤，仍可按有效 state 幂等清 Cookie/安全返回，
     不重建会话。重放第二次因 state Cookie 已清且绑定的 session Cookie 已清而失败，不修改其它会话。
4. **多 RP / 远端边界**：
   - 每个部署仅删除发起统一退出的当前会话；其他 RP 有各自数据库/密钥/会话，不直接删除。真实
     三 RP 测试在 IdP 确认退出后立即/逐请求核对 A/B/控制台的响应、introspection 结果、实际剩余
     有效期（以 `/starter/me.externalSession.expiresAt` 和 Keycloak 会话/Token 状态为准），并记录
     没有 backchannel/frontchannel 的现实时限；不把本地 ≤10 秒当远端保证。
   - Keycloak 管理员 logout/disable/Realm 全局退出、provider 停用/解绑的既有独立行为与测试保留；
     统一退出不替代这些操作，也不因本地 cookie 清理声称已同步远端 disable。

## 4. 编号验收（AC60-U）与拒绝路径

| 编号 | 验收/必须观察结果 | 验证归属 |
| --- | --- | --- |
| AC60-U1 | 本地退出保持原语义：A 本地退出只删 A 当前会话/Cookie，B/控制台/IdP SSO 保持；重新登录走新 code flow；与统一退出分别路径/审计/ UI | Go/HTTP + 真实三 RP |
| AC60-U2 | 统一退出只接受精确 Origin、无用户重定向/issuer/provider 输入；仅当前会话已启用且 revision 匹配的 provider discovery `end_session_endpoint`；固定回跳只来自部署 `PublicBaseURL`，无开放重定向；端点缺失返回明确 409 unsupported 且本地会话保留 | Go/HTTP 负例 + UI |
| AC60-U3 | 实时身份/逐请求 introspection 保持：inactive/过期/账号禁用/解绑/provider 停用/撤销/错误 Cookie/foreign profile/local x-token 均不能发起 IdP 重定向；网络故障 503 不伪造退出成功；无本端 Cookie 伪装统一退出 | Go/HTTP + 真实 KC |
| AC60-U4 | 标准 RP-Initiated Logout URL：正确 `client_id`、固定 `post_logout_redirect_uri`、随机 `state`、无 `id_token_hint`、无重复/注入参数；跳到 IdP 原生页面，Starter 不代收密码/OTP/上游 Cookie、不代理/不使用 P4 同源入口 | 单元 + 真实 KC |
| AC60-U5 | state/CSRF/绑定/重放：5 分钟一次性随机 state；HttpOnly/Secure(`__Host-` 生产)/SameSite=Lax/Path=/；callback state 与 Cookie 绑定当前 session 摘要常量时间校验；缺失/篡改/过期/重放/会话切换均失败固定页且不删除任何会话/不开放重定向 | Go/HTTP + 三 RP |
| AC60-U6 | 成功回跳：IdP 确认退出后 callback 删除同一本地会话、清 Cookie、写区分审计，固定 `/#/login?loggedOut=1`；本地继续访问 401；未获有效 callback（取消/IdP 故障）本地会话保留且无成功审计/假页面 | 真实 KC + Go/HTTP |
| AC60-U7 | 真实三 RP 旅程：新 owned 合成 KC 单次密码后 control/A/B 独立 client flow、权限 A 写/B 403；A 统一退出经原生 KC 页面确认，KC 用户 session 清空；控制台/B 既有会话下一次请求实际结果/剩余有效期实测并记录；重新进入需新认证，原权限保持；不操作两主人工预览 | `tunnel-oidc`/`oidc` 真浏览器 |
| AC60-U8 | 不支持/拒绝：无 `end_session_endpoint`（或端点因策略不合法在保存时拒绝）时统一退出明确 unsupported，不降级本地冒充；错误 Origin/方法/query/body/无 Cookie/foreign profile/local header/过期/inactive/重放/state 篡改均按上表拒绝；无 token/state/密码进日志或普通证据 | 单元/HTTP/真实 fixture |
| AC60-U9 | 远端边界分开声明与回归：Keycloak 管理员 logout/disable、Realm 全局退出、provider 停用/解绑仍沿独立既有语义/测试；统一退出不提供 front/backchannel，其他 RP 会话剩余有效期按下一请求 introspection/本地到期实测；无 ≤10 秒远端保证；用户模拟 TOTP 验收边界保持 | 既有 lifecycle + 新增 AC60 旅程 |
| AC60-U10 | UI/运维：账号菜单有独立本地退出与统一退出动作（仅在 discovery 支持时展示统一退出；不支持时说明边界，保留本地退出）；保留原本地退出交互/脏草稿确认；operator 文档写明在 IdP client 登记固定 post logout URI；不改部署 Host/Forwarded/TLS/信任 | 真浏览器 + docs + 截图/可访问断言 |
| AC60-U11 | 兼容/权限/schema：旧 provider 无 `end_session_endpoint` 不报错且统一退出 unsupported，重新测试/保存后获得能力；无权限提升（仅本人当前 live 会话退出；无管理员代退/IdP API）；无迁移/无 schema 变更、历史 SQL 字节不改；`/me.externalSession` 仅增加布尔可用性，不泄露 token/密文/原始 state | Go/PG/兼容/迁移检查 |
| AC60-U12 | 精确同 HEAD 完整本地+ownedPG/适用 OIDC/真实三 RP 专项+完整 CI/starter-gate+独立 review；无旧 source 证据挪用；不改主预览/P1/unknown/旧失败；不自动合并/部署；源码 clean/Draft 直到 root/用户合并授权 | 最终固定 SHA 证据与 PR |

## 5. 权限矩阵与 schema 影响

### 权限矩阵（无变化/无提升）
- 不新增角色、动作键或平台/租户权限；统一退出只针对**调用者自己的当前 live 外部会话**，
  不提供管理员退出他人/批量退出/IdP API。
- local header/本地会话不能代替外部 Cookie 发起统一退出；foreign profile Cookie 不能回退；
  provider/账号/绑定/成员实时状态仍按既有授权与认证检查。
- 请求不能指定 `redirect_uri`/`post_logout_redirect_uri`/`issuer`/`provider`/`state`/
  `id_token_hint`；端点来自受信已启用 provider discovery，回跳来自受信部署 `PublicBaseURL`。
- 审计只记录非敏感操作事实（scope/providerId/actor），不记录 raw token/ID token/state/密码/OTP。

### Schema / 迁移影响
- **无 schema 变更、无新迁移**（当前迁移末尾 0021 保持原字节）。不存储 ID token hint / logout
  flow 表：统一退出使用标准 `client_id`（无需保存/暴露 IdP ID token），一次性 state 用
  `HttpOnly` Cookie 绑定当前会话 token 摘要校验；不触碰 `starter_oidc_flows` 的
  `purpose IN ('login','link')` 既有约束。
- `starter_oidc_providers.discovery_json` 复用既有 JSON 字段保存可选 `end_session_endpoint`
  （由 discovery 结果写入，无新列/backfill）；旧 provider 行缺该字段时安全退化为 unsupported，
  operator 重新测试/保存（发生 connection metadata 检查，按既有 auth_revision 语义处理）后获得
  能力；不会自动改旧记录或启动迁移。
- `/starter/me.externalSession` 增加派生只读布尔 `unifiedLogoutAvailable`（由 provider
  discovery/端点与其能力计算）；不改会话数据结构/存储。
- 若某 IdP 明确要求 `id_token_hint` 或不能在无 hint 下安全 logout，本切片不存 token 绕过：
  判定 unsupported/明确边界，记录为后续扩展（不纳入当前承诺）。

## 6. 库与实现接缝（优先成熟库/标准端点）
- 继续使用 `github.com/coreos/go-oidc/v3` discovery/JWK、`github.com/zitadel/oidc/v3` 客户端
  资源/introspection、`golang.org/x/oauth2`；`Metadata` 仅扩可选
  `end_session_endpoint` 并用既有同一 SSRF/HTTPS `check` 校验。logout URL 仅做标准
  `net/url` 参数构造（无自研 OP/签名/令牌协议）；不引入新依赖。
- `oidcclient.Client` 增加窄标准 endpoint URL 构造；`providers` 连接测试/保存持久化
  discovery 可选端点；`oidcauth` 增加统一退出开始/回跳完成服务（live 认证复用、state 绑定、
  精确删当前 session、审计 metadata）；`identityhttp` 增加 POST 发起与固定 GET callback 路由
  （Origin/参数拒绝/Cookie 安全属性/固定重定向）；`identityadmin` 的 `/me.externalSession`
  返回派生布尔；Vue 账号菜单/API/中英文文案增加独立动作；Keycloak fixture client 与
  operator 文档登记固定 `post.logout.redirect.uris`（standard fixture 与 tunnel 三 client 各自
  精确 origin，不 wildcard/不跨端）。
- 不改 `oidchttp` 后通道 connector/受限前通道；不新增监听/代理/凭据中转；不触碰 P4/P6 代码。

## 7. 测试与验证计划（同一 HEAD）
- 定向 Go 测试（单元/HTTP/service/provider/discovery 负例）、`go test -race` 适用包、
  `node --test` 脚本/前端状态测试；新增真实三 RP Keycloak 统一退出 journey（新 owned synthetic
  fixture；不操作两个主人工预览）及拒绝/取消/过期/不支持端点/取消确认/remote 边界实测。
- 固定 clean candidate 后按 main 门禁执行完整本地 `bash scripts/verify.sh`（含 owned
  PostgreSQL）及适用 OIDC/tunnel-oidc/嵌入 strict-TLS/隔离/预览等专项，再跑完整同源 CI 与
  starter-gate（不 partial 冒充；旧失败与未知保持原记录）；root 集中 review 后按用户授权决定合并，
  不自动合并/部署。
- 本设计本身先给 root 早审；不因等待而停止无阻断的常规实现/单元/真 fixture 开发，但如 root
  改变身份/会话信任边界假设则按反馈收敛后再进入最终门禁。
