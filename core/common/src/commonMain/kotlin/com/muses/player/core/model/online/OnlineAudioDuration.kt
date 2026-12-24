package com.muses.player.core.model.online

import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.put

fun OnlineTrackRef.expectedDurationMs(): Long? = workflow("audio") {
    put("cmd", "duration")
    put("info", musicInfoJson)
}

fun isTruncatedOnlineAudio(actualMs: Long?, expectedMs: Long?): Boolean =
    actualMs != null && actualMs > 0 && expectedMs != null && expectedMs >= 90_000 &&
        actualMs + 20_000 < expectedMs && actualMs < expectedMs * 0.75
