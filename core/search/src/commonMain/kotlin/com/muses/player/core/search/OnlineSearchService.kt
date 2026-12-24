package com.muses.player.core.search

/** 提供宿主注册的单平台接口，供客户端、推荐匹配和换源共用。 */
class OnlineSearchService(private val providers: List<OnlineSearchProvider>) {
    /** 平台 key → 展示名（供 UI 渲染筛选/标签） */
    val platformNames: Map<String, String> =
        providers.associate { it.platform to it.displayName }

    /** 全部可用平台 key（保持 provider 注册顺序） */
    val platforms: List<String> = providers.map { it.platform }

    /** 单平台搜索；平台不存在时抛 [OnlineSearchException] */
    suspend fun search(
        platform: String,
        keyword: String,
        page: Int = 1,
        pageSize: Int = 30,
    ): OnlineSearchPage {
        val provider = providers.firstOrNull { it.platform == platform }
            ?: throw OnlineSearchException(platform, "不支持的平台：$platform")
        return provider.search(keyword, page, pageSize)
    }
}
