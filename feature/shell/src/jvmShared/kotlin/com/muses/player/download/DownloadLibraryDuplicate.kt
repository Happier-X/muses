package com.muses.player.download

import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.matchingTracks

/** 跨来源按歌名及歌手匹配，保留现场、翻唱等版本文字，避免只凭同名误报。 */
internal fun matchingLibrarySongs(incoming: Song, library: List<Song>): List<Song> {
    return incoming.matchingTracks(library.filter { it.sourceType != SourceType.ONLINE })
}
