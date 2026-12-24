package com.muses.player.core.scrape.cover

// 规格书 = src/features/cover/types.ts（逐类型翻译）

/** 六源链封面匹配结果（OnlineCoverMatchOk | OnlineCoverMatchFail 的密封建模） */
sealed interface OnlineCoverMatchResult {
    /** 命中：返回远程封面 URL（不落盘）与来源 */
    data class Ok(
        val remoteUrl: String,
        val source: OnlineCoverSource,
    ) : OnlineCoverMatchResult

    data class Fail(val reason: OnlineCoverMatchFailReason) : OnlineCoverMatchResult
}

/** 单源封面 provider：返回远程封面 URL，无结果返回 null；网络/解析错误抛出由 matcher 归类 */
interface CoverProvider {
    val id: OnlineCoverSource

    suspend fun searchCoverUrl(query: OnlineCoverQuery): String?
}
