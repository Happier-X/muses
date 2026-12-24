package com.muses.player.feature.scrape

import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
import com.muses.player.core.lyrics.parser.GoLyrics
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@kotlinx.serialization.Serializable
internal data class LyricsCandidatePreview(val kind: String, val text: String? = null) {
    val snippet: String get() = text?.lineSequence()?.filter(String::isNotBlank)?.take(3)
        ?.joinToString("\n") { if (it.length > 100) it.take(100) + "…" else it }
        ?: "暂无法生成歌词预览"
}

/** 仅生成展示文本，不修改候选及其译文；由界面在后台调用。 */
internal fun lyricsCandidatePreview(candidate: EditLyricsCandidate): LyricsCandidatePreview {
    if (candidate.text.length > 256 * 1024) return LyricsCandidatePreview("歌词较长")
    val input = buildJsonObject {
        put("op", "parseLyrics")
        put("preview", true)
        put("format", candidate.format.lowercase())
        put("raw", candidate.text)
    }.toString().encodeToByteArray()
    return runCatching {
        Json.decodeFromString<LyricsCandidatePreview>(GoLyrics.request(input).decodeToString())
    }.getOrElse { LyricsCandidatePreview("格式待核对") }
}
