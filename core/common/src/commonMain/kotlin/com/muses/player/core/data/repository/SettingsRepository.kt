package com.muses.player.core.data.repository

import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import kotlinx.coroutines.flow.map

@kotlinx.serialization.Serializable
private data class Setting(val key: String, val default: JsonPrimitive)

/** Go 提供键名、类型与默认值。只在订阅时读取，避免桌面引擎在握手前发请求。 */
class SettingsRepository(private val dataStore: DataStore<Preferences>) {
    private val schema by lazy { workflow<Map<String, Setting>>("settings") { put("cmd", "schema") } }

    private fun <T> observe(name: String, key: (String) -> Preferences.Key<T>, fallback: (JsonPrimitive) -> T) =
        dataStore.data.map { prefs ->
            val spec = schema.getValue(name)
            prefs[key(spec.key)] ?: fallback(spec.default)
        }

    private fun flag(name: String) = observe(name, ::booleanPreferencesKey) { it.boolean }
    private fun number(name: String) = observe(name, ::longPreferencesKey) { it.long }
    private fun text(name: String) = observe(name, ::stringPreferencesKey) { it.content }

    suspend fun saveSetting(name: String, value: JsonPrimitive) {
        val spec = schema.getValue(name)
        dataStore.edit {
            when {
                spec.default.isString -> it[stringPreferencesKey(spec.key)] = value.content
                spec.default.booleanOrNull != null -> it[booleanPreferencesKey(spec.key)] = value.boolean
                else -> it[longPreferencesKey(spec.key)] = value.long
            }
        }
    }

    val audioFocusEnabled = flag("audioFocus")
    val builtinLxSourcesEnabled = flag("builtin_lx_sources_enabled")
    val lastScanTimestamp = number("last_scan_timestamp")
    val autoScrapeEnabled = flag("auto_scrape_enabled")
    val notificationLyricsEnabled = flag("notificationLyrics")
    val desktopLyricsEnabled = flag("desktopLyrics")
    val desktopLyricsLocked = flag("desktopLocked")
    val desktopLyricsFontSize = number("desktopFontSize").map { it.coerceIn(14L, 40L) }
    val desktopLyricsColor = number("desktopColor")
    val coverContentColorEnabled = flag("coverContentColor")
    val lyricTranslationEnabled = flag("translation")
    val lyricRomanizationEnabled = flag("romanization")
    val onlinePreferredQuality = text("quality")
    val aiServiceName = text("ai_service_name")
    val aiBaseUrl = text("ai_base_url")
    val aiModel = text("ai_model")
    val downloadPreferredQuality = text("download_quality")
    val downloadDeviceDirectory = text("download_device_directory")

    suspend fun setBuiltinLxSourcesEnabled(enabled: Boolean) = saveSetting("builtin_lx_sources_enabled", JsonPrimitive(enabled))
    suspend fun setDesktopLyricsLocked(locked: Boolean) = saveSetting("desktopLocked", JsonPrimitive(locked))
    suspend fun setDesktopLyricsFontSize(size: Long) = saveSetting("desktopFontSize", JsonPrimitive(size.coerceIn(14L, 40L)))
    suspend fun setDesktopLyricsColor(color: Long) = saveSetting("desktopColor", JsonPrimitive(color))
    suspend fun updateLastScanTimestamp(timestampMillis: Long) = saveSetting("last_scan_timestamp", JsonPrimitive(timestampMillis))
    suspend fun setDesktopLyricsEnabled(enabled: Boolean) = saveSetting("desktopLyrics", JsonPrimitive(enabled))
    suspend fun setCoverContentColorEnabled(enabled: Boolean) = saveSetting("coverContentColor", JsonPrimitive(enabled))
    suspend fun setLyricTranslationEnabled(enabled: Boolean) = saveSetting("translation", JsonPrimitive(enabled))
    suspend fun setLyricRomanizationEnabled(enabled: Boolean) = saveSetting("romanization", JsonPrimitive(enabled))
    suspend fun setDownloadPreferredQuality(qualityKey: String) = saveSetting("download_quality", JsonPrimitive(qualityKey))
    suspend fun setDownloadDeviceDirectory(path: String) = saveSetting("download_device_directory", JsonPrimitive(path))

    suspend fun setAiEndpoint(baseUrl: String, model: String, serviceName: String? = null) {
        dataStore.edit { prefs ->
            prefs[stringPreferencesKey("ai_base_url")] = baseUrl
            prefs[stringPreferencesKey("ai_model")] = model
            serviceName?.let { prefs[stringPreferencesKey("ai_service_name")] = it }
        }
    }

    suspend fun replaceRecommendationPool(previous: String, snapshot: String): Boolean {
        val key = stringPreferencesKey("ai_daily_recommend")
        var saved = false
        dataStore.edit { prefs ->
            if (prefs[key].orEmpty() == previous) {
                prefs[key] = snapshot
                saved = true
            }
        }
        return saved
    }
}
