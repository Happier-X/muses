package com.muses.player.core.media.scanner

import android.content.ContentUris
import android.content.Context
import android.media.MediaScannerConnection
import android.net.Uri
import android.provider.MediaStore
import com.muses.player.core.media.metadata.TagReader
import java.io.File
import java.io.Writer
import org.json.JSONObject
import java.util.concurrent.atomic.AtomicInteger
import kotlin.coroutines.resume
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.ensureActive
import kotlin.coroutines.coroutineContext

/**
 * 本地库扫描器（MediaStore → jaudiotagger，去 Capacitor 化）。
 * - MediaStore 负责枚举本机音频（IS_MUSIC），可选按音源目录前缀过滤；
 * - jaudiotagger 读 ID3/Vorbis 标签与内嵌封面，失败回退 MediaStore 列值；
 * - 封面落盘 cacheDir/covers/<sha256(songKey)>.jpg，返回安全 file:// URI。
 */
class LocalLibraryScanner constructor(
    private val context: Context,
) {

    private val progressInternal = MutableStateFlow(ScanProgress())

    /** 扫描进度流；扫描开始时重置 */
    val scanProgress: StateFlow<ScanProgress> = progressInternal.asStateFlow()

    /** 逐首输出系统媒体信息，避免在安卓端保留整库歌词。 */
    suspend fun scan(sourceId: String, directory: String, readTags: Boolean, output: Writer): Int = withContext(Dispatchers.IO) {
        val pathPrefix = directory.trimEnd('/').ifEmpty { null }
        val prefixNormalized = pathPrefix?.let { "$it/" }

        progressInternal.value = ScanProgress()
        val indexedItems = queryMediaStore(prefixNormalized)
        // 先为源目录中尚未被系统索引的音频补建媒体索引，再查询新歌曲。
        // 不重复扫描已有文件，避免每次下拉都触发整库媒体分析。
        val knownPaths = indexedItems.mapTo(HashSet()) { it.data }
        val scanContext = coroutineContext
        val newFiles = pathPrefix?.let { directory ->
            File(directory).takeIf { it.isDirectory }?.walkTopDown()?.filter { file ->
                scanContext.ensureActive()
                file.isFile && isSupportedAudio(file.name) && file.absolutePath !in knownPaths
            }?.map { it.absolutePath }?.toList()
        }.orEmpty()
        if (newFiles.isNotEmpty()) {
            withTimeoutOrNull(60_000) {
                suspendCancellableCoroutine<Unit> { continuation ->
                    val pending = AtomicInteger(newFiles.size)
                    MediaScannerConnection.scanFile(context, newFiles.toTypedArray(), null) { _, _ ->
                        if (pending.decrementAndGet() == 0 && continuation.isActive) continuation.resume(Unit)
                    }
                }
            } ?: error("媒体索引超时，请稍后重试")
        }
        val items = if (newFiles.isEmpty()) indexedItems else queryMediaStore(prefixNormalized)
        var index = 0

        for (item in items) {
            coroutineContext.ensureActive()
            index++
            // 节流：每 50 条或末项才发进度，避免万首扫描万次重组
            if (index % 50 == 0 || index == items.size) {
                progressInternal.value =
                    ScanProgress(current = index, total = items.size, currentFile = item.displayName)
            }

            val tags = if (readTags) readTagsSafely(item.data) else TagReaderResult.empty
            val row = JSONObject().put("file", item.data).put("path", item.uri.toString())
                .put("displayName", item.displayName).put("durationMs", item.durationMs)
                .put("storeTitle", item.titleFromStore).put("storeArtist", item.artist).put("storeAlbum", item.album)
                .put("tagged", tags.readSuccessful).put("title", tags.title)
                .put("artist", tags.artist).put("album", tags.album).put("audioQuality", tags.audioQuality)
                .put("lyrics", tags.lyrics)
            tags.coverBytes?.let {
                val key = CoverCacheWriter.sha256("$sourceId|${item.data}")
                row.put("coverUri", CoverCacheWriter.write(context, key, it))
            }
            output.write(row.toString())
            output.write("\n")
        }

        progressInternal.value = ScanProgress(
            current = items.size,
            total = items.size,
            finished = true,
        )
        items.size
    }

    private fun queryMediaStore(pathPrefix: String?): List<MediaItem> {
        val collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI
        val projection = arrayOf(
            MediaStore.Audio.Media._ID,
            MediaStore.Audio.Media.DISPLAY_NAME,
            MediaStore.Audio.Media.DATA,
            MediaStore.Audio.Media.TITLE,
            MediaStore.Audio.Media.ARTIST,
            MediaStore.Audio.Media.ALBUM,
            MediaStore.Audio.Media.DURATION,
        )
        val selection = "${MediaStore.Audio.Media.IS_MUSIC} != 0"
        val result = ArrayList<MediaItem>()

        requireNotNull(context.contentResolver.query(collection, projection, selection, null, null)) { "系统媒体库不可用" }.use { cursor ->
            val idCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media._ID)
            val nameCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.DISPLAY_NAME)
            val dataCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.DATA)
            val titleCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.TITLE)
            val artistCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.ARTIST)
            val albumCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.ALBUM)
            val durationCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.DURATION)

            while (cursor.moveToNext()) {
                val data = cursor.getString(dataCol) ?: continue
                if (!isSupportedAudio(data)) continue
                if (pathPrefix != null && !data.replace('\\', '/').startsWith(pathPrefix)) continue
                val contentUri = ContentUris.withAppendedId(collection, cursor.getLong(idCol))
                result.add(
                    MediaItem(
                        uri = contentUri,
                        data = data.replace('\\', '/'),
                        displayName = cursor.getString(nameCol).orEmpty(),
                        titleFromStore = cursor.getString(titleCol),
                        artist = cursor.getString(artistCol)?.takeIf { it != MediaStore.UNKNOWN_STRING },
                        album = cursor.getString(albumCol)?.takeIf { it != MediaStore.UNKNOWN_STRING },
                        durationMs = cursor.getLong(durationCol).takeIf { it > 0L },
                    ),
                )
            }
        }
        return result
    }

    private fun readTagsSafely(filePath: String): TagReaderResult {
        val file = File(filePath)
        if (!file.exists() || file.length() <= 0L) return TagReaderResult.empty
        return try {
            val tags = TagReader.read(file)
            TagReaderResult(tags.title, tags.artist, tags.album, tags.lyrics, tags.coverBytes, tags.audioQuality)
        } catch (_: Exception) {
            TagReaderResult.empty
        }
    }

    private data class TagReaderResult(
        val title: String?,
        val artist: String?,
        val album: String?,
        val lyrics: String?,
        val coverBytes: ByteArray?,
        val audioQuality: String? = null,
        val readSuccessful: Boolean = true,
    ) {
        companion object {
            val empty = TagReaderResult(null, null, null, null, null, readSuccessful = false)
        }
    }

    private data class MediaItem(
        val uri: Uri,
        val data: String,
        val displayName: String,
        val titleFromStore: String?,
        val artist: String?,
        val album: String?,
        val durationMs: Long?,
    )

    companion object {
        fun isSupportedAudio(pathOrName: String): Boolean {
            val extension = pathOrName.substringAfterLast('.', "").lowercase()
            return extension in SUPPORTED_AUDIO_EXTENSIONS
        }

        private val SUPPORTED_AUDIO_EXTENSIONS = setOf(
            "aac", "aiff", "alac", "ape", "flac", "m4a", "m4b", "mp3", "ogg", "opus", "wav", "wma",
        )
    }
}
