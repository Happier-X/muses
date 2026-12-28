package main

import (
	"fmt"
	"strings"
)

// 构造器参数由 Go 按依赖顺序装配。长生命周期的服务只从对应模块解析一次。
type serviceGroup struct {
	target, file, namespace, imports, declaration string
	services                                      []service
}
type service struct {
	port, implementation string
	inject               int
	args                 []string
}

func singleton(name string, n int, args ...string) service     { return service{"", name, n, args} }
func provide(port, name string, n int, args ...string) service { return service{port, name, n, args} }
func alias(port, value string) service                         { return service{port, value, -1, nil} }

var serviceGroups = []serviceGroup{
	{"engine", "DesktopModule", "engine", "data.repository.* data.log.ErrorLogStore scrape.writeback.UploadedAudioInvalidator :com.muses.player.download.MyGoDownloads", "val engineModule", []service{
		alias("com.muses.player.core.download.DownloadQueueFile", "DesktopQueueFile"), alias("", "engineSettings"), provide("SettingsRepository", "SettingsRepository", 0, "engineSettings"),
		alias("CredentialsRepository", "engineCredentials"), alias("SongRepository", "GoLibrary"), alias("SourceRepository", "GoLibrary"),
		provide("ErrorLogStore", "EngineLog", 0), singleton("UploadedAudioInvalidator", 0, "::invalidateAudioCache"),
		singleton("MusicEngine", 4, "downloads = { MyGoDownloads(get(), get()) }"),
		singleton("RpcServer", 1, "credentials = get()", "webDav = get()", "online = get()", "settings = get()", "scrape = { get() }", "singleReview = { get() }", "sync = { get() }"),
	}},
	{"media", "PlaybackModule", "core.media.playback", "media.scanner.LocalLibraryScanner :java.io.File :androidx.media3.database.StandaloneDatabaseProvider :androidx.media3.datasource.cache.* :org.koin.android.ext.koin.androidContext", "val playbackModule", []service{
		singleton("PlayerConnection", 3), singleton("LocalLibraryScanner", 1),
		singleton("SimpleCache", 0, "File(androidContext().cacheDir, \"exoplayer-playback-cache\")", "LeastRecentlyUsedCacheEvictor(500L * 1024 * 1024)", "StandaloneDatabaseProvider(androidContext())"),
	}},
	{"services", "LyricsModule", "core.lyrics.di", "lyrics.* lyrics.amll.* lyrics.http.* lyrics.lrclib.* lyrics.provider.*", "val lyricsModule", []service{
		singleton("LyricsHttp", 0),
		singleton("AmllIndexRepository", 0, "loadFromNetwork = { get<LyricsHttp>().getText(AMLL_INDEX_URL, timeoutSec = AMLL_INDEX_TIMEOUT_SEC) }"),
		singleton("AmllTtmlDbClient", 0, "http = get()", "indexRepository = get()"),
		singleton("LrclibProvider", 0, "http = get()"),
		singleton("LyricsMatcher", 1, "PlatformLyricsProvider.defaultChain(get()) + get<LrclibProvider>()"),
	}},
	{"services", "ScrapeServices", "core.scrape.editmeta", "data.platform.PlatformDirs data.repository.* data.store.createDataStore scrape.* scrape.gdstudio.* scrape.http.ScrapeHttp scrape.international.* scrape.ports.* scrape.queue.* scrape.writeback.* webdav.* :java.io.File :androidx.datastore.core.DataStore :androidx.datastore.preferences.core.Preferences :kotlinx.coroutines.flow.first :org.koin.core.scope.Scope",
		"private class ScrapePreferences(val store: DataStore<Preferences>)\n\nfun scrapeServices(desktop: Boolean, local: Scope.(TagPort) -> AudioTagFileWriter)", []service{
			alias("", "HostApi.Search.chains(desktop)"),
			singleton("ScrapePreferences", 0, "get<ScrapeProfile>().preferences?.let { createDataStore(it) } ?: get()"),
			singleton("ScrapeHttp", 0, "rateLimiter = get<WebDavRateLimiter>()"),
			singleton("GdScrapeClient", 1, "enabled = { get<SettingsRepository>().builtinLxSourcesEnabled.first() }"),
			singleton("MusicBrainzClient", 1), singleton("LrcApiSettingsStore", 0, "get<DataStore<Preferences>>()"), singleton("ScrapeChains", 8),
			alias("", "get<ScrapeChains>().textMatcher"), alias("", "get<ScrapeChains>().coverMatcher"), alias("", "get<ScrapeChains>().search"),
			singleton("RollbackJournalStore", 0, "dataStore = get<ScrapePreferences>().store"),
			singleton("ScrapeHistoryStore", 0, "dataStore = get<ScrapePreferences>().store"),
			singleton("ScrapeQueueStore", 0, "dataStore = get<ScrapePreferences>().store", "existingSongIds = { GoLibrary.visibleIds() }"),
			provide("CoverBytesFetcher", "HttpCoverBytesFetcher", 0, "http = get()"), alias("TagPort", "JaudiotaggerTagPort"),
			singleton("WebDavAudioTagFileWriter", 0, "sourceRepository = get()", "credentialsRepository = get()", "webDavClientFactory = { get<WebDavClient>() }", "tagPort = get()", "tempDir = File(PlatformDirs.cacheDir(), get<ScrapeProfile>().temporary).apply { mkdirs() }"),
			provide("AudioTagFileWriter", "SourceTagWriter", 0, "local(get())", "get<WebDavAudioTagFileWriter>()"),
			singleton("WritebackOrchestrator", 0, "songRepository = get()", "journalStore = get()", "fileWriter = get()",
				"coverSnapshotStore = CoverSnapshotStore(File(PlatformDirs.appDataDir(), get<ScrapeProfile>().snapshots))", "coverBytesFetcher = get()",
				"historySink = { get<ScrapeHistoryStore>().append(it) }", "nowMs = System::currentTimeMillis", "audioTagCacheInvalidator = { get<UploadedAudioInvalidator>().invalidate(it) }"),
		}},
	{"review", "ScrapeFeatureModule", "feature.scrape", "", "val scrapeFeatureModule", []service{singleton("ScrapeReviewDraftStore", 1), singleton("MyGoScrape", 5), singleton("MyGoSingleReview", 6, "get<MyGoScrape>()::refreshAfterSingleWriteback")}},
	{"sources", "LxSdkModule", "core.lxsdk.di", "lxsdk.* lxsdk.crypto.* lxsdk.http.* lxsdk.store.* data.repository.SettingsRepository model.online.* :kotlinx.coroutines.flow.first", "fun lxSdkModule()", []service{
		provide("LxCrypto", "LxCryptoJvm", 0), singleton("LxHttpClient", 0), singleton("FileLxScriptStore", 0),
		singleton("LxScriptRepository", 2, "storedScriptsProvider = { get<FileLxScriptStore>().active(get<SettingsRepository>().builtinLxSourcesEnabled.first()) }"),
		singleton("BuiltinLxSourceUpdater", 4), singleton("LxSourceManager", 4), singleton("PlaybackPreferences", 1),
		provide("OnlineTrackResolver", "LxOnlineTrackResolver", 1, "candidateProvider = getOrNull()", "urlProbe = getOrNull()"),
		provide("OnlineTrackMetadataResolver", "CachedOnlineTrackMetadataResolver", 0, "LxOnlineMetadataResolver(get())"),
	}},
	{"shell", "ShellModule", "feature.shell.di", "model.online.* lyrics.LyricsMatcher", "val shellModule", []service{
		singleton("com.muses.player.sync.SyncStorage", 4), singleton("com.muses.player.core.download.DownloadQueueStore", 1, "getOrNull<com.muses.player.core.download.DownloadQueueFile>()"),
		singleton("com.muses.player.core.data.repository.FavoriteSongsStore", 1),
		singleton("com.muses.player.download.DownloadManager", 6, "getOrNull<OnlineTrackMetadataResolver>() ?: NoOpOnlineTrackMetadataResolver",
			"getOrNull<LyricsMatcher>()", "com.muses.player.download.createDownloadStorage(get())", "transfer = get<MyGoCatalog>().request",
			"runningChanged = { com.muses.player.download.keepDownloadsRunning(it) }", "urlProbe = getOrNull()", "errorLog = getOrNull()",
			"candidateProvider = getOrNull()", "scrapeUploads = com.muses.player.core.scrape.writeback.PendingScrapeUploads.shared",
			"scrapeUploadClient = getOrNull()", "uploadedAudioInvalidator = getOrNull()", "scrapeQueueStore = getOrNull()"),
	}},
	{"shell", "CatalogModule", "feature.shell.di", "model.online.*", "fun catalogModule(request: suspend (ByteArray) -> ByteArray)", []service{
		singleton("MyGoCatalog", 0, "request"), alias("OnlinePlayableUrlProbe", "get<MyGoCatalog>()"), alias("OnlineTrackCandidateProvider", "get<MyGoCatalog>()"),
	}},
}

func renderServices(files map[string]string, target string) {
	for _, g := range serviceGroups {
		if g.target != target {
			continue
		}
		var w strings.Builder
		fmt.Fprintf(&w, "package com.muses.player.%s\n\nimport org.koin.dsl.module\n", g.namespace)
		for _, s := range strings.Fields(g.imports) {
			if !strings.HasPrefix(s, ":") {
				s = "com.muses.player.core." + s
			}
			fmt.Fprintf(&w, "import %s\n", strings.TrimPrefix(s, ":"))
		}
		fmt.Fprintf(&w, "\n%s = module {\n", g.declaration)
		seen := map[string]bool{}
		for _, s := range g.services {
			k := s.port
			key := k
			if k != "" {
				k = "<" + k + ">"
			} else {
				key = s.implementation
			}
			if seen[key] {
				panic(key)
			}
			seen[key] = true
			expression := s.implementation
			if s.inject >= 0 {
				args := []string{}
				for i := 0; i < s.inject; i++ {
					args = append(args, "get()")
				}
				args = append(args, s.args...)
				sep := ", "
				if len(args) > 3 {
					sep = ",\n        "
				}
				expression += "(" + strings.Join(args, sep) + ")"
			}
			fmt.Fprintf(&w, "    single%s { %s }\n", k, expression)
		}
		files[g.file] = w.String() + "}\n"
	}
}
