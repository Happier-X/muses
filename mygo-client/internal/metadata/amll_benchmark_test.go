package metadata

import (
	"fmt"
	"testing"
)

// 同一份一万行的合成索引，只计入解析和构建查询表的开销。
func BenchmarkAmllBuild(b *testing.B) {
	rows := make([][]byte, 10000)
	for i := range rows {
		rows[i] = fmt.Appendf(nil, `{"rawLyricFile":"%d.ttml","metadata":[["musicName",["模拟曲目编号%d"]],["artists",["作者%d"]],["album",["专辑%d"]],["other",["其它信息"]]]}`, i, i, i%200, i%500)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		idx := newIndex()
		for _, row := range rows {
			e, ok := parseEntry(row)
			if !ok {
				b.Fatal("合成索引解析失败")
			}
			idx.add(e)
		}
		if len(idx.entries) != len(rows) {
			b.Fatal("索引缺失")
		}
	}
}
