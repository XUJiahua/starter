# 012 P0/P1 首包：入口批准与应用接入保存/恢复

状态：实施中，首期P0–P7的第一个包；不宣称完整产品完成。新workspace `wks_066e596e7dd9a1d4`，branch `feat/tunnel-onboarding-model`，2026-12-13重新fetch基线仍`3b15e314eba9d75af9fdebb5ff7dd490906cfe68`；计划18f031c2以纯文档cherry-pick带入为b9aacb72。计划工作区不改，旧human allocation `96492117bbb04125b11d132b731e9c42`不操作。

## 本包范围/排除

实际实现：追加0017入口及setup schema；operator显式离线catalog plan/apply和旧行映射；只读批准入口；原子创建应用/必要站点/单Agent；读取/确认原请求、保存后编辑目标/标题的version+audit事务；最小Vue“接入应用”与恢复保存入口。独立hostname保留，shared/restricted/交互代理默认未启用。保留原host唯一/单Agent约束，无新worker/网络出口/自动发注册材料。

允许改动：`server/internal/starter/tunnel/{onboarding,entry_catalog,models,service,gateway_store,http,schema,quota}*.go`、仅追加`migrate/sql/0017_tunnel_onboarding.sql`及其`tunnel_onboarding_test.go`、`server/cmd/starterctl/{main,tunnel_entries}*.go`、`deploy/starter/tunnel-grants.sql`；Vue `web/src/{api/starter/tunnel.js,starter/modules/tunnel/index.js,view/starter/tunnel/**}`；现有tunnel browser fixture及case的必要适配/受影响grants、disabled、restore与delivery验收；本包plans及维护文档。其他生产认证/Agent协议默认值不变。原子保存不需要新增permission key或自动授予已有角色。

排除：P2完整安装向导/指定准入/diagnose、P3历史/preview生命周期、P4真实共享context、P5/P6 OIDC/SSO/OTP、P7完整产品收口。不动夜莺，不移植PoC身份、JSON allowlist或manager。SSO容器、无安装无手机的OTP真实来源、受限共享canonical后端通路仍是未证高风险，阻塞各自后续包而不阻塞本包普通接入保存。

## P0 本包冻结决策

- approved entry为operator离线登记的稳定UUID+精确HTTPS authority+固定`website-independent` profile。还必须匹配runtime原AllowedHosts；数据库登记不扩大配置allowlist。无租户entry写接口/任意publicHost输入。原legacy CRUD继续原批准host allowlist；已登记host必须复用对应entry、不能绕过停用记录；未登记legacy应用仅沿原独立网站合同，不冒称已迁移。
- Application保留原ID/tenant/owner/site/target/enabled，新增nullable entry_id；不删除global live hostname唯一，entry live绑定也唯一。旧行不自动合并：catalog须明确逐个applicationID/version→entryID映射，authority必须一致；未映射live旧行时apply拒绝。变更采用停机ack、DB锁/规范snapshot plan hash、事务审计，旧绑定version推进且旧gateway信任清理，失败全回滚。
- setup UUID与request UUID分开；唯一(tenant,actor,requestID)，规范输入摘要固定。相同输入确认返回既有绑定，不重复创建/补发材料；不同输入409。保留确认记录及引用（包括soft-deleted目标），不按TTL删去幂等证明。目标已删除/不可见时返回明确拒绝而非重建。永久业务/审计行保留与当前主线一致，P1没有后台清理器或内存队列。
- 新site/newAgent/新app/setup一次事务：一次AuthorizeAll读取此次所需全部keys、相同Decision scoped父子读写，actor赋owner。已有site与Agent必须显式ID/version复用；不暗创替代Agent。记录当前enabled但未注册/未上线，保存成功不等于可连接。
- PG保存锁顺序owner quota→entry advisory namespace→site→application；沿用原advisory函数EXECUTE，不授予entry UPDATE。真实最小runtime浏览器发现FOR UPDATE也要求目录UPDATE，故以独立entry命名空间替代；目录SELECT与离线apply独占表锁仍相斥。hash碰撞只额外串行，不扩大权限；无新网络/worker。
- PATCH setup仅更改当前绑定app的标题/目标，必须setup version和application version；entry/site/agent不变。创建请求digest不被编辑改变，迟到的原创建确认只能读当前结果、不能重放原值。变更调用原OnChange于commit之后以失效旧路由/会话；display稳定身份的进一步优化归P2。
- catalog最多256条；body原8KiB；setup沿原每站点32app与单Agent约束；无TTL任务、额外worker/连接池/IdP请求，原2edge/global16/edge8/pending16/2秒准入和原传输预算不变。附加状态是DB业务行，不在内存无限积累。

## 权限矩阵

- 入口只读/setup读：sites.read+agents.read+applications.read交集，tenant/owner和父子条件。
- setup新建：以上+applications.create；新site额外sites.create；新Agent额外agents.create；复用Agent只要关联read/version。
- setup编辑：以上+applications.update；同Decision限定setup及当前parent/target，optimistic版本。
- credential/probe/connect仍独立原key；保存/查询/确认不调用它们、不自动补grant。
- catalog plan/apply：仅离线operator DSN，apply需ack-stopped与plan hash；HTTP runtime只有entry SELECT，setup SELECT/INSERT/UPDATE，无entry写或setup DELETE。

## 对应AC与验证

本包覆盖AC01–AC10、AC11/12/14–AC18的保存/恢复子集；AC13/19/20完整向导/安装等后续范围明确不算通过。AC69/70本包适用门禁执行但不等于P7整期通过。定向：service/HTTP/CLI、未登录/foreign tenant/foreign owner/readonly/撤权/forged DTO、竞争/未知响应确认、stale version、audit rollback、旧映射/最小PG grants；最小真实Vue保存/恢复/编辑。最终clean SHA完整`bash scripts/verify.sh`及显式新owned PG `STARTER_TEST_POSTGRES_DSN`。不改变身份协议，KC只按原完整门禁要求，不额外声称新SSO验收。

首候选a189f866的定向service/CLI/race、前端52项state/lint/build通过，已推送draft [PR #53](https://github.com/XUJiahua/starter/pull/53)。完整verify首轮在backend发现：(1)测试Dataset owner无CREATE ROLE，属测试DSN前置选择错误，改用同一owned一次性集群的operator测试账号，不改变实际runtime grants；(2)disabled-tunnel测试需先删除新增setup外键表，保持其“不存在任何optional表也可启动”的原断言。两例最小PG/race复现修正后通过；首轮原日志私有保留，不计完整门禁通过。

验证使用任务私有root `/tmp/starter-tunnel-p1-04xch356`、owner标签`starter-tunnel-p1-04xch356`，与旧human preview无关。最终实际source/build、各命令结果及cleanup在PR记录；证据不包含DSN/原始认证正文。独立review由父会话安排，不把自查叫独立review。首包不替代全局AC与P7最终产品验收。

专项入口：`node scripts/prepare-browser-apt.mjs`显式准备签名固定的公开NSS包；`node scripts/test-e2e.mjs --suite tunnel --artifact <同源manifest>`（诊断可加既有`--case`，不计全suite）；`python3 scripts/verify-tunnel-grants.py --out <新private-home子目录>`；`python3 scripts/verify-snapshot-mutant.py --out <新外部目录>`；`node scripts/verify-tunnel-restore.mjs --artifact <同源manifest>`。首轮缺公开包、目录文件未在精确fixture policy登记、CLI JSON多出完成提示，均已定位，未通过放宽断言/挂载/超时规避。增加实际CLI单JSON回归、仅pg-control可读固定catalog负例，以及非空setup整库恢复后原request确认。c3e7b476独立PG最小grants与snapshot mutant通过，属于该SHA证据；后续精确HEAD门禁另记，不移用旧PoC验收。

真实浏览器故障注入保留原用例全部断言及有限超时：旧UI验收主动过期来源会话后，新增流程先显式真实登录；丢响应使用浏览器CDP响应阶段，不能用宿主侧`route.fetch`跨过fixture网络边界。补充直接HTTP的未登录/身份提示/forged tenant/owner/host/重复字段和缺写权限拒绝，以及编辑审计故障同时回滚应用/setup版本且不发OnChange。此处只记录诊断修复；最终通过以同SHA实际结果为准。

5ecccc38的真实browser定向case通过：原UI断言、原子保存提交后截断响应、恢复只一POST、刷新/编辑/再刷新、迟到原请求确认保留新目标、409 stale/400 forged Host、1440/390/320截图及无横向溢出；`state/runs/d479daf3-ba6b-463e-8bfa-77819410ffcf/.../f0b41b46-800e-45c8-96e3-d0cacc8658dd`，资源已精准清理。补充的实际pre17 SQL+原checksum旧ledger夹具在SQLite/PG race定向通过：升级保留site/agent/app原字段/版本、历史ledger不改、entry未自动绑定且新表无seed。此旧源码/开发定向证据不代替最终候选完整验收，最终结果在PR #53按精确HEAD记录。

### 完整验收触发的最小范围修正

a783f6f7完整PG backend/vet/race/build与全部其余浏览器case通过，但members首例在CI及本地触发原30秒超时（启用时原因为空）；单例不稳定复现。新增受控“状态已提交、行reload仍暂停”回归在cf676048约4秒稳定失败：旧`memberState` helper只等确认点击就返回，下一步在未就绪状态填原因；原原因输入也未锁定。允许附带最小修正：`web/src/view/starter/members.vue`原因字段仅增加busy禁用，`web/tests/helpers/identity.js`等待真实响应200/确认关闭/下一状态可操作，`web/tests/members.spec.js`增加独立held-reload回归，`scripts/runtime-env/results.mjs`只登记该新case的fault-injected-live分类。无身份后端/授权/DDL变更，无超时或断言放宽；新members完整分母为6，其他suite不减少。原a783证据不计新HEAD通过，旧CI精确取消后等待新候选完整验证。其旧日志、红例与精确资源cleanup保留在本任务private root。

c79d85af的受控回归和members完整6例均已通过；该CI另正确拒绝未登记的新case。本包允许在`scripts/preview-case-map.mjs`明确新增项清单增加此唯一精确title/project/fault分类，保留原map全部行、原denominator、严格相等和Source绑定，不修改`PREVIEW-CASE-MAP.json`。原命令本地先红复现后再验证登记；这是验收清单维护，不删case/跳断言或扩大允许范围。c79本地完整运行在该已知清单修复前停止，仅终止核验了cwd、task环境及进程归属的本任务verify树；临时PG最终按原allocation整体清理，旧human不操作。

### 3d952a09 独立双轴 review 后集中修复

父会话安排的 Standards/Spec 独立只读审查尚未通过：两轴去重后确认两个页面生命周期缺陷。(R1) same-fingerprint 权限背景刷新触发 load/accept，静默覆盖已保存 setup 的未提交 title/target 并重置 dirty；(R2) load 改变读取 sequence，导致旧 selectSite/submit/recover/reload 的 finally 无法释放其 busy，界面永久锁定。

本次仅允许修正 `onboarding.vue` 中背景读取、显式采用服务器版本、操作归属及过期响应防护，并在既有真实 tunnel UI case/helper 中补充受控重叠回归；不开始 P2，不强制 remount、不移除 session/view 防护，不无条件清除其他操作锁，不自动重放 mutation。对应 AC08/14–17/20 的本包恢复子集与 frontend-application 草稿合同。权限、DDL、后端协议、预算和原 case 分母不变。优先在现有 case 中证明草稿/dirty 保留、挂起读取/保存/恢复与真实权限刷新交错后的可操作性及单次写入；保留已提交未知结果的确认行为。

按 runtime/UI 安全影响选择严格验收：先定向真实浏览器红绿与 state/lint/build；汇总修改、冻结新 clean SHA 后再运行完整 verify（显式新 owned PG）、适用 tunnel 专项与完整 CI/starter-gate。3d952a09 及旧源码证据保持原归属，不计新 HEAD 通过。独立 reviewer 由父会话安排只复查最终增量，实施者不能宣布 review 通过。未改 nested remotedialer 的本机 race 差异继续原样披露，不改探针/断言/超时。旧 human allocation 六容器与 loopback 不操作；新诊断资源独立 owned，最终精确清理。

实际红例源码 a94abfe1（生产页面仍为3d952a09）：既有 UI case 内五个检查均失败——same-fingerprint focus 后未提交名称变成已存名称，selectSite/显式重读/已提交编辑/显式请求确认的按钮在真实响应释放后仍 disabled。`state/runs/d3803aab-6281-4447-bc45-1dfa0c66729f/.../a83c7f3a-6dd3-4414-a1fe-56d816c3b3e8`，case failed、cleanup success。首轮4512的四个已观察失败保留原属，其恢复页进入存在 driver 导航问题，改为同浏览器独立 tab 后取得上述完整红例，不把 driver 超时充作产品缺陷。

修复约定：读取 sequence 仅淘汰旧读取；操作持有独立对象及原session/view stamp，仅自己的 finally 能释放自己的 busy，实际导航/身份更换才 reset。背景 load 更新目录/列表，不 adopt 已有编辑器；首次/未知创建确认还需原 revision、字段快照且没有新操作/新编辑。明确 reload/recover/保存响应才 adopt，reactive baseline 维持 dirty；背景读取保留已初始化表单 DOM/focus。unknown 写入期间锁定字段，已保存应用必须显式重新读取，不因背景刷新解锁或重复 mutation。真实回归另外覆盖读取暂停期间的新草稿与保存响应丢失同时刷新；原 case 名称、分母、180秒预算和权限断言均不变。最终绿例/clean SHA/完整门禁与资源结果在PR53按新来源记录，不预先认定独立review通过。

### 7a0 之后：provisioning 有界观测与限定诊断

来源固定：7a0bcdf4 的两项修复已获父会话两轴独立增量复审通过；本机完整verify（显式新owned PG）exit0及cleanup保留原属。CI49090686644的provisioning原case在第89行原5秒空列表断言not-found，starter-gate红阻塞合并；本机单例与全套通过、两边均有RoleNames诊断不足以归因。已有普通证据缺少失败时路由/ready/可见错误/列表HTTP状态。本轮处于diagnosing Phase1反馈建设，不预设因果结论，不称未复现为修复。

允许路径：原`web/tests/provisioning.spec.js`及专用只读helper、`scripts/runtime-env/results.mjs`的有限白名单投影与安全回归；仅必要的维护说明/本记录。观测在assignment成功后启动，goto结束与原断言失败点采样；最多2个快照、8个本阶段同origin精确GET projects事件、有限整数/枚举/布尔/null，原异常重抛。未公开的生产context/view/list内部状态标为不可得，不因取证导入/初始化生产单例或新增身份调试面。权限矩阵：仍由原测试身份与原API授权，仅观察已授权fixture；无新动作、权限key或身份推导。schema/DDL/迁移影响为零。排除auth/context/crud/navigation行为修改、先改RoleNames、P2、第三方nested协议/探针、超时/断言/分母变化、写重试与自动刷新。

编号诊断AC：D01阶段隔离，早先预期403不进入post-grant观测；D02真实可得DOM/路径类别与未知内部状态诚实区分；D03 goto及原失败采样且保留原异常；D04报告枚举/字段/大小白名单，拒绝额外字符串、认证正文/headers/fullURL/HTML/HAR/原始trace，现有0600/0700证据边界不变；D05 8事件/2快照/有界读取及listener/timer清理；D06本地新owned fixture原case仅一次，保留5秒断言/90秒总预算、case名称/分母/网络，报告是否复现；D07如需CI只用现有明确`ci-lanes: provisioning`入口的新固定观测提交取证，不rerun旧workflow/job，partial不算合并证据。旧human allocation六容器/loopback、spike/计划/父dirty工作区不操作。

验证入口：受影响Node安全/报告回归、语法/lint/diff；观测独立commit后`node scripts/test-e2e.mjs --suite provisioning --source FULL_OBSERVATION_SHA --case ed908899f68c5eac16a8-86b5adf2e8860460dd09`一次，原Environment/Dataset/exact-owner cleanup。复用现有private state/scratch时保持原8GiB软件/5GiB空闲预算，不覆盖7a0证据。此阶段明确由用户授权仅诊断，不冒称final acceptance；若后续有根因修复，固定最终新SHA再按严格影响矩阵完整verify/PG/适用专项/完整CI及父安排的独立增量review，不在每次观测编辑启动全套。

具体报告接缝：使用Playwright已有[runtime annotation](https://playwright.dev/docs/test-annotations#runtime-annotations)，由原`caseResults`仅对精确provisioning标题/file/project投影有限`navigationObservation`；不改runner/CI选择或建新manager。DOM读取最多250ms，goto采样不await原断言之前，失败采样后重抛原异常；page生命周期不可读时报告timeout/unavailable。只读取既有DOM的路径类别、expected-tenant布尔、documentReady、CRUD/项目heading/读分支、aria-busy、empty、space选择及alert计数；contextReady/viewCurrent/hasTenant/canRead/listReady原始内部refs始终null（不可得），不把DOM推断当授权/内部ready事实。不获取headers/body/failure.errorText；本阶段更早预期403不入队。监听器按原函数精确移除，不影响其他监听器。安全回归加入既有`ci-suite-evidence.test.mjs`，保持原report私有0600/0700与所有状态/分母判定。

### d3 之后：原 provisioning 驱动的初始路由前置修正

实际来源：`d3dae12757a0d7f08cad76c1439c492b3b3f94d2` 的诊断 CI [49097467669](https://github.com/XUJiahua/starter/actions/runs/49097467669) 复现同一原5秒断言失败。goto959ms与失败5942ms均为account、expectedTenant=false、空间选择alpha=true、目标CRUD/heading未挂载、visibleAlerts=0，post-grant精确projects GET为0；captureFailed=false、listener detached。另一case通过，两fixture cleanup成功。该partial只用于诊断，不抵销7a0原CI红或构成合并证据；新现场也不证明所有历史失败均同因。

诊断先保留原fixture、初次账号/授权和真实reload→goto链路，以真实capabilities请求barrier控制顺序，不伪造响应或sleep。私有实验命令`node /tmp/starter-tunnel-p1-04xch356/navigation-control.mjs`第三次驱动（前两次仅模块发现失败、0 browser执行）得到：提前hash时557ms projects→5555ms account，原断言红、目标未挂载/GET0；先等新document账号heading时原断言及后续CRUD绿，GET1066→1077ms/200。前两次准备失败及cleanup单独留存，不计为产品缺陷；上述第一组只直接记录response200，下一组增加finished确认。

最小化结果均属同一d3 SUT，实验driver有独立SHA，不计普通suite分母：`navigation-minimal.mjs`删此前密码form/负例，仍540ms projects→5540ms account/GET0，绿对照GET1058→1068ms/200；`navigation-stable-grant.mjs`再把全部tenant/member/assignment移至首次浏览器登录之前，仍598ms projects→5589ms account/GET0，绿对照GET1103→1115ms/200。后一组两方向都在原业务断言开始前释放且明确await真实response.finished()、200；没有把扣请求直到超时作为复现。稳定授权版本的第一次私有驱动仍期待“未加入租户”旧前置，未到观测阶段，独立保留为driver前置错误；修正该实验期待后才取得上述证据。每组独立Dataset/精确cleanup完成，private原始认证数据不进入普通报告。

可复核证据根均在`/tmp/starter-tunnel-p1-04xch356/`：`reports/provision-observation-ci-evidence.json`、`navigation-control-5a274cfe-9c95-43c7-ae34-a84397187f7f/result.json`、`navigation-minimal-e018f13e-5bb8-4360-9774-72b4c204ec5c/result.json`、`navigation-stable-grant-29c71e6e-024e-499e-983c-d32507f927e5/result.json`。目录0700/文件0600，driverCaseSHA、源hash、Dataset和cleanup各自记录。实验driver只在该owned私有目录，不进入产品manager/runner；精确原case仍由现有`test-e2e.mjs --suite provisioning --source FULL_SHA --case ed908899f68c5eac16a8-86b5adf2e8860460dd09`验收。

排序假设与预测：①初始SPA导航finalize覆盖过早hash，预测等初始账号挂载后不回退（红绿支持）；②live grant/context刷新拒绝，预测授权完全移到首次登录之前不再复现（实际仍红，不能解释该最小例）；③同文档hash操作独立于SPAready丢失，预测ready后仍回退（实际绿，不支持）；④此前密码form/dirty影响，预测删form后不再复现（实际仍红，不支持）。当前最小例表明原自动化驱动的准备前置缺失，未证明用户菜单产品路由缺陷，也不声称旧CI全部同因。

固定依赖依据为锁定的vue-router4.6.5[官方源码](https://github.com/vuejs/router/blob/v4.6.5/packages/router/src/router.ts)：install初始push（969）、finalize初始replace（692–701）、markAsReady后setupListeners（885–893）。本项目`web/src/main.js`立即mount，`starter/navigation.js`初始guard等待`refreshContext`；初始route component尚未挂载时外部直接修改hash不能等同已就绪的router菜单导航。普通菜单属于layout route component，其可操作时机与本实验的未挂载初始阶段不同。[官方初始化说明](https://router.vuejs.org/guide/migration/#all-navigations-are-now-always-asynchronous)亦明确首导航异步。这里不导入生产router取证或扩大身份调试面。

本修正允许路径仅原`web/tests/provisioning.spec.js`与本记录；reload后、第二goto前精确等待可见“我的账号”heading。Playwright的reload先完成此次新document导航；等待放在其后，不能匹配旧document残留，不把HTML loaded当SPA ready。仍沿d3 observer覆盖整个post-grant阶段；原异常/有限白名单不变。权限矩阵、schema/DDL/迁移影响均为零；不改auth/router/context/RoleNames、case名称/分母、原空列表5秒和整case90秒、CRUD/授权断言、网络隔离、无sleep/retry/自动refresh/写重放。D08同一真实受控请求顺序修正前红/后绿且响应收尾；D09新document heading前置及原完整case定向通过、精确cleanup。先固定clean增量、受影响安全检查与定向结果交父安排独立增量review，不自行推下一CI或启动完整门禁；最终候选仍须完整verify/显式PG/适用专项/完整CI与starter-gate。旧nested本机race风险及human预览保持原归属。
