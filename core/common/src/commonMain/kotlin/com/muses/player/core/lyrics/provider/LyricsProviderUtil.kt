package com.muses.player.core.lyrics.provider

import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

fun OnlineLyricsQuery.platformId(platform: String, vararg fields: String): String? {
    val ref = trackRef?.takeIf { it.platform == platform } ?: return null
    val json = runCatching { Json.parseToJsonElement(ref.musicInfoJson) as? JsonObject }.getOrNull() ?: return null
    return fields.firstNotNullOfOrNull { field ->
        (json[field] as? JsonPrimitive)?.content?.takeIf { it.isNotBlank() && it != "null" }
    }
}
