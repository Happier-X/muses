package com.muses.player.core.lxsdk.http
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import io.ktor.client.HttpClient
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.request.request
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 洛雪 `lx.request(url, options, callback)` 的 Ktor 实现。
 *
 * options 支持（对齐洛雪规范）：`method` / `headers` / `body` / `form` / `formData` / `timeout`。
 * 返回响应体文本（由 JS shim 负责 JSON 解析，与洛雪宿主行为一致）。
 *
 * 说明：洛雪源普遍依赖真实网络与特定 UA/Referer，本层不做重试与限流——
 * 「保留失败语义」交脚本自行 catch（脚本里大量 `request(...).catch(...)` 逻辑）。
 */
class LxHttpClient(
    private val client: HttpClient = defaultLxHttpClient(),
    private val json: Json = Json { ignoreUnknownKeys = true; isLenient = true },
) {

    /**
     * 执行请求，返回响应体文本。
     * 非 2xx 不抛错（脚本可能依赖错误响应体内容），仅网络异常向上抛。
     */
    suspend fun request(url: String, optionsJson: String?): String {
        return execute(url, optionsJson).bodyAsText()
    }

    /** 向 JS 传递真实响应，避免丢失状态码和 Content-Length 等头部。 */
    suspend fun requestResponseJson(url: String, optionsJson: String?): String {
        val response = execute(url, optionsJson)
        return buildJsonObject {
            put("body", response.bodyAsText())
            put("statusCode", response.status.value)
            put("headers", buildJsonObject {
                response.headers.entries().forEach { (name, values) ->
                    put(name.lowercase(), values.joinToString(", "))
                }
            })
        }.toString()
    }

    private suspend fun execute(url: String, optionsJson: String?): HttpResponse {
        val raw = optionsJson?.let { runCatching { json.parseToJsonElement(it).toString() }.getOrNull() }
        val plan = workflow<com.muses.player.core.lyrics.http.HttpPlan>("requestPlan") {
            put("cmd", "script")
            put("raw", raw ?: "{}")
        }
        return plan.execute(client, url)
    }

    companion object {
        fun defaultLxHttpClient(): HttpClient = HttpClient(CIO) {
            expectSuccess = false
            install(HttpTimeout) {
                requestTimeoutMillis = 20_000
                connectTimeoutMillis = 10_000
                socketTimeoutMillis = 20_000
            }
        }
    }
}
