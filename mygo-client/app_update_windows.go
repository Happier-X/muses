package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unicode/utf16"
)

// 让外部进程等待当前客户端及其引擎退出，再安装并重新启动。
// 路径通过环境变量传递，脚本正文固定。
const windowsUpdateScript = `
$ErrorActionPreference = 'Stop'
$log = Join-Path (Split-Path -LiteralPath $env:MUSES_UPDATE_SETUP) 'install.log'
try {
    $parent = Get-Process -Id ([int]$env:MUSES_UPDATE_PARENT) -ErrorAction SilentlyContinue
    if ($parent -and !$parent.WaitForExit(15000)) { throw '等待 Muses 退出超时' }
    $actual = (Get-FileHash -LiteralPath $env:MUSES_UPDATE_SETUP -Algorithm SHA256).Hash
    if (('sha256:' + $actual) -ne $env:MUSES_UPDATE_DIGEST) { throw '安装包校验失败' }
    $installerLog = '/LOG="' + (Join-Path (Split-Path -LiteralPath $env:MUSES_UPDATE_SETUP) 'setup.log') + '"'
    $installer = Start-Process -FilePath $env:MUSES_UPDATE_SETUP -ArgumentList '/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/NOCLOSEAPPLICATIONS',$installerLog -PassThru -Wait -WindowStyle Hidden
    if ($installer.ExitCode -ne 0) { throw ('安装程序退出码 ' + $installer.ExitCode) }
    Add-Content -LiteralPath $log -Value "$(Get-Date -Format o) 更新安装成功"
    Start-Process -FilePath $env:MUSES_UPDATE_APP -WorkingDirectory (Split-Path -LiteralPath $env:MUSES_UPDATE_APP)
} catch {
    Add-Content -LiteralPath $log -Value "$(Get-Date -Format o) 更新安装失败：$_"
    exit 1
}
`

func installUpdateOnExit() {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var update struct{ Path, Digest string }
	if err := call(ctx, appUpdatePath, map[string]string{"action": "exit-installer"}, &update); err != nil {
		log.Printf("查询退出时更新失败：%v", err)
		return
	}
	if update.Path == "" || update.Digest == "" {
		return
	}
	app, err := os.Executable()
	if err != nil {
		log.Printf("读取应用位置失败：%v", err)
		return
	}
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	var script []byte
	for _, unit := range utf16.Encode([]rune(windowsUpdateScript)) {
		script = binary.LittleEndian.AppendUint16(script, unit)
	}
	command := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(script))
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	command.Env = append(os.Environ(), "MUSES_UPDATE_SETUP="+update.Path, "MUSES_UPDATE_DIGEST="+update.Digest,
		"MUSES_UPDATE_APP="+app, fmt.Sprintf("MUSES_UPDATE_PARENT=%d", os.Getpid()))
	if err := command.Start(); err != nil {
		log.Printf("启动退出时更新失败：%v", err)
		return
	}
	_ = command.Process.Release()
}
