package contract

// 封面匹配失败原因；wire 值对齐 Web 字符串（types.ts OnlineCoverMatchFail）
type OnlineCoverMatchFailReason string

const (
	OnlineCoverMatchFailReasonNoMatch OnlineCoverMatchFailReason = "NO_MATCH"
	OnlineCoverMatchFailReasonNetwork OnlineCoverMatchFailReason = "NETWORK"
	OnlineCoverMatchFailReasonAborted OnlineCoverMatchFailReason = "ABORTED"
)

// 在线封面匹配查询（types.ts OnlineCoverQuery）
type OnlineCoverQuery struct {
	SongId string  `json:"songId"`
	Title  string  `json:"title"`
	Artist *string `json:"artist" fallback:"null"`
	Album  *string `json:"album" fallback:"null"`
}

// 在线封面来源；wire 值与 Web 保持一致（types.ts OnlineCoverSource）
type OnlineCoverSource string

const (
	OnlineCoverSourceItunes      OnlineCoverSource = "ITUNES"
	OnlineCoverSourceKw          OnlineCoverSource = "KW"
	OnlineCoverSourceMg          OnlineCoverSource = "MG"
	OnlineCoverSourceKg          OnlineCoverSource = "KG"
	OnlineCoverSourceTx          OnlineCoverSource = "TX"
	OnlineCoverSourceWy          OnlineCoverSource = "WY"
	OnlineCoverSourceGd          OnlineCoverSource = "GD"
	OnlineCoverSourceMusicbrainz OnlineCoverSource = "MUSICBRAINZ"
	OnlineCoverSourceLrcapi      OnlineCoverSource = "LRCAPI"
)
