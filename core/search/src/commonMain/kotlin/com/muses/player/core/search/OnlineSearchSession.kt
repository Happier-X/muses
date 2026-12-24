package com.muses.player.core.search

import kotlinx.coroutines.flow.Flow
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
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 保留近期搜索和榜单结果，按用户看到的顺序建立队列。 */
class OnlineSearchSession(
    private val service: OnlineSearchService,
    private val preferredQuality: Flow<String>,
) {
    private data class Page(val platform: String?, val songs: List<Song>)
    private val mutex = Mutex()
    private val pages = linkedMapOf<String, Page>()
    private val sessionId = kotlin.random.Random.nextLong()
    private var nextPageId = 0L

    fun platforms(): JsonObject = buildJsonObject {
        putJsonArray("platforms") {
            for (platform in service.platforms) add(buildJsonObject {
                put("id", platform)
                put("name", service.platformNames.getValue(platform))
            })
        }
    }

    /** 单平台适配器只返回本次新增的目录条目。翻页时旧队列仍可使用。 */
    suspend fun providerPage(body: JsonObject): JsonObject {
        fun text(key: String) = body[key]?.jsonPrimitive?.content.orEmpty()
        val platform = text("platform")
        val page = text("page").toInt()
        val size = text("pageSize").toInt()
        require(page > 0 && size in 1..100)
        val parent = text("appendTo")
        require((page == 1) == parent.isEmpty()) { "搜索结果已失效，请重新搜索" }
        val previous = if (page == 1) emptyList() else mutex.withLock {
            requireNotNull(pages[parent]?.takeIf { it.platform == platform }) { "搜索结果已失效，请重新搜索" }.songs
        }
        val result = service.search(platform, text("keyword"), page, size)
        if (text("candidatesOnly") == "true") return buildJsonObject {
            put("songs", Json.encodeToJsonElement(result.results))
        }
        return publish(result.results, platform, previous, result.hasMore)
    }

    suspend fun publishCollection(body: JsonObject): JsonObject =
        publish(Json.decodeFromJsonElement<List<OnlineSearchResult>>(body.getValue("songs")),
            platform = if (body["preview"]?.jsonPrimitive?.content == "true") "preview" else null, echo = false)

    private suspend fun publish(
        results: List<OnlineSearchResult>, platform: String? = null,
        previous: List<Song> = emptyList(), hasMore: Boolean? = null, echo: Boolean = true,
    ): JsonObject {
        val quality = preferredQuality.first().takeIf { it.isNotBlank() }
        val songs = (previous + results.map { it.toSong("online", quality) }).distinctBy { it.id }
        val pageId = mutex.withLock {
            val id = "$sessionId-${++nextPageId}"
            pages[id] = Page(platform, songs)
            val related = pages.filterValues { it.platform == platform }
            if (related.size > 12) pages.remove(related.keys.first())
            id
        }
        return buildJsonObject {
            put("pageId", pageId)
            if (hasMore != null) put("hasMore", hasMore)
            if (echo) put("songs", Json.encodeToJsonElement(results))
        }
    }

    suspend fun queue(pageId: String, songId: String): List<Song> = mutex.withLock {
        val songs = requireNotNull(pages[pageId]) { "曲目列表已失效，请刷新页面" }.songs
        require(songs.any { it.id == songId }) { "曲目已不在当前列表中" }
        songs
    }

    suspend fun find(songId: String): Song? = mutex.withLock {
        pages.values.toList().asReversed().firstNotNullOfOrNull { page ->
            page.songs.firstOrNull { it.id == songId }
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
                pageIds.distinct().flatMap { id -> pages[id]?.songs.orEmpty() }.distinctBy { it.id }
            }
            favorites.selectionData(songs)
        }
}
