package com.muses.player.core.media.playback

import android.os.SystemClock
import android.util.Log
import com.muses.player.core.model.playback.RecentPlayEntry
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import java.util.TimeZone

/** 只传递 Media3 事件和本地时区，播放记录的读写、计时、去重与合并由 Go 处理。 */
object Listening {
    lateinit var request: (ByteArray) -> ByteArray
    private val events = Dispatchers.IO.limitedParallelism(1)

    private fun call(action: String, body: JsonObjectBuilder.() -> Unit): String {
        val payload = buildJsonObject {
            put("op", "listening")
            put("action", action)
            body()
        }.toString().encodeToByteArray()
        return request(payload).decodeToString()
    }

    suspend fun online(ids: Collection<String>): List<RecentPlayEntry> {
        if (ids.isEmpty()) return emptyList()
        val data = withContext(Dispatchers.IO) {
            call("online") { putJsonArray("ids") { ids.forEach { add(it) } } }
        }
        return Json.decodeFromString<List<RecentPlayEntry>?>(data).orEmpty()
    }

    suspend fun removeSongs(ids: Collection<String>) = withContext(events) {
        check(call("remove") { putJsonArray("ids") { ids.forEach { add(it) } } } == "true")
    }

    suspend fun event(action: String, playing: Boolean = false, requested: Boolean = false, entry: RecentPlayEntry? = null) {
        val elapsed = SystemClock.elapsedRealtime()
        withContext(events) {
            val result = call(action) {
                put("playing", playing)
                put("requested", requested)
                put("elapsedMs", elapsed)
                put("offsetMinutes", TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000)
                entry?.let { put("entry", Json.encodeToJsonElement(it)) }
            }
            if (result != "true") Log.w("Muses", "播放记录写入失败")
        }
    }
}
