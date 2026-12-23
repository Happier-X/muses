package com.muses.player.engine

import androidx.room.immediateTransaction
import androidx.room.useWriterConnection
import kotlinx.serialization.json.*
import com.muses.player.core.data.db.MusesDatabase
import com.muses.player.core.data.db.SongTags
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.RoomSongRepository
import com.muses.player.core.data.repository.RoomSourceRepository
import com.muses.player.core.data.repository.ScanMergeResult
import com.muses.player.core.data.repository.removeLibrarySource
import com.muses.player.core.media.scanner.WebDavLibraryScanner
import com.muses.player.core.model.Song
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.scrape.LyricsSource
import java.nio.file.Files
import java.nio.file.Path
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

internal class LocalFolderLibrary(private val database: MusesDatabase) {
    private val sourceRepo = RoomSourceRepository(database.sourceDao())
    private val songDao = database.songDao()
    private val songRepo = RoomSongRepository(songDao, database.albumDao(), database.artistDao())
    private val scanLock = Mutex()
    suspend fun sources(): List<Source> = sourceRepo.observeSources().first()

    suspend fun remove(id: String): Set<String> = scanLock.withLock { database.removeLibrarySource(id, SourceType.LOCAL) }

    suspend fun edit(id: String, name: String, path: String?): String = withContext(Dispatchers.IO) {
        scanLock.withLock {
            val source = localSource(id)
            val title = name.trim()
            require(title.isNotEmpty() && title.length <= 80) { "音源名称应为 1 至 80 个字符" }
            val root = path?.let(::resolveFolder)
            if (root != null) requireIndependentFolder(root, localSources().filterNot { it.id == id })
            sourceRepo.upsert(source.copy(name = title, path = root?.toString() ?: source.path, updatedAt = System.currentTimeMillis()))
            if (root != null && root.toString() != source.path) "已更新音源目录，请扫描以刷新曲库" else "已更新音源名称"
        }
    }

    private suspend fun target(id: String?, path: String): Pair<Source, Path> {
        if (id != null) {
            val source = localSource(id)
            return source to resolveFolder(requireNotNull(source.path))
        }
        val root = resolveFolder(path)
        val known = localSources()
        val existing = known.firstOrNull { it.path?.let(::comparablePath) == root }
        if (existing != null) return existing to root
        requireIndependentFolder(root, known)
        val now = System.currentTimeMillis()
        return Source(newSourceId(root), root.fileName?.toString() ?: root.toString(), SourceType.LOCAL,
            path = root.toString(), createdAt = now, updatedAt = now) to root
    }

    suspend fun prepare(id: String?, path: String): JsonObject = withContext(Dispatchers.IO) {
        scanLock.withLock {
            val (source, root) = target(id, path)
            val existing = songDao.getBySource(source.id)
            buildJsonObject {
                put("id", source.id)
                put("root", root.toString())
                put("name", source.name)
                put("fresh", sourceRepo.getSource(source.id) == null)
                put("cache", Path.of(PlatformDirs.cacheDir(), "local-covers").toString())
                putJsonArray("known") { existing.forEach { add(JsonPrimitive(it.path)) } }
            }
        }
    }

    // 遍历期间不持锁。提交时重新检查目录归属，并从当前库复用已编辑的标签。
    suspend fun commit(body: JsonObject): ScanMergeResult = withContext(Dispatchers.IO) {
        scanLock.withLock {
            val id = body.getValue("id").jsonPrimitive.content
            val root = resolveFolder(body.getValue("root").jsonPrimitive.content)
            val fresh = body.getValue("fresh").jsonPrimitive.boolean
            val source = if (fresh) {
                require(sourceRepo.getSource(id) == null) { "音源已变化，请重新扫描" }
                requireIndependentFolder(root, localSources())
                val now = System.currentTimeMillis()
                Source(UUID.fromString(id).toString(), root.fileName?.toString() ?: root.toString(), SourceType.LOCAL,
                    path = root.toString(), createdAt = now, updatedAt = now)
            } else localSource(id).also {
                require(resolveFolder(requireNotNull(it.path)) == root) { "音源目录已变化，请重新扫描" }
            }
            val rows = body.getValue("tracks").jsonArray
            database.useWriterConnection { connection ->
                connection.immediateTransaction {
                    val old = songDao.getBySource(id).associateBy { Path.of(it.path).normalize() }
                    val seen = hashSetOf<Path>()
                    val tracks = rows.map { row ->
                        val item = row.jsonObject
                        val file = Path.of(item.getValue("path").jsonPrimitive.content).normalize()
                        require(file.startsWith(root) && seen.add(file) && WebDavLibraryScanner.isSupportedAudio(file.toString())) {
                            "扫描结果包含无效路径"
                        }
                        old[file]?.toDomain()?.copy(path = file.toString()) ?: newTrack(id, file, item)
                    }
                    if (fresh) sourceRepo.upsert(source)
                    songRepo.replaceSourceSongs(id, tracks)
                }
            }
        }
    }

    private fun newTrack(source: String, file: Path, item: JsonObject): Song {
        fun text(key: String) = item[key]?.jsonPrimitive?.contentOrNull?.takeIf { it.isNotBlank() }
        val id = WebDavLibraryScanner.stableSongId(source, file.toString())
        val duration = text("durationMs")?.toLongOrNull() ?: 0L
        val lyrics = text("lyrics")
        return Song(id, source, file.toString(), text("title") ?: file.fileName.toString().substringBeforeLast('.'),
            artist = text("artist"), album = text("album"), durationMs = duration, durationSec = duration / 1000,
            lyrics = lyrics, lyricsSource = lyrics?.let { LyricsSource.EMBEDDED }, audioQuality = text("quality"),
            coverUri = if (text("cover") == "true") Path.of(PlatformDirs.cacheDir(), "local-covers", id).toString() else null,
            tagsVersion = if (text("tagged") == "true") SongTags.TAGS_VERSION else 0)
    }

    private suspend fun localSource(id: String): Source = requireNotNull(sourceRepo.getSource(id)?.takeIf { it.type == SourceType.LOCAL }) {
        "找不到本地音源，请刷新列表"
    }

    private suspend fun localSources() = sources().filter { it.type == SourceType.LOCAL }

    private suspend fun newSourceId(root: Path): String {
        val id = UUID.nameUUIDFromBytes("windows-local|${root.toString().lowercase(Locale.ROOT)}".toByteArray()).toString()
        return if (sourceRepo.getSource(id) == null) id else UUID.randomUUID().toString()
    }

    private fun requireIndependentFolder(root: Path, sources: List<Source>) {
        require(sources.none { source ->
            val other = source.path?.let(::comparablePath) ?: return@none false
            root.startsWith(other) || other.startsWith(root)
        }) { "该目录与已添加的音乐文件夹重叠，请重新选择" }
    }

    private fun resolveFolder(path: String): Path {
        require(path.isNotBlank()) { "缺少音乐文件夹" }
        val directory = Path.of(path)
        require(directory.isAbsolute && Files.isDirectory(directory)) { "找不到可访问的音乐文件夹" }
        return directory.toRealPath()
    }

    private fun comparablePath(path: String): Path? = runCatching { resolveFolder(path) }.getOrNull()
        ?: runCatching { Path.of(path).takeIf { it.isAbsolute }?.normalize() }.getOrNull()
}
