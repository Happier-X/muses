package com.muses.player.core.model.lyrics

/**
 * 歌词在线搜索领域模型（任务 08-25-native-lyrics-online / L0）。
 *
 * 规格书逐字段翻译：
 * - src/features/lyrics/types.ts（AmllIndexEntry / AmllMatchQuery / AmllMatchResult / AmllRawIndexLine）
 * - src/features/lyrics/providers/types.ts（OnlineLyricsQuery / OnlineLyricsFormat /
 *   OnlineLyricsSource / LyricsProvider 命中与编排结果）
 */

/** 在线歌词查询（编排层 / 各 provider 共用） */
data class OnlineLyricsQuery(
    val songId: String,
    val title: String,
    val artist: String? = null,
    val album: String? = null,
    /** 秒；LRCLIB 等可用 */
    val durationSec: Double? = null,
    /** 正在播放的实际平台曲目；平台 ID 不得用于其他平台。 */
    val trackRef: com.muses.player.core.model.online.OnlineTrackRef? = null,
)

/**
 * 可插拔回退源（平台 / LRCLIB）；amll 在编排层单独调用（providers/types.ts LyricsProvider）。
 * id 不应为 AMLL（Web 类型层面排除，此处运行时约束）。
 */
interface LyricsProvider {
    val id: OnlineLyricsSource

    suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit?
}

/** matchOnlineLyrics 编排结果（Ok | Fail 密封建模） */
sealed interface OnlineLyricsMatchResult {
    data class Ok(
        val text: String,
        val format: OnlineLyricsFormat,
        val source: OnlineLyricsSource,
        val translationText: String? = null,
        /**
         * 命中置信度（child4 R4-3）：amll 路径由 findBestMatch 产出；平台 LRC 缺省
         * 视为 HIGH（向后兼容）。低置信命中仅供刮削页候选排序参考。
         */
        val confidence: com.muses.player.core.model.scrape.MatchConfidence? = null,
    ) : OnlineLyricsMatchResult

    data class Fail(val reason: OnlineLyricsFailReason) : OnlineLyricsMatchResult
}

/** AMLL TTML 查询结果（Ok | Fail 密封建模） */
sealed interface AmllMatchResult {
    data class Ok(
        val ttml: String,
        val rawLyricFile: String,
        val score: Int,
        /** 来自 findBestMatch；自动写库路径应校验为 HIGH */
        val confidence: com.muses.player.core.model.scrape.MatchConfidence? = null,
    ) : AmllMatchResult

    data class Fail(val reason: AmllFailReason) : AmllMatchResult
}
