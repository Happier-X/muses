package com.muses.player.sync

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import com.muses.player.core.data.repository.*
import com.muses.player.core.lxsdk.store.LxScriptStore
import com.muses.player.core.lxsdk.LxScriptRepository
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.*
import java.util.UUID

/** 仅访问宿主拥有的设置、凭据和脚本仓库。同步协议、曲库与冲突处理在 Go 端。 */
class SyncStorage(
    private val dataStore: DataStore<Preferences>,
    private val credentials: CredentialsRepository,
    private val scripts: LxScriptStore,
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

    private fun scriptData(script: com.muses.player.core.lxsdk.store.LxStoredScript) = buildJsonObject {
        put("id", script.id)
        put("source", script.source)
        put("enabled", script.enabled)
        put("sourceUrl", script.sourceUrl)
    }

    suspend fun request(body: JsonObject): JsonObject {
        when (body.text("action")) {
            "select" -> dataStore.edit { it[SELECTION] = body.getValue("selection").jsonObject.toString() }
            "save" -> {
                val config = body.getValue("config").jsonObject
                val previous = json.parseToJsonElement(dataStore.data.first()[CONFIG] ?: "{}").jsonObject
                val password = body.text("password")
                val plan = requireNotNull(workflow<JsonObject?>("syncPlan") {
                    put("cmd", "save")
                    put("config", config)
                    put("previous", previous)
                    put("hasPassword", password.isNotEmpty())
                }) { "更换同步账户需要重新输入密码" }
                if (password.isNotEmpty()) credentials.savePassword(CREDENTIAL_ID, password)
                require(!credentials.getPassword(CREDENTIAL_ID).isNullOrEmpty())
                dataStore.edit {
                    it[CONFIG] = config.toString()
                    if (it[DEVICE_ID] == null) it[DEVICE_ID] = UUID.randomUUID().toString()
                    if (plan.enabled("reset")) it[LAST_SYNC] = 0L
                }
            }
            "apply" -> {
                val entries = body["scripts"]?.jsonObject
                val builtins = if (body.getValue("selection").jsonObject.enabled("sources")) scripts.builtinIds().toList() else emptyList()
                val plan = requireNotNull(workflow<JsonObject?>("syncPlan") {
                    put("cmd", "apply")
                    put("baseline", body.getValue("baseline"))
                    put("selection", body.getValue("selection"))
                    put("scripts", payload(entries?.keys.orEmpty().toList()))
                    put("builtins", payload(builtins.toList()))
                }) { "同步数据无效" }
                plan["scripts"]?.jsonArray?.let { ids ->
                    val before = body.getValue("originalScripts").jsonObject
                    for (id in ids.map { it.jsonPrimitive.content }) {
                        if (scripts.get(id)?.let(::scriptData) != before[id]) continue
                        val value = requireNotNull(entries).getValue(id).jsonObject
                        scripts.save(id, value.text("source"), value.enabled("enabled"), value["sourceUrl"]?.jsonPrimitive?.contentOrNull)
                    }
                    repository.refreshFromStore()
                }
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
                        val patch = workflow<JsonObject>("syncPlan") {
                            put("cmd", "preferences")
                            put("before", body.getValue("originalPreferences"))
                            put("current", current)
                            put("values", body.getValue("preferences"))
                        }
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
