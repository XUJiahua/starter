# Explicit verification targets

`corepack pnpm test:e2e` defaults to the **app** project only. It is not the full gate.
Choose one explicit fixture project using `STARTER_E2E_SUITE=roles corepack pnpm test:e2e`
and `--project=roles` when calling Playwright directly. Unknown names, multiple
selections in one fixture, retired priority flags and missing IdP dependencies
fail. Retries default to zero. Each mutable suite needs its own Dataset.

The common runner accepts full immutable source commit IDs:

```bash
node scripts/test-e2e.mjs --suite app,roles,members --source FULL_40_HEX_SHA
node scripts/test-e2e.mjs --suite oidc --source FULL_40_HEX_SHA
node scripts/test-e2e.mjs --suite embedded --artifact /absolute/release/manifest.json
node scripts/test-e2e.mjs --suite oidc-embedded --artifact /absolute/release/manifest.json
node --test scripts/preview.test.mjs
```

It creates a new linked checkout and per-live-case environment with private credentials; the pure mocked integration group shares only its non-mutating backend fixture, pins its source hash,
records case inventory, rejects zero tests, runs a real browser and cleans its
owned environment in finally. Failure/retry uses a new run/attempt directory;
previous failures and raw result hashes remain available. Private fixtures and
storage states must not be published as ordinary CI evidence.

`frontend-integration` contains the existing mocked and fault injection UI cases;
its result is separate from live app/roles/members/attachments/customers/
provisioning/workorders/admin-boundary and OIDC checks. Dev-fixture results are
not embedded production acceptance. Human keyboard/assistive-technology review
is a separate result and cannot be inferred from an API test or screenshot.

The strict embedded suite runs the original five OIDC cases using a real embedded artifact, private PG verify-full,
real HTTPS Keycloak with S256 Code+PKCE, and dedicated app/browser container CA
trust. It separately verifies untrusted CA, wrong hostname and a TLS route to another real embedded instance all fail. Host trust, Go TLS validation and production Secure Cookie behavior stay
unchanged. Public DNS not configured is reported honestly and does not prevent
local PR verification. An HTTP development OIDC pass does not satisfy strict TLS.

The exact original case/title/source-line migration inventory is in
[the ledger](../../plans/PREVIEW-LEDGER.md), with the exact69 original case IDs,
explicit new projects and coverage correction in [the case map](../../plans/PREVIEW-CASE-MAP.json).
`node scripts/preview-case-map.mjs` regenerates discovery-only inventories without
starting any service; discovery does not count as execution. Existing unit, Go race, PG barriers,
independent generated28+14+query12, behavioral mutants, delivery/restore, downstream,
evolution and dependency gates remain required. The manager tests join
`starter-gate`; they do not replace any of those gates.

Original discovery projects come only from that frozen69 map; new suites do not
change its bytes, identities or denominator. The additional `presentation` suite
is explicitly mocked and runs separately via `node scripts/test-e2e.mjs --suite
presentation --source FULL_COMMIT` (also wired in verify.sh and CI). Embedded
module-quality9 and the default downstream12 remain separately executed suites;
the latter includes a real declared `constructor` enum value with an omitted
tone to verify the neutral fallback reads only own mapping keys.
Installation structure tests use five hash-locked supported-source fixtures,
so an installed downstream's handwritten wiring cannot redefine their baseline;
the real plan/doctor still refuses unknown or evolved public structures.

The `oidc` dev-fixture suite and `oidc-embedded` production TLS suite have separate
results. The latter uses the production `__Host-starter_session` cookie, real
per-request introspection and an offline owned-PG account-state operator. The app
has only its minimum DB role and confidential-client/session settings. Realm
administration credentials go only to the test worker. Browser downloads use a
private, explicitly shared artifact directory when attaching via CDP; normal CA
and hostname checks remain enabled ([Playwright CDP API](https://playwright.dev/docs/api/class-browsertype#browser-type-connect-over-cdp)).

Every attempt keeps raw JSON, trace and service logs privately even after failure
and resource cleanup. Structured results distinguish product failure, environment
failure and cleanup failure. Ordinary CI artifacts contain aggregate results and
checked service logs; they exclude secrets, dumps and raw traces. A repaired rerun
creates a new attempt and never overwrites the failed one. `--case` is an explicit
local diagnostic narrowing with an uncovered-case list; CI runs full denominators.

A module can contribute `web/tests/modules/NAME/suite.json`, `fixture.json` and
ordinary spec files. The suite declaration is `{ "format":"starter-module-suite/v1",
"module":"NAME", "files":["NAME.spec.js"] }`; files must be committed ordinary
files in that directory. Run `--suite module:NAME --artifact ...`. The finite
`starter-module-fixture/v1` recipe `crud-role-matrix/v1` creates explicit own,
read-only, write-only and administrative personas in alpha/beta. An optional
`delegation` map names only this module's declared keys and reviewed own/tenant
ceilings; it grants no business role implicitly. The real offline CLI validates
its Catalog and all plans. No arbitrary SQL, shell hooks, auth or Layout override
is accepted. The fresh stocktasks fixture demonstrates discovery and a command
that remains denied until an explicit runtime role preview/apply.

The historical OIDC case title “external realm-admin with matching email is not
automatically bound” is retained for migration identity. Current sys_users has
no email column. Both dev and strict profiles now require a real password login
to the same local username `oidc-unbound`, then reject the unbound external SSO
identity. This covers a username collision, **not a same-email collision**. The
independent Go `TestEmailAndRoleClaimsCannotReplaceExplicitBinding` validates
that signed email/role claims cannot replace an explicit binding. Results are
reported separately.

## 默认生成产品质量回归

该回归独立于固定28+14权限分母，沿同一Environment、不可变source/Build与每case Dataset。

```bash
node scripts/test-e2e.mjs --suite module-quality --source "$(git rev-parse HEAD)"
# 新下游：两次原样生成、独立verify、只读安装plan、精确source preflight、显式patch应用、doctor、真实Build与embedded suite。
python3 scripts/verify-default-experience.py --out /absolute/new-default-product-downstream
python3 scripts/verify-default-experience.py --module inventory --out /absolute/new-noenum-product-downstream
python3 scripts/module-install.test.py
```

`module-quality`验证当前原样工单生成页的中文caption/CRUD/320、390、桌面/键盘展开和复制原ID。
`scripts/verify-generated.sh` 另生成 `contracts/examples/fieldmatrix.json`（10 字段、3 组）作为共享 CRUD 组件的多字段压力形状，经 SFC 编译/lint 与 28+14 验收；浏览器侧的长值、负数、未知枚举与 >8 字段编辑布局目前只在开发期手工核对，尚无 CI 浏览器 lane。
macOS 本地运行生成器相关脚本时，`TMPDIR`/`mktemp` 须给出不经符号链接的真实目录（`/var` 与 `/tmp` 均为符号链接），否则生成器按设计拒绝输出。
新下游qualitytasks只贡献显式module suite，原生成列表/详情/表单/descriptor及全部九文件按receipt逐字校验，不手补详情；长标签、特殊文本、隐藏归属/深链/刷新/Back/无效ID/独立权限与dirty取消单独验证。unknown enum回包属fault-injected-live测试，不计为正常live响应。
这些自动case不等同于原生text-only 200%或Orca通过：后两项须记录真实浏览器字体/几何和读屏输出，禁止deviceScaleFactor/rootCSS代替。

原生放大与真实读屏是两个独立检查，需Linux上已安装Xvfb、Firefox/geckodriver、Google Chrome、Orca和speech-dispatcher；不更换应用工具链，不修改宿主信任/桌面设置。先完成上面的新下游Build，取该run的精确artifact路径：

```bash
node scripts/verify-native-default.mjs --artifact /absolute/qualitytasks-release/manifest.json --repo /absolute/qualitytasks-application --out /absolute/new-native-evidence
node scripts/verify-native-default.mjs --orca --artifact /absolute/qualitytasks-release/manifest.json --repo /absolute/qualitytasks-application --out /absolute/new-orca-evidence
```

两命令使用既有Environment创建一次性test Dataset和精确source-mode checkout，finally清理；浏览器/读屏器用专属X display、D-Bus和runtime目录。Firefox通过自己隔离浏览器的native fullZoom=1/textZoom=2校准14→28，使用[标准BiDi viewport](https://developer.mozilla.org/en-US/docs/Web/WebDriver/Reference/BiDi/Modules/browsingContext/setViewport)精确设置1280/390/320布局宽度，不设置devicePixelRatio/页面CSS字体。只请求窄窗口时Firefox会钳到500px，不能当作320/390通过。native输出单列正常CRUD与unknown回包fault-injected-live。`--orca`以真实Orca的SPEECH OUTPUT检查原生HTML对照、生成表单标签和复制status，不能拿ARIA树当通过；读屏失败保留原日志并返回非零。


008增加 product-experience（normal-live/fault-injected-live）与独立query12，原69及28+14保留。当前rich12与noenum3在各自全新派生应用执行，互不借用手写fixture。浏览器family串行调度，避免一个family创建Docker网络打断另一个Chrome静态资源；无自动写重试或测试重试。

原生任务默认使用本任务辅助端口31970、独立X191/X192，先检查占用并记录owner。Orca wrapper创建0700 runtime中的专属Pulse Unix socket和null sink，finally只停自己的进程；没有系统pulseaudio时可显式提供 `STARTER_NATIVE_PULSE_BINARY`/`STARTER_NATIVE_PULSE_MODULES`/对应私有LD_LIBRARY_PATH。既有桌面声音服务、信任库与用户预览不改。完整读屏SPEECH OUTPUT与非静音音频两项都必须实际验证。

显式性能job：`STARTER_PERFORMANCE_REPORT=/private/new-report.json go test -count=1 -run '^TestProductQueryPerformance$' ./internal/starter/runtime`（cwd server；PG另从私有文件设置STARTER_TEST_POSTGRES_DSN）。未给report时只明确skip该性能job，不计性能通过或安全分母；固定28+14+query12没有skip。输出含60/10000、own/tenant、首次/20次median/p95、EXPLAIN与工具信息；first表示候选查询首次调用，之前已执行基线，不称冷缓存。生产浏览器/双语言和资源开销另列。
