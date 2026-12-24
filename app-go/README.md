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
- **阅读器状态**：翻页/拖滑块异步加载带 `readerGen` 代次保护，旧请求晚返回不会覆盖新页或写入过期进度；解码位图缓存限制为最多 `maxCachedBitmaps`（32）张 LRU 淘汰。
- **条漫进度**：竖向模式不再在图片加载完时直接把整话标为已读，而是根据滚轮/触控板滚动偏移估算当前页并在页码变化时保存进度（按估算页高近似，非像素级精确滚动偏移恢复）。
- **AniList 追踪**：在“设置”保存 AniList Token 后，漫画详情页点击 **“同步到 AniList”** 会按作品标题搜索绑定 AniList 条目（`mediaID` 缓存在本地 `settings` 表 `anilist_media_<系列ID>`），并把本地已完成章节进度推送到 AniList；已绑定作品在翻页阅读器读完一章或竖向滚到末页时会自动同步进度。
- **Cloudflare 验证与 WebView**：遇到 `CloudflareChallengeException` 会弹出原生 WebView（先设好挑战要求的 User-Agent 再加载 URL），关闭窗口时将浏览器 Cookie 以 `Set-Cookie` 字符串形式回传给宿主 `HostCookieJar`。隐藏/展示型 `wv` 命令支持 `present`（无 URL 时复用或创建窗口并展示）、`unpresent`、`destroy`、`load`、`loadHtml`、`settings`、`stop`、`cookies` 与 `eval`（结果按 Android 约定回传 JSON 编码字符串至 `wvEvent: eval` 的 `value` 与 `cb`）。
- **WebView 桥接边界（`internal/gui/webview_bridge.go`）**：
  - 支持宿主发出的全部 `wv` 命令：`create`（按 `width`/`height` 初始化隐藏窗口）、`present`（无 URL 时复用或创建并展示）、`unpresent`（隐藏窗口不销毁 WebView）、`destroy`、`load`、`loadHtml`（`baseUrl`）、`settings`（`userAgent`、`images` 图片屏蔽内容规则）、`resize`、`stop`、`eval`（带 `cb` 回传 JSON 编码字符串 `value`）、`cookies`。
  - 已实现 `addInterface` -> `wvEvent: call`（`name`/`method`/`args` 参数数组）、`addListener`（`WebMessageListener`）-> `wvEvent: message`（`name`/`data`/`origin`/`main`）。
  - 已实现文档起始脚本 `addScript`（`PageOptions.PreloadScript` 在页面自身脚本之前于 document start 运行，按 Chromium 源规则 `rules` 匹配，并通过脚本唯一 ID 去重；运行中新增的接口/监听器/脚本也会注入当前已加载文档）。
  - 已实现 `shouldInterceptRequest` 拦截：`window.fetch` 发起时向宿主发送 `wvEvent: request`（含 `id`/`url`/`method`/`main`），由宿主执行扩展的 `shouldInterceptRequest` 后通过 `eval` 回调 `window.__yomiIntercepted(id, response)`，用宿主返回的 `status`/`headers`/base64 `body` 构造 `Response` 或放行原请求。
  - 页面事件回传：`pageStarted`、`pageFinished`、`gone`（`crashed` 布尔值）、`console`（级别字符串 `level`）、`presentClosed`（用户关闭展示窗口时触发，宿主据此取消 Dialog）。
  - 大数据通道：JS 桥消息经 base64 分块写入顶层页面 `console.log`（`iframe` 中的消息通过 `window.top.postMessage` 中继），Go 端乱序分块重组后派发给宿主。
  - 次级模拟操作：`touch`（Android action/x/y）在对应 CSS 坐标通过合成 DOM `PointerEvent`/`TouchEvent`/`MouseEvent`/`click` 模拟点击（非操作系统级原生多点触控注入）。
  - **仍未覆盖的边界**：
    1. `load` 命令携带的 `headers`（`loadUrl(url, additionalHttpHeaders)` 的附加 HTTP 请求头）：MyGo `Page.LoadURL` 不支持每次导航附加请求头，目前直接丢弃该 map 仅加载 URL。
    2. `shouldInterceptRequest` 仅拦截 `fetch` 发起的请求：`<img>`、`script`、CSS 等子资源请求仍会由 WebKit 直接请求网络（宿主收到非 `fetch` 请求的事件时也会立即放行）。
    3. `WebView.kt` 未暴露给宿主的 `removeJavascriptInterface`、销毁单个 `WebMessageListener` 等纯 JVM 本地移除不会通知桥接层；已注入页面的 `Proxy` 在当前文档生命周期内保留。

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

两项可选的真实环境集成测试：

```bash
# 1) 真实 JVM 扩展宿主契约测试（Inspect key/pkg、字符串 source.id Load、数字 progress 下载回调、字符串 Cookie 列表）
NANO_E2E_HOST=/absolute/path/to/host/build/install/yomi-host/bin/yomi-host \
NANO_E2E_JAR=/path/to/extension.jar \
go test -run TestLiveHostContracts -v ./internal/host/

# 2) 真实 MyGo WebView 端到端桥接测试（需要在有桌面显示会话的机器上运行；内部自动编译并在主 goroutine 拉起 MyGo 窗口）
NANO_E2E_WEBVIEW=1 go test -run TestWebViewBridgeLive -v -timeout=120s ./internal/gui/
```

## 桌面界面页面与资源说明

- **页面路由**：左侧固定侧边栏（可折叠，窄窗口自动收起）与全局搜索（`Ctrl+K`）串起：书库 Library（`s`/Library 路由）、Updates 新着、History 履历、Downloaded 取得、Saved 保存/收藏、Extensions 扩展（INSTALLED / AVAILABLE 仓库列表与本地 `.jar` 导入、更新检查）、Settings 设定（常规、跟踪、备份、SyncYomi、数据目录等）、Browse 浏览（Popular / Latest / 搜索、来源筛选）、Manga 详情（封面、作者、状态、题材标签、章节列表、下载 CBZ、未读筛选、Mark all read、AniList 绑定同步、Migrate、Browser 打开）以及沉浸式 Manga Reader（RTL 右翻 / LTR 左翻 / Vertical 条漫、底栏章节跳转与缩放、键盘快捷键 `←`/`→` 翻页、`H` 隐藏工具栏、`Esc` 返回）。下载中的章节在列表项显示实时进度条。
- **字体与图标资源**：`internal/gui/assets/fonts/` 内嵌 Big Shoulders Display 与 IBM Plex Sans/Mono（均遵循 SIL Open Font License 1.1，授权全文见 `assets/fonts/LICENSE-OFL.txt`）；`internal/gui/assets/icons/` 内 SVG 图标复用自 NanoYomi 原仓库（遵循本仓库根目录 Apache-2.0 LICENSE）。
