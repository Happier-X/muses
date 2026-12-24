package com.muses.player.feature.scrape

import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId
import com.muses.player.core.scrape.editmeta.CloudPlatformId
import com.muses.player.core.scrape.editmeta.SearchOptions

/** 来源选择先作为草稿，只有重新搜索才成为当前候选的来源快照。 */
fun ScrapeSearchSources.searchOptions() = SearchOptions(platform = metadata, lyricsPlatform = lyrics)
