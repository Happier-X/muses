package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.download.FavoriteCommit
import com.muses.player.core.download.QueueBookmark
import com.muses.player.core.download.TrackKey
import com.muses.player.core.download.brief
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTrack
import com.muses.player.core.model.download.downloadTrack
import com.muses.player.core.model.download.toSong
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult
import com.muses.player.core.scrape.payload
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
    private val key = stringPreferencesKey("favorite_songs_v1")
    private val json = Json { ignoreUnknownKeys = true }
    private fun decode(prefs: Preferences): List<FavoriteSelection> =
        prefs[key]?.let { json.decodeFromString(it) } ?: emptyList()
    internal suspend fun selections(): List<FavoriteSelection> = decode(dataStore.data.first())
    val changes = dataStore.data.map { it[key] }.distinctUntilChanged().map { Unit }

    suspend fun savedOnlineSongs(): Map<String, Song> = buildMap {
        val saved = selections()
        val online = hostResult<List<Int>>(HostApi.queueOnlineFavorites(references = payload(saved.map { it.track.reference })))
        online.forEach { saved[it].track.run { put(id, toSong()) } }
    }

    private fun revision(prefs: Preferences, track: DownloadTrack): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(prefs[key].orEmpty().encodeToByteArray())
        digest.update(0.toByte())
        return digest.digest(json.encodeToString(track).encodeToByteArray()).joinToString("") { "%02x".format(it) }
    }

    /** 只传匹配所需字段，在线引用和歌词留在原仓库。 */
    suspend fun selectionData(targets: List<Song>): JsonObject {
        val prefs = dataStore.data.first()
        return hostResult(HostApi.favoriteSelection(
            revision = targets.singleOrNull()?.let { revision(prefs, it.downloadTrack()) },
            targets = payload(targets.map { TrackKey(it.id, it.title, it.artist) }),
            saved = payload(decode(prefs).map { (t, liked) -> QueueBookmark(t.brief(), liked) })
        ))
    }

    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {
        val track = song.downloadTrack()
        var committed = false
        dataStore.edit { prefs ->
            val saved = decode(prefs)
            val plan = requireNotNull(hostResult<FavoriteCommit?>(HostApi.queueCommitFavorite(
                revision = revision(prefs, track),
                request = body,
                count = saved.size,
            ))) { "收藏位置已失效" }
            if (!plan.committed) return@edit
            prefs[key] = json.encodeToString(plan.keep.map(saved::get) + FavoriteSelection(track, plan.liked))
            committed = true
        }
        return buildJsonObject { put("committed", committed) }
    }
}
