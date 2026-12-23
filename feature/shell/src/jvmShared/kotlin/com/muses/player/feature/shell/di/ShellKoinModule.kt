package com.muses.player.feature.shell.di

import com.muses.player.core.lyrics.LyricsMatcher
import com.muses.player.core.model.online.NoOpOnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import org.koin.dsl.module

/** 下载与同步服务装配。 */
val shellModule = module {
    single { com.muses.player.sync.WebDavSyncManager(get(), get(), get(), get(), get(), get(), get(), scriptRepository = get()) }
    single { com.muses.player.core.download.DownloadQueueStore(get()) }
    single { com.muses.player.core.data.repository.FavoriteSongsStore(get(), get()) }
    single { com.muses.player.download.DownloadManager(get(), get(), get(), get(), get(), get(),
        getOrNull<OnlineTrackMetadataResolver>() ?: NoOpOnlineTrackMetadataResolver,
        getOrNull<LyricsMatcher>(), com.muses.player.download.createDownloadStorage(get()),
        runningChanged = { com.muses.player.download.keepDownloadsRunning(it) },
        urlProbe = getOrNull(), errorLog = getOrNull(), candidateProvider = getOrNull(),
        scrapeUploads = com.muses.player.core.scrape.writeback.PendingScrapeUploads.shared,
        scrapeUploadClient = getOrNull(), uploadedAudioInvalidator = getOrNull(), scrapeQueueStore = getOrNull()) }
}
