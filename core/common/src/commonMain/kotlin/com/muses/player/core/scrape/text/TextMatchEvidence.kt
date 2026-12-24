package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.TextMetaHit
fun validTextDuration(value: Double?): Double? = value?.takeIf { it.isFinite() && it > 0 }

@kotlinx.serialization.Serializable
data class TextMatchEvidence(
    /** 仅身份匹配分，范围 0–100；不把专辑与字段齐全程度算进身份分。 */
    val score: Int,
    val reasons: List<String>,
    val warnings: List<String>,
    /** 标题主体、歌手或版本存在明确疑点时，审核页应等待人工勾选。 */
    val requiresReview: Boolean = false,
    /** 未知专辑时为 null；与查询专辑一致为 100，相近为 50，不同为 0。 */
    val releaseScore: Int? = null,
    /** 标题、歌手、专辑三项有值的数量，不代表录音匹配。 */
    val completeness: Int = 0,
) {
    val identityScore: Int get() = score
}

fun evaluateTextMatch(hit: TextMetaHit, query: OnlineTextQuery): TextMatchEvidence =
    match("evidence", query, hit)
