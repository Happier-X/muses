package com.muses.player.core.lyrics.model

import com.muses.player.core.lyrics.parser.KugouKrcLyricsParser
import com.muses.player.core.lyrics.parser.LrcLyricsParser
import com.muses.player.core.lyrics.parser.QQMusicQrcLyricsParser
import com.muses.player.core.lyrics.parser.TtmlLyricsParser
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

fun storedLyricLines(raw: String?, format: String?): List<LyricLine> =
    storedLyricDocument(raw, format)?.lines.orEmpty()

fun storedLyricDocument(raw: String?, format: String? = null): LyricsDocument? {
    if (raw.isNullOrBlank()) return null
    val document = when (format?.lowercase()) {
        "ttml" -> TtmlLyricsParser.parse(raw)
        "qrc" -> QQMusicQrcLyricsParser.parse(raw)
        "yrc" -> LyricsDocument(NeteaseLyricParser.parseYrc(raw), quality = LyricQuality.WordSynchronized)
        "krc" -> KugouKrcLyricsParser.parse(raw)
        "lrc" -> LrcLyricsParser.parse(raw)
        else -> null
    }
    return document?.takeIf { it.lines.isNotEmpty() } ?: detectLyricDocument(raw)
}

// YRC 和 KRC 的行头相同，先检查逐字时间，避免把 YRC 当成 KRC。
private fun detectLyricDocument(raw: String): LyricsDocument? {
    return try {
        TtmlLyricsParser.parse(raw).takeIf { it.lines.isNotEmpty() }?.let { return it }
        val words = NeteaseLyricParser.parseYrc(raw)
        if (words.isNotEmpty()) return LyricsDocument(words, quality = LyricQuality.WordSynchronized)
        KugouKrcLyricsParser.parse(raw).takeIf { it.lines.isNotEmpty() }?.let { return it }
        try {
            QQMusicQrcLyricsParser.parse(raw).takeIf { it.lines.isNotEmpty() }?.let { return it }
        } catch (_: Exception) {
            // 继续尝试普通行歌词。
        }
        LrcLyricsParser.parse(raw).takeIf { it.lines.isNotEmpty() }
    } catch (_: Exception) {
        null
    }
}

/** 原始逐字时间统一为绝对毫秒，普通 LRC 仍按行显示。 */
fun timedLyricsJson(lines: List<LyricLine>): JsonArray = buildJsonArray {
    lines.forEach { line ->
        add(buildJsonObject {
            put("timeMs", line.timeMs)
            put("ms", line.timeMs)
            line.durationMs?.let { put("durationMs", it) }
            put("text", line.text)
            put("translation", line.translation)
            put("romanization", line.romanization)
            putLyricAgent(line.agent)
            if (line.timingKind == LyricTimingKind.Precise) putTimedSyllables("syllables", line.syllables)
            putTimedSyllables("romanizationSyllables", line.romanizationSyllables)
            if (line.accompaniment.isNotEmpty()) {
                putJsonArray("accompaniment") {
                    line.accompaniment.forEach { voice ->
                        add(buildJsonObject {
                            put("timeMs", voice.timeMs)
                            voice.durationMs?.let { put("durationMs", it) }
                            put("text", voice.text)
                            put("translation", voice.translation)
                            put("romanization", voice.romanization)
                            putLyricAgent(voice.agent)
                            if (voice.timingKind == LyricTimingKind.Precise) putTimedSyllables("syllables", voice.syllables)
                        })
                    }
                }
            }
        })
    }
}

private fun JsonObjectBuilder.putLyricAgent(agent: LyricAgent?) {
    if (agent == null) return
    put("agentId", agent.id)
    put("flipped", agent.alignment == LyricAgentAlignment.Flipped)
}

private fun JsonObjectBuilder.putTimedSyllables(key: String, syllables: List<LyricSyllable>) {
    if (syllables.isEmpty()) return
    putJsonArray(key) {
        syllables.forEach { word ->
            add(buildJsonObject {
                put("text", word.text)
                put("startTimeMs", word.startTimeMs)
                put("endTimeMs", word.endTimeMs)
                putTimedSyllables("ruby", word.ruby)
            })
        }
    }
}

fun timedLyricsJsonText(lines: List<LyricLine>): String = timedLyricsJson(lines).toString()
