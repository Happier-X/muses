package com.muses.player.core.model.online

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*


/**
 * [OnlineTrackMetadataResolver] 的进程内缓存装饰器。
 *
 * ## 为什么需要
 * 播放页（`PlayerViewModel`）与迷你条（`MainViewModel`）各自订阅「当前曲」，
 * 会为同一首在线曲目各拉一次脚本歌词/封面。脚本调用虽轻，但一次是 QuickJS 调用 +
 * 脚本内部 HTTP 往返，且迷你条歌词开关打开时触发更频繁。
 * 装饰一层缓存后，两个 VM 共享同一份结果（Koin 单例）。
 *
 * ## 缓存口径
 * - key = `platform + musicInfoJson`（同一首在线曲目的稳定标识，与 [OnlineTrackRef] 同源）；
 * - **只缓存成功结果**（含内容的歌词 / 非空封面 URL）：失败不缓存，
 *   避免脚本更新或网络恢复后仍被判空；
 * - 有界 LRU（[maxEntries]）：在线曲目不入库，缓存只服务当前会话的少量曲目；
 * - 纯内存态、**不落盘**（与「在线曲目不入库」的整体设计一致，退出即失效）。
 *
 * 线程安全：经 [Mutex] 串行化（commonMain 无 synchronized），对外仍保持 suspend 契约。
 */
class CachedOnlineTrackMetadataResolver(
    private val delegate: OnlineTrackMetadataResolver,
    private val maxEntries: Int = DEFAULT_MAX_ENTRIES,
) : OnlineTrackMetadataResolver {

    private val scope = java.util.UUID.randomUUID().toString()

    private suspend inline fun <reified T> resolve(
        ref: OnlineTrackRef, kind: String, fetch: suspend (OnlineTrackRef) -> T?,
    ): T? {
        val actual = OnlineTrackSession.resolvedReference(ref)
        workflow<T?>("memo") {
            put("scope", scope + kind)
            put("cmd", "get")
            put("ref", payload(actual))
        }?.let { return it }
        val value = fetch(actual) ?: return null
        workflow<Boolean>("memo") {
            put("scope", scope + kind)
            put("cmd", "put")
            put("capacity", maxEntries)
            put("ref", payload(actual))
            put("value", payload(value))
        }
        return value
    }

    override suspend fun resolveCover(ref: OnlineTrackRef): String? =
        resolve(ref, "cover") { delegate.resolveCover(it)?.takeIf(String::isNotBlank) }

    override suspend fun resolveLyrics(ref: OnlineTrackRef): OnlineTrackLyrics? =
        resolve(ref, "lyrics") { actual -> delegate.resolveLyrics(actual)?.takeIf { !it.isEmpty } }

    suspend fun clear() {
        for (kind in listOf("cover", "lyrics")) workflow<Boolean>("memo") {
            put("scope", scope + kind)
            put("cmd", "clear")
        }
    }

    companion object {
        const val DEFAULT_MAX_ENTRIES: Int = 16
    }
}
