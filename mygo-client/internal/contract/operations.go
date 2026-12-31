package contract

import "bytes"

const CoverLimit = 8 << 20

// 刮削和下载都先排除伪装成图片的错误页。
func HasCoverHeader(data []byte) bool {
	for _, prefix := range []string{"\xff\xd8\xff", "\x89PNG\r\n\x1a\n", "GIF8", "BM"} {
		if bytes.HasPrefix(data, []byte(prefix)) {
			return true
		}
	}
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

type ApplyResult struct {
	JournalId string            `json:"journalId"`
	Results   []WritebackResult `json:"results"`
}

type CoverRequest struct {
	Requested bool   `json:"requested"`
	Location  string `json:"location"`
	Network   bool   `json:"network"`
	Local     bool   `json:"local"`
}

type RestorePlan struct {
	Changes ScrapeChanges `json:"changes"`
	Song    Song          `json:"song"`
	Key     *string       `json:"key" fallback:"null"`
}

type JournalConfirmation struct {
	Index   int32 `json:"index"`
	Written *bool `json:"written" fallback:"null"`
}

type FileWriteOutcome struct {
	Result       FileWriteResult `json:"result"`
	CoverWritten bool            `json:"coverWritten"`
}

type HistoryPreview struct {
	JournalId       string               `json:"journalId"`
	Entry           RollbackEntry        `json:"entry"`
	Current         Song                 `json:"current"`
	Revision        *string              `json:"revision"`
	CurrentValues   RollbackSongSnapshot `json:"currentValues"`
	CoverPreviewUri *string              `json:"coverPreviewUri"`
}

type RevertResult struct {
	Reverted    int32 `json:"reverted"`
	Failed      int32 `json:"failed" fallback:"0"`
	Unconfirmed int32 `json:"unconfirmed" fallback:"0"`
}

type SearchPorts struct {
	Targets []SourceDiagnosticTarget `json:"targets"`
	Limit   int32                    `json:"limit"`
	Text    []int32                  `json:"text"`
	Cover   []int32                  `json:"cover"`
	Lyrics  []int32                  `json:"lyrics"`
}

type TagPlan struct {
	Edits  map[string]string `json:"edits" fallback:"emptyMap()"`
	Remove bool              `json:"remove" fallback:"false"`
	Mime   *string           `json:"mime" fallback:"null"`
	Width  int32             `json:"width" fallback:"0"`
	Height int32             `json:"height" fallback:"0"`
	Error  *FileWriteResult  `json:"error" fallback:"null"`
}

type ReviewInput struct {
	Keyword ReviewKeyword       `json:"keyword"`
	Sources ScrapeSearchSources `json:"sources"`
}

type ReviewStep struct {
	Items []string `json:"items"`
	Next  *string  `json:"next" fallback:"null"`
}

type MatchProgress struct {
	Outcome  string            `json:"outcome" fallback:"\"\""`
	Retained []int32           `json:"retained" fallback:"emptyList()"`
	Failed   []string          `json:"failed"`
	Missing  []string          `json:"missing"`
	Message  *string           `json:"message" fallback:"null"`
	Item     *PreviewCandidate `json:"item" fallback:"null"`
	Remove   bool              `json:"remove" fallback:"false"`
	Saved    []string          `json:"saved" fallback:"emptySet()" unique:"true"`
}

type UploadOutcome struct {
	Tasks   *[]PendingScrapeUpload `json:"tasks" fallback:"null"`
	Copy    *string                `json:"copy" fallback:"null"`
	Problem *string                `json:"problem" fallback:"null"`
}

type HistoryRow struct {
	Index     int32   `json:"index"`
	Confirmed []int32 `json:"confirmed"`
}

type WriteBatch struct {
	Journal   string  `json:"journal"`
	Snapshots []int32 `json:"snapshots"`
	Local     []int32 `json:"local"`
	Remote    []int32 `json:"remote"`
	Parallel  int32   `json:"parallel"`
}
type RestoreSummary struct {
	Remaining []int32      `json:"remaining"`
	Result    RevertResult `json:"result"`
}
type WritableTags struct {
	Changes ScrapeChanges `json:"changes"`
	Written bool          `json:"written"`
	Embed   bool          `json:"embed"`
}

type MatchRequest struct {
	Text  OnlineTextQuery  `json:"text"`
	Cover OnlineCoverQuery `json:"cover"`
}
type BatchStatus struct {
	Label   string   `json:"label"`
	Count   int32    `json:"count"`
	Current int32    `json:"current"`
	Failed  []string `json:"failed"`
	Message *string  `json:"message"`
}
type UndoDecision struct {
	Error   *string `json:"error" fallback:"null"`
	Queue   bool    `json:"queue" fallback:"false"`
	Refresh bool    `json:"refresh"`
}

type ReviewOutcome struct {
	Error        *string        `json:"error" fallback:"null"`
	Expired      bool           `json:"expired" fallback:"false"`
	Changes      *ScrapeChanges `json:"changes" fallback:"null"`
	CoverSkipped bool           `json:"coverSkipped" fallback:"false"`
}
type ReviewResponse struct {
	Error    *string                  `json:"error" fallback:"null"`
	Sequence int32                    `json:"sequence" fallback:"0"`
	Review   *ScrapeReviewStateReview `json:"review" fallback:"null"`
	Failures bool                     `json:"failures" fallback:"false"`
	Decision *AiScrapeDecision        `json:"decision" fallback:"null"`
	Keyword  *ReviewKeyword           `json:"keyword" fallback:"null"`
	Next     *ScrapeReviewStateReview `json:"next" fallback:"null"`
	Source   int32                    `json:"source" fallback:"0"`
}
type ReviewNavigation struct {
	Queue []string `json:"queue"`
	Next  *string  `json:"next" fallback:"null"`
}

type DownloadAttempt struct {
	Resume          bool                  `json:"Resume,omitempty" fallback:"false"`
	Fetched         []string              `json:"Fetched,omitempty" fallback:"emptyList()"`
	Current         string                `json:"Current,omitempty" fallback:"\"\""`
	Actual          *string               `json:"Actual,omitempty" fallback:"null"`
	BackupIndex     int32                 `json:"BackupIndex,omitempty" fallback:"0"`
	BackupLevel     *string               `json:"BackupLevel,omitempty" fallback:"null"`
	BackupExt       string                `json:"BackupExt,omitempty" fallback:"\"\""`
	PreferTruncated bool                  `json:"PreferTruncated,omitempty" fallback:"false"`
	KeepError       bool                  `json:"KeepError,omitempty" fallback:"false"`
	RejectUrl       bool                  `json:"RejectUrl,omitempty" fallback:"false"`
	Levels          []string              `json:"Levels"`
	Multi           bool                  `json:"Multi"`
	Started         bool                  `json:"Started"`
	HasBackup       bool                  `json:"HasBackup"`
	Save            bool                  `json:"Save"`
	Reset           bool                  `json:"Reset"`
	Level           int32                 `json:"Level"`
	Index           int32                 `json:"Index"`
	Count           int32                 `json:"Count"`
	Retry           int32                 `json:"Retry"`
	Best            *DownloadAudioQuality `json:"Best"`
	Candidates      []int32               `json:"Candidates,omitempty" fallback:"emptyList()"`
	Next            string                `json:"Next"`
	Reason          string                `json:"Reason"`
}
type DownloadAction struct {
	Operation string            `json:"operation" fallback:"\"\""`
	Error     *string           `json:"error" fallback:"null"`
	Id        string            `json:"id" fallback:"\"\""`
	Tasks     map[string]string `json:"tasks" fallback:"emptyMap()"`
	Favorites *FavoriteBatch    `json:"favorites" fallback:"null"`
	Ids       []string          `json:"ids" fallback:"emptyList()"`
	Target    *string           `json:"target" fallback:"null"`
	Quality   *string           `json:"quality" fallback:"null"`
	Proceed   bool              `json:"proceed" fallback:"false"`
	Failure   string            `json:"failure" fallback:"\"\""`
}

type DesktopLyricsSnapshot struct {
	SongId   *string         `json:"songId" fallback:"null"`
	Title    string          `json:"title" fallback:"\"\""`
	Artist   *string         `json:"artist" fallback:"null"`
	Document *LyricsDocument `json:"document" fallback:"null"`
	Raw      *string         `json:"raw" fallback:"null"`
	Format   *string         `json:"format" fallback:"null"`
}
type TagCachePlan struct {
	Name   *string `json:"name" fallback:"null"`
	End    *int64  `json:"end" fallback:"null"`
	Hit    bool    `json:"hit" fallback:"false"`
	Expand bool    `json:"expand" fallback:"false"`
}
type UploadParams struct {
	Authorization string `json:"authorization"`
	Name          string `json:"name"`
	Recover       bool   `json:"recover"`
	ConfirmMS     int64  `json:"confirmMS"`
	CommitMS      int64  `json:"commitMS"`
}

type MediaTitle struct {
	Title  *string `json:"title" fallback:"null"`
	Artist *string `json:"artist" fallback:"null"`
	Label  *string `json:"label" fallback:"null"`
}
type MediaButton struct {
	Command  string `json:"command"`
	Selected bool   `json:"selected"`
	Label    string `json:"label"`
	Enabled  bool   `json:"enabled"`
}
type MediaToggle struct {
	Cmd     string  `json:"cmd"`
	Message *string `json:"message" fallback:"null"`
	Value   bool    `json:"value" fallback:"false"`
}
type PlaybackFailure struct {
	Detail  string  `json:"detail"`
	Warning *string `json:"warning" fallback:"null"`
}
type ProviderPermit struct {
	Key      string `json:"key"`
	Interval int64  `json:"interval"`
}
type HttpDecision struct {
	Auth    bool    `json:"auth" fallback:"false"`
	Error   *string `json:"error" fallback:"null"`
	Etag    *string `json:"etag" fallback:"null"`
	Success bool    `json:"success" fallback:"false"`
	Limited bool    `json:"limited" fallback:"false"`
	Wait    *int64  `json:"wait" fallback:"null"`
}
type TransportProfile struct {
	Direct  bool  `json:"direct"`
	Limited bool  `json:"limited"`
	Connect int64 `json:"connect"`
	Read    int64 `json:"read"`
	Write   int64 `json:"write"`
}
type ScanRequest struct {
	Columns   []string `json:"columns" fallback:"emptyList()"`
	Selection *string  `json:"selection" fallback:"null"`
	Timeout   int64    `json:"timeout" fallback:"0L"`
}
type ScanFields struct {
	Fields map[string]string `json:"fields"`
	Names  []string          `json:"names"`
}
type ScrapeSelectionBatch struct {
	Indices []int32  `json:"indices"`
	IDs     []string `json:"ids"`
}
type ScrapeAction struct {
	ID      *string                `json:"id" fallback:"null"`
	Journal *string                `json:"journal" fallback:"null"`
	Steps   []string               `json:"steps" fallback:"emptyList()"`
	Cmd     *string                `json:"cmd" fallback:"null"`
	Error   *string                `json:"error" fallback:"null"`
	Batches []ScrapeSelectionBatch `json:"batches" fallback:"emptyList()"`
	Order   []int32                `json:"order" fallback:"emptyList()"`
	Index   int32                  `json:"index" fallback:"-1"`
}
type DownloadMetadata struct {
	Tags      ScrapeChanges `json:"tags"`
	Art       DownloadArt   `json:"art"`
	HasLyrics bool          `json:"hasLyrics"`
}
type UploadDestination struct {
	Directory *string `json:"directory" fallback:"null"`
	Error     *string `json:"error" fallback:"null"`
}
type QueueChange struct {
	Count int32             `json:"count"`
	Items []ScrapeQueueItem `json:"items"`
	Save  *JsonObject       `json:"save" fallback:"null"`
}

type PlayerAction struct {
	Effects  []PlayerEffect `json:"effects" fallback:"emptyList()"`
	Cmd      *string        `json:"cmd" fallback:"null"`
	Error    *string        `json:"error" fallback:"null"`
	Index    *int32         `json:"index" fallback:"null"`
	Mode     int32          `json:"mode" fallback:"0"`
	Position int64          `json:"position" fallback:"0L"`
	Online   bool           `json:"online" fallback:"false"`
	Removed  []string       `json:"removed" fallback:"emptyList()"`
	Saved    bool           `json:"saved" fallback:"false"`
	SongId   *string        `json:"songId" fallback:"null"`
	Ordered  []string       `json:"ordered" fallback:"emptyList()"`
	Shuffle  *bool          `json:"shuffle" fallback:"null"`
	Source   *string        `json:"source" fallback:"null"`
}
type PlayerTrack struct {
	Id     string  `json:"id"`
	Title  *string `json:"title" fallback:"null"`
	Artist *string `json:"artist" fallback:"null"`
	Album  *string `json:"album" fallback:"null"`
}
type PlayerState struct {
	SongId          *string      `json:"songId" fallback:"null"`
	Song            *PlayerTrack `json:"song" fallback:"null"`
	SourceNotice    string       `json:"sourceNotice"`
	HistoryRevision int64        `json:"historyRevision"`
	Queue           []string     `json:"queue"`
	QueueRevision   int64        `json:"queueRevision"`
	ShuffleEnabled  bool         `json:"shuffleEnabled"`
	RepeatMode      string       `json:"repeatMode"`
	IsPlaying       bool         `json:"isPlaying"`
	IsBuffering     bool         `json:"isBuffering"`
	PositionMs      int64        `json:"positionMs"`
	DurationMs      int64        `json:"durationMs"`
	PlaybackError   *string      `json:"playbackError" fallback:"null"`
}
type RecoveryInput struct {
	Indices   *[]int32 `json:"Indices"`
	ErrorCode int32    `json:"ErrorCode"`
	Title     *string  `json:"Title"`
	URI       *string  `json:"URI"`
	Host      *string  `json:"Host"`
	Code      string   `json:"Code"`
	Source    *string  `json:"Source" fallback:"null"`
	HTTP      *int32   `json:"HTTP" fallback:"null"`
	Current   *string  `json:"Current" fallback:"null"`
	Index     int32    `json:"Index"`
	Queue     []string `json:"Queue"`
}
type RecoveryDecision struct {
	Report  PlaybackFailure `json:"Report"`
	Visible *string         `json:"Visible" fallback:"null"`
	Message string          `json:"Message"`
	Next    int32           `json:"Next"`
	Stop    bool            `json:"Stop"`
}
type RouteDecision struct {
	Command *string `json:"command" fallback:"null"`
	Error   *string `json:"error" fallback:"null"`
}

type UploadStep struct {
	Next    *string `json:"next" fallback:"null"`
	Problem *string `json:"problem" fallback:"null"`
	Timeout int64   `json:"timeout" fallback:"0L"`
}
type UpdateStep struct {
	Wait    *bool       `json:"wait" fallback:"null"`
	Status  *string     `json:"status" fallback:"null"`
	Url     *string     `json:"url" fallback:"null"`
	Script  *string     `json:"script" fallback:"null"`
	Plan    *HttpPlan   `json:"plan" fallback:"null"`
	Cursor  *JsonObject `json:"cursor" fallback:"null"`
	Refresh bool        `json:"refresh" fallback:"false"`
	Ok      bool        `json:"ok" fallback:"false"`
}
type LyricDecision struct {
	Timeout int64   `json:"timeout"`
	Publish *string `json:"publish" fallback:"null"`
	Match   bool    `json:"match" fallback:"false"`
	Done    bool    `json:"done" fallback:"false"`
}
type SyncAccount struct {
	Reset bool `json:"reset"`
}
type SyncApply struct {
	Key     string    `json:"key"`
	Keys    *[]string `json:"keys" fallback:"null"`
	Scripts *[]string `json:"scripts" fallback:"null"`
}
type RouteGroup struct {
	Quality  *string `json:"quality" fallback:"null"`
	Attempts []int32 `json:"attempts"`
}
type RoutePlan struct {
	Groups   []RouteGroup `json:"groups"`
	Failures []string     `json:"failures"`
}
type RouteSource struct {
	Name        string               `json:"name"`
	Error       *string              `json:"error" fallback:"null"`
	Declaration *LxSourceDeclaration `json:"declaration" fallback:"null"`
}
type ScriptRow struct {
	Id        string                `json:"id"`
	Error     *string               `json:"error" fallback:"null"`
	Platforms []string              `json:"platforms"`
	Sources   []LxSourceDeclaration `json:"sources"`
}
type ScriptInvocation struct {
	Script *string `json:"script" fallback:"null"`
	Error  *string `json:"error" fallback:"null"`
}
type ScriptDecision struct {
	Name    string  `json:"name"`
	Enabled bool    `json:"enabled"`
	Failure *string `json:"failure" fallback:"null"`
}
type DownloadChange struct {
	Task        DownloadTask `json:"task"`
	ClearLyrics bool         `json:"clearLyrics"`
	UseEmbedded bool         `json:"useEmbedded"`
}
type QueueScheduleStep struct {
	Task      *DownloadTask `json:"task" fallback:"null"`
	FileId    *string       `json:"fileId" fallback:"null"`
	Scheduled []string      `json:"scheduled,omitempty" fallback:"emptyList()"`
	Cancel    bool          `json:"cancel" fallback:"false"`
	Launch    bool          `json:"launch" fallback:"false"`
	Stop      bool          `json:"stop" fallback:"false"`
}
type UploadSummary struct {
	Id       string  `json:"id"`
	Title    string  `json:"title"`
	Error    *string `json:"error" fallback:"null"`
	SourceId string  `json:"sourceId"`
}
type MetadataPolicy struct {
	Script int64 `json:"script"`
	Match  int64 `json:"match"`
	Cover  int64 `json:"cover"`
	Limit  int32 `json:"limit"`
}
type DownloadEmbedResult struct {
	Hash  string `json:"hash"`
	Cover bool   `json:"cover"`
}
type DownloadLyricPlan struct {
	Lyrics *string `json:"lyrics" fallback:"null"`
	Match  bool    `json:"match"`
}
type DownloadArt struct {
	Urls  []string `json:"urls"`
	Local *string  `json:"local"`
}
type QueueStart struct {
	Index    int32 `json:"index"`
	Position int64 `json:"position"`
}
type PlaySelection struct {
	Action string `json:"action"`

	Index     int32   `json:"index"`
	Append    bool    `json:"append"`
	Additions []int32 `json:"additions"`
	Online    bool    `json:"online"`
}
type DisplayMetadata struct {
	Title    *string `json:"title" fallback:"null"`
	Artist   *string `json:"artist" fallback:"null"`
	Album    *string `json:"album" fallback:"null"`
	CoverUri *string `json:"coverUri" fallback:"null"`
}

type ReviewDraft struct {
	Doc          JsonObject          `json:"doc"`
	Title        *string             `json:"title" fallback:"null"`
	FileRevision *string             `json:"fileRevision" fallback:"null"`
	Baseline     string              `json:"baseline"`
	SongId       string              `json:"songId"`
	Keyword      ReviewKeyword       `json:"keyword"`
	Sources      ScrapeSearchSources `json:"sources"`
}

type DownloadPreparation struct {
	BaseName   string           `json:"baseName" fallback:"\"\""`
	Attempt    *DownloadAttempt `json:"attempt" fallback:"null"`
	ExpectedMs int64            `json:"expectedMs"`
	Cached     bool             `json:"cached"`
	Rate       bool             `json:"rate"`
	Warnings   []string         `json:"warnings"`
	Ref        *OnlineTrackRef  `json:"ref" fallback:"null"`
	Error      *string          `json:"error" fallback:"null"`
}
type CacheResult struct {
	Hash    *string `json:"hash" fallback:"null"`
	Error   *string `json:"error" fallback:"null"`
	Warning *string `json:"warning" fallback:"null"`
}
type TransferDestination struct {
	Target  DownloadTarget `json:"target"`
	Upload  bool           `json:"upload"`
	Recover bool           `json:"recover"`
	Warning *string        `json:"warning" fallback:"null"`
}
type DownloadCause struct {
	Type    string   `json:"type"`
	Message *string  `json:"message" fallback:"null"`
	Classes []string `json:"classes"`
	Frames  []string `json:"frames"`
}
type DownloadFailure struct {
	Message string `json:"message"`
	Detail  string `json:"detail"`
}
type TransferDecision struct {
	Patch       *TransferPatch `json:"patch,omitempty" fallback:"null"`
	Expired     bool           `json:"expired" fallback:"false"`
	Unavailable bool           `json:"unavailable" fallback:"false"`
	Done        bool           `json:"done" fallback:"false"`
	Error       *string        `json:"error" fallback:"null"`
}

type TagStage struct {
	Path     *string          `json:"path" fallback:"null"`
	Revision *string          `json:"revision" fallback:"null"`
	Failure  *FileWriteResult `json:"failure" fallback:"null"`
}
type DavWritePlan struct {
	Url       *string          `json:"url" fallback:"null"`
	Extension *string          `json:"extension" fallback:"null"`
	Failure   *FileWriteResult `json:"failure" fallback:"null"`
}
type TagUpload struct {
	Title    string                `json:"title"`
	Metadata PendingScrapeMetadata `json:"metadata"`
}
type SnapshotCheck struct {
	Save   bool    `json:"save" fallback:"false"`
	Absent bool    `json:"absent" fallback:"false"`
	Error  *string `json:"error" fallback:"null"`
}
type WriteGroup struct {
	Limit int32   `json:"limit"`
	Items []int32 `json:"items"`
}
type WriteSchedule struct {
	Groups    []WriteGroup `json:"groups"`
	Journal   string       `json:"journal"`
	Snapshots []int32      `json:"snapshots"`
}
type WriteLabel struct {
	Id     string  `json:"id"`
	Title  string  `json:"title"`
	Artist *string `json:"artist" fallback:"null"`
}
type RestoreEntry struct {
	Changes  ScrapeChanges `json:"changes"`
	Song     Song          `json:"song"`
	Key      *string       `json:"key" fallback:"null"`
	Write    bool          `json:"write"`
	Snapshot bool          `json:"snapshot"`
}
type AuditDecision struct {
	Key   *string          `json:"key" fallback:"null"`
	Audit *RollbackJournal `json:"audit" fallback:"null"`
	Error *string          `json:"error" fallback:"null"`
}
type PreviewResult struct {
	Preview *HistoryPreview `json:"preview" fallback:"null"`
	Error   *string         `json:"error" fallback:"null"`
}

type BatchFilter struct {
	Retained []int32  `json:"retained"`
	Missing  []string `json:"missing"`
	Failed   []string `json:"failed"`
	Clear    bool     `json:"clear"`
}
type ReviewGate struct {
	Selection bool      `json:"selection" fallback:"false"`
	Value     *string   `json:"value" fallback:"null"`
	Failure   *string   `json:"failure" fallback:"null"`
	Sequence  int32     `json:"sequence" fallback:"-1"`
	Index     int32     `json:"index" fallback:"-1"`
	Id        *string   `json:"id" fallback:"null"`
	Action    string    `json:"action"`
	Error     *string   `json:"error" fallback:"null"`
	Queue     *[]string `json:"queue" fallback:"null"`
}

type OverlayControls struct {
	Visible bool  `json:"visible"`
	Editing bool  `json:"editing"`
	Timeout int32 `json:"timeout"`
	Size    int32 `json:"size"`
}
type OverlayTarget struct {
	X        int32  `json:"X"`
	Y        int32  `json:"Y"`
	W        int32  `json:"W"`
	H        int32  `json:"H"`
	Action   string `json:"Action"`
	Label    string `json:"Label"`
	Value    int64  `json:"Value"`
	Selected bool   `json:"Selected"`
}
type OverlayLayout struct {
	ID       int64           `json:"ID"`
	Width    int32           `json:"Width"`
	Height   int32           `json:"Height"`
	Animated bool            `json:"Animated"`
	Buttons  []OverlayTarget `json:"Buttons"`
}
type OverlayInput struct {
	Width    int32   `json:"Width"`
	Density  float64 `json:"Density"`
	Scaled   float64 `json:"Scaled"`
	Size     int32   `json:"Size"`
	Color    int64   `json:"Color"`
	Accent   int64   `json:"Accent"`
	Controls bool    `json:"Controls"`
	Editing  bool    `json:"Editing"`
	Session  int64   `json:"Session"`
	Revision int64   `json:"Revision"`
}

type PlayerEffect struct {
	Op    string `json:"op"`
	Index int32  `json:"index" fallback:"0"`
}

type PlaybackTags struct {
	Title        *string `json:"title" fallback:"null"`
	Artist       *string `json:"artist" fallback:"null"`
	Album        *string `json:"album" fallback:"null"`
	Lyrics       *string `json:"lyrics" fallback:"null"`
	CoverUri     *string `json:"coverUri" fallback:"null"`
	DurationMs   int64   `json:"durationMs" fallback:"0L"`
	AudioQuality *string `json:"audioQuality" fallback:"null"`
}

// 外部曲目只返回引用和变更的地址，宿主保留原始歌词。
type PlaybackChoice struct {
	ID    string  `json:"id"`
	Local *Song   `json:"local"`
	Saved bool    `json:"saved"`
	Path  *string `json:"path"`
}

type CopyStep struct {
	Index   int32   `json:"index" fallback:"0"`
	Mime    string  `json:"mime" fallback:"\"\""`
	Warning *string `json:"warning" fallback:"null"`
	Fatal   bool    `json:"fatal" fallback:"false"`
	Done    bool    `json:"done" fallback:"false"`
}
type LocalCopyState struct {
	Session  string  `json:"session" fallback:"\"\""`
	Location *string `json:"location" fallback:"null"`
	Offset   int64   `json:"offset" fallback:"0"`
	Done     bool    `json:"done" fallback:"false"`
	Error    *string `json:"error" fallback:"null"`
}
type BatchIntent struct {
	Retry   bool         `json:"retry" fallback:"false"`
	Effect  string       `json:"effect"`
	Ids     []string     `json:"ids" fallback:"emptyList()"`
	Start   *BatchStatus `json:"start" fallback:"null"`
	Id      *string      `json:"id" fallback:"null"`
	Pending bool         `json:"pending" fallback:"false"`
}

type TagOrigin struct {
	Kind      string  `json:"kind"`
	Path      string  `json:"path"`
	Title     *string `json:"title" fallback:"null"`
	Revision  *string `json:"revision" fallback:"null"`
	Extension *string `json:"extension" fallback:"null"`
	Cover     string  `json:"cover"`
}

type ResolvePolicy struct {
	Total        int64 `json:"total"`
	Probe        int64 `json:"probe"`
	Alternatives int64 `json:"alternatives"`
}
type ResolveAttempt struct {
	Index   int32 `json:"index"`
	Timeout int64 `json:"timeout"`
}
