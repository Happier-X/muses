// 包 contract 定义两端共用的传输模型。字段的 JSON 名是宿主构造参数，fallback 只在缺字段时生效。
package contract

type Option struct{ Name, Wire string }
type Model struct {
	Package string
	Value   any
	Options []Option
}

type ScrapeProfile struct {
	Text        []string `json:"text"`
	Cover       []string `json:"cover"`
	Lyrics      []string `json:"lyrics"`
	Temporary   string   `json:"temporary"`
	Snapshots   string   `json:"snapshots"`
	Preferences *string  `json:"preferences" fallback:"null"`
}

type ScriptChanges struct {
	Keep []int32 `json:"keep"`
	Drop []int32 `json:"drop"`
	Add  []int32 `json:"add"`
}

var Models = []Model{
	{"download", DownloadCommit{}, nil},
	{"download", FavoriteCommit{}, nil},
	{"lxsdk", ScriptChanges{}, nil},
	{"network", ProviderFailureKind(""), []Option{{"RATE_LIMITED", ""}, {"AUTH", ""}, {"TIMEOUT", ""}, {"SERVER", ""}, {"RESPONSE", ""}, {"NETWORK", ""}, {"UNKNOWN", ""}}},
	{"feature.scrape", ScrapeUndoInfo{}, nil},
	{"feature.scrape", PreviewCandidate{}, nil},
	{"feature.scrape", ScrapeSearchSources{}, nil},
	{"feature.scrape", AiScrapeChoice{}, nil},
	{"feature.scrape", AiScrapeDecision{}, nil},
	{"feature.scrape", ReviewKeyword{}, nil},
	{"feature.scrape", SourceDiagnosticsState{}, nil},
	{"feature.scrape", LyricsCandidatePreview{}, nil},
	{"scrape.editmeta", EditSourceFailure{}, nil},
	{"scrape.editmeta", SearchOptions{}, nil},
	{"scrape.editmeta", SourceDiagnosticResult{}, nil},
	{"data.repository", PlaybackSnapshot{}, nil},
	{"client.download", DownloadQualityReport{}, nil},
	{"client.download", DownloadLibraryDuplicate{}, nil},
	{"client.download", TransferState{}, nil},
	{"client.download", StoragePlan{}, nil},
	{"client.download", SavedDownload{}, nil},
	{"media.scanner", DownloadAudioQuality{}, nil},
	{"scrape.editmeta", ScrapeProfile{}, nil},
	{"model.download", DownloadTargetKind(""), []Option{{"DEVICE", ""}, {"LOCAL", ""}, {"WEBDAV", ""}}},
	{"model.download", DownloadStatus(""), []Option{{"WAITING", ""}, {"PREPARING", ""}, {"DOWNLOADING", ""}, {"METADATA", ""}, {"SAVING", ""}, {"UPLOADING", ""}, {"PENDING_UPLOAD", ""}, {"PAUSED", ""}, {"FAILED", ""}, {"COMPLETED", ""}}},
	{"model.download", DownloadTrack{}, nil},
	{"model.download", DownloadTarget{}, nil},
	{"model.download", DownloadTask{}, nil},
	{"download", FavoriteBatch{}, nil},
	{"download", QueuePatch{}, nil},
	{"download", QueueBookmark{}, nil},
	{"download", QueueAddition{}, nil},
	{"download", FavoriteEdit{}, nil},
	{"download", TrackKey{}, nil},
	{"download", QueueRow{}, nil},
	{"data.repository", FavoriteSelection{}, nil},
	{"lxsdk", LxScriptMeta{}, nil},
	{"lxsdk", LxSourceDeclaration{}, nil},
	{"lxsdk", LxScriptDescriptor{}, nil},
	{"lxsdk.store", LxStoredScript{}, nil},
	{"lxsdk.store", BundledLxScript{}, nil},
	{"model.online", OnlineTrackLyrics{}, nil},
	{"model.online", OnlineTrackRef{}, nil},
	{"model.online", OnlinePlayableUrl{}, nil},
	{"model.lyrics", OnlineLyricsQuery{}, nil},
	{"model.playback", SavedOnlineSong{}, nil},
	{"scrape.writeback", PendingScrapeUpload{}, nil},
	{"scrape.writeback", PendingScrapeMetadata{}, nil},
	{"scrape.writeback", StorageGrant{}, nil},
	{"lyrics.http", HttpPlan{}, nil},
	{"scrape", ScrapeRequestPlan{}, nil},
	{"scrape", ScrapeResponse{}, nil},
	{"scrape", CatalogRows{}, nil},
	{"scrape.http", ReadPlan{}, nil},
	{"lyrics.amll", AmllReply{}, nil},
	{"lyrics.provider", LyricStep{}, nil},
	{"lxsdk", LxPic{}, nil},
	{"model.lyrics", AmllFailReason(""), []Option{{string(AmllFailReasonNoMatch), ""}, {string(AmllFailReasonNetwork), ""}, {string(AmllFailReasonParse), ""}, {string(AmllFailReasonAborted), ""}}},
	{"scrape.editmeta", CloudLyricsPlatformId(""), []Option{{string(CloudLyricsPlatformIdAll), "all"}, {string(CloudLyricsPlatformIdWy), "wy"}, {string(CloudLyricsPlatformIdTx), "tx"}, {string(CloudLyricsPlatformIdKg), "kg"}, {string(CloudLyricsPlatformIdKw), "kw"}, {string(CloudLyricsPlatformIdMg), "mg"}, {string(CloudLyricsPlatformIdLrclib), "lrclib"}, {string(CloudLyricsPlatformIdGd), "gdstudio"}, {string(CloudLyricsPlatformIdLrcapi), "lrcapi"}}},
	{"scrape.editmeta", CloudPlatformId(""), []Option{{string(CloudPlatformIdAll), "all"}, {string(CloudPlatformIdWy), "wy"}, {string(CloudPlatformIdTx), "tx"}, {string(CloudPlatformIdKg), "kg"}, {string(CloudPlatformIdKw), "kw"}, {string(CloudPlatformIdMg), "mg"}, {string(CloudPlatformIdItunes), "itunes"}, {string(CloudPlatformIdGd), "gdstudio"}, {string(CloudPlatformIdMusicbrainz), "musicbrainz"}, {string(CloudPlatformIdLrcapi), "lrcapi"}}},
	{"scrape.editmeta", EditDimKey(""), []Option{{string(EditDimKeyText), ""}, {string(EditDimKeyCover), ""}, {string(EditDimKeyLyrics), ""}}},
	{"scrape.editmeta", EditDimStatus(""), []Option{{string(EditDimStatusOk), "ok"}, {string(EditDimStatusNoMatch), "no-match"}, {string(EditDimStatusNetwork), "network"}, {string(EditDimStatusAborted), "aborted"}}},
	{"lyrics.model", LyricAgentAlignment(""), []Option{{string(LyricAgentAlignmentNormal), ""}, {string(LyricAgentAlignmentFlipped), ""}}},
	{"lyrics.model", LyricQuality(""), []Option{{string(LyricQualityFallback), ""}, {string(LyricQualityLinesynchronized), ""}, {string(LyricQualityWordsynchronized), ""}, {string(LyricQualityAuthored), ""}}},
	{"lyrics.model", LyricSource(""), []Option{{string(LyricSourceNetease), ""}, {string(LyricSourceQqmusic), ""}, {string(LyricSourceKugou), ""}, {string(LyricSourceApplemusic), ""}, {string(LyricSourceAmll), ""}, {string(LyricSourceLocal), ""}, {string(LyricSourceLxmusic), ""}}},
	{"lyrics.model", LyricTimingKind(""), []Option{{string(LyricTimingKindPrecise), ""}, {string(LyricTimingKindLinesynchronized), ""}}},
	{"model.scrape", LyricsFormat(""), []Option{{string(LyricsFormatLrc), "lrc"}, {string(LyricsFormatTtml), "ttml"}, {string(LyricsFormatYrc), "yrc"}, {string(LyricsFormatQrc), "qrc"}}},
	{"model.scrape", LyricsSource(""), []Option{{string(LyricsSourceEmbedded), "embedded"}, {string(LyricsSourceSidecar), "sidecar"}, {string(LyricsSourceScrape), "scrape"}, {string(LyricsSourceOnline), "online"}}},
	{"model.scrape", MatchConfidence(""), []Option{{string(MatchConfidenceHigh), ""}, {string(MatchConfidenceLow), ""}}},
	{"model.scrape", MetaFieldSource(""), []Option{{string(MetaFieldSourceEmbedded), "embedded"}, {string(MetaFieldSourceScrape), "scrape"}, {string(MetaFieldSourceManual), "manual"}, {string(MetaFieldSourceCloud), "cloud"}}},
	{"scrape.cover", OnlineCoverMatchFailReason(""), []Option{{string(OnlineCoverMatchFailReasonNoMatch), "no-match"}, {string(OnlineCoverMatchFailReasonNetwork), "network"}, {string(OnlineCoverMatchFailReasonAborted), "aborted"}}},
	{"scrape.cover", OnlineCoverSource(""), []Option{{string(OnlineCoverSourceItunes), "itunes"}, {string(OnlineCoverSourceKw), "kw"}, {string(OnlineCoverSourceMg), "mg"}, {string(OnlineCoverSourceKg), "kg"}, {string(OnlineCoverSourceTx), "tx"}, {string(OnlineCoverSourceWy), "wy"}, {string(OnlineCoverSourceGd), "gdstudio"}, {string(OnlineCoverSourceMusicbrainz), "musicbrainz"}, {string(OnlineCoverSourceLrcapi), "lrcapi"}}},
	{"model.lyrics", OnlineLyricsFailReason(""), []Option{{string(OnlineLyricsFailReasonNoMatch), ""}, {string(OnlineLyricsFailReasonNetwork), ""}, {string(OnlineLyricsFailReasonParse), ""}}},
	{"model.lyrics", OnlineLyricsFormat(""), []Option{{string(OnlineLyricsFormatTtml), "ttml"}, {string(OnlineLyricsFormatLrc), "lrc"}, {string(OnlineLyricsFormatYrc), "yrc"}, {string(OnlineLyricsFormatQrc), "qrc"}}},
	{"model.lyrics", OnlineLyricsSource(""), []Option{{string(OnlineLyricsSourceAmll), "amll"}, {string(OnlineLyricsSourceKw), "kw"}, {string(OnlineLyricsSourceTx), "tx"}, {string(OnlineLyricsSourceWy), "wy"}, {string(OnlineLyricsSourceKg), "kg"}, {string(OnlineLyricsSourceMg), "mg"}, {string(OnlineLyricsSourceLrclib), "lrclib"}}},
	{"model.scrape", OnlineTextMatchFailReason(""), []Option{{string(OnlineTextMatchFailReasonNoMatch), ""}, {string(OnlineTextMatchFailReasonNetwork), ""}, {string(OnlineTextMatchFailReasonNotNeeded), ""}}},
	{"model.scrape", OnlineTextSource(""), []Option{{string(OnlineTextSourceKw), "kw"}, {string(OnlineTextSourceTx), "tx"}, {string(OnlineTextSourceWy), "wy"}, {string(OnlineTextSourceKg), "kg"}, {string(OnlineTextSourceMg), "mg"}, {string(OnlineTextSourceGd), "gdstudio"}, {string(OnlineTextSourceItunes), "itunes"}, {string(OnlineTextSourceMusicbrainz), "musicbrainz"}}},
	{"model.playback", RepeatMode(""), []Option{{string(RepeatModeOne), "one"}, {string(RepeatModeAll), "all"}}},
	{"scrape.editmeta", SourceDiagnosticStatus(""), []Option{{string(SourceDiagnosticStatusOk), ""}, {string(SourceDiagnosticStatusNoMatch), ""}, {string(SourceDiagnosticStatusFailed), ""}, {string(SourceDiagnosticStatusUnverified), ""}}},
	{"model", SourceType(""), []Option{{string(SourceTypeLocal), ""}, {string(SourceTypeWebdav), ""}, {string(SourceTypeOnline), ""}}},
	{"model.scrape", WritebackStatus(""), []Option{{string(WritebackStatusSuccess), "success"}, {string(WritebackStatusFileFailed), "file-failed"}, {string(WritebackStatusFailed), "failed"}}},
	{"model.lyrics", AmllMatchQuery{}, nil},
	{"scrape.editmeta", EditCloudMetaQuery{}, nil},
	{"scrape.editmeta", EditCoverCandidate{}, nil},
	{"scrape.editmeta", EditLyricsCandidate{}, nil},
	{"model.scrape", FileWriteResult{}, nil},
	{"lyrics.model", LyricAccompaniment{}, nil},
	{"lyrics.model", LyricAgent{}, nil},
	{"lyrics.model", LyricLine{}, nil},
	{"lyrics.model", LyricSyllable{}, nil},
	{"lyrics.model", LyricsDocument{}, nil},
	{"scrape.editmeta", LyricsHit{}, nil},
	{"model.scrape", MetaSources{}, nil},
	{"scrape.cover", OnlineCoverQuery{}, nil},
	{"model.lyrics", OnlineLyricsProviderHit{}, nil},
	{"model.scrape", OnlineTextQuery{}, nil},
	{"model.playback", PlaybackSessionInfo{}, nil},
	{"model.playback", PlayerConfig{}, nil},
	{"model.playback", QueueItem{}, nil},
	{"model.playback", QueueSnapshotData{}, nil},
	{"model.playback", RecentOnlineTrack{}, nil},
	{"model.playback", RecentPlayEntry{}, nil},
	{"model.scrape", RollbackEntry{}, nil},
	{"model.scrape", RollbackJournal{}, nil},
	{"model.scrape", RollbackSongSnapshot{}, nil},
	{"model.scrape", ScrapeCandidate{}, nil},
	{"model.scrape", ScrapeChanges{}, nil},
	{"model.scrape", ScrapeHistoryEntry{}, nil},
	{"model.scrape", ScrapeHistorySnapshot{}, nil},
	{"model.scrape", ScrapeQueueItem{}, nil},
	{"model.scrape", ScrapeQueueSnapshot{}, nil},
	{"model", Song{}, nil},
	{"model", Source{}, nil},
	{"scrape.editmeta", SourceDiagnosticTarget{}, nil},
	{"model.scrape", TextMetaHit{}, nil},
	{"model.scrape", WritebackResult{}, nil},
}

func Wires(target any) []string {
	for _, model := range Models {
		if model.Value != target {
			continue
		}
		keys := make([]string, len(model.Options))
		for i, o := range model.Options {
			keys[i] = o.Wire
		}
		return keys
	}
	panic("缺少枚举定义")
}
