package contract

type AmllFailReason string

const (
	AmllFailReasonNoMatch AmllFailReason = "NO_MATCH"
	AmllFailReasonNetwork AmllFailReason = "NETWORK"
	AmllFailReasonParse   AmllFailReason = "PARSE"
	AmllFailReasonAborted AmllFailReason = "ABORTED"
)

// 匹配查询
type AmllMatchQuery struct {
	SongId              string   `json:"songId"`
	Title               string   `json:"title"`
	Artist              *string  `json:"artist" fallback:"null"`
	Album               *string  `json:"album" fallback:"null"`
	DurationSec         *float64 `json:"durationSec" fallback:"null"`
	BypassNegativeCache bool     `json:"bypassNegativeCache" fallback:"false"`
}

// 匹配失败原因
type OnlineLyricsFailReason string

const (
	OnlineLyricsFailReasonNoMatch OnlineLyricsFailReason = "NO_MATCH"
	OnlineLyricsFailReasonNetwork OnlineLyricsFailReason = "NETWORK"
	OnlineLyricsFailReasonParse   OnlineLyricsFailReason = "PARSE"
)

// ttml=amll；lrc=行级；yrc/qrc=平台逐字（AMLL lyric 解析器可解析）；wire 与 Web 一致
type OnlineLyricsFormat string

const (
	OnlineLyricsFormatTtml OnlineLyricsFormat = "TTML"
	OnlineLyricsFormatLrc  OnlineLyricsFormat = "LRC"
	OnlineLyricsFormatYrc  OnlineLyricsFormat = "YRC"
	OnlineLyricsFormatQrc  OnlineLyricsFormat = "QRC"
)

// 可插拔歌词源命中；translationText 为 timed LRC 译文（如网易 tlyric）
type OnlineLyricsProviderHit struct {
	Text            string             `json:"text"`
	Format          OnlineLyricsFormat `json:"format"`
	TranslationText *string            `json:"translationText" fallback:"null"`
}

// 在线歌词来源
type OnlineLyricsSource string

const (
	OnlineLyricsSourceAmll   OnlineLyricsSource = "AMLL"
	OnlineLyricsSourceKw     OnlineLyricsSource = "KW"
	OnlineLyricsSourceTx     OnlineLyricsSource = "TX"
	OnlineLyricsSourceWy     OnlineLyricsSource = "WY"
	OnlineLyricsSourceKg     OnlineLyricsSource = "KG"
	OnlineLyricsSourceMg     OnlineLyricsSource = "MG"
	OnlineLyricsSourceLrclib OnlineLyricsSource = "LRCLIB"
)
