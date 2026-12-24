package contract

type LyricAccompaniment struct {
	TimeMs       int64           `json:"timeMs"`
	DurationMs   *int64          `json:"durationMs" fallback:"null"`
	Text         string          `json:"text"`
	Syllables    []LyricSyllable `json:"syllables" fallback:"empty"`
	Translation  *string         `json:"translation" fallback:"null"`
	Romanization *string         `json:"romanization" fallback:"null"`
	Agent        *LyricAgent     `json:"agent" fallback:"null"`
	TimingKind   LyricTimingKind `json:"timingKind" fallback:"LyricTimingKind.Precise"`
}

type LyricAgent struct {
	Id        string              `json:"id"`
	Name      string              `json:"name"`
	Alignment LyricAgentAlignment `json:"alignment" fallback:"LyricAgentAlignment.Normal"`
}

type LyricAgentAlignment string

const (
	LyricAgentAlignmentNormal  LyricAgentAlignment = "Normal"
	LyricAgentAlignmentFlipped LyricAgentAlignment = "Flipped"
)

type LyricLine struct {
	TimeMs                int64                `json:"timeMs"`
	DurationMs            *int64               `json:"durationMs" fallback:"null"`
	Text                  string               `json:"text"`
	Syllables             []LyricSyllable      `json:"syllables" fallback:"empty"`
	Translation           *string              `json:"translation" fallback:"null"`
	Romanization          *string              `json:"romanization" fallback:"null"`
	RomanizationSyllables []LyricSyllable      `json:"romanizationSyllables" fallback:"empty"`
	Agent                 *LyricAgent          `json:"agent" fallback:"null"`
	TimingKind            LyricTimingKind      `json:"timingKind" fallback:"LyricTimingKind.Precise"`
	Accompaniment         []LyricAccompaniment `json:"accompaniment" fallback:"empty"`
}

type LyricQuality string

const (
	LyricQualityFallback         LyricQuality = "Fallback"
	LyricQualityLinesynchronized LyricQuality = "LineSynchronized"
	LyricQualityWordsynchronized LyricQuality = "WordSynchronized"
	LyricQualityAuthored         LyricQuality = "Authored"
)

type LyricSource string

const (
	LyricSourceNetease    LyricSource = "Netease"
	LyricSourceQqmusic    LyricSource = "QQMusic"
	LyricSourceKugou      LyricSource = "Kugou"
	LyricSourceApplemusic LyricSource = "AppleMusic"
	LyricSourceAmll       LyricSource = "AmlL"
	LyricSourceLocal      LyricSource = "Local"
	LyricSourceLxmusic    LyricSource = "LxMusic"
)

type LyricSyllable struct {
	Text        string          `json:"text"`
	StartTimeMs int64           `json:"startTimeMs"`
	EndTimeMs   int64           `json:"endTimeMs"`
	Ruby        []LyricSyllable `json:"ruby" fallback:"empty"`
}

// Authored word timing and LRC-inferred display durations must not be conflated.
type LyricTimingKind string

const (
	LyricTimingKindPrecise          LyricTimingKind = "Precise"
	LyricTimingKindLinesynchronized LyricTimingKind = "LineSynchronized"
)

type LyricsDocument struct {
	Lines               []LyricLine  `json:"lines"`
	Source              LyricSource  `json:"source" fallback:"LyricSource.Local"`
	Quality             LyricQuality `json:"quality" fallback:"LyricQuality.Fallback"`
	PseudoTimingAllowed bool         `json:"pseudoTimingAllowed" fallback:"true"`
}
