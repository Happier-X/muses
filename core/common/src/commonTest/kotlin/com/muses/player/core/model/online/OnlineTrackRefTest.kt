package com.muses.player.core.model.online

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** [OnlineTrackRef] 编解码测试：确保 JSON 与音源 id 能无损往返 */
class OnlineTrackRefTest {
    init { com.muses.player.core.scrape.installMetadataTestHost() }

    @Test
    fun `基础往返编码解码`() {
        val ref = OnlineTrackRef(
            platform = "kw",
            musicInfoJson = """{"songmid":"MUSIC_12345","name":"测试歌曲"}""",
            sourceId = "src-1",
            quality = "320k",
        )
        val encoded = ref.encode()
        assertTrue(OnlineTrackRef.isOnlineUri(encoded))

        val decoded = OnlineTrackRef.parse(encoded)
        assertEquals(ref, decoded)
    }

    @Test
    fun `非在线 URI 返回 null`() {
        assertNull(OnlineTrackRef.parse("/storage/emulated/0/Music/a.mp3"))
        assertNull(OnlineTrackRef.parse("https://dav.example.com/a.flac"))
        assertNull(OnlineTrackRef.parse(null))
        assertNull(OnlineTrackRef.parse(""))
        assertFalse(OnlineTrackRef.isOnlineUri("file:///x.mp3"))
    }

    @Test
    fun `超长 payload 往返正确`() {
        val bigJson = """{"data":"""" + "x".repeat(4000) + """"}"""
        val ref = OnlineTrackRef(platform = "kw", musicInfoJson = bigJson, sourceId = "s1")
        assertEquals(bigJson, OnlineTrackRef.parse(ref.encode())?.musicInfoJson)
    }

    @Test
    fun `编码结果不含会破坏 URI 的字符`() {
        val ref = OnlineTrackRef(
            platform = "kw",
            musicInfoJson = """{"a":"/?#&% =+"}""",
            sourceId = "id with spaces",
            quality = "128k",
        )
        val encoded = ref.encode()
        // payload 段（platform 之后、query 之前）不得含 ? # 空格
        val payload = encoded.removePrefix("muslx://").substringAfter('/').substringBefore('?')
        assertFalse(payload.contains('?'))
        assertFalse(payload.contains('#'))
        assertFalse(payload.contains(' '))
        assertFalse(payload.contains('+'))
        assertFalse(payload.contains('/'))
    }
}
