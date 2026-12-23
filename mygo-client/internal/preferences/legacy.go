package preferences

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// Read 只读旧版 AndroidX 设置，避免和仍在运行的 DataStore 争写。
func Read(path, wanted string, visit func(field uint64, data []byte, flag uint64) error) error {
	return scan(path, func(key string, field uint64, data []byte, value uint64) error {
		if key == wanted {
			return visit(field, data, value)
		}
		return nil
	})
}

// 一次读取同一文件版本，保留被选中的值，避免长期持有整个设置文件。
type Snapshot map[string]any

func Load(path string, keys ...string) (Snapshot, error) {
	result := Snapshot{}
	wanted := map[string]bool{}
	for _, k := range keys {
		wanted[k] = true
	}
	err := scan(path, func(key string, field uint64, data []byte, value uint64) error {
		if !wanted[key] {
			return nil
		}
		switch field {
		case 1:
			result[key] = value != 0
		case 3, 4:
			result[key] = int64(value)
		case 5:
			result[key] = string(data)
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (s Snapshot) Bool(k string, fallback bool) bool {
	v, ok := s[k].(bool)
	if !ok {
		return fallback
	}
	return v
}
func (s Snapshot) Long(k string, fallback int64) int64 {
	v, ok := s[k].(int64)
	if !ok {
		return fallback
	}
	return v
}
func (s Snapshot) String(k string) string { v, _ := s[k].(string); return v }

func scan(path string, visit func(string, uint64, []byte, uint64) error) error {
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
		return protoFields(entry, func(field uint64, b []byte, v uint64) error { return visit(key, field, b, v) })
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
