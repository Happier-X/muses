package metadata

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 只追加到宿主本次创建的临时文件。分段返回，使协程能够在下一段开始前取消。
func copyBlock(m object) any {
	failed := object{"error": "无法写入临时文件，原文件未改动"}
	dir, name := val(m, "folder"), val(m, "temporary")
	if !filepath.IsAbs(dir) || name != filepath.Base(name) || !strings.HasPrefix(name, ".muses-") || !strings.HasSuffix(name, ".part") {
		return failed
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return failed
	}
	defer root.Close()
	offset, length := longValue(m["offset"]), longValue(m["length"])
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != offset || length < offset {
		return failed
	}
	src, err := os.Open(val(m, "source"))
	if err != nil {
		return failed
	}
	defer src.Close()
	origin, err := src.Stat()
	if err != nil || !origin.Mode().IsRegular() || os.SameFile(info, origin) || origin.Size() != length {
		return failed
	}
	dst, err := root.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return failed
	}
	actual, err := dst.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Size() != offset {
		dst.Close()
		return failed
	}
	n := min(int64(4<<20), length-offset)
	_, err = io.CopyN(dst, io.NewSectionReader(src, offset, n), n)
	if err == nil && offset+n == length {
		err = dst.Sync()
	}
	if dst.Close() != nil || err != nil {
		return failed
	}
	return object{"offset": offset + n, "done": offset+n == length}
}
