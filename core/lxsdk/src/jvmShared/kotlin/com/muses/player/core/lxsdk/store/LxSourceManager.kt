package com.muses.player.core.lxsdk.store

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lxsdk.runtimeRow
import com.muses.player.core.scrape.HostApi
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import kotlinx.serialization.json.JsonObject

class LxSourceManager(
    private val scripts: FileLxScriptStore,
    private val runtime: LxScriptRepository,
    private val settings: SettingsRepository,
    private val builtinUpdater: BuiltinLxSourceUpdater,
) {
    private val changes = Mutex()

    suspend fun runtimeState(includeBuiltins: Boolean): JsonObject {
        val loaded = runtime.loadAll(if (includeBuiltins) emptySet() else scripts.builtinIds())
        return HostApi.Download.routeRuntime(loaded.map { it.runtimeRow() })
    }

    suspend fun builtinSettings(): JsonObject = HostApi.Source.scriptBuiltins(enabled = settings.builtinLxSourcesEnabled.first(), status = builtinUpdater.status.value)

    suspend fun stage(script: String, sourceUrl: String?, replaceId: String?): JsonObject = changes.withLock {
        withContext(Dispatchers.IO) { NativeApi.sourceReset() }
        HostApi.Source.scriptValidate(blank = script.isBlank(), size = script.encodeToByteArray().size)
            ?.let { throw IllegalArgumentException(it) }
        val descriptor = runtime.validate(script)
        withContext(Dispatchers.IO) {
            NativeApi.sourceStage(script = script, url = sourceUrl, id = replaceId, name = descriptor.meta.name, platforms = descriptor.sources.keys.toList())
        }
    }

    private suspend fun change(notify: Boolean = true, reload: Boolean = true, operation: () -> JsonObject) =
        changes.withLock {
            withContext(NonCancellable + Dispatchers.IO) {
                val result = operation()
                if (notify) GoLibrary.sourcesChanged()
                if (reload) runtime.refreshFromStore()
                result
            }
        }

    suspend fun confirmImport(token: String, displayName: String) = change { NativeApi.sourceSave(token = token, name = displayName) }
    suspend fun rename(id: String, displayName: String) = change(reload = false) { NativeApi.sourceRename(id = id, name = displayName) }
    suspend fun delete(id: String) = change { NativeApi.sourceRemove(id) }
    suspend fun setEnabled(id: String, enabled: Boolean) = change(notify = false) { NativeApi.sourceToggle(id = id, enabled = enabled) }

    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {
        withContext(NonCancellable) { builtinUpdater.setEnabled(enabled) }
        builtinSettings()
    }
}
