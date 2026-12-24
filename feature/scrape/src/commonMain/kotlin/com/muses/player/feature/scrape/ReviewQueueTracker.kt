package com.muses.player.feature.scrape

import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * 批量逐首审核的待审队列（S3，纯状态机，无 Android/IO 依赖，可纯 JVM 单测）。
 *
 * 语义（design §3.2）：
 * - 仅在「应用并下一首」路径推进（[advance]）；用户手动返回由宿主调 [cancel]，不强推下一首。
 * - 外部写回（审核页自己的单曲 applyScrapeChanges）由宿主调 [remove] 同步，避免预览残留已处理歌曲。
 */
class ReviewQueueTracker {

    private val _queue = MutableStateFlow<List<String>>(emptyList())

    /** 待审队列（当前剩余） */
    val queue: StateFlow<List<String>> = _queue.asStateFlow()

    @kotlinx.serialization.Serializable
    private data class Step(val items: List<String>, val next: String? = null)

    private fun change(action: String, items: List<String> = _queue.value, id: String? = null): String? {
        val step = hostResult<Step>(HostApi.reviewQueue(action, payload(items), id))
        _queue.value = step.items
        return step.next
    }

    fun start(items: List<String>) = change("start", items)
    fun advance(writtenSongId: String) = change("advance", id = writtenSongId)
    fun cancel() { change("cancel", emptyList()) }
    fun remove(songId: String) { change("remove", id = songId) }
}
