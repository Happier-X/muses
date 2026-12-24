package com.muses.player.core.ai

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class AiRecommendParsingTest {
    @Test
    fun 配置解析去尾斜杠与可用性() {
        // 完整自填 → 可用
        val full = AiRecommendConfig(
            baseUrl = "https://my-relay.example.com/v1/",
            model = "my-model",
            apiKey = "sk-test",
        )
        // 尾斜杠要去掉，避免拼出 //chat/completions
        assertEquals("https://my-relay.example.com/v1", full.resolvedBaseUrl)
        assertEquals("my-model", full.resolvedModel)
        assertTrue(full.isUsable)

        // 缺地址 → 不可用
        assertFalse(AiRecommendConfig(model = "m", apiKey = "sk-test").isUsable)

        // 缺模型 → 不可用
        assertFalse(AiRecommendConfig(baseUrl = "https://host/v1", apiKey = "sk-test").isUsable)

        // 缺 Key → 不可用
        assertFalse(AiRecommendConfig(baseUrl = "https://host/v1", model = "m").isUsable)
    }
}
