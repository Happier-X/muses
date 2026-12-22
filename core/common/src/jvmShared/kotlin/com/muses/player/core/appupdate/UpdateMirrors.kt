package com.muses.player.core.appupdate

import java.net.HttpURLConnection
import java.net.URI
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope

internal const val UPDATE_PROBE_TIMEOUT_MS = 3_000
internal const val UPDATE_CONNECT_TIMEOUT_MS = 8_000
internal const val UPDATE_READ_TIMEOUT_MS = 20_000

// 可通过 MUSES_UPDATE_MIRRORS 覆盖，以逗号分隔。空值只使用官方源。
private val defaultUpdateMirrors = listOf("https://gh-proxy.org/", "https://v4.gh-proxy.org/", "https://cdn.gh-proxy.org/")

internal fun updateLog(message: String) = System.err.println("[应用更新] $message")

internal fun updateConnection(url: String, timeout: Int, readTimeout: Int = timeout): HttpURLConnection =
    (URI(url).toURL().openConnection() as HttpURLConnection).apply {
        instanceFollowRedirects = true
        connectTimeout = timeout
        this.readTimeout = readTimeout
        setRequestProperty("User-Agent", "Muses")
        setRequestProperty("Accept-Encoding", "identity")
    }

internal suspend fun rankedUpdateSources(official: String, mirrorPrefixes: List<String>? = null): List<String> = coroutineScope {
    val configured = mirrorPrefixes ?: System.getenv("MUSES_UPDATE_MIRRORS")?.split(',') ?: defaultUpdateMirrors
    val mirrors = configured.mapNotNull { value ->
        val uri = runCatching { URI(value.trim()) }.getOrNull()
        if (uri?.scheme != "https" || uri.host == null || uri.userInfo != null || uri.query != null || uri.fragment != null) null
        else uri.toString().trimEnd('/') + "/" + official
    }.distinct().take(8)
    val ranked = (mirrors + official).map { url -> async(Dispatchers.IO) {
        val started = System.nanoTime()
        val available = runCatching {
            val connection = updateConnection(url, UPDATE_PROBE_TIMEOUT_MS)
            try {
                connection.setRequestProperty("Range", "bytes=0-1023")
                connection.responseCode in listOf(200, 206) &&
                    !connection.contentType.orEmpty().startsWith("text/", ignoreCase = true) &&
                    connection.inputStream.use { it.read() >= 0 }
            } finally { connection.disconnect() }
        }.getOrDefault(false)
        val elapsed = (System.nanoTime() - started) / 1_000_000
        val result = if (available) "$elapsed 毫秒" else "不可用"
        updateLog("探活 ${URI(url).host} $result")
        if (available) url to elapsed else null
    } }.awaitAll().filterNotNull().sortedBy { it.second }.map { it.first }
    // 官方源即使探活失败，也在可用镜像之后尝试。
    ranked + official
}
