# 当前唯一 schema

新空库由 `starterctl install` 离线安装完整 manifest；启动和 HTTP 只检查 schema，不创建表、迁移或 seed。
物理 ledger `starter_v2_schema_migrations` 及历史 v2 文件路径只是保留的历史名称，不代表兼容运行模式。
迁移追加且带 checksum，历史 SQL/contract 字节不改写。
CI 在提交的 Git tree 上比较正式候选与目标基线：
`server/internal/starter/migrate/sql/` 中既有文件不得删除、改名、修改内容或 mode；
根目录迁移必须是四位数字前缀加描述的 SQL，同一序号只能出现一次，
新增序号必须大于基线最大值（历史 v2 方言文件冻结）。
并行 PR 如分配同一序号，后合入者更新 main 后须重新编号自己的未合并迁移，
禁止改写已经进入基线的 SQL。此静态检查不替代 SQLite/PostgreSQL 实际迁移、
checksum 和离线备份恢复验收。

`0012_identity_tenancy.sql` 是经确认的替换迁移：删除旧账号、membership、Manager、profile、namespace、generation 与绑定体系，建立账号、本地凭据、租户、成员、角色、分配、外部身份、会话、提供方与身份审计表。
迁移器在执行前拒绝任何旧账号、旧授权、业务或导入数据非空的库，不能用于生产数据清空或自动回填。
新库安装也经过历史链和这一前置检查。旧开发库应重建；没有历史升级互通、adopt 或自动 owner 映射。

账号 UUID 与租户可读 ID 是不同字段。租户 ID 沿用现有字符约束，创建后不可修改；账号只有本地密码凭据可有 username。
完整表、索引、CHECK 与复合外键见[实际迁移](../../server/internal/starter/migrate/sql)，设计背景见[身份设计](identity-design.md)；[SQL 草案](identity-schema-draft.sql) 保留设计依据，不参与运行。
身份认证与角色只有当前本地数据库为授权来源，外部角色、邮箱、用户名和旧 authority 均不能推导分配。

SQLite 每个连接启用 foreign_keys；连接回收、事务孤儿拒绝、独立 catalog 与关键约束有测试。
生产 PostgreSQL 使用独立 owner/app，最小权限、恢复和并发保护须在一次性数据库验证。
每次迁移前备份；恢复到独立目标后检查完整 ledger、所有表内容、会话与真实角色/业务行为，再审阅切换。
离线客户/附件导入仍须显式审阅 tenant/owner 映射。旧授权数据非空拒绝执行的规则不能用跳过检查绕过。

`0013_provider_renewal_observation.sql` 追加提供方最近成功登录的续期观察与时间，仅用于提示，不参与授权；连接变更/重新启用清为未验证。0012 与更早 SQL 字节不变。

`0017_tunnel_onboarding.sql`仅追加operator入口目录、nullable application.entry_id与
setup确认记录/复合祖先FK，不改变原live hostname/单Agent唯一约束。
旧数据的批准入口映射由显式离线plan/apply完成，不在migrate/HTTP/startup自动登记。
HTTP runtime 的入口只读与 setup 有限 DML 由统一的 runtime-grants.sql 提供。
参见[应用接入保存](tunnel.md#应用优先接入保存012-p1)。


`0018_tunnel_agent_admission.sql`追加站点safety_revision、应用routing_revision与私有
agent_approvals。旧app routing_revision精确回填旧version；旧ID/owner/target/enable、
机器generation/有效凭据和历史checksum不变，不seed批准。显示改名只推进display version；
目标/入口/启停/新增删除推进安全修订。gateway原application_version字段改存安全
routing_revision，保留迁移前值映射。新增表仅授予 SELECT/INSERT/UPDATE。
既有owner新增key仅明确离线plan/apply，不在生产HTTP/startup自动授予。旧Agent升级同批
binary后保留有效机器凭据进入pending，再指定验证；旧capability不fallback。restore/
profile reset撤持久批准并审计，普通同Build重启仅丢瞬态证明，新连接固定目标复验后恢复。
实施与未验项见[012 P2](../../plans/012-P2-EXECUTION.md)。

`0019_tunnel_health.sql`追加可选健康profile、显式监测委托、有限历史样本与容量单例。
旧应用没有自动profile、委托或健康历史；单例只由离线迁移创建，启动/HTTP不seed。
profile与target routing修订分别保存，改健康path/status不改变业务准入；历史带原修订，
不当实时proof。委托仅真实授权人opt-in，后台专用查权不接受任意account/tenant/keys。
站点停用、显式profile变更和离线profile/restore reset撤监测委托；再启用需显式重新授权。
样本七天/每应用1440/全局100000为逻辑容量，有限TTL清理不承诺物理DB文件大小。
runtime 仅获 profile/委托 SIU、sample SID 与容量 SELECT/UPDATE(id)。
新health权限需显式分配，不借旧probe/verify自动授予。当前开发接缝和未接线部分见
[012 P3](../../plans/012-P3-EXECUTION.md)，不能据迁移已存在声称后台采样/历史页面已交付。

`0020_tunnel_health_runs.sql`仅追加委托运行观察列。旧授权保留原version/Authority/时间与范围，
新增last_run_state=never，其余实际执行/采样时间和存储状态为空；不以active推断一次采样。
原表库存、最小SIU grants不扩；full-row restore哈希覆盖新增列。离线迁移后worker才能运行，
不开HTTP/startup自动迁移；原始历史与当前连接证明仍分开。

`0021_tunnel_agent_catalog.sql`追加离线catalog单例及approval.catalog_revision。
旧行映射0仍只原exact-current，未自动批准新Build。显式停机catalog apply递增revision/digest，
清全部旧approval并同事务审计；撤回再加不重用revision。runtime仅catalog SELECT，不能写目录。
C1只交存储/CLI并拒非零启动；C2静态装配必须与完整opaque目录/DB修订/当前control精确匹配，
所有实际版本校验共用私有pin。未配置或错配仍拒非零启动；原生双Build升级验收仍独立。
恢复/切profile仍必须原显式trust reset清旧批准/nonce，不能从备份复制当前连接证明。

`0022_oidc_logout_states.sql` 追加服务端单次 RP-Initiated Logout state 表与 pending/expiry 索引；
`0023_tunnel_logout_pending.sql`（tunnel 控制面追加，基于 0022）增加一次性 gateway/RP 退出完成上下文
`starter_tunnel_logout_pending`（state_hash PK、gateway_session_hash、application_id/version、host、
tenant/owner、created_at/issued_at/expires_at、consumed_at/consumed_token 确定性 CHECK、expiry 索引与 partial
unique pending index）；由 `tunnel.Module.gateway` 在受信统一退出发起响应上写入、回跳拨号前原子消费；
`runtime-grants.sql` 最小 DML、tunnel schema catalog、verify-delivery/restore/evolution 表清单和
offline `ResetGatewaySessions` 清除消费者同步，不改变历史 0001–0022。
绑定 auth_profile/provider/provider_auth_revision/account/session_hash、服务端 TTL，completed/session-absent
与 audit_event_id 只在同事务条件更新后成立（不设 session cascade；不修改 0012 flows purpose/约束）。
`runtime-grants.sql` 最小增补该表 SELECT/INSERT/UPDATE/DELETE；reset 锁并清除旧 pending/consumed，
恢复后材料不能复活；catalog/delivery/restore 表清单同步。DDL/约束组合与 PG/PG 并发 barrier 测试见
[AC60 设计](../../plans/012-AC60-UNIFIED-LOGOUT.md)。

`0024_tunnel_shared.sql` 保留旧入口的 independent 约束列，追加受审 profile、固定站点
路由与构建清单、应用 shared 标识、一次性 ticket 的 page_revision。历史应用均为独立
站点，不能靠 legacy 映射切换 profile。独立站点仍按 hostname 唯一，共享部署按入口和
租户唯一，两者共用原 hostname 唯一的 operator 登记。目录仍仅离线写，runtime 仅
SELECT。没有新表或新增 grants。原 reset 清 ticket、gateway session 和机器批准，内存
页与私有 jar 不做迁移或恢复。见 [P4 实施记录](../../plans/012-P4-EXECUTION.md)。

`0025_platform_modules.sql` 增加平台模块的启停状态和版本，授予内置平台管理员
`platform.modules.read` 和 `platform.modules.manage`。缺少行表示从未启用。

`0026_tunnel_domain.sql` 在同一行追加后缀、检查结果、检查时间与控制台来源。
既有应用的 slug 默认为空，不推断或修改历史入口。新地址的可读部分在未删除行中
全局唯一，完整主机名在所有泛域名记录中永久唯一。删除时间使用软删除的 updated_at，
索引支持七天冷却检查。表清单不变。部署只执行一次统一的 `runtime-grants.sql`，
入口和 Agent 目录保持只读，业务记录仍不授予物理删除。

`0027_tunnel_activation_mode.sql` 追加 `management_only`。迁移时将已经启用但未通过
泛域名验证的记录设为仅管理。重启读取这个独立决定，停用和备份恢复的信任重置会清除它。

`0028_tunnel_catalog_reapproval.sql` 停用旧目录的启用行及无泛域名的旧模块，
清除 `slug` 为空的应用的临时票据和会话，保留绑定。旧部署实际放行范围无法从数据库推断，
按[旧入口复核](production-delivery.md#旧版隧道入口复核)完成显式重审。
