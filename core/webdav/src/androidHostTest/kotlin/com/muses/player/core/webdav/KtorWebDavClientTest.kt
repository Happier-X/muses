package com.muses.player.core.webdav

import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.client.request.HttpRequestData
import io.ktor.http.HttpStatusCode
import io.ktor.http.content.ByteArrayContent
import io.ktor.http.headersOf
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * KtorWebDavClient 单测（P2c：OkHttp/MockWebServer → Ktor MockEngine 重写，语义冻结）。
 *
 * MockEngine 不走真实 socket：多跳按队列顺序应答；requestCount 改计数器；
 * 去 Robolectric（纯 JVM 即可，File 用真实临时文件）。
 */
class KtorWebDavClientTest {

    private data class MockResp(
        val status: Int,
        val body: String = "",
        val headers: Map<String, String> = emptyMap(),
    )

    private class Harness(vararg resps: MockResp) {
        private val queue = ArrayDeque(resps.toList())
        val requests = mutableListOf<HttpRequestData>()
        val logs = mutableListOf<String>()

        private val errorLogStore = object : com.muses.player.core.data.log.ErrorLogStore {
            override val latestSummary = kotlinx.coroutines.flow.MutableStateFlow<String?>(null)
            override fun log(
                level: com.muses.player.core.data.log.ErrorLogStore.Level,
                tag: String,
                message: String,
                throwable: Throwable?,
            ) {
                logs += "$tag:$message"
            }
            override suspend fun dump(): String? = logs.joinToString("\n").ifEmpty { null }
        }

        /** 空仓库 stub：Registry 无任何注册源 */
        private val emptySourceRepo = object : com.muses.player.core.data.repository.SourceRepository {
            override fun observeSources() =
                kotlinx.coroutines.flow.flowOf(emptyList<com.muses.player.core.model.Source>())
            override suspend fun getSource(id: String) = null
            override suspend fun upsert(source: com.muses.player.core.model.Source) = Unit
            override suspend fun deleteById(id: String) = Unit
        }
        private val emptyCredRepo = object : com.muses.player.core.data.repository.CredentialsRepository {
            override suspend fun savePassword(sourceId: String, password: String) = Unit
            override suspend fun getPassword(sourceId: String): String? = null
            override suspend fun clearPassword(sourceId: String) = Unit
        }

        val client = KtorWebDavClient(
            HttpClient(
                MockEngine { req ->
                    requests += req
                    val r = queue.removeFirst()
                    respond(
                        r.body,
                        HttpStatusCode.fromValue(r.status),
                        headersOf(*r.headers.map { (k, v) -> k to listOf(v) }.toTypedArray()),
                    )
                },
            ),
            // 空 Registry（无注册源 → authorizationHeader 恒 null）；本测试用显式 authenticate，不会查它
            WebDavAuthRegistry(emptySourceRepo, emptyCredRepo),
            WebDavRateLimiter.Unlimited,
            errorLogStore,
        ).apply { authenticate("user", "pass") }

    }

    private fun ok(body: String) = MockResp(200, body)
    private fun status(status: Int, body: String = "") = MockResp(status, body)
    private fun throttled() = MockResp(429, "", mapOf("Retry-After" to "0"))

    @Test
    fun `版本探测只接受强ETag`() = runTest {
        val h = Harness(MockResp(200, headers = mapOf("ETag" to "\"v1\"")),
            MockResp(200, headers = mapOf("ETag" to "W/\"v1\"")), MockResp(200))
        assertEquals("\"v1\"", h.client.strongETag("https://example.com/song.mp3"))
        assertEquals(null, h.client.strongETag("https://example.com/song.mp3"))
        assertEquals(null, h.client.strongETag("https://example.com/song.mp3"))
        assertTrue(h.requests.all { it.method.value == "HEAD" })
    }

    @Test
    fun `条件上传发送版本头且412冲突不降级为普通上传`() = runTest {
        val h = Harness(MockResp(412))
        val audio = java.io.File.createTempFile("conditional-put-", ".mp3")
        try {
            audio.writeText("待上传音频")
            var rejected = false
            try {
                h.client.putIfMatch("https://example.com/song.mp3", audio, "\"v1\"")
            } catch (e: WebDavRequestException) {
                assertEquals(412, e.code)
                rejected = true
            }
            assertTrue(rejected)
            assertEquals(1, h.requests.size)
            assertEquals("PUT", h.requests.single().method.value)
            assertEquals("\"v1\"", h.requests.single().headers["If-Match"])
            assertEquals("待上传音频", audio.readText())
        } finally { audio.delete() }
    }

    @Test
    fun get_downloads_file() = runTest {
        val h = Harness(ok("fake audio content"))
        val dest = java.io.File.createTempFile("test-", ".mp3")
        dest.deleteOnExit()

        val result = h.client.get("https://example.com/dav/music/song.mp3", dest)
        assertEquals("fake audio content", result.readText())
    }

    @Test
    fun get_throws_on_error() = runTest {
        val h = Harness(status(404))
        val dest = java.io.File.createTempFile("test-", ".mp3")
        dest.deleteOnExit()

        try {
            h.client.get("https://example.com/dav/music/missing.mp3", dest)
            assert(false) { "Expected WebDavRequestException" }
        } catch (e: WebDavRequestException) {
            assertEquals(404, e.code)
        }
    }

    @Test
    fun put_uploads_file() = runTest {
        val h = Harness(MockResp(201))
        val source = java.io.File.createTempFile("upload-", ".mp3")
        source.writeText("test data")
        source.deleteOnExit()

        h.client.put("https://example.com/dav/music/uploaded.mp3", source)

        val recorded = h.requests.single()
        assertEquals("PUT", recorded.method.value)
        assertEquals("test data", (recorded.body as ByteArrayContent).bytes().decodeToString())
    }

    // ── 429 退避与限流埋点（任务 08-27-webdav-playback-429） ─────────────────

    @Test
    fun get_429_retry_once_then_success() = runTest {
        val h = Harness(throttled(), ok("ok-after-429"))
        val dest = java.io.File.createTempFile("test-429-", ".mp3")
        dest.deleteOnExit()
        val result = h.client.get("https://example.com/dav/music/song.mp3", dest)
        assertEquals("ok-after-429", result.readText())
        assertEquals(2, h.requests.size)
        assertTrue(h.logs.any { it.contains("429") })
    }

    @Test
    fun get_429_second_attempt_throws_and_logs() = runTest {
        val h = Harness(throttled(), throttled())
        val dest = java.io.File.createTempFile("test-429-fail-", ".mp3")
        dest.deleteOnExit()
        try {
            h.client.get("https://example.com/dav/music/song.mp3", dest)
            assert(false) { "应抛 http 429" }
        } catch (e: java.io.IOException) {
            assertEquals("http 429", e.message)
        }
        assertEquals(2, h.requests.size)
        assertTrue(h.logs.any { it.contains("429") })
    }

    @Test
    fun get_429_without_retry_after_uses_default_delay_and_retries() = runTest {
        val h = Harness(status(429), ok("ok-default"))
        val dest = java.io.File.createTempFile("test-429-default-", ".mp3")
        dest.deleteOnExit()
        val result = h.client.get("https://example.com/dav/music/song2.mp3", dest)
        assertEquals("ok-default", result.readText())
        assertEquals(2, h.requests.size)
    }

}
