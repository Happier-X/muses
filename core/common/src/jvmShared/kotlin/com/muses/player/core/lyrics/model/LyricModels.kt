package com.muses.player.core.lyrics.model

@kotlinx.serialization.Serializable
data class LyricSyllable(
    val text: String,
    val startTimeMs: Long,
    val endTimeMs: Long,
    /** TTML 词上方注音及其独立时间，不与行级罗马音混用。 */
    val ruby: List<LyricSyllable> = emptyList(),
)

/** Authored word timing and LRC-inferred display durations must not be conflated. */
@kotlinx.serialization.Serializable
enum class LyricTimingKind { Precise, LineSynchronized }

@kotlinx.serialization.Serializable
data class LyricAgent(
    val id: String,
    val name: String,
    val alignment: LyricAgentAlignment = LyricAgentAlignment.Normal,
)

@kotlinx.serialization.Serializable
enum class LyricAgentAlignment { Normal, Flipped }

@kotlinx.serialization.Serializable
data class LyricAccompaniment(
    val timeMs: Long,
    val durationMs: Long? = null,
    val text: String,
    val syllables: List<LyricSyllable> = emptyList(),
    val translation: String? = null,
    val romanization: String? = null,
    val agent: LyricAgent? = null,
    val timingKind: LyricTimingKind = LyricTimingKind.Precise,
)

@kotlinx.serialization.Serializable
enum class LyricSource {
    Netease,
    QQMusic,
    Kugou,
    AppleMusic,
    AmlL,
    Local,

    /** 洛雪自定义音源脚本的 `lyric` 动作（在线音源曲目） */
    LxMusic,
}

@kotlinx.serialization.Serializable
enum class LyricQuality { Fallback, LineSynchronized, WordSynchronized, Authored }

@kotlinx.serialization.Serializable
data class LyricLine(
    val timeMs: Long,
    val durationMs: Long? = null,
    val text: String,
    val syllables: List<LyricSyllable> = emptyList(),
    val translation: String? = null,
    val romanization: String? = null,
    val romanizationSyllables: List<LyricSyllable> = emptyList(),
    val agent: LyricAgent? = null,
    val timingKind: LyricTimingKind = LyricTimingKind.Precise,
    val accompaniment: List<LyricAccompaniment> = emptyList(),
)

@kotlinx.serialization.Serializable
data class LyricsDocument(
    val lines: List<LyricLine>,
    val source: LyricSource = LyricSource.Local,
    val quality: LyricQuality = LyricQuality.Fallback,
    /** Whether line-timed lyrics may be expanded into synthetic per-grapheme timing. */
    val pseudoTimingAllowed: Boolean = true,
)
