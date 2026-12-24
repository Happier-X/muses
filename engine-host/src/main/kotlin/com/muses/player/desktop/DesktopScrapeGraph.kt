package com.muses.player.desktop
import com.muses.player.core.scrape.editmeta.ScrapeChains
import com.muses.player.core.scrape.writeback.SourceTagWriter

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.RoomSongRepository
import com.muses.player.core.data.repository.RoomSourceRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.store.createDataStore
import com.muses.player.core.lyrics.amll.AMLL_INDEX_TIMEOUT_SEC
import com.muses.player.core.lyrics.amll.AMLL_INDEX_URL
import com.muses.player.core.lyrics.amll.AmllIndexRepository
import com.muses.player.core.lyrics.amll.AmllTtmlDbClient
import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.LyricsMatcher
import com.muses.player.core.lyrics.lrclib.LrclibProvider
import com.muses.player.core.lyrics.provider.PlatformLyricsProvider
import com.muses.player.core.scrape.international.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.gdstudio.*
import com.muses.player.core.data.repository.DataStoreSettingsRepository
import kotlinx.coroutines.flow.first
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPort
import com.muses.player.core.scrape.queue.ScrapeHistoryStore
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.writeback.HttpCoverBytesFetcher
import com.muses.player.core.scrape.writeback.LocalAudioTagFileWriter
import com.muses.player.core.scrape.writeback.RollbackJournalStore
import com.muses.player.core.scrape.writeback.WebDavAudioTagFileWriter
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import com.muses.player.core.webdav.WebDavRateLimiter
import com.muses.player.core.webdav.WebDavClient
import org.koin.core.component.KoinComponent
import org.koin.core.component.inject
import com.muses.player.engine.engineDatabase
import com.muses.player.engine.engineCredentials
import com.muses.player.engine.engineSettings
import com.muses.player.engine.invalidateAudioCache
import java.io.File

/**
 * 桌面刮削装配（W4 桌面装配收尾，任务 09-05-scrape-kmp R5；进程内单例）。
 *
 * 引擎全部来自 `:core:common` commonMain/jvmShared（W1-W3 + 09-05-lyrics-kmp X2）：
 * - 匹配：[EditCloudMetaSearch] 全链（文本五源 + 封面六源 + 歌词维度）；
 *   歌词端口（09-05-lyrics-kmp X4）按安卓 ScrapeModule 组合顺序注入：
 *   AMLL TTML 聚合库（始终参与）→ 平台五源 → LRCLIB；
 * - 写回：[WritebackOrchestrator] + jvmShared [JaudiotaggerTagPort]（jaudiotagger 纯 JVM 双端共用）；
 *   文件写入按 `song.sourceType` 分流（Web writeback.ts writeFile 分派语义）：
 *   WEBDAV → 下载-写标签-上传（[WebDavAudioTagFileWriter]），其余 → 本地直写（[LocalAudioTagFileWriter]）；
 * - 曲库、设置与凭据由引擎统一提供。
 * - WebDAV 写回与安卓共用传输实现和凭据接口。
 *
 * 刮削队列、回滚记录和历史共用单独的偏好文件。
 */
internal object DesktopScrapeGraph : KoinComponent {

    private val scrapeDataStore: DataStore<Preferences> by lazy {
        createDataStore(fileName = "muses_scrape.preferences_pb")
    }

    val queueStore: ScrapeQueueStore by lazy {
        ScrapeQueueStore(
            dataStore = scrapeDataStore,
            existingSongIds = {
                engineDatabase.songDao().visibleSongIds().toSet()
            },
        )
    }

    private val historyStore: ScrapeHistoryStore by lazy {
        ScrapeHistoryStore(dataStore = scrapeDataStore)
    }

    private val journalStore: RollbackJournalStore by lazy {
        RollbackJournalStore(dataStore = scrapeDataStore)
    }

    /** 共享限流桶：默认 4 rps（文本/封面/封面字节/WebDAV 客户端全链共用，防叠加 burst） */
    private val rateLimiter: WebDavRateLimiter by inject()

    private val http: ScrapeHttp by lazy { ScrapeHttp(rateLimiter = rateLimiter) }
    private val gdClient by lazy {
        val settings = DataStoreSettingsRepository(engineSettings)
        GdScrapeClient(http, enabled = { settings.builtinLxSourcesEnabled.first() })
    }

    // ── 歌词域（09-05-lyrics-kmp X4；与安卓 lyricsModule 同构，手动装配） ──

    /** 歌词域独立 HTTP（与 ScrapeHttp 分离，对齐安卓 LyricsHttp 单例语义） */
    private val lyricsHttp: LyricsHttp by lazy { LyricsHttp() }

    private val amllIndexRepository: AmllIndexRepository by lazy {
        AmllIndexRepository(
            loadFromNetwork = { lyricsHttp.getText(AMLL_INDEX_URL, timeoutSec = AMLL_INDEX_TIMEOUT_SEC) },
        )
    }

    private val amllClient: AmllTtmlDbClient by lazy {
        AmllTtmlDbClient(http = lyricsHttp, indexRepository = amllIndexRepository)
    }

    private val lrclibProvider: LrclibProvider by lazy { LrclibProvider(http = lyricsHttp) }

    /**
     * 播放页在线歌词匹配（09-05-desktop-player-lyrics Y3；对齐安卓 lyricsModule 组合）：
     * AMLL 优先 → 平台五源 → LRCLIB，任一命中即停；仅供无库歌词时手动补充，不自动联网。
     */
    val lyricsMatcher: LyricsMatcher by lazy {
        LyricsMatcher(
            amllClient = amllClient,
            fallbackProviders = buildList {
                addAll(PlatformLyricsProvider.defaultChain(lyricsHttp))
                add(lrclibProvider)
            },
        )
    }

    private val musicBrainzClient by lazy { MusicBrainzClient(http) }
    val lrcApiSettings by lazy { LrcApiSettingsStore(engineSettings) }
    private val chains by lazy {
        ScrapeChains(http, lyricsHttp, amllClient, lrclibProvider, gdClient, musicBrainzClient, lrcApiSettings, desktop = true)
    }
    val editSearch get() = chains.search
    val textMetaMatcher get() = chains.textMatcher
    val coverMatcher get() = chains.coverMatcher
    private val tagPort: TagPort = JaudiotaggerTagPort

    val webDavClient: WebDavClient by inject()

    private val songRepository: SongRepository by lazy {
        val db = engineDatabase
        RoomSongRepository(songDao = db.songDao())
    }

    private val localWriter: LocalAudioTagFileWriter by lazy {
        LocalAudioTagFileWriter(tagPort)
    }

    private val webdavWriter: WebDavAudioTagFileWriter by lazy {
        WebDavAudioTagFileWriter(
            sourceRepository = RoomSourceRepository(engineDatabase.sourceDao()),
            credentialsRepository = engineCredentials,
            webDavClientFactory = { webDavClient },
            tagPort = tagPort,
            tempDir = File(PlatformDirs.cacheDir(), "scrape-writeback"),
        )
    }

    /** 按来源分流（Web writeback.ts writeFile 分派语义）；失败由各 writer 折叠为 FileWriteResult */
    private val fileWriter by lazy { SourceTagWriter(localWriter, webdavWriter) }

    val coverBytesFetcher by lazy { HttpCoverBytesFetcher(http) }

    val orchestrator: WritebackOrchestrator by lazy {
        WritebackOrchestrator(
            songRepository = songRepository,
            journalStore = journalStore,
            coverSnapshotStore = com.muses.player.core.scrape.writeback.CoverSnapshotStore(File(PlatformDirs.appDataDir(), "scrape-cover-snapshots")),
            fileWriter = fileWriter,
            coverBytesFetcher = coverBytesFetcher,
            historySink = { entries -> historyStore.append(entries) },
            nowMs = { System.currentTimeMillis() },
            // 写文件成功后失效桌面 WebDAV 播放缓存（对齐安卓 AudioTagReader.invalidate：
            // 播放链整文件入缓存，写回后必须删旧文件；本地路径 sha256 键不命中为 no-op）
            audioTagCacheInvalidator = { path -> invalidateAudioCache(path) },
        )
    }
}
