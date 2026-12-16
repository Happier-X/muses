# windows-nsh

Windows 桌面端的新前端：**NSH（Native Shell）** 应用，TSX 写界面，Win32/Direct2D 原生渲染。

界面通过本机回环 HTTP 读取曲库、设置和歌词。播放指令由服务转交 Rust 进程，由它管理队列、解码和音频输出。

## 开发

界面启动时由 Rust 看护器 `ext/engine-supervisor` 连接曲库服务：

- 握手文件 `%LOCALAPPDATA%\Muses\engine.json` 里的端口连得上 → 直接复用（开发时手动起的引擎走这条）；
- 连不上 → 按 `MUSES_ENGINE_EXE` 或 `<应用目录>/engine/MusesEngine/MusesEngine.exe` 拉起引擎，等握手文件出现。

开发态还没有打好的引擎镜像，所以先手动起一个开发模式引擎：

```powershell
$env:MUSES_ENGINE_DEV = "1"          # 固定端口 47821、免鉴权
cargo build --release --locked --manifest-path windows-nsh/audio-engine/Cargo.toml
./gradlew.bat :engine-host:run

nsh run windows-nsh                   # 另开一个终端
```

非开发模式端口随机、token 随机，只写进握手文件；关窗时界面会杀掉自己拉起的那个引擎，
手动起的开发引擎留着不动。

Rust 播放进程使用 Windows 的默认音频输出设备。

## 打包引擎

```powershell
pwsh -File scripts/package-engine.ps1 -Version 0.9.7
```

产出 `windows-nsh/engine/MusesEngine/`（启动器、曲库服务、精简 JRE 和 Rust 播放进程），
它就是要随 NSH 应用一起发出去的那份引擎。

## 生成 Windows 安装包

准备 NSH 0.7.2、Rust 工具链、JDK 21 和 Inno Setup 6。在仓库根目录执行：

```powershell
pwsh -File scripts/package-windows.ps1 -Version 0.9.8
```

安装包输出到 `windows-nsh/.nsh/release/0.9.8/Muses-v0.9.8-setup.exe`。从旧 Windows 版升级时，退出旧版后手动运行此安装包，按系统提示卸载旧 MSI，再继续安装。

正式发版前，可以在 GitHub Actions 手动运行 `Release`，选择 `main` 并输入版本号（例如 `0.9.9`）。流程会生成 Windows 安装包和两个签名 APK 供下载验收。验收通过后，对同一提交推送对应的 `v` 标签，触发正式发布。

## 现在的样子

- 侧栏：歌曲 / 专辑 / 艺术家 / 设置
- 歌曲页：搜索 + 列表，点一行开始播放（队列 = 当前曲库）
- 底部迷你播放条：封面、歌名、进度、上一首 / 播放暂停 / 下一首
- 播放状态每 700ms 刷新一次

## 还没有的

- 托盘、系统媒体控制（SMTC）、桌面歌词独立窗口 —— 原来都在 Compose 桌面里，待 Rust 侧补
- NSH 界面尚未接入应用内更新。

## 目录

```
App.tsx                     根组件：侧栏 + 内容区 + 迷你播放条
src/api.ts                  引擎 RPC 客户端
src/theme.ts                配色
src/components/MiniPlayer.tsx
src/screens/*.tsx           各页
```
