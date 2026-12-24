package com.muses.player.core.model.online

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update

/**
 * 会话级「在线曲目」登记表。
 *
 * ## 为什么需要它
 * 在线曲目**不入库**（避免污染 `songs.path`/`tagsVersion`/扫描器语义），
 * 但播放链路是「队列只存 songId → 播放时查库拿 Song」：
 * ```
 * DesktopPlayerHook.play(songs) → JvmPlayerPort.enqueue(ids) → playSongId(id) → songLookup(id) → DB
 * ```
 * 在线曲目的 songId 在库里查不到，会导致「文件不存在」。
 *
 * 本表充当**播放期的临时缓存**：入队时登记，播放时作为查库的回退，
 * 使在线曲目无需落库即可被双端播放链路正常解析。
 *
 * ## 为什么用 [StateFlow] 而不是 Mutex + Map
 * 登记发生在播放链路（`setMediaItems` 之前），读取发生在播放页（`PlayerViewModel` 观察当前曲），
 * 二者是**不同线程的异步时序**：若用普通 Map + Mutex，播放页可能在登记完成前查一次拿到 null，
 * 且此后不会再收到通知 → 在线曲目封面/歌词永久缺失（实测竞态）。
 * [StateFlow.value] 的写入是原子的（`update` CAS），登记**即时可见**，
 * [observe] 还能把「迟到登记」推给订阅方，从根上消除这类时序问题。
 *
 * ## 生命周期
 * - 登记：开始播放在线曲目时（[remember]）；
 * - 读取：播放器的 songLookup 回退链（[find]）与播放页元数据订阅（[observe]）；
 * - 清理：切换到非在线内容或退出时可 [clear]；不做自动过期（条目极小，仅元数据）。
 */
object OnlineTrackSession {

    private val songs = MutableStateFlow<Map<String, Song>>(emptyMap())
    private val resolvedReferences = MutableStateFlow<Map<String, OnlineTrackRef>>(emptyMap())

    /** 保留原队列 ID，但元数据请求必须跟随真正解析成功的平台版本。 */
    fun rememberResolution(original: OnlineTrackRef, resolved: OnlineTrackRef) {
        resolvedReferences.update { current ->
            current.mapValues { (_, value) -> if (value == original) resolved else value } +
                (original.encode() to resolved)
        }
        val path = resolved.encode()
        songs.update { current ->
            val changed = current.entries.chunked(64).flatMap { batch ->
                workflow<List<String>>("sessionPlan") {
                    put("cmd", "remap")
                    put("original", payload(original))
                    put("resolved", payload(resolved))
                    put("paths", payload(batch.associate { it.key to it.value.path }))
                }
            }.toSet()
            if (changed.isEmpty()) current else current.mapValues { (id, song) ->
                if (id in changed) song.copy(path = path, lyrics = null) else song
            }
        }
    }

    fun resolvedReference(ref: OnlineTrackRef): OnlineTrackRef = resolvedReferences.value[ref.encode()] ?: ref

    /** 全量快照流（供需要自行组合的调用方） */
    val snapshot: StateFlow<Map<String, Song>> = songs.asStateFlow()

    /**
     * 登记一批在线曲目（仅登记 [SourceType.ONLINE] 的条目，其余忽略）。
     *
     * 非 suspend：播放链路可在 `setMediaItems` **之前**同步登记，
     * 保证当前曲一被观察到就已可见（避免「先观察后登记」的漏读）。
     */
    fun remember(candidates: List<Song>) {
        val online = candidates.filter { it.sourceType == SourceType.ONLINE }
        if (online.isEmpty()) return
        // 新一轮入队不能在解析成功前沿用上次播放的跨平台引用。
        val incomingRefs = online.chunked(64).flatMap { batch ->
            workflow<List<String>>("sessionPlan") {
                put("cmd", "keys")
                put("paths", payload(batch.map { it.path }))
            }
        }.toSet()
        resolvedReferences.update { current -> current - incomingRefs }
        songs.update { current -> current + online.associateBy { it.id } }
    }

    /** 按 id 取会话内的在线曲目；未登记返回 null */
    suspend fun find(songId: String): Song? = songs.value[songId]

    /** 批量取（供批量解析场景） */
    suspend fun findAll(ids: List<String>): Map<String, Song> {
        val current = songs.value
        return ids.mapNotNull { id -> current[id]?.let { id to it } }.toMap()
    }

    /**
     * 观察某 id 的在线曲目。
     *
     * 语义：当前已登记 → 立即发值；未登记 → 发 null，登记后自动补发。
     * 播放页用它把「Room 查不到（在线曲目）」与「会话表」组合成同一份当前曲元数据。
     */
    fun observe(songId: String): Flow<Song?> =
        songs.map { it[songId] }.distinctUntilChanged()

    /** 当前登记数量（调试/测试用） */
    suspend fun size(): Int = songs.value.size

    /** 清空（切换音源/退出在线搜索时调用，避免陈旧条目长期占用） */
    suspend fun clear() {
        songs.value = emptyMap()
        resolvedReferences.value = emptyMap()
    }
}
