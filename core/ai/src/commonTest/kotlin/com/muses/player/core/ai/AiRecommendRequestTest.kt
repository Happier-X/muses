package com.muses.player.core.ai

import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpHeaders
import io.ktor.http.headersOf
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals

class AiRecommendRequestTest {
    @Test
    fun 单次调用只请求一次并保留候选内容() = runTest {
        var requests = 0
        val client = HttpClient(MockEngine {
            requests++
            respond("""{"choices":[{"message":{"content":"[{\"name\":\"海阔天空\",\"artist\":\"Beyond\"}]"}}]}""",
                headers = headersOf(HttpHeaders.ContentType, "application/json"))
        })
        try {
            val content = AiChatClient(client).complete(
                AiRecommendConfig("https://example.com/v1", "test", "fake-key"), "推荐助手", "推荐歌曲")
            assertEquals("""[{"name":"海阔天空","artist":"Beyond"}]""", content)
            assertEquals(1, requests)
        } finally { client.close() }
    }
}
