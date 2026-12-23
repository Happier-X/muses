package com.muses.player.core.search

import kotlin.test.Test
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking

class ChartProviderSmokeTest {

    private fun enabled(): Boolean = System.getenv("MUSES_ONLINE_SMOKE") == "1"

    @Test
    fun QQ搜索封面可拼接() = runBlocking {
        if (!enabled()) return@runBlocking println("SKIP ChartProviderSmokeTest：未设置 MUSES_ONLINE_SMOKE=1")
        val page = com.muses.player.core.search.provider.TxSearchProvider().search("周杰伦", page = 1, pageSize = 10)
        val withCover = page.results.count { !it.coverUrl.isNullOrBlank() }
        println("[smoke] QQ 搜索 ${page.results.size} 首，有封面 $withCover，示例=${page.results.firstOrNull()?.coverUrl}")
        assertTrue(withCover >= page.results.size / 2, "QQ 搜索封面拼接失败（仅 $withCover/${page.results.size}）")
    }

    @Test
    fun 酷狗与网易搜索封面() = runBlocking {
        if (!enabled()) return@runBlocking println("SKIP ChartProviderSmokeTest：未设置 MUSES_ONLINE_SMOKE=1")
        val kg = com.muses.player.core.search.provider.KgSearchProvider().search("周杰伦", page = 1, pageSize = 10)
        val wy = com.muses.player.core.search.provider.WySearchProvider().search("周杰伦", page = 1, pageSize = 10)
        println("[smoke] 酷狗搜索有封面 ${kg.results.count { !it.coverUrl.isNullOrBlank() }}/${kg.results.size}，示例=${kg.results.firstOrNull()?.coverUrl}")
        println("[smoke] 网易搜索有封面 ${wy.results.count { !it.coverUrl.isNullOrBlank() }}/${wy.results.size}，示例=${wy.results.firstOrNull()?.coverUrl}")
        assertTrue(kg.results.any { !it.coverUrl.isNullOrBlank() }, "酷狗搜索封面缺失")
    }
}
