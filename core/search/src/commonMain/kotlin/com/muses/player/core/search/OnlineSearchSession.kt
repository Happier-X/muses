package com.muses.player.core.search

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 保留近期搜索和榜单结果，按用户看到的顺序建立队列。 */
class OnlineSearchSession(
    private val service: OnlineSearchService,
    private val settings: SettingsRepository,
) {
    private val mutex = Mutex()
    private val pages = linkedMapOf<String, List<Song>>()
    private val pageSize = 30
    private var nextPageId = 0L

    fun platforms(): JsonObject = buildJsonObject {
        putJsonArray("platforms") {
            for (platform in service.platforms) add(buildJsonObject {
                put("id", platform)
                put("name", service.platformNames.getValue(platform))
            })
        }
    }

    suspend fun search(keyword: String, platform: String, page: Int): JsonObject {
        val term = keyword.trim()
        require(term.isNotEmpty()) { "请输入歌曲或歌手" }
        require(platform.isEmpty() || platform in service.platforms) { "不支持的搜索平台" }
        require(page > 0) { "无效的搜索页码" }
        val platforms = if (platform.isEmpty()) emptyList() else listOf(platform)
        val outcomes = service.searchAll(term, platforms, page, pageSize)
        val successful = outcomes.filterIsInstance<PlatformSearchOutcome.Success>()
        val failures = outcomes.filterIsInstance<PlatformSearchOutcome.Failure>()
        check(successful.isNotEmpty()) {
            failures.joinToString("；") { "${it.displayName}：${it.message}" }.ifEmpty { "搜索失败，请重试" }
        }
        return publish(
            successful.flatMap { it.page.results },
            successful.any { it.page.hasMore ?: (it.page.results.size >= pageSize) },
            failures.map { "${it.displayName}：${it.message}" },
        )
    }

    internal suspend fun publish(
        results: List<OnlineSearchResult>,
        hasMore: Boolean = false,
        messages: List<String> = emptyList(),
    ): JsonObject {
        val quality = settings.onlinePreferredQuality.first().takeIf { it.isNotBlank() }
        val songs = results.map { it.toSong("online", quality) }.distinctBy { it.id }
        val pageId = mutex.withLock {
            val id = (++nextPageId).toString()
            pages[id] = songs
            if (pages.size > 12) pages.remove(pages.keys.first())
            id
        }
        return buildJsonObject {
            put("pageId", pageId)
            put("hasMore", hasMore)
            putJsonArray("messages") {
                messages.forEach { add(buildJsonObject { put("text", it) }) }
            }
            putJsonArray("songs") {
                for (song in songs) add(buildJsonObject {
                    put("id", song.id)
                    put("title", song.title)
                    put("artist", song.artist)
                    put("album", song.album)
                    put("durationMs", song.durationMs)
                    put("hasCover", !song.coverUri.isNullOrBlank())
                })
            }
        }
    }

    suspend fun queue(pageId: String, songId: String): List<Song> = mutex.withLock {
        val songs = requireNotNull(pages[pageId]) { "曲目列表已失效，请刷新页面" }
        require(songs.any { it.id == songId }) { "曲目已不在当前列表中" }
        songs
    }

    suspend fun find(songId: String): Song? = mutex.withLock {
        pages.values.toList().asReversed().firstNotNullOfOrNull { page -> page.firstOrNull { it.id == songId } }
    }
}
