package com.muses.player.core.media.scanner

import android.content.ContentUris
import android.content.Context
import android.media.MediaScannerConnection
import android.os.ParcelFileDescriptor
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
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.ensureActive
import kotlin.coroutines.coroutineContext

/** 安卓负责媒体索引和文件解码，MyGo 决定扫描格式、字段优先级、歌词和音质。 */
class LocalLibraryScanner constructor(
    private val context: Context,
) {

    suspend fun request(args: JSONObject): Int {
        val root = File(args.getString("path")).absoluteFile
        val action = args.getString("action")
        fun strings(key: String) = args.getJSONArray(key).let { values ->
            List(values.length()) { values.getString(it) }
        }
        val files = if (action == "list") emptyList() else strings("files").also { paths ->
            val prefix = root.canonicalPath.trimEnd(File.separatorChar) + File.separator
            require(paths.isNotEmpty() && paths.all { File(it).canonicalPath.startsWith(prefix) }) { "音乐路径超出音源目录" }
        }
        if (action == "index") {
            withTimeoutOrNull(60_000) {
                suspendCancellableCoroutine<Unit> { continuation ->
                    val pending = AtomicInteger(files.size)
                    MediaScannerConnection.scanFile(context, files.toTypedArray(), null) { _, _ ->
                        if (pending.decrementAndGet() == 0 && continuation.isActive) continuation.resume(Unit)
                    }
                }
            } ?: error("媒体索引超时，请稍后重试")
            return files.size
        }
        // 只打开 Go 已创建的文件，取消后不能重新创建缓存。
        val name = args.getString("output")
        require(name.matches(Regex("muses-scan-[0-9]+")))
        val file = File(context.cacheDir, name)
        require(file.isFile && file.canonicalFile.parentFile == context.cacheDir.canonicalFile)
        val fd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY)
        return ParcelFileDescriptor.AutoCloseOutputStream(fd).bufferedWriter().use { output ->
            if (action == "list") return@use queryMediaStore(root.path.trimEnd('/') + "/", output)
            require(action == "tags" && args.getBoolean("fresh"))
            val fields = strings("fields").toSet()
            val id = args.getString("id")
            for (path in files) {
                coroutineContext.ensureActive()
                val row = JSONObject().put("file", path)
                try {
                    readMetadata(path, fields, row, id)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    // 单个文件解码失败仍输出路径，Go 使用系统标签。
                }
                output.appendLine(row.toString())
            }
            files.size
        }
    }

    private suspend fun queryMediaStore(prefix: String, output: Writer): Int {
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
        var count = 0

        requireNotNull(context.contentResolver.query(collection, projection, selection, null, null)) { "系统媒体库不可用" }.use { cursor ->
            val idCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media._ID)
            val nameCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.DISPLAY_NAME)
            val dataCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.DATA)
            val titleCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.TITLE)
            val artistCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.ARTIST)
            val albumCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.ALBUM)
            val durationCol = cursor.getColumnIndexOrThrow(MediaStore.Audio.Media.DURATION)

            while (cursor.moveToNext()) {
                coroutineContext.ensureActive()
                val data = cursor.getString(dataCol)?.replace('\\', '/') ?: continue
                if (!data.startsWith(prefix)) continue
                val row = JSONObject().put("file", data)
                    .put("path", ContentUris.withAppendedId(collection, cursor.getLong(idCol)).toString())
                    .put("displayName", cursor.getString(nameCol)).put("storeTitle", cursor.getString(titleCol))
                    .put("storeArtist", cursor.getString(artistCol)?.takeUnless { it == MediaStore.UNKNOWN_STRING })
                    .put("storeAlbum", cursor.getString(albumCol)?.takeUnless { it == MediaStore.UNKNOWN_STRING })
                    .put("durationMs", cursor.getLong(durationCol).coerceAtLeast(0L))
                output.appendLine(row.toString())
                count++
            }
        }
        return count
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
