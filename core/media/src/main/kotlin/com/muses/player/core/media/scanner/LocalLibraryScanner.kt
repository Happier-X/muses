package com.muses.player.core.media.scanner

import android.content.ContentUris
import android.content.Context
import android.media.MediaScannerConnection
import android.net.Uri
import android.provider.MediaStore
import org.jaudiotagger.audio.AudioFileIO
import org.jaudiotagger.tag.FieldKey
import org.jaudiotagger.tag.Tag
import org.jaudiotagger.tag.id3.AbstractID3v2Frame
import org.jaudiotagger.tag.id3.framebody.FrameBodyUSLT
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

/** 安卓负责媒体索引和文件解码，MyGo 决定扫描格式、字段优先级、歌词和音质。 */
class LocalLibraryScanner constructor(
    private val context: Context,
) {

    private val progressInternal = MutableStateFlow(ScanProgress())

    /** 扫描进度流；扫描开始时重置 */
    val scanProgress: StateFlow<ScanProgress> = progressInternal.asStateFlow()

    /** 逐首输出系统媒体信息，避免在安卓端保留整库歌词。 */
    suspend fun scan(sourceId: String, directory: String, readTags: Boolean, output: Writer,
                     extensions: Set<String>, fields: Set<String>): Int = withContext(Dispatchers.IO) {
        val pathPrefix = directory.trimEnd('/').ifEmpty { null }
        val prefixNormalized = pathPrefix?.let { "$it/" }

        progressInternal.value = ScanProgress()
        val indexedItems = queryMediaStore(prefixNormalized, extensions)
        // 先为源目录中尚未被系统索引的音频补建媒体索引，再查询新歌曲。
        // 不重复扫描已有文件，避免每次下拉都触发整库媒体分析。
        val knownPaths = indexedItems.mapTo(HashSet()) { it.data }
        val scanContext = coroutineContext
        val newFiles = pathPrefix?.let { directory ->
            File(directory).takeIf { it.isDirectory }?.walkTopDown()?.filter { file ->
                scanContext.ensureActive()
                file.isFile && file.extension.lowercase() in extensions && file.absolutePath !in knownPaths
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
        val items = if (newFiles.isEmpty()) indexedItems else queryMediaStore(prefixNormalized, extensions)
        var index = 0

        for (item in items) {
            coroutineContext.ensureActive()
            index++
            // 节流：每 50 条或末项才发进度，避免万首扫描万次重组
            if (index % 50 == 0 || index == items.size) {
                progressInternal.value =
                    ScanProgress(current = index, total = items.size, currentFile = item.displayName)
            }

            val row = JSONObject().put("file", item.data).put("path", item.uri.toString())
                .put("displayName", item.displayName).put("durationMs", item.durationMs)
                .put("storeTitle", item.titleFromStore).put("storeArtist", item.artist).put("storeAlbum", item.album)
            if (readTags) {
                try {
                    readMetadata(item.data, fields, row, sourceId)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    // 单个文件解码失败时，Go 仍可使用系统媒体库提供的字段。
                }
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

    private fun queryMediaStore(pathPrefix: String?, extensions: Set<String>): List<MediaItem> {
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
                if (data.substringAfterLast('.', "").lowercase() !in extensions) continue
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

    private fun readMetadata(path: String, fields: Set<String>, row: JSONObject, sourceId: String) {
        val audio = AudioFileIO.read(File(path))
        val header = audio.audioHeader
        val metadata = JSONObject().put("fields", JSONObject(scanTextFields(audio.tag, fields)))
        if (header != null) {
            metadata.put("lossless", runCatching { header.isLossless }.getOrNull())
                .put("bits", runCatching { header.bitsPerSample }.getOrNull())
                .put("sampleRate", runCatching { header.sampleRateAsNumber }.getOrNull())
                .put("bitrateKbps", runCatching { header.bitRateAsNumber }.getOrNull())
        }
        row.put("metadata", metadata)
        runCatching { audio.tag?.firstArtwork?.binaryData }.getOrNull()?.let { bytes ->
            val key = CoverCacheWriter.sha256("$sourceId|$path")
            row.put("coverUri", CoverCacheWriter.write(context, key, bytes))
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
}

/** 只传标准文本和 Go 请求的补充字段，避免将封面二进制转成字符串。 */
internal fun scanTextFields(tag: Tag?, fields: Set<String>): Map<String, String> = buildMap {
    if (tag == null) return@buildMap
    for (key in listOf(FieldKey.TITLE, FieldKey.ARTIST, FieldKey.ALBUM, FieldKey.LYRICS)) {
        runCatching { tag.getFirst(key) }.getOrNull()?.takeIf { it.isNotBlank() }?.let {
            put(key.name.lowercase(), it)
        }
    }
    val raw = runCatching { tag.fields }.getOrNull() ?: return@buildMap
    for (field in raw) {
        val key = field.id.orEmpty().trim().lowercase().replace("_", "").replace("-", "").replace(" ", "")
        if (key !in fields || containsKey(key)) continue
        val lyric = ((field as? AbstractID3v2Frame)?.body as? FrameBodyUSLT)?.lyric
        val text = lyric ?: runCatching { field.javaClass.getMethod("getContent").invoke(field) as? String }.getOrNull()
            ?: field.toString()
        if (text.isNotBlank()) put(key, text)
    }
}
