package preferences

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// Read 只读旧版 AndroidX 设置，避免和仍在运行的 DataStore 争写。
func Read(path, wanted string, visit func(field uint64, data []byte, flag uint64) error) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return protoFields(data, func(number uint64, value []byte, _ uint64) error {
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
		if key != wanted {
			return nil
		}
		return protoFields(entry, visit)
	})
}

func String(path, key string) []byte {
	var result []byte
	err := Read(path, key, func(field uint64, data []byte, _ uint64) error {
		if field == 5 {
			result = data
		}
		return nil
	})
	if err != nil {
		return nil
	}
	return result
}

func protoFields(data []byte, visit func(number uint64, bytes []byte, value uint64) error) error {
	invalid := errors.New("旧版设置格式无效")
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
