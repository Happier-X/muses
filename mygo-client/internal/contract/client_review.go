package contract

type ProviderFailureKind string

type ScrapeUndoInfo struct {
	JournalId        string `json:"journalId"`
	SongCount        int32  `json:"songCount"`
	UnconfirmedCount int32  `json:"unconfirmedCount"`
}

type PreviewCandidate struct {
	SongId          string   `json:"songId"`
	SongTitle       string   `json:"songTitle"`
	CurrentTitle    string   `json:"currentTitle" fallback:"songTitle"`
	CurrentArtist   *string  `json:"currentArtist"`
	CurrentAlbum    *string  `json:"currentAlbum" fallback:"null"`
	CurrentLyrics   *string  `json:"currentLyrics" fallback:"null"`
	MatchedTitle    *string  `json:"matchedTitle"`
	MatchedArtist   *string  `json:"matchedArtist"`
	MatchedAlbum    *string  `json:"matchedAlbum"`
	MatchedLyrics   *string  `json:"matchedLyrics" fallback:"null"`
	Confidence      *string  `json:"confidence"`
	CoverUrl        *string  `json:"coverUrl"`
	Checked         bool     `json:"checked" fallback:"false"`
	CheckedFields   []string `json:"checkedFields" fallback:"emptySet()" unique:"true"`
	EditTitle       *string  `json:"editTitle" fallback:"null"`
	EditArtist      *string  `json:"editArtist" fallback:"null"`
	EditAlbum       *string  `json:"editAlbum" fallback:"null"`
	EditLyrics      *string  `json:"editLyrics" fallback:"null"`
	CurrentCoverUri *string  `json:"currentCoverUri" fallback:"null"`
	FailedRequests  []string `json:"failedRequests" fallback:"emptySet()" unique:"true"`
}

type ScrapeSearchSources struct {
	Metadata CloudPlatformId       `json:"metadata" fallback:"com.muses.player.core.scrape.editmeta.CloudPlatformId.ALL"`
	Lyrics   CloudLyricsPlatformId `json:"lyrics" fallback:"com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId.ALL"`
}

type AiScrapeChoice struct {
	Index  *int32 `json:"index" fallback:"null"`
	Reason string `json:"reason"`
}

type AiScrapeDecision struct {
	Text   AiScrapeChoice `json:"text"`
	Lyrics AiScrapeChoice `json:"lyrics"`
}

type ReviewKeyword struct {
	Title  string `json:"title" fallback:"\"\""`
	Artist string `json:"artist" fallback:"\"\""`
	Album  string `json:"album" fallback:"\"\""`
}

type SourceDiagnosticsState struct {
	Query   *EditCloudMetaQuery      `json:"query" fallback:"null"`
	Sources ScrapeSearchSources      `json:"sources" fallback:"ScrapeSearchSources()"`
	Running bool                     `json:"running" fallback:"false"`
	Targets []SourceDiagnosticTarget `json:"targets" fallback:"emptyList()"`
	Rows    []SourceDiagnosticResult `json:"rows" fallback:"emptyList()"`
	Error   *string                  `json:"error" fallback:"null"`
}

type LyricsCandidatePreview struct {
	Snippet string  `json:"snippet" fallback:"\"暂无法生成歌词预览\""`
	Kind    string  `json:"kind"`
	Text    *string `json:"text" fallback:"null"`
}

type EditSourceFailure struct {
	Source     string              `json:"source"`
	Kind       ProviderFailureKind `json:"kind"`
	HttpStatus *int32              `json:"httpStatus" fallback:"null"`
}

type SearchOptions struct {
	MaxCandidates  *int32                `json:"maxCandidates" fallback:"null"`
	Platform       CloudPlatformId       `json:"platform" fallback:"CloudPlatformId.ALL"`
	LyricsPlatform CloudLyricsPlatformId `json:"lyricsPlatform" fallback:"CloudLyricsPlatformId.ALL"`
	Dimensions     []EditDimKey          `json:"dimensions" fallback:"setOf(EditDimKey.TEXT, EditDimKey.COVER, EditDimKey.LYRICS)" unique:"true"`
}

type SourceDiagnosticResult struct {
	Target         SourceDiagnosticTarget `json:"target"`
	Status         SourceDiagnosticStatus `json:"status"`
	ElapsedMs      int64                  `json:"elapsedMs"`
	CandidateCount int32                  `json:"candidateCount" fallback:"0"`
	Failure        *EditSourceFailure     `json:"failure" fallback:"null"`
	ImageChecked   bool                   `json:"imageChecked" fallback:"false"`
}
