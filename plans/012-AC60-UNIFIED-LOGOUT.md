# AC60 标准 HTTPS OIDC 统一退出（RP-Initiated Logout）集中设计

状态：独立切片设计（root 早审后收敛版），基线 `origin/main`
`feebbe14c96404ed66fa755617995ad24428be50`（PR #70 合并；树与候选 `faa6b45f...`
相同）。本切片不改变 P4#61 或受限 P6 的 blocked 状态，不把统一退出当作绕过路径，不操作
两个人工预览的登录会话/数据。root 早审反馈要求：服务端可验证 state 期限/完整性/单次
消费、profile/session/provider/auth_revision 绑定、并发/审计原子性、callback 封闭输入；
据此本版改用追加 schema 的服务端 logout state 记录（见 §5/§8），不再采用 cookie 自证
state 或“Cookie 清掉即单次”的草稿方案。

## 1. 范围与明确排除

### 包含
- 通用/隧道标准 HTTPS OIDC 的 **RP-Initiated Logout**：发现可选的
  `end_session_endpoint`，由 RP 把浏览器导航到 IdP 原生 logout 页面；Starter 不代收密码、
  OTP、上游 Cookie，不做登录页/凭据中转，不新增受限网络前通道。
- 保留现有本地退出 `POST /api/starter/auth/logout` 的原语义：只删除当前 Starter 会话并清
  Cookie，不联系 IdP，不退出 IdP SSO，不撤销其他 RP/其他 Starter 会话。
- 新增独立动作“统一退出”：`POST /api/starter/auth/logout/unified` 发起请求并建立服务端
 一次性 logout state；`GET /api/starter/auth/logout/callback` 只在 IdP 回跳后按服务端
  state/期限/绑定校验完成原子清理；显式区分本地退出、来源/解绑/停用、KC 远端
  disable/user logout、统一 logout。
- 权限、实时账号/逐请求 introspection、Origin/CSRF、state、单次消费、固定回跳、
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
- 不存 `id_token_hint`/原始 ID token；**不向 `starter_oidc_flows` 强塞 purpose='login'/'link'**；
  不修改历史迁移字节；新增服务端 logout state 表通过追加迁移 0022 显式引入（§5）。
- 不改变现有本地/密码登录、外部登录绑定、JIT、权限矩阵、P4/P6 契约，不自动合并或部署。

## 2. 现有基线与术语（main 实测/代码边界）

| 操作 | 本切片前已有语义 | 统一退出切片中的声明 |
| --- | --- | --- |
| A 本地退出 `POST /auth/logout` | 删除 A 当前会话并清 Cookie；B/控制台/IdP SSO 可继续；不联系 IdP | **原样保留**，不改成统一退出，不清 IdP Cookie，不撤销 B/控制台 |
| 来源解绑/provider 停用 | 解绑撤该身份会话；provider 停用立即删该 provider 全部 session/flow 并保留绑定 | 不变；独立于 IdP 全局退出，不新增权限 |
| Keycloak 用户 logout/disable、Realm 全局退出 | 通过 IdP 管理；应用每次受保护请求 introspection；disable/logout 后下一次请求拒绝，无请求时无推送 | 不变；没有 backchannel 时不承诺主动推送/≤10 秒；记录实际剩余期限 |
| **统一退出（本切片新增）** | main 未提供 RP-Initiated Logout | 显式独立动作：POST 建立服务端一次性 state 并返回 IdP 原生 URL；IdP 回跳 GET 校验 state/期限/绑定后原子完成本地清理与审计；不存/不代收 IdP 凭据 |
| 其他 RP 的已有本地会话 | 各自独立 DB/session；逐请求 introspection | 不在统一退出回调中直接删除；其后续请求按 IdP 新状态返回 inactive 撤销或本地到期；实际剩余期由真实三 RP 测试记录，**不支持反向后通道** |
| 逐请求 introspection | 有 `introspection_endpoint` 时每请求 RFC7662，inactive 撤本地会话，故障不放行 | 统一退出发起前仍先走现有实时认证；不得以本地 cookie 清空代替统一退出或掩盖 inactive |

## 3. 标准流程与安全边界（服务端 state 版）

1. **发起** `POST /api/starter/auth/logout/unified`：
   - 必须精确 `Origin`（沿用现有 `originOK`），无 query/body 重定向、issuer、provider、URL
     等用户输入；请求带 query/任意 body 字节即 400，不读取任意 URL。
   - 存在其它固定 profile 的外部 Cookie 时沿用隔离规则（清理/拒绝），绝不回退 local header；
     无当前外部会话 Cookie -> 401，不清本地/不重定向。
   - 先执行现有 `oidcauth.Authenticate`：保留实时账号/绑定/provider revision/逐请求
     introspection/refresh CAS 所有检查。inactive/失效/过期拒绝且不产生 IdP 重定向；上游
     不可用返回 503 且不作本地伪造成功；本地 x-token 不是外部会话，不用于统一退出。
   - 由当前会话的 provider（请求不能指定）读取**运行时已启用且 auth_revision 匹配**的
     discovery 元数据。`end_session_endpoint` 必须存在且在连接测试/发现时已按同一
     SSRF/HTTPS policy 校验；缺失或不可用返回 409 `unified_logout_unsupported`，
     **不删除本地会话、不清 Cookie、不假装已退出**，UI 明示仅可本地退出。
   - 生成至少 256-bit 随机 `state`（43 char opaque）；在 DB 事务中：
     * 清理过期（`expires_at<=now`）logout state；
     * 删除/失效该 profile+同一 session 的旧未消费 logout state（重新发起后旧 state 不再有效）；
     * 写入 `starter_oidc_logout_states`：`state_hash=passwordauth.Hash(state)`（唯一 PK）、
       `auth_profile=s.profile`、`provider_id=p.ID`、`provider_auth_revision=p.AuthRevision`、
       `account_id=row.AccountID`、`session_hash=row.TokenHash`（与当前 session 行
       `provider_auth_revision` 一致）、`created_at=now`、`expires_at=now+5m`、
       `completed_at=NULL`、`outcome=NULL`、`audit_event_id=NULL`。
   - Begin 在 `identitystore.Locked` 事务内重新核对当前 session 行(account/profile/provider/
     provider_auth_revision/kind oidc)、enabled provider 同 revision、enabled 非删账号，再
     删除旧 pending/插入新 state；新发起 commit 后旧 state 不再可完成。
   - 服务端记录是签发/期限/完整性/单次消费的唯一权威来源；Cookie 只携带随机 raw state，
     **不再把 caller 自带的 session hash/binding 字符串当已发起证明**。Cookie 属性：
     `HttpOnly`、`SameSite=Lax`、`Path=/`、生产 `Secure`+`__Host-` 前缀、Max-Age 300；
     Cookie MaxAge 不是安全期限，过期由 DB `expires_at` 判定；客户端改时间/Cookie 不延长。
   - 构造标准 `end_session_endpoint` URL：`client_id=<provider 固定 client id>`、
     `post_logout_redirect_uri=<受信固定部署回跳>`、`state=<opaque state>`；不发送
     `id_token_hint`；用 URL 参数覆盖而非追加；不许重复参数/片段/userinfo/任意 host。
     固定回跳 URI 只从部署受信 `PublicBaseURL` 派生：
     `<PublicBaseURL>/starter/auth/logout/callback`（与 route 前缀 `/api` 精确一致，不手写错层）；
     不接受请求/query/body/Host/Forwarded 选择。IdP client 必须由 operator 预先显式登记该
     精确 URI；Starter 不调用 IdP 管理 API 自动登记。
   - POST 不删除本地会话、不写成功退出审计；返回 `{redirectUrl, expiresAt}`
     （`Cache-Control: no-store`），前端只在内存中取 URL 并顶层导航
     `window.location.assign`；不写 storage/日志。若用户在 IdP 原生页面取消/关闭或 IdP
     故障，不产生有效回跳：本地会话保持、无成功审计；state 到期自动失效（可安全清 Cookie），
     用户可重试或显式选择本地退出。不会用清本地 Cookie 假装统一退出成功。
2. **IdP 原生退出**：
   - 浏览器顶层导航到 IdP `end_session_endpoint`；IdP 用自身原生页面/SSO Cookie 处理退出与
     可能的确认（Keycloak 26.8.3 在省略 `id_token_hint` 且带 `client_id`/固定回跳时展示原生
     确认页，需用户确认；真实测试记录页面行为）。Starter 不接触密码/OTP/上游 Cookie，不
     代理/解析 IdP 页面，不使用受限网络通道或 P4 同源页面。
   - IdP 验证 client 与登记 `post_logout_redirect_uri` 后，通过顶层 GET 回跳固定 callback 并附
     `state`（标准 RP-Initiated Logout 1.0；若实际 KC 26.8.3 另回传需封闭处理的已知参数，
     以真实三 RP 测试为准并更新本设计的封闭清单，不放宽任意参数）。若 IdP 不支持无
     `id_token_hint`/不返回 state 或不支持该端点，则明确记录 unsupported/失败边界
     （fail-closed）；不保存 ID token 来绕过。
3. **回跳** `GET /api/starter/auth/logout/callback`：
   - **严格输入**：只注册 GET（错误 method 返回框架 404/明确拒绝，绝不清理）；完整 query
     封闭、只允许恰好一个 `state` 参数（重复 key/重复 value/任何未知/额外参数、空/超 64 字符/
     非 opaque state、query 超限一律固定失败）；重复 logout state Cookie/缺失/空值/超限
     拒绝；不反射原始 state/URL，不记录 raw state/token。
   - 不调用 `Authentication`/`Authenticate`/introspection/IdP 网络：回调必须能在 IdP 已完成
     logout、逐请求 introspection 已 inactive、账号/provider 已停用时只凭有效服务端待完成
     state + 当前会话 Cookie 绑定完成受限本地清理，不恢复身份/授权、不重建会话/flow。
   - 服务端按 `passwordauth.Hash(query state)` + `auth_profile` 查询 state 记录，并校验：
     query state 与 logout state Cookie 常量时间相等；记录存在、未过期（服务端 UTC
     `expires_at>now`）、`completed_at IS NULL`、provider_id/provider_auth_revision/
     account_id/session_hash 与当前会话 Cookie 摘要的绑定。状态过期、复制旧 Cookie/交换
     state、跨 profile/provider、会话切换、已消费 state、重新发起后的旧 state 均失败：
     可安全清理 logout state Cookie，但绝不改当前/新会话，绝不返回 `loggedOut=1`；
     不写新的成功 `session.logout` 审计。
   - 完成分为确定结果：
     * **completed（正常统一退出完成）**：当前会话 Cookie 摘要匹配 state.session_hash，
       在 `identitystore.Locked` 既有命名空间锁事务内：
       1) 条件更新 state：`UPDATE ... SET completed_at=now, outcome='completed',
          audit_event_id=UUID WHERE state_hash=? AND auth_profile=? AND provider_id=?
          AND provider_auth_revision=? AND account_id=? AND session_hash=?
          AND expires_at>now AND completed_at IS NULL`，RowsAffected 必须为 1；否则返回
          已消费/过期失败，不碰 session；
       2) 条件删除**同一个**会话：`DELETE FROM starter_sessions WHERE auth_profile=?
          AND token_hash=? AND kind='oidc' AND account_id=? AND provider_id=?
          AND provider_auth_revision=?`，RowsAffected 必须为 1；若为 0（会话在本事务前已被
          独立撤销）则回滚本事务，转入 session-absent 处理，绝不写 completed/成功审计；
       3) 同事务以同一预定 UUID 写审计 `session.logout`（`AuditEventWithID`；state
          `audit_event_id` 与审计行 id 相等），metadata 明确 `{scope:"unified",providerId,
          providerAuthRevision}`（不含 token/state/密码/OTP）；审计失败则整个事务回滚，
          session 不删、state 不消费、不返回成功；
       4) 提交后清本地 session/flow/logout state Cookie，重定向唯一固定
          `<origin>/#/login?loggedOut=1`。并发两个有效 callback 由条件 UPDATE 保证最多一个
          completed，最多一条成功审计；其余返回已消费固定失败。
     * **session-absent（会话已在回调前独立撤销/过期/来源禁用删除，或并发撤销）**：仅在
       没有匹配当前会话 Cookie（或匹配但事务发现会话已不存在）时，条件更新 state
       `completed_at=now, outcome='session-absent', audit_event_id=NULL`（单次消费），不删除
       任何其它会话、不写 `session.logout` 成功审计、不声称该 state 证明了 IdP logout；
       清 logout state/session Cookie（幂等安全清理）后重定向固定
       `<origin>/#/login?logout=failed`。已消费/过期/篡改的再次回跳同样固定失败，**绝不因
       已消费而再次报 success/loggedOut=1**。
     * 若当前 session Cookie 摘要与 state.session_hash 不符（切换会话/旧 state 附着新登录），
       在任何 DB 变更前失败，保留新登录会话与旧 state（至过期清理）。
   - **隧道网关真实跨 gateway/RP 的退出完成上下文（修订，取代匿名路径草稿）**：真实三 RP
     发现 edge 应用经既有控制面隧道网关访问；IdP 退出后逐请求 introspection inactive，普通
     gateway Verify 会先于 app 拒绝回跳。**不采用固定 URL 匿名放行**（不按 Host 对任意
     enabled app 开放同一路径），而由网关与 RP 建立一次性待完成上下文：
     * **产生/存哪**：仅当网关已经按原有 gateway cookie/principal/connect/device/fence 正常
       授权并把精确 `POST /api/starter/auth/logout/unified` 转发到已绑定 app 后，网关观察该
       可信 broker-bound app 的 200 JSON 响应 `{data:{redirectUrl,expiresAt}}`；严格校验
       redirectUrl 的 `client_id`、`post_logout_redirect_uri` 必须逐字等于当前
       `https://<request host>/api/starter/auth/logout/callback`、43 字符 opaque `state`、
       `expiresAt` 在未来且不超过 5 分钟；在控制面 tunnel DB 的追加迁移 0023 表
       `starter_tunnel_logout_pending` 写入一次性上下文：`state_hash`（SHA-256，主键）、
       `gateway_session_hash`（既有 `__Host-starter_gateway` token 的既有 hash 函数）、
       `application_id`、`application_version`(routing revision)、`public_host`、`tenant_id`、
       `owner_id`、`created_at`、`expires_at=min(RP expiresAt, gateway session expires_at,
       session_expires_at, now+5m)`、`consumed_at/consumed_token`。同 gateway session/app/host
       新发起事务内删除旧 unconsumed pending 再插入；partial unique index
       `(gateway_session_hash,application_id,public_host) WHERE consumed_at IS NULL` 防双 pending。
       该记录由网关在可信上游响应上产生，不信任浏览器/应用自填的 header/body 声明；仅精确
       POST unified 和实际绑定的 app/gateway session 能产生，普通响应不产生。RP 响应携带
       服务端 `issuedAt/expiresAt`；只有严格更新 `issuedAt` 的受信响应才 supersede 当前
       unconsumed pending，反序/同序旧响应返回 sentinel 并保留现有 pending（旧响应 fail-closed）；
       Record/Verify/Consume 使用既有 `identitystore.Locked` namespace 写锁，事务取得锁后读
       当前时间并在 Consume 条件 UPDATE 前再次重校时间/session 期限；Db 约束错误保留原错且
       不隐式重试。observer 仅接受 application/json，受 request/lease cancellation 与有限等待
       （2s/16KiB）约束，超限/坏 JSON/错 contenttype/读取中断保留原 body 字节/Close 语义并
       不写 pending；URL query 用 `url.ParseQuery` 严格检查错误。
     * **谁验证/失效**：精确 `GET /api/starter/auth/logout/callback` 必须携带恰好一个有效
       `__Host-starter_gateway` cookie（不再匿名），封闭 query 仅允许恰好一个 43 字符 `state`
       （重复/未知/超限/非法在拨号前拒绝）；网关不重跑 OIDC introspection，但必须按
       gateway token hash+host 查到未过期 gateway session，核 app enabled/deleted、site
       enabled/deleted、routing_version 等于 session.ApplicationVersion、website-independent
       entry 准入、受信 target、approved agent/device connection、watch/fence；再按
       `state_hash + gateway_session_hash + application_id/version + public_host + owner/tenant`
       查到未过期且未消费 pending（过期/缺失/重放/跨 app/host/session/state 在 broker 拨号前
       拒绝）。所有 lease/fence 通过后、真正 proxy/broker 拨号前，原子条件 UPDATE
       `consumed_at=now, consumed_token=本次请求随机64hex WHERE ... AND consumed_at IS NULL
       AND expires_at>now` 且 RowsAffected=1；若为0拒绝不拨号；本请求 lease 续验只接受同一
       consumed_token，其他请求和新请求不能复用；消费后上游 callback 仍必须通过 app 自己的
       RP 服务端 state/TTL/session 绑定与严格输入校验，只返回固定页面。任何 gateway 侧
       缺失/过期/重放/跨目标错误都在 dial 前拒绝，不依赖上游 HTTP 403 兜底，不放宽 fence，
       不加通用 anonymous-path 配置，不由 app 请求声明可信 RP。
     * **清理/恢复**：pending 表追加在 0023（不改历史 migration/不碰 0012 flow）；expiry 索引；
       Record/消费/清理触发有界过期删除（最多100，无后台服务）；`tunnel-grants.sql` 与 fixture
       副本增加最小 SELECT/INSERT/UPDATE/DELETE；tunnel schema check、verify-delivery、
       restore/evolution 表清单、offline `ResetGatewaySessions` 在既有表锁顺序中清除
       pending/sessions/tickets 并报告，恢复/重置后旧 pending 不复活。该接缝属于既有
       main tunnel gateway 的退出清理扩展，不是 P4 #61 共享入口/受限浏览器前通道；若 root
       判定触及其 blocked 范围即停止此路径，仅保留独立 RP 直达部分。
   - 回跳不依赖 IdP 二次网络；不恢复身份/授权；不复活 provider/account/session/flow；
     state 行与审计元数据均不进入普通 artifact/日志。

## 4. 编号验收（AC60-U）与拒绝路径

| 编号 | 验收/必须观察结果 | 验证归属 |
| --- | --- | --- |
| AC60-U1 | 本地退出保持原语义：A 本地退出只删 A 当前会话/Cookie，B/控制台/IdP SSO 保持；重新登录走新 code flow；与统一退出分别路径/审计/ UI | Go/HTTP + 真实三 RP |
| AC60-U2 | 统一退出只接受精确 Origin、无用户重定向/issuer/provider 输入；仅当前 live 会话已启用且 revision 匹配的 provider discovery `end_session_endpoint`；固定回跳只来自部署 `PublicBaseURL + /starter/auth/logout/callback` 与实际 route 精确一致；无开放重定向；端点缺失 409 unsupported 且本地会话保留 | Go/HTTP 负例 + UI + 真 route 测试 |
| AC60-U3 | 实时身份/逐请求 introspection 保持：inactive/过期/账号禁用/解绑/provider 停用/撤销/错误 Cookie/foreign profile/local x-token 均不能发起 IdP 重定向；网络故障 503 不伪造退出成功；无本端 Cookie 伪装统一退出；回调不重新走 Authentication 且能在 inactive/禁用后完成受限本人清理 | Go/HTTP + 真实 KC |
| AC60-U4 | 标准 RP-Initiated Logout URL：正确 `client_id`、固定 `post_logout_redirect_uri`、随机 `state`、无 `id_token_hint`、无重复/注入参数；跳到 IdP 原生确认页，Starter 不代收密码/OTP/上游 Cookie、不代理/不使用 P4 同源入口；不默认其他 provider 均支持 | 单元 + 真实 KC |
| AC60-U5 | 服务端 state 期限/完整性/单次消费：DB 记录签发时间/5分钟期限/随机 state hash/profile/session/provider/auth_revision；客户端时间/Cookie MaxAge 篡改无效；过期、复制旧 Cookie 回传、重新发起后旧 state（superseded）、跨 profile/provider、切换会话、独立撤销后重授/恢复的旧材料、并发两个 callback 均确定性失败/不误删新会话/不重复成功审计；失败仅允许幂等安全清 Cookie，不把已消费重复报新成功 | Go/service/HTTP（DB 故障/时间/并发测试）+ 三 RP |
| AC60-U6 | 原子完成/审计：条件 UPDATE state + 条件 DELETE 精确同一 session + 审计在同一事务；RowsAffected 校验；审计注入失败时 session/state 全回滚且不返回成功；并发只有一次 completed/一条成功审计；session-absent 与 completed 分离（session-absent 不写成功审计/不返回 loggedOut=1）；幂等清 Cookie ≠ 完成证明 | Go 事务/失败注入/PG + 三 RP |
| AC60-U7 | 回跳严格输入/固定结果：GET only、完整 query 封闭只允许单一 `state`、重复/未知/超限/非法 state、重复/缺失 Cookie 拒绝；state cookie 仅随机 state；成功仅固定 `/#/login?loggedOut=1`，失败/过期/已消费/session-absent 固定 `/#/login?logout=failed`；无开放重定向/无反射/无敏感日志 | Go/HTTP + 三 RP 实际 route |
| AC60-U8 | 真实三 RP 旅程：新 owned 合成 KC 26.8.3 单次密码后 control/A/B 独立 client flow、权限 A 写/B 403；A 统一退出经原生 KC 确认，KC 用户 session 清空；控制台/B 既有会话下一次请求实际结果/剩余有效期实测并记录；重新进入需新认证，原权限保持；不操作两主人工预览 | `tunnel-oidc`/`oidc` 真浏览器 |
| AC60-U9 | 不支持/拒绝：无 `end_session_endpoint`（或端点因策略不合法保存时拒绝）时统一退出明确 unsupported，不降级本地冒充；错误 Origin/方法/query/body/无 Cookie/foreign profile/local header/过期/inactive/state 篡改/跨 profile/旧 state/重放按上表拒绝；无 token/state/密码进日志或普通证据 | 单元/HTTP/真实 fixture |
| AC60-U10 | 远端边界分开声明与回归：Keycloak 管理员 logout/disable、Realm 全局退出、provider 停用/解绑仍沿独立既有语义/测试；统一退出不提供 front/backchannel，其他 RP 会话剩余有效期按下一请求 introspection/本地到期实测；无 ≤10 秒远端保证；用户模拟 TOTP 验收边界保持；禁用账号/provider 后回调只清理本人绑定会话，不恢复身份/权限 | 既有 lifecycle + 新增 AC60 旅程 |
| AC60-U11 | UI/运维：账号菜单独立本地退出与统一退出动作（仅 discovery 支持时展示统一动作；不支持时说明边界，保留本地退出）；保留原本地退出交互/脏草稿确认；operator 文档写明在 IdP client 登记固定 `<PublicBaseURL>/starter/auth/logout/callback`；不改部署 Host/Forwarded/TLS/信任 | 真浏览器 + docs + 可访问断言 |
| AC60-U12 | 兼容/权限/schema：旧 provider 无 `end_session_endpoint` 不报错且统一退出 unsupported，重新测试/保存后获得能力；无权限提升（仅本人当前 live 会话退出；无管理员代退/IdP API）；追加迁移 0022（RP state）与 0023（仅在已授权 gateway POST unified 受信响应上绑定 gateway session/app/routing/host/state 的一次性 pending）仅新表/最小 grants/恢复/重置/交付消费者同步更新，历史 SQL 字节不改；网关回跳仍强制原 gateway cookie/pending 且所有错误拨号前拒绝；`/me.externalSession` 仅增加布尔可用性，不泄露 token/密文/原始 state | Go/PG/迁移/恢复/兼容/gateway 合成检查 |
| AC60-U13 | 精确同 HEAD 完整本地+ownedPG/适用 OIDC/真实三 RP 专项+完整 CI/starter-gate+独立 review；无旧 source 证据挪用；不改主预览/P1/unknown/旧失败；不自动合并/部署；源码 clean/Draft 直到 root/用户合并授权 | 最终固定 SHA 证据与 PR |

## 5. 权限矩阵与 schema 影响（修订）

### 权限矩阵（无变化/无提升）
- 不新增角色、动作键或平台/租户权限；统一退出只针对调用者自己的当前 live 外部会话，
  不提供管理员退出他人/批量退出/IdP API。
- local header/本地会话不能代替外部 Cookie 发起统一退出；foreign profile Cookie 不能回退；
  provider/账号/绑定/成员实时状态仍按既有授权与认证检查；回调只按服务端精确绑定清理本人
  会话，不恢复禁用/解绑/撤销的身份或授权。
- 请求不能指定 `redirect_uri`/`post_logout_redirect_uri`/`issuer`/`provider`/`state`/
  `id_token_hint`；端点来自受信已启用 provider discovery，回跳来自受信部署 `PublicBaseURL`。
- 审计只记录非敏感操作事实（scope/providerId/providerAuthRevision/actor），不记录 raw
  token/ID token/state/密码/OTP。

### Schema / 迁移影响
- **新增追加迁移 `0022_oidc_logout_states.sql`**（不动 0001–0021 原字节；不向
  `starter_oidc_flows` 强塞 purpose，不新增/改造登录 flow 约束）：
  ```
  CREATE TABLE starter_oidc_logout_states (
    state_hash VARCHAR(64) PRIMARY KEY NOT NULL,
    auth_profile VARCHAR(10) NOT NULL DEFAULT 'standard' CHECK (auth_profile IN ('standard','control')),
    provider_id VARCHAR(36) NOT NULL REFERENCES starter_oidc_providers(id),
    provider_auth_revision BIGINT NOT NULL CHECK (provider_auth_revision>0),
    account_id VARCHAR(36) NOT NULL REFERENCES starter_accounts(id),
    session_hash VARCHAR(64) NOT NULL,
    created_at TIMESTAMP NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    completed_at TIMESTAMP,
    outcome VARCHAR(16),
    audit_event_id VARCHAR(36),
    CHECK (length(state_hash)=64),
    CHECK (length(session_hash)=64),
    CHECK (expires_at>created_at),
    CHECK (
      (completed_at IS NULL AND outcome IS NULL AND audit_event_id IS NULL)
      OR (completed_at IS NOT NULL AND outcome IS NOT NULL
          AND outcome IN ('completed','session-absent')
          AND ((outcome='completed' AND audit_event_id IS NOT NULL AND length(audit_event_id)=36)
            OR (outcome='session-absent' AND audit_event_id IS NULL)))
    )
  );
  CREATE INDEX starter_oidc_logout_states_expiry ON starter_oidc_logout_states(expires_at);
  CREATE UNIQUE INDEX starter_oidc_logout_states_pending
    ON starter_oidc_logout_states(auth_profile,session_hash) WHERE completed_at IS NULL;
  ```
  * CHECK 分支显式封闭 NULL 三值逻辑：`completed_at` 为空时 `outcome/audit_event_id` 必须都空；
    `completed_at` 非空时 `outcome` 必须非空且只能 completed/session-absent；`completed`
    必须带 36 字 `audit_event_id`；`session-absent` 必须无 audit。SQLite/PostgreSQL 直接
    INSERT/UPDATE 所有 NULL/值组合测试（含 `completed_at` 非空 + `outcome` NULL + audit
    空/非空）必须拒绝，不依赖 Go 校验。
  * `audit_event_id` 与同事务插入的 `starter_identity_audit_events.id` 精确一致（使用
    `identityadmin.AuditEventWithID`）；审计失败回滚全部变更。
  * 服务端 state 行提供签发/期限/完整性/单次消费依据；`state_hash` 由现有
    `passwordauth.Hash` 生成，raw state 仅存浏览器 HttpOnly Cookie/URL；不保存 ID token hint。
  * 不设 session FK/cascade（避免会话独立撤销时无声删掉待完成记录）；由
    profile/provider/auth_revision/account/session_hash 精确绑定并靠条件删除/事务校验。
  * **并发/锁顺序**：Begin/Complete 复用 `identitystore.Locked` 既有全局治理锁 + PG 事务
    （settings singleton 行锁），事务内重新读取已验证 session 行(account/profile/provider/
    provider_auth_revision/kind oidc)、enabled provider 行(revision 相同)、enabled 非删账号；
    provider 更新/停用与认证最终化共用该锁，reset/restore 以原有离线停进程 + 表锁顺序同步
    （删 logout states 不依赖 session cascade）。unique pending index 为第二道约束：同一
    profile/session 同时最多一个 pending；重新发起事务提交后旧 pending 删除，旧 state 不再
    可完成；并发两个 Begin 被串行/supersede，不能两个有效 pending；Begin vs Complete /
    两个 Complete / audit 失败均由同一锁+条件 UPDATE+RowsAffected 原子判定，冲突拒绝而非
    自动重试。真实 PostgreSQL 锁并发测试由 pre-lock 屏障同步两个真实连接同时争用 `identitystore.Locked`
（settings singleton 行锁），覆盖两个 Begin / Begin vs Complete / 两个 Complete / audit 失败回滚
（不使用 sleep、不以串行冒充）。
  * **保留/清理策略（无后台服务）**：state TTL 5 分钟；consumed（completed/session-absent）
    state 行保留到 `expires_at`，以便过期前重放明确返回 consumed 失败而不是“未知成功”；
    Begin/Complete 触发基于 `expires_at` 索引的有界批量清理（每次最多 100 行，按 expires_at
    排序），过期行可删除、过期后旧 state 仍失败；不逐请求无界扫描、不无限累积、不新增后台
    服务/定时器。`reset` 清空全部 logout states 防止恢复后旧 pending/consumed 复活。
  * 最小 PG runtime grants：`deploy/starter/runtime-grants.sql` 新增对该表
    `SELECT,INSERT,UPDATE,DELETE`（服务运行需要创建/清理/条件完成；不授予 schema/truncate/
    delete accounts/providers/audit）；`scripts/fixtures/module-install/source/deploy/starter/runtime-grants.sql`
    同步（若该 fixture 属于被测快照，由脚本/测试决定；先核并同步真实消费者）。
  * 恢复/重置/目录/交付消费者同步：`migrate/catalog.go` 新增表列检查；`verify-delivery.py`
    表清单与最小权限测试；`oidcauth/restore_postgres_test.go` 表清单；
    `identitystore/reset.go` 锁 `starter_oidc_logout_states` 并清除全部待完成/已消费
    logout state（ResetReport 增加 revokedLogoutStates，旧会话/旧 state 不复活），
    reset/restore/evolution 测试同步；无 AutoMigrate/启动建表/seed。
  * `starter_oidc_providers.discovery_json` 复用既有 JSON 字段保存可选
    `end_session_endpoint`（无新列/backfill）；旧 provider 行缺该字段时安全退化为
    unsupported，operator 重新测试/保存后获得能力；不静默改旧记录。
- **追加迁移 `0023_tunnel_logout_pending.sql`**（控制面 tunnel DB；不改历史 SQL/grants）：
  表 `starter_tunnel_logout_pending(state_hash PK, gateway_session_hash, application_id,
  application_version, public_host, tenant_id, owner_id, created_at, expires_at,
  consumed_at, consumed_token)`，CHECK 固定长度/过期/消费 both-or-none 确定性（`consumed_at
  IS NULL AND consumed_token IS NULL` OR both non-null 且 token=64hex），expiry index +
  partial unique pending index；最小 tunnel grants；schema/catalog/delivery/restore/reset 消费者同步。
- `/starter/me.externalSession` 增加派生只读布尔 `unifiedLogoutAvailable`（由 provider
  discovery/端点计算）；不改会话数据结构/存储。
- 若某 IdP 明确要求 `id_token_hint` 或不能在无 hint 下安全 logout，本切片不存 token 绕过：
  判定 unsupported/明确边界，记录为后续扩展（不纳入当前承诺）。

## 6. 库与实现接缝（优先成熟库/标准端点）
- 继续使用 `github.com/coreos/go-oidc/v3` discovery/JWK、`github.com/zitadel/oidc/v3` 客户端
  资源/introspection、`golang.org/x/oauth2`；`Metadata` 仅扩可选
  `end_session_endpoint` 并用既有同一 SSRF/HTTPS `check` 校验。logout URL 仅做标准
  `net/url` 参数构造（无自研 OP/签名/令牌协议）；不引入新依赖。
- `oidcclient.Client` 增加窄标准 endpoint URL 构造；`providers` 连接测试/保存持久化
  discovery 可选端点；`oidcauth` 增加服务端 logout state（模型/迁移/事务开始与完成，
  live 认证复用、state/期限/绑定/单次消费/审计原子性）；`identityhttp` 增加 POST 发起与
  固定 GET callback 路由（Origin/参数封闭/Cookie 安全属性/固定重定向/重复 Cookie/query
  拒绝）；`identityadmin` 的 `/me.externalSession` 返回派生布尔；Vue 账号菜单/API/中英文
  文案增加独立动作；Keycloak fixture client 与 operator 文档登记固定
  `post.logout.redirect.uris`（standard fixture 与 tunnel 三 client 各自精确 origin，
  不 wildcard/不跨端）。
- 不改 `oidchttp` 后通道 connector/受限前通道；不新增监听/代理/凭据中转；不触碰 P4/P6 代码。

## 7. 测试与验证计划（同一 HEAD）
- 定向 Go 测试（单元/HTTP/service/provider/discovery 负例/事务与审计注入/并发完成/
  过期与时间篡改/旧 state/跨 profile/provider/切换会话/撤销重授旧材料/reset 与 restore）、
  `go test -race` 适用包、`node --test` 脚本/前端状态测试；新增真实三 RP Keycloak 统一退出
  journey（新 owned synthetic fixture；不操作两个主人工预览）及拒绝/取消/过期/不支持端点/
  取消确认/remote 边界实测。
- 固定 clean candidate 后按 main 门禁执行完整本地 `bash scripts/verify.sh`（含 owned
  PostgreSQL）及适用 OIDC/tunnel-oidc/嵌入 strict-TLS/隔离/预览等专项，再跑完整同源 CI 与
  starter-gate（不 partial 冒充；旧失败与未知保持原记录）；root 集中 review 后按用户授权决定
  合并，不自动合并/部署。
- 本设计已先给 root 早审并纳入 root 对 state/原子性/schema 的集中反馈；常规实现/测试继续，
  如 root 改变身份/会话信任边界假设则按反馈收敛后再进入最终门禁。

## 后续 HTTP Demo 委托连接归属修正（AC24–26）

统一退出不要求合法连接发起人与Application资源owner相同。gateway session hash
绑定发起人的不可变会话记录；pending既有owner_id绑定当前Application资源owner，
Record比较可信observer及事务内重载的资源owner，Verify/Consume也与资源owner
匹配。旧成功pending必为相同owner，仍兼容。不同session/tenant/host、资源owner
漂移及一次性重放继续拒绝；callback授权仍为原有效cookie+单次state联合能力，
不再进行IdP introspection，不声称独立重认证当前浏览器操作者。无迁移/数据重写。
详见013的实际失败、独立设计核验及新增真实服务/observer回归。
