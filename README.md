<div align="center">
  <img src="docs/muses-icon.png" width="112" height="112" alt="Muses 双音符图标">
  <h1>Muses</h1>
  <p><strong>在安卓和 Windows 上播放本地与 WebDAV 音乐</strong></p>
  <p>
    <a href="https://github.com/Happier-X/muses/releases/latest"><img src="https://img.shields.io/github/v/release/Happier-X/muses?label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&amp;color=3482ff" alt="最新版本"></a>
    <a href="https://github.com/Happier-X/muses/actions/workflows/mygo-check.yml"><img src="https://github.com/Happier-X/muses/actions/workflows/mygo-check.yml/badge.svg?branch=main" alt="客户端检查"></a>
  </p>
  <p>
    <a href="https://github.com/Happier-X/muses/releases/latest"><strong>下载最新版</strong></a> ·
    <a href="#第一次使用">第一次使用</a> ·
    <a href="changelog/">更新记录</a> ·
    <a href="https://github.com/Happier-X/muses/issues">问题反馈</a> ·
    <a href="#参与开发">参与开发</a>
  </p>
</div>

Muses 是一款跨平台音乐播放器。你可以在同一个曲库里浏览设备上的本地音乐和家庭服务器上的远程音乐，按专辑或艺术家找歌，在播放时查看逐字歌词。音乐文件可以留在原来的目录里。

## 下载安装

打开[最新发布页](https://github.com/Happier-X/muses/releases/latest)，在页面底部的附件中选择安装包。文件名里的 `*` 代表版本号。

| 平台 | 安装包 | 如何选择 |
| --- | --- | --- |
| 安卓标准版 | `muses-v*-arm64-v8a.apk` | 安卓 10 及以上的 64 位 ARM 手机 |
| 安卓 MIUI 定制版 | `muses-v*-mi-arm64-v8a.apk` | 需要使用 `com.miui.player` 包名的 64 位 ARM 手机 |
| Windows 64 位 | `Muses-v*-setup.exe` | 自带 FFmpeg，无需单独安装 |

安卓 32 位 ARM 设备选 `armeabi-v7a`，64 位 x86 设备选 `x86_64`。不确定架构或发布页没有分架构包时，选通用包 `muses-v*.apk` 或 `muses-v*-mi.apk`。应用内更新会按当前渠道和运行架构选包。

升级安卓应用时，请沿用原来的渠道。标准版包名为 `com.muses.player`，与 MIUI 定制版不同。从 Windows 旧版 MSI 安装包升级时，请先退出旧版，再按安装向导迁移。

## 第一次使用

1. 打开 **我的 → 音源 → 添加音源**，选择 **本地音源**。
2. 选择存放音乐的文件夹。安卓首次使用时，按系统提示授予音频和目录读取权限。
3. 扫描完成后，打开 **曲库**，按歌曲、专辑或艺术家浏览，点选一首歌开始播放。

添加新歌后，打开对应音源的操作菜单，选择 **扫描** 即可更新曲库。

### 音乐放在服务器上

如果家里的 NAS 或网盘提供 WebDAV 服务，可以在添加音源时选择 WebDAV，填写服务地址和登录信息，然后选择音乐目录。扫描完成后，远程歌曲也会出现在曲库中。

**WebDAV 音源和数据同步可以分开使用。** 添加音源用于播放远程音乐。想让手机和电脑共享播放设置、听歌历史和统计时，再到设置中配置 WebDAV 数据同步。同步音源时可能会导入自定义脚本，请只连接自己信任的同步目录。

## 播放与探索

- **随歌看词**　支持内嵌歌词、LRC 歌词、译文和逐字歌词。安卓可以开启悬浮歌词，Windows 桌面歌词可以锁定位置、调整字号和颜色。
- **整理曲库**　扫描时读取歌曲标签和封面，还可以通过自动刮削补充曲目信息。
- **发现新歌**　在探索页浏览推荐歌单和榜单，也可以搜索歌曲、加入收藏或下载。在线内容的可用性取决于所用音源。
- **管理下载**　在下载页查看下载和写入进度。批量启动时，已排队的任务保留原顺序，新任务按下载列表顺序加入，重复点击不会把正在执行的任务再次排入队列。批量下载喜欢的歌曲时，会重新核对收藏和队列，避免把已取消喜欢的歌曲加入下载。任务失败时，可以区分本地保存失败和 WebDAV 上传失败。多音源下载会先尝试各平台的同档音质，跳过本次任务中已经失效的相同地址。暂停后继续下载时，如果音质改变或无法确认，应用会从头下载，避免拼接不同音质的文件。续传时，如果音源返回的文件版本标记已改变，应用会自动从头下载一次，避免拼接不同版本的文件。Windows 版在后台服务未启动时也能查看下载和补传队列。下载时会直接读取音频分片，复用时长和音质检测结果，减少临时文件复制。下载时优先保留逐字歌词。在线匹配失败或结果为空时，保留已有的普通歌词。Windows 下载常见 MP3 和 FLAC 时，写入歌曲信息、歌词和封面无需重新编码音频。需要兼容标签库时，会先编辑副本，写入标签失败仍可保留原始音频。网络封面失效时会尝试原图，取不到封面也能保存音频。Windows 上传到 WebDAV 时会比较所有同名歌曲，只有新文件音质明确更高时才替换。本地保存时，文件写完才会以正式文件名出现，已有同名文件会保留。批量下载会跳过已移除或已完成的任务，暂停等待中的单曲不会打断当前下载。重新添加已下载但文件已丢失的歌曲时，新任务会替换原位置的记录。重启后，中断的下载会暂停，已保留本地文件的 WebDAV 上传可继续补传。下载队列首次变更时会从旧设置迁入独立文件，回退旧版后只能看到迁移前的记录。
- **回顾听歌记录**　从播放历史找回听过的歌，在统计页查看播放次数、听歌时长和常听曲目。

在 Windows 上，按 `Ctrl + F` 直接搜索，按 `Ctrl + 1`、`Ctrl + 2`、`Ctrl + 3` 分别切换到首页、曲库和我的。右键点击曲库中的歌曲可打开操作菜单。

## 问题反馈

遇到问题时，可以先[搜索已有讨论](https://github.com/Happier-X/muses/issues)，再[提交新问题](https://github.com/Happier-X/muses/issues/new)。请附上应用版本、系统版本、安装渠道、复现步骤，以及预期和实际看到的结果。播放问题请注明音源类型和音频格式。

上传截图或日志前，请遮住账号、密码、访问令牌、私人服务器地址和本地路径中的个人信息。

## 参与开发

安卓与 Windows 共用基于 [MyGo](https://github.com/egoist/mygo) 的 Go 客户端。安卓宿主负责系统媒体服务和权限，Windows 客户端直接运行在线音源、下载和刮削等功能。两端的运行方式和验收步骤见[客户端开发指南](mygo-client/README.md)。

### 在 Windows 上运行

准备 Go 1.27.3 或更高版本 和 PowerShell。播放远程音乐或解码 WAV、MP3 以外的格式时，请将 FFmpeg 加入系统路径。

在仓库根目录运行以下命令。

```powershell
$env:MUSES_LX_BUNDLE_DIR = (Resolve-Path ./core/lxsdk/src/jvmShared/resources/lxscripts).Path
go -C mygo-client mod download
go -C mygo-client run .
```

<details>
<summary><strong>构建安卓调试包</strong></summary>

安装 Android SDK 37 和 NDK 29.0.13846066，配置好 `ANDROID_HOME` 和 `JAVA_HOME`。在仓库根目录执行以下命令，默认构建 ARM64 版本。

```powershell
go -C mygo-client mod download
pwsh -NoProfile -File ./mygo-client/android.ps1
./gradlew.bat :app:assembleMusesDebug
```

安装包位于 `app/build/outputs/apk/muses/debug/`。修改 Go 代码、升级依赖或清理构建目录后，需要重新运行原生库构建脚本。

</details>

<details>
<summary><strong>查找源码和构建脚本</strong></summary>

| 想修改的内容 | 对应目录 |
| --- | --- |
| 首页、曲库、播放页和桌面歌词 | [客户端](mygo-client/) |
| 歌词解析、元数据、传输、同步和更新 | [内部模块](mygo-client/internal/) |
| 平台接口和宿主代码生成 | [宿主绑定](mygo-client/cmd/hostbindings/) |
| 安卓权限、资源和渠道 | [安卓应用](app/) |
| 媒体、数据、网络和音源服务 | [核心模块](core/) |
| 刮削和后台任务 | [功能模块](feature/) |
| 旧版数据兼容测试 | [旧版服务](engine-host/) |
| 打包与发布 | [打包脚本](scripts/) · [发布流程](.github/workflows/release.yml) |

部分宿主代码由 Gradle 在构建时生成。请修改宿主绑定目录中的生成逻辑，直接修改 `build` 下的文件会在重新构建时丢失。

</details>

<details>
<summary><strong>提交前检查</strong></summary>

如果改动影响功能、安装或使用步骤，请在同一次提交中更新首页说明。开发环境、构建命令或验收方式有变化时，请同步更新[客户端开发指南](mygo-client/README.md)，并核对首页中的相关命令和链接。

在 Windows 上从仓库根目录运行客户端检查和测试。

```powershell
go -C mygo-client mod download
./mygo-client/check-mygo.ps1
$env:CGO_ENABLED = '0'
go -C mygo-client vet ./...
go -C mygo-client test -count=1 ./...
```

修改双端共用代码后，在新的终端中重新生成安卓原生库，构建两个安卓渠道并运行 Windows 客户端测试。

```powershell
./mygo-client/android.ps1 -Architectures @('amd64','arm64','arm')
./gradlew.bat :app:assembleMusesDebug :app:assembleMiuiDebug
go -C mygo-client test ./...
```

</details>

欢迎[提交合并请求](https://github.com/Happier-X/muses/compare)。请说明改动解决的问题、影响的平台和验证结果。界面调整可以附上前后截图，方便评审。

[第三方源码声明](docs/THIRD_PARTY.md) · [发布历史](https://github.com/Happier-X/muses/releases)
