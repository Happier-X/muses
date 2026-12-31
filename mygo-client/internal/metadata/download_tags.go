package metadata

import (
	"encoding/base64"
	"muses/mygo-client/internal/contract"
)

// 下载与刮削共用空字段、歌词和封面的处理规则。
func DownloadTagPlan(changes contract.ScrapeChanges, cover []byte) contract.TagPlan {
	prefix := base64.StdEncoding.EncodeToString(cover[:min(len(cover), 256<<10)])
	return as[contract.TagPlan](tagPlan(object{"cmd": "plan", "changes": as[object](changes), "prefix": prefix}))
}
