package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type logEntry struct {
	at                  time.Time
	level, tag, message string
	previous            bool
}

type errorLog struct {
	mu          sync.Mutex
	entries     [500]logEntry
	start, size int
}

func (l *errorLog) add(e logEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries[(l.start+l.size)%len(l.entries)] = e
	if l.size < len(l.entries) {
		l.size++
	} else {
		l.start = (l.start + 1) % len(l.entries)
	}
}

func (l *errorLog) snapshot() []logEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries := make([]logEntry, l.size)
	n := copy(entries, l.entries[l.start:])
	copy(entries[n:], l.entries[:])
	return entries
}

func (l *errorLog) dump(version string, now time.Time) string {
	entries := l.snapshot()
	if len(entries) == 0 {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "[Muses 错误日志] v%s @ %s\n", version, now.Format("2006-01-02 15:04"))
	for _, previous := range []bool{false, true} {
		header := previous
		for _, e := range entries {
			if e.previous != previous {
				continue
			}
			if header {
				out.WriteString("== 上次会话崩溃 ==\n")
				header = false
			}
			fmt.Fprintf(&out, "--- %-5s %s [%s] %s\n", e.level, e.at.Format("2006-01-02 15:04:05"), e.tag, strings.ReplaceAll(e.message, "\n", "\n    "))
		}
	}
	return strings.TrimRight(out.String(), "\n")
}

// 沿用旧版的转义顺序，已经写入的崩溃记录也能在升级后恢复。
var logEscape = strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n")
var logUnescape = strings.NewReplacer("\\\\", "\\", "\\t", "\t", "\\n", "\n")

func crashFile(dir string) string { return filepath.Join(dir, "error_log", "crash-latest.txt") }

func (l *errorLog) restore(dir string) error {
	path := crashFile(dir)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.SplitN(strings.TrimSuffix(line, "\r"), "\t", 5)
		if len(fields) != 5 || fields[0] != "L" || (fields[2] != "WARN" && fields[2] != "ERROR") {
			continue
		}
		ms, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		l.add(logEntry{time.UnixMilli(ms), fields[2], logUnescape.Replace(fields[3]), logUnescape.Replace(fields[4]), true})
	}
	return os.Remove(path)
}

func (l *errorLog) crash(dir, message string) error {
	l.add(logEntry{time.Now(), "ERROR", "Crash", message, false})
	path := crashFile(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "crash-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	for _, e := range l.snapshot() {
		if _, err := fmt.Fprintf(f, "L\t%d\t%s\t%s\t%s\n", e.at.UnixMilli(), e.level, logEscape.Replace(e.tag), logEscape.Replace(e.message)); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
