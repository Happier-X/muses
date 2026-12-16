package com.muses.player.engine

import com.muses.player.core.data.db.SongEntity
import com.muses.player.core.lyrics.model.NeteaseLyricParser
import com.muses.player.core.lyrics.parser.LrcLyricsParser
import com.muses.player.core.lyrics.parser.QQMusicQrcLyricsParser
import com.muses.player.core.lyrics.parser.TtmlLyricsParser
import com.muses.player.desktop.di.DesktopContainer
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.desktop.playback.DesktopWebDavStreamProxy
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/**
 * 读取旧版 Room 曲库，为 Rust 解析音源并为状态补充曲目详情。
 */
class MusicEngine(private val online: OnlineTrackResolver) {
    private val webDav = DesktopWebDavStreamProxy(DesktopContainer.audioCache())

    private val songDao get() = DesktopContainer.database().songDao()
    private val albumDao get() = DesktopContainer.database().albumDao()
    private val artistDao get() = DesktopContainer.database().artistDao()

    suspend fun songs(
        query: String,
        offset: Int,
        limit: Int,
        albumId: String?,
        artistId: String?,
    ): JsonObject {
        val matched = librarySongs(albumId, artistId).filter { query.isBlank() || it.matches(query) }
        val page = matched.drop(offset).take(if (limit > 0) limit else matched.size)
        return buildJsonObject {
            put("total", matched.size)
            putJsonArray("songs") { page.forEach { add(it.toJson()) } }
        }
    }

    private suspend fun librarySongs(albumId: String?, artistId: String?): List<SongEntity> {
        val related = when {
            albumId != null -> albumDao.getAlbumWithSongs(albumId)?.songs.orEmpty()
            artistId != null -> artistDao.getArtistWithSongs(artistId)?.songs.orEmpty()
            else -> return songDao.getAll()
        }
        return related.filterNot { it.missing }
            .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { song: SongEntity -> song.title }.thenBy { it.id })
    }

    suspend fun albums(): JsonObject {
        val list = albumDao.observeAll().first()
        val covers = albumDao.coverSongs().associate { it.collectionId to it.songId }
        return buildJsonObject {
            putJsonArray("albums") {
                list.forEach { album ->
                    add(
                        buildJsonObject {
                            put("id", album.id)
                            put("title", album.title)
                            put("artist", album.artist)
                            put("year", album.year)
                            put("songCount", album.songCount)
                            put("coverSongId", covers[album.id])
                        },
                    )
                }
            }
        }
    }

    suspend fun artists(): JsonObject {
        val list = artistDao.observeAll().first()
        val covers = artistDao.coverSongs().associate { it.collectionId to it.songId }
        return buildJsonObject {
            putJsonArray("artists") {
                list.forEach { artist ->
                    add(
                        buildJsonObject {
                            put("id", artist.id)
                            put("name", artist.name)
                            put("songCount", artist.songCount)
                            put("coverSongId", covers[artist.id])
                        },
                    )
                }
            }
        }
    }

    suspend fun state(state: JsonObject): JsonObject {
        val song = state["songId"]?.jsonPrimitive?.contentOrNull?.let { songDao.getById(it) }
        return buildJsonObject {
            state.forEach { (key, value) -> put(key, value) }
            song?.let { put("song", it.toJson()) }
        }
    }

    suspend fun lyrics(songId: String): JsonObject {
        val song = songDao.getById(songId) ?: return buildJsonObject { put("text", null as String?) }
        val lines = song.lyrics?.takeIf { it.isNotBlank() }?.let { text ->
            when (song.lyricsFormat) {
                "ttml" -> TtmlLyricsParser.parse(text).lines
                "qrc" -> QQMusicQrcLyricsParser.parse(text).lines
                "yrc" -> NeteaseLyricParser.parseYrc(text)
                else -> LrcLyricsParser.parse(text).lines
            }
        }.orEmpty()
        return buildJsonObject {
            put("text", song.lyrics)
            put("format", song.lyricsFormat)
            put("source", song.lyricsSource)
            putJsonArray("lines") {
                lines.forEach { line ->
                    add(buildJsonObject {
                        put("timeMs", line.timeMs)
                        put("text", line.text)
                    })
                }
            }
        }
    }

    suspend fun cover(songId: String): ByteArray? {
        val cover = songDao.getById(songId)?.coverUri ?: return null
        val file = java.io.File(cover)
        return if (file.isFile) file.readBytes() else null
    }

    suspend fun playbackQueue(songId: String, albumId: String?, artistId: String?): JsonObject {
        val songs = librarySongs(albumId, artistId)
        require(songs.any { it.id == songId }) { "曲目已不在当前列表" }
        return buildJsonObject {
            put("id", songId)
            putJsonArray("queue") {
                songs.forEach { add(JsonPrimitive(it.id)) }
            }
        }
    }

    suspend fun playbackSource(songId: String): JsonObject {
        val song = requireNotNull(songDao.getById(songId)) { "曲目不存在" }
        val (kind, target) = when (song.sourceType) {
            SourceType.ONLINE.name -> {
                val reference = requireNotNull(OnlineTrackRef.parse(song.path)) { "在线曲目地址无效" }
                "http" to online.resolve(reference).url
            }
            SourceType.WEBDAV.name -> {
                val source = DesktopContainer.database().sourceDao().getById(song.sourceId)
                val username = requireNotNull(source?.username) { "WebDAV 缺少用户名" }
                val password = requireNotNull(DesktopContainer.credentials().getPassword(song.sourceId)) {
                    "WebDAV 缺少密码"
                }
                val authorization = "Basic " + java.util.Base64.getEncoder()
                    .encodeToString("$username:$password".toByteArray(Charsets.UTF_8))
                val cached = webDav.validatedCache(song.path, authorization)
                if (cached != null) "file" to cached.absolutePath
                else "http" to webDav.open(song.path, authorization)
            }
            else -> "file" to song.path
        }
        return buildJsonObject {
            put("durationMs", song.durationMs.coerceAtLeast(0))
            putJsonObject("location") {
                put("kind", kind)
                put(if (kind == "file") "path" else "url", target)
            }
        }
    }

    fun close() = webDav.close()

    private fun SongEntity.matches(query: String): Boolean {
        val q = query.trim()
        return title.contains(q, ignoreCase = true) ||
            artist?.contains(q, ignoreCase = true) == true ||
            albumTitle?.contains(q, ignoreCase = true) == true
    }

    private fun SongEntity.toJson(): JsonObject = buildJsonObject {
        put("id", id)
        put("title", title)
        put("artist", artist)
        put("album", albumTitle)
        put("durationMs", durationMs)
        put("hasCover", coverUri != null)
        put("audioQuality", audioQuality)
        put("sourceType", sourceType)
    }
}
