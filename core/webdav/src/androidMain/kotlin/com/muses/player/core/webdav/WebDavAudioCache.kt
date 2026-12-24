package com.muses.player.core.webdav

import android.content.Context
import com.muses.player.core.scrape.GoMetadata
import java.io.File
import kotlinx.serialization.json.*

interface WebDavAudioCache {
    /** 返回完整缓存文件；.partial / .tmp / 空文件一律视为未命中 */
    fun getCachedFile(url: String): File?

    /** 写入缓存（从已下载的本地文件搬过来）；调用方需自行删除临时文件 */
    fun putToCache(url: String, file: File, eTag: String? = null, lastModified: String? = null)
}

/**
 * [WebDavAudioCache] 磁盘实现。
 *
 * - 按 URL 做 key，文件存 `context.cacheDir/webdav-cache/`；
 * - ETag / Last-Modified 校验用于条件请求（下载时由调用方传入）；
 * - LRU 淘汰：超限时按 lastAccess 时间升序删除；
 * - 每个缓存文件旁存 `.meta` 文件记录 eTag / lastModified / lastAccess。
 */
class DiskWebDavAudioCache constructor(
    private val context: Context,
) : WebDavAudioCache {
    private val directory get() = File(context.cacheDir, "webdav-cache").apply { mkdirs() }

    private fun cache(cmd: String, url: String = "", body: JsonObjectBuilder.() -> Unit = {}): JsonElement {
        val input = buildJsonObject {
            put("op", "audioCache")
            put("directory", directory.absolutePath)
            put("cmd", cmd)
            put("url", url)
            body()
        }
        return Json.parseToJsonElement(GoMetadata.request(input.toString().encodeToByteArray()).decodeToString())
    }

    override fun getCachedFile(url: String) =
        cache("get", url).jsonPrimitive.contentOrNull?.let { File(directory, it) }

    fun getCachedMeta(url: String): CacheMeta? {
        val lines = cache("meta", url) as? JsonArray ?: return null
        return CacheMeta(lines[0].jsonPrimitive.content.ifEmpty { null }, lines[1].jsonPrimitive.content.ifEmpty { null })
    }

    override fun putToCache(url: String, file: File, eTag: String?, lastModified: String?) {
        if (!file.isFile || file.length() == 0L) return
        val staged = File.createTempFile("dav-", ".tmp", directory)
        try {
            file.copyTo(staged, overwrite = true)
            check(cache("put", url) {
                put("file", staged.name)
                put("eTag", eTag)
                put("modified", lastModified)
            } != JsonNull) { "保存音频缓存失败" }
        } finally {
            staged.delete()
        }
    }

    fun maxCacheBytes() = cache("limit").jsonPrimitive.long
    fun currentCacheSize() = cache("size").jsonPrimitive.long
    fun clear() { cache("clear") }

    data class CacheMeta(val eTag: String?, val lastModified: String?)
}
