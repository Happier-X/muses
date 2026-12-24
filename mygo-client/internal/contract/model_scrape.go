package contract

// 音频标签文件写入结果（Web WriteMetadataResult 对齐：ok=true 成功；失败带 code 便于文案，不抛异常）
type FileWriteResult struct {
	Ok      bool    `json:"ok"`
	Code    *string `json:"code" fallback:"null"`
	Message *string `json:"message" fallback:"null"`
}

// 歌词格式（SongItem.lyricsFormat = SongLyricsFormat 对齐）
type LyricsFormat string

const (
	LyricsFormatLrc  LyricsFormat = "LRC"
	LyricsFormatTtml LyricsFormat = "TTML"
	LyricsFormatYrc  LyricsFormat = "YRC"
	LyricsFormatQrc  LyricsFormat = "QRC"
)

// 歌词来源（library/types.ts LyricsSource 对齐；online 为历史遗留值，仅兼容存量）
type LyricsSource string

const (
	LyricsSourceEmbedded LyricsSource = "EMBEDDED"
	LyricsSourceSidecar  LyricsSource = "SIDECAR"
	LyricsSourceScrape   LyricsSource = "SCRAPE"
	LyricsSourceOnline   LyricsSource = "ONLINE"
)

// 匹配置信度：high=自动写库采纳门槛；low=仅进候选供刮削页人工选择
type MatchConfidence string

const (
	MatchConfidenceHigh MatchConfidence = "HIGH"
	MatchConfidenceLow  MatchConfidence = "LOW"
)

// 元数据字段来源标记（library/types.ts FieldSource 四值对齐）
type MetaFieldSource string

const (
	MetaFieldSourceEmbedded MetaFieldSource = "EMBEDDED"
	MetaFieldSourceScrape   MetaFieldSource = "SCRAPE"
	MetaFieldSourceManual   MetaFieldSource = "MANUAL"
	MetaFieldSourceCloud    MetaFieldSource = "CLOUD"
)

// 各字段的来源标记（Web 为 Partial<Record>，此处逐字段可空对齐）
type MetaSources struct {
	Title  *MetaFieldSource `json:"title" fallback:"null"`
	Artist *MetaFieldSource `json:"artist" fallback:"null"`
	Album  *MetaFieldSource `json:"album" fallback:"null"`
	Cover  *MetaFieldSource `json:"cover" fallback:"null"`
}

// 匹配失败原因
type OnlineTextMatchFailReason string

const (
	OnlineTextMatchFailReasonNoMatch   OnlineTextMatchFailReason = "NO_MATCH"
	OnlineTextMatchFailReasonNetwork   OnlineTextMatchFailReason = "NETWORK"
	OnlineTextMatchFailReasonNotNeeded OnlineTextMatchFailReason = "NOT_NEEDED"
)

// 在线文本元信息查询
type OnlineTextQuery struct {
	SongId      string       `json:"songId"`
	Title       string       `json:"title"`
	Path        *string      `json:"path" fallback:"null"`
	Artist      *string      `json:"artist" fallback:"null"`
	Album       *string      `json:"album" fallback:"null"`
	DurationSec *float64     `json:"durationSec" fallback:"null"`
	MetaSources *MetaSources `json:"metaSources" fallback:"null"`
}

// 在线文本元信息来源；wire 值与 Web 保持一致
type OnlineTextSource string

const (
	OnlineTextSourceKw          OnlineTextSource = "KW"
	OnlineTextSourceTx          OnlineTextSource = "TX"
	OnlineTextSourceWy          OnlineTextSource = "WY"
	OnlineTextSourceKg          OnlineTextSource = "KG"
	OnlineTextSourceMg          OnlineTextSource = "MG"
	OnlineTextSourceGd          OnlineTextSource = "GD"
	OnlineTextSourceItunes      OnlineTextSource = "ITUNES"
	OnlineTextSourceMusicbrainz OnlineTextSource = "MUSICBRAINZ"
)

// 单曲回滚条目
type RollbackEntry struct {
	SongId                string               `json:"songId"`
	SongBefore            RollbackSongSnapshot `json:"songBefore"`
	CreatedAt             string               `json:"createdAt"`
	ChangedFields         *[]string            `json:"changedFields" fallback:"null" unique:"true"`
	CoverWritten          bool                 `json:"coverWritten" fallback:"true"`
	FileSaved             bool                 `json:"fileSaved" fallback:"true"`
	CoverSnapshot         *string              `json:"coverSnapshot" fallback:"null"`
	FileSnapshotKnown     bool                 `json:"fileSnapshotKnown" fallback:"false"`
	CoverSnapshotRequired bool                 `json:"coverSnapshotRequired" fallback:"false"`
}

// 回滚 journal 持久化 snapshot（version=1，上限 200 条由存储层保证）
type RollbackJournal struct {
	Version   int32           `json:"version"`
	JournalId string          `json:"journalId"`
	Entries   []RollbackEntry `json:"entries"`
}

// 回滚快照中的歌曲旧值（RollbackEntry.songBefore，Pick<SongItem,...> 对齐）
type RollbackSongSnapshot struct {
	Title        string        `json:"title"`
	Artist       *string       `json:"artist"`
	Album        *string       `json:"album"`
	CoverUri     *string       `json:"coverUri"`
	Lyrics       *string       `json:"lyrics"`
	LyricsFormat *LyricsFormat `json:"lyricsFormat"`
	LyricsSource *LyricsSource `json:"lyricsSource"`
	MetaSources  *MetaSources  `json:"metaSources"`
}

// 刮削候选：歌曲 + 待选变更（matcher.ts ScrapeCandidate 对齐；song 快照供历史/写回用）
type ScrapeCandidate struct {
	SongId               string  `json:"songId"`
	Song                 Song    `json:"song"`
	ExpectedFileRevision *string `json:"expectedFileRevision" fallback:"null"`
}

// 写回变更集合（undefined 字段表示不修改该字段；空串语义按 Web：清空）
type ScrapeChanges struct {
	Title          *string       `json:"title" fallback:"null"`
	Artist         *string       `json:"artist" fallback:"null"`
	Album          *string       `json:"album" fallback:"null"`
	CoverUri       *string       `json:"coverUri" fallback:"null"`
	CoverRemoteUrl *string       `json:"coverRemoteUrl" fallback:"null"`
	Lyrics         *string       `json:"lyrics" fallback:"null"`
	LyricsFormat   *LyricsFormat `json:"lyricsFormat" fallback:"null"`
}

// * 刮削历史条目：自带歌名快照，删歌后仍可展示。  滚动上限 200 条由存储层保证。
type ScrapeHistoryEntry struct {
	Id            string          `json:"id"`
	JournalId     string          `json:"journalId"`
	SongId        string          `json:"songId"`
	SongTitle     string          `json:"songTitle"`
	SongArtist    *string         `json:"songArtist" fallback:"null"`
	At            string          `json:"at"`
	Status        WritebackStatus `json:"status"`
	FailureReason *string         `json:"failureReason" fallback:"null"`
	ChangedFields []string        `json:"changedFields"`
}

// 历史持久化 snapshot（version=1）
type ScrapeHistorySnapshot struct {
	Version int32                `json:"version"`
	Entries []ScrapeHistoryEntry `json:"entries"`
}

type ScrapeQueueItem struct {
	SongId  string `json:"songId"`
	AddedAt string `json:"addedAt"`
}

// 队列持久化 snapshot（version=1；入队幂等、懒清理由存储层保证）
type ScrapeQueueSnapshot struct {
	Version int32             `json:"version"`
	Items   []ScrapeQueueItem `json:"items"`
}

// 单源命中的文本元信息
type TextMetaHit struct {
	Title       *string          `json:"title" fallback:"null"`
	Artist      *string          `json:"artist" fallback:"null"`
	Album       *string          `json:"album" fallback:"null"`
	Source      OnlineTextSource `json:"source"`
	DurationSec *float64         `json:"durationSec" fallback:"null"`
	RecordingId *string          `json:"recordingId" fallback:"null"`
	ReleaseId   *string          `json:"releaseId" fallback:"null"`
	CandidateId *string          `json:"candidateId" fallback:"null"`
	VersionInfo *string          `json:"versionInfo" fallback:"null"`
}

// 批量写回的单曲结果（逐行返回，互不影响）
type WritebackResult struct {
	SongId         string          `json:"songId"`
	Status         WritebackStatus `json:"status"`
	FileResult     FileWriteResult `json:"fileResult"`
	LibraryUpdated bool            `json:"libraryUpdated"`
	CoverSkipped   bool            `json:"coverSkipped" fallback:"false"`
	Error          *string         `json:"error" fallback:"null"`
}

// 写回状态：success=文件与库均成功；file-failed=文件未保存，曲库保留原值；failed=整体异常。
type WritebackStatus string

const (
	WritebackStatusSuccess    WritebackStatus = "SUCCESS"
	WritebackStatusFileFailed WritebackStatus = "FILE_FAILED"
	WritebackStatusFailed     WritebackStatus = "FAILED"
)
