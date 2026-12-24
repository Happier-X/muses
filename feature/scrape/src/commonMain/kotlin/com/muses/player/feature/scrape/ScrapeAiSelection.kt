package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

sealed interface ScrapeAiState {
    data object Idle : ScrapeAiState
    data object Matching : ScrapeAiState
    data class Ready(val decision: AiScrapeDecision) : ScrapeAiState
    data class Failed(val message: String) : ScrapeAiState
}

/** 只修改当前审核页的选择，封面与未作判断的维度保持原样。 */
internal fun ScrapeReviewState.Review.withAiSelection(decision: AiScrapeDecision) = select("ai", decision = decision)
