package com.muses.player.core.lxsdk

import com.muses.player.core.lxsdk.http.LxHttpClient
import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.client.plugins.HttpRequestTimeoutException
import io.ktor.client.plugins.HttpTimeout
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class LxHttpClientTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    @Test
    fun `脚本超时生效且超时后可再次请求`() = runBlocking {
        val mock = MockEngine { request ->
            if (request.url.encodedPath == "/slow") delay(2000)
            respond("正常响应")
        }
        val client = HttpClient(mock) {
            install(HttpTimeout) { requestTimeoutMillis = 5000 }
        }
        val http = LxHttpClient(client)
        try {
            assertFailsWith<HttpRequestTimeoutException> {
                http.requestResponseJson("http://api.test/slow", """{"timeout":50}""")
            }
            val raw = http.requestResponseJson("http://api.test/fast", """{"timeout":1000}""")
            val response = Json.parseToJsonElement(raw).jsonObject
            assertEquals(200, response.getValue("statusCode").jsonPrimitive.int)
            assertEquals("正常响应", response.getValue("body").jsonPrimitive.content)
        } finally { client.close() }
    }
}
