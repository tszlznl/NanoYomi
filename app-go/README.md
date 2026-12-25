# NanoYomi MyGo GUI (`app-go`)

基于 [NanoYomi](https://github.com/tszlznl/NanoYomi) 的独立 Go + [MyGo](https://github.com/egoist/mygo)（`v1.0.0-beta.15`）桌面 GUI 重写实现。直接复用原仓库的 JVM 扩展宿主（`host/`），无需改动 Kotlin/Java 扩展运行时。

## 与原版 NanoYomi 的关系：数据与书库完全独立，不共享书库

**本应用使用独立的数据目录和独立的 SQLite 数据库，不会读取、合并或写入原版 NanoYomi 的书库数据库。**

- 默认数据目录：Linux `~/.config/NanoYomi-MyGo`（由 `os.UserConfigDir()` 解析，后缀为 `NanoYomi-MyGo`，而**非**原版的 `NanoYomi`）。
- 目录内包含独立的 `library.db`（书库、阅读进度、扩展仓库、设置）、扩展目录 `extensions/`、离线下载 `downloads/`、缓存 `cache/`。
- 宿主自身的 Cookie、User-Agent 覆盖文件也保存在本应用的数据目录下的宿主数据目录中，不与原版进程内状态共享。
- 便携模式：仅当可执行文件旁存在 **`portable-mygo.txt`** 标记文件时，数据写入同级的 **`data-mygo/`**；不会使用原版的 `portable.txt` 或 `data/`。
- 环境变量：数据目录用 **`NANOMYGO_DATA`** 指定（为兼容旧配置仍接受 `NANO_DATA`，但切勿指向原版数据目录以免混入同名数据库；默认和便携路径已与原版隔离）。
- 若需把原版书库迁移过来，请在原版 NanoYomi 中导出 `.tachibk` 备份，再在本应用“设置”页导入；或在两边各自配置同一个 SyncYomi 服务同步。任何情况下本应用都不会直接打开原版 `library.db`。

## 目录结构与宿主路径

- `cmd/nanoyomi/main.go`：入口，解析路径并启动扩展宿主进程与 SQLite，拉起 MyGo 窗口。
- `internal/config/paths.go`：宿主启动脚本自动查找顺序：
  1. 环境变量 `NANO_HOST`（最高优先级）；
  2. 可执行文件旁的 `yomi-host/bin/yomi-host`（或 `host/bin/yomi-host`），以及相对可执行文件目录的 `../host/build/install/yomi-host/bin/yomi-host`（Windows 下为 `yomi-host.bat`）；
  3. 相对当前工作目录的 `../host/build/install/yomi-host/bin/yomi-host` 与 `host/build/install/yomi-host/bin/yomi-host`。
  - 注意：`host/settings.gradle.kts` 中 `rootProject.name = "yomi-host"`，Gradle `installDist` 生成的脚本名是 **`yomi-host`**（不是 `host`）。所有候选都会转成绝对路径后返回。
- `internal/host/`：NDJSON 协议客户端，与 `host/src/main/kotlin/yomi/host/Main.kt`、`WebViews.kt` 对齐（`inspect` 的 `key`/`pkg` 字段、字符串 `source.id`、字符串 `genre`、数值型 `progress` 下载进度 token、`[]string` 形式的 Cookie 列表、`wv`/`wvEvent` 通道）。
- `internal/downloads/`：离线章节下载打包为标准 `.cbz`（按 JPEG/PNG/GIF/WebP/BMP/AVIF 魔数识别扩展名，回退 `.jpg`），下载后清理宿主临时图片文件；支持离线解压缓存供阅读器直接读取。
- `internal/backup/`：Mihon `.tachibk`（gzip + protobuf wire）导入导出，解码时自动按魔数兼容已解压的原始 protobuf。
- `internal/sync/`：SyncYomi 客户端，对接 **`PUT /api/sync/content`**（推送 gzip `.tachibk`，带 `Content-Encoding: gzip`）与 **`GET /api/sync/content`**（拉取，支持响应 `Content-Encoding: gzip` 解压）及请求头 `X-API-Token`。
- `internal/track/`：AniList GraphQL 客户端（`Search` 与 `SaveMediaListEntry` 更新进度）。目前**只实现了 AniList**；代码中 MAL / Kitsu / MangaUpdates / MangaBaka 仅有常量定义，尚未接入。

## 快速运行

将 `app-go/` 放在原 NanoYomi 仓库根目录内（与 `host/` 同级）：

```bash
# 1. 构建 JVM 扩展宿主（需要 JDK 17–21 供 Gradle 8.14.1 使用；若系统默认 java 为更高版本，请设 JAVA_HOME）
cd host
JAVA_HOME=/path/to/jdk21 ./gradlew installDist

# 2. 运行 Go 单元测试与界面测试
cd ../app-go
go test ./...

# 3. 编译并启动 GUI（运行 yomi-host 的 JVM 使用 JAVA_HOME 或 PATH 中的 java，需 Java 17+）
go build -o nanoyomi-mygo ./cmd/nanoyomi
JAVA_HOME=/path/to/jdk21 ./nanoyomi-mygo
```

若宿主启动脚本不在默认查找位置，可显式指定：

```bash
NANO_HOST=/absolute/path/to/host/build/install/yomi-host/bin/yomi-host \
NANOMYGO_DATA=/tmp/nanomygo-data \
./nanoyomi-mygo
```

## 功能说明与已知边界

- **离线阅读**：漫画详情页“下载 CBZ”保存到 `downloads/<系列>/<章节>.cbz`。进入阅读器时若该 CBZ 已存在，会优先离线解压并直接渲染（即使扩展宿主未连接也能阅读）。
- **阅读器状态**：翻页/拖滑块异步加载带 `readerGen` 代次保护与可取消上下文（`readerCancel`），旧请求晚返回或已退出阅读器时不会覆盖新页或写入过期进度；解码位图缓存限制为最多 `maxCachedBitmaps`（64）张 LRU 淘汰（淘汰内存位图时保留磁盘文件路径映射，命中磁盘缓存直接本地解码）；Webtoon 模式使用 6 并发 worker 并行加载并按固定槽位原地更新，避免整列重挂载闪烁。
- **条漫进度**：竖向模式不再在图片加载完时直接把整话标为已读，而是根据滚轮/触控板滚动偏移估算当前页并在页码变化时保存进度（按估算页高近似，非像素级精确滚动偏移恢复）。
- **AniList 追踪**：在“设置”保存 AniList Token 后，漫画详情页点击 **“同步到 AniList”** 会按作品标题搜索绑定 AniList 条目（`mediaID` 缓存在本地 `settings` 表 `anilist_media_<系列ID>`），并把本地已完成章节进度推送到 AniList；已绑定作品在翻页阅读器读完一章或竖向滚到末页时会自动同步进度。
- **Cloudflare 验证与 WebView**：遇到 `CloudflareChallengeException` 会弹出原生 WebView（先设好挑战要求的 User-Agent 再加载 URL），关闭窗口时将浏览器 Cookie 以 `Set-Cookie` 字符串形式回传给宿主 `HostCookieJar`。隐藏/展示型 `wv` 命令支持 `present`（无 URL 时复用或创建窗口并展示）、`unpresent`、`destroy`、`load`、`loadHtml`、`settings`、`stop`、`cookies` 与 `eval`（结果按 Android 约定回传 JSON 编码字符串至 `wvEvent: eval` 的 `value` 与 `cb`）。
- **WebView 桥接边界（`internal/gui/webview_bridge.go`）**：
  - 支持宿主发出的全部 `wv` 命令：`create`（按 `width`/`height` 初始化隐藏窗口）、`present`（无 URL 时复用或创建并展示）、`unpresent`（隐藏窗口不销毁 WebView）、`destroy`（同时清理 Go 侧窗口与配置缓存）、`load`、`loadHtml`（`baseUrl`）、`settings`（`userAgent`、`images` 图片屏蔽内容规则）、`resize`、`stop`、`eval`（带 `cb` 回传 JSON 编码字符串 `value`）、`cookies`，以及移除命令 `removeInterface`、`removeListener`、`removeScript`（配套 `WebView.kt` 与 `WebViews.kt` 已补充对应宿主通知）。
  - `load` 附加请求头（`loadUrl(url, additionalHttpHeaders)`）：Linux 下通过 purego 调用系统 `libwebkitgtk-6.0` 与 `libsoup-3.0`（`webkit_uri_request_new` -> `soup_message_headers_replace` -> `webkit_web_view_load_request`）将 `headers` 写入导航请求；调用失败时回退 `Page.LoadURL`。
  - 接口、消息监听器与文档起始脚本：接口桥（`addInterface` -> `wvEvent: call`）与 `WebMessageListener`（`addListener` -> `wvEvent: message`，携带 `name`/`data`/`origin`/`main`）在 document start 预注入，也支持运行中动态注入；`removeInterface`/`removeListener` 仅在当前页面全局对象仍是本桥接层创建的实例时删除，不覆盖页面自己改写的同名全局属性，并在后续导航中保持移除状态；`addScript` 使用宿主分配的 `scriptId` 去重，`removeScript` 从配置与后续导航预注入列表中移除（已开始执行的脚本文本效果不回滚，与 Android `remove()` 语义一致）。
  - `shouldInterceptRequest` 子资源拦截：向宿主发送 `wvEvent: request`（含 `id`/`url`/`method`/`main` 与请求头 `headers`），宿主执行扩展的 `shouldInterceptRequest` 后回传 `status`/`headers`/base64 `body`（或 `null` 放行）。当前覆盖：
    - `window.fetch`：直接以返回数据构造 `Response`（支持 `status`、自定义响应头与二进制 body）；无拦截结果时回退原生 `fetch`。
    - `XMLHttpRequest`：拦截命中时通过 `blob:` URL 重发原生 XHR 以保留 `onload`/`status`/`responseText`/`getResponseHeader` 行为；未命中时走原始 URL。
    - JS 驱动的元素子资源：`<script src>`、`<img src>`、`<link href>` 的属性赋值与 `setAttribute('src'/'href', ...)` 均先经桥接询问，命中时改用带正确 MIME 的 `blob:` URL 加载并触发原生 `onload`（属性读取仍返回原始 URL），未命中时自动放行原 URL；宿主超时（20 秒）未回复时按放行处理。
    - 跨源 `iframe` 内的拦截回调除递归直接调用外，还通过 `window.postMessage({__yomiInterceptAnswer: ...}, '*')` 跨域投递，接收端校验 `ev.data.__yomiInterceptAnswer` 后调用 `__yomiIntercepted`。
  - 页面事件回传：`pageStarted`、`pageFinished`、`gone`（`crashed` 布尔值）、`console`（级别字符串 `level`）、`presentClosed`（用户关闭展示窗口时触发，宿主据此取消 Dialog）。
  - 大数据通道：JS 桥消息经 base64 分块写入顶层页面 `console.log`（`iframe` 中的消息通过 `window.top.postMessage` 中继），Go 端乱序分块重组后派发给宿主。
  - 次级模拟操作：`touch`（Android action/x/y）在对应 CSS 坐标通过合成 DOM `PointerEvent`/`TouchEvent`/`MouseEvent`/`click` 模拟点击（非操作系统级原生多点触控注入）。
  - **仍保留的边界**：
    1. `shouldInterceptRequest` 覆盖 JS API（`fetch`/`XHR`）与 JS 动态设置的 `script/img/link` 属性；不拦截 HTML 解析器首次静态解析出的 `<script>`/`<img>` 标签、CSS `url(...)` 或 WebKit 内部发起的请求（本桥接层无法挂载原生 WebKit 网络层，Linux WebKitGTK 的 `webkit_web_view_load_request` 同样不经过 JS 钩子）。
    2. 拦截命中后 `XMLHttpRequest` 的状态码由 `blob:` URL 重新加载决定（通常为 `200`），且原响应的自定义非 `Content-Type` 头经 `blob:` 导航后读取受限（`fetch` 路径不受此限，完整保留状态码与响应头）；脚本、图片、样式子资源的缓存与 Service Worker 行为由 WebKit 对 `blob:` URL 的策略决定。
    3. 若扩展绕过 `WebView.kt` 直接通过 JNI 调用原生 WebKit 移除接口，桥接层无法感知；通过 `WebView.removeJavascriptInterface` / `removeWebMessageListener` 发起的移除已完整支持。

## 其它细节修复

- **扩展卸载与仓库管理**：设置页可删除已保存的扩展仓库、卸载已安装扩展（仅从 `package` 列表移除对应来源，按 `pkg` 隔离；重装/重载扩展时去重合并来源列表避免重复条目）。卸载时只删除位于应用扩展目录 `extensions/` 内的托管 JAR 及其 `.key` 签名文件，绝不删除用户从外部路径直接加载的 JAR。
- **隐藏汉化组**：备份导出/导入支持 Mihon `.tachibk` 字段 `108`（`excludedScanlators`），导入时恢复隐藏汉化组设置；章节抽屉、相邻章节切换（上一话/下一话）均跳过已隐藏汉化组的章节。
- **历史记录跳转**：历史页点击条目会查询该作品详情与阅读进度、隐藏汉化组并直接打开对应章节，找不到缓存章节时使用章节 URL 直接加载。
- **后台备份**：`.tachibk` 导入、导出与 SQLite `VACUUM INTO` 备份移到后台 goroutine 执行并加单飞锁（`atomic` 防并发重复任务），通过 `mygo.Context.Post` 回主线程更新状态，不卡 UI。

## 测试

单元测试与竞态检测（默认跳过需要真实宿主/真实窗口环境的集成测试）：

```bash
go vet ./...
go test -race -timeout=120s ./...
```

真实环境集成测试（默认跳过，需有桌面显示会话与对应构建产物）：

```bash
# 1) 真实 JVM 扩展宿主契约测试（Inspect key/pkg、字符串 source.id Load、数字 progress 下载回调、字符串 Cookie 列表）
NANO_E2E_HOST=/absolute/path/to/host/build/install/yomi-host/bin/yomi-host \
NANO_E2E_JAR=/path/to/extension.jar \
go test -run TestLiveHostContracts -v ./internal/host/

# 2) 真实 MyGo WebView 桥接基础测试（在 main 线程拉起 MyGo 窗口，测试窗口与 eval 基础链路）
NANO_E2E_WEBVIEW=1 go test -run '^TestWebViewBridgeLive$' -v -timeout=120s ./internal/gui/

# 3) 全链路 WebView 集成测试：自动编译并拉起独立 JVM 子进程（运行真实 host 的 WebView.kt/WebViews.kt），
#    验证 loadUrl 附加请求头、fetch/XHR/script/img/css/跨源 iframe 的 shouldInterceptRequest 拦截与放行、
#    JS 接口与 WebMessageListener 双向调用、接口/监听器/文档起始脚本的实时移除与跨导航持久化、
#    SupportLibReflectionUtil 胶水层（ScriptHandler.remove / removeWebMessageListener）与 destroy 清理。
#    注意 Gradle 8.14.1 构建 host 需要 JDK 17-21（如 JAVA_HOME=/usr/lib/noir/lib/runtime）。
JAVA_HOME=/path/to/jdk17-21 \
NANO_E2E_WEBVIEW=1 \
go test -run TestWebViewFullBridgeLive -v -timeout=180s ./internal/gui/
```

## 桌面界面页面与资源说明

- **页面路由**：左侧可折叠侧边栏（窄窗口自动收起/收起标签，`Ctrl+\` 切换）与全局搜索（`Ctrl+K` 跳转 Browse 并聚焦搜索框）串起：Library（书库网格 + Continue reading 横向卡片）、Updates 更新、Browse 浏览（Popular / Latest / 搜索、来源切换）、History 历史、Downloaded 已下载、Offline files 本地 CBZ 文件管理（磁盘占用统计与清理）、Extensions 扩展（Extensions / Repos 标签、仓库添加与 `.jar` 导入）、Settings 设置（Reading / Appearance / Library / Downloads & storage / Accounts & sync / Advanced 六个分组），以及 Manga 详情（双栏头部、题材标签、Read now、筛选排序、按汉化组分组标签、章节列表、下载 CBZ、AniList 同步、Migrate 跨源迁移页、Browser 打开）和沉浸式 Manga Reader（RTL / LTR / Webtoon 模式切换、三区点击翻页、`ui.Overlay` 浮动底栏与左右抽屉、底角页码与快捷键提示、徽章开关；快捷键 `←`/`→`/`Space` 翻页、`H` 隐藏/显示工具栏、`C` 章节目录、`S` 阅读设置、`V` 切换竖向/右翻、`F` 全屏、`+`/`-`/`0` 缩放、`[`/`]` 切换章节、`Esc` 关闭抽屉或退出阅读器）。下载中的章节在列表项显示实时进度条。
- **字体与图标资源**：`internal/gui/assets/fonts/` 内嵌 Big Shoulders Display 与 IBM Plex Sans/Mono（均遵循 SIL Open Font License 1.1，授权全文见 `assets/fonts/LICENSE-OFL.txt`）；`internal/gui/assets/icons/` 内 SVG 图标复用自 NanoYomi 原仓库（遵循本仓库根目录 Apache-2.0 LICENSE）。
