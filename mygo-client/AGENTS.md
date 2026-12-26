# MyGo 客户端开发

从仓库根目录运行以下命令，定位当前依赖随附的官方指南。升级后按新版本重新读取，避免套用其他版本的接口。

```powershell
$mygo = go -C mygo-client list -m -f '{{.Dir}}' github.com/egoist/mygo
Get-Content "$mygo/cmd/mygo/skills/maintenance/SKILL.md"
Get-Content "$mygo/AGENTS.md", "$mygo/docs/architecture.md", "$mygo/ui/doc.go"
```

涉及原生模块时，另读同一技能目录下的 `native-modules/SKILL.md` 和框架的 `docs/native-modules.md`。当前安卓桥通过 `mygo.Native` 调用。官方安卓宿主由构建脚本从锁定版本复制，直接编辑构建目录会在下一次构建时丢失。

界面组件只构建一次。派生值用 `ui.NewMemo`，需要响应变化并写信号时用 `ui.Watch` 的应用回调。把网络和磁盘操作放在可取消的后台任务中。后台协程不得读写界面信号，在主线程读取所需值，用 `Post` 或 `Window.Update` 把结果交回主线程。测试交互时使用 `ui.NewTester` 和虚拟时钟，通过 `defer checkAndCloseUI(t, tt)` 检查响应式依赖并关闭测试窗口。

提交前运行 `./mygo-client/check-mygo.ps1`、`go -C mygo-client vet ./...` 和 `go -C mygo-client test ./...`。桌面端关闭 cgo。涉及双端共用逻辑时，依照本目录说明重新构建安卓原生库和两个应用变体。
