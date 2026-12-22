package com.muses.player.engine

import com.muses.player.core.data.db.SongEntity
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.data.repository.PlayStatsDay
import com.muses.player.core.data.repository.PlayStatsRepository
import com.muses.player.core.data.repository.clientStatistics
import com.muses.player.core.data.repository.awaitRepositoryRevision
import com.muses.player.core.data.repository.RecentPlaysRepository
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.PlaybackStateRepository
import com.muses.player.core.data.repository.RoomSongRepository
import com.muses.player.core.lyrics.model.storedLyricLines
import com.muses.player.core.lyrics.model.timedLyricsJson
import com.muses.player.desktop.di.DesktopContainer
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.Song
import com.muses.player.core.model.libraryQualityLabel
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.core.model.playback.PlayerConfig
import com.muses.player.core.model.playback.QueueItem
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.model.playback.toRecentPlayEntry
import com.muses.player.core.model.playback.toSavedOnlineSong
import com.muses.player.core.model.scrape.LyricsSource
import com.muses.player.core.search.OnlineSearchSession
import com.muses.player.core.search.OnlineChartSession
import com.muses.player.core.search.OnlinePlaylistSession
import com.muses.player.core.search.http.SearchHttp
import com.muses.player.desktop.playback.DesktopWebDavStreamProxy
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.media.scanner.PlaybackLazyScan
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import java.io.File
import java.nio.file.Files
import java.nio.file.StandardCopyOption.REPLACE_EXISTING
import java.security.MessageDigest
import com.muses.player.download.MyGoDownloads
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/**
 * 为 MyGo 客户端提供曲库、播放地址和历史记录。
 */
class MusicEngine(
    private val online: OnlineTrackResolver,
    val search: OnlineSearchSession,
    private val searchHttp: SearchHttp,
    val charts: OnlineChartSession,
    val playlists: OnlinePlaylistSession,
    private val history: RecentPlaysRepository,
    val playbackPreferences: PlaybackPreferences,
    private val metadata: OnlineTrackMetadataResolver,
    private val playStats: PlayStatsRepository,
    downloads: (FavoriteSongsStore) -> MyGoDownloads,
) {
    private val webDav = DesktopWebDavStreamProxy(DesktopContainer.audioCache())
    private data class CachedPlaybackFile(val songId: String, val sourcePath: String, val file: File)
    @Volatile private var cachedPlaybackFile: CachedPlaybackFile? = null
    private val playbackState by lazy { PlaybackStateRepository(DesktopContainer.settingsStore) }
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val favorites by lazy {
        FavoriteSongsStore(DesktopContainer.settingsStore, RoomSongRepository(songDao, albumDao, artistDao), scope)
    }
    val downloadQueue by lazy { downloads(favorites) }

    suspend fun enqueueDownload(songId: String): JsonObject {
        val song = findPlaybackSong(songId) ?: search.find(songId) ?: error("曲目不存在，请刷新后重试")
        return downloadQueue.enqueue(song)
    }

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

    suspend fun lyrics(songId: String): JsonObject {
        val song = songDao.getById(songId)
        val stored = storedLyricLines(song?.lyrics, song?.lyricsFormat)
        val lines = if (stored.isEmpty() && songId.startsWith("online:")) {
            val track = OnlineTrackSession.find(songId) ?: findPlaybackSong(songId)
            val reference = track?.path?.let { OnlineTrackRef.parse(it) }
            reference?.let { metadata.lyricLines(it) }.orEmpty()
        } else stored
        return buildJsonObject {
            put("text", song?.lyrics)
            put("format", song?.lyricsFormat)
            put("source", song?.lyricsSource)
            put("lines", timedLyricsJson(lines))
        }
    }

    suspend fun favoriteSnapshot() = favorites.snapshot()

    suspend fun cover(songId: String, previewArtwork: String? = null): ByteArray? {
        val cover = if (songId.startsWith("download:")) {
            downloadQueue.taskArtwork(songId.removePrefix("download:"))
        } else {
            previewArtwork ?: charts.artwork(songId) ?: playlists.artwork(songId) ?: songDao.getById(songId)?.coverUri
                ?: OnlineTrackSession.find(songId)?.coverUri
                ?: search.find(songId)?.coverUri
                ?: favorites.state.value.savedOnlineSong(songId)?.coverUri
                ?: history.load().firstOrNull { it.songId == songId }?.coverUri
                ?: playStats.load().songs[songId]?.coverUri
        } ?: return null
        if (cover.startsWith("https://") || cover.startsWith("http://")) {
            return try {
                searchHttp.getImage(cover)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                null
            }
        }
        val file = java.io.File(cover)
        return if (file.isFile) file.readBytes() else null
    }

    suspend fun historyEntries(after: String?): JsonObject {
        val revision = history.updated.awaitRepositoryRevision(after)
            ?: return buildJsonObject { put("revision", after) }
        val entries = history.load().sortedByDescending { it.playedAt }
        return buildJsonObject {
            put("revision", revision)
            putJsonArray("entries") {
                for (entry in entries) add(buildJsonObject {
                    putJsonObject("song") {
                        put("id", entry.songId)
                        put("title", entry.title)
                        put("hasCover", !entry.coverUri.isNullOrBlank())
                    }
                    put("subtitle", entry.subtitle)
                    put("playedAt", entry.playedAt)
                })
            }
        }
    }

    suspend fun recordHistory(songId: String): JsonObject {
        val song = playbackSong(songId)
        val entry = song.toRecentPlayEntry(System.currentTimeMillis())
        history.record(entry)
        runCatching {
            playStats.recordPlay(entry.songId, entry.title, entry.subtitle, entry.coverUri, PlayStatsDay.of(entry.playedAt))
        }.onFailure { if (it is CancellationException) throw it }
        return buildJsonObject { }
    }

    suspend fun statistics(after: String?): JsonObject = playStats.clientStatistics(after)

    suspend fun addListenTime(listenMs: Long): JsonObject {
        require(listenMs > 0) { "无效的听歌时长" }
        playStats.addListenMs(listenMs, PlayStatsDay.of(System.currentTimeMillis()))
        return buildJsonObject { }
    }

    private suspend fun historyQueue(): List<String> {
        val entries = history.load().sortedByDescending { it.playedAt }
        val available = entries.map { it.songId }.chunked(900)
            .flatMap { songDao.getByIds(it) }.filterNot { it.missing }.map { it.id }.toHashSet()
        val online = OnlineTrackSession.findAll(entries.map { it.songId })
        return entries.mapNotNull { entry ->
            entry.songId.takeIf { it in available || it in online || entry.onlineSong() != null }
        }
    }

    suspend fun searchLibrary(keyword: String): JsonObject = search.searchLibrary(keyword, songDao, albumDao, artistDao)

    suspend fun searchFavorites(pageIds: List<String>): JsonObject = search.favoriteIds(pageIds, favorites)

    suspend fun searchLibraryLyrics(keyword: String): JsonObject = search.searchLibraryLyrics(keyword, songDao)

    suspend fun playbackQueue(
        songId: String, albumId: String?, artistId: String?, scope: String?, pageId: String?,
        songIds: List<String>? = null,
    ): JsonObject {
        val queue = when (scope) {
            "history" -> historyQueue()
            "favorites" -> favorites.snapshot().playableSongs.map { it.id }
            "search" -> search.queue(pageId.orEmpty(), songId).also(OnlineTrackSession::remember).map { it.id }
            "lyrics", "library-search" -> search.libraryQueue(pageId.orEmpty(), songId, songDao).map { it.id }
            else -> (songIds?.let { songDao.getPlayableInOrder(it) } ?: librarySongs(albumId, artistId)).map { it.id }
        }
        require(songId in queue) {
            if (scope == "history") "歌曲已不在曲库中" else "歌曲已不在当前列表"
        }
        return buildJsonObject {
            put("id", songId)
            putJsonArray("queue") {
                queue.forEach { add(JsonPrimitive(it)) }
            }
        }
    }

    private suspend fun playbackSong(songId: String): Song = findPlaybackSong(songId) ?: error("曲目不存在")

    suspend fun restorePlayback(): JsonObject {
        val snapshot = playbackState.readSnapshot()
        val config = playbackState.readConfig()
        val items = snapshot?.items.orEmpty()
        val ids = items.map(QueueItem::songId)
        val saved = snapshot?.restoreOnlineSongs(history.load()).orEmpty()
        OnlineTrackSession.remember(saved)
        val available = songDao.getPlayableInOrder(ids).map { it.id }.toSet() + saved.map { it.id }
        val original = snapshot?.originalOrder.orEmpty().ifEmpty { items }
        val ordered = if (config.shuffleEnabled) snapshot?.shuffleOrder ?: items else original
        val queue = ordered.map(QueueItem::songId).filter { it in available }
        val previous = snapshot?.currentSongId ?: items.getOrNull(snapshot?.currentIndex ?: -1)?.songId
        val current = previous?.takeIf { it in queue } ?: queue.firstOrNull()
        return buildJsonObject {
            put("songId", current)
            put("positionMs", if (current == previous) snapshot?.positionMs ?: 0L else 0L)
            put("repeatMode", config.repeatMode.wire)
            put("shuffleEnabled", config.shuffleEnabled)
            putJsonArray("original") { original.filter { it.songId in available }.forEach { add(JsonPrimitive(it.songId)) } }
            putJsonArray("queue") { queue.forEach { add(JsonPrimitive(it)) } }
        }
    }

    suspend fun savePlayback(
        original: List<String>, queue: List<String>, songId: String, positionMs: Long,
        shuffle: Boolean, repeat: String,
    ) {
        val onlineIds = queue.filter { it.startsWith("online:") }
        val saved = if (onlineIds.isEmpty()) emptyList() else {
            val previous = playbackState.readSnapshot()?.onlineSongs.orEmpty().associateBy { it.id }
            val session = OnlineTrackSession.findAll(onlineIds)
            onlineIds.mapNotNull { session[it]?.toSavedOnlineSong() ?: previous[it] }
        }
        playbackState.writeSession(
            PlaybackStateRepository.PlaybackSnapshot(
                items = queue.map(::QueueItem),
                originalOrder = original.map(::QueueItem),
                shuffleOrder = queue.takeIf { shuffle }?.map(::QueueItem),
                currentIndex = queue.indexOf(songId),
                currentSongId = songId.takeIf { it in queue },
                positionMs = positionMs.coerceAtLeast(0),
                onlineSongs = saved,
            ),
            PlayerConfig(RepeatMode.entries.firstOrNull { it.wire == repeat } ?: RepeatMode.ALL, shuffle),
        )
    }

    suspend fun queueTrack(songId: String): JsonObject {
        val track = findPlaybackSong(songId) ?: search.find(songId) ?: error("曲目已失效，请刷新列表")
        OnlineTrackSession.remember(listOf(track))
        return track.toJson()
    }

    suspend fun queueTracks(ids: List<String>): JsonObject = search.queueTracks(ids, songDao)

    suspend fun removeSourceHistory(ids: Set<String>): Boolean = runCatching { history.removeSongs(ids) }.isSuccess

    suspend fun removeSourceSongs(id: String): Set<String> {
        val ids = songDao.getBySource(id).map { it.id }.toSet()
        RoomSongRepository(songDao, albumDao, artistDao).deleteSourceSongs(id)
        return ids
    }

    private suspend fun findPlaybackSong(songId: String): Song? =
        songDao.getById(songId)?.takeUnless { it.missing }?.toDomain()
            ?: OnlineTrackSession.find(songId)
            ?: favorites.snapshot().savedOnlineSong(songId)
            ?: history.load().firstOrNull { it.songId == songId }?.onlineSong()

    suspend fun favoritesList(): JsonObject {
        val songs = favorites.snapshot().playableSongs
        return buildJsonObject { putJsonArray("songs") { songs.forEach { add(it.toJson()) } } }
    }

    suspend fun favorite(songId: String, liked: Boolean?): JsonObject {
        val song = findPlaybackSong(songId) ?: search.find(songId) ?: error("曲目已失效，请刷新列表")
        if (liked != null) favorites.setLiked(song, liked)
        val state = favorites.snapshot()
        return buildJsonObject {
            put("liked", state.isLiked(song))
            put("fixed", state.isInLibrary(song))
        }
    }

    suspend fun playbackSource(songId: String): JsonObject {
        val song = playbackSong(songId)
        val (kind, target) = when (song.sourceType) {
            SourceType.ONLINE -> {
                try {
                    val reference = requireNotNull(OnlineTrackRef.parse(song.path)) { "在线曲目地址无效" }
                    val preferred = reference.copy(quality = playbackPreferences.preferredQuality())
                    OnlineTrackSession.remember(listOf(song.copy(path = preferred.encode())))
                    "http" to online.resolve(preferred).url
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    throw IllegalStateException("在线音源解析失败，请检查音源脚本是否可用。", e)
                }
            }
            SourceType.WEBDAV -> {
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
            SourceType.LOCAL -> "file" to song.path
        }
        cachedPlaybackFile = if (song.sourceType == SourceType.WEBDAV && kind == "file") {
            CachedPlaybackFile(songId, song.path, File(target))
        } else null
        return buildJsonObject {
            put("song", song.toJson())
            put("sourceType", song.sourceType.name)
            putJsonObject("location") {
                put("kind", kind)
                put(if (kind == "file") "path" else "url", target)
            }
        }
    }

    suspend fun playbackFailure(songId: String): JsonObject {
        val song = songDao.getById(songId)
        val status = song?.takeIf { it.sourceType == SourceType.WEBDAV.name }
            ?.let { webDav.lastFailureStatus(it.path) }
        return buildJsonObject { put("status", status) }
    }

    suspend fun refreshPlaybackTags(songId: String): JsonObject = withContext(Dispatchers.IO) {
        val entity = songDao.getById(songId)?.takeUnless { it.missing } ?: return@withContext buildJsonObject {}
        val song = entity.toDomain()
        val cached = cachedPlaybackFile?.takeIf { it.songId == songId && it.sourcePath == song.path }?.file
        val probe = if (song.sourceType == SourceType.WEBDAV && cached == null) webDav.tagFile(song.path) else null
        val file = when (song.sourceType) {
            SourceType.LOCAL -> File(song.path)
            SourceType.WEBDAV -> cached ?: probe
            else -> null
        } ?: return@withContext buildJsonObject {}
        try {
            val tags = JaudiotaggerTagPort.readTags(file) ?: return@withContext buildJsonObject {}
            if (songDao.getById(songId) != entity) return@withContext buildJsonObject {}
            val cover = tags.cover?.takeIf { it.isNotEmpty() && song.metaSources?.cover == null }?.let { bytes ->
                val digest = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
                val directory = File(PlatformDirs.cacheDir(), "covers").apply { mkdirs() }
                val target = File(directory, "$digest.jpg")
                if (!target.isFile) {
                    val staged = Files.createTempFile(directory.toPath(), "playback-cover-", ".partial")
                    try {
                        Files.write(staged, bytes)
                        Files.move(staged, target.toPath(), REPLACE_EXISTING)
                    } finally {
                        Files.deleteIfExists(staged)
                    }
                }
                "file:///" + target.absolutePath.replace('\\', '/')
            }
            val merged = PlaybackLazyScan.merge(song, PlaybackLazyScan.FileTags(
                title = tags.title, artist = tags.artist, album = tags.album, lyrics = tags.lyrics,
                coverUri = cover, durationMs = tags.durationMs, audioQuality = tags.audioQuality,
            )) ?: PlaybackLazyScan.coverBackfill(song, cover) ?: return@withContext buildJsonObject {}
            val chosen = song.metaSources
            val keepLyrics = tags.lyrics.isNullOrBlank() && song.lyricsSource != LyricsSource.EMBEDDED
            val refreshed = merged.copy(
                title = if (chosen?.title != null) song.title else merged.title,
                artist = if (chosen?.artist != null) song.artist else merged.artist,
                album = if (chosen?.album != null) song.album else merged.album,
                coverUri = if (chosen?.cover != null) song.coverUri else cover ?: song.coverUri,
                lyrics = if (keepLyrics) song.lyrics else merged.lyrics,
                lyricsFormat = if (keepLyrics) song.lyricsFormat else merged.lyricsFormat,
                lyricsSource = if (keepLyrics) song.lyricsSource else merged.lyricsSource,
                metaSources = chosen,
            )
            if (refreshed == song || songDao.getById(songId) != entity) return@withContext buildJsonObject {}
            RoomSongRepository(songDao, albumDao, artistDao).upsert(refreshed)
            buildJsonObject { put("song", refreshed.toJson()) }
        } finally {
            probe?.delete()
        }
    }

    fun close() {
        scope.cancel()
        webDav.close()
    }

    private fun Song.toJson(): JsonObject = buildJsonObject {
        put("id", id)
        put("title", title)
        put("artist", artist)
        put("album", album)
        put("durationMs", durationMs)
        put("hasCover", !coverUri.isNullOrBlank())
        if (sourceType != SourceType.ONLINE) put("qualityLabel", libraryQualityLabel)
    }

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
        if (sourceType != SourceType.ONLINE.name) put("qualityLabel", libraryQualityLabel(audioQuality, path))
        put("sourceType", sourceType)
    }
}
