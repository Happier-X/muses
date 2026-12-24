package contract

type LxScriptMeta struct {
	Name        *string `json:"name" fallback:"null"`
	Description *string `json:"description" fallback:"null"`
	Version     *string `json:"version" fallback:"null"`
	Author      *string `json:"author" fallback:"null"`
	Homepage    *string `json:"homepage" fallback:"null"`
}

type LxSourceDeclaration struct {
	Platform string   `json:"platform"`
	Name     *string  `json:"name" fallback:"null"`
	Type     string   `json:"type" fallback:"\"music\""`
	Actions  []string `json:"actions" fallback:"emptyList()"`
	Qualitys []string `json:"qualitys" fallback:"emptyList()"`
}

type LxScriptDescriptor struct {
	Meta    LxScriptMeta                   `json:"meta" fallback:"LxScriptMeta()"`
	Sources map[string]LxSourceDeclaration `json:"sources" fallback:"emptyMap()"`
}

type LxStoredScript struct {
	Id         string       `json:"id"`
	Name       string       `json:"name"`
	Source     string       `json:"source"`
	Meta       LxScriptMeta `json:"meta"`
	ImportedAt int64        `json:"importedAt"`
	Enabled    bool         `json:"enabled" fallback:"true"`
	SourceUrl  *string      `json:"sourceUrl" fallback:"null"`
	IsBuiltin  bool         `json:"isBuiltin" fallback:"false"`
}

type BundledLxScript struct {
	Id        string `json:"id"`
	Source    string `json:"source"`
	SourceUrl string `json:"sourceUrl"`
}

type OnlineTrackLyrics struct {
	Lyric   *string `json:"lyric" fallback:"null"`
	Tlyric  *string `json:"tlyric" fallback:"null"`
	Rlyric  *string `json:"rlyric" fallback:"null"`
	Lxlyric *string `json:"lxlyric" fallback:"null"`
}

type OnlineTrackRef struct {
	Platform      string  `json:"platform"`
	MusicInfoJson string  `json:"musicInfoJson"`
	SourceId      string  `json:"sourceId"`
	Quality       *string `json:"quality" fallback:"null"`
}

type OnlinePlayableUrl struct {
	Url     string  `json:"url"`
	Quality *string `json:"quality" fallback:"null"`
}

type OnlineLyricsQuery struct {
	SongId      string          `json:"songId"`
	Title       string          `json:"title"`
	Artist      *string         `json:"artist" fallback:"null"`
	Album       *string         `json:"album" fallback:"null"`
	DurationSec *float64        `json:"durationSec" fallback:"null"`
	TrackRef    *OnlineTrackRef `json:"trackRef" fallback:"null"`
}

type SavedOnlineSong struct {
	Id         string  `json:"id"`
	SourceId   string  `json:"sourceId"`
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	Artist     *string `json:"artist" fallback:"null"`
	Album      *string `json:"album" fallback:"null"`
	CoverUri   *string `json:"coverUri" fallback:"null"`
	DurationMs int64   `json:"durationMs" fallback:"0"`
}

type LxPic struct {
	Url string `json:"url"`
}
