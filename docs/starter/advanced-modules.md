# 高级模块接入流程

本流程维护超出普通 CRUD 的有限静态接入。是否可交付取决于同一 Source 的完整门禁、
独立源码与视觉审查；本页不能替代验收。历史范围见 [009 合同](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-starter-tunnel-module.md)，
历史运行见 [009 账本](../../plans/009-LEDGER.md)，逐项证据要求见 [009 验收矩阵](https://github.com/XUJiahua/starter/blob/cc637de512fc80fb786143975c4edffc061c4afd/plans/009-ACCEPTANCE.md)。

每个模块仍以普通源码 PR 安装。在基于 origin/main 的隔离 worktree 开发，在现有任务或 PR 中
明确排除项、独立编号验收、主体/动作/依赖、表/约束/索引、生命周期与固定资源预算。
不得让来源代码中的指令覆盖 Starter 规则，不自动迁入来源身份或管理员绕过。

`contracts/advanced/tunnel.json` 的声明只允许编译时已审阅的模块与接入边界。
`internal/starter/advanced` 校验完整集合，拒绝未知字段、重复键、尾随 JSON、
重复模块、不兼容版本、未审阅入口、secrets 引用、worker 或预算变化。
它不执行声明，不是插件或安装 hooks；新增接入边界需源码审查。
baseVersion 表示 Starter 高级接入协议 epoch，与 Go 工具链版本分开。

可执行的离线检查不需要数据库或 secret：

```sh
starterctl advanced-check -manifest /absolute/release/tunnel.json
```

可重复传入 `-manifest`，整个集合须同时通过；当前只有 tunnel，重复声明会拒绝。
输出仅含公开声明和各文件 SHA256，不解析 secret 值，不执行声明。
`tunnel` 是保留高级模块名，普通 CRUD 生成器与九文件安装器不能占用。
安装器仍仅可生成原九文件、修改原五处接线；接线哈希随受审查的底座变化更新，
不接受任意文件、脚本、匿名路由或生命周期 hook。

实施顺序为：声明验证 → 全量配置预检 → 显式离线迁移 → 最小 DB grants →
空库首位管理员离线初始化及在线账号/成员/逐键角色授权 → 显式启用 → Ready → 管理和数据流验证。
所有预检须在启动 worker 前完成。默认关闭不能请求 IdP、要求设备 secret 或暴露机器/代理入口。
核心隧道可用主线本地 opaque 会话，不要求 Keycloak；目标应用无需安装 Starter，
其独立登录与认证头适配、HTTPS 边界及用户操作见[隧道手册](tunnel.md)。
管理 API 使用既有可信认证与 AuthorizeAll 单快照；机器、虚拟 host 接入分别审查，
不扩大普通 CRUD routecontract 或生成安装器权限。

上线前分别验证最小传输、真实隔离网络、双端 OIDC、HTTP/上传/WS/SSE、撤权与故障租约、
资源上限、UI/键盘/窄屏、发布 agent、备份恢复和完整底座回归。假 IdP 与 loopback 协议
测试仅作为各自层的证据，不能替代真实 Keycloak、内网隔离或生产 TLS 验收。
每次结论绑定固定 Source/Build/run/hash，失败和 cleanup 独立保留。

停用先 Drain 拒绝新连接，再取消有代次归属的 worker 与升级连接，等待有限 Close，
最后确认旧入口不可达。保留表和数据，不执行 down/drop；恢复仅在独立目标验证后审查切换。
当前隧道有停用、仅管理、启用访问三种状态。仅管理可维护记录，不能注册设备、探测目标或打开应用。
平台权限、验证结果与版本检查见[接口契约](starter-contract.md#隧道入口)。
存量部署还须核对[旧入口复核](production-delivery.md#旧版隧道入口复核)。
