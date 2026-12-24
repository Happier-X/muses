package com.muses.player.sync
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import com.muses.player.core.data.repository.*
import com.muses.player.core.lxsdk.store.FileLxScriptStore
import com.muses.player.core.lxsdk.LxScriptRepository
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.*
import java.util.UUID

/** 仅访问宿主拥有的设置、凭据和脚本仓库。同步协议、曲库与冲突处理在 Go 端。 */
class SyncStorage(
    private val dataStore: DataStore<Preferences>,
    private val credentials: CredentialsRepository,
    private val scripts: FileLxScriptStore,
    private val repository: LxScriptRepository,
) {
    private companion object {
        const val CREDENTIAL_ID = "muses-data-sync"
        val CONFIG = stringPreferencesKey("webdav_sync_config")
        val DEVICE_ID = stringPreferencesKey("webdav_sync_device_id")
        val LAST_SYNC = longPreferencesKey("webdav_sync_last_success")
        val SELECTION = stringPreferencesKey("webdav_sync_selection")
    }

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private fun JsonObject.text(key: String) = get(key)?.jsonPrimitive?.contentOrNull.orEmpty()
    private fun JsonObject.enabled(key: String) = get(key)?.jsonPrimitive?.booleanOrNull == true

    suspend fun request(body: JsonObject): JsonObject {
        when (body.text("action")) {
            "select" -> dataStore.edit { it[SELECTION] = body.getValue("selection").jsonObject.toString() }
            "save" -> {
                val config = body.getValue("config").jsonObject
                val previous = json.parseToJsonElement(dataStore.data.first()[CONFIG] ?: "{}").jsonObject
                val password = body.text("password")
                val plan = requireNotNull(hostResult<JsonObject?>(HostApi.syncPlanSave(
                    config = config,
                    previous = previous,
                    hasPassword = password.isNotEmpty(),
                ))) { "更换同步账户需要重新输入密码" }
                if (password.isNotEmpty()) credentials.savePassword(CREDENTIAL_ID, password)
                require(!credentials.getPassword(CREDENTIAL_ID).isNullOrEmpty())
                dataStore.edit {
                    it[CONFIG] = config.toString()
                    if (it[DEVICE_ID] == null) it[DEVICE_ID] = UUID.randomUUID().toString()
                    if (plan.enabled("reset")) it[LAST_SYNC] = 0L
                }
            }
            "apply" -> {
                val plan = scripts.applySync(body)
                if ("scripts" in plan) repository.refreshFromStore()
                dataStore.edit { prefs ->
                    plan["keys"]?.jsonArray?.let { keys ->
                        val current = buildJsonObject {
                            for (key in keys.map { it.jsonPrimitive.content }) {
                                when (val v = prefs.asMap()[stringPreferencesKey(key)]) {
                                    is String -> put(key, v)
                                    is Boolean -> put(key, v)
                                }
                            }
                        }
                        val patch = hostResult<JsonObject>(HostApi.syncPlanPreferences(
                            before = body.getValue("originalPreferences"),
                            current = current,
                            values = body.getValue("preferences"),
                        ))
                        for ((key, entry) in patch) {
                            if (entry.jsonPrimitive.isString) prefs[stringPreferencesKey(key)] = entry.jsonPrimitive.content
                            else prefs[booleanPreferencesKey(key)] = entry.jsonPrimitive.boolean
                        }
                    }
                    prefs[stringPreferencesKey(plan.text("key"))] = body.getValue("snapshot").jsonObject.toString()
                    prefs[LAST_SYNC] = System.currentTimeMillis()
                }
            }
            else -> error("未知的同步存储操作")
        }
        return buildJsonObject { }
    }
}
