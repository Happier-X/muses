package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

/** 只修改当前审核页的选择，封面与未作判断的维度保持原样。 */
internal fun ScrapeReviewState.Review.withAiSelection(decision: AiScrapeDecision) = select("ai", decision = decision)
