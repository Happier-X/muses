package com.muses.player.core.lyrics.parser

import com.muses.player.core.lyrics.model.LyricsDocument
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

object GoLyrics {
    lateinit var request: (ByteArray) -> ByteArray
    private val json = Json { ignoreUnknownKeys = true }

    fun parse(format: String, raw: String, translation: String? = null, romanization: String? = null, words: String? = null): LyricsDocument {
        if (raw.isBlank() && words.isNullOrBlank()) return LyricsDocument(emptyList())
        val input = buildJsonObject {
            put("op", "parseLyrics")
            put("format", format)
            put("raw", raw)
            translation?.let { put("translation", it) }
            romanization?.let { put("romanization", it) }
            words?.let { put("words", it) }
        }.toString().encodeToByteArray()
        return json.decodeFromString<LyricsDocument>(request(input).decodeToString())
    }
}

object LxLyricParser {
    fun parse(lyric: String? = null, tlyric: String? = null, rlyric: String? = null, lxlyric: String? = null) =
        GoLyrics.parse("lx", lyric.orEmpty(), tlyric, rlyric, lxlyric).takeIf { it.lines.isNotEmpty() }
}
