package com.muses.player.core.media.playback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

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

    suspend fun online(ids: Collection<String>): List<RecentPlayEntry> =
        if (ids.isEmpty()) emptyList() else withContext(Dispatchers.IO) {
            NativeApi.listenOnline(send = request, ids = ids.toList()).orEmpty()
        }

    suspend fun removeSongs(ids: Collection<String>) = withContext(events) {
        check(NativeApi.listenRemove(send = request, ids = ids.toList()))
    }

    suspend fun event(action: String, playing: Boolean = false, requested: Boolean = false, entry: RecentPlayEntry? = null) {
        val elapsed = SystemClock.elapsedRealtime()
        withContext(events) {
            val offset = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000
            if (!NativeApi.listenEvent(send = request, action = action, playing = playing, requested = requested, elapsedMs = elapsed, offsetMinutes = offset, entry = entry)) Log.w("Muses", HostNotice.ListeningWrite.text)
        }
    }
}
