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
    single { RecentPlaysRepository(get()) }
    single { PlayStatsRepository(get()) }
    single { DownloadQueueStore(get()) }
    single { WebDavSyncManager(get(), get(), get(), get(), get(), get(), get(), scriptRepository = get()) }
    single { MyGoWebDavSync(get()) }
    single { ScrapeReviewDraftStore(get()) }
    single {
        MyGoScrape(DesktopScrapeGraph.queueStore, DesktopScrapeGraph.textMetaMatcher,
            DesktopScrapeGraph.coverMatcher, DesktopScrapeGraph.orchestrator, get(), DesktopScrapeGraph.coverBytesFetcher)
    }
    single {
        val batch = get<MyGoScrape>()
        MyGoSingleReview(DesktopScrapeGraph.queueStore, DesktopScrapeGraph.editSearch,
            DesktopScrapeGraph.orchestrator, get(), get(), DesktopScrapeGraph.coverBytesFetcher, get(), get(), get(),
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
            uploadedAudioInvalidator = UploadedAudioInvalidator { DesktopContainer.audioCache().invalidate(it) },
            scrapeQueueStore = DesktopScrapeGraph.queueStore,
        )
    }
}

val engineModules: List<Module> = listOf(engineModule, lxSdkModule(), searchModule(), aiModule(), webdavCoreModule)
