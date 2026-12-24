package com.muses.player.engine
import com.muses.player.core.scrape.NativeApi
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.model.online.encode
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.lyrics.model.timedLyricsJson
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.Song
import com.muses.player.core.model.libraryQualityLabel
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.feature.shell.di.MyGoCatalog
import com.muses.player.download.MyGoDownloads
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 为 MyGo 客户端提供曲库、播放地址和历史记录。
 */
class MusicEngine(
    private val online: OnlineTrackResolver,
    val search: MyGoCatalog,
    val playbackPreferences: PlaybackPreferences,
    private val metadata: OnlineTrackMetadataResolver,
    downloads: () -> MyGoDownloads,
) {
    internal val favorites by lazy { FavoriteSongsStore(engineSettings) }
    val downloadQueue by lazy { downloads() }

    suspend fun lyrics(songId: String): JsonObject {
        val track = findPlaybackSong(songId, "lyrics")
        val reference = track?.path?.let { parseOnlineTrack(it) }
        val lines = reference?.let { metadata.lyricLines(it) }.orEmpty()
        return buildJsonObject {
            put("lines", timedLyricsJson(lines))
        }
    }

    private suspend fun playbackSong(songId: String): Song = findPlaybackSong(songId) ?: HostNotice.TrackMissing.fail()

    suspend fun queueTrack(songId: String): JsonObject {
        val track = findPlaybackSong(songId, "selection") ?: HostNotice.TrackExpired.fail()
        OnlineTrackSession.remember(listOf(track))
        return track.playerData("track")
    }

    suspend fun removeSourceSongs(id: String) = GoLibrary.removeSourceSongs(id)

    internal suspend fun recentTrack(id: String) =
        NativeApi.listeningHistory(send = CatalogClient::request, ids = listOf(id)).firstOrNull()?.onlineSong()

    private suspend fun findPlaybackSong(songId: String, purpose: String = "playback") =
        search.lookup(songId, favorites, false, purpose) { recentTrack(songId) }

    suspend fun playbackSource(songId: String): JsonObject {
        val song = playbackSong(songId)
        val resolved = if (song.sourceType == SourceType.ONLINE) {
                hostAttempt({
                    val reference = requireNotNull(parseOnlineTrack(song.path)) { HostNotice.OnlineAddress.text }
                    val preferred = reference.copy(quality = playbackPreferences.preferredQuality())
                    OnlineTrackSession.remember(listOf(song.copy(path = preferred.encode())))
                    online.resolve(preferred).url
                }) { e ->
                    throw IllegalStateException(HostNotice.ResolveRetry.text, e)
                }
        } else null
        return song.playerData("source", resolved)
    }
}

private fun Song.playerData(method: String, resolved: String? = null): JsonObject {
    val result = HostApi.Media.playerCommand(
        method = method,
        song = this@playerData.copy(lyrics = null),
        resolved = resolved,
        label = libraryQualityLabel,
    )
    result["error"]?.let { error(it.jsonPrimitive.content) }
    return result
}
