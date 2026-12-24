package com.muses.player.core.network

import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.*

import io.ktor.client.plugins.HttpRequestTimeoutException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.withContext
import kotlinx.io.IOException
import kotlinx.serialization.SerializationException
import kotlin.coroutines.AbstractCoroutineContextElement
import kotlin.coroutines.CoroutineContext

/** 不携带响应正文、请求参数或鉴权信息的失败类型。 */
enum class ProviderFailureKind {
    RATE_LIMITED, AUTH, TIMEOUT, SERVER, RESPONSE, NETWORK, UNKNOWN;

    val message: String get() = messages.getValue(name)

    companion object {
        private val messages by lazy { workflow<Map<String, String>>("providerPolicy") { put("cmd", "messages") } }
    }
}

class ProviderHttpException(val status: Int) : IOException("http $status")
class ProviderResponseException : IOException("来源响应内容无效")
class ProviderTimeoutException : IOException("来源请求超时")

fun providerFailureKind(error: Exception): ProviderFailureKind = workflow("providerPolicy") {
    put("cmd", "kind")
    put("status", (error as? ProviderHttpException)?.status)
    put("timeout", error is ProviderTimeoutException || error is HttpRequestTimeoutException)
    put("invalid", error is ProviderResponseException || error is SerializationException)
    put("network", error is IOException)
}

private class FailureCapture : AbstractCoroutineContextElement(Key) {
    companion object Key : CoroutineContext.Key<FailureCapture>
    var failure: Exception? = null
}

/** 保留来源内部的备用接口回退；只有最终没有候选时，才重新抛出被内部吞掉的传输失败。 */
suspend fun <T> captureProviderFailures(block: suspend () -> T): T {
    val capture = FailureCapture()
    val result = withContext(capture) { block() }
    if (result == null || (result is Collection<*> && result.isEmpty())) capture.failure?.let { throw it }
    return result
}

/** 部分查询协议以 404 表示未收录，仅在调用者明确声明的请求作用域内豁免。 */
private object ExpectedProviderNotFound : AbstractCoroutineContextElement(Key) {
    object Key : CoroutineContext.Key<ExpectedProviderNotFound>
}
suspend fun <T> expectingProviderNotFound(block: suspend () -> T): T = withContext(ExpectedProviderNotFound) { block() }

suspend fun <T> observeProviderRequest(url: String, block: suspend () -> T): T = try {
    block()
} catch (e: CancellationException) {
    throw e
} catch (e: Exception) {
    // LRCLIB 的精确查询以 404 表示未收录，仍应继续搜索接口，不能显示为来源失败。
    val optional = currentCoroutineContext()[ExpectedProviderNotFound.Key] != null
    val capture = currentCoroutineContext()[FailureCapture]
    if (capture != null) {
        val location = (e as? ProviderHttpException)?.let { io.ktor.http.Url(url) }
        val expected = location != null && workflow<Boolean>("providerPolicy") {
            put("cmd", "expected")
            put("status", (e as? ProviderHttpException)?.status)
            put("optional", optional)
            put("host", location.host)
            put("path", location.encodedPath)
        }
        if (!expected) synchronized(capture) { if (capture.failure == null) capture.failure = e }
    }
    throw e
}
