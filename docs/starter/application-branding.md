# 当前应用品牌

`web/application.json`是有限的构建/应用源码声明，默认“企业应用 / Enterprise App”。
修改后重新构建；没有在线品牌后台、远程HTML或运行时API解释。

`format`固定为`starter-application/v1`；只接收以下字段，未知key和缺语言会拒绝：

| 字段 | 允许内容 |
|---|---|
| name | zh-CN/en-US普通文本，各1–120 Unicode码点 |
| subtitle | 两语言普通文本，各最多240码点，可空 |
| logo | light/dark显式public静态路径，可空；缺省或加载失败显示中性图形 |
| favicon | public静态路径，可空，回退`/application-mark.svg` |
| about | 两语言普通文本，各最多1000码点，可空 |
| links | 最多6个label双语+href，href为同源路径或无凭据HTTPS链接 |

静态路径须是`/brand/name.svg`等同源文件，支持svg/png/jpeg/webp/avif/ico；拒绝路径穿越、
协议相对URL、data和远程Logo。文件须存在并解析在本项目public内。名称/说明按文本转义，
不支持HTML、模板表达式或脚本；链接仅由用户激活。远程资料页不会自动请求。

Vite品牌head插件只变换主`web/index.html`；其他独立HTML入口保留自己的title与内容，
不要求提供主应用占位符。应用路由共用该主入口。

同一声明被初始HTML title/favicon/description、登录副标题、主布局、路由标题、图标名称
和“关于应用”消费。图形邻接可见名称时为装饰，独立Logo仍有应用名称。语言切换由账号菜单内的
LanguagePicker 完成（登录页在工具区），不改变session、tenant或表单输入。
可选 `navigation.openPageTabs`（布尔，默认 false）开启“已打开页面”标签栏；关闭时不渲染标签栏，权限变化仍清理失效标签状态。缺图不会回到旧 Logo 或旧平台文字。

生产SVG使用项目内`vitePlugin/staticSvg`编译确定性本地sprite，保留原七个symbol标识。
不接入旧版权浮条生产注入、授权global值或营销console；未使用的旧资产并非运行入口。
StarterViewport不再测量版权文字或预留底部空带。

```sh
# cwd web；锁文件固定，离线安装需要预先取得公开依赖字节
corepack pnpm install --offline --frozen-lockfile
node scripts/validate-application-branding.mjs
corepack pnpm run test:state
corepack pnpm run lint:starter
corepack pnpm run build
```

生产验收必须使用新的embedded制品：默认/自定义/实际404、双语、主题、窄屏、原生大字
和读屏证据按各自Source/Build记录。Vite开发页或静态配置测试不替代这些任务。
