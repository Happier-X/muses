package com.muses.player.core.model.online

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

fun OnlineTrackRef.encode(): String = HostApi.Library.playbackUri(doc = this@encode)

fun isOnlineUri(path: String?) = path?.startsWith("muslx://") == true

fun parseOnlineTrack(path: String?): OnlineTrackRef? =
    if (!isOnlineUri(path)) null else HostApi.Library.playbackParse(path = path)

/** 在线解析失败（与播放器既有失败恢复链对接） */
class OnlineResolveException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)
