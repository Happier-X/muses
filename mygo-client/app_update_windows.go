package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unicode/utf16"

	"muses/mygo-client/internal/updater"
)

var windowsReleaseVersion = "开发版"

func platformUpdateConfig(context.Context) (updater.Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return updater.Config{}, err
	}
	legacy := filepath.Join(home, ".muses")
	if appData := os.Getenv("APPDATA"); appData != "" {
		legacy = filepath.Join(appData, "muses")
	}
	directory := filepath.Join(os.TempDir(), "Muses-updates")
	if localData := os.Getenv("LOCALAPPDATA"); localData != "" {
		directory = filepath.Join(localData, "Muses", "updates")
	}
	return updater.Config{Version: windowsReleaseVersion, Directory: directory, LegacySettings: filepath.Join(legacy, "muses_settings.preferences_pb"),
		AllowAutomatic: windowsReleaseVersion != "开发版", AssetName: func(tag string) string { return "Muses-" + tag + "-setup.exe" }}, nil
}

func windowsInstallerCommand(path string) *exec.Cmd {
	command := exec.Command(path, "/NORESTART")
	command.Dir = filepath.Dir(path)
	return command
}

func platformInstallUpdate(_ context.Context, path, _ string) (string, error) {
	if windowsReleaseVersion == "开发版" || windowsReleaseVersion == "" {
		return "", errors.New("请使用正式客户端安装更新")
	}
	command := windowsInstallerCommand(path)
	if err := command.Start(); err != nil {
		return "", err
	}
	_ = command.Process.Release()
	return "已打开安装向导，请按提示完成更新", nil
}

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
	updateMu.Lock()
	service := activeUpdater
	updateMu.Unlock()
	if service == nil {
		return
	}
	if _, err := service.Install(ctx, "", true, startWindowsExitInstaller); err != nil {
		log.Printf("退出时安装更新失败：%v", err)
	}
}

func startWindowsExitInstaller(path, digest string) (string, error) {
	app, err := os.Executable()
	if err != nil {
		return "", err
	}
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	var script []byte
	for _, unit := range utf16.Encode([]rune(windowsUpdateScript)) {
		script = binary.LittleEndian.AppendUint16(script, unit)
	}
	command := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(script))
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	command.Env = append(os.Environ(), "MUSES_UPDATE_SETUP="+path, "MUSES_UPDATE_DIGEST="+digest,
		"MUSES_UPDATE_APP="+app, fmt.Sprintf("MUSES_UPDATE_PARENT=%d", os.Getpid()))
	if err := command.Start(); err != nil {
		return "", err
	}
	_ = command.Process.Release()
	return "已安排退出后安装并重新启动", nil
}
