package com.muses.player.core.model.scrape

/**
 * 刮削引擎领域模型（任务 08-25-native-m3-scrape-engine / S0）。
 *
 * 规格书 = Web 层源码，逐字段翻译：
 * - src/features/metadata/types.ts（OnlineTextQuery / TextMetaHit / OnlineTextMatchResult）
 * - src/features/scrape/writeback.ts（RollbackEntry / RollbackJournal / WritebackStatus / WritebackResult / ScrapeChanges）
 * - src/features/scrape/queue.ts（ScrapeQueueItem / ScrapeQueueSnapshot）
 * - src/features/scrape/history.ts（ScrapeHistoryEntry / ScrapeHistorySnapshot）
 * - src/features/lyrics/score.ts（MatchConfidence）
 */

/** 五源链匹配结果（OnlineTextMatchOk | OnlineTextMatchFail 的密封建模） */
sealed interface OnlineTextMatchResult {
    /**
     * @param confidence 命中置信度（child4 R4-2）：自动写库路径应校验为 HIGH，
     *   低置信进候选供刮削页人工选择。可空以向后兼容旧调用方（缺省视为 HIGH）。
     */
    data class Ok(
        val hit: TextMetaHit,
        val confidence: MatchConfidence? = null,
    ) : OnlineTextMatchResult

    data class Fail(val reason: OnlineTextMatchFailReason) : OnlineTextMatchResult
}

/** 历史条目状态复用写回状态三值（Web 中两个 union 字面量一致） */
typealias ScrapeHistoryStatus = WritebackStatus
