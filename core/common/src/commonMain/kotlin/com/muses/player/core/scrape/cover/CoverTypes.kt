package com.muses.player.core.scrape.cover

// 规格书 = src/features/cover/types.ts（逐类型翻译）

/** 单源封面 provider：返回远程封面 URL，无结果返回 null；网络/解析错误抛出由 matcher 归类 */
interface CoverProvider {
    val id: OnlineCoverSource

    suspend fun searchCoverUrl(query: OnlineCoverQuery): String?
}
