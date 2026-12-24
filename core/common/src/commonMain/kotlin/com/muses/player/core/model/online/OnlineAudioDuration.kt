package com.muses.player.core.model.online
import com.muses.player.core.scrape.HostApi


fun OnlineTrackRef.expectedDurationMs(): Long? = HostApi.Media.audioDuration(info = musicInfoJson)

fun isTruncatedOnlineAudio(actualMs: Long?, expectedMs: Long?): Boolean = HostApi.Library.sessionPlanDuration(actual = actualMs, expected = expectedMs)
