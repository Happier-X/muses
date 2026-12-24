package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.http.read

import com.muses.player.core.scrape.http.ScrapeHttp
import java.io.File
import java.net.URI
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** 本地路径与文件地址共用限额；读取中途文件增长时也不能越过上限。 */
internal suspend fun readLocalCoverBytes(
    location: String,
    maxBytes: Int = ScrapeHttp.MAX_COVER_BYTES,
): ByteArray? {
    require(maxBytes > 0) { "封面大小上限必须大于零" }
    return withContext(Dispatchers.IO) {
        try {
            currentCoroutineContext().ensureActive()
            // File(URI) 负责解码及 Windows 盘符处理，不能直接把 URI.path 当成本地路径。
            val file = if (location.startsWith("file:")) File(URI(location)) else File(location)
            if (!file.isFile) return@withContext null
            val plan = com.muses.player.core.scrape.http.coverReadPlan(file.length().toString(), maxBytes, false)
                ?: return@withContext null
            file.inputStream().use { input ->
                plan.read { buffer, count -> input.read(buffer, 0, count) }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            null
        }
    }
}
