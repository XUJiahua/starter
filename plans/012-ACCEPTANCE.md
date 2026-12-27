# 012 全局验收、执行入口与证据矩阵

## 当前主线最终验收状态（2026-12-22）

**当前计划 A–E 已完成。** [PR81](https://github.com/XUJiahua/starter/pull/81) 的验收源
`f65cf327bd5e8299eb39a9bbf6ce545b99648640` 已合入 main
`64964e9ac16658f3a5045eace0f251691f3a6f37`，tree 相同；
[PR CI](https://github.com/XUJiahua/starter/actions/runs/50861371980) 与
[main CI](https://github.com/XUJiahua/starter/actions/runs/50875436069) 均成功，
各 30 jobs success、docs skipped、starter-gate success。具体源/制品与私有报告归属见
[Sources](012-SOURCES.md#当前主线交付证据2026-12-22)。

| 当前范围 | 验收结果与实际边界 |
| --- | --- |
| 接入、安装、注册与准入 | 两个真实 Agent；安装包原大小/SHA/版本校验，两个 Agent 在线时也完成下载。两次公网只读超时通过现有 UI 刷新恢复，未重放注册/写入或轮换凭据，不称全程无中断 |
| 标准共享原生 SSO 与权限 | 一次密码、裸 JIT 后显式本地授权、每 RP 独立 code flow；A 创建/更新、B 实际403及隔离；真实 WS/SSE、1204字节附件 SHA、刷新/深链与1440/390/320呈现 |
| 本页取消与恢复 | 明确取消后的同一上下文正常页面 GET401，其他 A/B 页面仍可用；原 observer 在取消页被严格 CSP 拒绝的失败保留，没有再取消一次来补证 |
| 诊断、维护与下一次使用 | 目标不可达区分/纠正/显式验证、原凭据重连、改名不改路由；control+PG 重启后记录的账号/站点/应用/凭据保留，随后原生 SSO 再使用无需新密码。手工重启不充作整库逻辑恢复证明 |
| 原生安装/升级与回退 | 同源 CI 的 initial+upgrade 共2例；实际升级/回退、淘汰旧槽、下一候选准备/取消及受控失败恢复，凭据/安全/访问保持；不扩张为所有平台实机支持 |
| 最终技术与体验门禁 | 本地17/17阶段、60/60开发浏览器及清理通过；三个生成形状各28/28、roles14/14、query12/12，精确回放及三类策略变异拒绝通过；真实PG snapshot mutant拒绝；独立Spec/Standards和实际体验审阅完成 |
| 交接与清理 | 七服务普通发布预览、私有账号与精确owner/停止恢复交接已记录；本轮闲置HTTP runtime及临时验证库清理，持久数据/原失败证据保留，不宣称所有历史保留资源 cleanup0 |

发布浏览器证据明确来自验收源 f65cf327 的同一 PR CI 普通制品：

| 套件 | 实际通过 / 分母 | Dataset / 清理 |
| --- | ---: | --- |
| tunnel | 11/11 | 11个独立Dataset，全部success |
| tunnel-shared | 1/1 | 1个独立Dataset，success |
| tunnel-oidc | 12/12 | 12个独立Dataset，全部success |
| tunnel-shared-oidc | 3/3 | 3个独立Dataset，全部success |

以下 AC 编号保留为需求与历史证据索引，不把一个 AC 内未做的变体整体勾选通过。
AC53/54/61 的受限浏览器变体、完整 restricted manager profile、AC73–AC77 和
AC78 未覆盖的平台及恢复场景单列后续。Linux ARM64 已随 PR #85 进入原生验证矩阵，
范围见 [AC78](#h-最终交付p7与明确后续触发项)。IdP 内部算法与策略由 IdP 维护。
历史 blocked、零执行和失败均保留。

> 2026-12-21范围更新：执行以[当前计划](012-tunnel-product-delivery.md)为准。
> 标准公网/共享原生OIDC已由PR80交付；AC53/54/61中的受限浏览器变体、完整restricted
> manager profile及AC73–AC78属于后续扩展，不再阻断当前主线。保留全部编号和历史结果，
> 不把未做的受限验证记为通过。AC56/62只验本项目接入/隔离/恢复，IdP内部功能由IdP负责。


所属：[完整产品计划](012-tunnel-product-delivery.md)。基线与源码/历史实验归属见 [Sources](012-SOURCES.md)。**以下为验收要求。旧75/31项、开发记录、套件注册和文档检查均不能证明最终 HEAD 通过。** AC01–AC72 保留原始编号，按上述当前范围与后移变体分列。AC73–AC78 中尚未覆盖的子项按需求触发。一个 AC 内的子检查均需有证据，不能只完成一部分就勾整项。

统一fixture：全新owned Dataset，A/B两租户、不同owner、nomember、readonly、缺credential/probe/connect的分权人员、平台管理员无租户授权；同一用户可加入A/B。两个真正独立Go事项进程/数据（ID1有不同标记）、独立应用权限/client。源身份走main canonical；实际Agent WSS。local核心不启动KC，OIDC/受限网络各用自己一次性Realm和客户端，不复用用户验收中的human allocation。所有公网/模拟/本机证据分开。

## A. 主线身份、范围、并发、事务（P1–P7）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC01 | 合法人员可完成授权的setup/管理/connect与独立业务读写；tenant/owner由服务端决定，资源/审计一致 | Go service+真实UI/API，PG/SQLite；P1/P2，P7组合 |
| AC02 | 未登录/无效来源cookie访问管理、context/flow、历史、转发均拒绝；无效外部cookie不fallback到有效local header；拒绝无目标拨号 | 主线身份+受控拨号计数；P1/P4/P5 |
| AC03 | foreign tenant ID、其他入口/部署/站点/Agent/history/setup引用不可枚举或修改，列表先scope再分页 | 服务/PG/browser API，包含平台管理员无tenant成员；P1/P7 |
| AC04 | 同tenant foreign owner按原own/tenant范围限制；混合keys取交集，新增向导不因父资源可读而越权子资源 | AuthorizeAll snapshot+own/tenant矩阵；P1/P2 |
| AC05 | readonly直接POST/PATCH/DELETE/credential/verify/health不因UI隐藏而获准；目标Go只读用户直接业务写也拒绝 | API负例+真实页面；P2/P4/P5 |
| AC06 | member/role/assignment/provider停用、账号停用、来源退出逐项测；不因缓存/SSO/旧context复活；本地长流≤10秒合同，远端IdP时限另报 | 真实liveLease/治理+流时钟证据；P4/P5/P7 |
| AC07 | forged tenant/owner/role/agent/client/issuer/目标URL/身份头、未知重复DTO字段均拒绝；请求参数只定位资源 | HTTP/服务/connector负例，无错误转发；P1–P6 |
| AC08 | stale version/parentVersion/setup revision/准入目标集变更与双连接竞争只允许一个合法提交；UI reload后审阅，不自动覆盖/重试 | PG barrier、SQLite、UI fault-live；P1/P2/P3 |
| AC09 | create/update/轮换/材料消费/verify/context mutation的事务审计故障全部回滚；不误撤其他资源，网络关闭只在commit后 | 注入审计失败+行摘要/代次/连接观测；P1/P2/P4 |
| AC10 | 追加迁移/原SQL checksum、显式旧host→entry映射、ID归属/目标启停不变、FK/唯一、最小PG grants、profile/reset/restore故障回滚均通过；无HTTP/启动seed | 独立migration/PG/备份恢复，不借race库；P1/P3/P7 |

## B. 应用优先接入向导（P1/P2，P7端到端）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC11 | 从“接入内网应用”起步：空间/已批准入口与模式→目标→已有/新站点→ACL→安装→真实在线→指定探测→完成；不要求先理解/命名三种表 | 桌面正常live，完整J1–J8录像/具名步骤与资源ID摘要 |
| AC12 | 每一步按各自read/create/update/credential/probe/verify/connect独立查权；缺权限显示可继续/移交的非秘密进度，无隐含授予或未授权部分写 | 权限矩阵API+分权UI；原子组合拒绝时无部分资源 |
| AC13 | IP建议/32或/128、准确端口；域名由Agent主机解析、操作者确认IP/CIDR，保留host约束；中控不能猜DNS或放大本地ACL/hostallowlist | 目标含域名、多地址IPv4/IPv6、localhost容器、无效输入；ACL真实拒绝再本机修复 |
| AC14 | 原子保存setup与必要资源，同tenant/actor/requestID+规范输入重试确认同资源；不同输入冲突；并发重复不会重复建站点/设备/部署 | PG唯一/事务竞争+browser丢响应；不重复返回原明文材料 |
| AC15 | 返回/关闭/刷新/浏览器重启后从服务端同setup继续；秘密不持久化浏览器；只保存非秘密引用且重新查权 | 真浏览器storage/URL检查与迟到响应控制；保留dirty输入/显式保存 |
| AC16 | 区分明确4xx/冲突、网络结果未知、已保存未上线；未知先查询原request结果，无自动新ID重试；取消/恢复不重放写入 | UI fault-live+真实已提交后丢响应oracle |
| AC17 | 选已有站点复用其ID，不改别的应用/名称/凭据、不新建重复站点；active-agent单实例限制仍明确 | own/tenant父子资源、已有/禁用/陈旧父version组合 |
| AC18 | 一次性材料关闭清除、刷新丢失、注册响应未知/文件写失败均有明晰核对→versioned轮换→新路径流程；无credential者不能轮换 | 私有600/700文件、generation与旧材料拒绝、RegisterObserved不自动重试 |
| AC19 | 在线与待验证分离；管理探测严格pin本agent当前连接/generation/config/应用集合/授权，全部可达且最终未变才准入；pending不能业务/监控/enable绕过 | 真实WSS、禁复用transport、验证过程中断线/修改/撤权race；首期单Agent也必须 |
| AC20 | 桌面/390/320、键盘/焦点/滚动/长名称/错误恢复可完成向导；空间切换/撤权/退出/异步迟到不污染页面；应用页始终显示租户 | 实际浏览器任务链，不能缩截图冒充窄屏；复用现有Vue/presentation能力 |

## C. 安装、交付、诊断（P2/P3）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC21 | 下载是同control Source/Build匹配artifact；实际Go平台/protocol/capability/大小/SHA相符、同fd校验和发送；未知平台/目录缺失/跨批/篡改/穿越失败 | release及下载单元/集成，UI明确supported/compiled-only；不下载旧Release冒充 |
| AC22 | 首期独立starteredge在明确Linux/amd64真实systemd环境安装、运行、重启、日志、停用/卸载保留或显式删除数据；无Starter/DB/Vue依赖 | task-owned原生VM/runner；产物检查/服务模板可审阅；容器服务不能冒充systemd实机验收 |
| AC23 | 配置/CA与材料/运行凭据分离；私有权限、symlink/已有凭据拒绝、成功材料清除、重启保留身份；源码/参数/日志无秘密 | 真实register/run、文件故障/中断、包装安装流程与原CLI兼容 |
| AC24 | 设备online、目标reachable、业务healthy、历史存储/过期未知分别展示；失败code+stage+关联ID和下一步建议，不输出原异常 | DNS/ACL/TCP/TLS/HTTP/健康错误各一个受控fixture、UI与API |
| AC25 | starteredge本机diagnose在未连控制面/未注册时仍检查明确目标的DNS/ACL/TCP/TLS/HTTP；不需用户token、无通用扫描/代理 | 本机CLI定向目标、无环境代理/重定向、有限超时/正文 |
| AC26 | 关联ID中控生成或经过认证绑定；Agent有限诊断能关联中控，伪造body/header不能覆盖机器ID/来源；未知类不透出raw error | 有界协议/白名单输出检查、伪造诊断上报、私有日志与公共制品泄露检查 |
| AC27 | 详细内网IP/解析/目标仅diagnostics+read范围可见，connect/普通错误/foreign owner/history无泄露；有权详情有限大小/时效 | API/UI权限负例，审查telemetry label/异常/trace导出 |
| AC28 | HTTPS目标按真实目标名SNI和正确CA验证；错CA/hostname失败；本机诊断目标CA与control CA用途明确；本地ACL同DNS结果pin到socket | 真目标TLS+DNS混合允许/禁止答案负测、原policy约束不放宽 |
| AC29 | 注册失败阶段、control DNS/TLS/WSS故障、目标故障分别可操作恢复；看见错误后按UI建议实际修复并重连/重探成功 | 至少一次现场式完整“失败→诊断→本地改正→verify→业务”浏览器/CLI证据 |
| AC30 | 探测/诊断/下载/安装辅助的并发、超时、payload、worker均有界；cancel/stop join，无未知进程或预览被清理 | 受控容量/取消、实际进程/资源计数；原预算内 |

## D. 日常维护、升级、健康/历史（P3，P7组合）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC31 | 应用/Agent/站点状态可读且彼此独立；断线不重放已提交写入/上传；恢复先读回结果，原权限未变才重新连接 | 真WSS切断/恢复+同ID业务文件/计数与UI恢复 |
| AC32 | site/agent纯改名或自动命名退出不改变ID、credential generation、绑定、目标或活动HTTP/WS/SSE；陈旧编辑冲突 | 配置行前后比较+真实流；hostname只是显示自报，不授信 |
| AC33 | 改目标/入口/站点/安全profile或停用/删除后旧context/池/流失效，不改发B；display/health-only变更按声明避免无谓业务退出 | 每种变更后的拨号/凭据路由和长流观察，审计/version |
| AC34 | 轮换/撤销只影响目标设备代次；旧WSS/材料/credential不可重连；注册失败重试按有权显式恢复，不自动轮换其他设备 | 主机服务停止/新私有路径/新材料/重启/verify全流程 |
| AC35 | 本机ACL/CA/配置修改后修订/重启/准入生效，旧连接/验证不能继续；控制面不改本地文件/放大ACL | 有效与无效配置、断开/恢复、UI待验证状态 |
| AC36 | 单Agent人工candidate stage/校验/停机/原子替换/版本+实际业务验证；坏候选回到已校验兼容previous；中断journal/锁/unknown build拒绝，不自动down schema | 两个受控真实构建，服务重启和失败恢复；旧请求不重放；不能只看version成功 |
| AC37 | 独立停机备份/迁移/整库恢复，vault key可用；新context/setup/SSO等加入reset；旧源/设备信任不复活，最新授权另核 | release CLI真实PG、两独立restore库、摘要/audit、重新注册准入/登录 |
| AC38 | HEAD/GET/安全相对healthPath/默认或精确expectedStatus生效；503可达但不健康；无凭据/重定向，配置迟到结果不覆盖，unknown/stale明确 | 真WSS目标返回204/503/401，配置版本race；健康编辑不撤业务session |
| AC39 | 重启后有限历史仍在；UTC稳定排序、7天/1440每部署/100000全局逻辑限额、有限清理；按当前可见app/owner查，不借旧profile枚举/授权 | PG+SQLite、时间边界/配额/授权/旧样本、采集与业务争用；没有虚构完整七天或物理大小 |
| AC40 | UI趋势/明细/连续3次失败与恢复可见；deferred不伪造healthy；存储失败保留真实诊断、historyStored=false/告警+有限指标 | 故障注入、重启、UI异步切app、无敏感label/外部通知；不把计数比率称SLA |

## E. 共享业务入口、真实WSS与页面隔离（P4，P7）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC41 | 同一浏览器、完全相同scheme+hostname+port，一A一B独立进程/数据/站点Agent；原业务根路径；所有应用/relay/callback URL同业务origin；公网标准OIDC的批准control/KC导航单列，restricted无公网导航例外 | 网络记录+独立容器/数据挂载/实际WSS收发标记；不能两个端口/直连toy GW |
| AC42 | 两tab同ID/不同标记交错查/新增/状态改/刷新/前后退、复制tab/收藏深链正确；固定标题/租户；无ctx只根入口选择，其余拒绝 | 真实受保护CRUD与持久结果、history不重放写入，不靠最后tenantCookie |
| AC43 | 源cookie仅证明身份；A/B同名Cookie/CSRF隔离私有jar，目标只收自己的凭据；跨client/source/另一个网站不泄漏 | 目标收到的白名单标记/计数和浏览器cookie名/有限摘要；不导出原Cookie/token |
| AC44 | 缺/未知/替换context、错来源会话/同人另一会话/用户/入口/部署/版本/过期撤销在业务拨号前拒绝 | 精确forward/dial counter与时间；auth后端校验调用不误报为“无任何网络” |
| AC45 | 并发A/B原生登录回调反序完成，state/nonce/PKCE/client/callback/context逐项绑定；重复/迟到/重放拒绝；用户明确取消并获确认后立即拒绝新请求/迟到回调，直接关闭tab按原短期过期处理（不保证关闭通知） | 真KC专项；local core用其独立fixture流程，不把mock当KC；MFA仅作回调兼容冒烟，不重验IdP多标签策略 |
| AC46 | A刷新/refresh锁/失败/应用退出/撤权仅影响A；B仍读写；来源退出/账号停用影响其全部context，不误伤另一个来源session | API/原生旧form/长流≤10秒、B真实写入；恢复显式重建不重放 |
| AC47 | API、原生表单、redirect、relay、OAuth callback、页面导航、公开固定静态/私有文件分别有helper/绑定契约 | 应用实际调用点清单+静态版本例外；无任意HTML/JS重写；未支持路径明确拒绝 |
| AC48 | 原生WS/SSE、流式上传/下载在A/B交错真实传输，字节/文件摘要对应部署；撤权/退出结束旧流，B继续；不能缓冲/预读body找ctx | 新Go示例有限真实流/上传/下载端点，经实际Agent/WSS；源实现不存在的路径不能假称N/A躲避本次要求 |
| AC49 | Agent断线/连接重建、admission后授权变化；global16/edge8/16pending保持；整体准入默认2000ms，可信operator显式2000..5000ms仍为单一绝对截止；lease初次/续验各2秒及原慢body/超限/取消/Close预算保持 | PR81/D12真实WSS、默认拒绝/显式有限成功、fence拒绝、续验重叠与join；已发送请求不重放 |
| AC50 | independent hostname普通网站、原身份头过滤/SecureCookie/publicHTTPS、原 tunnel 11、tunnel-oidc 12 均保留，另计 tunnel-shared 1；不把同origin当恶意JS边界 | 原套件+固定受审阅应用兼容清单；对不可信JS拒绝shared配置 |

## F. 统一认证、受限网络与SSO边界（P5/P6）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC51 | 一个KC/业务Realm，每部署独立client与精确内外网callback/origin/scopes/audience/secret归属，来源RP需要client则独立 | 私有realm配置/公开摘要+实际各client code flow，非master业务Realm |
| AC52 | 精确issuer/sub绑定，不按email/username/外部role给成员/目标管理员；无成员、缺connect和目标read/write差异真实生效 | 相同显示名/邮箱/数字ID的负例；主线bare JIT+显式治理，合成seed不变生产策略 |
| AC53 | 登录唯一按钮，trusted配置选择公网标准或内网HTTP代理；伪Host/Forwarded/query不选issuer/profile，不按公网失败fallback | 真浏览器两profile、受信配置匹配与错误入口拒绝 |
| AC54 | restricted：浏览器、应用/网关的模拟公网KC直连TCP确实失败，只有Agent成功HTTPS；所有浏览器登录/资源/表单/回调都在可达原origin | network inspect+socket负测+真实浏览器；无DNS/hosts/PAC/路由/浏览器改动、手机/第二设备或skipTLS |
| AC55 | 原issuer/JWKS/签名/expiry/aud/azp/subject/nonce/state/S256/callback严格验证；错CA/SNI/hostname和cross-client/callback/code replay均拒绝 | 成熟SDK负测+真实KC；不重写token、不接受第二issuer/设备身份当用户 |
| AC56 | 原生IdP负责密码、MFA、注册与必要动作；本项目不代理认证页面、不绕过组织策略；代表性原生认证后回调、bare JIT及本地权限正确，未认证不产生业务访问 | 一条固定fixture原生动作兼容冒烟；不把KC锁定阈值、OTP算法/设备/取码渠道当隧道自研能力或完成前置 |
| AC57 | 连接器按批准调用者/部署/client/flow准入；禁止任意上游/管理端点/URL/CONNECT/重定向；认证和业务凭据不互授 | 未批准来源/错key/其他Realm/client、正文/headers/path limits、私有secret泄露负测 |
| AC58 | flow/SSO/jar容量/TTL/取消/退出/进程终止主动销毁；过期/重放/迟到callback拒绝；饱和失败可恢复，无认证正文入日志/普通证据 | 真实认证+边界测试，源session/client/context绑定和sourceChanged检查 |
| AC59 | Agent、应用到Agent、KC出口分别断开：新登录/introspection/refresh失败关闭；未知refresh结果不重放，恢复原client显式新登录、不改租户/身份 | 各阶段受控断路和实际业务拒绝/恢复、旧flow/session不复活 |
| AC60 | A本地退出/来源退出/KC远端disable/统一logout分别声明和实测；introspection逐请求、refresh/CAS/轮换/client停用/key轮换按主线语义 | backchannel若未提供反向路径明确unsupported/实际剩余期，不把本地≤10秒当远端保证 |
| AC61 | 同一受信入口一次Realm规定认证后A/B正常进入不重复输密码，除策略要求reauth；每client各自code flow/权限仍在；错用户/source不得借KC SSO容器 | 公网及承诺的受限同入口矩阵分别统计密码/MFA次数；移除不必要prompt=login、避免g重复；未证明则SSO未完成，不接受三次为最终 |
| AC62 | 固定IdP/SDK版本作为集成复现基线；本项目正确处理client秘密轮换、签名键更新/退役和故障恢复，受限与公网profile差异明确；公网默认安全不因HTTP关闭 | 保留本地拒绝/隔离/恢复与实际SDK校验；主题和认证策略由IdP负责，其独立功能矩阵不作为隧道门禁；不据此宣称受限前通道已兼容 |

## G. 稳定人工预览（P3/P7）

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC63 | 一条受管入口管理finite普通/tunnel/shared/restricted profiles；复用现有Environment/Dataset/Process，不再临时拼新控制器 | CLI/API契约/manager回归，up精确fixture、owned persona，不自动重建活服务 |
| AC64 | 实际Source/Build/instance/allocation/进程/目标资源/HTML静态匹配才ready；URL输出、processes-ready、完整ready、smoke结果分开；错误实例/证书失败 | 实际监听身份与健康探测，不只200；源码/候选身份不可混 |
| AC65 | stop/recover/refresh同地址且尽量保留数据/账号/ID/凭据/CA；failed build不换服务，schema不兼容须离线plan；context可明确重登但不reset数据 | 新owned环境实际生命周期/中断恢复，precisePID/socket检查；不接管现存human |
| AC66 | 公网固定一层域名、精确DNS/ingress/证书与Source身份；无route明确not-configured；HTTP仅独立内网profile | 真公共readiness/浏览器需有批准route；缺时标未执行，不能用localhost/Host直连冒充 |
| AC67 | 合成Go A/B/同ID不同标记/可用账号与权限；实际来源/目标认证、CRUD、历史/诊断和维护恢复可验；凭据仅私有显式取用 | 标明MFA profile、网络区别、source/build与清晰人类步骤；smoke不等于全部门禁 |
| AC68 | 退出agent turn进程仍运行；exact-owner stop/destroy/gc与cleanup失败恢复，不误伤其他workspace/preview；原始日志/trace私有，公开结果无秘密 | manager fault/cleanup/retention回归，用户验收资源默认保留，不prune共享缓存 |

## H. 最终交付（P7）与明确后续触发项

| ID | 场景与必须观察的结果 | 最小验证与归属 |
| --- | --- | --- |
| AC69 | 最终clean SHA完整verify/PG/离线迁移+最小权限+备份恢复、同source artifact/receipt；fixture/环境失败、断言失败和cleanup分别报告 | 实际命令退出/JSON/CI链接，无旧source结果挪用；新增grants/表/reset均在门禁 |
| AC70 | 本地核心tunnel不启动KC/不需要issuer/IdP secrets；真实KC统一认证和shared/restricted专项独立登记完整case分母及CI required jobs | core单跑证据+各专项新Dataset，不删除原case/只跑partial换绿 |
| AC71 | 完整首期旅程：接入→安装→上线准入→真实业务→故障定位→权限撤销/恢复→历史→人工升级回退→整库恢复→稳定预览 | 一个具名故事串联但每专门oracle独立；发布/部署权限另行，不自动上线 |
| AC72 | 最终HEAD全部适用完整CI/starter-gate与独立源码review、兼容/安装/运维/风险/未支持/资源保留状态均完整 | 独立review不是实现agent自检；无链接/未执行不能写passed；当前结果按页首固定源读取，不改写原计划轮次的未执行事实 |
| AC73 | 后续：同站点多Agent独立凭据/验证等价ACL，新TCP受控选择，单实例故障不伤其余、写入不重放 | **P8，非首期**；先单站点冗余SLO+容量重审/追加迁移，不能只删active-agent唯一 |
| AC74 | 后续扩展：多个连接下严格pin指定待验证新Agent，禁复用其他设备transport；最终重新核目标集/代次/config/owner权限，未验证不路由 | **P8，非首期多Agent扩展**；首期单Agent版本已由AC19覆盖 |
| AC75 | 后续：本机显式opt-in远程收紧，本地∩远程同DNS/IP/port，空策略拒绝，版本/失效时限/断流可观测，离线不无限缓存 | **P8**；当前只有交集原语，先定义SLO与恢复/权限，不把参考约38秒等同本地撤权10秒 |
| AC76 | 后续：固定发布公钥/HTTPS、Ed25519完整manifest/平台/大小/摘要/expiry、单调sequence、journal崩溃恢复、verified previous回滚 | **P8**；签名与站点权限独立，离线私钥不进控制面；首期人工升级仍须AC36 |
| AC77 | 后续：PG owner/epoch/lease、mTLS节点路由、连接/会话/SSO容器归属、splitbrain fence/全停升级/恢复和原授权回归 | **P9**；有真实HA SLO和跨节点测试环境后立项，PG共享数据不算隧道HA |
| AC78 | 平台扩展。Ubuntu 24.04 上的 Linux ARM64、AMD64 已通过原生 Agent 安装、服务运行和升级验证。macOS、Windows 原生服务与扩展的升级断电恢复专项仍按实际需求立项 | 已覆盖范围见[双架构交付证据](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/aiDoc/memory/business/done/tunnel-domain.md#交付状态)。各新增平台仍需实机验证凭据权限、TLS、诊断、升级和恢复 |

## I. 可执行入口：现有命令与未来专项严格分开

### I.1 原计划阶段仅文档检查（不启动产品/preview）

```sh
# 在 docs/tunnel-product-delivery-plan worktree 中：
git diff --check
git diff --stat origin/main
# 检查新增012文档的相对文件链接、AC01–AC78唯一且引用存在；
# 检查diff仅plans/README.md与plans/012-*.md。
```

当时结果在Sources末尾记录。禁止把这组检查计为AC69–AC72/运行时通过。

### I.2 开发检查和最终候选命令（从仓库根执行）

每次先从最新main重新核版本/参数；工具链按operations（Go1.27.2+、Node24、pnpm10.34.8、Python/Playwright/Docker等），使用新owned0700 state/scratch和一次性PG，不能用现有人验preview。最终验收在clean不可变candidate执行，证据目录在仓库外；准备依赖在施加restricted网络前完成。

```sh
# 开发定向，PG DSN 通过任务私有环境提供。
(cd examples/tunnel-issues && GOPROXY=off go test -count=1 ./...)
node --test scripts/tunnel-capacity.test.mjs
(cd server && go test -race -count=1 ./internal/starter/tunnel/... ./internal/starter/oidcauth ./internal/starter/oidchttp ./internal/starter/identityhttp)
(cd web && corepack pnpm run test:state && corepack pnpm run lint:starter && corepack pnpm run build)
# 开发浏览器需当前 web/dist 和本机 Chromium，未显式启用时该测试跳过。
(cd server && STARTER_SHARED_BROWSER=1 go test -count=1 -run '^TestSharedBrowser$' ./internal/starter/runtime)
# 以下为固定最终 candidate 后的门禁和独立专项，发布拓扑另见 I.3。
# STARTER_TEST_POSTGRES_DSN必须指向本任务新一次性库，不能缺省后冒称PG通过。
bash scripts/verify.sh
(cd server && go test -race -count=1 ./internal/starter/... ./cmd/starterctl ./cmd/starterd ./cmd/starterdev)
python3 scripts/verify-snapshot-mutant.py --out /absolute/new-task-snapshot-report
node scripts/test-e2e.mjs --suite oidc --source FULL_FINAL_40_HEX_SHA
node scripts/test-e2e.mjs --suite oidc-embedded --artifact /absolute/same-source-release/manifest.json
node --test scripts/preview.test.mjs
```

release/strictTLS/preview integration/交付恢复按[operations](../docs/starter/operations.md)、[testing](../docs/starter/testing.md)、[production-delivery](../docs/starter/production-delivery.md)完整要求执行，包括真实release的verify-delivery，不借上面的几项替代全部适用CI。预先按既有`preview-setup`显式prepare-images，运行时不能为通过悄悄拉包/改信任。PG snapshot mutant应被既定oracle拒绝，预期变异拒绝不等于产品失败；独立结果保留。

### I.3 隧道发布拓扑与完整分母

[注册表](../scripts/runtime-env/suites.mjs)、[拓扑](../scripts/runtime-env/tunnel-profile.mjs)
与 [CI](../.github/workflows/ci.yaml) 对应如下。分母按 spec 展开，实际执行须核对
每套的 `case-inventory.json`、`selection.json`、逐例结果、清理与独立收据。
[当时限定维护](012-P4-EXECUTION.md) 未启动任何发布用例，以下0例列只记录该历史轮次；
当前已完成的11/1/12/3发布验收见页首，不将后续成功写成当时已执行。

| 注册名与 spec | 完整分母 | 该历史维护轮次执行 | CI job 与范围 |
| --- | ---: | ---: | --- |
| [tunnel](../web/tests/tunnel.spec.js) | 11 | 0/11 | tunnel，5 个单例（含接入旅程、容量）及 6 个撤销模式，无 KC |
| [tunnel-shared](../web/tests/tunnel-shared.spec.js) | 1 | 0/1 | tunnel，两个示例部署的同源旅程和共享容量合为一例，本地认证 |
| [tunnel-oidc](../web/tests/tunnel-oidc.spec.js) | 12 | 0/12 | tunnel-oidc，KC 冷启动、7 个撤销模式、独立站点业务身份、标准 HTTPS 独立client、本地/远端退出生命周期、统一退出三RP |
| [tunnel-shared-oidc](../web/tests/tunnel-shared-oidc.spec.js) | 3 | 0/3 | tunnel-oidc，共享原生SSO、一次MFA回调兼容、反序/跨client/重放/取消边界 |

两个 job 均依赖 changes 和 release。使用同一 clean SHA 的同一发布制品，各 job
独立准备私有环境。下列命令沿用 CI 变量，先在各 job 核制品，再执行对应组。
`--source` 单独运行 artifact suite 会自行构建，不能据此推定与指定发布 Build 一致。

```sh
manifest="$RUNNER_TEMP/shared-release/manifest.json"
fixture="$RUNNER_TEMP/tunnel-artifact.json"
sha=$(git rev-parse HEAD)
node scripts/verify-artifact.mjs --restore-modes --source "$sha" "$manifest" > "$fixture"

# tunnel job，grants 与 restore 独立计结果，均不计入浏览器分母。
python3 scripts/verify-tunnel-grants.py --out "$STARTER_PREVIEW_HOME/tunnel-minimum"
node scripts/verify-tunnel-restore.mjs --artifact "$manifest"
node scripts/test-e2e.mjs --suite tunnel --artifact "$manifest"
node scripts/ci-suite-evidence.mjs --fixture "$fixture" --source "$sha" --suite tunnel --match-build --out "$RUNNER_TEMP/tunnel-suite-evidence.json"
node scripts/test-e2e.mjs --suite tunnel-shared --artifact "$manifest"
node scripts/ci-suite-evidence.mjs --fixture "$fixture" --source "$sha" --suite tunnel-shared --match-build --out "$RUNNER_TEMP/tunnel-shared-suite-evidence.json"

# tunnel-oidc job，在该 job 自己的制品核验后执行。
node scripts/test-e2e.mjs --suite tunnel-oidc --artifact "$manifest"
node scripts/ci-suite-evidence.mjs --fixture "$fixture" --source "$sha" --suite tunnel-oidc --match-build --out "$RUNNER_TEMP/tunnel-oidc-suite-evidence.json"
node scripts/test-e2e.mjs --suite tunnel-shared-oidc --artifact "$manifest"
node scripts/ci-suite-evidence.mjs --fixture "$fixture" --source "$sha" --suite tunnel-shared-oidc --match-build --out "$RUNNER_TEMP/tunnel-shared-oidc-suite-evidence.json"
```

四套共27例。按用户追加要求，测试验证本项目能力，不重复认证KC的锁定阈值、错误OTP、
设备注册或禁用用户后的内部会话保留方式；旧复杂MFA实验及失败作为历史保留，不改记通过。
准备失败、仅发现用例、显式 `--case` 选择均不能计为完整套件通过。
逐项列出未执行项，保留原失败和 unknown。最终仍需同一 HEAD 的完整本地验收、
全部适用 CI、starter-gate 和独立审阅。

### I.4 规划标识与实际覆盖

原 `shared-example-core` 对应 I.3 的 `tunnel-shared`。以下名称仍为规划标识，
部分内容已有其他入口，未据此判定完整旅程通过。后续实现仍须在 I.3 补齐注册名、
实际命令、完整分母、选择器未覆盖清单和 CI 依赖，不能用未注册名称声称执行。
共享示例仅在专属 fixture 中提供本地演示用户，生产不得默认创建。

| 拟suite/检查 | 内容 | 禁止替代 |
| --- | --- | --- |
| onboarding-operations | J1–J8、未知结果、材料恢复、真实指定Agent准入、改名、健康/历史/权限、维护恢复 | mocked UI不能代替真实安装/WSS/DB |
| shared-example-oidc | 一次性KC、独立client、反序flow/refresh/SSO次数/精确绑定/独立业务授权 | 普通独立host OIDC不能代替shared |
| restricted-authentication | 只有Agent到模拟外部KC、HTTP本地交互、受控主题/OTP注册/必要actions/SSO/故障及TLS负测 | 仅后端token可达或宿主browser smoke不能代替严格网络 |
| edge-install-upgrade | Linux原生systemd初装/重启/诊断/人工升级/坏候选回退/私有文件安全 | 交叉构建/version输出或容器running不能冒充 |
| retained-tunnel-preview | 同manager lifecycle/固定routes/SourceBuild/持久数据/recover/refresh/失败保留/精确cleanup | ready不代替smoke；localhost不能冒充公网HTTPS |

每个结果至少含：fullSourceSHA+worktree状态/sourceHash、BuildID/artifact+镜像/浏览器身份、fixture/profile/网络阻断与TLS证据、安装平台实际执行身份、case/阶段/预期与实际结果、业务行/文件有限摘要、拨号前后计数、日志/结果hash、testExit和独立cleanup/保留状态。普通证据不含凭据/原始认证URL正文/cookie/token/DSN/私钥；原始trace/log按现有私有策略。最终完整CI/starter-gate与独立review均必须新发生，不能由此文档推断。

### P3 后续独立修复 · 预览接入体验

体验负责人及独立复核人为父/root，实施与自检为本任务 agent。integrationBase
`e4b5252766c2f5ea744bd0c68f2a2097678bf12b`（main c2f1f02 + Draft #58 4d192be）。
仅修复以下旅程，不覆盖旧证据、不执行人工主机安装、生产部署或 P4–P7。
权限矩阵无变化，最近名称沿站点、设备、应用读取交集及 tenant/owner 范围；
创建、诊断、验证、连接与健康操作各用原独立权限。生产 schema 变更为零。

1. UX-F1 私有演示有空闲批准入口，从新建到复用设备验证可操作，明确首次安装前置。
2. UX-F2 真实网关打开可读的接入示例，保留传输 oracle。
3. UX-F3 新建、冲突及未知恢复分层，最近记录可辨识，中文诊断和下一步保留可复制引用。
4. UX-F4 亲看 1440/390/320，核对换行、底部动作、键盘、Esc、焦点、草稿与后台刷新。
5. UX-F5 保持授权、会话、操作归属、迟到响应、未知结果、请求幂等与版本保护。
6. UX-F6 体验复核与技术验收分别记录。涉及运行时和 fixture，先跑 Go tunnel、前端
   test:state/lint:starter、node --test scripts/tunnel-*.test.mjs 和真实 preview-tunnel；
   固定 HEAD 后跑显式专用 STARTER_TEST_POSTGRES_DSN 的 bash scripts/verify.sh、
   适用隧道专项及完整 CI/starter-gate，未覆盖项单列。

开发自检（非最终验收）：独立预览 A/B 均由新设备注册后复用在线连接，新建→指定验证→
打开示例页→检查与历史走通，原 JSON 与 1024 字节响应保留。窄屏实看发现新请求路由
重挂也会带 request，故仅冲突或未知结果自动展开，手动恢复由键盘展开。
Node 制品负例在 umask 077 下新增文件为 0600，与声明 0644 不符；正常 umask 下
最小复现和 215 项回归通过。最终源码、技术结果与独立复核在依赖 PR 更新。
