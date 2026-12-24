package com.muses.player.core.model.playback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

/**
 * 播放持久化领域模型（任务 08-25-native-playback-persistence / P0）。
 *
 * 规格书 = Web 层 src/features/player/{queue,session,recent}.ts 的类型段，逐字段翻译。
 */

fun com.muses.player.core.model.Song.toRecentPlayEntry(playedAt: Long): RecentPlayEntry = hostResult(HostApi.listeningFlowRecent(song = payload(this@toRecentPlayEntry.copy(lyrics = null)), now = playedAt))

fun RecentPlayEntry.onlineSong(): com.muses.player.core.model.Song? = hostResult(HostApi.listeningFlowHistory(song = payload(this@onlineSong)))
