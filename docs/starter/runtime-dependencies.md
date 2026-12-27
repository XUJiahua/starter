# 依赖整改与旧在线工具退役

当前版本以 [server/go.mod](../../server/go.mod)、[web/package.json](../../web/package.json) 与唯一 pnpm 锁为准：
Go最低1.27.2、Node24、pnpm10.34.8。下列身份选型与清理测量是指定日期/提交的历史快照，
其中的依赖版本、包体与audit计数不代表当前HEAD；当前扫描从该HEAD的dependencies CI原始报告核对。

## 身份体系依赖变化（2026-12-10选型记录）

选型与维护/许可核实日期为 2026-12-10，来源见 [设计第14节](identity-design.md#14-库选型核实日期2026-12-10)。优先复用现有库，未新增 npm 依赖。

| 变化 | 版本 | 用途、原因与许可 |
| --- | --- | --- |
| 新直接依赖 | doyensec/safeurl v0.2.6 | 成熟 SSRF HTTP transport；Apache-2.0。额外地址白名单/部署规则由胶水代码约束。 |
| 新直接依赖 | zitadel/oidc/v3 v3.55.1 | RFC7662 introspection 客户端及真实测试 OP；Apache-2.0。不自研 OIDC 协议。 |
| 新直接依赖 | golang.org/x/time v0.15.0 | rate.Limiter；BSD-3-Clause。 |
| indirect → direct | go-jose/v4 v4.1.8 → v4.1.9 | JWKS 解析，ZITADEL 最低版本要求；Apache-2.0。 |
| 既有直接升级 | x/oauth2 v0.36.0 → v0.38.0；x/crypto v0.46.0 → v0.53.0 | ZITADEL 模块声明的最低版本，MVS 无法保留较低版本；BSD-3-Clause。密码/令牌/回调测试验证兼容性。 |
| 既有传递升级 | x/net v0.48.0 → v0.55.0；x/sys v0.39.0 → v0.46.0；x/text v0.32.0 → v0.44.0；x/sync v0.19.0 → v0.25.0 | ZITADEL/crypto/text 的最低版本要求；BSD-3-Clause。 |
| 既有传递升级 | rogpeppe/go-internal v1.12.0 → v1.14.1 | OpenTelemetry auto/sdk 模块约束；BSD-3-Clause。 |
| 新传递依赖 | doublestar/v4 v4.10.7、xxhash/v2 v2.3.0、chi/v5 v5.5.0、go-logr/logr v1.4.4、stdr v1.2.2、gorilla/securecookie v1.1.2、muhlemmer/gu v0.3.1、httpforwarded v0.1.0、rs/cors v1.11.1、zitadel/schema v1.3.2、otel auto/sdk v1.2.1、otel/metric/trace v1.46.0 | ZITADEL RS/OP 依赖闭包；具体第三方许可随发布依赖清单保留，不因 indirect 省略。 |

coreos/go-oidc v3.22.0、Gin v1.10.0、GORM v1.31.1 保持原版本。删除未再被源码导入的 JWT v5.2.2；新身份入口只接受 opaque 本地会话。tidy 同时删除旧 kr/pretty、go-difflib、go-internal 的显式 indirect 要求；go-internal v1.14.1 仍属于依赖测试闭包的 go.sum 校验项。没有执行全局升级或修改共享 node_modules。
`go.mod/go.sum` 补齐后使用默认或 `-mod=readonly` 检查，不再使用 `-mod=mod`；最终 PR 必须列出变化和实际测试结果。上面的兼容性说明是验证目标，未完成的专项不得混称通过。

## 独立Starter清理实测（2026-12-06历史快照）

2026-12-06用`scripts/measure-cleanup.py`对PR19最终91a0feaf与当前实现0a9d7d2b的精确Git archive分别构建：
同Go1.26.10、Node24.22.0、pnpm10.34.8，按各提交冻结锁安装，production Vue实际嵌入starterd，
相同linux/amd64、CGO_ENABLED=0、trimpath/buildvcs/buildid flags、每边初始空Go编译cache。
依赖集合本身是被测变化，未使用缺vite的失败作为基线。后续0c242e89只把既有build-tagged fixture测试加入门禁。

| 指标 | 91a0feaf | 0a9d7d2b |
| --- | ---: | ---: |
| starterd依赖Go packages（含标准库） | 1001 | 362 |
| 非标准库packages / module graph | 743 / 394 | 137 / 102 |
| 前端声明生产依赖 / 安装实例（含dev） | 35 / 427 | 11 / 328 |
| 未剥离且嵌入实际Vue的starterd bytes | 94,825,104 | 37,164,427 |
| Vue dist bytes / 逐文件gzip合计 | 2,753,854 / 1,259,017 | 2,713,797 / 1,246,083 |
| 单次冷Go build / Vue build秒 | 101.34 / 4.30 | 33.03 / 4.10 |

源码、锁摘要、逐文件bytes及原始构建log见[可比报告](../../plans/evidence/003-m5-comparable-builds.json)与[证据索引](../../plans/evidence/003-m5-evidence-index.json)。
单次共享主机耗时不是性能承诺；Vue包含共享布局、当前品牌呈现和新授权UI，包体只小幅下降。
同轮pnpm生产audit为0；完整树有1项dev moderate（ESLint传递glob，GHSA-c6wh-w8c3-cv3g），没有忽略名单，
[完整audit](../../plans/evidence/003-m5-dependencies-full.json)保留路径与registry原始结果，发布前重跑。

## 当前包管理器

当前交付统一使用上游固定的 pnpm 10.34.8 与 pnpm-lock.yaml；CI/构建采用 frozen 安装。
`scripts/verify-dependencies.py` 执行 `pnpm audit --prod --json` 和完整 `pnpm audit --json`，
保存原始报告及 v2 摘要中的管理器/锁 SHA，生产 high/critical 或 registry/格式异常仍拒绝通过，无例外名单。
pnpm 的 advisory/路径计数与历史 npm 的包漏洞计数口径不同，不能用数字变化宣称漏洞增减；须审查实际 advisory 和路径。
`web/pnpm-workspace.yaml` 仅允许 esbuild 与 vue-demi 的依赖安装脚本；不是漏洞忽略名单。
生产仅支持专用 starterd 发布脚本：真实前端 dist 嵌入 Go 二进制。独立 Nginx 前端、旧二合一镜像和旧 Compose/Kubernetes 模板已退役。

选择背景：上游原本固定 pnpm，Starter 先前建立 npm 锁和 CI 后未统一 legacy Docker，
接手审查发现后，用户明确要求回归上游 pnpm。迁移范围与验收见 执行证据保留在 Git 历史。
采用官方 [import](https://pnpm.io/10.x/cli/import) 与 [frozen install](https://pnpm.io/10.x/cli/install)；
审计格式依据 [pnpm 10 audit](https://pnpm.io/10.x/cli/audit)。
导入检查确认全部 466 个唯一包版本及 integrity 保持一致；@popperjs/core 原本就是 @sxzz/popperjs-es 的 alias，
新锁只是明确真实包名。初始审计 high/critical 均为0，生产/完整树 moderate 分别为3/4；
见 [迁移快照](evidence/pnpm-migration-2026-12-05.json)，后续发布仍须重跑审计。

## 历史 npm 整改证据

以下为 d358e38b 及此前阶段的 npm 运行快照，保留命令、计数和原始制品，不作为当前 pnpm audit 结果。

已将Axios 1.8.2精确升级至1.22.0；删除无应用import的npm/install/path、
无脚本/import引用的5个Vue CLI包及babel-plugin-import。项目继续使用Vite，Node脚本使用内置path。
用户明确选择移除旧在线表单设计器与动态Vue预览，故移除其执行/设计代码和
@form-create/designer、无独立引用的@form-create/element-ui、vue3-sfc-loader及传递链。
旧菜单组件路径保留静态退役说明；离线startergen/starterverify、业务模块和其他受开发边界保护的工具保留。

没有执行audit fix --force、降级依赖或主版本重构。当前audit计数：

| 范围 | 基线 | 当前 |
| --- | --- | --- |
| 生产依赖 | 43：7 high / 36 moderate | 14 moderate，high=0、critical=0 |
| 完整依赖树 | 65：2 critical / 14 high / 49 moderate | 18 moderate，high=0、critical=0 |

这些是npm包/传递告警条目，不是独立可利用漏洞数；不是“所有依赖问题已清零”的声明。
精确lock摘要、版本/删除项与中间剩余链见 evidence/npm-production-audit-2026-12-05.json。
剩余moderate包括旧图表/富文本等依赖，今后更新必须重新评估，当前不强行做无关主版本迁移。

`scripts/verify-dependencies.py --report-dir NEW_DIRECTORY` 同时保留production/full audit JSON，
生产存在任何high/critical、registry不可用或audit响应无效均失败；没有忽略清单或例外。
CI的dependencies job加入starter-gate。完整树moderate/dev计数持续呈现，不通过omit把它们冒充清零。

当前门禁使用固定pnpm与唯一当前lock，完整install/lint/build及生产/完整audit均实际运行。
历史npm/P3/P4快照只作历史，不决定当前兼容架构；当前两下游重新生成并显式验证新permission与业务/schema迭代。
最终依赖/包体测量与审计按具体SHA、工具链、构建flags和锁记录；首次缺vite失败不是成功基线。


发布时 `scripts/go-release-licenses.py` 从实际 starterd/starterctl 的 readonly Go 依赖闭包生成
`go-dependencies.json` 和 `THIRD-PARTY-GO-LICENSES.txt`，保留每个模块根 LICENSE/COPYING/NOTICE/版权原文及哈希，缺许可或出现 replace 时失败。它们进入发布 manifest；不是法律兼容性结论，也不替代完整依赖安全门禁。此次新增的 ZITADEL NOTICE 包含在内。工具仅用 Python 标准库，不新增依赖。
