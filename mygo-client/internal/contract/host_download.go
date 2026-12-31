package contract

type DownloadTargetKind string
type DownloadStatus string

// 下载页直接读取，安卓通知使用构建时由同一份定义生成的枚举属性。
var downloadStates = map[DownloadStatus]struct {
	label  string
	active bool
}{
	"WAITING":        {"待下载", false},
	"PREPARING":      {"准备下载", true},
	"DOWNLOADING":    {"下载中", true},
	"METADATA":       {"保存歌曲信息", true},
	"SAVING":         {"保存中", true},
	"UPLOADING":      {"上传中", true},
	"PENDING_UPLOAD": {"本地已保存，待上传", false},
	"PAUSED":         {"已暂停", false},
	"FAILED":         {"下载失败", false},
	"COMPLETED":      {"已完成", false},
}

func (s DownloadStatus) Active() bool  { return downloadStates[s].active }
func (s DownloadStatus) Label() string { return downloadStates[s].label }

type DownloadTrack struct {
	Id         string  `json:"id"`
	SourceId   string  `json:"sourceId"`
	Reference  string  `json:"reference"`
	Title      string  `json:"title"`
	Artist     *string `json:"artist" fallback:"null"`
	Album      *string `json:"album" fallback:"null"`
	DurationMs int64   `json:"durationMs" fallback:"0"`
	CoverUri   *string `json:"coverUri" fallback:"null"`
	Lyrics     *string `json:"lyrics" fallback:"null"`
}

type DownloadTarget struct {
	Kind      DownloadTargetKind `json:"kind" fallback:"DownloadTargetKind.DEVICE"`
	SourceId  *string            `json:"sourceId" fallback:"null"`
	Directory string             `json:"directory" fallback:"\"\""`
	Label     string             `json:"label" fallback:"\"设备下载目录\""`
}

type DownloadTask struct {
	Id                 string          `json:"id"`
	Track              DownloadTrack   `json:"track"`
	Quality            string          `json:"quality" fallback:"\"320k\""`
	Target             *DownloadTarget `json:"target" fallback:"null"`
	Status             DownloadStatus  `json:"status" fallback:"DownloadStatus.WAITING"`
	DownloadedBytes    int64           `json:"downloadedBytes" fallback:"0"`
	TotalBytes         *int64          `json:"totalBytes" fallback:"null"`
	TransferredBytes   int64           `json:"transferredBytes" fallback:"0"`
	TransferTotalBytes *int64          `json:"transferTotalBytes" fallback:"null"`
	RequestedQuality   *string         `json:"requestedQuality" fallback:"null"`
	ActualQualityLabel *string         `json:"actualQualityLabel" fallback:"null"`
	QualityWarning     *string         `json:"qualityWarning" fallback:"null"`
	Error              *string         `json:"error" fallback:"null"`
	Warnings           []string        `json:"warnings" fallback:"emptyList()"`
	SavedLocation      *string         `json:"savedLocation" fallback:"null"`
	ResumeValidator    *string         `json:"resumeValidator" fallback:"null"`
	FailureStage       *DownloadStatus `json:"failureStage" fallback:"null"`
	SkippedExisting    bool            `json:"skippedExisting" fallback:"false"`
	TransferMessage    *string         `json:"transferMessage" fallback:"null"`
	LocalAudioPath     *string         `json:"localAudioPath" fallback:"null"`
	LocalAudioHash     *string         `json:"localAudioHash" fallback:"null"`
	LocalLyrics        *string         `json:"localLyrics" fallback:"null"`
}

type FavoriteBatch struct {
	Queue    []string          `json:"queue"`
	Selected []string          `json:"selected" unique:"true"`
	Add      []string          `json:"add"`
	Remove   []string          `json:"remove" unique:"true"`
	Resume   map[string]string `json:"resume"`
}

// 调度顺序使用独立数组，不能依赖序列化后映射的键顺序。
type QueueChanges struct {
	Accepted []string              `json:"accepted"`
	Patches  map[string]QueuePatch `json:"patches"`
}

// 传输只能更新对应阶段的进度字段。清空字段和保留原值是两种操作。
type TransferPatch struct {
	Phase                DownloadStatus `json:"phase"`
	DownloadedBytes      *int64         `json:"downloadedBytes,omitempty" fallback:"null"`
	TotalBytes           *int64         `json:"totalBytes,omitempty" fallback:"null"`
	ClearTotalBytes      bool           `json:"clearTotalBytes,omitempty" fallback:"false"`
	ResumeValidator      *string        `json:"resumeValidator,omitempty" fallback:"null"`
	ClearResumeValidator bool           `json:"clearResumeValidator,omitempty" fallback:"false"`
	TransferredBytes     *int64         `json:"transferredBytes,omitempty" fallback:"null"`
	TransferMessage      *string        `json:"transferMessage,omitempty" fallback:"null"`
	ClearTransferMessage bool           `json:"clearTransferMessage,omitempty" fallback:"false"`
}

type QueuePatch struct {
	Status     *DownloadStatus `json:"status" fallback:"null"`
	Error      *string         `json:"error" fallback:"null"`
	Target     *DownloadTarget `json:"target" fallback:"null"`
	Quality    *string         `json:"quality" fallback:"null"`
	ClearError bool            `json:"clearError" fallback:"false"`
}

type QueueBookmark struct {
	Track TrackKey `json:"track"`
	Liked bool     `json:"liked"`
}

type QueueAddition struct {
	Id      string `json:"id"`
	Source  int32  `json:"source"`
	Quality string `json:"quality"`
}

type FavoriteEdit struct {
	Keep     []int32           `json:"keep"`
	Add      []QueueAddition   `json:"add"`
	Accepted map[string]string `json:"accepted"`
}

type TrackKey struct {
	Id     string  `json:"id"`
	Title  string  `json:"title"`
	Artist *string `json:"artist" fallback:"null"`
}

// DownloadLookup 只投影检查重复、导出和报告失败需要的字段，不能用于写回队列。
type DownloadLookup struct {
	Id             string          `json:"id"`
	Track          TrackKey        `json:"track"`
	Quality        string          `json:"quality" fallback:"\"320k\""`
	Target         *DownloadTarget `json:"target" fallback:"null"`
	Status         DownloadStatus  `json:"status" fallback:"DownloadStatus.WAITING"`
	SavedLocation  *string         `json:"savedLocation" fallback:"null"`
	LocalAudioPath *string         `json:"localAudioPath" fallback:"null"`
	LocalAudioHash *string         `json:"localAudioHash" fallback:"null"`
}

type QueueRow struct {
	Id     string         `json:"id"`
	Status DownloadStatus `json:"status"`
	Local  bool           `json:"local"`
	Kind   *string        `json:"kind"`
	Track  TrackKey       `json:"track"`
}

type FavoriteSelection struct {
	Track DownloadTrack `json:"track"`
	Liked bool          `json:"liked"`
}

type FavoriteCommit struct {
	Committed bool    `json:"committed"`
	Keep      []int32 `json:"keep,omitempty" fallback:"emptyList()"`
	Liked     bool    `json:"liked,omitempty" fallback:"false"`
}

type DownloadCommit struct {
	Message string `json:"message"`
	Index   *int32 `json:"index,omitempty" fallback:"null"`
}

type QueueTransition struct {
	Cmd       string             `json:"cmd"`
	Id        *string            `json:"id"`
	Ids       []string           `json:"ids"`
	Expected  *map[string]string `json:"expected"`
	Target    *DownloadTarget    `json:"target"`
	Quality   *string            `json:"quality"`
	StopToken *string            `json:"stopToken,omitempty" fallback:"null"`
}

type QueueResult struct {
	Launch    bool     `json:"launch" fallback:"false"`
	Legacy    bool     `json:"legacy"`
	Changed   bool     `json:"changed"`
	Accepted  []string `json:"accepted"`
	StopToken *string  `json:"stopToken,omitempty" fallback:"null"`
}

type FavoriteQueueResult struct {
	Changed  bool               `json:"changed"`
	Accepted *map[string]string `json:"accepted" fallback:"null"`
}
