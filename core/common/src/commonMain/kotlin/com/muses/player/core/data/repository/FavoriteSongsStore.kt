package com.muses.player.core.data.repository

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTrack
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.security.MessageDigest

@Serializable
data class FavoriteSelection(val track: DownloadTrack, val liked: Boolean)

class FavoriteSongsStore(private val dataStore: DataStore<Preferences>) {
    private val key = stringPreferencesKey("favorite_songs_v1")
    private val json = Json { ignoreUnknownKeys = true }
    private fun decode(prefs: Preferences): List<FavoriteSelection> =
        prefs[key]?.let { json.decodeFromString(it) } ?: emptyList()
    internal suspend fun selections(): List<FavoriteSelection> = decode(dataStore.data.first())
    val changes = dataStore.data.map { it[key] }.distinctUntilChanged().map { Unit }

    suspend fun savedOnlineSongs(): Map<String, Song> = buildMap {
        val saved = selections()
        val online = workflow<List<Int>>("queue") {
            put("cmd", "onlineFavorites")
            put("references", payload(saved.map { it.track.reference }))
        }
        online.forEach { saved[it].track.run { put(id, toSong()) } }
    }

    private fun revision(prefs: Preferences, track: DownloadTrack): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(prefs[key].orEmpty().encodeToByteArray())
        digest.update(0.toByte())
        return digest.digest(json.encodeToString(track).encodeToByteArray()).joinToString("") { "%02x".format(it) }
    }

    /** 只传匹配所需字段，在线引用和歌词留在原仓库。 */
    @Serializable
    private data class Candidate(val id: String, val title: String, val artist: String?)

    @Serializable
    private data class Saved(val track: Candidate, val liked: Boolean)

    suspend fun selectionData(targets: List<Song>): JsonObject {
        val prefs = dataStore.data.first()
        return workflow("queue") {
            put("cmd", "favoriteSelection")
            targets.singleOrNull()?.let { put("revision", revision(prefs, DownloadTrack.from(it))) }
            put("targets", payload(targets.map { Candidate(it.id, it.title, it.artist) }))
            put("saved", payload(decode(prefs).map { (t, liked) -> Saved(Candidate(t.id, t.title, t.artist), liked) }))
        }
    }

    @Serializable
    private data class Commit(val committed: Boolean, val keep: List<Int> = emptyList(), val liked: Boolean = false)

    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {
        val track = DownloadTrack.from(song)
        var committed = false
        dataStore.edit { prefs ->
            val saved = decode(prefs)
            val plan = requireNotNull(workflow<Commit?>("queue") {
                put("cmd", "commitFavorite")
                put("revision", revision(prefs, track))
                put("request", body)
                put("count", saved.size)
            }) { "收藏位置已失效" }
            if (!plan.committed) return@edit
            prefs[key] = json.encodeToString(plan.keep.map(saved::get) + FavoriteSelection(track, plan.liked))
            committed = true
        }
        return buildJsonObject { put("committed", committed) }
    }
}
