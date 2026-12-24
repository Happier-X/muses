package com.muses.player.core.webdav

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

import android.content.Context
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

    override fun getCachedFile(url: String) =
        NativeApi.audioGet(directory = directory.absolutePath, url = url)?.let { File(directory, it) }

    fun getCachedMeta(url: String) = NativeApi.audioMeta(directory = directory.absolutePath, url = url)?.let {
        CacheMeta(it[0].ifEmpty { null }, it[1].ifEmpty { null })
    }

    override fun putToCache(url: String, file: File, eTag: String?, lastModified: String?) {
        if (!file.isFile || file.length() == 0L) return
        val staged = File.createTempFile("dav-", ".tmp", directory)
        try {
            file.copyTo(staged, overwrite = true)
            check(NativeApi.audioPut(directory = directory.absolutePath, url = url, file = staged.name, eTag = eTag, modified = lastModified) != JsonNull) {
                HostNotice.CacheWrite.text
            }
        } finally {
            staged.delete()
        }
    }

    fun maxCacheBytes() = NativeApi.audioLimit(directory.absolutePath)
    fun currentCacheSize() = NativeApi.audioSize(directory.absolutePath)
    fun clear() { NativeApi.audioClear(directory.absolutePath) }

    data class CacheMeta(val eTag: String?, val lastModified: String?)
}
