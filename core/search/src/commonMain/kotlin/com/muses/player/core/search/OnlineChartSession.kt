package com.muses.player.core.search

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlin.time.Clock

/** 与旧版探索页共用缓存，返回目录、整榜歌曲和可重播的队列引用。 */
class OnlineChartSession(
    private val service: OnlineChartService,
    private val cache: OnlineChartCacheStore,
    private val results: OnlineSearchSession,
) {
    private val visibleCharts = MutableStateFlow<List<OnlineChart>>(emptyList())

    suspend fun catalog(refresh: Boolean): JsonObject {
        val cached = cache.loadCatalogs()
        var catalog = cached[PLATFORM]
        var message: String? = null
        if (refresh || !cache.isCatalogFresh(catalog?.updatedAt ?: 0)) {
            try {
                val outcome = service.charts(listOf(PLATFORM)).singleOrNull()
                val charts = when (outcome) {
                    is PlatformChartsOutcome.Success -> outcome.charts
                    is PlatformChartsOutcome.Failure -> throw (outcome.cause ?: IllegalStateException(outcome.message))
                    null -> error("网易云榜单暂时不可用")
                }
                check(charts.isNotEmpty()) { "暂无可用榜单" }
                val updated = CachedChartCatalog(charts, Clock.System.now().toEpochMilliseconds())
                catalog = updated
                cache.saveCatalogs(cached + (PLATFORM to updated))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (catalog == null) throw e
                message = "榜单更新失败，正在显示缓存"
            }
        }
        val charts = requireNotNull(catalog).charts
        visibleCharts.value = charts
        return buildJsonObject {
            put("message", message)
            putJsonArray("charts") {
                for (chart in charts) add(buildJsonObject {
                    put("id", chart.chartId)
                    put("name", chart.name)
                    put("updateInfo", chart.updateInfo)
                    put("coverId", chart.coverUrl?.let { coverId(chart.chartId) })
                })
            }
        }
    }

    suspend fun songs(chartId: String, refresh: Boolean): JsonObject {
        require(chartId.toLongOrNull()?.let { it > 0 } == true) { "无效的榜单编号" }
        val cached = cache.loadSongs(PLATFORM, chartId)?.takeUnless { it.hasMore }
        val chart = visibleCharts.value.firstOrNull { it.chartId == chartId }
            ?: cache.loadCatalogs()[PLATFORM]?.charts?.firstOrNull { it.chartId == chartId }
        if (!refresh && cached != null && cache.isSongsFresh(cached.updatedAt, chart?.updateInfo) &&
            cached.songs.all { it.musicInfoJson.contains("\"catalogQuality\"") }
        ) {
            return results.publish(cached.songs)
        }
        return try {
            val songs = service.allChartSongs(PLATFORM, chartId)
            check(songs.isNotEmpty() || cached?.songs.isNullOrEmpty()) { "榜单歌曲暂时不可用" }
            cache.saveSongs(PLATFORM, chartId, CachedChartSongs(songs, 1, false, Clock.System.now().toEpochMilliseconds()))
            results.publish(songs)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (cached == null) throw e
            results.publish(cached.songs, messages = listOf("榜单歌曲更新失败，正在显示缓存"))
        }
    }

    fun artwork(id: String): String? =
        if (id.startsWith("chart:")) visibleCharts.value.firstOrNull { coverId(it.chartId) == id }?.coverUrl else null

    private fun coverId(id: String) = "chart:$PLATFORM:$id"

    private companion object {
        const val PLATFORM = "wy"
    }
}
