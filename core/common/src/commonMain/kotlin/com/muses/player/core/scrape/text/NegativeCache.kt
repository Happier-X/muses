package com.muses.player.core.scrape.text

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.scrape.OnlineTextQuery

/**
 * 歌曲级负缓存（规格书 = src/features/metadata/match.ts）：
 * - TTL 45 分钟、容量上限 256，超限淘汰最旧条目；
 * - key = songId；value 含 queryKey（title/artist/album JSON 数组）+ 过期时间。
 *
 * 有界 Map 采用插入序 LRU（对齐 src/features/runtime/boundedCache.ts 的
 * getBoundedCache / setBoundedCache：命中/覆写时移到末尾）。
 */
class NegativeCache {

    @kotlinx.serialization.Serializable
    data class NegativeEntry(
        val queryKey: String,
        val expiresAt: Long,
    )

    private val scope = java.util.UUID.randomUUID().toString()
    private inline fun <reified T> request(cmd: String, id: String = "", crossinline args: JsonObjectBuilder.() -> Unit = {}): T =
        workflow("memo") {
            put("scope", scope)
            put("capacity", MAX_SIZE)
            put("cmd", cmd)
            put("id", id)
            args()
        }

    fun ttlMs() = NEGATIVE_CACHE_TTL_MS
    fun get(songId: String): NegativeEntry? = request("get", songId)
    fun put(songId: String, entry: NegativeEntry) {
        request<Boolean>("put", songId) { put("value", payload(entry)) }
    }
    fun size(): Int = request("size")
    fun remove(songId: String): NegativeEntry? = request("remove", songId)
    fun clear() { request<Boolean>("clear") }

    companion object {
        const val NEGATIVE_CACHE_TTL_MS: Long = 45 * 60 * 1000L
        const val MAX_SIZE: Int = 256

        fun buildQueryKey(query: OnlineTextQuery) = key(query.title, query.artist, query.album)

        internal fun key(title: String, artist: String?, album: String?): String =
            match("cacheKey", OnlineTextNeedQuery(title, artist, album))
    }

    internal suspend fun <P, T> search(
        songId: String, query: String, providers: List<P>,
        failed: (Boolean) -> T, lookup: suspend (P) -> T?,
    ): T {
        fun lookupCache(cmd: String) = request<Boolean>(cmd, songId) {
            put("query", query)
            put("now", com.muses.player.core.data.store.platformNowMs())
        }
        if (lookupCache("blocked")) return failed(false)
        var network = false
        for (provider in providers) {
            try { lookup(provider)?.let { return it } }
            catch (e: kotlinx.coroutines.CancellationException) { throw e }
            catch (_: Exception) { network = true }
        }
        if (!network) lookupCache("miss")
        return failed(network)
    }
}
