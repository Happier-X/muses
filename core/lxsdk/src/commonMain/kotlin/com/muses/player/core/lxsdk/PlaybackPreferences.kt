package com.muses.player.core.lxsdk
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonPrimitive

/** 向 MyGo 提供和旧版播放器共用的设置。 */
class PlaybackPreferences(private val settings: SettingsRepository) {
    suspend fun update(key: String, value: JsonPrimitive?, android: Boolean) {
        val result = HostApi.settingsUpdate(key, value ?: JsonNull, android)
        result["error"]?.let { throw IllegalArgumentException(it.jsonPrimitive.content) }
        settings.saveSetting(key, result.getValue("value").jsonPrimitive)
    }

    suspend fun preferredQuality(): String =
        HostApi.settingsQuality(settings.onlinePreferredQuality.first())

    suspend fun applyQuality(queue: List<Song>): List<Song> {
        if (queue.none { it.sourceType == SourceType.ONLINE }) return queue
        val quality = preferredQuality()
        return queue.chunked(64).flatMap { batch ->
            val changes = HostApi.applyQuality(quality, buildJsonObject {
                batch.forEachIndexed { i, song -> if (song.sourceType == SourceType.ONLINE) put(i.toString(), song.path) }
            })
            batch.mapIndexed { i, song -> changes[i.toString()]?.let { song.copy(path = it) } ?: song }
        }
    }
}
