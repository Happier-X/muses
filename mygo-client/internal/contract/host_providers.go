package contract

type PendingScrapeUpload struct {
	Id           string                `json:"id"`
	SongId       string                `json:"songId"`
	SourceId     string                `json:"sourceId"`
	SourceUrl    string                `json:"sourceUrl"`
	Url          string                `json:"url"`
	Title        string                `json:"title"`
	FileName     string                `json:"fileName"`
	OriginalHash string                `json:"originalHash"`
	PreparedHash string                `json:"preparedHash"`
	Error        *string               `json:"error" fallback:"null"`
	Metadata     PendingScrapeMetadata `json:"metadata" fallback:"PendingScrapeMetadata()"`
}

type PendingScrapeMetadata struct {
	Title        *string `json:"title" fallback:"null"`
	Artist       *string `json:"artist" fallback:"null"`
	Album        *string `json:"album" fallback:"null"`
	CoverUri     *string `json:"coverUri" fallback:"null"`
	Lyrics       *string `json:"lyrics" fallback:"null"`
	LyricsFormat *string `json:"lyricsFormat" fallback:"null"`
}

type StorageGrant struct {
	Index    int32    `json:"index"`
	Document string   `json:"document"`
	Parts    []string `json:"parts"`
}

type HttpPlan struct {
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers" fallback:"emptyMap()"`
	Body    *string           `json:"body" fallback:"null"`
	Timeout *int64            `json:"timeout" fallback:"null"`
	Connect *int64            `json:"connect" fallback:"null"`
	Read    *int64            `json:"read" fallback:"null"`
}

type ScrapeResponse struct {
	Url        *string           `json:"url" fallback:"null"`
	Headers    map[string]string `json:"headers" fallback:"emptyMap()"`
	Hits       []TextMetaHit     `json:"hits" fallback:"emptyList()"`
	Cover      *string           `json:"cover" fallback:"null"`
	Lyric      *LyricsHit        `json:"lyric" fallback:"null"`
	Details    []string          `json:"details" fallback:"emptyList()"`
	Optional   bool              `json:"optional" fallback:"false"`
	SkipErrors bool              `json:"skipErrors" fallback:"false"`
}

type ReadPlan struct {
	Buffer  int32 `json:"buffer"`
	Maximum int32 `json:"maximum"`
	Probe   bool  `json:"probe"`
}

type AmllReply struct {
	Index   bool    `json:"index" fallback:"false"`
	Seconds int64   `json:"seconds" fallback:"0"`
	Reason  *string `json:"reason" fallback:"null"`
	File    string  `json:"file" fallback:"\"\""`
	Score   int32   `json:"score" fallback:"0"`
	Url     string  `json:"url" fallback:"\"\""`
	Ttml    string  `json:"ttml" fallback:"\"\""`
}

type LyricStep struct {
	Invalid     bool               `json:"invalid" fallback:"false"`
	Url         string             `json:"url" fallback:"\"\""`
	Headers     map[string]string  `json:"headers" fallback:"emptyMap()"`
	Stage       string             `json:"stage" fallback:"\"\""`
	Value       string             `json:"value" fallback:"\"\""`
	Body        *string            `json:"body" fallback:"null"`
	Format      OnlineLyricsFormat `json:"format" fallback:"com.muses.player.core.model.lyrics.OnlineLyricsFormat.LRC"`
	Text        string             `json:"text" fallback:"\"\""`
	Translation *string            `json:"translation" fallback:"null"`
}
