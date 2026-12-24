package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.*
import kotlin.test.*

class TextCandidateGroupsTest {
    init { com.muses.player.core.scrape.installMetadataTestHost() }
    private fun hit(title: String = "曲名", artist: String? = "歌手", album: String? = "专辑", duration: Double? = 180.0,
        source: OnlineTextSource = OnlineTextSource.WY, recording: String? = null, release: String? = null) =
        TextMetaHit(title, artist, album, source, duration, recording, release)

    @Test fun `无效时长不能提供身份得分`() {
        for (duration in listOf(0.0, -1.0, Double.NaN, Double.POSITIVE_INFINITY)) {
            val evidence = evaluateTextMatch(hit(duration = duration), OnlineTextQuery("曲", "曲名", artist = "歌手", durationSec = 180.0))
            assertTrue("时长接近" !in evidence.reasons)
        }
    }

    @Test fun `完整度和发行匹配不补偿身份不符`() {
        val query = OnlineTextQuery("曲", "曲名", artist = "歌手", album = "专辑", durationSec = 180.0)
        val incomplete = evaluateTextMatch(hit(album = null), query)
        val complete = evaluateTextMatch(hit(), query)
        val wrongArtist = evaluateTextMatch(hit(artist = "其他歌手"), query)
        assertEquals(incomplete.identityScore, complete.identityScore)
        assertEquals(2, incomplete.completeness)
        assertEquals(3, complete.completeness)
        assertNull(incomplete.releaseScore)
        assertEquals(100, complete.releaseScore)
        assertTrue(incomplete.identityScore > wrongArtist.identityScore)
        assertTrue(wrongArtist.requiresReview)
    }

    @Test fun `时长冲突阻止默认采纳而未知不假装匹配`() {
        val query = OnlineTextQuery("曲", "曲名", artist = "歌手", durationSec = 180.0)
        assertTrue(evaluateTextMatch(hit(duration = 210.0), query).requiresReview)
        assertFalse(evaluateTextMatch(hit(duration = null), query).requiresReview)
        assertTrue(evaluateTextMatch(hit(duration = 181.0), query).identityScore >
            evaluateTextMatch(hit(duration = null), query).identityScore)
    }

    @Test fun `重制年份或现场地点不同需人工确认且降低身份匹配分`() {
        for ((left, right) in listOf("曲名 (2020 Remaster)" to "曲名 (2024 Remaster)",
            "曲名 (Live at Wembley)" to "曲名 (Live at Tokyo)")) {
            val query = OnlineTextQuery("曲", left, artist = "歌手", durationSec = 180.0)
            val conflict = evaluateTextMatch(hit(title = right), query)
            assertTrue(conflict.requiresReview)
            assertTrue(conflict.identityScore < evaluateTextMatch(hit(title = left), query).identityScore)
        }
    }
    @Test fun `已知版本细节缺失不能声称版本完全一致`() {
        for ((specific, generic) in listOf("曲名 (2020 Remaster)" to "曲名 (Remaster)",
            "曲名 (Live at Wembley)" to "曲名 (Live)")) {
            for ((queryTitle, candidateTitle) in listOf(specific to generic, generic to specific)) {
                val query = OnlineTextQuery("曲", queryTitle, artist = "歌手")
                val evidence = evaluateTextMatch(hit(title = candidateTitle), query)
                assertTrue(evidence.requiresReview)
                assertTrue(evidence.warnings.any { "信息不完整" in it })
            }
        }
    }

    @Test fun `来源额外版本说明参与身份判断但不改写标题`() {
        val live = hit().copy(versionInfo = "live at Wembley")
        val evidence = evaluateTextMatch(live, OnlineTextQuery("曲", "曲名", artist = "歌手"))
        assertTrue(evidence.requiresReview)
        assertTrue(evidence.warnings.any { "现场" in it })
        assertEquals("曲名", live.title)
        assertTrue(evaluateTextMatch(hit().copy(versionInfo = "alternate take"),
            OnlineTextQuery("曲", "曲名", artist = "歌手")).requiresReview)
    }

    @Test fun `缺失标题与版本细节不会使身份分低于零`() {
        val evidence = evaluateTextMatch(hit().copy(title = null, artist = null, durationSec = null),
            OnlineTextQuery("曲", "曲名 (2020 Remaster)", artist = "歌手"))
        assertEquals(0, evidence.identityScore)
        assertTrue(evidence.requiresReview)
    }

}
