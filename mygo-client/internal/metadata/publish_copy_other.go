//go:build !windows

package metadata

import "os"

// 创建同目录硬链接时若名称已被占用则失败。临时名称由调用方统一清理。
func publishCopy(root *os.Root, from, to string) error {
	return root.Link(from, to)
}
