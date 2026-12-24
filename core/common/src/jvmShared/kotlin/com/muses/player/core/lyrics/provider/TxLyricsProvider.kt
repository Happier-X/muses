package com.muses.player.core.lyrics.provider
import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.provider.qrc.QrcDecoder
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive

private val TX_DESKTOP_HEADERS = mapOf(
    "User-Agent" to "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/86.0.4240.198 Safari/537.36",
    "Referer" to "https://y.qq.com",
    "Content-Type" to "application/json",
    "Accept" to "application/json,text/plain,*/*",
)

internal suspend fun fetchTxQrc(http: LyricsHttp, songId: Long): String? {
    val payload = """
        {"comm":{"ct":"19","cv":"1859","uin":"0"},"req":{"method":"GetPlayLyricInfo",
        "module":"music.musichallSong.PlayLyricInfo","param":{"format":"json","crypt":1,"ct":19,
        "cv":1873,"interval":0,"lrc_t":0,"qrc":1,"qrc_t":0,"roma":1,"roma_t":0,"songID":$songId,
        "trans":1,"trans_t":0,"type":-1}}}
    """.trimIndent().replace(Regex("\\s"), "")

    return try {
        val body = http.postJson("https://u.y.qq.com/cgi-bin/musicu.fcg", payload, TX_DESKTOP_HEADERS) as? JsonObject
            ?: return null
        if (body["code"]?.jsonPrimitive?.content != "0") return null
        val req = body["req"] as? JsonObject ?: return null
        if (req["code"]?.jsonPrimitive?.content != "0") return null
        val hex = (req["data"] as? JsonObject)?.get("lyric")?.jsonPrimitive?.content?.trim()?.takeUnless { it.isEmpty() } ?: return null
        QrcDecoder.decryptToPlain(hex)
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }
}

suspend fun searchTxLyrics(http: LyricsHttp, query: OnlineLyricsQuery) =
    lookupLyrics(http, query, "tx", query.platformId("tx", "songmid", "mid", "id"))
