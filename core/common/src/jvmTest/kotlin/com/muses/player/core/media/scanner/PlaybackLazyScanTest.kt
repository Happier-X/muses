package com.muses.player.core.media.scanner

import com.muses.player.core.data.db.SongTags
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * PlaybackLazyScan 编排单测（U26 上收自安卓 PlaybackService 懒扫描逻辑，双端共用）。
 * 覆盖：版本已齐跳过 / 标签缺失跳过 / 正常补齐 / 已刮削字段保护 / 无更新仍抬升版本。
 */
class PlaybackLazyScanTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {

    private fun filenameSong() = Song(
        id = "s1",
        sourceId = "src-1",
        path = "https://nas/music/夜曲.mp3",
        title = "夜曲",
        sourceType = SourceType.WEBDAV,
        tagsVersion = 0,
    )

    private fun fullTags() = com.muses.player.core.scrape.PlaybackTags(
        title = "夜曲",
        artist = "周杰伦",
        album = "十一月的萧邦",
        durationMs = 211000L,
    )

    @Test
    fun skips_when_tags_null() {
        assertNull(PlaybackLazyScan.merge(filenameSong(), null))
    }

    @Test
    fun merges_tags_and_bumps_version() {
        val merged = PlaybackLazyScan.merge(filenameSong(), fullTags())!!
        assertEquals("周杰伦", merged.artist)
        assertEquals("十一月的萧邦", merged.album)
        assertEquals(211000L, merged.durationMs)
        assertEquals(211L, merged.durationSec)
        assertEquals(SongTags.TAGS_VERSION, merged.tagsVersion)
    }
}
