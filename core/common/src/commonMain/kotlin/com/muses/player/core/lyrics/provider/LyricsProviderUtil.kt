package com.muses.player.core.lyrics.provider
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.lyrics.OnlineLyricsQuery

fun OnlineLyricsQuery.platformId(platform: String, vararg fields: String): String? = hostResult(HostApi.lyricPlanId(platform = platform, ref = payload(trackRef), fields = payload(fields.toList())))
