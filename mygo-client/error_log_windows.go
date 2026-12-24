package main

import (
	"context"
	"io"
	"os"
	"strings"
	"time"
)

func readErrorLog(ctx context.Context) (string, error) {
	e, err := readEndpoint()
	if err != nil || e.LogOffset == nil || *e.LogOffset < 0 {
		return "", nil
	}
	f, err := os.Open(crashFile(appDataDirectory()))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	// 引擎文件追加写入，只读取本次启动后的内容，并限制大文件的读取量。
	offset := max(*e.LogOffset, info.Size()-(8<<20))
	if offset >= info.Size() {
		return "", nil
	}
	data, err := io.ReadAll(io.NewSectionReader(f, offset, info.Size()-offset))
	if err != nil {
		return "", err
	}
	var logs errorLog
	var entry logEntry
	var message strings.Builder
	flush := func() {
		if entry.level != "" {
			entry.message = message.String()
			logs.add(entry)
			message.Reset()
		}
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "[") {
			stamp, rest, _ := strings.Cut(line[1:], "][")
			level, rest, _ := strings.Cut(rest, "][")
			tag, body, ok := strings.Cut(rest, "] ")
			if ok && (level == "WARN" || level == "ERROR") {
				if at, err := time.ParseInLocation("2006-01-02 15:04:05.000", stamp, time.Local); err == nil {
					flush()
					entry = logEntry{at, level, tag, "", false}
					message.WriteString(body)
					continue
				}
			}
		}
		if entry.level != "" {
			message.WriteByte('\n')
			message.WriteString(line)
		}
	}
	flush()
	return logs.dump(e.Version, time.Now()), nil
}
