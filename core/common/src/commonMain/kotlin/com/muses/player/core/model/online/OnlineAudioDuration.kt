package com.muses.player.core.model.online

import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.put

fun OnlineTrackRef.expectedDurationMs(): Long? = workflow("audio") {
    put("cmd", "duration")
    put("info", musicInfoJson)
}

fun isTruncatedOnlineAudio(actualMs: Long?, expectedMs: Long?): Boolean = workflow("sessionPlan") {
    put("cmd", "duration")
    put("actual", actualMs)
    put("expected", expectedMs)
}
