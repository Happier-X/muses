# Muses 双端 MyGo 客户端

首批迁移曲库列表、曲名 / 歌手 / 专辑搜索、选曲播放、上一首、暂停或继续、下一首和播放进度。两端都由 `main.go` 中的 MyGo 原生控件绘制，共用 `model.go`。锁定 [MyGo v1.0.0-beta.8](https://github.com/egoist/mygo/tree/v1.0.0-beta.8)，需要 Go 1.27.3 或更高版本。以下命令从仓库根目录的 PowerShell 开始。

客户端在启动和点击“刷新”时读取已入库歌曲。搜索在本地筛选列表，点播放按全库顺序建队。大曲库的传输和搜索成本随歌曲数增加。播放状态每秒读取，普通请求超时 15 秒，曲库加载为引擎冷启动预留 35 秒。

## Windows

正式安装包自带曲库服务、精简 JRE 和 Rust 播放进程。打开 Muses 时连接已有服务，或从安装目录启动服务。应用退出时，Windows 回收本次启动的服务及其音频子进程。从旧 MSI 版升级时，先退出旧版，再运行安装包并按提示迁移。

在曲库点击“添加音乐文件夹”并选择目录，引擎会扫描该目录及其子目录，读取新歌曲的标题、艺术家、专辑、封面和内嵌歌词。文件留在原位置。向目录添加文件后，点击“扫描本地音乐”更新曲库。扫描会保留已入库曲目的标签和稳定 ID，失败或异常锐减时沿用原有曲库。

### 打包和发布预检

安装 Go 1.27.3、JDK 21、Rust 和 Inno Setup 6，在仓库根目录执行以下命令。

```powershell
pwsh -File scripts/package-windows.ps1 -Version 0.9.9
```

安装包在 `mygo-client/build/release/0.9.9/Muses-v0.9.9-setup.exe`。也可以在 GitHub Actions 手动运行 `Release`，选择 `main` 并输入 `0.9.9`，下载 Windows 安装包和两个签名 APK。装机验收通过后，对同一提交推送 `v0.9.9` 标签以正式发布。

### 从源码开发

已有服务运行时直接启动 Go 客户端。否则先配置 JDK 21 和 Rust 工具链，在单独终端启动无界面服务。

```powershell
cargo build --release --locked --manifest-path windows-nsh/audio-engine/Cargo.toml
./gradlew.bat :engine-host:run
```

等服务写出握手文件，再开一个终端。

```powershell
cd mygo-client
go mod download
go run .
```

`rpc_windows.go` 每次请求都读取 `%LOCALAPPDATA%\Muses\engine.json`，仅访问回环地址，携带握手中的 Bearer 令牌。兼容开发模式 47821 空令牌。曲库使用 GET /library/songs，状态使用 GET /player/state，播放使用 POST /player/play 和 songId，其他控制发送空对象。服务重启后点刷新。若能看到曲库但不能播放，请检查 Rust 可执行文件和服务日志。

自行启动的开发服务可在对应终端按 Ctrl+C 结束。

## Android

目前只提供 ARM64 调试入口。需仓库要求的 Android SDK 37、JDK 和 NDK。配置好 ANDROID_HOME 和 JAVA_HOME 后执行以下命令。脚本默认使用本机 NDK 29.0.13846066，可用 `-Ndk` 指定其他安装路径。独立运行 PowerShell 可隔离交叉编译环境变量。

本地目录授权与扫描暂由原 KMP 入口负责。完成扫描后，在 MyGo 调试入口点击“刷新”即可读取同一曲库。

```powershell
go -C mygo-client mod download
pwsh -NoProfile -File ./mygo-client/android.ps1
./gradlew.bat -PmusesMyGo=true :app:assembleMusesDebug
```

脚本从锁定模块复制官方 Kotlin 宿主到 `app/build/mygo`，由本项目注册插件，交叉编译 `libmygoapp.so`。修改 Go 源码、升级依赖或清理构建目录后需重新运行脚本。只在指定开关的 debug 源集加入宿主、桥接和第二个启动图标。安装 `app/build/outputs/apk/muses/debug/` 下的调试包，打开 **Muses MyGo**。它和原入口共用包名、权限和数据库，安装前核对签名，避免为解决签名冲突卸载含有曲库的应用。

`rpc_android.go` 通过 MyGo 原生插件调用 `android/src/Muses.kt`。插件从应用的 Koin 获取 SongDao 和 PlaybackPort，在后台读取数据库，在主线程调用 PlayerConnection，继续使用现有 Media3 PlaybackService。无需 Windows 服务。首次连接尚未完成时可稍后重试播放。

回退可直接打开原图标。去掉开关重新构建并覆盖安装同签名的调试包即可移除第二入口。默认构建无需 Go 或本脚本。

## 播放详情、封面与歌词

两端 MyGo 以原 KMP 页面为参照。曲库和分类详情底部共用胶囊形迷你播放条，显示封面、曲名、歌手和播放状态。点击“播放详情”打开沉浸页，上方显示曲目信息，中间可切换封面和歌词，下方是进度和播放控制。返回时保留原页面及搜索词。切歌、切换面板或离开详情时会取消对应的旧请求。

曲库沿用原 Miuix 明暗配色和歌曲行尺寸，专辑与艺术家使用封面卡片网格。播放页可用手指或鼠标横向拖动，在封面与歌词之间切换，松手后吸附到面板。向下拖过阈值返回曲库。封面在迷你播放条和播放页之间按曲目匹配，与模糊背景共用同一次加载。面板吸附和封面过渡使用 220 毫秒缓动。

- Windows 通过握手端口请求 `GET /cover?songId=…` 和 `GET /lyrics?songId=…`，令牌仅放入认证头。封面按二进制读取，上限 16 MiB。旧版服务直接使用未解码的查询参数，含特殊字符的 ID 可能查不到数据。
- Android 通过 SongDao 按 ID 读取已存歌词和封面地址，复用原有封面解码器，当前歌曲可回退到播放器提供的图片地址。封面与歌词独立加载，缺失时显示“无封面”或“暂无歌词”，加载失败可单独重试。
- 纯文本可手动滚动，普通 LRC 按行高亮。两端复用原解析器读取 TTML、QRC、YRC、KRC 的音节时间，按实际播放进度逐字渐亮。播放过程中按显示帧刷新，每次收到播放状态后重新校准，暂停时保持当前位置。旧版 Windows 引擎只提供行时间时，新界面仍可按行显示。

## 专辑和歌手

在曲库右上角切换“歌曲”“专辑”或“艺术家”，再选一个条目查看曲目。从详情页点播放，上一首和下一首在该组的队列内切换。从歌曲首页点播放时仍使用全库队列，搜索只筛选显示结果。两端直接读取曲库的专辑和艺术家关系，支持一首歌归属多个艺术家。

## 验收与后续迁移

- 在 Windows 执行 `go -C mygo-client test ./...`，用内存传输和 MyGo 内存测试器验证握手、鉴权、请求、搜索、窄屏往返、过期响应、歌词解析与滚动，不连接真实引擎。
- 实机分别检查有无封面、无歌词、纯文本、同步歌词和快速连续切歌。确认暂停时高亮不漂移，返回后仍保留原搜索结果。
- 两端对照原应用检查曲库数量、中文和特殊字符搜索、清空搜索、空库、选曲及切歌。核对播放进度、暂停和继续，确认原入口能看到同一播放状态。
- Windows 检查服务缺失、重启和刷新。Android 检查首启授权、返回前台、锁屏及通知控制，确认原服务继续播放。
- 核对同名专辑和多歌手曲目的归属，确认详情页内切歌只使用当前分组。返回歌曲首页后选曲，确认切回全库队列。快速进出详情并打开其他分组，检查列表不会显示旧分组的曲目。
- Android 后续按模块迁移来源管理、扫描和设置。保留 Compose 正式入口，直到大曲库、后台播放和安装升级验收通过。
