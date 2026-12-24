package contract

// * 冷启动播放会话（session.ts PlaybackSession）：当前曲 + 进度。
type PlaybackSessionInfo struct {
	CurrentSongId string `json:"currentSongId"`
	PositionMs    int64  `json:"positionMs" fallback:"0"`
}

// * 播放器配置（queue.ts PlayerConfig）。  默认值对齐 defaultConfig()：all / false。
type PlayerConfig struct {
	RepeatMode     RepeatMode `json:"repeatMode" fallback:"RepeatMode.ALL"`
	ShuffleEnabled bool       `json:"shuffleEnabled" fallback:"false"`
}

// 队列条目：仅存 songId，恢复时按曲库解析完整歌曲（queue.ts QueueItem）
type QueueItem struct {
	SongId string `json:"songId"`
}

// * 队列快照（queue.ts QueueData）：  items=当前生效序列；originalOrder=未洗牌原始序；shuffleOrder=洗牌序（未启用为 null）。
type QueueSnapshotData struct {
	Items         []QueueItem  `json:"items" fallback:"empty"`
	OriginalOrder []QueueItem  `json:"originalOrder" fallback:"empty"`
	ShuffleOrder  *[]QueueItem `json:"shuffleOrder" fallback:"null"`
}

type RecentOnlineTrack struct {
	SourceId   string  `json:"sourceId"`
	Path       string  `json:"path"`
	Artist     *string `json:"artist" fallback:"null"`
	Album      *string `json:"album" fallback:"null"`
	DurationMs int64   `json:"durationMs" fallback:"0"`
}

// * 最近播放条目：同曲去重置顶，仅保留最近半年的记录；  曲库歌曲按 songId 解析；在线歌曲额外保存引用，以便应用重启后再次播放。
type RecentPlayEntry struct {
	SongId      string             `json:"songId"`
	Title       string             `json:"title"`
	Subtitle    string             `json:"subtitle"`
	CoverUri    *string            `json:"coverUri" fallback:"null"`
	PlayedAt    int64              `json:"playedAt"`
	OnlineTrack *RecentOnlineTrack `json:"onlineTrack" fallback:"null"`
}

// 循环模式（queue.ts RepeatMode）；wire 值与 Web 一致
type RepeatMode string

const (
	RepeatModeOne RepeatMode = "ONE"
	RepeatModeAll RepeatMode = "ALL"
)
