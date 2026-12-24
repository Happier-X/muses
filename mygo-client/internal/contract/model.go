package contract

// * 歌曲。  id 为稳定 ID（sourceId + 路径哈希），供队列/播放列表引用；  sourceType 标记来源；tagsVersion 记录标签解析器版本，扫描器升级后可增量重扫。
type Song struct {
	Id           string        `json:"id"`
	SourceId     string        `json:"sourceId"`
	Path         string        `json:"path"`
	Title        string        `json:"title"`
	Artist       *string       `json:"artist" fallback:"null"`
	Album        *string       `json:"album" fallback:"null"`
	DurationMs   int64         `json:"durationMs" fallback:"0"`
	DurationSec  int64         `json:"durationSec" fallback:"0"`
	CoverUri     *string       `json:"coverUri" fallback:"null"`
	Lyrics       *string       `json:"lyrics" fallback:"null"`
	LyricsFormat *LyricsFormat `json:"lyricsFormat" fallback:"null"`
	LyricsSource *LyricsSource `json:"lyricsSource" fallback:"null"`
	MetaSources  *MetaSources  `json:"metaSources" fallback:"null"`
	SourceType   SourceType    `json:"sourceType" fallback:"SourceType.LOCAL"`
	TagsVersion  int32         `json:"tagsVersion" fallback:"0"`
	AudioQuality *string       `json:"audioQuality" fallback:"null"`
}

// * 音源配置。  url：WebDAV 服务基地址（type=WEBDAV 时必填）；path：本地目录地址（type=LOCAL 时必填）。  密码不落本对象——经 [com.muses.player.core.data.repository.CredentialsRepository] Keystore 加密单独存取。
type Source struct {
	Id        string     `json:"id"`
	Name      string     `json:"name"`
	Type      SourceType `json:"type"`
	Url       *string    `json:"url" fallback:"null"`
	Path      *string    `json:"path" fallback:"null"`
	Username  *string    `json:"username" fallback:"null"`
	CreatedAt int64      `json:"createdAt"`
	UpdatedAt int64      `json:"updatedAt"`
}

// 音源类型
type SourceType string

const (
	SourceTypeLocal  SourceType = "LOCAL"
	SourceTypeWebdav SourceType = "WEBDAV"
	SourceTypeOnline SourceType = "ONLINE"
)
