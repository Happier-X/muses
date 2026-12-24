package com.muses.player.core.model.online

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

/** 在线音频的探测和实际播放使用同一请求标识，避免探测可用、播放却被 CDN 拒绝。 */
object OnlinePlaybackHttp {
    const val USER_AGENT = "LX-Music-Mobile"

    fun requestHeaders(existing: Map<String, String>): Map<String, String> = workflow("sessionPlan") {
        put("cmd", "headers")
        put("headers", payload(existing))
    }
}
