package metadata

// LXToolNames 与宿主共用工具清单，避免新增方法时遗漏 Windows 绑定。
func LXToolNames() []string {
	return lxRuntime(object{"cmd": "tools"}).([]string)
}

// LXTool 沿用宿主的四个字符串参数位置和独立的数值长度参数。
func LXTool(method string, args [4]string, size int) (string, bool) {
	value, ok := lxRuntime(object{
		"cmd": "tool", "method": method, "size": size,
		"input": args[0], "second": args[1], "third": args[2], "fourth": args[3],
	}).(string)
	return value, ok
}
