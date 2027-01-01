package contract

// 平台能力只声明接口。文件句柄、凭据和二进制内容留在本机，不能作为普通命令序列化。
// 每个操作按名称、结果、具名参数声明。@ 表示属性，! 表示同步操作，+ 表示可用单函数实现。
type Port struct {
	Package, Name string
	Operations    []string
}

var Ports = []Port{
	{"data.repository", "CredentialsRepository", []string{"savePassword Unit sourceId:String password:String", "getPassword String? sourceId:String", "clearPassword Unit sourceId:String"}},
	{"data.repository", "SongRepository", []string{"duplicatePrompt com.muses.player.download.DownloadLibraryDuplicate? song:Song quality:String", "deleteSourceSongs Unit sourceId:String", "getSong Song? id:String", "getSongs Map<String,Song> ids:List<String>", "scrapeSongs Map<String,Song> ids:List<String>", "commitDownload Boolean track:DownloadTrack target:DownloadTarget receipt:SavedDownload lyrics:String?", "commitUpload String? id:String sourceId:String pending:PendingScrapeMetadata", "commitWritten Boolean id:String sourceId:String path:String changes:ScrapeChanges written:Boolean", "upsert Unit song:Song"}},
	{"data.repository", "SourceRepository", []string{"!observeSources Flow<List<Source>>", "getSource Source? id:String", "upsert Unit source:Source", "deleteById Unit id:String"}},
	{"model.lyrics", "LyricsProvider", []string{"@id OnlineLyricsSource", "searchLyrics OnlineLyricsProviderHit? query:OnlineLyricsQuery"}},
	{"model.online", "+OnlinePlayableUrlProbe", []string{"canOpen Boolean url:String", "canOpen Boolean url:String expectedDurationMs:Long?"}},
	{"model.online", "OnlineTrackResolver", []string{"resolve OnlinePlayableUrl ref:OnlineTrackRef"}},
	{"model.online", "+OnlineTrackCandidateProvider", []string{"candidates List<OnlineTrackRef> ref:OnlineTrackRef platforms:List<String>"}},
	{"model.online", "OnlineTrackMetadataResolver", []string{"resolveCover String? ref:OnlineTrackRef", "resolveLyrics OnlineTrackLyrics? ref:OnlineTrackRef"}},
	{"scrape.cover", "CoverProvider", []string{"@id OnlineCoverSource", "searchCoverUrl String? query:OnlineCoverQuery"}},
	{"scrape.editmeta", "LyricsSearchPort", []string{"@id String", "searchLyrics LyricsHit? query:EditCloudMetaQuery"}},
	{"scrape.editmeta", "+AbortSignal", []string{"!isAborted Boolean"}},
	{"scrape.ports", "TagPort", []string{"!readTags TagPortTags? file:File", "!readSnapshot AudioFileSnapshot? file:File", "!writeTags FileWriteResult file:File changes:ScrapeChanges coverBytes:ByteArray?"}},
	{"scrape.text", "TextMetaProvider", []string{"@id OnlineTextSource", "search TextMetaHit? query:OnlineTextQuery", "searchCandidates List<TextMetaHit> query:OnlineTextQuery"}},
	{"scrape.writeback", "+UploadedAudioInvalidator", []string{"!invalidate Unit path:String"}},
	{"scrape.writeback", "+AudioTagFileWriter", []string{"write FileWriteResult song:Song changes:ScrapeChanges coverBytes:ByteArray?", "captureSnapshot AudioFileSnapshot? song:Song", "writeReviewed FileWriteResult song:Song changes:ScrapeChanges coverBytes:ByteArray? expectedRevision:String"}},
	{"scrape.writeback", "+CoverBytesFetcher", []string{"fetch ByteArray? remoteUrl:String"}},
	{"webdav", "WebDavClient", []string{"!newSession WebDavClient", "strongETag String? url:String", "putIfMatch Unit url:String source:File eTag:String?", "!authenticate Unit username:String password:String", "get File url:String dest:File", "put Unit url:String source:File"}},
}
