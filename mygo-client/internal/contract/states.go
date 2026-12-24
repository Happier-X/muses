package contract

type EditDimResult[T any] struct {
	Status         EditDimStatus       `json:"status"`
	Items          []T                 `json:"items"`
	DefaultIndex   int32               `json:"defaultIndex" fallback:"0"`
	FailedSources  []string            `json:"failedSources" fallback:"emptyList()"`
	SourceFailures []EditSourceFailure `json:"sourceFailures" fallback:"emptyList()"`
}
type EditCloudMetaResult struct {
	Text   EditDimResult[TextMetaHit]         `json:"text"`
	Cover  EditDimResult[EditCoverCandidate]  `json:"cover"`
	Lyrics EditDimResult[EditLyricsCandidate] `json:"lyrics"`
}
type ReviewTextField string
type ScrapePageStateQueue struct {
}
type ScrapePageStateMatching struct {
	Current     int32  `json:"current"`
	Total       int32  `json:"total"`
	CurrentItem string `json:"currentItem"`
}
type ScrapePageStatePreview struct {
	Items      []PreviewCandidate `json:"items"`
	NoMatchIds []string           `json:"noMatchIds" fallback:"emptyList()"`
}
type ScrapePageStateWriting struct {
	Count int32 `json:"count"`
}
type ScrapePageStateResult struct {
	Results   []WritebackResult `json:"results"`
	JournalId string            `json:"journalId"`
	Titles    map[string]string `json:"titles" fallback:"emptyMap()"`
}
type ScrapeReviewStateSearching struct {
}
type ScrapeReviewStateReview struct {
	Song                 Song                               `json:"song"`
	Text                 EditDimResult[TextMetaHit]         `json:"text"`
	Cover                EditDimResult[EditCoverCandidate]  `json:"cover"`
	Lyrics               EditDimResult[EditLyricsCandidate] `json:"lyrics"`
	SelectedTextIndex    int32                              `json:"selectedTextIndex" fallback:"0"`
	SelectedCoverIndex   *int32                             `json:"selectedCoverIndex" fallback:"null"`
	SelectedLyricsIndex  *int32                             `json:"selectedLyricsIndex" fallback:"null"`
	CheckedFields        []string                           `json:"checkedFields" fallback:"emptySet()" unique:"true"`
	EditTitle            *string                            `json:"editTitle" fallback:"null"`
	EditArtist           *string                            `json:"editArtist" fallback:"null"`
	EditAlbum            *string                            `json:"editAlbum" fallback:"null"`
	Keyword              ReviewKeyword                      `json:"keyword" fallback:"ReviewKeyword()"`
	NextSongId           *string                            `json:"nextSongId" fallback:"null"`
	TextFieldIndices     map[ReviewTextField]int32          `json:"textFieldIndices" fallback:"emptyMap()"`
	RetryingFailures     bool                               `json:"retryingFailures" fallback:"false"`
	Sources              ScrapeSearchSources                `json:"sources" fallback:"ScrapeSearchSources()"`
	RestoredDraft        bool                               `json:"restoredDraft" fallback:"false"`
	DraftBaselineChanged bool                               `json:"draftBaselineChanged" fallback:"false"`
}
type ScrapeReviewStateEmpty struct {
	Reason   string               `json:"reason"`
	Failures *EditCloudMetaResult `json:"failures" fallback:"null"`
}
type ScrapeReviewStateWriting struct {
}
type ScrapeReviewStateSuccess struct {
	NextSongId   *string `json:"nextSongId" fallback:"null"`
	CoverSkipped bool    `json:"coverSkipped" fallback:"false"`
}
type ScrapeAiStateIdle struct {
}
type ScrapeAiStateMatching struct {
}
type ScrapeAiStateReady struct {
	Decision AiScrapeDecision `json:"decision"`
}
type ScrapeAiStateFailed struct {
	Message string `json:"message"`
}
type OnlineLyricsMatchResultOk struct {
	Text            string             `json:"text"`
	Format          OnlineLyricsFormat `json:"format"`
	Source          OnlineLyricsSource `json:"source"`
	TranslationText *string            `json:"translationText" fallback:"null"`
	Confidence      *MatchConfidence   `json:"confidence" fallback:"null"`
}
type OnlineLyricsMatchResultFail struct {
	Reason OnlineLyricsFailReason `json:"reason"`
}
type AmllMatchResultOk struct {
	Ttml         string           `json:"ttml"`
	RawLyricFile string           `json:"rawLyricFile"`
	Score        int32            `json:"score"`
	Confidence   *MatchConfidence `json:"confidence" fallback:"null"`
}
type AmllMatchResultFail struct {
	Reason AmllFailReason `json:"reason"`
}
type OnlineCoverMatchResultOk struct {
	RemoteUrl string            `json:"remoteUrl"`
	Source    OnlineCoverSource `json:"source"`
}
type OnlineCoverMatchResultFail struct {
	Reason OnlineCoverMatchFailReason `json:"reason"`
}
type OnlineTextMatchResultOk struct {
	Hit        TextMetaHit      `json:"hit"`
	Confidence *MatchConfidence `json:"confidence" fallback:"null"`
}
type OnlineTextMatchResultFail struct {
	Reason OnlineTextMatchFailReason `json:"reason"`
}

type Union struct {
	Package, Name string
	Cases         []any
}

var Unions = []Union{
	{"feature.scrape", "ScrapePageState", []any{ScrapePageStateQueue{}, ScrapePageStateMatching{}, ScrapePageStatePreview{}, ScrapePageStateWriting{}, ScrapePageStateResult{}}},
	{"feature.scrape", "ScrapeReviewState", []any{ScrapeReviewStateSearching{}, ScrapeReviewStateReview{}, ScrapeReviewStateEmpty{}, ScrapeReviewStateWriting{}, ScrapeReviewStateSuccess{}}},
	{"feature.scrape", "ScrapeAiState", []any{ScrapeAiStateIdle{}, ScrapeAiStateMatching{}, ScrapeAiStateReady{}, ScrapeAiStateFailed{}}},
	{"model.lyrics", "OnlineLyricsMatchResult", []any{OnlineLyricsMatchResultOk{}, OnlineLyricsMatchResultFail{}}},
	{"model.lyrics", "AmllMatchResult", []any{AmllMatchResultOk{}, AmllMatchResultFail{}}},
	{"scrape.cover", "OnlineCoverMatchResult", []any{OnlineCoverMatchResultOk{}, OnlineCoverMatchResultFail{}}},
	{"model.scrape", "OnlineTextMatchResult", []any{OnlineTextMatchResultOk{}, OnlineTextMatchResultFail{}}},
}
