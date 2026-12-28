package metadata

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
)

// 同目录移动且不启用替换标志，避免检查后出现的同名文件被覆盖，也支持不提供硬链接的磁盘。
func publishCopy(root *os.Root, from, to string) error {
	src, err := windows.UTF16PtrFromString(filepath.Join(root.Name(), from))
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(filepath.Join(root.Name(), to))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(src, dst, 0)
}
