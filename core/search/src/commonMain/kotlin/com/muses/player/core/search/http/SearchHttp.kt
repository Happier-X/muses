package com.muses.player.core.search.http

import io.ktor.client.HttpClient
import com.muses.player.core.model.online.OnlinePlaybackHttp
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.request.prepareGet
import io.ktor.client.request.header
import io.ktor.client.statement.bodyAsChannel
import io.ktor.http.HttpHeaders
import io.ktor.http.contentType
import io.ktor.http.isSuccess
import io.ktor.utils.io.readAvailable

class SearchHttp(
    private val client: HttpClient = defaultSearchHttpClient(),
) {

    suspend fun canOpenAudio(url: String, expectedDurationMs: Long? = null): Boolean {
        val inspectDuration = expectedDurationMs != null && expectedDurationMs >= 90_000
        return client.prepareGet(url) {
            header(HttpHeaders.Range, if (inspectDuration) "bytes=0-65535" else "bytes=0-0")
            header(HttpHeaders.UserAgent, OnlinePlaybackHttp.USER_AGENT)
        }.execute { response ->
            val channel = response.bodyAsChannel()
            try {
                if (!response.status.isSuccess() || response.contentType()?.contentType == "text" ||
                    response.contentType()?.contentSubtype == "json") return@execute false
                if (!inspectDuration) return@execute true
                // 即使服务器忽略 Range，也只读取最多 64 KiB，随后取消响应。
                val prefix = ByteArray(65_536)
                var count = 0
                while (count < prefix.size) {
                    val read = channel.readAvailable(prefix, count, prefix.size - count)
                    if (read < 0) break
                    count += read
                }
                val actual = audioHeaderDurationMs(prefix.copyOf(count))
                !isTruncatedAudio(actual, expectedDurationMs)
            } finally {
                channel.cancel(null)
            }
        }
    }

    suspend fun getImage(url: String): ByteArray? = client.prepareGet(url) {
        header(HttpHeaders.UserAgent, desktopUa)
    }.execute { response ->
        if (!response.status.isSuccess() || response.contentType()?.contentType != "image") return@execute null
        val channel = response.bodyAsChannel()
        try {
            val bytes = ByteArray(2 * 1024 * 1024 + 1)
            var size = 0
            while (size < bytes.size) {
                val count = channel.readAvailable(bytes, size, bytes.size - size)
                if (count < 0) return@execute bytes.copyOf(size)
                size += count
            }
            null
        } finally {
            channel.cancel(null)
        }
    }

    /** 桌面 UA：多数平台对移动 UA 返回的字段结构不同，统一桌面口径 */
    private val desktopUa: String = DEFAULT_UA

    companion object {
        const val DEFAULT_UA: String =
            "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
                "(KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

        fun defaultSearchHttpClient(): HttpClient = HttpClient(CIO) {
            expectSuccess = false
            install(HttpTimeout) {
                requestTimeoutMillis = 15_000
                connectTimeoutMillis = 8_000
                socketTimeoutMillis = 15_000
            }
        }
    }
}
