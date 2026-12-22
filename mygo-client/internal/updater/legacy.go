package updater

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// 只读 AndroidX Preferences 的 map<string, Value>，导入旧开关后由 Go 文件持久化。
func legacyAutoUpdate(path string) (bool, error) {
	if path == "" {
		return true, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	enabled := true
	err = protoFields(data, func(number uint64, value []byte, _ uint64) error {
		if number != 1 || value == nil {
			return nil
		}
		var key string
		var entry []byte
		if err := protoFields(value, func(field uint64, bytes []byte, _ uint64) error {
			switch field {
			case 1:
				key = string(bytes)
			case 2:
				entry = bytes
			}
			return nil
		}); err != nil {
			return err
		}
		if key != "auto_update_enabled" {
			return nil
		}
		return protoFields(entry, func(field uint64, _ []byte, flag uint64) error {
			if field == 1 {
				enabled = flag != 0
			}
			return nil
		})
	})
	return enabled, err
}

func protoFields(data []byte, visit func(number uint64, bytes []byte, value uint64) error) error {
	invalid := errors.New("旧版更新设置格式无效")
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 || tag>>3 == 0 {
			return invalid
		}
		data = data[n:]
		var value uint64
		var bytes []byte
		length := uint64(0)
		switch tag & 7 {
		case 0, 2:
			value, n = binary.Uvarint(data)
			if n <= 0 {
				return invalid
			}
			data = data[n:]
			if tag&7 == 2 {
				length = value
			}
		case 1:
			length = 8
		case 5:
			length = 4
		default:
			return fmt.Errorf("不支持的设置字段类型 %d", tag&7)
		}
		if length > uint64(len(data)) {
			return invalid
		}
		if tag&7 == 2 {
			bytes = data[:length]
		}
		data = data[length:]
		if err := visit(tag>>3, bytes, value); err != nil {
			return err
		}
	}
	return nil
}
