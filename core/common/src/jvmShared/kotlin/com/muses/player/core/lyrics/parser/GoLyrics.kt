package com.muses.player.core.lyrics.parser

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.model.LyricsDocument

object GoLyrics {
    lateinit var request: (ByteArray) -> ByteArray

    fun parse(format: String, raw: String, translation: String? = null, romanization: String? = null, words: String? = null): LyricsDocument {
        if (raw.isBlank() && words.isNullOrBlank()) return LyricsDocument(emptyList())
        return NativeApi.parseLyrics(send = request, format = format, raw = raw, translation = translation, romanization = romanization, words = words)
    }
}

object LxLyricParser {
    fun parse(lyric: String? = null, tlyric: String? = null, rlyric: String? = null, lxlyric: String? = null) =
        GoLyrics.parse("lx", lyric.orEmpty(), tlyric, rlyric, lxlyric).takeIf { it.lines.isNotEmpty() }
}
