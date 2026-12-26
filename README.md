# Muses

安卓和 Windows 共用 MyGo 客户端。开发环境、启动命令和功能验收见[客户端说明](mygo-client/README.md)。

## 从哪里改

| 任务 | 目录 |
| --- | --- |
| 调整首页、曲库、播放页或桌面歌词 | [mygo-client](mygo-client/) |
| 修改歌词解析、元数据、传输、同步策略或更新逻辑 | [mygo-client/internal](mygo-client/internal/) |
| 调整平台接口及宿主代码生成 | [mygo-client/cmd/hostbindings](mygo-client/cmd/hostbindings/) |
| 配置安卓权限、资源和渠道 | [app](app/) |
| 维护媒体、数据、网络与音源服务 | [core](core/) |
| 维护刮削和后台任务 | [feature](feature/) |
| 构建 Windows 配套服务 | [engine-host](engine-host/) |
| 打包和发布 | [打包脚本](scripts/)、[发布流程](.github/workflows/release.yml)、[更新说明](changelog/) |

宿主代码有一部分由 Gradle 在构建时生成。修改生成逻辑时从 `mygo-client/cmd/hostbindings` 入手，直接编辑 `build` 下的文件会在重新生成时丢失。

## 在 Windows 上检查改动

从仓库根目录运行以下命令。

```powershell
go -C mygo-client mod download
./mygo-client/check-mygo.ps1
$env:CGO_ENABLED = '0'
go -C mygo-client vet ./...
go -C mygo-client test -count=1 ./...
```

修改双端共用代码后，先重新生成安卓原生库，再构建两个渠道的应用。Windows 客户端需要与配套服务一起验证。

```powershell
./mygo-client/android.ps1 -Architectures @('amd64','arm64','arm')
./gradlew.bat :app:assembleMusesDebug :app:assembleMiuiDebug :engine-host:installDist
```
