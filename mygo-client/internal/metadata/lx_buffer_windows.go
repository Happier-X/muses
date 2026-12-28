package metadata

// LXBufferTool 沿用宿主的二进制字符串约定，每个字符表示一个字节。
func LXBufferTool(method, input, format string) (string, bool) {
	value, ok := lxRuntime(object{"cmd": "tool", "method": method, "input": input, "second": format}).(string)
	return value, ok
}
