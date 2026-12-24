package com.muses.player.core.scrape.http
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.webdav.WebDavRateLimiter
import com.muses.player.core.network.ProviderRequestGate
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.observeProviderRequest
import io.ktor.client.HttpClient
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.request.prepareGet
import io.ktor.client.request.header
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

/**
 * 刮削引擎共享 HTTP GET 工具（P2c：OkHttp → Ktor-client CIO，搬入 commonMain）。
 *
 * 规格书 = src/features/cover/http.ts 的 httpGetText / httpGetJson：
 * - 非 2xx 直接抛错（错误消息 `http <status>`），不重试、不回退；
 * - JSON 解析失败向上抛出（kw provider 自行捕获返回 null 的行为在 provider 内对齐）。
 *
 * 限流与退避（任务 08-27-scrape-throttle-429，铁律冻结）：
 * - 全局 [WebDavRateLimiter]（默认 4 rps）在每次请求前 acquire；
 * - 命中 429 时解析 Retry-After（秒数或 HTTP-date），delay(min(computed, 8s)) 后重试 1 次；
 * - 二次 429 抛 IOException("http 429") 交上层归为 NETWORK。
 *
 * P2c 变更点（仅传输层，骨架逐行平移）：
 * - `parseRetryAfterMs` 的 java.time 改 `nowMs` 注入（commonMain 无 java.time）；
 * - `java.io.IOException` → `kotlinx.io.IOException`（provider 全为泛 catch，安全）。
 */
class ScrapeHttp(
    private val client: HttpClient = defaultScrapeHttpClient(),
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
                if (plan.probe && !workflow<Boolean>("transport") {
                        put("cmd", "image")
                        put("mime", mime)
                        put("prefix", kotlin.io.encoding.Base64.encode(bytes))
                    }) throw com.muses.player.core.network.ProviderResponseException()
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
        var attempt = 0
        while (true) {
            rateLimiter.acquire()
            beforeRequest()
            val outcome = client.prepareGet(url) {
                headers.forEach { (name, value) -> header(name, value) }
            }.execute { response ->
                val plan = workflow<JsonObject>("httpPolicy") {
                    put("cmd", "response")
                    put("status", response.status.value)
                    if (response.status.value == 429) {
                        put("attempt", attempt++)
                        put("header", response.headers["Retry-After"])
                        put("now", nowMs())
                    }
                }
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

        /** 二次 429 退避上限 8s（design.md）。 */
        const val MAX_RETRY_AFTER_MS: Long = 8000L

        /** 无 Retry-After 时的默认退避 1s。 */
        const val DEFAULT_429_DELAY_MS: Long = 1000L

        /** 默认 CIO 客户端（原 `OkHttpClient()` 默认 10s 连接/读超时对齐）。 */
        fun defaultScrapeHttpClient(): HttpClient = HttpClient(CIO) {
            install(HttpTimeout) {
                requestTimeoutMillis = 15_000L
                connectTimeoutMillis = 10_000L
                socketTimeoutMillis = 10_000L
            }
        }

        /**
         * 解析 Retry-After 头（秒数或 HTTP-date）。
         * - 秒数：直接 *1000；
         * - HTTP-date：按 RFC1123 解析与当前时间差值；
         * - 解析失败返回 null 由调用方回退默认延迟。
         *
         * P2c：commonMain 无 java.time，HTTP-date 改手动解析（RFC1123 固定格式，
         * 日/月映射表 + GMT epoch 换算，不依赖平台时区库）。
         * public 可见性：下游 :core:scrape 单测直接断言（原同模块 internal 语义）。
         */
        fun retryDelay(header: String?, attempt: Int, now: Long = platformNowMs()): Long? = workflow("transport") {
            put("cmd", "retry")
            put("status", 429)
            put("header", header)
            put("attempt", attempt)
            put("now", now)
        }

        fun parseRetryAfterMs(value: String?, nowMs: () -> Long = { platformNowMs() }): Long? = workflow("transport") {
            put("cmd", "delay")
            put("header", value)
            put("now", nowMs())
        }

        fun parseHttpDateToEpochMs(value: String): Long? = workflow("playback") {
            put("cmd", "date")
            put("path", value)
        }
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

internal fun coverReadPlan(length: String?, limit: Int, verify: Boolean) = workflow<ReadPlan?>("httpPolicy") {
    put("cmd", "cover")
    put("length", length)
    put("limit", limit)
    put("verify", verify)
}
