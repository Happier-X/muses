package com.muses.player.core.lxsdk.store

import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.scrape.GoMetadata
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult
import com.muses.player.core.scrape.payload
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

class LxSourceManager(
    private val scripts: FileLxScriptStore,
    private val runtime: LxScriptRepository,
    private val settings: SettingsRepository,
    private val builtinUpdater: BuiltinLxSourceUpdater,
) {
    private val changes = Mutex()

    private suspend fun command(cmd: String, body: JsonObjectBuilder.() -> Unit = {}): JsonObject =
        withContext(Dispatchers.IO) {
            val input = buildJsonObject { put("op", "sourceManager"); put("cmd", cmd); body() }
            val result = Json.parseToJsonElement(GoMetadata.request(input.toString().encodeToByteArray()).decodeToString()).jsonObject
            result["error"]?.let { error(it.jsonPrimitive.content) }
            result
        }

    suspend fun runtimeState(includeBuiltins: Boolean): JsonObject {
        val loaded = runtime.loadAll(if (includeBuiltins) emptySet() else scripts.builtinIds())
        return hostResult(HostApi.scriptRuntime(buildJsonArray {
            loaded.forEach { script -> addJsonObject {
                put("id", script.scriptId)
                put("error", script.loadError)
                put("sources", buildJsonArray { script.sources.forEach { (key, source) -> addJsonArray { add(key); add(payload(source.qualitys)) } } })
            } }
        }))
    }

    suspend fun builtinSettings(): JsonObject = hostResult(
        HostApi.scriptBuiltins(settings.builtinLxSourcesEnabled.first(), builtinUpdater.status.value)
    )

    suspend fun stage(script: String, sourceUrl: String?, replaceId: String?): JsonObject = changes.withLock {
        command("reset")
        hostResult<String?>(HostApi.scriptValidate(script.isBlank(), script.encodeToByteArray().size))
            ?.let { throw IllegalArgumentException(it) }
        val descriptor = runtime.validate(script)
        command("stage") {
            put("script", script)
            put("url", sourceUrl)
            put("id", replaceId)
            put("name", descriptor.meta.name)
            put("platforms", payload(descriptor.sources.keys.toList()))
        }
    }

    private suspend fun change(cmd: String, body: JsonObjectBuilder.() -> Unit) = changes.withLock {
        withContext(NonCancellable) {
            val result = command(cmd, body)
            if (cmd != "toggle") GoLibrary.sourcesChanged()
            if (cmd != "rename") runtime.refreshFromStore()
            result
        }
    }

    suspend fun confirmImport(token: String, displayName: String) =
        change("save") { put("token", token); put("name", displayName) }

    suspend fun rename(id: String, displayName: String) =
        change("rename") { put("id", id); put("name", displayName) }

    suspend fun delete(id: String) = change("remove") { put("id", id) }

    suspend fun setEnabled(id: String, enabled: Boolean) =
        change("toggle") { put("id", id); put("enabled", enabled) }

    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {
        withContext(NonCancellable) { builtinUpdater.setEnabled(enabled) }
        builtinSettings()
    }
}
