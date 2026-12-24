package metadata

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"muses/mygo-client/internal/lyric"
)

// 从迁移前通过断言的宿主测试提取输入和结果。逐字段比对，忽略对象键顺序。
func TestHostContracts(t *testing.T) {
	for _, suite := range []struct {
		pattern  string
		dispatch func([]byte) []byte
	}{
		{"testdata/host_*.jsonl", Dispatch},
		{"../lyric/testdata/host_*.jsonl", lyric.Dispatch},
	} {
		paths, err := filepath.Glob(suite.pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("找不到测试数据 %s: %v", suite.pattern, err)
		}
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				scanner := bufio.NewScanner(f)
				rows := 0
				for scanner.Scan() {
					rows++
					var c struct {
						Name    string
						Request json.RawMessage
						Want    any
					}
					if !decode(scanner.Bytes(), &c) || c.Name == "" || len(c.Request) == 0 {
						t.Fatalf("第 %d 行测试数据无效", rows)
					}
					t.Run(c.Name, func(t *testing.T) {
						raw := suite.dispatch(c.Request)
						var got any
						if !decode(raw, &got) {
							t.Fatalf("无效结果 %s", raw)
						}
						if !reflect.DeepEqual(got, c.Want) {
							t.Errorf("第 %d 行 %s 得到 %s，预期 %#v", rows, c.Request, raw, c.Want)
						}
					})
				}
				if err := scanner.Err(); err != nil || rows == 0 {
					t.Fatalf("读取测试数据失败: %v", err)
				}
			})
		}
	}
}
