package com.muses.player.core.search

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 加载与旧版探索页相同的推荐目录，离线时使用上次成功的结果。 */
class OnlinePlaylistSession(
    private val service: OnlinePlaylistService,
    private val cache: FeaturedPlaylistCacheStore,
) {
    private val visible = MutableStateFlow<List<OnlinePlaylist>>(emptyList())

    suspend fun recommended(refresh: Boolean): JsonObject {
        val cached = try {
            cache.load()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            null
        }
        var message: String? = null
        val playlists = if (!refresh && cached != null && cached.isFresh()) {
            cached.items
        } else {
            val fetched = try {
                service.recommended().also { check(it.isNotEmpty()) { "暂时没有可用歌单" } }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (cached?.items.isNullOrEmpty()) throw e
                message = "推荐歌单更新失败，正在显示缓存"
                null
            }
            if (fetched != null) {
                try {
                    cache.save(fetched)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    // 缓存写入失败时仍展示已经取得的目录。
                }
                fetched
            } else requireNotNull(cached).items
        }
        visible.value = playlists
        return buildJsonObject {
            put("message", message)
            putJsonArray("playlists") {
                for (playlist in playlists) add(buildJsonObject {
                    put("id", playlist.id)
                    put("title", playlist.title)
                    put("coverId", coverId(playlist))
                    put("creator", playlist.creator)
                    put("trackCount", playlist.trackCount)
                })
            }
        }
    }

    fun artwork(id: String): String? =
        if (id.startsWith("playlist:")) visible.value.firstOrNull { coverId(it) == id }?.coverUrl else null

    private fun coverId(playlist: OnlinePlaylist): String = "playlist:${playlist.platform}:${playlist.id}"
}
