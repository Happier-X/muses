package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.model.Song
import kotlinx.serialization.json.*

/** 请求元数据随媒体会话传递，且不会被通知歌词的展示元数据替换清掉。 */
internal fun queueStart(songs: List<Song>, id: String?, position: Long? = null): Pair<Int, Long> {
    val result = HostApi.Library.startQueue(items = songs.map { it.id }, id = id, restore = position != null, position = position)
    return result.index to result.position
}

internal fun queueChanges(cmd: String, items: List<String>, known: Collection<String>): List<Int> =
    HostApi.Library.queueChanges(cmd = cmd, items = items, known = known.toList())
