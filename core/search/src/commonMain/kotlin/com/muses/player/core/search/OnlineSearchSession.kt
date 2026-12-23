package com.muses.player.core.search

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonPrimitive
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
    private data class PublishedSong(
        val song: Song, val performance: String? = null, val quality: String?,
    )
    private data class PublishedPage(val songs: List<PublishedSong>, val search: SearchKey?, val hasMore: Boolean)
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

    suspend fun searchGroups(keyword: String): JsonObject {
        val term = keyword.trim()
        require(term.isNotEmpty()) { "请输入歌曲或歌手" }
        val outcomes = service.searchAll(term, pageSize = pageSize)
        val quality = preferredQuality()
        val groups = outcomes.map { outcome ->
            val platform = outcome.platform
            val result = (outcome as? PlatformSearchOutcome.Success)?.page
            val published = result?.let {
                publishSongs(
                    it.results.map { track -> track.toPublishedSong(quality) },
                    it.hasMore ?: (it.results.size >= pageSize),
                    messages = emptyList(),
                    search = SearchKey(term, platform, 1),
                )
            }
            buildJsonObject {
                put("id", platform)
                put("name", service.platformNames.getValue(platform))
                if (published != null) {
                    put("loadedPage", 1)
                    put("results", published)
                }
                if (outcome is PlatformSearchOutcome.Failure) put("error", outcome.message)
            }
        }
        return buildJsonObject { putJsonArray("platforms") { groups.forEach { add(it) } } }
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
        val quality = preferredQuality()
        val next = successful.flatMap { it.page.results }.map { it.toPublishedSong(quality) }
        return publishSongs(previous + next, more, messages, search)
    }

    suspend fun publishCollection(body: JsonObject): JsonObject {
        val songs = Json.decodeFromJsonElement<List<OnlineSearchResult>>(body.getValue("songs"))
        val notice = body["message"]?.jsonPrimitive?.content?.takeIf { it.isNotBlank() }
        return publish(songs, messages = listOfNotNull(notice))
    }

    suspend fun publish(
        results: List<OnlineSearchResult>,
        hasMore: Boolean = false,
        messages: List<String> = emptyList(),
    ): JsonObject {
        val quality = preferredQuality()
        return publishSongs(results.map { it.toPublishedSong(quality) }, hasMore, messages)
    }

    private fun OnlineSearchResult.toPublishedSong(quality: String?): PublishedSong =
        PublishedSong(toSong("online", quality), performanceLabel, qualityLabel)

    private suspend fun preferredQuality(): String? = settings.onlinePreferredQuality.first().takeIf { it.isNotBlank() }

    private suspend fun publishSongs(
        entries: List<PublishedSong>, hasMore: Boolean, messages: List<String>, search: SearchKey? = null,
    ): JsonObject {
        val songs = entries.distinctBy { it.song.id }
        val pageId = mutex.withLock {
            val id = (++nextPageId).toString()
            pages[id] = PublishedPage(songs, search, hasMore)
            val related = pages.filterValues { it.search?.platform == search?.platform }
            if (related.size > 12) pages.remove(related.keys.first())
            id
        }
        return buildJsonObject {
            put("pageId", pageId)
            put("hasMore", hasMore)
            putJsonArray("messages") {
                messages.forEach { add(buildJsonObject { put("text", it) }) }
            }
            putJsonArray("songs") {
                for ((song, performance, quality) in songs) add(buildJsonObject {
                    put("id", song.id)
                    put("title", song.title)
                    put("artist", song.artist)
                    put("album", song.album)
                    put("durationMs", song.durationMs)
                    put("hasCover", !song.coverUri.isNullOrBlank())
                    if (performance != null) put("performanceLabel", performance)
                    if (quality != null) put("qualityLabel", quality)
                })
            }
        }
    }

    suspend fun queue(pageId: String, songId: String): List<Song> = mutex.withLock {
        val songs = requireNotNull(pages[pageId]) { "曲目列表已失效，请刷新页面" }.songs.map { it.song }
        require(songs.any { it.id == songId }) { "曲目已不在当前列表中" }
        songs
    }

    suspend fun find(songId: String): Song? = mutex.withLock {
        pages.values.toList().asReversed().firstNotNullOfOrNull { page ->
            page.songs.firstOrNull { it.song.id == songId }?.song
        }
    }

    suspend fun queueTracks(ids: List<String>): JsonObject {
        val onlineIds = ids.distinct().filter { it.startsWith("online:") }
        val active = OnlineTrackSession.findAll(onlineIds)
        val tracks = onlineIds.mapNotNull { active[it] ?: find(it) }
        return buildJsonObject {
            putJsonArray("songs") {
                for (track in tracks) add(buildJsonObject {
                    put("id", track.id)
                    put("title", track.title)
                    put("artist", track.artist)
                    put("album", track.album)
                    put("durationMs", track.durationMs)
                    put("hasCover", !track.coverUri.isNullOrBlank())
                })
            }
        }
    }

    suspend fun favoriteCandidates(pageIds: List<String>, favorites: FavoriteSongsStore): JsonObject =
        withContext(Dispatchers.Default) {
            val songs = mutex.withLock {
                pageIds.distinct().flatMap { id -> pages[id]?.songs.orEmpty() }.map { it.song }.distinctBy { it.id }
            }
            favorites.selectionData(songs)
        }
}
