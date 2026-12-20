package com.muses.player.engine

import com.muses.player.core.data.db.MusesDatabase
import com.muses.player.core.data.db.SongTags
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.RoomSongRepository
import com.muses.player.core.data.repository.RoomSourceRepository
import com.muses.player.core.data.repository.ScanMergeResult
import com.muses.player.core.data.repository.removeLibrarySource
import com.muses.player.core.media.scanner.WebDavLibraryScanner
import com.muses.player.core.media.scanner.ScanProgress
import com.muses.player.core.model.Song
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.scrape.LyricsSource
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import java.io.IOException
import java.nio.file.FileVisitResult
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.SimpleFileVisitor
import java.nio.file.StandardCopyOption
import java.nio.file.attribute.BasicFileAttributes
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

internal class LocalFolderLibrary(private val database: MusesDatabase) {
    private val sourceRepo = RoomSourceRepository(database.sourceDao())
    private val songDao = database.songDao()
    private val songRepo = RoomSongRepository(songDao, database.albumDao(), database.artistDao())
    private val scanLock = Mutex()
    @Volatile private var activeProgress: Pair<String, ScanProgress>? = null

    fun progress(id: String): ScanProgress = activeProgress?.takeIf { it.first == id }?.second ?: ScanProgress()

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

    suspend fun rescanOne(id: String): String = scanOne(id).first

    suspend fun scanOne(id: String): Pair<String, ScanMergeResult> = withContext(Dispatchers.IO) {
        scanLock.withLock {
            activeProgress = id to ScanProgress()
            try {
                val source = localSource(id)
                val result = scanResult(source) { current, name -> activeProgress = id to ScanProgress(current = current, currentFile = name) }
                report(source, result) to result
            } finally {
                activeProgress = null
            }
        }
    }

    suspend fun add(path: String): String = withContext(Dispatchers.IO) {
        scanLock.withLock {
            val root = resolveFolder(path)
            val known = localSources()
            val existing = known.firstOrNull { it.path?.let(::comparablePath) == root }
            if (existing == null) requireIndependentFolder(root, known)
            val now = System.currentTimeMillis()
            val source = existing ?: Source(
                id = newSourceId(root),
                name = root.fileName?.toString() ?: root.toString(),
                type = SourceType.LOCAL,
                path = root.toString(),
                createdAt = now,
                updatedAt = now,
            )
            val tracks = collect(source, root)
            if (existing == null) sourceRepo.upsert(source)
            report(source, songRepo.replaceSourceSongs(source.id, tracks))
        }
    }

    suspend fun rescan(): String = withContext(Dispatchers.IO) {
        scanLock.withLock {
            val sources = localSources()
            if (sources.isEmpty()) return@withLock "还没有音乐文件夹，请先添加"
            val messages = mutableListOf<String>()
            for (source in sources) {
                messages += try {
                    scanSource(source)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    "${source.name} · 扫描失败，${error.message ?: "请检查目录"}"
                }
            }
            messages.joinToString("\n")
        }
    }

    private suspend fun scanSource(source: Source, onTrack: ((Int, String) -> Unit)? = null): String =
        report(source, scanResult(source, onTrack))

    private suspend fun scanResult(source: Source, onTrack: ((Int, String) -> Unit)? = null): ScanMergeResult {
        val root = resolveFolder(requireNotNull(source.path) { "缺少目录地址" })
        return songRepo.replaceSourceSongs(source.id, collect(source, root, onTrack))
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

    private suspend fun collect(source: Source, root: Path, onTrack: ((Int, String) -> Unit)? = null): List<Song> {
        val context = currentCoroutineContext()
        val existing = songDao.getBySource(source.id).mapNotNull { song ->
            runCatching { Path.of(song.path).normalize() to song }.getOrNull()
        }.toMap()
        val visited = mutableSetOf<Path>()
        val tracks = linkedMapOf<Path, Song>()
        Files.walkFileTree(root, object : SimpleFileVisitor<Path>() {
            override fun preVisitDirectory(dir: Path, attrs: BasicFileAttributes): FileVisitResult {
                context.ensureActive()
                val resolved = dir.toRealPath()
                return if (resolved.startsWith(root) && visited.add(resolved)) FileVisitResult.CONTINUE
                else FileVisitResult.SKIP_SUBTREE
            }

            override fun visitFile(file: Path, attrs: BasicFileAttributes): FileVisitResult {
                context.ensureActive()
                if (attrs.isRegularFile && WebDavLibraryScanner.isSupportedAudio(file.toString())) {
                    val resolved = file.toRealPath()
                    if (resolved.startsWith(root) && resolved !in tracks) {
                        tracks[resolved] = existing[resolved]?.toDomain()?.copy(path = resolved.toString())
                            ?: readSong(source, resolved)
                        onTrack?.invoke(tracks.size, file.fileName.toString())
                    }
                }
                return FileVisitResult.CONTINUE
            }
        })
        return tracks.values.toList()
    }

    private fun readSong(source: Source, path: Path): Song {
        val id = WebDavLibraryScanner.stableSongId(source.id, path.toString())
        val tags = JaudiotaggerTagPort.readTags(path.toFile())
        val duration = tags?.durationMs ?: 0L
        val lyrics = tags?.lyrics?.takeIf { it.isNotBlank() }
        return Song(
            id = id, sourceId = source.id, path = path.toString(),
            title = tags?.title?.takeIf { it.isNotBlank() } ?: path.fileName.toString().substringBeforeLast('.'),
            artist = tags?.artist?.takeIf { it.isNotBlank() }, album = tags?.album?.takeIf { it.isNotBlank() },
            durationMs = duration, durationSec = duration / 1000,
            lyrics = lyrics, lyricsSource = lyrics?.let { LyricsSource.EMBEDDED },
            coverUri = tags?.cover?.let { cacheCover(id, it) }, audioQuality = tags?.audioQuality,
            tagsVersion = if (tags == null) 0 else SongTags.TAGS_VERSION,
        )
    }

    private fun cacheCover(id: String, bytes: ByteArray): String? {
        if (bytes.isEmpty() || bytes.size > 8 * 1024 * 1024) return null
        return try {
            val directory = Files.createDirectories(Path.of(PlatformDirs.cacheDir(), "local-covers"))
            val target = directory.resolve(id)
            val temporary = Files.createTempFile(directory, "cover-", ".tmp")
            try {
                Files.write(temporary, bytes)
                Files.move(temporary, target, StandardCopyOption.REPLACE_EXISTING)
                target.toString()
            } finally {
                Files.deleteIfExists(temporary)
            }
        } catch (_: IOException) {
            null
        }
    }

    private fun report(source: Source, result: ScanMergeResult): String = when {
        result.skipped -> "${source.name} · 扫描仅发现 ${result.scanned} 首，已保留原曲库"
        result.scanned == 0 -> "${source.name} · 未发现支持的音频文件"
        result.missing > 0 -> "${source.name} · 找到 ${result.scanned} 首，新增 ${result.added} 首，${result.missing} 首未找到"
        else -> "${source.name} · 找到 ${result.scanned} 首，新增 ${result.added} 首"
    }
}
