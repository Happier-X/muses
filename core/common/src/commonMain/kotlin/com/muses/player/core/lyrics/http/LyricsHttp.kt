package com.muses.player.core.lyrics.http
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload

import io.ktor.client.HttpClient
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.plugins.timeout
import io.ktor.client.request.request
import io.ktor.client.request.HttpRequestBuilder
import io.ktor.http.HttpMethod
import io.ktor.client.statement.HttpResponse
import io.ktor.client.request.header
import io.ktor.client.request.setBody
import io.ktor.client.statement.bodyAsText
import io.ktor.http.isSuccess
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.ProviderRequestGate
import com.muses.player.core.network.observeProviderRequest
import kotlinx.serialization.json.Json

/** 超时和请求内容由 Go 逐次指定，保留 Ktor 的取消与流式读取。 */
fun providerHttpClient() = HttpClient(CIO) {
    expectSuccess = false
    install(HttpTimeout)
}

class LyricsHttp(
    private val client: HttpClient = providerHttpClient(),
    private val requestGate: ProviderRequestGate = ProviderRequestGate.Shared,
) {
    suspend fun getText(url: String, headers: Map<String, String> = emptyMap(), timeoutSec: Long? = null) =
        execText(url, headers, timeoutSec, null)

    suspend fun getJson(url: String, headers: Map<String, String> = emptyMap(), timeoutSec: Long? = null) =
        observeProviderRequest(url) { Json.parseToJsonElement(getText(url, headers, timeoutSec)) }

    suspend fun postText(url: String, body: String, headers: Map<String, String> = emptyMap()) =
        execText(url, headers, null, body)

    suspend fun postJson(url: String, body: String, headers: Map<String, String> = emptyMap()) =
        observeProviderRequest(url) { Json.parseToJsonElement(postText(url, body, headers)) }

    private suspend fun execText(url: String, headers: Map<String, String>, seconds: Long?, body: String?) =
        requestGate.withSource(url) {
            val plan = hostResult<HttpPlan>(HostApi.requestPlanLyrics(payload(headers), body, seconds))
            beforeRequest()
            val response = plan.execute(client, url)
            if (!response.status.isSuccess()) throw ProviderHttpException(response.status.value)
            response.bodyAsText()
        }
}

@kotlinx.serialization.Serializable
data class HttpPlan(
    val method: String,
    val headers: Map<String, String> = emptyMap(),
    val body: String? = null,
    val timeout: Long? = null,
    val connect: Long? = null,
    val read: Long? = null,
) {
    suspend fun execute(client: HttpClient, url: String): HttpResponse = client.request(url) { configure(this) }

    fun configure(builder: HttpRequestBuilder) {
        with(builder) {
            method = HttpMethod.parse(this@HttpPlan.method)
            this@HttpPlan.headers.forEach { (key, value) -> header(key, value) }
            timeout {
                connect?.let { connectTimeoutMillis = it }
                read?.let { socketTimeoutMillis = it }
                this@HttpPlan.timeout?.let { requestTimeoutMillis = it }
            }
            this@HttpPlan.body?.let { setBody(it) }
        }
    }
}
