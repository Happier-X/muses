package com.muses.player.core.lyrics

import com.muses.player.core.lyrics.model.LyricLine
import com.muses.player.core.lyrics.model.LyricSyllable
import com.muses.player.core.lyrics.model.LyricTimingKind
import com.muses.player.core.lyrics.model.LyricsDocument
import org.junit.Assert.assertEquals
import org.junit.Test

class DesktopLyricsStateTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    @Test fun 只有真实逐字文档标记为精确歌词() {
        val line = LyricLine(1000, text = "你好", syllables = listOf(LyricSyllable("你好", 1000, 2000)))
        assertEquals(true, LyricsDocument(listOf(line)).hasPreciseDesktopLyrics())
        assertEquals(false, LyricsDocument(listOf(line.copy(timingKind = LyricTimingKind.LineSynchronized))).hasPreciseDesktopLyrics())
    }

    @Test fun 车机只接收行时间和文本且悬浮歌词排除其他歌曲() {
        val line = LyricLine(1250, text = "测试", syllables = listOf(LyricSyllable("测试", 1250, 2000)))
        val doc = LyricsDocument(listOf(line))
        assertEquals("""{"service":{"lines":[{"ms":1250,"text":"测试"}]}}""", notificationPayload(doc).decodeToString())
        val page = DesktopLyricsSnapshot("旧歌", document = doc)
        val service = DesktopLyricsSnapshot("新歌", document = doc)
        val payload = overlayPayload("新歌", page, service).decodeToString()
        assertEquals(false, payload.contains("旧歌"))
        assertEquals(true, payload.contains("syllables"))
        val plain = line.copy(timingKind = LyricTimingKind.LineSynchronized)
        val next = service.copy(document = LyricsDocument(listOf(plain)))
        assertEquals(false, overlayPayload("新歌", page, next).decodeToString().contains("syllables"))
    }

    @Test fun 切歌清除旧文档() {
        val previous = DesktopLyricsState.snapshot.value
        try {
            DesktopLyricsState.publish(DesktopLyricsSnapshot("旧歌", document = LyricsDocument(listOf(LyricLine(0, text = "旧歌词")))))
            DesktopLyricsState.publish(DesktopLyricsSnapshot("新歌"))
            assertEquals(null, DesktopLyricsState.snapshot.value.document)
        } finally { DesktopLyricsState.publish(previous) }
    }
}
