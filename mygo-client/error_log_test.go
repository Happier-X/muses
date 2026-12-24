package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestErrorLogCapacity(t *testing.T) {
	var l errorLog
	now := time.Now()
	if l.dump("", now) != "" {
		t.Fatal("空日志不应有标题")
	}
	l.add(logEntry{now, "WARN", "旧", "淘汰", false})
	for i := range 500 {
		l.add(logEntry{time.UnixMilli(int64(i)), "ERROR", "新", "保留", false})
	}
	s := l.snapshot()
	if len(s) != 500 || s[0].at.UnixMilli() != 0 || s[499].at.UnixMilli() != 499 {
		t.Fatal("日志顺序错误")
	}
}

func TestLegacyCrashLog(t *testing.T) {
	dir := t.TempDir()
	p := crashFile(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("L\t0\tWARN\t旧\\t标签\t换\\n行\\\\n\nL\t9\tBAD\ta\tb\nL\tx\tWARN\ta\tb\n损坏"), 0600); err != nil {
		t.Fatal(err)
	}
	var l errorLog
	if err := l.restore(dir); err != nil {
		t.Fatal(err)
	}
	if err := l.restore(dir); err != nil {
		t.Fatal(err)
	}
	s := l.snapshot()
	if len(s) != 1 || !s[0].previous || s[0].tag != "旧\t标签" || s[0].message != "换\n行\\n" {
		t.Fatal(s)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	l.add(logEntry{now, "ERROR", "本次", "出错\n堆栈", false})
	want := "[Muses 错误日志] v1 @ 2026-01-02 03:04\n--- ERROR 2026-01-02 03:04:05 [本次] 出错\n    堆栈\n== 上次会话崩溃 ==\n--- WARN  "
	if got := l.dump("1", now); !strings.HasPrefix(got, want) {
		t.Fatal(got)
	}
	if err := l.crash(dir, "异常\n\t\\"); err != nil {
		t.Fatal(err)
	}
	var restored errorLog
	if err := restored.restore(dir); err != nil {
		t.Fatal(err)
	}
	s = restored.snapshot()
	if len(s) != 3 || s[2].message != "异常\n\t\\" || !s[2].previous || s[0].message != "换\n行\\n" {
		t.Fatal(s)
	}
}
