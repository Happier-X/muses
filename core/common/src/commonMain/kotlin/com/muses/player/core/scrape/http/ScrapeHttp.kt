package com.muses.player.core.scrape.http
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.webdav.WebDavRateLimiter
import com.muses.player.core.network.ProviderRequestGate
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.observeProviderRequest
import io.ktor.client.HttpClient
import com.muses.player.core.lyrics.http.HttpPlan
import com.muses.player.core.lyrics.http.providerHttpClient
import io.ktor.client.request.prepareRequest
import io.ktor.client.statement.bodyAsText
import io.ktor.client.statement.bodyAsChannel
import io.ktor.utils.io.readAvailable
import java.io.ByteArrayOutputStream
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.delay
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlin.math.min

/** 每次重试重新获取限流许可。Go 决定等待时间、重试上限及读取策略。 */
class ScrapeHttp(
    private val client: HttpClient = providerHttpClient(),
    private val rateLimiter: WebDavRateLimiter = WebDavRateLimiter(),
    private val nowMs: () -> Long = { platformNowMs() },
    private val requestGate: ProviderRequestGate = ProviderRequestGate.Shared,
) {

    /** 跨端文本 GET：非 2xx 抛 IOException("http <status>")，429 自动退避重试 1 次 */
    suspend fun getText(url: String, headers: Map<String, String> = emptyMap()): String =
        executeWithRetry(url, headers) { bodyAsText() }

    /** 文本 GET + JSON 解析；解析失败抛序列化异常（与 Web JSON.parse 抛错一致） */
    suspend fun getJson(url: String, headers: Map<String, String> = emptyMap()): JsonElement {
        val text = getText(url, headers)
        // 响应结构不稳定，调用方用 JsonElement 松散解析，不做强类型映射
        return observeProviderRequest(url) { Json.parseToJsonElement(text) }
    }

    /** 动态封面端点先验证状态和图片头；按块读取并及时关闭响应，不完整下载大图。 */
    suspend fun verifyImage(url: String) {
        readCover(url, emptyMap(), MAX_COVER_BYTES, true)
    }

    suspend fun getBytes(url: String, headers: Map<String, String> = emptyMap(), maxBytes: Int = MAX_COVER_BYTES): ByteArray {
        require(maxBytes > 0) { "封面大小上限必须大于零" }
        return readCover(url, headers, maxBytes, false)
    }

    private suspend fun readCover(url: String, headers: Map<String, String>, limit: Int, verify: Boolean) =
        executeWithRetry(url, headers) {
            val channel = bodyAsChannel()
            val length = this.headers["Content-Length"]
            val mime = this.headers["Content-Type"]
            try {
                val plan = coverReadPlan(length, limit, verify)
                    ?: if (verify) throw com.muses.player.core.network.ProviderResponseException()
                    else throw java.io.IOException("封面数据超过大小上限")
                val bytes = plan.read { buffer, count -> channel.readAvailable(buffer, 0, count) }
                if (plan.probe && !hostResult<Boolean>(HostApi.transportImage(
                    mime = mime,
                    prefix = kotlin.io.encoding.Base64.encode(bytes),
                ))) throw com.muses.player.core.network.ProviderResponseException()
                bytes
            } finally { channel.cancel(null) }
        }

    private sealed interface RequestAttempt<out T> {
        data class Success<T>(val value: T) : RequestAttempt<T>
        data class Retry(val delayMs: Long?) : RequestAttempt<Nothing>
    }

    /** 共享的 429 感知重试骨架：限流 acquire + Retry-After 退避 + 最多 1 次重试。 */
    private suspend fun <T> executeWithRetry(
        url: String,
        headers: Map<String, String>,
        onSuccess: suspend io.ktor.client.statement.HttpResponse.() -> T,
    ): T = requestGate.withSource(url) {
        val request = hostResult<HttpPlan>(HostApi.requestPlanScrape(payload(headers)))
        var attempt = 0
        while (true) {
            rateLimiter.acquire()
            beforeRequest()
            val outcome = client.prepareRequest(url) { request.configure(this) }.execute { response ->
                val plan = hostResult<JsonObject>(HostApi.httpResponse(
                    status = response.status.value, attempt = if (response.status.value == 429) attempt++ else null,
                    header = response.headers["Retry-After"], now = if (response.status.value == 429) nowMs() else null
                ))
                if (plan["success"]?.jsonPrimitive?.boolean == true) RequestAttempt.Success(response.onSuccess())
                else {
                    response.bodyAsChannel().cancel(null)
                    if ("limited" !in plan) throw ProviderHttpException(response.status.value)
                    RequestAttempt.Retry(plan["wait"]?.jsonPrimitive?.longOrNull)
                }
            }
            if (outcome is RequestAttempt.Success) return@withSource outcome.value
            delay((outcome as RequestAttempt.Retry).delayMs ?: throw ProviderHttpException(429))
        }
        @Suppress("UNREACHABLE_CODE")
        error("请求循环意外结束")
    }

    companion object {
        /** 单张下载封面最多 20 MiB；不依赖服务器提供长度。 */
        const val MAX_COVER_BYTES: Int = 20 * 1024 * 1024
    }
}

@kotlinx.serialization.Serializable
internal data class ReadPlan(val buffer: Int, val maximum: Int, val probe: Boolean) {
    suspend fun read(receive: suspend (ByteArray, Int) -> Int): ByteArray {
        val out = ByteArrayOutputStream(buffer)
        val bytes = ByteArray(buffer)
        while (true) {
            currentCoroutineContext().ensureActive()
            val left = maximum - out.size()
            if (probe && left == 0) break
            val n = receive(bytes, min(bytes.size.toLong(), left.toLong() + 1).toInt())
            if (n < 0) break
            if (n > left) throw java.io.IOException("封面数据超过大小上限")
            out.write(bytes, 0, n)
        }
        return out.toByteArray()
    }
}

internal fun coverReadPlan(length: String?, limit: Int, verify: Boolean) = hostResult<ReadPlan?>(HostApi.httpPolicyCover(length = length, limit = limit, verify = verify))
