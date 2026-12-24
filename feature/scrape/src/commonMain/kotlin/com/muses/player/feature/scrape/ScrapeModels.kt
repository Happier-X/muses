package com.muses.player.feature.scrape

import com.muses.player.core.model.scrape.WritebackResult
import com.muses.player.core.scrape.*

/** 页面四态（对照 ScrapePage.vue pageState: queue/matching/preview/result） */

/** 队列页的写回恢复入口信息（撤销记录已持久化，重启后仍可恢复）。 */

sealed interface ScrapePageState {
    /** 待刮削队列 */
    data object Queue : ScrapePageState

    /** 匹配中：currentItem 为正在匹配的歌名 */
    @kotlinx.serialization.Serializable
    data class Matching(val current: Int, val total: Int, val currentItem: String) : ScrapePageState

    /** 候选预览确认；默认不选择字段，用户核对后再应用。 */
    data class Preview(
        val items: List<PreviewCandidate>,
        /**
         * 未命中分组（S2）：双链均为 NO_MATCH 的 songId（非限流）。
         * 与 [_throttledIds]（NETWORK/限流）分开，预览页分组列出、可单独重试或去审核改词重搜。
         */
        val noMatchIds: List<String> = emptyList(),
    ) : ScrapePageState

    /** 写回中：点“写回选中”后、文件/DB 落盘期间的过渡态，避免无反馈 */
    @kotlinx.serialization.Serializable
    data class Writing(val count: Int) : ScrapePageState

    /** 写回结果 + 可撤销 journalId */
    @kotlinx.serialization.Serializable
    data class Result(
        val results: List<WritebackResult>,
        val journalId: String,
        val titles: Map<String, String> = emptyMap(),
    ) : ScrapePageState
}

/** 预览行：歌曲 + 匹配到的变更 + 封面候选 + 勾选态（09-03 可编辑：保留原值供对比，edit* 为用户覆写副本） */
fun PreviewCandidate.resolvedTitle(): String? = editTitle ?: matchedTitle
fun PreviewCandidate.resolvedArtist(): String? = editArtist ?: matchedArtist
fun PreviewCandidate.resolvedAlbum(): String? = editAlbum ?: matchedAlbum
fun PreviewCandidate.resolvedLyrics(): String? = editLyrics ?: matchedLyrics
fun PreviewCandidate.hasLyricsChange(): Boolean = !resolvedLyrics().isNullOrBlank()

/** 只允许选择确实存在的新值，空候选不能产生无效写回。 */
fun PreviewCandidate.availableFields(): Set<String> = hostResult(HostApi.reviewAvailable(payload(this)))
