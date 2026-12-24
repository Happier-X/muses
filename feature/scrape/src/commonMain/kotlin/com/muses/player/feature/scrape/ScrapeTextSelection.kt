package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.model.Song

internal fun Song.reviewDurationSec(): Double? =
    durationMs.takeIf { it > 0 }?.div(1000.0) ?: durationSec.takeIf { it > 0 }?.toDouble()

/** 全选与单项勾选共用：空白候选不可用，不能通过全选清空已有信息。 */
internal fun selectableFields(state: ScrapeReviewState.Review): List<String> =
    workflow("available") { put("state", payload(state)) }

internal fun defaultTextCheckedFields(song: Song, hit: TextMetaHit?, keyword: ReviewKeyword): Set<String> =
    workflow("default") {
        put("state", buildJsonObject { put("song", payload(song)); put("keyword", payload(keyword)) })
        put("hit", payload(hit))
    }

enum class ReviewTextField(val key: String, val label: String) {
    TITLE("title", "标题"), ARTIST("artist", "歌手"), ALBUM("album", "专辑");

    fun value(hit: TextMetaHit): String? = when (this) {
        TITLE -> hit.title
        ARTIST -> hit.artist
        ALBUM -> hit.album
    }
}

/** 只替换指定字段的候选与勾选状态，其他字段、手改内容、歌词和封面保持原样。 */
internal fun ScrapeReviewState.Review.select(
    command: String, index: Int = -1, field: String = "", input: String = "", decision: AiScrapeDecision? = null,
): ScrapeReviewState.Review = workflow<ScrapeReviewState.Review?>("review") {
    put("state", payload(this@select))
    put("cmd", command)
    put("index", index)
    put("field", field)
    put("input", input)
    put("decision", payload(decision))
} ?: this

internal fun ScrapeReviewState.Review.withTextFieldCandidate(field: ReviewTextField, index: Int) =
    select("field", index, field.key)
