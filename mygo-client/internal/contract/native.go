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
	case "transferAudio", "downloadCache", "tracks", "probe", "candidates", "listeningHistory":
		return true
	}
	return false
}

var NativeMethods = []NativeMethod{
	{"embedDownloadTags", "downloadTags", "embed", result[*string](), []Argument{{"id", result[string]()}, {"name", result[string]()}, {"changes", result[ScrapeChanges]()}, {"art", result[*string]()}}},
	{"embedRemoteTags", "downloadTags", "remote", result[*DownloadEmbedResult](), []Argument{{"id", result[string]()}, {"name", result[string]()}, {"changes", result[ScrapeChanges]()}, {"urls", result[[]string]()}}},
	{"inspectDownload", "downloadQueue", "inspect", result[*DownloadInspection](), []Argument{{"id", result[string]()}, {"name", result[string]()}}},
	{"stageDownloadCache", "downloadCache", "cacheStage", result[string](), []Argument{{"id", result[string]()}, {"name", result[string]()}}},
	{"finishDownloadCache", "downloadCache", "cacheFinish", result[CacheResult](), []Argument{{"id", result[string]()}, {"name", result[string]()}, {"stage", result[string]()}, {"written", result[bool]()}}},
	{"cleanDownloadCache", "downloadCache", "cacheClean", result[bool](), []Argument{{"id", result[string]()}, {"event", result[string]()}, {"name", result[string]()}}},
	{"downloadBackup", "downloadCache", "backup", result[bool](), []Argument{{"id", result[string]()}, {"event", result[string]()}}},
	{"queueLookup", "downloadQueue", "lookup", result[*DownloadLookup](), []Argument{{"id", result[string]()}, {"byTrack", result[bool]()}}},
	{"queueNotification", "downloadQueue", "notification", result[*string](), []Argument{}},
	{"scheduleQueue", "downloadQueue", "schedule", result[QueueScheduleStep](), []Argument{{"session", result[string]()}, {"event", result[string]()}, {"id", result[*string]()}, {"requested", result[[]string]()}, {"uploading", result[bool]()}}},
	{"commitQueue", "downloadQueue", "commit", result[bool](), []Argument{{"stage", result[string]()}, {"revision", result[*string]()}}},
	{"commitQueueFavorites", "downloadQueue", "favorites", result[*FavoriteQueueResult](), []Argument{{"plan", result[FavoriteBatch]()}, {"favorites", result[[]FavoriteSelection]()}, {"quality", result[*string]()}}},
	{"queueExecution", "downloadQueue", "execute", result[*bool](), []Argument{{"id", result[string]()}, {"binding", result[string]()}, {"arguments", nil}, {"embedded", result[*string]()}}},
	{"insertQueueTask", "downloadQueue", "insert", result[*DownloadCommit](), []Argument{{"task", result[DownloadTask]()}, {"previous", result[*string]()}}},
	{"removeQueueTask", "downloadQueue", "remove", result[*bool](), []Argument{{"id", result[string]()}}},
	{"dispatchDownloadQueue", "downloadQueue", "dispatch", result[QueueResult](), []Argument{{"session", result[string]()}, {"request", result[QueueTransition]()}}},
	{"transitionQueue", "downloadQueue", "transition", result[QueueResult](), []Argument{{"request", result[QueueTransition]()}}},
	{"queueProgress", "downloadQueue", "progress", result[bool](), []Argument{{"id", result[string]()}, {"patch", result[TransferPatch]()}}},
	{"invalidateDAV", "invalidateDAV", "", result[bool](), []Argument{{"url", result[string]()}}},
	{"probe", "probe", "", result[bool](), []Argument{{"url", result[string]()}, {"expectedMs", result[int64]()}}},
	{"trackIds", "tracks", "", result[JsonArray](), []Argument{{"ids", result[[]string]()}}},
	{"candidates", "candidates", "", result[[]CandidateRef](), []Argument{{"platform", result[string]()}, {"musicInfoJson", result[string]()}, {"platforms", result[[]string]()}}},
	{"listeningHistory", "listeningHistory", "", result[[]RecentPlayEntry](), []Argument{{"ids", result[[]string]()}}},
	{"libraryVisible", "libraryRepository", "visible", result[unique[string]](), []Argument{}},
	{"libraryUntagged", "libraryRepository", "untagged", result[[]string](), []Argument{}},
	{"libraryPlayable", "libraryRepository", "playable", result[*Song](), []Argument{{"id", result[string]()}}},
	{"librarySong", "libraryRepository", "song", result[*Song](), []Argument{{"id", result[string]()}}},
	{"libraryPlaybackInfo", "libraryRepository", "playbackInfo", result[*Song](), []Argument{{"id", result[string]()}}},
	{"libraryCommitPlaybackTags", "libraryRepository", "commitPlaybackTags", result[bool](), []Argument{{"id", result[string]()}, {"sourceId", result[string]()}, {"path", result[string]()}, {"tags", result[PlaybackTags]()}}},
	{"libraryMatches", "libraryRepository", "matches", result[[]string](), []Argument{{"id", result[string]()}, {"title", result[string]()}, {"artist", result[*string]()}}},
	{"libraryPlayback", "libraryRepository", "playback", result[[]PlaybackChoice](), []Argument{{"ids", result[[]string]()}, {"online", result[map[string]string]()}, {"saved", result[map[string]string]()}, {"quality", result[*string]()}, {"restore", result[bool]()}}},
	{"libraryQueue", "libraryRepository", "queue", result[[]Song](), []Argument{{"ids", result[[]string]()}}},
	{"libraryScrapeSongs", "libraryRepository", "scrapeSongs", result[[]Song](), []Argument{{"ids", result[[]string]()}}},
	{"librarySongs", "libraryRepository", "songs", result[[]Song](), []Argument{{"ids", result[[]string]()}}},
	{"libraryCommitDownload", "libraryRepository", "commitDownload", result[bool](), []Argument{{"track", result[DownloadTrack]()}, {"target", result[DownloadTarget]()}, {"receipt", result[SavedDownload]()}, {"lyrics", result[*string]()}}},
	{"libraryCommitUpload", "libraryRepository", "commitUpload", result[*string](), []Argument{{"id", result[string]()}, {"sourceId", result[string]()}, {"pending", result[PendingScrapeMetadata]()}}},
	{"libraryCommitWritten", "libraryRepository", "commitWritten", result[bool](), []Argument{{"id", result[string]()}, {"sourceId", result[string]()}, {"path", result[string]()}, {"changes", result[ScrapeChanges]()}, {"written", result[bool]()}}},
	{"librarySaveSong", "libraryRepository", "saveSong", result[bool](), []Argument{{"song", result[Song]()}}},
	{"libraryRemove", "libraryRepository", "removeSongs", result[unique[string]](), []Argument{{"id", result[string]()}}},
	{"librarySources", "libraryRepository", "sources", result[[]Source](), []Argument{}},
	{"librarySource", "libraryRepository", "source", result[[]Source](), []Argument{{"id", result[string]()}}},
	{"librarySaveSource", "libraryRepository", "saveSource", result[bool](), []Argument{{"source", result[Source]()}}},
	{"libraryDelete", "libraryRepository", "deleteSource", result[bool](), []Argument{{"id", result[string]()}}},
	{"scriptsPrepare", "scriptStore", "prepare", result[map[string]string](), []Argument{{"directory", result[string]()}, {"bundles", result[[]BundledLxScript]()}}},
	{"scriptsPoll", "scriptStore", "poll", result[UpdateStep](), []Argument{{"directory", result[string]()}, {"index", result[map[string]string]()}, {"step", result[*JsonObject]()}, {"now", result[*int64]()}, {"raw", result[*string]()}, {"statusCode", result[*int32]()}}},
	{"scriptsGet", "scriptStore", "get", result[*LxStoredScript](), []Argument{{"directory", result[string]()}, {"id", result[string]()}}},
	{"scriptsActive", "scriptStore", "active", result[[]map[string]string](), []Argument{{"directory", result[string]()}, {"includeBuiltins", result[bool]()}}},
	{"scriptsSync", "scriptStore", "sync", result[SyncApply](), []Argument{{"directory", result[string]()}, {"baseline", nil}, {"selection", nil}, {"entries", nil}, {"original", nil}}},
	{"scriptsIds", "scriptStore", "ids", result[unique[string]](), []Argument{{"directory", result[string]()}}},
	{"scriptsList", "scriptStore", "list", result[[]LxStoredScript](), []Argument{{"directory", result[string]()}}},
	{"scriptsSave", "scriptStore", "save", result[LxStoredScript](), []Argument{{"directory", result[string]()}, {"id", result[string]()}, {"source", result[string]()}, {"enabled", result[bool]()}, {"sourceUrl", result[*string]()}}},
	{"scriptsToggle", "scriptStore", "toggle", result[bool](), []Argument{{"directory", result[string]()}, {"id", result[string]()}, {"enabled", result[bool]()}}},
	{"scriptsDelete", "scriptStore", "delete", result[bool](), []Argument{{"directory", result[string]()}, {"id", result[string]()}}},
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
	{"parsePreview", "parseLyrics", "", result[LyricsCandidatePreview](), []Argument{{"format", result[string]()}, {"raw", result[string]()}, {"snippet", result[bool]()}}},
	{"audioGet", "audioCache", "get", result[*string](), []Argument{{"directory", result[string]()}, {"url", result[string]()}}},
	{"audioPut", "audioCache", "put", nil, []Argument{{"directory", result[string]()}, {"url", result[string]()}, {"file", result[string]()}, {"eTag", result[*string]()}, {"modified", result[*string]()}}},
	{"audioMeta", "audioCache", "meta", result[*[]string](), []Argument{{"directory", result[string]()}, {"url", result[string]()}}},
	{"audioSize", "audioCache", "size", result[int64](), []Argument{{"directory", result[string]()}}},
	{"audioLimit", "audioCache", "limit", result[int64](), []Argument{{"directory", result[string]()}}},
	{"audioClear", "audioCache", "clear", nil, []Argument{{"directory", result[string]()}}},
	{"tagCheck", "tagCache", "check", result[TagCachePlan](), []Argument{{"url", result[string]()}, {"extension", result[*string]()}, {"revision", result[*string]()}, {"etag", result[*string]()}, {"modified", result[*string]()}, {"length", result[*string]()}}},
	{"tagCommit", "tagCache", "commit", result[TagCachePlan](), []Argument{{"url", result[string]()}, {"extension", result[*string]()}, {"revision", result[*string]()}, {"etag", result[*string]()}, {"modified", result[*string]()}, {"length", result[*string]()}, {"file", result[string]()}, {"full", result[bool]()}}},
	{"tagInvalidate", "tagCache", "invalidate", nil, []Argument{{"url", result[string]()}}},
	{"scrapeSearch", "metadata", "scrape", result[*ScrapeResponse](), []Argument{{"source", result[string]()}, {"dimension", result[string]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"stage", result[string]()}, {"session", result[*string]()}, {"now", result[*int64]()}, {"diagnosing", result[bool]()}, {"raw", result[*string]()}}},
	{"scrapeDetail", "metadata", "scrapeDetail", result[*ScrapeResponse](), []Argument{{"source", result[string]()}, {"dimension", result[string]()}, {"raw", result[string]()}}},
	{"lyrics", "metadata", "lyrics", result[LyricStep](), []Argument{{"source", result[string]()}, {"value", result[string]()}, {"ref", result[*OnlineTrackRef]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"duration", result[*float64]()}, {"stage", result[string]()}, {"raw", result[string]()}}},
	{"textMatch", "metadata", "text", nil, []Argument{{"stage", result[string]()}, {"query", result[OnlineTextQuery]()}, {"id", result[*string]()}, {"scope", result[*string]()}, {"now", result[*int64]()}, {"cover", result[bool]()}, {"hit", result[*TextMetaHit]()}, {"hits", result[*[]TextMetaHit]()}, {"max", result[int32]()}}},
	{"amll", "metadata", "amll", result[AmllReply](), []Argument{{"session", result[string]()}, {"stage", result[string]()}, {"songId", result[string]()}, {"title", result[*string]()}, {"artist", result[*string]()}, {"album", result[*string]()}, {"duration", result[*float64]()}, {"now", result[int64]()}, {"diagnosing", result[bool]()}, {"bypass", result[bool]()}, {"raw", result[*string]()}, {"score", result[int32]()}, {"value", result[*string]()}}},
	{"amllIndex", "metadata", "amllIndex", result[bool](), []Argument{{"session", result[string]()}, {"stage", result[string]()}, {"raw", result[*string]()}}},
	{"transferStart", "transferAudio", "start", result[TransferState](), []Argument{{"id", result[string]()}, {"task", result[string]()}, {"directory", result[string]()}, {"url", result[string]()}, {"validator", result[*string]()}, {"upload", result[*UploadParams]()}, {"checkAuthorization", result[*string]()}, {"covers", result[*[]string]()}}},
	{"transferQuality", "transferAudio", "quality", result[TransferState](), []Argument{{"id", result[string]()}, {"validator", result[string]()}, {"incoming", result[*DownloadAudioQuality]()}, {"existing", result[*DownloadAudioQuality]()}}},
	{"transferPoll", "transferAudio", "poll", result[TransferState](), []Argument{{"id", result[string]()}}},
	{"transferCancel", "transferAudio", "cancel", result[TransferState](), []Argument{{"id", result[string]()}}},
}

type CandidateRef struct {
	Platform      string `json:"platform"`
	MusicInfoJson string `json:"musicInfoJson"`
}
