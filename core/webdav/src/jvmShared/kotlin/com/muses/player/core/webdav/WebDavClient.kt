package com.muses.player.core.webdav

import com.muses.player.core.data.log.ErrorLogStore
import io.ktor.client.HttpClient
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.request.get
import io.ktor.client.request.header
import io.ktor.client.request.request
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsChannel
import io.ktor.client.statement.bodyAsText
import io.ktor.http.ContentType
import io.ktor.http.HttpMethod
import io.ktor.http.content.ByteArrayContent
import io.ktor.http.isSuccess
import io.ktor.utils.io.readAvailable
import java.io.File
import java.io.IOException
import kotlin.io.encoding.Base64
import kotlin.io.encoding.ExperimentalEncodingApi
import kotlin.math.min
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/** 双端共用的文件传输与条件写回。 */
internal class KtorWebDavClient constructor(
    private val httpClient: HttpClient = defaultWebDavHttpClient(),
    private val authRegistry: WebDavAuthRegistry,
    private val rateLimiter: WebDavRateLimiter,
    private val errorLogStore: ErrorLogStore,
) : WebDavClient {
    override fun newSession(): WebDavClient = KtorWebDavClient(httpClient, authRegistry, rateLimiter, errorLogStore)
    override suspend fun strongETag(url: String): String? {
        rateLimiter.acquire()
        val response = httpClient.request(encodeUrl(url)) {
            method = HttpMethod.Head
            effectiveAuthHeader(url)?.let { header("Authorization", it) }
        }
        if (response.status.value == 401 || response.status.value == 403) throw WebDavAuthException("WebDAV 认证失败")
        return response.headers["ETag"]?.takeIf { response.status.isSuccess() && it.startsWith("\"") && it.endsWith("\"") }
    }
    override suspend fun putIfMatch(url: String, source: File, eTag: String?) {
        rateLimiter.acquire()
        val response = httpClient.request(encodeUrl(url)) {
            method = HttpMethod.Put
            effectiveAuthHeader(url)?.let { header("Authorization", it) }
            eTag?.let { header("If-Match", it) }
            setBody(ByteArrayContent(source.readBytes(), ContentType.Application.OctetStream))
        }
        response.bodyAsText()
        if (response.status.value == 412) throw WebDavRequestException(412, "远端文件已经变化，已停止补传")
        if (!response.status.isSuccess()) throw WebDavRequestException(response.status.value, "上传失败（HTTP ${response.status.value}）")
    }

    /** 显式认证头（authenticate 设置）；空则回落 Registry 按 URL 前缀匹配（播放/懒扫描链路） */
    @Volatile
    private var authHeader: String? = null

    override fun authenticate(username: String, password: String) {
        // 显式 UTF-8：与 WebDavAuthRegistry 一致（非 ASCII 用户名双轨一致）
        authHeader = basicHeader(username, password)
    }

    /** 请求认证头：显式优先，否则经 [WebDavAuthRegistry] 按目标 URL 匹配音源凭据 */
    private fun effectiveAuthHeader(url: String): String? =
        authHeader ?: authRegistry.authorizationHeader(url)

    override suspend fun get(url: String, dest: File): File {
        var attempt = 0
        while (true) {
            try {
                rateLimiter.acquire()
            } catch (e: CancellationException) {
                throw e
            }
            val response = try {
                httpClient.get(encodeUrl(url)) {
                    effectiveAuthHeader(url)?.let { header("Authorization", it) }
                }
            } catch (e: CancellationException) {
                throw e
            }

            if (response.status.value == 429) {
                val retryAfterMs = parseRetryAfterMs(response.headers["Retry-After"])
                runCatching { response.bodyAsText() }
                if (attempt >= 1) {
                    val ex = IOException("http 429")
                    errorLogStore.log(ErrorLogStore.Level.WARN, "WebDavClient", "http 429 url=$url", ex)
                    throw ex
                }
                errorLogStore.log(ErrorLogStore.Level.WARN, "WebDavClient", "http 429 url=$url Retry-After=${retryAfterMs ?: "null"} -> backoff", null)
                val delayMs = (retryAfterMs ?: DEFAULT_429_DELAY_MS).coerceIn(0L, MAX_RETRY_AFTER_MS)
                try {
                    delay(delayMs)
                } catch (e: CancellationException) {
                    throw e
                }
                attempt++
                continue
            }

            when (response.status.value) {
                401, 403 -> {
                    runCatching { response.bodyAsText() }
                    throw WebDavAuthException("WebDAV 认证失败（HTTP ${response.status.value}）")
                }
                in 200..299 -> {
                    dest.parentFile?.mkdirs()
                    streamToFile(response, dest)
                    return dest
                }
                else -> {
                    runCatching { response.bodyAsText() }
                    throw WebDavRequestException(response.status.value, "下载失败（HTTP ${response.status.value}）")
                }
            }
        }
    }

    override suspend fun put(url: String, source: File) {
        var attempt = 0
        while (true) {
            try {
                rateLimiter.acquire()
            } catch (e: CancellationException) {
                throw e
            }
            val response = try {
                httpClient.request(encodeUrl(url)) {
                    method = HttpMethod.Put
                    // ByteArrayContent 自带 contentType：避免 contentType()+setBody(ByteArray)
                    // 被 DefaultTransform 二次包裹（MockEngine 下断言体时需精确类型）
                    setBody(ByteArrayContent(source.readBytes(), ContentType.Application.OctetStream))
                    effectiveAuthHeader(url)?.let { header("Authorization", it) }
                }
            } catch (e: CancellationException) {
                throw e
            }

            if (response.status.value == 429) {
                val retryAfterMs = parseRetryAfterMs(response.headers["Retry-After"])
                runCatching { response.bodyAsText() }
                if (attempt >= 1) {
                    val ex = IOException("http 429")
                    errorLogStore.log(ErrorLogStore.Level.WARN, "WebDavClient", "http 429 url=$url", ex)
                    throw ex
                }
                errorLogStore.log(ErrorLogStore.Level.WARN, "WebDavClient", "http 429 url=$url Retry-After=${retryAfterMs ?: "null"} -> backoff", null)
                val delayMs = (retryAfterMs ?: DEFAULT_429_DELAY_MS).coerceIn(0L, MAX_RETRY_AFTER_MS)
                try { delay(delayMs) } catch (e: CancellationException) { throw e }
                attempt++
                continue
            }

            when (response.status.value) {
                401, 403 -> {
                    runCatching { response.bodyAsText() }
                    throw WebDavAuthException("WebDAV 认证失败（HTTP ${response.status.value}）")
                }
                !in 200..299 -> {
                    runCatching { response.bodyAsText() }
                    throw WebDavRequestException(response.status.value, "上传失败（HTTP ${response.status.value}）")
                }
                else -> {
                    runCatching { response.bodyAsText() }
                    return
                }
            }
        }
    }

    /** 流式落盘（原 `byteStream.copyTo` 语义；大音频文件不全量进内存）。 */
    private suspend fun streamToFile(response: HttpResponse, dest: File) {
        val channel = response.bodyAsChannel()
        dest.outputStream().use { out ->
            val buf = ByteArray(DEFAULT_BUFFER_SIZE)
            while (!channel.isClosedForRead) {
                val n = channel.readAvailable(buf, 0, buf.size)
                if (n == -1) break
                out.write(buf, 0, n)
            }
        }
    }

    companion object {
        private const val HEX_DIGITS = "0123456789ABCDEF"

        /**
         * P2c-fix：OkHttp 会把 URL 中的非 ASCII 百分号编码后发送，Ktor 原样发 UTF-8
         * 原字节（OpenList 回 400）。此处对齐 OkHttp：仅编码 >127 的码点（UTF-8 %XX 大写），
         * 已有 %XX 原样保留防 double-encode；凭据匹配/解析仍用原始 url，不受影响。
         */
        internal fun encodeUrl(raw: String): String {
            if (raw.none { it.code > 127 }) return raw
            val out = StringBuilder(raw.length)
            var i = 0
            while (i < raw.length) {
                val cp = Character.codePointAt(raw, i)
                if (cp > 127) {
                    for (b in String(Character.toChars(cp)).toByteArray(Charsets.UTF_8)) {
                        out.append('%').append(HEX_DIGITS[(b.toInt() ushr 4) and 0xF])
                            .append(HEX_DIGITS[b.toInt() and 0xF])
                    }
                } else {
                    out.append(raw[i])
                }
                i += Character.charCount(cp)
            }
            return out.toString()
        }
        /** 429 退避上限 8s（对齐 ScrapeHttp） */
        const val MAX_RETRY_AFTER_MS: Long = 8000L

        /** 无 Retry-After 时默认退避 1s */
        const val DEFAULT_429_DELAY_MS: Long = 1000L

        /**
         * Basic 认证头（原 `Credentials.basic(user, pass, UTF_8)` 语义的纯函数版，
         * P2c 去 okhttp3：`Basic base64(user:pass)`，显式 UTF-8）。
         */
        @OptIn(ExperimentalEncodingApi::class)
        fun basicHeader(username: String?, password: String): String {
            val credential = "${username ?: ""}:$password".toByteArray(Charsets.UTF_8)
            return "Basic " + Base64.encode(credential)
        }

        /** 默认 CIO 客户端（原 NAS 超时 15 连接/30 读/60 写对齐：socket 覆盖读写双向 inactivity）。 */
        fun defaultWebDavHttpClient(): HttpClient = HttpClient(CIO) {
            install(HttpTimeout) {
                connectTimeoutMillis = 15_000L
                socketTimeoutMillis = 30_000L
            }
        }

        private fun parseRetryAfterMs(value: String?): Long? =
            com.muses.player.core.scrape.http.ScrapeHttp.parseRetryAfterMs(value)
    }
}
