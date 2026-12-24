package com.muses.player.core.model.online
import com.muses.player.core.scrape.HostApi


fun OnlineTrackRef.expectedDurationMs(): Long? = HostApi.audioDuration(info = musicInfoJson)

fun isTruncatedOnlineAudio(actualMs: Long?, expectedMs: Long?): Boolean = HostApi.sessionPlanDuration(actual = actualMs, expected = expectedMs)
