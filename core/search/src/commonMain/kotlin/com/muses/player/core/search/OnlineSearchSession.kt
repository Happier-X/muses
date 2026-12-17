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
    private data class SearchKey(val term: String, val platform: String, val page: Int)
    private data class PublishedPage(val songs: List<Song>, val search: SearchKey?, val hasMore: Boolean)
    private val mutex = Mutex()
    private val pages = linkedMapOf<String, PublishedPage>()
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

    suspend fun search(keyword: String, platform: String, page: Int, appendTo: String? = null): JsonObject {
        val term = keyword.trim()
        require(term.isNotEmpty()) { "请输入歌曲或歌手" }
        require(platform.isEmpty() || platform in service.platforms) { "不支持的搜索平台" }
        require(page > 0) { "无效的搜索页码" }
        val search = SearchKey(term, platform, page)
        val previous = if (appendTo == null) emptyList() else mutex.withLock {
            val published = pages[appendTo]
            require(published != null && published.hasMore && published.search == search.copy(page = page - 1)) {
                "搜索结果已失效，请重新搜索"
            }
            published.songs
        }
        val platforms = if (platform.isEmpty()) emptyList() else listOf(platform)
        val outcomes = service.searchAll(term, platforms, page, pageSize)
        val successful = outcomes.filterIsInstance<PlatformSearchOutcome.Success>()
        val failures = outcomes.filterIsInstance<PlatformSearchOutcome.Failure>()
        check(successful.isNotEmpty()) {
            failures.joinToString("；") { "${it.displayName}：${it.message}" }.ifEmpty { "搜索失败，请重试" }
        }
        val more = successful.any { it.page.hasMore ?: (it.page.results.size >= pageSize) }
        val messages = failures.map { "${it.displayName}：${it.message}" }
        return publishSongs(previous + toSongs(successful.flatMap { it.page.results }), more, messages, search)
    }

    suspend fun publish(
        results: List<OnlineSearchResult>,
        hasMore: Boolean = false,
        messages: List<String> = emptyList(),
    ): JsonObject = publishSongs(toSongs(results), hasMore, messages)

    private suspend fun toSongs(results: List<OnlineSearchResult>): List<Song> {
        val quality = settings.onlinePreferredQuality.first().takeIf { it.isNotBlank() }
        return results.map { it.toSong("online", quality) }
    }

    private suspend fun publishSongs(
        entries: List<Song>, hasMore: Boolean, messages: List<String>, search: SearchKey? = null,
    ): JsonObject {
        val songs = entries.distinctBy { it.id }
        val pageId = mutex.withLock {
            val id = (++nextPageId).toString()
            pages[id] = PublishedPage(songs, search, hasMore)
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
        val songs = requireNotNull(pages[pageId]) { "曲目列表已失效，请刷新页面" }.songs
        require(songs.any { it.id == songId }) { "曲目已不在当前列表中" }
        songs
    }

    suspend fun find(songId: String): Song? = mutex.withLock {
        pages.values.toList().asReversed().firstNotNullOfOrNull { page -> page.songs.firstOrNull { it.id == songId } }
    }
}
