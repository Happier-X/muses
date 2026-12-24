package main

import (
	"bytes"
	"fmt"
	c "muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 从目标的字段集合反推最小投影，不把不相关的歌词、封面传给搜索服务。
func renderProjections(files map[string]*bytes.Buffer, names map[reflect.Type]string) {
	for _, p := range []struct {
		from, to  any
		method    string
		overrides map[string]string
	}{
		{c.EditCloudMetaQuery{}, c.OnlineTextQuery{}, "textQuery", nil},
		{c.EditCloudMetaQuery{}, c.OnlineCoverQuery{}, "coverQuery", nil},
		{c.EditCloudMetaQuery{}, c.OnlineLyricsQuery{}, "lyricsQuery", nil},
		{c.EditCloudMetaQuery{}, c.AmllMatchQuery{}, "amllQuery", map[string]string{"bypassNegativeCache": "true"}},
		{c.OnlineCoverQuery{}, c.OnlineTextQuery{}, "textQuery", nil},
		{c.OnlineLyricsQuery{}, c.AmllMatchQuery{}, "amllQuery", map[string]string{"songId": "songId.trim()", "title": "title.trim()"}},
		{c.OnlineLyricsProviderHit{}, c.LyricsHit{}, "editHit", map[string]string{"format": "format.wire"}},
		{c.DownloadTrack{}, c.Song{}, "toSong", map[string]string{"path": "reference", "durationSec": "durationMs / 1000", "sourceType": "com.muses.player.core.model.SourceType.ONLINE"}},
		{c.Song{}, c.DownloadTrack{}, "downloadTrack", map[string]string{"reference": "path"}},
		{c.DownloadTrack{}, c.TrackKey{}, "trackKey", nil}, {c.Song{}, c.TrackKey{}, "trackKey", nil},
	} {
		a, b := reflect.TypeOf(p.from), reflect.TypeOf(p.to)
		pkg := names[a]
		if p.method == "downloadTrack" {
			pkg = names[b]
		}
		qualify := func(t reflect.Type) string { return modelPackage(names[t]) + "." + t.Name() }
		var args []string
		for i := 0; i < b.NumField(); i++ {
			f := b.Field(i)
			k := strings.Split(f.Tag.Get("json"), ",")[0]
			value := p.overrides[k]
			if value == "" {
				src, ok := a.FieldByName(f.Name)
				if !ok || src.Type != f.Type {
					if _, ok := f.Tag.Lookup("fallback"); ok {
						continue
					}
					panic(p.method + "." + k)
				}
				value = k
			}
			args = append(args, k+" = "+value)
		}
		fmt.Fprintf(files[pkg], "\nfun %s.%s() = %s(\n    %s,\n)\n", qualify(a), p.method, qualify(b), strings.Join(args, ",\n    "))
	}
}
