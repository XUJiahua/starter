# 隧道泛域名接入一期

需求来自 [goodloris/starter#7](https://github.com/goodloris/starter/issues/7) 及评审后的实施请求，体验负责人 john.xu。

平台在模块页保存后缀、自检和启停。自检未通过或构建不含正式 Agent 时只能显式选择管理模式。自检结果与模式分开保存，重启不会自动开放访问。租户从接入向导或站点创建应用，系统分配带随机标识的不可变地址，删除后可读部分冷却七天。只允许受信任应用共用后缀，控制台与应用分离可注册域。现有受审入口保留独立的目录审批。升级时暂停旧入口，按原生效范围重新审批。自定义域名、存量应用整体换址、简化 Agent 注册后续处理。

## 补充范围与验收

同一源代码在 Linux ARM64 和 Linux AMD64 分别原生构建、验证和发布。Apple Silicon 本地使用独占 Linux ARM64 环境。每个发布包提供同架构 Agent，跨架构原地升级、模拟器验收、在共享主机安装服务均不在本期范围。用户在当前架构启动环境、校验发布包，再按页面给出的平台安装 Agent 并打开应用。遇到架构不符时重新选择匹配的发布包。

| 操作者 | 权限边界 |
| --- | --- |
| 平台管理员 | 沿用模块管理权限，不能代替租户授权 |
| 租户成员 | 沿用站点、设备、应用和连接的实时权限范围 |
| 发布与测试人员 | 仅使用独占环境与固定来源，特权服务验证限独占原生 CI 主机 |

本次补充不改数据库、授权键和租约预算。原一期验收继续适用。

1. 原生构建、开发启动与重放能识别两种 Linux 架构，拒绝不支持的平台和混用。
2. 校验清单、各可执行文件、Agent 描述、下载和升级的架构与身份。
3. 逐架构固定 PostgreSQL、Keycloak、Playwright 镜像及签名 NSS 依赖，拒绝跨架构替换。
4. 两种原生环境通过隧道、OIDC、真实进程重启、长连接撤权和服务安装升级回退，保留现有身份断言。单独核查长连接在撤权前的可用性。
5. 两种架构纳入完整 CI 和 starter-gate，保留独立源码及体验复核。
6. 文档覆盖环境启动、产物选择、排障和原生验证。
7. 本地容器登录时不应出现租户成员字段解析错误。角色名称继续仅供本人查看，平台账号列表只见角色数量，沿用现有查询和授权逻辑。通过 identityadmin 回归及一次性 Keycloak 验证。
8. 恢复构建、重放、切换、重置与迁移审批都要绑定完整发布清单和来源。同架构互换合法包或仅替换 starterctl 后，即使 starterd 未变也要拒绝旧审批。用 `node --test scripts/preview.test.mjs` 和 `node scripts/preview-migrations.mjs --artifact …` 验证。
9. 原生容量用例必须保持两个站点的四条原始 WS/SSE，另有各六个真实 HTTP 200，随后 32 个超额请求全部 429，取消可释放并正常 Drain。用 `node scripts/test-e2e.mjs --suite tunnel --artifact … --case 5a8fe03a3184b72f755e-c6bb050d1e418ed859aa` 复核。慢读端已退出，检查前一请求释放与浏览器提交是否竞争。用状态码、允许的错误类别和相对时序区分并发限额、代理关闭和页面问题，按证据修复。
10. 同一预览两轮恢复与来回切换须使用真实可信浏览器、相同业务数据和各次独立显式登录。用 `node scripts/preview.integration.mjs --tunnel --artifact … --candidate-artifact …` 复核。比较 CDP 重连的浏览器状态、文档和登录提供方请求结果，定位残留会话或服务未就绪。保留原超时、进程身份和安全断言，不重试写入，不记录 Cookie、令牌或响应内容。两项均不改变业务权限和数据库结构。
11. 在同一隔离浏览器中，独立入口和共享入口各自使用新建、可清理的浏览器上下文。每个场景内的登录、Cookie、缓存、跨站跳转与连接复用必须发生在该场景原有上下文，保持信任根、OIDC 权限、进程和资源边界。浏览器故障须能区分请求未收到响应、渲染器退出和内存压力。不上传原始浏览器日志。
12. Agent 发布目录撤回后，旧模块不能把目录不一致误报为普通离线。诊断与探测均先按原有权限授权，无设备凭据、离线、在线与目标检查完成后的结果都必须受目录版本约束。当前目录的离线状态仍可查询。无新增权限、数据表或网络探测。

交付回归补充

首次双架构运行 [51912746883](https://github.com/XUJiahua/starter/actions/runs/51912746883) 在 `c287f199` 完成了两种原生发布。evolution 的三个传输测试仍写入文本代替可执行程序，缺失平台信息。ARM64 上单独执行 `python3 -m unittest discover -s scripts/tests -p test_ci_fresh_package.py -v` 复现了相同三例。停止旧候选，保留原始失败。传输夹具改用同一套离线 Go 样本，增加异架构替换且重算摘要的拒绝测试，再跑完整 Python 回归和新提交的全量验收。

[51913254043](https://github.com/XUJiahua/starter/actions/runs/51913254043) 的两种原生发布、Agent 服务与 Keycloak 已完成。浏览器准备和交付分配在业务操作前失败，Compose 的环境文件检查也失败，旧候选已停止。诊断固定源、镜像和平台，分别比较 Compose 与 Docker API 版本，依据失败字段确定修复。Compose 2.38.2 需要真实存在的环境文件。Docker 28.0.4 的 API 1.48 将公共配置未声明的 User 和 WorkingDir 显示为空串，新版省略。仅等价处理这一种表示，保持其他字段、非空值、层、架构及所有摘要检查。用 `node --test scripts/tunnel-images.test.mjs scripts/tunnel-http-demo-shared.test.mjs scripts/browser-apt.test.mjs`、两代客户端的实际镜像及 PostgreSQL 最小授权复核，重新运行双架构完整门禁。

[51914817829](https://github.com/XUJiahua/starter/actions/runs/51914817829) 的 `3df81927` 在两种原生架构上完成发布、Agent、交付、撤权、共享入口与 OIDC，AMD64 隧道和预览切换通过。ARM64 独立入口容量检查与第二次预览切换的显式登录失败，保留失败记录并停止旧候选。两项分别诊断。

同一版本在独立 Linux ARM64 环境的容量与预览对照都通过，无法仅据此判定原始失败原因。旧容量记录没有逐个响应，改用独立请求标识并逐个验证站点、状态和持续占用。两次切换的 CDP 重连均保留旧文档，最后一次还带有既存 Cookie。每次使用独立上下文，校验首个登录配置响应和实际文档构建编号。两种原生架构的六种撤权用例各自通过，原始 WS 与 SSE 在操作前持续至少 35.5 秒，操作后最慢 609 毫秒断开。保留原 Rosetta 证据，原有部分提前断开的原因尚未确定。

macOS 上直接运行生命周期单测时发现，离线 Go 样本在非 Linux 宿主上默认生成了错误格式，触发产物拒绝。仅样本指定清单声明的 Linux 目标和当前 CPU，样本不运行。使用 Go 1.27.2，`node --test scripts/tunnel-{capacity,attribution,lifecycle}.test.mjs` 在 macOS 和 Linux ARM64 上均通过 165 项。发布和实际进程验证仍须原生 Linux。

[51919373615](https://github.com/XUJiahua/starter/actions/runs/51919373615) 的 `b24627ed` 两种架构预览恢复、来回切换和五次登录均通过。ARM64 的容量检查中 A 站六个请求均成功，B 站两个成功、四个在 55 至 59 毫秒内没有收到 HTTP 响应。控制器没有代理失败记录。ARM64 OIDC 的六项中五项在不同页面失败，其中一次目标已关闭，两次停在登录入口，提供方撤权正常。保留原始记录并停止旧候选。

用同一原生 ARM64 包和真实证书做一次默认标签与独立上下文登录页的只读对照，看到登录按钮即结束。对照页面请求结果、内存事件及浏览器错误类别，区分页面未就绪、网络中断或浏览器资源不足。验证使用 `node --test scripts/tunnel-{attribution,capacity,lifecycle}.test.mjs`、容量单例与 `node scripts/test-e2e.mjs --suite tunnel-oidc --artifact …`，任何登录、写入或资源失败均不重试。沿用既有身份、权限和表结构。

对照期间发现页面会自动 POST 获取验证码。确认该路径后，在同一发布包的独立测试库完成另一组，均未提交登录或业务写入。两组页面和登录配置均返回 200，无 OOM 记录，未复现托管机错误。专用上下文覆盖完整场景，关闭浏览器首次运行、后台联网与组件更新，保留原配额和原生证书链。仅在失败时通过原有结果记录固定错误类别和已校验归属的浏览器日志信号。Linux ARM64 上相关 Node 回归 424 项通过。

[51924090976](https://github.com/XUJiahua/starter/actions/runs/51924090976) 的 `04981681` 已在两种架构完成发布、Agent 和交付验证。AMD64 后端 `TestModuleCatalogAuditRollbackAndPostCommitWithdrawalRejectLatePublication` 报告旧目录诊断错误为空。若租约先检测到目录变化并断连，原有离线分支可能先于目录检查返回。固定使用无凭据与已注册离线两种状态，比较撤回前后结果，要求未授权者仍先拒绝、已有审批不能恢复，均不增加目标请求。用 `cd server && go test -race -count=1 -run 'TestModuleCatalog|TestModuleReadOnlyDiagnostics' ./internal/starter/tunnel` 和完整门禁验证，保留原有在线撤回测试。

在 Linux ARM64 独占环境，新增离线回归的四次撤回后检查均复现错误为空。诊断和探测共用连接状态读取，离线与在线均核对数据库当前目录，再决定是否进入固定目标检查。保留网络返回后的第二道目录检查。原失败用例、新增回归等 12 项顶层测试在 `-race` 下通过，`go vet ./internal/starter/tunnel` 通过。

执行 `bash scripts/verify.sh`、PostgreSQL 专项、`node scripts/preview.mjs build` 和 `replay`、`node scripts/verify-artifact.mjs`，以及原生 CI 中的 tunnel、tunnel-oidc、共享入口、agent-native、交付恢复和下游验证。
