package contract

import "strings"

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

const DuplicatePreviewLimit = 5

type DownloadLibraryDuplicate struct {
	Id      string   `json:"id"`
	Title   string   `json:"title"`
	Quality string   `json:"quality"`
	Count   int32    `json:"count"`
	SongIds []string `json:"songIds"`
}

type TransferState struct {
	Decision    TransferDecision `json:"Decision"`
	Next        string           `json:"Next" fallback:"\"poll\""`
	Location    string           `json:"Location" fallback:"\"\""`
	Message     string           `json:"Message" fallback:"\"\""`
	Probe       *string          `json:"Probe" fallback:"null"`
	Expired     bool             `json:"Expired" fallback:"false"`
	Skipped     bool             `json:"Skipped" fallback:"false"`
	Missing     bool             `json:"Missing" fallback:"false"`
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

// HigherThan 仅在音质明确提升时允许替换。无损的位深和采样率不能一升一降。
func (a DownloadAudioQuality) HigherThan(b DownloadAudioQuality) bool {
	if a.Lossless != b.Lossless {
		return a.Lossless
	}
	if a.Lossless {
		return b.BitDepth > 0 && b.SampleRate > 0 && a.BitDepth >= b.BitDepth && a.SampleRate >= b.SampleRate && (a.BitDepth > b.BitDepth || a.SampleRate > b.SampleRate)
	}
	return strings.TrimSpace(a.Codec) != "" && a.Codec == b.Codec && b.Bitrate > 0 && a.Bitrate > b.Bitrate
}

type DownloadInspection struct {
	DurationMs *int64                `json:"durationMs" fallback:"null"`
	Quality    *DownloadAudioQuality `json:"quality" fallback:"null"`
}
