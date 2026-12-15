# Muses 双端 MyGo 客户端

首批迁移曲库列表、曲名 / 歌手 / 专辑搜索、选曲播放、上一首、暂停或继续、下一首和播放进度。两端都由 `main.go` 中的 MyGo 原生控件绘制，共用 `model.go`。锁定 [MyGo v1.0.0-beta.8](https://github.com/egoist/mygo/tree/v1.0.0-beta.8)，需要 Go 1.27.3 或更高版本。以下命令从仓库根目录的 PowerShell 开始。

先用原应用授权和导入歌曲。客户端在启动和点击“刷新”时读取已入库歌曲，刷新不会扫描磁盘。首版用虚拟列表展示全量快照，在本地筛选，避免旧引擎直接读取未解码的查询参数。搜索不改变播放队列，点播放按全库顺序建队。大曲库的传输和搜索成本随歌曲数增加。播放状态每秒读取，单次请求超时 15 秒。

## Windows

已有服务运行时跳过第一组命令。否则先配置 JDK 21 和 Rust 工具链，在单独终端启动仓库已有的无界面服务。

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

回退时关闭 MyGo 窗口，照旧运行 `nsh run windows-nsh`。客户端不会启动或结束服务。若自行启动了服务且不再使用，可在对应终端按 Ctrl+C。

## Android

目前只提供 ARM64 调试入口。需仓库要求的 Android SDK 37、JDK 和 NDK。配置好 ANDROID_HOME 和 JAVA_HOME 后执行以下命令。脚本默认使用本机 NDK 29.0.13846066，可用 `-Ndk` 指定其他安装路径。独立运行 PowerShell 可隔离交叉编译环境变量。

```powershell
go -C mygo-client mod download
pwsh -NoProfile -File ./mygo-client/android.ps1
./gradlew.bat -PmusesMyGo=true :app:assembleMusesDebug
```

脚本从锁定模块复制官方 Kotlin 宿主到 `app/build/mygo`，由本项目注册插件，交叉编译 `libmygoapp.so`。修改 Go 源码、升级依赖或清理构建目录后需重新运行脚本。只在指定开关的 debug 源集加入宿主、桥接和第二个启动图标。安装 `app/build/outputs/apk/muses/debug/` 下的调试包，打开 **Muses MyGo**。它和原入口共用包名、权限和数据库，安装前核对签名，避免为解决签名冲突卸载含有曲库的应用。

`rpc_android.go` 通过 MyGo 原生插件调用 `android/src/Muses.kt`。插件从应用的 Koin 获取 SongDao 和 PlaybackPort，在后台读取数据库，在主线程调用 PlayerConnection，继续使用现有 Media3 PlaybackService。无需 Windows 服务。首次连接尚未完成时可稍后重试播放。

回退可直接打开原图标。去掉开关重新构建并覆盖安装同签名的调试包即可移除第二入口。默认构建无需 Go 或本脚本。

## 验收与后续迁移

- 在 Windows 执行 `go -C mygo-client test ./...`，用内存传输验证握手、鉴权、方法、载荷、响应及搜索，不连接真实引擎。
- 两端对照原应用检查曲库数量、中文和特殊字符搜索、清空搜索、空库、选曲及切歌。核对播放进度、暂停和继续，确认原入口能看到同一播放状态。
- Windows 检查服务缺失、重启和刷新。Android 检查首启授权、返回前台、锁屏及通知控制，确认原服务继续播放。
- 下一批先迁移专辑和歌手，补齐分组队列契约，再迁移封面、歌词和播放详情。之后按模块迁移来源管理、扫描、设置。每批先验证两端数据与控制语义，再接共享视图。保留原入口直至大曲库、后台播放和安装升级验收通过。
