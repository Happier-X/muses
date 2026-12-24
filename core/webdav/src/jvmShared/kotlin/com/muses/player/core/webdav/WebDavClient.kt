package com.muses.player.core.webdav

import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.*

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
        return workflow("transport") {
            put("cmd", "etag")
            put("status", response.status.value)
            put("tag", response.headers["ETag"])
        }
    }

    override suspend fun putIfMatch(url: String, source: File, eTag: String?) {
        transfer(url, source = source, conditional = true, tag = eTag)
    }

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
        transfer(url, dest = dest)
        return dest
    }

    override suspend fun put(url: String, source: File) {
        transfer(url, source = source)
    }

    private suspend fun transfer(
        url: String, source: File? = null, dest: File? = null,
        conditional: Boolean = false, tag: String? = null,
    ) {
        val address = encodeUrl(url)
        var attempt = 0
        while (true) {
            rateLimiter.acquire()
            val response = httpClient.request(address) {
                effectiveAuthHeader(url)?.let { header("Authorization", it) }
                if (source != null) {
                    method = HttpMethod.Put
                    tag?.let { header("If-Match", it) }
                    setBody(ByteArrayContent(source.readBytes(), ContentType.Application.OctetStream))
                }
            }
            val status = response.status.value
            if (dest != null && response.status.isSuccess()) {
                dest.parentFile?.mkdirs()
                streamToFile(response, dest)
                return
            }
            response.bodyAsText()
            if (!conditional && status == 429) {
                val wait = com.muses.player.core.scrape.http.ScrapeHttp.retryDelay(response.headers["Retry-After"], attempt++)
                val failure = if (wait == null) IOException("http 429") else null
                errorLogStore.log(ErrorLogStore.Level.WARN, "WebDavClient", "http 429 等待毫秒=$wait", failure)
                delay(wait ?: throw requireNotNull(failure))
                continue
            }
            val message = workflow<String?>("transport") {
                put("cmd", "dav")
                put("status", status)
                put("conditional", conditional)
                put("upload", source != null)
            } ?: return
            if (!conditional && status in listOf(401, 403)) throw WebDavAuthException(message)
            throw WebDavRequestException(status, message)
        }
    }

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
        internal fun encodeUrl(raw: String): String = workflow("transport") {
            put("cmd", "url")
            put("raw", raw)
        }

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
    }
}
