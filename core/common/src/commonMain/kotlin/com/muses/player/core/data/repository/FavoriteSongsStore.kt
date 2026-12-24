package com.muses.player.core.data.repository
import com.muses.player.core.scrape.HostNotice
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import com.muses.player.core.download.bookmarks
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTrack
import com.muses.player.core.model.download.downloadTrack
import com.muses.player.core.model.download.toSong
import com.muses.player.core.model.trackKey
import com.muses.player.core.model.download.trackKey
import com.muses.player.core.scrape.HostApi
import java.security.MessageDigest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.*
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

class FavoriteSongsStore(private val dataStore: DataStore<Preferences>) {
    private val savedSongs = SavedData.favorites
    internal suspend fun selections() = savedSongs.load(dataStore)
    val changes = dataStore.data.map { it[savedSongs.key] }.distinctUntilChanged().map { Unit }

    suspend fun savedOnlineSongs(): Map<String, Song> = buildMap {
        val saved = selections()
        val online = HostApi.Library.queueOnlineFavorites(references = saved.map { it.track.reference })
        online.forEach { saved[it].track.run { put(id, toSong()) } }
    }

    private fun revision(prefs: Preferences, track: DownloadTrack): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(prefs[savedSongs.key].orEmpty().encodeToByteArray())
        digest.update(0.toByte())
        return digest.digest(Json.encodeToString(track).encodeToByteArray()).joinToString("") { "%02x".format(it) }
    }

    /** 只传匹配所需字段，在线引用和歌词留在原仓库。 */
    suspend fun selectionData(targets: List<Song>): JsonObject {
        val prefs = dataStore.data.first()
        return HostApi.Library.favoriteSelection(
            revision = targets.singleOrNull()?.let { revision(prefs, it.downloadTrack()) },
            targets = targets.map { it.trackKey() },
            saved = savedSongs.read(prefs).bookmarks()
        )
    }

    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {
        val track = song.downloadTrack()
        val committed = savedSongs.transact(dataStore) { prefs, saved ->
            val edit = requireNotNull(HostApi.Library.queueCommitFavorite(revision(prefs, track), body, saved.size)) {
                HostNotice.FavoriteExpired.text
            }
            val next = if (edit.committed) edit.keep.map(saved::get) + FavoriteSelection(track, edit.liked) else null
            next to edit.committed
        }
        return buildJsonObject { put("committed", committed) }
    }
}
