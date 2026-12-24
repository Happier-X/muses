package com.muses.player.sync

import com.muses.player.core.data.repository.SavedData

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi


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
    }

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private fun JsonObject.text(key: String) = get(key)?.jsonPrimitive?.contentOrNull.orEmpty()

    suspend fun request(body: JsonObject): JsonObject {
        when (body.text("action")) {
            "select" -> dataStore.edit { it[SavedData.selection] = body.getValue("selection").jsonObject.toString() }
            "save" -> {
                val config = body.getValue("config").jsonObject
                val previous = json.parseToJsonElement(dataStore.data.first()[SavedData.syncConfig] ?: "{}").jsonObject
                val password = body.text("password")
                val plan = requireNotNull(HostApi.Storage.syncPlanSave(
                    config = config,
                    previous = previous,
                    hasPassword = password.isNotEmpty(),
                )) { HostNotice.SyncPassword.text }
                if (password.isNotEmpty()) credentials.savePassword(CREDENTIAL_ID, password)
                require(!credentials.getPassword(CREDENTIAL_ID).isNullOrEmpty())
                dataStore.edit {
                    it[SavedData.syncConfig] = config.toString()
                    if (it[SavedData.device] == null) it[SavedData.device] = UUID.randomUUID().toString()
                    if (plan.reset) it[SavedData.lastSync] = 0L
                }
            }
            "apply" -> {
                val plan = scripts.applySync(body)
                if (plan.scripts != null) repository.refreshFromStore()
                dataStore.edit { prefs ->
                    plan.keys?.let { keys ->
                        val local = prefs.asMap()
                        val text = mutableMapOf<String, String>()
                        val flags = mutableMapOf<String, Boolean>()
                        keys.forEach { key ->
                            when (val value = local[stringPreferencesKey(key)]) {
                                is String -> text[key] = value
                                is Boolean -> flags[key] = value
                            }
                        }
                        val patch = HostApi.Storage.syncChanges(before = body.getValue("originalPreferences"), strings = text, flags = flags,
                            values = body.getValue("preferences"))
                        patch.strings.forEach { (key, value) -> prefs[stringPreferencesKey(key)] = value }
                        patch.flags.forEach { (key, value) -> prefs[booleanPreferencesKey(key)] = value }
                    }
                    prefs[stringPreferencesKey(plan.key)] = body.getValue("snapshot").jsonObject.toString()
                    prefs[SavedData.lastSync] = System.currentTimeMillis()
                }
            }
            else -> HostNotice.SyncAction.fail()
        }
        return buildJsonObject { }
    }
}
