package metadata

import (
	"bytes"
	"encoding/base64"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
)

func tagMime(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{255, 216, 255}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	case len(b) >= 14 && string(b[:2]) == "BM":
		return "image/bmp"
	}
	return ""
}
func tagPlan(m object) any {
	c := obj(m, "changes")
	b, _ := base64.StdEncoding.DecodeString(val(m, "prefix"))
	fail := func(code, reason string) object { return object{"ok": false, "code": code, "message": reason} }
	switch m["cmd"] {
	case "id3":
		if len(b) < 10 || string(b[:3]) != "ID3" {
			return nil
		}
		size := 0
		for _, v := range b[6:10] {
			size = (size << 7) | int(v&127)
		}
		if size+10 > integer(m["length"]) || b[3] != 3 && b[3] != 4 {
			return nil
		}
		return int(b[3])
	case "plan":
		out := object{}
		edits := object{}
		for _, key := range []string{"title", "artist", "album", "lyrics"} {
			v, ok := c[key].(string)
			if !ok {
				continue
			}
			if strings.TrimSpace(v) == "" {
				if key == "lyrics" && v != "" {
					continue
				}
				v = ""
			}
			edits[strings.ToUpper(key)] = v
		}
		out["edits"] = edits
		if c["coverUri"] == "" {
			out["remove"] = true
		} else if len(b) > 0 {
			mime := tagMime(b)
			if mime == "" {
				return object{"error": fail("cover_failed", "封面数据格式无法识别，文件未更新。")}
			}
			out["remove"] = true
			out["mime"] = mime
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil {
				out["width"] = cfg.Width
				out["height"] = cfg.Height
			}
		}
		return out
	case "before":
		if (str(c, "coverRemoteUrl") != "" || str(c, "coverUri") != "") && m["cover"] != true {
			return fail("cover_failed", "封面数据不可用，文件未更新。")
		}
		return nil
	case "verify":
		actual := obj(m, "actual")
		if actual == nil {
			return fail("verify_failed", "无法回读音频标签，请重试。")
		}
		valid := !(c["coverUri"] == "" && m["hasCover"] == true) && m["matches"] == true
		for _, key := range []string{"title", "artist", "album", "lyrics"} {
			if c[key] != nil && str(c, key) != str(actual, key) {
				valid = false
			}
		}
		if !valid {
			return fail("verify_failed", "音频标签回读与所选结果不一致，未标记为已保存。")
		}
		return object{"ok": true}
	}
	return nil
}
