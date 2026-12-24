package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.model.Song

internal fun Song.reviewDurationSec(): Double? =
    durationMs.takeIf { it > 0 }?.div(1000.0) ?: durationSec.takeIf { it > 0 }?.toDouble()

/** 全选与单项勾选共用：空白候选不可用，不能通过全选清空已有信息。 */
internal fun selectableFields(state: ScrapeReviewState.Review): List<String> =
    HostApi.Review.available(state = payload(state))

internal fun ScrapeReviewState.Review.fieldHit(field: ReviewTextField) =
    HostApi.Review.reviewHit(state = this, field = field.wire)

internal fun ScrapeReviewState.Review.resolvedTitle() = HostApi.Review.reviewValue(state = this, field = "title")
internal fun ScrapeReviewState.Review.resolvedArtist() = HostApi.Review.reviewValue(state = this, field = "artist")
internal fun ScrapeReviewState.Review.resolvedAlbum() = HostApi.Review.reviewValue(state = this, field = "album")
internal val ScrapeReviewState.Review.selectedLyrics get() = HostApi.Review.reviewLyric(this)
internal val ScrapeReviewState.Review.selectedCover get() = HostApi.Review.reviewCover(this)

/** 只替换指定字段的候选与勾选状态，其他字段、手改内容、歌词和封面保持原样。 */
internal fun ScrapeReviewState.Review.select(
    command: String, index: Int = -1, field: String = "", input: String = "", decision: AiScrapeDecision? = null,
): ScrapeReviewState.Review = HostApi.Review.review(
    state = this@select,
    cmd = command,
    index = index,
    field = field,
    input = input,
    decision = decision,
) ?: this

internal fun ScrapeReviewState.Review.withTextFieldCandidate(field: ReviewTextField, index: Int) =
    select("field", index, field.wire)
