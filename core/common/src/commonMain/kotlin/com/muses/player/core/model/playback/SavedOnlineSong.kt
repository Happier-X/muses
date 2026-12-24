package com.muses.player.core.model.playback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.Song
import kotlinx.serialization.Serializable

/** 保存可重新解析的在线歌曲引用，不保存临时播放直链或歌词全文。 */
@Serializable
data class SavedOnlineSong(
    val id: String,
    val sourceId: String,
    val path: String,
    val title: String,
    val artist: String? = null,
    val album: String? = null,
    val coverUri: String? = null,
    val durationMs: Long = 0,
) {
    fun toSong(): Song? = hostResult(HostApi.listeningFlowRead(song = payload(this@SavedOnlineSong)))
}

fun Song.toSavedOnlineSong(): SavedOnlineSong? = hostResult(HostApi.listeningFlowSave(song = payload(this@toSavedOnlineSong.copy(lyrics = null))))
