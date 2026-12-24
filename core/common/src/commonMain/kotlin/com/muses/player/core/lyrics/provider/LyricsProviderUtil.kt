package com.muses.player.core.lyrics.provider

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.lyrics.OnlineLyricsQuery

fun OnlineLyricsQuery.platformId(platform: String, vararg fields: String): String? = workflow("lyricPlan") {
    put("cmd", "id")
    put("platform", platform)
    put("ref", payload(trackRef))
    put("fields", payload(fields.toList()))
}
