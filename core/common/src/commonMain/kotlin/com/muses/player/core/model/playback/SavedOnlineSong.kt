package com.muses.player.core.model.playback

import com.muses.player.core.model.Song
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

/** 保存可重新解析的在线歌曲引用，不保存临时播放直链或歌词全文。 */
fun Song.toSavedOnlineSong(): SavedOnlineSong? = hostResult(HostApi.listeningFlowSave(song = payload(this@toSavedOnlineSong.copy(lyrics = null))))
