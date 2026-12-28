package contract

type PlaybackSnapshot struct {
	Items         []QueueItem       `json:"items" fallback:"emptyList()"`
	OriginalOrder []QueueItem       `json:"originalOrder" fallback:"emptyList()"`
	ShuffleOrder  *[]QueueItem      `json:"shuffleOrder" fallback:"null"`
	CurrentIndex  int32             `json:"currentIndex" fallback:"-1"`
	PositionMs    int64             `json:"positionMs" fallback:"0L"`
	CurrentSongId *string           `json:"currentSongId" fallback:"null"`
	OnlineSongs   []SavedOnlineSong `json:"onlineSongs" fallback:"emptyList()"`
}

type DownloadQualityReport struct {
	Label   string  `json:"label"`
	Warning *string `json:"warning"`
}

type DownloadLibraryDuplicate struct {
	Id       string `json:"id"`
	Song     Song   `json:"song"`
	Quality  string `json:"quality"`
	Existing []Song `json:"existing"`
}

type TransferState struct {
	Decision    TransferDecision `json:"Decision"`
	Next        string           `json:"Next" fallback:"\"poll\""`
	Location    string           `json:"Location" fallback:"\"\""`
	Message     string           `json:"Message" fallback:"\"\""`
	Probe       *string          `json:"Probe" fallback:"null"`
	Expired     bool             `json:"Expired" fallback:"false"`
	Skipped     bool             `json:"Skipped" fallback:"false"`
	Warnings    []string         `json:"Warnings" fallback:"emptyList()"`
	Ready       bool             `json:"Ready"`
	Done        bool             `json:"Done"`
	Unavailable bool             `json:"Unavailable"`
	Bytes       int64            `json:"Bytes"`
	Total       *int64           `json:"Total"`
	Validator   string           `json:"Validator"`
	Error       string           `json:"Error"`
	Extension   string           `json:"Extension"`
}

type StoragePlan struct {
	Root     string   `json:"root"`
	Grant    bool     `json:"grant"`
	Types    []string `json:"types"`
	Warnings []string `json:"warnings"`
	Interval int64    `json:"interval"`
	Buffer   int32    `json:"buffer"`
}

type SavedDownload struct {
	Location        string   `json:"location"`
	PhysicalPath    *string  `json:"physicalPath" fallback:"null"`
	Warnings        []string `json:"warnings" fallback:"emptyList()"`
	SkippedExisting bool     `json:"skippedExisting" fallback:"false"`
}

type DownloadAudioQuality struct {
	Lossless   bool   `json:"lossless"`
	BitDepth   int32  `json:"bitDepth"`
	SampleRate int32  `json:"sampleRate"`
	Bitrate    int64  `json:"bitrate"`
	Codec      string `json:"codec"`
}

type DownloadInspection struct {
	DurationMs *int64                `json:"durationMs" fallback:"null"`
	Quality    *DownloadAudioQuality `json:"quality" fallback:"null"`
}
