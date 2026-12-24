package com.muses.player.core.model.online
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import kotlinx.serialization.json.put

fun OnlineTrackRef.expectedDurationMs(): Long? = hostResult(HostApi.audioDuration(info = musicInfoJson))

fun isTruncatedOnlineAudio(actualMs: Long?, expectedMs: Long?): Boolean = hostResult(HostApi.sessionPlanDuration(actual = actualMs, expected = expectedMs))
