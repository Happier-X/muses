package com.muses.player.engine
import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.model.online.encode
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.model.playback.RecentPlayEntry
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
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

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
    private val favorites by lazy { FavoriteSongsStore(engineSettings) }
    val downloadQueue by lazy { downloads() }

    suspend fun enqueueDownload(songId: String): JsonObject {
        val song = findPlaybackSong(songId) ?: search.find(songId) ?: HostNotice.TrackRefresh.fail()
        return downloadQueue.enqueue(song)
    }

    suspend fun lyrics(songId: String): JsonObject {
        val track = OnlineTrackSession.find(songId) ?: findPlaybackSong(songId)
        val reference = track?.path?.let { parseOnlineTrack(it) }
        val lines = reference?.let { metadata.lyricLines(it) }.orEmpty()
        return buildJsonObject {
            put("lines", timedLyricsJson(lines))
        }
    }

    suspend fun searchFavorites(pageIds: List<String>): JsonObject = search.favoriteCandidates(pageIds, favorites)

    private suspend fun playbackSong(songId: String): Song = findPlaybackSong(songId) ?: HostNotice.TrackMissing.fail()

    suspend fun onlineTracks(body: JsonObject) = search.onlineTracks(body)

    suspend fun queueTrack(songId: String): JsonObject {
        val track = findPlaybackSong(songId) ?: search.find(songId) ?: HostNotice.TrackExpired.fail()
        OnlineTrackSession.remember(listOf(track))
        return track.playerData("track")
    }

    suspend fun removeSourceSongs(id: String) = GoLibrary.removeSourceSongs(id)

    private suspend fun findPlaybackSong(songId: String): Song? =
        GoLibrary.playable(songId)
            ?: OnlineTrackSession.find(songId)
            ?: favorites.savedOnlineSongs().get(songId)
            ?: NativeApi.listeningHistory(send = CatalogClient::request, ids = listOf(songId)).firstOrNull()?.onlineSong()

    suspend fun favorite(songId: String, body: JsonObject): JsonObject {
        val song = findPlaybackSong(songId) ?: search.find(songId) ?: HostNotice.TrackExpired.fail()
        return if ("liked" in body) favorites.commitSelection(song, body) else favorites.selectionData(listOf(song))
    }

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
