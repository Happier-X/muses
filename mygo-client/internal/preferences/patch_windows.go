package preferences

import (
	"encoding/binary"
	"errors"
	"maps"
	"slices"
)

// Patch 只替换点名的键，其他条目原样保留，包括旧版的浮点数、集合和字节数组。
func Patch(raw []byte, changes Snapshot) ([]byte, error) {
	var out []byte
	err := protoFields(raw, func(field uint64, b []byte, _ uint64) error {
		if field != 1 || b == nil {
			return errors.New("设置格式不兼容，已保留原文件")
		}
		key := ""
		err := protoFields(b, func(n uint64, v []byte, _ uint64) error {
			if n == 1 {
				key = string(v)
			}
			if n == 2 {
				return protoFields(v, func(uint64, []byte, uint64) error { return nil })
			}
			return nil
		})
		if err != nil {
			return err
		}
		if _, changed := changes[key]; !changed {
			out = appendBytes(out, 10, b)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, k := range slices.Sorted(maps.Keys(changes)) {
		var entry []byte
		switch v := changes[k].(type) {
		case nil:
			continue
		case string:
			entry = appendBytes(nil, 42, []byte(v))
		case bool:
			entry = []byte{8, 0}
			if v {
				entry[1] = 1
			}
		case int64:
			entry = binary.AppendUvarint([]byte{32}, uint64(v))
		default:
			return nil, errors.New("不支持的设置类型")
		}
		item := appendBytes(nil, 10, []byte(k))
		item = appendBytes(item, 18, entry)
		out = appendBytes(out, 10, item)
	}
	return out, nil
}
func appendBytes(dst []byte, tag byte, b []byte) []byte {
	dst = binary.AppendUvarint(append(dst, tag), uint64(len(b)))
	return append(dst, b...)
}
