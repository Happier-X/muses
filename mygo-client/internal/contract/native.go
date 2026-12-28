package contract

import "reflect"

// 直连平台接口固定操作和命令，避免在宿主重复拼接协议。
type Argument struct {
	Name string
	Type reflect.Type
}
type NativeMethod struct {
	Name, Operation, Command string
	Result                   reflect.Type
	Args                     []Argument
}

// 目录查询和播放记录通过各自的受限回调执行，不会回退到默认元数据连接。
func (m NativeMethod) Async() bool {
	switch m.Operation {
	case "transferAudio", "tracks", "probe", "candidates", "listeningHistory":
		return true
	}
	return false
}

var NativeMethods = []NativeMethod{
	{"embedDownloadTags", "downloadTags", "embed", result[*string](), []Argument{{"id", result[string]()}, {"name", result[string]()}, {"changes", result[ScrapeChanges]()}, {"art", result[*string]()}}},
	{"embedRemoteTags", "downloadTags", "remote", result[*DownloadEmbedResult](), []Argument{{"id", result[string]()}, {"name", result[string]()}, {"changes", result[ScrapeChanges]()}, {"urls", result[[]string]()}}},
	{"inspectDownload", "downloadQueue", "inspect", result[*DownloadInspection](), []Argument{{"id", result[string]()}, {"name", result[string]()}}},
	{"stageDownloadCache", "downloadQueue", "cacheStage", result[string](), []Argument{{"id", result[string]()}, {"name", result[string]()}}},
	{"finishDownloadCache", "downloadQueue", "cacheFinish", result[CacheResult](), []Argument{{"id", result[string]()}, {"name", result[string]()}, {"stage", result[string]()}, {"written", result[bool]()}}},
	{"cleanDownloadCache", "downloadQueue", "cacheClean", result[bool](), []Argument{{"id", result[string]()}, {"event", result[string]()}, {"name", result[string]()}}},
	{"downloadBackup", "downloadQueue", "backup", result[bool](), []Argument{{"id", result[string]()}, {"event", result[string]()}}},
	{"scheduleQueue", "downloadQueue", "schedule", result[QueueScheduleStep](), []Argument{{"session", result[string]()}, {"event", result[string]()}, {"id", result[*string]()}, {"requested", result[[]string]()}, {"uploading", result[bool]()}}},
	{"commitQueue", "downloadQueue", "commit", result[bool](), []Argument{{"stage", result[string]()}, {"revision", result[*string]()}}},
	{"commitQueueFavorites", "downloadQueue", "favorites", result[*FavoriteQueueResult](), []Argument{{"plan", result[FavoriteBatch]()}, {"favorites", result[[]FavoriteSelection]()}, {"quality", result[*string]()}}},
	{"queueExecution", "downloadQueue", "execute", result[*bool](), []Argument{{"id", result[string]()}, {"binding", result[string]()}, {"arguments", nil}, {"embedded", result[*string]()}}},
	{"insertQueueTask", "downloadQueue", "insert", result[*DownloadCommit](), []Argument{{"task", result[DownloadTask]()}, {"previous", result[*string]()}}},
	{"removeQueueTask", "downloadQueue", "remove", result[*bool](), []Argument{{"id", result[string]()}}},
	{"dispatchDownloadQueue", "downloadQueue", "dispatch", result[QueueResult](), []Argument{{"session", result[string]()}, {"request", result[QueueTransition]()}}},
	{"transitionQueue", "downloadQueue", "transition", result[QueueResult](), []Argument{{"request", result[QueueTransition]()}}},
	{"queueProgress", "downloadQueue", "progress", result[bool](), []Argument{{"id", result[string]()}, {"patch", result[TransferPatch]()}}},
	{"qrc", "metadata", "qrc", result[*string](), []Argument{{"hex", result[string]()}}},
	{"invalidateDAV", "invalidateDAV", "", result[bool](), []Argument{{"url", result[string]()}}},
	{"probe", "probe", "", result[bool](), []Argument{{"url", result[string]()}, {"expectedMs", result[int64]()}}},
	{"trackIds", "tracks", "", result[JsonArray](), []Argument{{"ids", result[[]string]()}}},
	{"trackPages", "tracks", "", result[JsonArray](), []Argument{{"pages", result[[]string]()}}},
	{"candidates", "candidates", "", result[[]CandidateRef](), []Argument{{"platform", result[string]()}, {"musicInfoJson", result[string]()}, {"platforms", result[[]string]()}}},
	{"listeningHistory", "listeningHistory", "", result[[]RecentPlayEntry](), []Argument{{"ids", result[[]string]()}}},
	{"libraryVisible", "libraryRepository", "visible", result[unique[string]](), []Argument{}},
	{"libraryUntagged", "libraryRepository", "untagged", result[[]string](), []Argument{}},
	{"libraryPlayable", "libraryRepository", "playable", result[*Song](), []Argument{{"id", result[string]()}}},
	{"librarySong", "libraryRepository", "song", result[*Song](), []Argument{{"id", result[string]()}}},
	{"libraryMatches", "libraryRepository", "matches", result[[]string](), []Argument{{"id", result[string]()}, {"title", result[string]()}, {"artist", result[*string]()}}},
	{"libraryQueue", "libraryRepository", "queue", result[[]Song](), []Argument{{"ids", result[[]string]()}}},
	{"librarySongs", "libraryRepository", "songs", result[[]Song](), []Argument{{"ids", result[[]string]()}}},
	{"librarySaveSong", "libraryRepository", "saveSong", result[bool](), []Argument{{"song", result[Song]()}}},
	{"libraryRemove", "libraryRepository", "removeSongs", result[unique[string]](), []Argument{{"id", result[string]()}}},
	{"librarySources", "libraryRepository", "sources", result[[]Source](), []Argument{}},
	{"librarySource", "libraryRepository", "source", result[[]Source](), []Argument{{"id", result[string]()}}},
	{"librarySaveSource", "libraryRepository", "saveSource", result[bool](), []Argument{{"source", result[Source]()}}},
	{"libraryDelete", "libraryRepository", "deleteSource", result[bool](), []Argument{{"id", result[string]()}}},
	{"scriptsActive", "scriptStore", "active", result[[]map[string]string](), []Argument{{"directory", result[string]()}, {"bundles", result[*[]BundledLxScript]()}, {"includeBuiltins", result[bool]()}}},
	{"scriptsSync", "scriptStore", "sync", result[SyncApply](), []Argument{{"directory", result[string]()}, {"bundles", result[[]BundledLxScript]()}, {"baseline", nil}, {"selection", nil}, {"entries", nil}, {"original", nil}}},
	{"scriptsIds", "scriptStore", "ids", result[unique[string]](), []Argument{{"directory", result[string]()}, {"bundles", result[[]BundledLxScript]()}}},
	{"scriptsList", "scriptStore", "list", result[[]LxStoredScript](), []Argument{{"directory", result[string]()}, {"bundles", result[*[]BundledLxScript]()}}},
	{"scriptsSave", "scriptStore", "save", result[LxStoredScript](), []Argument{{"directory", result[string]()}, {"id", result[string]()}, {"source", result[string]()}, {"enabled", result[bool]()}, {"sourceUrl", result[*string]()}}},
	{"scriptsToggle", "scriptStore", "toggle", result[bool](), []Argument{{"directory", result[string]()}, {"id", result[string]()}, {"enabled", result[bool]()}}},
	{"scriptsDelete", "scriptStore", "delete", result[bool](), []Argument{{"directory", result[string]()}, {"id", result[string]()}}},
	{"scriptsUpdate", "scriptStore", "update", result[bool](), []Argument{{"directory", result[string]()}, {"bundles", result[[]BundledLxScript]()}, {"id", result[string]()}, {"expected", result[string]()}, {"source", result[string]()}, {"sourceUrl", result[string]()}}},
	{"sourceReset", "sourceManager", "reset", result[JsonObject](), []Argument{}},
	{"sourceStage", "sourceManager", "stage", result[JsonObject](), []Argument{{"script", result[string]()}, {"url", result[*string]()}, {"id", result[*string]()}, {"name", result[*string]()}, {"platforms", result[[]string]()}}},
	{"sourceSave", "sourceManager", "save", result[JsonObject](), []Argument{{"token", result[string]()}, {"name", result[string]()}}},
	{"sourceRename", "sourceManager", "rename", result[JsonObject](), []Argument{{"id", result[string]()}, {"name", result[string]()}}},
	{"sourceRemove", "sourceManager", "remove", result[JsonObject](), []Argument{{"id", result[string]()}}},
	{"sourceToggle", "sourceManager", "toggle", result[JsonObject](), []Argument{{"id", result[string]()}, {"enabled", result[bool]()}}},
	{"listenOnline", "listening", "online", result[*[]RecentPlayEntry](), []Argument{{"ids", result[[]string]()}}},
	{"listenRemove", "listening", "remove", result[bool](), []Argument{{"ids", result[[]string]()}}},
	{"listenEvent", "listening", "", result[bool](), []Argument{{"action", result[string]()}, {"playing", result[bool]()}, {"requested", result[bool]()}, {"elapsedMs", result[int64]()}, {"offsetMinutes", result[int32]()}, {"entry", result[*RecentPlayEntry]()}}},
	{"parseLyrics", "parseLyrics", "", result[LyricsDocument](), []Argument{{"format", result[string]()}, {"raw", result[string]()}, {"translation", result[*string]()}, {"romanization", result[*string]()}, {"words", result[*string]()}}},
	{"parsePreview", "parseLyrics", "", result[LyricsCandidatePreview](), []Argument{{"format", result[string]()}, {"raw", result[string]()}, {"preview", result[bool]()}}},
	{"audioGet", "audioCache", "get", result[*string](), []Argument{{"directory", result[string]()}, {"url", result[string]()}}},
	{"audioPut", "audioCache", "put", nil, []Argument{{"directory", result[string]()}, {"url", result[string]()}, {"file", result[string]()}, {"eTag", result[*string]()}, {"modified", result[*string]()}}},
	{"audioMeta", "audioCache", "meta", result[*[]string](), []Argument{{"directory", result[string]()}, {"url", result[string]()}}},
	{"audioSize", "audioCache", "size", result[int64](), []Argument{{"directory", result[string]()}}},
	{"audioLimit", "audioCache", "limit", result[int64](), []Argument{{"directory", result[string]()}}},
	{"audioClear", "audioCache", "clear", nil, []Argument{{"directory", result[string]()}}},
	{"tagCheck", "tagCache", "check", result[TagCachePlan](), []Argument{{"url", result[string]()}, {"extension", result[*string]()}, {"revision", result[*string]()}, {"etag", result[*string]()}, {"modified", result[*string]()}, {"length", result[*string]()}}},
	{"tagCommit", "tagCache", "commit", result[TagCachePlan](), []Argument{{"url", result[string]()}, {"extension", result[*string]()}, {"revision", result[*string]()}, {"etag", result[*string]()}, {"modified", result[*string]()}, {"length", result[*string]()}, {"file", result[string]()}, {"full", result[bool]()}}},
	{"tagInvalidate", "tagCache", "invalidate", nil, []Argument{{"url", result[string]()}}},
	{"scrapePlan", "metadata", "plan", result[*ScrapeRequestPlan](), []Argument{{"source", result[string]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"cover", result[bool]()}, {"candidates", result[bool]()}}},
	{"scrapeParse", "metadata", "parse", result[*ScrapeResponse](), []Argument{{"source", result[string]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"cover", result[bool]()}, {"candidates", result[bool]()}, {"raw", result[string]()}}},
	{"scrapeDetail", "metadata", "detail", result[string](), []Argument{{"source", result[string]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"cover", result[bool]()}, {"candidates", result[bool]()}, {"raw", result[string]()}}},
	{"lyrics", "metadata", "lyrics", result[LyricStep](), []Argument{{"source", result[string]()}, {"value", result[string]()}, {"ref", result[*OnlineTrackRef]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"duration", result[*float64]()}, {"stage", result[string]()}, {"raw", result[string]()}}},
	{"catalog", "metadata", "catalog", result[*CatalogRows](), []Argument{{"source", result[string]()}, {"stage", result[string]()}, {"session", result[string]()}, {"now", result[int64]()}, {"diagnosing", result[bool]()}, {"title", result[string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"document", nil}}},
	{"catalogCover", "metadata", "catalog", result[*string](), []Argument{{"source", result[string]()}, {"stage", result[string]()}, {"session", result[string]()}, {"now", result[int64]()}, {"document", nil}}},
	{"catalogLyric", "metadata", "catalog", result[*LyricsHit](), []Argument{{"source", result[string]()}, {"stage", result[string]()}, {"session", result[string]()}, {"now", result[int64]()}, {"document", nil}}},
	{"textMatch", "metadata", "text", nil, []Argument{{"stage", result[string]()}, {"query", result[OnlineTextQuery]()}, {"id", result[*string]()}, {"scope", result[*string]()}, {"now", result[*int64]()}, {"cover", result[bool]()}, {"hit", result[*TextMetaHit]()}, {"hits", result[*[]TextMetaHit]()}, {"max", result[int32]()}}},
	{"amll", "metadata", "amll", result[AmllReply](), []Argument{{"session", result[string]()}, {"stage", result[string]()}, {"songId", result[string]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"duration", result[*float64]()}, {"now", result[int64]()}, {"diagnosing", result[bool]()}, {"bypass", result[bool]()}, {"raw", result[*string]()}, {"reset", result[bool]()}, {"last", result[bool]()}, {"score", result[int32]()}, {"value", result[*string]()}}},
	{"transferStart", "transferAudio", "start", result[TransferState](), []Argument{{"id", result[string]()}, {"task", result[string]()}, {"directory", result[string]()}, {"url", result[string]()}, {"validator", result[*string]()}, {"upload", result[*UploadParams]()}}},
	{"transferQuality", "transferAudio", "quality", result[TransferState](), []Argument{{"id", result[string]()}, {"validator", result[string]()}, {"higher", result[bool]()}}},
	{"transferPoll", "transferAudio", "poll", result[TransferState](), []Argument{{"id", result[string]()}}},
	{"transferCancel", "transferAudio", "cancel", result[TransferState](), []Argument{{"id", result[string]()}}},
}

type CandidateRef struct {
	Platform      string `json:"platform"`
	MusicInfoJson string `json:"musicInfoJson"`
}
