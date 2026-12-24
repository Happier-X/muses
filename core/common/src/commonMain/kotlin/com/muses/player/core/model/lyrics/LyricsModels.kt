package com.muses.player.core.model.lyrics

/**
 * 歌词在线搜索领域模型（任务 08-25-native-lyrics-online / L0）。
 *
 * 规格书逐字段翻译：
 * - src/features/lyrics/types.ts（AmllIndexEntry / AmllMatchQuery / AmllMatchResult / AmllRawIndexLine）
 * - src/features/lyrics/providers/types.ts（OnlineLyricsQuery / OnlineLyricsFormat /
 *   OnlineLyricsSource / LyricsProvider 命中与编排结果）
 */

/**
 * 可插拔回退源（平台 / LRCLIB）；amll 在编排层单独调用（providers/types.ts LyricsProvider）。
 * id 不应为 AMLL（Web 类型层面排除，此处运行时约束）。
 */
interface LyricsProvider {
    val id: OnlineLyricsSource

    suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit?
}
