package main

import "context"

// 安卓仍由持有 DataStore 的服务在提交同步基线时合并播放记录。
func applySyncListening(context.Context, map[string]any) error { return nil }
