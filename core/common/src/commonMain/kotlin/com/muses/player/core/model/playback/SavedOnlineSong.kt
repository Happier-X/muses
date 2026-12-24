package com.muses.player.core.model.playback

import com.muses.player.core.scrape.workflow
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
    fun toSong(): Song? = workflow("listeningFlow") {
        put("cmd", "read")
        put("song", payload(this@SavedOnlineSong))
    }
}

fun Song.toSavedOnlineSong(): SavedOnlineSong? = workflow("listeningFlow") {
    put("cmd", "save")
    put("song", payload(this@toSavedOnlineSong.copy(lyrics = null)))
}
