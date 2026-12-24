package com.muses.player.core.lxsdk

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonPrimitive

/** 向 MyGo 提供和旧版播放器共用的设置。 */
class PlaybackPreferences(private val settings: SettingsRepository) {
    suspend fun update(key: String, value: JsonPrimitive?, android: Boolean) {
        val result = workflow<JsonObject>("settings") {
            put("cmd", "update")
            put("key", key)
            put("value", value ?: JsonNull)
            put("android", android)
            put("keys", payload(LxQuality.entries.map { it.key }))
        }
        result["error"]?.let { throw IllegalArgumentException(it.jsonPrimitive.content) }
        settings.saveSetting(key, result.getValue("value").jsonPrimitive)
    }

    suspend fun preferredQuality(): String {
        val current = settings.onlinePreferredQuality.first()
        return workflow("settings") {
            put("cmd", "quality")
            put("value", current)
            put("keys", payload(LxQuality.entries.map { it.key }))
        }
    }

    suspend fun applyQuality(queue: List<Song>): List<Song> {
        if (queue.none { it.sourceType == SourceType.ONLINE }) return queue
        val quality = preferredQuality()
        return queue.chunked(64).flatMap { batch ->
            val changes = workflow<Map<String, String>>("settings") {
                put("cmd", "apply")
                put("quality", quality)
                putJsonObject("paths") {
                    batch.forEachIndexed { i, song -> if (song.sourceType == SourceType.ONLINE) put(i.toString(), song.path) }
                }
            }
            batch.mapIndexed { i, song -> changes[i.toString()]?.let { song.copy(path = it) } ?: song }
        }
    }
}
