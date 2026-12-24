package com.muses.player.core.data.repository

import com.muses.player.core.model.online.encode
import com.muses.player.core.model.online.parseOnlineTrack

import com.muses.player.core.model.playback.RecentPlayEntry
import com.muses.player.core.model.playback.toRecentPlayEntry
import com.muses.player.core.model.playback.onlineSong
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Test

class RecentPlayEntryTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private fun entry(id: String, playedAt: Long = System.currentTimeMillis()) = RecentPlayEntry(
        songId = id,
        title = "T-$id",
        subtitle = "Artist - Album",
        coverUri = "file:///c.jpg",
        playedAt = playedAt,
    )

    @Test
    fun `在线历史持久保存引用并可重建播放歌曲`() {
        val path = com.muses.player.core.model.online.OnlineTrackRef(
            "wy", """{"songmid":"34383004"}""", "lx-source", "320k",
        ).encode()
        val song = com.muses.player.core.model.Song(
            id = "online:wy:34383004", sourceId = "lx-source", path = path,
            title = "示例歌曲", artist = "示例歌手", album = "示例专辑", durationMs = 223000,
            coverUri = "https://example.com/cover.jpg", sourceType = com.muses.player.core.model.SourceType.ONLINE,
        )
        val data = Json.encodeToString(song.toRecentPlayEntry(System.currentTimeMillis()))
        val restored = Json.decodeFromString<RecentPlayEntry>(data).onlineSong()!!
        assertEquals(song, restored.copy(durationSec = song.durationSec))
        assertEquals(223L, restored.durationSec)
        assertEquals("320k", com.muses.player.core.model.online.parseOnlineTrack(restored.path)!!.quality)
    }

    @Test
    fun `旧曲库历史保持兼容且不生成在线歌曲`() {
        org.junit.Assert.assertNull(entry("library").onlineSong())
    }
}
