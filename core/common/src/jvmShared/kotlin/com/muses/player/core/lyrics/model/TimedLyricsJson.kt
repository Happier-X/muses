package com.muses.player.core.lyrics.model

fun storedLyricDocument(raw: String?, format: String? = null): LyricsDocument? {
    if (raw.isNullOrBlank()) return null
    return com.muses.player.core.lyrics.parser.GoLyrics.parse(format.orEmpty().lowercase(), raw)
        .takeIf { it.lines.isNotEmpty() }
}

/** 原始逐字时间统一为绝对毫秒，普通 LRC 仍按行显示。 */
