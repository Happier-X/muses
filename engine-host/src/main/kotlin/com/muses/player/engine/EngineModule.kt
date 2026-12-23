package com.muses.player.engine

import com.muses.player.core.ai.di.aiModule
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.log.RingBufferErrorLogStore
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.DataStoreSettingsRepository
import com.muses.player.core.data.repository.PlayStatsRepository
import com.muses.player.core.data.repository.RecentPlaysRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.RoomSongRepository
import com.muses.player.core.data.repository.RoomSourceRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.lxsdk.di.lxSdkModule
import com.muses.player.core.search.di.searchModule
import com.muses.player.core.scrape.writeback.PendingScrapeUploads
import com.muses.player.core.scrape.writeback.UploadedAudioInvalidator
import com.muses.player.core.webdav.webdavCoreModule
import com.muses.player.desktop.di.DesktopContainer
import com.muses.player.desktop.DesktopScrapeGraph
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.feature.scrape.ScrapeReviewDraftStore
import com.muses.player.download.DownloadManager
import com.muses.player.download.createDownloadStorage
import com.muses.player.sync.MyGoWebDavSync
import com.muses.player.sync.WebDavSyncManager
import com.muses.player.core.model.online.NoOpOnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import org.koin.core.module.Module
import org.koin.dsl.module
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.core.mutablePreferencesOf
import com.muses.player.core.data.platform.PlatformDirs
import java.io.File
import java.io.RandomAccessFile
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json

val engineModule: Module = module {
    single { DesktopContainer.settingsStore }
    single<SettingsRepository> { DataStoreSettingsRepository(DesktopContainer.settingsStore) }
    single<CredentialsRepository> { DesktopContainer.credentials() }
    single { DesktopContainer.database().songDao() }
    single<SongRepository> {
        val db = DesktopContainer.database()
        RoomSongRepository(db.songDao(), db.albumDao(), db.artistDao())
    }
    single<SourceRepository> { RoomSourceRepository(DesktopContainer.database().sourceDao()) }
    single<ErrorLogStore> { RingBufferErrorLogStore() }
    single { DesktopListeningStore() }
    single { RecentPlaysRepository(get<DesktopListeningStore>()) }
    single { PlayStatsRepository(get<DesktopListeningStore>()) }
    single { DownloadQueueStore(get()) }
    single { WebDavSyncManager(get(), get(), get(), get(), get(), get(), get(), scriptRepository = get()) }
    single { MyGoWebDavSync(get()) }
    single { ScrapeReviewDraftStore(get()) }
    single {
        MyGoScrape(DesktopScrapeGraph.queueStore, DesktopScrapeGraph.textMetaMatcher,
            DesktopScrapeGraph.coverMatcher, DesktopScrapeGraph.orchestrator, get())
    }
    single {
        val batch = get<MyGoScrape>()
        MyGoSingleReview(DesktopScrapeGraph.queueStore, DesktopScrapeGraph.editSearch,
            DesktopScrapeGraph.orchestrator, get(), get(), get(), get(), get(),
            DesktopScrapeGraph.lrcApiSettings, batch::refreshAfterSingleWriteback)
    }
    single {
        DownloadManager(
            get(), get(), get(), get(), get(), get(),
            getOrNull<OnlineTrackMetadataResolver>() ?: NoOpOnlineTrackMetadataResolver,
            getOrNull(), createDownloadStorage(get()), urlProbe = getOrNull(),
            errorLog = getOrNull(), candidateProvider = getOrNull(),
            scrapeUploads = PendingScrapeUploads.shared,
            scrapeUploadClient = DesktopScrapeGraph.webDavClient,
            uploadedAudioInvalidator = UploadedAudioInvalidator { DesktopContainer.invalidateAudioCache(it) },
            scrapeQueueStore = DesktopScrapeGraph.queueStore,
        )
    }
}

val engineModules: List<Module> = listOf(engineModule, lxSdkModule(), searchModule(), aiModule(), webdavCoreModule)

// 仅供现有同步与在线服务读取或合并 Go 的听歌记录。文件锁与 Go 共用，不另存副本。
private class DesktopListeningStore : DataStore<Preferences> {
    private val gate = Mutex()
    private val file = File(PlatformDirs.appDataDir(), "listening-v1.json")
    private val keys = listOf("recent_plays", "play_stats", "sync_remote_play_stats").map(::stringPreferencesKey)

    override val data = flow { emit(updateData { it }) }

    override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences =
        withContext(Dispatchers.IO) {
            gate.withLock {
                file.parentFile.mkdirs()
                RandomAccessFile(File(file.path + ".lock"), "rw").use { lock ->
                    lock.channel.lock(0, 1, false).use {
                        val values = if (file.exists()) Json.decodeFromString<Map<String, String>>(file.readText())
                        else {
                            val prefs = DesktopContainer.settingsStore.data.first()
                            keys.mapNotNull { key -> prefs[key]?.let { key.name to it } }.toMap()
                        }
                        val current = mutablePreferencesOf()
                        keys.forEach { key -> values[key.name]?.let { current[key] = it } }
                        val next = transform(current.toPreferences())
                        if (next != current) {
                            val saved = keys.mapNotNull { key -> next[key]?.let { key.name to it } }.toMap()
                            val temp = File.createTempFile("listening-", ".tmp", file.parentFile)
                            try {
                                temp.outputStream().use { out ->
                                    out.write(Json.encodeToString(saved).toByteArray())
                                    out.fd.sync()
                                }
                                Files.move(temp.toPath(), file.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
                            } finally {
                                temp.delete()
                            }
                        }
                        next
                    }
                }
            }
        }
}
