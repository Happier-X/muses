package com.muses.player.sync

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import com.muses.player.core.data.repository.*
import com.muses.player.core.lxsdk.store.LxScriptStore
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.model.playback.RecentPlayEntry
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.*
import java.util.UUID

/** 仅访问宿主拥有的设置、凭据和脚本仓库。同步协议、曲库与冲突处理在 Go 端。 */
class SyncStorage(
    private val dataStore: DataStore<Preferences>,
    private val credentials: CredentialsRepository,
    private val history: RecentPlaysRepository,
    private val stats: PlayStatsRepository,
    private val scripts: LxScriptStore,
    private val repository: LxScriptRepository,
) {
    private companion object {
        const val CREDENTIAL_ID = "muses-data-sync"
        val CONFIG = stringPreferencesKey("webdav_sync_config")
        val DEVICE_ID = stringPreferencesKey("webdav_sync_device_id")
        val LAST_SYNC = longPreferencesKey("webdav_sync_last_success")
        val SELECTION = stringPreferencesKey("webdav_sync_selection")
        val BOOLEAN_KEYS = setOf("builtin_lx_sources_enabled", "mini_player_lyrics_enabled", "notification_lyrics_enabled",
            "cover_content_color_enabled", "lyric_translation_enabled", "lyric_romanization_enabled")
        val STRING_KEYS = setOf("online_preferred_quality", "download_quality")
    }

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private fun JsonObject.text(key: String) = get(key)?.jsonPrimitive?.contentOrNull.orEmpty()
    private fun JsonObject.enabled(key: String) = get(key)?.jsonPrimitive?.booleanOrNull == true

    private fun preferences(prefs: Preferences) = buildJsonObject {
        BOOLEAN_KEYS.forEach { key -> prefs[booleanPreferencesKey(key)]?.let { put(key, it) } }
        STRING_KEYS.forEach { key -> prefs[stringPreferencesKey(key)]?.let { put(key, it) } }
    }

    private fun scriptData(script: com.muses.player.core.lxsdk.store.LxStoredScript) = buildJsonObject {
        put("id", script.id)
        put("source", script.source)
        put("enabled", script.enabled)
        put("sourceUrl", script.sourceUrl)
    }

    private suspend fun state(): JsonObject {
        val prefs = dataStore.data.first()
        return buildJsonObject {
            put("config", json.parseToJsonElement(prefs[CONFIG] ?: "{}"))
            put("selection", json.parseToJsonElement(prefs[SELECTION] ?: "{}"))
            put("lastSync", prefs[LAST_SYNC] ?: 0L)
            put("deviceId", prefs[DEVICE_ID].orEmpty())
        }
    }

    suspend fun request(body: JsonObject): JsonObject {
        when (body.text("action")) {
            "select" -> dataStore.edit { it[SELECTION] = body.getValue("selection").jsonObject.toString() }
            "save" -> {
                val config = body.getValue("config").jsonObject
                val previous = state().getValue("config").jsonObject
                val password = body.text("password")
                require(password.isNotEmpty() || (previous.text("url") == config.text("url") &&
                    previous.text("username") == config.text("username")))
                if (password.isNotEmpty()) credentials.savePassword(CREDENTIAL_ID, password)
                require(!credentials.getPassword(CREDENTIAL_ID).isNullOrEmpty())
                dataStore.edit {
                    it[CONFIG] = config.toString()
                    if (it[DEVICE_ID] == null) it[DEVICE_ID] = UUID.randomUUID().toString()
                    if (config != previous) it[LAST_SYNC] = 0L
                }
            }
            "capture", "apply" -> {
                val hash = body.text("baseline")
                require(Regex("[0-9a-f]{64}").matches(hash))
                val baseline = stringPreferencesKey("webdav_sync_baseline_$hash")
                val selection = body.getValue("selection").jsonObject
                if (body.text("action") == "capture") {
                    val prefs = dataStore.data.first()
                    return buildJsonObject {
                        prefs[baseline]?.let { put("baseline", json.parseToJsonElement(it)) }
                        if (selection.enabled("preferences")) put("preferences", preferences(prefs))
                        if (selection.enabled("sources")) putJsonObject("scripts") {
                            scripts.list().filterNot { it.isBuiltin }.forEach { put(it.id, scriptData(it)) }
                        }
                        if (selection.enabled("history")) put("history", json.encodeToJsonElement(history.load()))
                        if (selection.enabled("stats")) put("stats", json.encodeToJsonElement(stats.loadLocalContribution()))
                    }
                }
                if (selection.enabled("sources")) {
                    val builtins = scripts.builtinIds()
                    val before = body.getValue("originalScripts").jsonObject
                    for ((id, entry) in body.getValue("scripts").jsonObject) {
                        require(Regex("[A-Za-z0-9_-]{1,128}").matches(id))
                        if (id in builtins || scripts.get(id)?.let(::scriptData) != before[id]) continue
                        val value = entry.jsonObject
                        scripts.save(id, value.text("source"), value.enabled("enabled"), value["sourceUrl"]?.jsonPrimitive?.contentOrNull)
                    }
                    repository.refreshFromStore()
                }
                if (selection.enabled("history")) history.merge(json.decodeFromJsonElement<List<RecentPlayEntry>>(body.getValue("history")))
                if (selection.enabled("stats")) {
                    body["restore"]?.let { stats.restoreLocalContributionIfEmpty(json.decodeFromJsonElement<PlayStats>(it)) }
                    stats.replaceRemoteContributions(json.decodeFromJsonElement<Map<String, PlayStats>>(body.getValue("remote")))
                }
                dataStore.edit { prefs ->
                    if (selection.enabled("preferences")) {
                        val before = body.getValue("originalPreferences").jsonObject
                        val current = preferences(prefs)
                        for ((key, entry) in body.getValue("preferences").jsonObject) {
                            if (current[key] != before[key]) continue
                            if (key in BOOLEAN_KEYS) prefs[booleanPreferencesKey(key)] = entry.jsonPrimitive.boolean
                            if (key in STRING_KEYS) prefs[stringPreferencesKey(key)] = entry.jsonPrimitive.content
                        }
                    }
                    prefs[baseline] = body.getValue("snapshot").jsonObject.toString()
                    prefs[LAST_SYNC] = System.currentTimeMillis()
                }
            }
            "" -> Unit
            else -> error("未知的同步存储操作")
        }
        return state()
    }
}
