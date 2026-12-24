package com.muses.player.core.lyrics

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.scrape.GoMetadata
import kotlinx.serialization.json.*
import com.muses.player.core.lyrics.provider.lookupLyrics
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import com.muses.player.core.model.online.OnlineTrackRef
import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PlatformLyricsIdentityTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private data class Hit(val title: String?, val artist: String?,
        val album: String? = null, val durationSec: Double? = null)

    private fun pickBest(items: List<Hit>, query: OnlineLyricsQuery): Hit? {
        val reply = GoMetadata.call("lyrics") {
            put("source", "wy")
            put("stage", "platformSearch")
            put("title", query.title)
            put("artist", query.artist)
            put("duration", query.durationSec)
            put("raw", buildJsonObject {
                putJsonObject("result") {
                    putJsonArray("songs") {
                        items.forEachIndexed { i, hit -> addJsonObject {
                            put("id", i + 1)
                            put("name", hit.title)
                            put("duration", hit.durationSec?.times(1000))
                            putJsonArray("artists") { addJsonObject { put("name", hit.artist) } }
                        } }
                    }
                }
            }.toString())
        }
        val index = Json.parseToJsonElement(reply).jsonObject["value"]?.jsonPrimitive?.int ?: return null
        return items[index - 1]
    }

    @Test fun `无关歌曲同名翻唱和现场版都不能冒充嗜好`() {
        val query = OnlineLyricsQuery("online:wy:123", "嗜好", "颜人中")
        assertNull(pickBest(listOf(Hit("别的歌", "其他歌手")), query))
        assertNull(pickBest(listOf(Hit("嗜好", "其他歌手")), query))
        assertNull(pickBest(listOf(Hit("嗜好 (Live)", "颜人中")), query))
        val original = Hit("嗜好", "颜人中")
        assertEquals(original, pickBest(listOf(Hit("嗜好 (Live)", "颜人中"), original), query))
    }

    @Test fun `不同平台不能复用网易歌曲 ID`() {
        fun plan(source: String) = Json.parseToJsonElement(GoMetadata.call("lyrics") {
            put("source", source)
            put("title", "嗜好")
            put("ref", Json.encodeToJsonElement(OnlineTrackRef("wy", """{"songmid":123}""", "source")))
        }).jsonObject
        assertEquals("123", plan("wy")["value"]?.jsonPrimitive?.content)
        assertEquals("platformSearch", plan("tx")["stage"]?.jsonPrimitive?.content)
    }

    @Test fun `歌名歌手相同但时长不符也拒绝`() {
        val query = OnlineLyricsQuery("track", "嗜好", "颜人中", durationSec = 240.0)
        assertNull(pickBest(listOf(Hit("嗜好", "颜人中", durationSec = 160.0)), query))
    }

    @Test fun `网易原歌曲 ID 直接获取歌词不再搜索同名版本`() = runTest {
        val requests = mutableListOf<String>()
        val client = HttpClient(MockEngine { request ->
            requests += request.url.toString()
            respond(if (request.url.toString().contains("/eapi/")) "{}"
                else """{"lrc":{"lyric":"[00:01.00]原平台歌词"}}""", HttpStatusCode.OK)
        })
        try {
            val hit = lookupLyrics(LyricsHttp(client), OnlineLyricsQuery("track", "嗜好", "颜人中",
                trackRef = OnlineTrackRef("wy", """{"songmid":123}""", "source")), "wy")
            assertEquals("[00:01.00]原平台歌词", hit?.text)
            assertTrue(requests.none { it.contains("search") })
            assertTrue(requests.first().contains("/song/lyric"))
            assertTrue(requests.last().contains("id=123"))
        } finally { client.close() }
    }
}
