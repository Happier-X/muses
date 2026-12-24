package com.muses.player.feature.scrape

import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ScrapeCandidateCopyTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private fun preview(text: String, format: String = "lrc") =
        lyricsCandidatePreview(EditLyricsCandidate(text, format, "测试来源", translationText = "另一份译文"))

    @Test fun `逐行短预览去掉时间码和文件信息且最多三行`() {
        val result = preview("[ti:歌名]\n[ar:歌手]\n[00:01]第一句\n[00:02]第二句\n[00:03]第三句\n[00:04]第四句")
        assertEquals("逐行歌词", result.kind)
        assertEquals("第一句\n第二句\n第三句", result.snippet)
        assertTrue(result.text.orEmpty().endsWith("第四句"))
        assertFalse(result.text.orEmpty().contains("另一份译文"))
    }

    @Test fun `实体声明和超长内容不进入解析`() {
        assertNull(preview("<!DOCTYPE tt [<!ENTITY x SYSTEM 'file:///不会读取'>]><tt>&x;</tt>", "ttml").text)
        assertEquals("歌词较长", preview("字".repeat(256 * 1024 + 1)).kind)
        assertTrue(preview("字".repeat(200)).snippet.length <= 101)
    }
}
