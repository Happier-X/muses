package com.muses.player.feature.shell.di

import com.muses.player.core.lyrics.LyricsMatcher
import com.muses.player.core.model.online.NoOpOnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.playback.SavedOnlineSong
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.*
import org.koin.dsl.module

/** 下载与同步服务装配。 */
val shellModule = module {
    single { com.muses.player.sync.SyncStorage(get(), get(), get(), get(), get(), get()) }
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

fun catalogModule(request: suspend (ByteArray) -> ByteArray) = module {
    single { MyGoCatalog(request) }
    single<OnlinePlayableUrlProbe> { get<MyGoCatalog>() }
    single<OnlineTrackCandidateProvider> { get<MyGoCatalog>() }
}

/** 只负责宿主模型与 Go 目录之间的转换，复用播放快照的引用格式。 */
class MyGoCatalog(private val request: suspend (ByteArray) -> ByteArray) :
    OnlinePlayableUrlProbe, OnlineTrackCandidateProvider {
    private suspend fun call(op: String, body: JsonObjectBuilder.() -> Unit) =
        request(buildJsonObject { put("op", op); body() }.toString().encodeToByteArray())

    override suspend fun canOpen(url: String) = canOpen(url, null)

    override suspend fun canOpen(url: String, expectedDurationMs: Long?) =
        call("probe") {
            put("url", url)
            put("expectedMs", expectedDurationMs ?: 0)
        }.singleOrNull() == 1.toByte()

    suspend fun image(url: String) = call("image") { put("url", url) }.takeIf { it.isNotEmpty() }

    override suspend fun candidates(ref: OnlineTrackRef, platforms: List<String>): List<OnlineTrackRef> =
        try {
            val data = call("candidates") {
                put("platform", ref.platform)
                put("musicInfoJson", ref.musicInfoJson)
                putJsonArray("platforms") { platforms.forEach { add(it) } }
            }
            Json.parseToJsonElement(data.decodeToString()).jsonArray.map {
                val row = it.jsonObject
                ref.copy(platform = row.getValue("platform").jsonPrimitive.content,
                    musicInfoJson = row.getValue("musicInfoJson").jsonPrimitive.content)
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            emptyList()
        }

    private suspend fun tracks(key: String, values: List<String>): List<Song> {
        if (values.isEmpty()) return emptyList()
        val data = call("tracks") { putJsonArray(key) { values.forEach { add(it) } } }
        return Json.decodeFromString<List<SavedOnlineSong>>(data.decodeToString()).mapNotNull { it.toSong() }
    }

    suspend fun find(id: String): Song? =
        if (id.startsWith("online:")) tracks("ids", listOf(id)).firstOrNull() else null

    suspend fun queue(pageId: String, songId: String): List<Song> =
        tracks("pages", listOf(pageId)).also { rows ->
            require(rows.any { it.id == songId }) { "曲目列表已失效，请刷新页面" }
        }

    suspend fun favoriteCandidates(pageIds: List<String>, favorites: FavoriteSongsStore) =
        favorites.selectionData(tracks("pages", pageIds))

    suspend fun queueTracks(ids: List<String>): JsonObject {
        val online = ids.distinct().filter { it.startsWith("online:") }
        val active = OnlineTrackSession.findAll(online)
        val pending = tracks("ids", online.filterNot { it in active }).associateBy { it.id }
        return buildJsonObject {
            putJsonArray("songs") {
                online.forEach { id ->
                    val track = active[id] ?: pending[id] ?: return@forEach
                    add(buildJsonObject {
                        put("id", id)
                        put("title", track.title)
                        put("artist", track.artist)
                        put("album", track.album)
                        put("durationMs", track.durationMs)
                        put("hasCover", !track.coverUri.isNullOrBlank())
                    })
                }
            }
        }
    }
}
