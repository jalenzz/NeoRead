# NeoRead macOS 目标架构：mygo 单进程 + 同源

日期：2026-12-20。分支：`claude/mygo-macos-native-22456f`，基线提交 `92ac6f57`。mygo 钉在 `v1.0.0-beta.14`。方案已在同一分支实现，与原方案不同的地方在正文中改为实际做法，原因见第 9 节。

范围只限 macOS。Windows、Electron（`apps/desktop`）的兼容和双壳维护不在本文考虑之内。

本文写的是一次做到位的最终形态：每一项都是要实现的目标，不设过渡方案或可选项。

依据：

- mygo 官方文档：`go list -m -f '{{.Dir}}' github.com/egoist/mygo` 下的 `docs/`，主要是 `README.md`、`frontend.md`、`bindings.md`、`distribution.md`、`updates.md`、`native.md`、`ui/web-view.md`、`configuration.md`。
- `go tool mygo skills get maintenance`。
- 本目录已有调研：`mygo-macos-native.md`、`wkwebview-probe.md`、`mygo-native-ui-and-hosted-pages.md`、`mygo-hosted-pages.md`、`macos-mygo-shell.md`、`mygo-pdf-reader-survey.md`、`pdfium-native-reader.md`。
- 当前代码：`apps/macos`、`apps/server/cmd/neoread-server/main.go`、`apps/server/internal/neoread/server.go`、`apps/web/src/cite`。

## 1. 「彻底原生」的定义

按 mygo 官方的分工（`docs/README.md`：网页适合富文档和已有 web 代码；原生 UI 适合工具、设置、检查器和需要瞬间打开的窗口）：

1. 不带 Chromium、不带 Electron。页面只跑在系统 WKWebView 里。
2. 应用主体是一个 Go 进程：书库服务、窗口、菜单、对话框、Dock、文件关联、deep link、更新都在这个进程里，由 mygo 调系统 API 完成。
3. 阅读器、书库、对话面板、设置、引用浮窗用 `apps/web`（React + PDF.js + epub-web）。不用 mygo `ui` 重写阅读器：官方无 PDF/EPUB 阅读组件，批注、翻译、Agent 跳转都绑在 PDF.js 文本层和 DOM 上（`mygo-native-ui-and-hosted-pages.md`、`pdfium-native-reader.md`）。
4. 启动窗用 mygo 原生 UI：它要在书库打开前瞬间出现，不需要网页。
5. 处理器（`apps/processor`）和 Pi worker（`apps/agent`）需要 Node，作为签名的 helper 可执行程序随包携带（`distribution.md`「Helper executables」）。

## 2. 现状与要改的地方

基线 `92ac6f57`：

```
NeoRead Beta.app (mygo)
├── 窗口：mygo://localhost  ← mygo 托管 apps/web/dist
│     ├── 业务请求：跨源 fetch http://127.0.0.1:<port>/api、/pub（Bearer + CORS）
│     └── 桌面能力：preload.js → window.mygo.call("Desktop.X")（49 处字符串调用）
├── 启动窗：startup.go 里的 HTML 字符串（LoadHTML）
└── 子进程：neoread-server --port 0 --web … --shutdown-on-stdin --desktop-runtime
      ├── 127.0.0.1:<port>          页面资源、CLI（server.json）、Vite 代理
      ├── 127.0.0.1:<ConnectorPort> Word/WPS 引用插件、Zotero Connector
      └── 子进程：node agent / node processor（开发时用 PATH 上的 Node）
```

下表每一行都要改：

| 项目 | 现在 | 目标 | 依据 |
|---|---|---|---|
| 书库服务 | 独立子进程，就绪握手、stdin 关停 | 同一 Go 进程内运行 | `frontend.md`「Custom protocols」；`distribution.md` 只把「另一种语言写的服务」列为 helper |
| 业务 API | 页面跨源访问 loopback；server 为此放行 `mygo://localhost` Origin 并发 CORS；页面经 Preload 拿 `apiBase` | `mygo://` 自定义协议承载页面、`/api`、`/pub`，同源 | `frontend.md`「Custom protocols」「Trust」 |
| token | 页面持有 Bearer token | 页面不持有 token；协议入口按调用页面鉴权 | `frontend.md`「Trust」、`mygo.CallerPage` |
| 桌面桥 | `preload.js` 手写字符串调用，二进制手动 base64 | `mygo generate` 生成的类型化客户端；事件用生成的 `events.*` | `bindings.md`；maintenance skill「preserve … typed Go/TypeScript bindings」 |
| 启动窗 | HTML 字符串 | 原生 UI | `README.md` |
| 标题栏 | `-webkit-app-region`，侧边栏按写死的红绿灯位置留白 | `--app-region` + `--mygo-titlebar-*` CSS 变量 | `frontend.md`「Hidden title bars」 |
| 代理 | 「跟随系统」只读环境变量 | 「跟随系统」用 `netproxy`，覆盖 PAC | `native.md`「Proxies」 |
| Node | PATH 上的 Node | `resources/darwin-arm64/bin/node`，带 `allow-jit` entitlement | `distribution.md` |
| 一次性书库命令 | 调 server 二进制的 `--migrate-library`、`--check-library` | 进程内函数调用 | — |
| 更新 | 未接入 | `mygo.Updater` 签名更新 | `updates.md` |
| agent 指南 | 仓库没有 mygo skill | `mygo install-skills` 安装 `mygo-skills` | `cli.md`「mygo skills」 |

## 3. 目标架构

```
NeoRead.app（一个 Go 进程，mygo）
├── mygo.Protocol.Handle("mygo", neoreadHandler)
│     ├── /         apps/web 构建产物（嵌入）
│     ├── /api/*    neoread.Server 的业务路由（进程内，同源）
│     └── /pub/*    PDF/EPUB 原文与资源（Range、流式）
├── mygo.Bind(Desktop) → apps/web 内生成的类型化客户端
├── 窗口
│     ├── 主窗口：网页，TitleBarHidden
│     ├── 引用浮窗：网页 Panel
│     └── 启动窗：原生 UI
├── 进程内 loopback 监听（只给外部程序）
│     ├── 127.0.0.1:<port>          neoread CLI（server.json）、开发期 Vite 代理
│     └── 127.0.0.1:<ConnectorPort> Word/WPS 插件、Zotero Connector
└── helper 子进程（resources/darwin-arm64/bin/node）
      ├── agent/main.mjs（Pi worker）
      └── processor/main.mjs（PDFium、ONNX）
```

### 3.1 server 进程内运行

`neoread-server` 的 `main`（`apps/server/cmd/neoread-server/main.go`）目前依次：锁书库 → `OpenLibrary` → `NewServer` → `PrepareStartupSettings` → 启动 Pi worker、工作台自动化、处理队列 → 开 Connector 监听 → 开主监听 → 写 `server.json` → 打印就绪行。

把这段编排抽成一个函数，例如 `neoread.Run(ctx, Options) (*Runtime, error)`。`neoread-server` 和 macOS 应用都调用它。`Runtime` 提供：

- `PageHandler()`：给 `mygo://` 协议用的 handler（见 3.2）；
- `Close(ctx)`：按固定顺序关停——结束 `runContext`（SSE 等长连接随之结束）→ 停 helper → 关 loopback 监听 → 删除 `server.json` → 关 DB → 解锁书库。

macOS 入口移进 server 模块：`apps/server/cmd/neoread-macos`，`mygo.json` 和 macOS 专属代码一起移过去。这样能直接用 `internal/neoread`，不扩大公开 API。server 的 `go.mod` 从 `go 1.26.5` 升到 1.27（mygo 要求 Go 1.27+）。

现有 `apps/macos/server.go` 里的子进程管理（就绪行解析、stdin 关停、超时 kill）整体删除。`--migrate-library`、`--check-library` 对应的逻辑改为进程内调用；书库迁移后的重启仍用 `mygo.App.Relaunch()`。`lifecycle_test.go` 覆盖的语义（关窗 flush、`⌘Q`、迁移、重启互斥）全部保留，改为测进程内实现。

进程内运行后，Go 代码 panic 会带走整个应用。协议入口、Bind 方法（mygo 已经会 recover）和每个后台 goroutine 都要 recover 并记录诊断事件。Node worker 仍是子进程，隔离不变。

### 3.2 页面与 API 同源

用 `mygo.Protocol.Handle("mygo", handler)` 替换 mygo 默认的前端托管（`frontend.md`：「Handling the `mygo` scheme replaces the frontend with your handler」）。handler 依次处理：

1. `/api/*`、`/pub/*`：交给 `Server` 的业务路由；
2. 其余路径：用 `mygo.FileServer` 提供嵌入的 `apps/web` 构建产物（自带 Range、content type、回落 `index.html`），并加上与现有一致的 `Content-Type` 固定映射（`.mjs`、`.wasm`）；
3. 所有响应都带 server 现有的安全头：CSP、`X-Content-Type-Options`、`Referrer-Policy`。

这样页面、`/api`、`/pub` 都在 `mygo://localhost`：

- `apps/web` 回到相对路径。删除 PR #3 加的跨源部分：`readHostedSession`、`configureAPI` 的 `apiBase` 参数、`window.__NEOREAD_*` 注入、`hosted-session.test.ts`。
- server 删除 `mygo://localhost` Origin 放行和主 API 的 CORS（`writeAPICORS`、OPTIONS 预检分支）。Connector 自己的 CORS 不受影响。
- CSP 的 `connect-src 'self'` 对 `mygo://localhost` 重新成立。
- scheme 不能叫 `neoread`，它是 deep link（`mygo.json` 的 `urlSchemes`）。

鉴权：自定义 scheme 只有本应用的 WKWebView 能请求。协议入口用 `mygo.CallerPage(r.Context())` 取发起请求的页面，只接受应用自己窗口里的页面，然后在进程内为请求加上身份，交给业务路由。页面不再持有 token，`/pub` 路径里的 capability 也不再需要暴露给页面之外。loopback 监听仍保留 Bearer token、Host 和 Origin 检查，给 CLI 用。

业务路由现在挂在 Host/Origin/token 检查之后（`Server.Handler()` 末尾的包装）。拆成两层：

- 业务 mux（不含检查），给协议入口和 loopback 共用；
- loopback 包装：Host、Origin、Bearer、CSP、诊断；
- 协议包装：`CallerPage` 校验、CSP、诊断。

两种入口都经过 `diagnosticHTTP` 和 `processingReady` 门控，诊断事件与恢复期写保护保持一致。请求上下文都派生自 `runContext`。

### 3.3 桌面桥：类型化 Bind

- `Desktop` 继续 `mygo.Bind`（现有 51 个导出方法）。在 `mygo.json` 设置 `bindings`，让 `mygo generate` 把客户端写进 `apps/web/src/desktop/mygo.ts`。`apps/web` 依赖 `mygo-runtime`。
- 删除 `preload.js`。`apps/web/src/desktop/mygo-desktop.ts` 用生成的客户端实现 `window.neoreadDesktop` 接口，现有调用点和测试不变；Preload 只剩启动外观一行。
- Go → 页面的通知（flush、打开文件、书库变化、deep link）已是 `mygo.NewEvent`，页面改用生成的 `events.*` 订阅。
- 二进制数据：导出文件、Markdown PDF、剪贴板图片、对话附件仍由页面生成或读取，经类型化客户端以 `[]byte`（mygo 规定为 base64 字符串）传给 Go。拖入和选择的文件仍用同源 multipart 上传；WebKit 不把 Blob 请求体交给自定义 scheme，页面在同源请求发出前把 Blob、File、FormData 编码成 `ArrayBuffer`（`apps/web/src/desktop/request-bodies.ts`）。原因见第 9 节。
- `mygo.Intercept` 统一给 `Desktop.*` 调用记录诊断事件。
- 窗口控制用 `mygo-runtime` 的 `currentWindow`，不再自己 Bind 同类方法。

### 3.4 窗口

| 窗口 | 形态 | 说明 |
|---|---|---|
| 主窗口（书库、阅读、对话、设置） | 网页 | 富文档与已有 web 代码 |
| 引用浮窗 | 网页，`Panel`、`Frameless`、`AlwaysOnTop` | `apps/web/src/cite` 约 3200 行 React，复用 shadcn 组件和书库状态；用原生 UI 重写会变成第二套界面 |
| 启动窗 | 原生 UI | 书库打开前瞬间出现；显示应用名和启动进度 |
| 迁移、恢复、错误提示 | 系统对话框（`mygo.Dialog`） | 现已如此 |

启动窗遵守 maintenance skill：视图只跑一次；进度用 signal 表示，只在绑定里读；后台 goroutine 通过 `Window.Update` 更新 signal，不直接 `Set`。验证用 `ui.NewTester`（不 sleep）和 `go tool mygo vet .`。

### 3.5 标题栏与外观

- 主窗 `TitleBarHidden`，用 `TitleBarHeight` 让红绿灯在侧边栏头部垂直居中，不再用 `TrafficLightPosition` 写死坐标。
- 页面用 `--mygo-titlebar-height`、`--mygo-titlebar-inset-left`、`--mygo-titlebar-controls-bottom` 留出红绿灯空间；全屏时这些变量为 `0px`，布局随之收回。满足 AGENTS.md：红绿灯在侧边栏头部，阅读和收起布局保留其空间。
- 拖拽区都加上 `--app-region: drag` / `no-drag`。`-webkit-app-region` 保留给仍在仓库里的 Electron 版；两者互不影响。交互控件不放进拖拽区。
- `BackgroundColor: "light-dark(…)"` 与页面底色一致，避免首帧闪白。外观切换用 `mygo.Theme.SetSource`。
- 非活动窗口：`:root[data-mygo-window-inactive]` 下把侧边栏选中项改成灰色，与系统一致。
- 文字缩放：根字号乘以 `--mygo-text-scale`。强调色不跟随 `--mygo-accent`：界面用 NeoRead 自己的品牌色（`--brand`），换成系统强调色会改变整体视觉。

### 3.6 网络与代理

页面只访问 `mygo://localhost`，所有对外请求都由 Go 或 Node 发出，WKWebView 只能跟随系统代理的限制不再影响业务：

- Go：「手动代理 / 直连」继续用 `runtimeenv.Proxy`；「跟随系统」改为调用 `netproxy.System`，支持 PAC 和例外列表。
- Node helper：由 Go 在启动 helper 时传入代理环境变量。「跟随系统」时每 15 秒重新解析一次；有变化就更新环境变量（之后启动的 helper 用新值），并在常驻 Pi worker 空闲时替换它，进行中的对话不中断。

### 3.7 外部程序

同一进程里继续开两个 loopback 监听：

- 主监听：给 `neoread` CLI（`server.json`，`docs/cli.md`）用，保留 Bearer token 与 Host/Origin 检查。不提供阅读页。
- Connector 监听：给 Word/WPS 插件和 Zotero Connector 用，行为不变。

开发期不用 `devUrl`：`mygo dev` 构建的应用从磁盘读取 `apps/web/dist`，经同一个 `mygo://` 协议入口提供，与打包后一致，页面 origin、鉴权和 CSP 都相同。改前端后重新运行 `pnpm --filter @neoread/web build` 并刷新窗口。

### 3.8 打包、签名、更新

资源布局（`distribution.md`「Platform resources」）：

```
resources/
├── darwin-arm64/bin/node
├── darwin-arm64/bin/neoread            CLI
├── darwin-arm64/lib/libpdfium.dylib    （按处理器实际路径）
├── agent/、processor/、models/、cite-plugins/
```

- 前端嵌入可执行文件：`scripts/stage-macos.mjs` 把 `apps/web/dist` 复制到 `apps/server/cmd/neoread-macos/web/`，由 `//go:embed` 嵌入。自定义 `mygo` 协议替换了 mygo 的默认前端，mygo 不提供取回 `frontendDist` 内容的接口，所以不用 `frontendDist`。
- 内置 Node 在暂存时带 `com.apple.security.cs.allow-jit` 签名（`node.entitlements.plist`），`mygo build` 重签时保留原有 entitlements。不用 `macos.helperEntitlements`：`mygo dev` 也校验它指向的文件，而开发构建不带 Node。需要用 Developer ID 签名的包实测，确认是否还需要其他 entitlement。
- `mygo build` 负责签名 helper、Developer ID 签名、公证、DMG；`minimumSystemVersion` 13.0。
- 不再打包 `neoread-server` 二进制。
- 更新：`mygo keygen` 生成密钥，`updates.publicKey` 写入配置，应用用 `mygo.Updater` 检查和安装，界面用 updater 插件或现有设置页调用 `mygo.Updater`。发布位置与 NeoRead Pro 私仓发版流程见第 6 节。
- 安装包体积、启动时间在第一次 `mygo build` 后记录，作为之后变更的对照。

### 3.9 agent 指南与验证工具

- 运行 `go tool mygo install-skills`，把 `mygo-skills` 装进 `.claude/skills/` 和 `.agents/skills/`，与现有 `release` 技能并存。
- 应用在开发构建中导入 `plugins/automation`（发布构建自动去掉），端到端检查用 `mygo-automation`：网页窗口用 `eval`，启动窗用 `snapshot`/`press`。

## 4. 实施顺序

按依赖顺序实现，最终一次合入。每一步都保持可编译、测试通过。

1. **抽出 server 编排**：`neoread.Run` + `Runtime.Close`；业务 mux 与 loopback 包装拆开；`neoread-server` 改为调用它。server 升 Go 1.27。
2. **macOS 入口迁入 server 模块**：`apps/server/cmd/neoread-macos`；以 `neoread.Run` 取代子进程管理；`mygo://` 协议挂业务 mux 和嵌入前端；协议入口按 `CallerPage` 鉴权；生命周期、迁移、重启改为进程内实现。
3. **删除跨源部分**：`apps/web` 的 `apiBase`/token 注入、server 的 `mygo://` Origin 放行和主 API CORS、相关测试。
4. **类型化桥**：配置 `bindings`，生成客户端，删除 `preload.js`；导出、剪贴板图片、导入改为 Go 端直接处理文件。
5. **窗口与外观**：启动窗原生 UI；标题栏变量与 `--app-region`；非活动窗口、强调色、文字缩放。
6. **代理**：`netproxy.System` 接入「跟随系统」；helper 代理环境与重启。
7. **打包与更新**：helper、entitlements、签名、公证、DMG、`mygo.Updater`。
8. **agent 指南**：`mygo install-skills`；automation 端到端脚本更新（`scripts/test-macos-shell.mjs` 目前断言 `apiBase` 为 loopback，需改为同源断言）。

## 5. 实现中必须验证的点

| 项 | 验证方式 | 达标标准 |
|---|---|---|
| PDF.js 经 `mygo://` 读 `/pub/.../original.pdf` 的 Range 请求 | 打开大 PDF，查看协议入口日志 | 出现 206 分段响应，首屏不等整文件 |
| 自定义 scheme 响应头里的 CSP | 页面内尝试违反 CSP 的连接 | 被 WKWebView 拦截；若不执行，在 `index.html` 写同等 CSP meta |
| SSE（批注 revision、Agent 对话、翻译流）经自定义 scheme | Agent 对话、翻译中观察增量显示，中途取消 | 逐块显示，取消后 handler 上下文结束 |
| 自定义 scheme 请求的 `r.Host`、`Origin`、`CallerPage` | 协议入口记录 | 应用窗口的请求都能取到 `CallerPage`；其他来源被拒 |
| PDF.js worker、WASM、`/pdf-assets/` | 打开 PDF、切换公式字体页 | 文本层、公式字体正常 |
| EPUB 章节、block 定位、批注 | 换章、高亮、从 Agent 来源跳回 | 位置用章节路径、block ID、UTF-16 范围 |
| 关停与重启 | 关窗 flush、`⌘Q`、书库迁移后重启、启动中途退出 | 无数据丢失；`server.json` 被删除；无残留 node 进程 |
| CLI 与 Connector | `neoread` 命令、Word 插件插入引用 | 行为与现在一致 |
| 打包后的 Node helper | Developer ID 签名、公证后的包在另一台 Mac 上运行 | 处理器出页图；Agent 能连上模型服务 |

完成后运行 `pnpm typecheck`、`pnpm test`、`pnpm build`、`go test ./...`（`apps/server`）、`go tool mygo vet .`，并给出可手动检查的预览包和检查步骤（AGENTS.md「Validation」）。

## 6. 需要用户决定

只有一项涉及仓库之外的发版流程：

- **更新发布位置**：mygo 更新需要签名清单和安装包放在 GitHub Release 或 HTTPS 目录上。按 AGENTS.md，正式安装包只从 NeoRead Pro 私仓发布、公仓镜像。需要决定 mygo 的更新清单发到哪个仓库或地址，以及更新私钥由谁保管。

## 7. 其他风险

- mygo 仍是 beta，全程钉 `v1.0.0-beta.14`。升级按 maintenance skill 的流程：`migrate-ui` 预览 → `-write` → 处理 `TODO(mygo 1.0)` → `vet`。
- 用户数据：`localStorage` 已在 PR #3 迁到 `mygo://localhost` origin，本方案不再换 origin。书库路径沿用现有 `paths.go`、`legacy_data.go`。
- 诊断：按 `docs/diagnostics.md` 的日志规范，给协议入口、进程内启停、helper 启动和 panic recover 补充结构化事件，复用现有 `server.*`、`desktop.*` 事件名。

## 8. 官方文档未覆盖

- 用自定义 scheme 承载一个既有的完整 HTTP API（含 SSE、Range）的推荐写法。
- PDF.js 这类库在自定义 scheme 上的支持声明。
- 从「壳 + 独立 server 进程」迁到进程内的步骤。
- 已有 pnpm monorepo 中 mygo 项目根放在哪一层。

## 9. 实施记录

实现与原方案不同的地方：

| 项 | 原方案 | 实际 | 原因 |
|---|---|---|---|
| 请求体 | 拖入、选择的文件改为 Go 读路径导入 | 仍用同源 multipart；页面把 Blob 请求体先编码为 `ArrayBuffer` | 实测 WKWebView 对 `mygo://` 的 `fetch`/XHR 丢弃 File、Blob、含文件的 FormData 请求体（返回 400），字符串和 `ArrayBuffer` 完整到达。编码层统一修好附件、封面、导入等全部上传，不必逐个改成路径接口 |
| 二进制桥接 | Go 直接生成导出文件和 PDF | 页面生成，`[]byte` 经 base64 传给 Go | 导出和 Markdown PDF 由页面内的 PDF.js 与 DOM 生成，挪到 Go 等于重写导出 |
| 桥接形态 | 调用点直接用生成的客户端 | 用生成的客户端实现 `window.neoreadDesktop` | 保留约 150 处调用和对应测试；类型检查覆盖到生成的客户端 |
| 开发页 | Vite `devUrl` + 代理 | 磁盘上的 `apps/web/dist` 经同一协议入口 | 开发与发布同源、同鉴权，不需要为 Vite origin 开例外 |
| 前端嵌入 | `frontendDist` | 自有 `//go:embed` 目录 | 见 3.8 |
| Node entitlements | `macos.helperEntitlements` | 暂存时签名 | 见 3.8 |
| CSP | `connect-src 'self'` | `connect-src 'self' blob: data:`，`script-src` 加 `'wasm-unsafe-eval'` | 复制图片、栅格化 SVG 会 fetch blob/data URL；PDF.js 和 shiki 加载 WASM。仍不允许任何网络来源（端到端测试验证外部请求被拦截） |
| 强调色 | 使用 `--mygo-accent` | 不使用 | 见 3.5 |
| `/pub` capability | 不再需要 | 应用页面使用固定 capability `app`，loopback 仍要求 token | 页面里的 `<img>`、PDF.js 直接请求 `/pub/...`，无法附加身份；协议入口已按窗口鉴权，固定值只在协议入口有效 |

已验证（`node scripts/test-macos-shell.mjs`，经 `mygo-automation` 驱动真实窗口）：

- 页面不持有 token；
- 同源 XHR 附件上传、下载、删除；
- `original.pdf` 的 Range 请求返回 206；
- 批注 SSE 在流结束前收到首个事件；
- CSP 拦截对外 `fetch`；
- `/pub/app/...` 封面图片加载；
- EPUB 导入、批注增删并读取 `X-NeoRead-Request-ID`；
- EPUB 章节渲染；
- Markdown PDF 导出。

实测标题栏变量：`--mygo-titlebar-height` 42px，`--mygo-titlebar-inset-left` 69px。

未验证：

- Developer ID 签名、公证后的包在另一台 Mac 上运行，包括 Node 的 JIT；
- 更新发布：`updates` 未配置，「检查更新」提示当前构建未配置更新通道。见第 6 节。
