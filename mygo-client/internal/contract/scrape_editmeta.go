package contract

// 云端歌词来源平台（无 iTunes，有 LRCLIB）
type CloudLyricsPlatformId string

const (
	CloudLyricsPlatformIdAll    CloudLyricsPlatformId = "ALL"
	CloudLyricsPlatformIdWy     CloudLyricsPlatformId = "WY"
	CloudLyricsPlatformIdTx     CloudLyricsPlatformId = "TX"
	CloudLyricsPlatformIdKg     CloudLyricsPlatformId = "KG"
	CloudLyricsPlatformIdKw     CloudLyricsPlatformId = "KW"
	CloudLyricsPlatformIdMg     CloudLyricsPlatformId = "MG"
	CloudLyricsPlatformIdLrclib CloudLyricsPlatformId = "LRCLIB"
	CloudLyricsPlatformIdGd     CloudLyricsPlatformId = "GD"
	CloudLyricsPlatformIdLrcapi CloudLyricsPlatformId = "LRCAPI"
)

// 云端元信息来源平台（MusicTag 式选择）
type CloudPlatformId string

const (
	CloudPlatformIdAll         CloudPlatformId = "ALL"
	CloudPlatformIdWy          CloudPlatformId = "WY"
	CloudPlatformIdTx          CloudPlatformId = "TX"
	CloudPlatformIdKg          CloudPlatformId = "KG"
	CloudPlatformIdKw          CloudPlatformId = "KW"
	CloudPlatformIdMg          CloudPlatformId = "MG"
	CloudPlatformIdItunes      CloudPlatformId = "ITUNES"
	CloudPlatformIdGd          CloudPlatformId = "GD"
	CloudPlatformIdMusicbrainz CloudPlatformId = "MUSICBRAINZ"
	CloudPlatformIdLrcapi      CloudPlatformId = "LRCAPI"
)

// 编辑页云端查询：以当前表单/种子字段为关键词，强制搜索
type EditCloudMetaQuery struct {
	SongId      string   `json:"songId"`
	Title       string   `json:"title"`
	Artist      *string  `json:"artist" fallback:"null"`
	Album       *string  `json:"album" fallback:"null"`
	DurationSec *float64 `json:"durationSec" fallback:"null"`
}

type EditCoverCandidate struct {
	RemoteUrl string            `json:"remoteUrl"`
	Source    OnlineCoverSource `json:"source"`
}

// 云端搜索维度
type EditDimKey string

const (
	EditDimKeyText   EditDimKey = "TEXT"
	EditDimKeyCover  EditDimKey = "COVER"
	EditDimKeyLyrics EditDimKey = "LYRICS"
)

type EditDimStatus string

const (
	EditDimStatusOk      EditDimStatus = "OK"
	EditDimStatusNoMatch EditDimStatus = "NO_MATCH"
	EditDimStatusNetwork EditDimStatus = "NETWORK"
	EditDimStatusAborted EditDimStatus = "ABORTED"
)

// 歌词候选格式与来源 wire 值（features/lyrics/providers/types.ts 对齐）
type EditLyricsCandidate struct {
	Text            string  `json:"text"`
	Format          string  `json:"format"`
	Source          string  `json:"source"`
	TranslationText *string `json:"translationText" fallback:"null"`
}

// 单条歌词命中
type LyricsHit struct {
	Text            string  `json:"text"`
	Format          string  `json:"format"`
	TranslationText *string `json:"translationText" fallback:"null"`
}

type SourceDiagnosticStatus string

const (
	SourceDiagnosticStatusOk         SourceDiagnosticStatus = "OK"
	SourceDiagnosticStatusNoMatch    SourceDiagnosticStatus = "NO_MATCH"
	SourceDiagnosticStatusFailed     SourceDiagnosticStatus = "FAILED"
	SourceDiagnosticStatusUnverified SourceDiagnosticStatus = "UNVERIFIED"
)

// 不保存请求地址、原始响应或凭据。未验证的封面地址不能报告成功。
type SourceDiagnosticTarget struct {
	Source    string     `json:"source"`
	Dimension EditDimKey `json:"dimension"`
}
