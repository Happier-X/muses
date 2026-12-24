package com.muses.player.feature.shell.di
import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.lyrics.LyricsMatcher
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.NoOpOnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.serialization.json.*
import org.koin.dsl.module

/** 下载与同步服务装配。 */
val shellModule = module {
    single { com.muses.player.sync.SyncStorage(get(), get(), get(), get()) }
    single { com.muses.player.core.download.DownloadQueueStore(get()) }
    single { com.muses.player.core.data.repository.FavoriteSongsStore(get()) }
    single { com.muses.player.download.DownloadManager(get(), get(), get(), get(), get(), get(),
        getOrNull<OnlineTrackMetadataResolver>() ?: NoOpOnlineTrackMetadataResolver,
        getOrNull<LyricsMatcher>(), com.muses.player.download.createDownloadStorage(get()),
        transfer = get<MyGoCatalog>().request,
        runningChanged = { com.muses.player.download.keepDownloadsRunning(it) },
        urlProbe = getOrNull(), errorLog = getOrNull(), candidateProvider = getOrNull(),
        scrapeUploads = com.muses.player.core.scrape.writeback.PendingScrapeUploads.shared,
        scrapeUploadClient = getOrNull(), uploadedAudioInvalidator = getOrNull(), scrapeQueueStore = getOrNull()) }
}

fun catalogModule(request: suspend (ByteArray) -> ByteArray) = module {
    single { MyGoCatalog(request) }
    single<OnlinePlayableUrlProbe> { get<MyGoCatalog>() }
    single<OnlineTrackCandidateProvider> { get<MyGoCatalog>() }
}

/** 只负责宿主模型与 Go 目录之间的转换，复用播放快照的引用格式。 */
class MyGoCatalog(val request: suspend (ByteArray) -> ByteArray) :
    OnlinePlayableUrlProbe, OnlineTrackCandidateProvider {
    override suspend fun canOpen(url: String) = canOpen(url, null)

    override suspend fun canOpen(url: String, expectedDurationMs: Long?) =
        NativeApi.probe(send = request, url = url, expectedMs = expectedDurationMs ?: 0)

    override suspend fun candidates(ref: OnlineTrackRef, platforms: List<String>): List<OnlineTrackRef> =
        hostAttempt({
            NativeApi.candidates(send = request, platform = ref.platform, musicInfoJson = ref.musicInfoJson, platforms = platforms).map {
                ref.copy(platform = it.platform, musicInfoJson = it.musicInfoJson)
            }
        }) { _ -> emptyList() }

    suspend fun find(id: String): Song? = if (!id.startsWith("online:")) null else
        OnlineTrackSession.decodeSaved(NativeApi.trackIds(send = request, ids = listOf(id))).firstOrNull()

    suspend fun favoriteCandidates(pageIds: List<String>, favorites: FavoriteSongsStore) =
        favorites.selectionData(if (pageIds.isEmpty()) emptyList() else OnlineTrackSession.decodeSaved(NativeApi.trackPages(send = request, pages = pageIds)))

    suspend fun onlineTracks(body: JsonObject) = OnlineTrackSession.exchange(body)
}
