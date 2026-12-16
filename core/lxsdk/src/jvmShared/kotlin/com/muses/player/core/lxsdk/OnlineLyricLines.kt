package com.muses.player.core.lxsdk

import com.muses.player.core.lyrics.model.LyricLine
import com.muses.player.core.lyrics.parser.LxLyricParser
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.withTimeoutOrNull

suspend fun OnlineTrackMetadataResolver.lyricLines(reference: OnlineTrackRef): List<LyricLine> {
    val raw = withTimeoutOrNull(8_000) { resolveLyrics(reference) } ?: return emptyList()
    return LxLyricParser.parse(raw.lyric, raw.tlyric, raw.rlyric, raw.lxlyric)?.lines.orEmpty()
}
