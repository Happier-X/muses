package com.muses.player.core.search

import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.flow.flowOf
import kotlinx.serialization.json.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** 宿主的单平台查询与播放队列登记。 */
class OnlineSearchServiceTest {

    /** 可编程假 provider：按平台返回结果或抛错 */
    private class FakeProvider(
        override val platform: String,
        override val displayName: String,
        private val results: List<OnlineSearchResult> = emptyList(),
        private val error: String? = null,
        private val hasMore: Boolean = false,
    ) : OnlineSearchProvider {
        var calls = 0
            private set

        override suspend fun search(keyword: String, page: Int, pageSize: Int): OnlineSearchPage {
            calls++
            if (error != null) throw OnlineSearchException(platform, error)
            return OnlineSearchPage(platform, keyword, page, results, hasMore)
        }
    }

    private fun result(platform: String, id: String) = OnlineSearchResult(
        platform = platform,
        songId = id,
        name = "歌$id",
        artist = "歌手",
        album = "专辑",
        durationMs = 200_000,
        coverUrl = null,
        musicInfoJson = """{"songmid":"$id"}""",
    )

    @Test
    fun `platforms 与 platformNames 反映注册顺序`() {
        val svc = OnlineSearchService(
            listOf(
                FakeProvider("kw", "酷我音乐"),
                FakeProvider("tx", "QQ音乐"),
            ),
        )
        assertEquals(listOf("kw", "tx"), svc.platforms)
        assertEquals("酷我音乐", svc.platformNames["kw"])
    }

    @Test
    fun `单平台搜索命中对应 provider`() = runTest {
        val kw = FakeProvider("kw", "酷我音乐", listOf(result("kw", "1")))
        val svc = OnlineSearchService(listOf(kw, FakeProvider("tx", "QQ音乐")))
        val page = svc.search("kw", "关键词")
        assertEquals(1, page.results.size)
        assertEquals(1, kw.calls)
    }

    @Test
    fun `不支持的平台抛出可读异常`() = runTest {
        val svc = OnlineSearchService(listOf(FakeProvider("kw", "酷我音乐")))
        val ex = kotlin.test.assertFailsWith<OnlineSearchException> { svc.search("mg", "x") }
        assertTrue(ex.message!!.contains("mg"))
    }

    @Test fun 分页只返回增量且保留旧播放队列() = runTest {
        val rows = mutableListOf(result("kw", "1"), result("kw", "2"))
        val provider = FakeProvider("kw", "酷我音乐", rows, hasMore = true)
        val session = OnlineSearchSession(OnlineSearchService(listOf(provider)), flowOf("320k"))
        fun request(page: Int, parent: String) = buildJsonObject {
            put("keyword", "歌手")
            put("platform", "kw")
            put("page", page)
            put("pageSize", 30)
            put("appendTo", parent)
        }
        val first = session.providerPage(request(1, "")).getValue("pageId").jsonPrimitive.content
        rows.removeAt(0)
        rows.add(result("kw", "3"))
        val next = session.providerPage(request(2, first))
        assertEquals(2, next.getValue("songs").jsonArray.size)
        assertEquals(true, next.getValue("hasMore").jsonPrimitive.boolean)
        val second = next.getValue("pageId").jsonPrimitive.content
        assertEquals(listOf("online:kw:1", "online:kw:2", "online:kw:3"), session.queue(second, "online:kw:3").map { it.id })
        assertEquals(2, session.queue(first, "online:kw:1").size)
        kotlin.test.assertFailsWith<IllegalArgumentException> { session.providerPage(request(2, "expired")) }
        assertEquals(2, provider.calls)
    }

    @Test
    fun `结果可直接转为播放引用与曲目`() = runTest {
        val r = result("tx", "001TQYtM47BGjK")
        val ref = r.toTrackRef("src-1", quality = "320k")
        assertEquals("tx", ref.platform)
        assertEquals("src-1", ref.sourceId)
        // path 编码可无损还原
        val decoded = com.muses.player.core.model.online.OnlineTrackRef.parse(ref.encode())
        assertEquals("001TQYtM47BGjK", decoded?.musicInfoJson?.let {
            kotlinx.serialization.json.Json.parseToJsonElement(it)
                .let { e -> (e as kotlinx.serialization.json.JsonObject)["songmid"] }
                ?.let { v -> (v as kotlinx.serialization.json.JsonPrimitive).content }
        })

        val song = r.toSong("src-1")
        assertEquals("online:tx:001TQYtM47BGjK", song.id)
        assertEquals(com.muses.player.core.model.SourceType.ONLINE, song.sourceType)
        assertEquals("歌001TQYtM47BGjK", song.title)
        assertEquals(200L, song.durationSec)
    }
}
