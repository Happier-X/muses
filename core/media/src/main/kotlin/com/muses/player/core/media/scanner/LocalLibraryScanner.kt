package com.muses.player.core.media.scanner

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*
import android.content.Context
import android.media.MediaScannerConnection
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import org.jaudiotagger.audio.AudioFileIO
import com.muses.player.core.media.playback.PlaybackNative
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
        val files = if (action == "list") emptyList() else strings("files")
        val plan = requireNotNull(HostApi.Library.scannerRequest(
            root = root.canonicalFile.invariantSeparatorsPath,
            operation = action,
            files = files.map { File(it).canonicalFile.invariantSeparatorsPath },
            fresh = args.optBoolean("fresh"),
            output = args.optString("output"),
        )) { HostNotice.ScanInput.text }
        if (action == "index") {
            withTimeoutOrNull(plan.timeout) {
                suspendCancellableCoroutine<Unit> { continuation ->
                    val pending = AtomicInteger(files.size)
                    MediaScannerConnection.scanFile(context, files.toTypedArray(), null) { _, _ ->
                        if (pending.decrementAndGet() == 0 && continuation.isActive) continuation.resume(Unit)
                    }
                }
            } ?: HostNotice.IndexTimeout.fail()
            return files.size
        }
        // 只打开 Go 已创建的文件，取消后不能重新创建缓存。
        val name = args.getString("output")
        val file = File(context.cacheDir, name)
        require(file.isFile && file.canonicalFile.parentFile == context.cacheDir.canonicalFile)
        val fd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY)
        return ParcelFileDescriptor.AutoCloseOutputStream(fd).bufferedWriter().use { output ->
            if (action == "list") return@use queryMediaStore(root.path.trimEnd('/') + "/", output, plan)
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

    private suspend fun queryMediaStore(prefix: String, output: Writer, plan: com.muses.player.core.scrape.ScanRequest): Int {
        val collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI
        val columns = plan.columns.toTypedArray()
        val selection = requireNotNull(plan.selection)
        val batch = mutableListOf<List<String?>>()
        var count = 0
        fun flush() {
            if (batch.isEmpty()) return
            val rows = HostApi.Library.scannerRows(
                rows = batch,
                prefix = prefix,
                collection = collection.toString(),
                unknown = MediaStore.UNKNOWN_STRING,
            )
            rows.forEach { output.appendLine(it.toString()) }
            count += rows.size
            batch.clear()
        }
        requireNotNull(context.contentResolver.query(collection, columns, selection, null, null)) { HostNotice.MediaStore.text }.use { cursor ->
            val indices = columns.map(cursor::getColumnIndexOrThrow)
            while (cursor.moveToNext()) {
                coroutineContext.ensureActive()
                batch.add(indices.map { cursor.getString(it) })
                if (batch.size == 128) flush()
            }
            flush()
        }
        return count
    }

    private fun readMetadata(path: String, fields: Set<String>, row: JSONObject, sourceId: String) {
        val audio = AudioFileIO.read(File(path))
        val metadata = audio.audioHeader.scanHeader()
        row.put("metadata", metadata.put("fields", JSONObject(scanTextFields(audio.tag, fields))))
        runCatching { audio.tag?.firstArtwork?.binaryData }.getOrNull()?.let { bytes ->
            val uri = PlaybackNative.cacheCover("$sourceId|$path".encodeToByteArray(), bytes, true).decodeToString()
            if (uri.isNotEmpty()) row.put("coverUri", uri)
        }
    }
}

/** 只传标准文本和 Go 请求的补充字段，避免将封面二进制转成字符串。 */
internal fun scanTextFields(tag: Tag?, fields: Set<String>): Map<String, String> {
    if (tag == null) return emptyMap()
    val raw = runCatching { tag.fields.asSequence().toList() }.getOrDefault(emptyList())
    val plan = HostApi.Library.scannerFields(fields, raw.map { it.id }, tag.standardText())
    val values = plan.names.mapIndexed { i, key ->
        if (key.isEmpty()) return@mapIndexed null
        val field = raw[i]
        val lyric = ((field as? AbstractID3v2Frame)?.body as? FrameBodyUSLT)?.lyric
        lyric ?: runCatching { field.javaClass.getMethod("getContent").invoke(field) as? String }.getOrNull()
            ?: field.toString()
    }
    return HostApi.Library.scanMerge(plan.fields, plan.names, values)
}
