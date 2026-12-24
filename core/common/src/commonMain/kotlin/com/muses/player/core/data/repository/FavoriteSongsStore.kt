package com.muses.player.core.data.repository

import com.muses.player.core.scrape.HostNotice

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.download.QueueBookmark
import com.muses.player.core.download.TrackKey
import com.muses.player.core.download.brief
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTrack
import com.muses.player.core.model.download.downloadTrack
import com.muses.player.core.model.download.toSong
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
            targets = targets.map { TrackKey(it.id, it.title, it.artist) },
            saved = savedSongs.read(prefs).map { (t, liked) -> QueueBookmark(t.brief(), liked) }
        )
    }

    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {
        val track = song.downloadTrack()
        var committed = false
        dataStore.edit { prefs ->
            val saved = savedSongs.read(prefs)
            val plan = requireNotNull(HostApi.Library.queueCommitFavorite(
                revision = revision(prefs, track),
                request = body,
                count = saved.size,
            )) { HostNotice.FavoriteExpired.text }
            if (!plan.committed) return@edit
            savedSongs.write(prefs, plan.keep.map(saved::get) + FavoriteSelection(track, plan.liked))
            committed = true
        }
        return buildJsonObject { put("committed", committed) }
    }
}
