package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.normalizeSongIdentity
import com.muses.player.core.model.sameSong
import com.muses.player.core.model.download.DownloadTrack
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.stateIn
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import java.security.MessageDigest

@Serializable
data class FavoriteSelection(val track: DownloadTrack, val liked: Boolean)

data class FavoriteSongsState(
    val selections: List<FavoriteSelection> = emptyList(),
    val library: List<Song> = emptyList(),
    val loaded: Boolean = false,
) {
    fun isInLibrary(song: Song): Boolean = library.any { sameSong(it, song) }

    fun isLiked(song: Song): Boolean = isInLibrary(song) ||
        selections.lastOrNull { sameSong(it.track.toSong(), song) }?.liked == true

    suspend fun likedSongIds(songs: List<Song>): List<String> {
        val context = currentCoroutineContext()
        val ids = library.mapTo(hashSetOf()) { it.id }
        val byTitle = library.groupBy { normalizeSongIdentity(it.title) }
        val saved = selections.map { it.track.toSong() to it.liked }
        return songs.mapNotNull { song ->
            context.ensureActive()
            val liked = song.id in ids ||
                byTitle[normalizeSongIdentity(song.title)].orEmpty().any { sameSong(it, song) } ||
                saved.lastOrNull { sameSong(it.first, song) }?.second == true
            song.id.takeIf { liked }
        }
    }

    /** 仅手动收藏的在线歌曲需要下载；同曲跨平台只保留一份。 */
    val missingOnlineSongs: List<Song> get() = buildList {
        selections.filter { it.liked }.forEach { selection ->
            val song = selection.track.toSong()
            if (OnlineTrackRef.parse(song.path) != null && library.none { sameSong(it, song) } && none { sameSong(it, song) }) add(song)
        }
    }

    /** 曲库中的版本优先，线上快照补充尚未入库的收藏。 */
    val playableSongs: List<Song> get() = library + missingOnlineSongs

    fun savedOnlineSong(id: String): Song? =
        selections.lastOrNull { it.track.id == id && OnlineTrackRef.parse(it.track.reference) != null }
            ?.track?.toSong()
}

/** 喜欢标记独立持久化，保存在线曲目快照；曲库歌曲固定喜欢。 */
class FavoriteSongsStore(
    private val dataStore: DataStore<Preferences>,
    songs: SongRepository,
    scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Default),
) {
    private val key = stringPreferencesKey("favorite_songs_v1")
    private val json = Json { ignoreUnknownKeys = true }
    private fun decode(prefs: Preferences): List<FavoriteSelection> =
        prefs[key]?.let { json.decodeFromString(it) } ?: emptyList()
    internal suspend fun selections(): List<FavoriteSelection> = decode(dataStore.data.first())
    private val snapshots = combine(dataStore.data, songs.observeSongs()) { prefs, library ->
        FavoriteSongsState(decode(prefs), library.filter { it.sourceType != SourceType.ONLINE }, loaded = true)
    }
    val state = snapshots.stateIn(scope, SharingStarted.Eagerly, FavoriteSongsState())
    suspend fun snapshot(): FavoriteSongsState = snapshots.first()

    // 版本同时绑定收藏内容与操作目标，防止旧位置指向另一条记录。
    private fun revision(prefs: Preferences, track: DownloadTrack): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(prefs[key].orEmpty().encodeToByteArray())
        digest.update(0.toByte())
        return digest.digest(json.encodeToString(track).encodeToByteArray()).joinToString("") { "%02x".format(it) }
    }

    /** 只传匹配所需字段，在线引用和歌词留在原仓库。 */
    suspend fun selectionData(targets: List<Song>): JsonObject {
        val prefs = dataStore.data.first()
        return buildJsonObject {
            if (targets.size == 1) put("revision", revision(prefs, DownloadTrack.from(targets.single())))
            putJsonArray("targets") {
                for (song in targets) add(buildJsonObject {
                    put("id", song.id)
                    put("title", song.title)
                    put("artist", song.artist)
                })
            }
            putJsonArray("saved") {
                for ((track, liked) in decode(prefs)) add(buildJsonObject {
                    put("id", track.id)
                    put("title", track.title)
                    put("artist", track.artist)
                    put("liked", liked)
                })
            }
        }
    }

    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {
        val expected = body.getValue("revision").jsonPrimitive.content
        val liked = body.getValue("liked").jsonPrimitive.boolean
        val replace = body.getValue("replace").jsonArray.map { it.jsonPrimitive.int }.toSet()
        val track = DownloadTrack.from(song)
        var committed = false
        dataStore.edit { prefs ->
            if (revision(prefs, track) != expected) return@edit
            val saved = decode(prefs)
            require(replace.all { it in saved.indices }) { "收藏位置已失效" }
            val updated = saved.filterIndexed { index, _ -> index !in replace } + FavoriteSelection(track, liked)
            prefs[key] = json.encodeToString(updated)
            committed = true
        }
        return buildJsonObject { put("committed", committed) }
    }

    suspend fun setLiked(song: Song, liked: Boolean): Boolean {
        if (!liked && snapshot().isInLibrary(song)) return false
        dataStore.edit { prefs ->
            val updated = decode(prefs).filterNot { sameSong(it.track.toSong(), song) } +
                FavoriteSelection(DownloadTrack.from(song), liked)
            prefs[key] = json.encodeToString(updated)
        }
        return true
    }
}
