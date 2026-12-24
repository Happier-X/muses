package com.muses.player.feature.scrape

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
import com.muses.player.core.lyrics.parser.GoLyrics

val LyricsCandidatePreview.snippet: String get() = text?.lineSequence()?.filter(String::isNotBlank)?.take(3)
    ?.joinToString("\n") { if (it.length > 100) it.take(100) + "…" else it }
    ?: "暂无法生成歌词预览"

/** 仅生成展示文本，不修改候选及其译文；由界面在后台调用。 */
internal fun lyricsCandidatePreview(candidate: EditLyricsCandidate): LyricsCandidatePreview {
    if (candidate.text.length > 256 * 1024) return LyricsCandidatePreview("歌词较长")
    return runCatching {
        NativeApi.parsePreview(GoLyrics.request, candidate.format.lowercase(), candidate.text, true)
    }.getOrElse { LyricsCandidatePreview("格式待核对") }
}
