//go:build !windows

package main

// 安卓由系统安装器确认更新。其他桌面平台当前没有正式分发包。
func installUpdateOnExit() {}
