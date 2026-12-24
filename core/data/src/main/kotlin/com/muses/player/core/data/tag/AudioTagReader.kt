package com.muses.player.core.data.tag

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.TagOrigin
import kotlinx.coroutines.CancellationException

import android.content.Context
import android.net.Uri
import okhttp3.OkHttpClient
import okhttp3.Request
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPortTags
import java.io.File

import com.muses.player.core.scrape.PlaybackTags as FileTags

/**
 * 音频标签读取器
 *
 * 支持从本地文件和 WebDAV 读取音频标签（标题、歌手、专辑、封面、歌词等）。
 * 对于 WebDAV 文件，使用 Range 请求只下载头部数据，减少网络开销。
 */
class AudioTagReader constructor(
    private val context: Context,
    private val okHttpClient: OkHttpClient,
) {
    private val cacheDir: File by lazy {
        File(context.cacheDir, "audio_tags").also { it.mkdirs() }
    }

    private data class Entry(val modified: Long, val length: Long, val tags: TagPortTags)
    private val cache = java.util.concurrent.ConcurrentHashMap<String, Entry>()

    private fun origin(source: String, id: String): TagOrigin {
        val uri = Uri.parse(source)
        val display = android.provider.OpenableColumns.DISPLAY_NAME
        fun query(vararg columns: String) = runCatching {
            context.contentResolver.query(uri, columns, null, null, null)?.use { c ->
                if (!c.moveToFirst()) return@use null
                columns.associateWith { key -> c.getColumnIndex(key).takeIf { it >= 0 }?.let(c::getString) }
            }
        }.getOrNull()
        val row = if (uri.scheme == "content") query(display, "date_modified", "_size", "_data") ?: query(display) else null
        return HostApi.Library.tagOrigin(source, row?.get(display), row?.get("_data"), row?.get("date_modified"), row?.get("_size"), id)
    }

    private fun readTags(source: String, plan: TagOrigin): TagPortTags? {
        val file = when (plan.kind) {
            "remote" -> downloadFile(source)
            "document" -> cachedFile(source, plan.extension, plan.revision) { part, _ ->
                val input = context.contentResolver.openInputStream(Uri.parse(source)) ?: HostNotice.AudioOpen.fail()
                input.use { part.outputStream().use { out -> it.copyTo(out) } }
            }
            else -> File(plan.path)
        }
        val modified = file.lastModified()
        val length = file.length()
        cache[source]?.takeIf { it.modified == modified && it.length == length }?.let { return it.tags }
        return JaudiotaggerTagPort.readTags(file)?.also { cache[source] = Entry(modified, length, it) }
    }

    private fun downloadFile(url: String): File {
        val headers = okHttpClient.newCall(Request.Builder().url(url).head().build()).execute().use {
            if (it.isSuccessful) it.headers else null
        }
        return cachedFile(url, etag = headers?.get("ETag"), modified = headers?.get("Last-Modified"),
            length = headers?.get("Content-Length")) { file, end ->
            val request = Request.Builder().url(url)
            if (end != null) request.header("Range", "bytes=0-$end")
            okHttpClient.newCall(request.build()).execute().use { response ->
                if (!response.isSuccessful) throw java.io.IOException("下载失败（HTTP ${response.code}）")
                file.outputStream().use { response.body.byteStream().copyTo(it) }
            }
        }
    }

    private fun cachedFile(
        source: String, extension: String? = null, revision: String? = null, etag: String? = null,
        modified: String? = null, length: String? = null, fetch: (File, Long?) -> Unit,
    ): File {
        val plan = NativeApi.tagCheck(url = source, extension = extension, revision = revision, etag = etag, modified = modified, length = length)
        val target = File(cacheDir, requireNotNull(plan.name))
        if (plan.hit) return target
        cache.remove(source)
        val part = File.createTempFile("probe", ".tmp", cacheDir)
        try {
            var end = plan.end
            try { fetch(part, end) }
            catch (e: java.io.IOException) {
                if (end == null) throw e
                end = null
                fetch(part, null)
            }
            fun commit(full: Boolean) =
                NativeApi.tagCommit(url = source, extension = extension, revision = revision, etag = etag, modified = modified, length = length, file = part.name, full = full)
            val result = commit(end == null)
            if (result.expand) {
                fetch(part, requireNotNull(result.end))
                commit(true)
            }
            return target
        } finally { part.delete() }
    }

    fun invalidate(source: String) {
        cache.remove(source)
        runCatching { NativeApi.tagInvalidate(source) }
    }

    fun readTagForUpdate(path: String, songId: String): FileTags? {
        return try {
            val plan = origin(path, songId)
            val tags = readTags(path, plan) ?: return null
            val cover = tags.cover?.let { data ->
                runCatching { File(cacheDir, plan.cover).apply { writeBytes(data) }.absolutePath }.getOrNull()
            }
            tags.copy(title = tags.title?.takeIf(String::isNotBlank) ?: plan.title).playback(cover)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            null
        }
    }
}
