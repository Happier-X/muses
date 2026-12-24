package com.muses.player.core.lyrics.provider

import com.muses.player.core.lyrics.parser.GoLyrics
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import kotlinx.serialization.json.*
import com.muses.player.core.scrape.GoMetadata

private data class LrcLine(val time: Double, val text: String)

private fun parseKwLyricRows(rows: List<LrcLine>) = Json.decodeFromString<LyricStep>(GoMetadata.call("lyrics") {
    put("source", "kw")
    put("stage", "rows")
    put("raw", buildJsonObject {
        putJsonObject("data") {
            putJsonArray("lrclist") {
                rows.forEach { row -> addJsonObject { put("time", row.time); put("lineLyric", row.text) } }
            }
        }
    }.toString())
}).hit()

class KwLyricRowsTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private val rows = listOf(
        LrcLine(0.0, "示例歌曲"),
        LrcLine(46.95, "以下歌词翻译由文曲大模型提供"),
        LrcLine(46.95, "First line"), LrcLine(50.41, "第一行译文"),
        LrcLine(50.41, "Second line"), LrcLine(53.15, "第二行译文"),
        LrcLine(53.15, "Last line"), LrcLine(56.74, "末行译文"),
    )

    @Test
    fun 结束时间标记的译文配到原文起点() {
        val hit = parseKwLyricRows(rows)!!
        val document = GoLyrics.parse("lrc", hit.text, translation = hit.translationText.orEmpty())
        assertEquals(4, document.lines.size)
        assertNull(document.lines[0].translation)
        assertEquals("第一行译文", document.lines[1].translation)
        assertEquals(46950L, document.lines[1].timeMs)
        assertEquals("第二行译文", document.lines[2].translation)
        assertEquals("末行译文", document.lines[3].translation)
    }

    @Test
    fun 空白翻译声明仍按连续配对还原() {
        val changed = rows.toMutableList().apply { this[1] = this[1].copy(text = "   ") }
        val hit = parseKwLyricRows(changed)!!
        val document = GoLyrics.parse("lrc", hit.text, translation = hit.translationText.orEmpty())
        assertEquals(4, document.lines.size)
        assertEquals("第一行译文", document.lines[1].translation)
        assertEquals("末行译文", document.lines[3].translation)
    }

    @Test
    fun 非连续配对的双语歌词保持原样() {
        val changed = rows.toMutableList().apply { this[3] = this[3].copy(time = 49.0) }
        val hit = parseKwLyricRows(changed)!!
        assertNull(hit.translationText)
        assertEquals("[00:00.000]示例歌曲\n[00:46.950]以下歌词翻译由文曲大模型提供\n[00:46.950]First line\n[00:49.000]第一行译文\n[00:50.410]Second line\n[00:53.150]第二行译文\n[00:53.150]Last line\n[00:56.740]末行译文", hit.text)
    }
}
