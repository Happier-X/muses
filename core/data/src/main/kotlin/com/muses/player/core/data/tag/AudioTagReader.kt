package com.muses.player.core.data.tag

import com.muses.player.core.scrape.GoMetadata
import kotlinx.serialization.json.*

import android.content.Context
import android.net.Uri
import okhttp3.OkHttpClient
import okhttp3.Request
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPortTags
import java.io.File
import java.io.FileOutputStream
import com.muses.player.core.media.scanner.PlaybackLazyScan.FileTags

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

    private val tagCache = mutableMapOf<String, TagPortTags>()
    private val tagRevisions = mutableMapOf<String, String>()

    /**
     * 读取音频标签
     *
     * @param source 音频文件路径或 URL
     * @return 解析出的标签信息，失败返回 null
     */
    private fun readTags(source: String): TagPortTags? {
        return try {
            val file = resolveFile(source)
            val revision = "${file.lastModified()}:${file.length()}"
            if (tagRevisions[source] == revision) tagCache[source]?.let { return it }
            val tags = JaudiotaggerTagPort.readTags(file) ?: return null
            tagCache[source] = tags
            tagRevisions[source] = revision
            tags
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            null
        }
    }

    /**
     * 解析文件路径，支持 WebDAV / content:// / file:// / 绝对路径四态。
     * - http(s) → Range 下载到缓存（WebDAV）
     * - content:// → ContentResolver 拷贝到缓存（本地懒补充，Song.path 为 content URI）
     * - file:// → Uri 解析取 path
     * - 其它 → 视为文件绝对路径直接 File
     */
    private fun resolveFile(source: String): File {
        return when {
            source.startsWith("http://") || source.startsWith("https://") -> downloadFile(source)
            source.startsWith("content://") -> copyContentUriToCache(source)
            source.startsWith("file://") -> {
                val path = Uri.parse(source).path ?: source.removePrefix("file://")
                File(path)
            }
            else -> File(source)
        }
    }

    /**
     * 将 content:// URI 经 ContentResolver 拷贝到本地缓存文件，供 jaudiotagger 解析。
     * 缓存命中复用（播放切歌不再重复拷贝）；失败抛异常由外层转 null（懒扫描静默重试）。
     */
    private fun cache(source: String, cmd: String, options: JsonObjectBuilder.() -> Unit = {}): JsonObject {
        val request = buildJsonObject {
            put("op", "tagCache")
            put("url", source)
            put("cmd", cmd)
            options()
        }
        return Json.parseToJsonElement(GoMetadata.request(request.toString().encodeToByteArray()).decodeToString()).jsonObject
    }

    private fun copyContentUriToCache(uriString: String): File {
        val uri = Uri.parse(uriString)
        // 部分文档提供方只支持标准显示名列，缺少版本信息时禁止复用缓存。
        val display = android.provider.OpenableColumns.DISPLAY_NAME
        fun query(vararg columns: String) = runCatching {
            context.contentResolver.query(uri, columns, null, null, null)?.use { cursor ->
                if (!cursor.moveToFirst()) return@use null
                fun value(name: String) = cursor.getColumnIndex(name).takeIf { it >= 0 && !cursor.isNull(it) }
                    ?.let { cursor.getString(it) }
                val physical = value("_data")?.let(::File)
                val modified = value("date_modified")
                val size = value("_size")
                val revision = when {
                    physical?.isFile == true -> "${physical.lastModified()}:${physical.length()}"
                    modified != null && size != null -> "$modified:$size"
                    else -> null
                }
                value(display)?.substringAfterLast('.', "") to revision
            }
        }.getOrNull()
        val info = query(display, "date_modified", "_size", "_data") ?: query(display)
        return cachedFile(uriString, { put("extension", info?.first); put("revision", info?.second) }) { file, _ ->
            val input = context.contentResolver.openInputStream(uri) ?: throw java.io.FileNotFoundException("无法打开音频")
            input.use { file.outputStream().use { out -> it.copyTo(out) } }
        }
    }

    private fun downloadFile(url: String): File {
        val headers = okHttpClient.newCall(Request.Builder().url(url).head().build()).execute().use {
            if (it.isSuccessful) it.headers else null
        }
        return cachedFile(url, {
            put("etag", headers?.get("ETag"))
            put("modified", headers?.get("Last-Modified"))
            put("length", headers?.get("Content-Length"))
        }) { file, end ->
            val request = Request.Builder().url(url)
            if (end != null) request.header("Range", "bytes=0-$end")
            okHttpClient.newCall(request.build()).execute().use { response ->
                if (!response.isSuccessful) throw java.io.IOException("下载失败（HTTP ${response.code}）")
                file.outputStream().use { response.body.byteStream().copyTo(it) }
            }
        }
    }

    private fun cachedFile(source: String, metadata: JsonObjectBuilder.() -> Unit, fetch: (File, Long?) -> Unit): File {
        val plan = cache(source, "check", metadata)
        val target = File(cacheDir, plan.getValue("name").jsonPrimitive.content)
        if (plan["hit"]?.jsonPrimitive?.boolean == true) return target
        tagCache.remove(source)
        tagRevisions.remove(source)
        val part = File.createTempFile("probe", ".tmp", cacheDir)
        try {
            var end = if (source.startsWith("content://")) null else plan.getValue("end").jsonPrimitive.long
            try { fetch(part, end) }
            catch (e: java.io.IOException) {
                if (end == null) throw e
                end = null
                fetch(part, null)
            }
            val result = cache(source, "commit") {
                metadata()
                put("file", part.name)
                put("full", end == null)
            }
            if (result["expand"]?.jsonPrimitive?.boolean == true) {
                fetch(part, result.getValue("end").jsonPrimitive.long)
                cache(source, "commit") {
                    metadata()
                    put("file", part.name)
                    put("full", true)
                }
            }
            return target
        } finally { part.delete() }
    }

    fun invalidate(source: String) {
        tagCache.remove(source)
        tagRevisions.remove(source)
        runCatching { cache(source, "invalidate") }
    }

    fun readTagForUpdate(path: String, songId: String): FileTags? {
        val tags = readTags(path) ?: return null
        val title = tags.title?.takeIf { it.isNotBlank() } ?: if (path.startsWith("content://")) {
            runCatching {
                context.contentResolver.query(Uri.parse(path), arrayOf(android.provider.MediaStore.Audio.Media.DISPLAY_NAME),
                    null, null, null)?.use { if (it.moveToFirst()) it.getString(0)?.substringBeforeLast('.') else null }
            }.getOrNull()
        } else null
        
        // 提取封面到本地文件
        val coverPath = tags.cover?.let { coverBytes ->
            try {
                val coverFile = File(cacheDir, "cover_${songId}.jpg")
                FileOutputStream(coverFile).use { it.write(coverBytes) }
                coverFile.absolutePath
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                null
            }
        }
        
        return FileTags(
            title = title,
            artist = tags.artist,
            album = tags.album,
            lyrics = tags.lyrics,
            coverUri = coverPath,
            durationMs = tags.durationMs,
            audioQuality = tags.audioQuality,
        )
    }
}
