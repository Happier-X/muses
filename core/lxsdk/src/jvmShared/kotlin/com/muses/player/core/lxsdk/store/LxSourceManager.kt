package com.muses.player.core.lxsdk.store
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.workflowJson
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import java.util.UUID
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TimeMark
import kotlin.time.TimeSource

class LxSourceManager(
    private val scripts: LxScriptStore,
    private val runtime: LxScriptRepository,
    private val sources: SourceRepository,
    private val settings: SettingsRepository,
    private val builtinUpdater: BuiltinLxSourceUpdater,
) {
    private data class PendingImport(
        val token: String,
        val script: String,
        val name: String,
        val deadline: TimeMark,
        val sourceUrl: String?,
        val previous: LxStoredScript?,
    )

    private val changes = Mutex()
    private var pending: PendingImport? = null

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
        pending = null
        val previous = replaceId?.let { customScript(it) }
        hostResult<String?>(HostApi.scriptValidate(script.isBlank(), script.encodeToByteArray().size))
            ?.let { throw IllegalArgumentException(it) }
        val descriptor = runtime.validate(script)
        val oldName = previous?.let { sources.getSource(it.id)?.name ?: it.name }
        val token = UUID.randomUUID().toString()
        val plan = hostResult<JsonObject>(HostApi.sourcePlanStage(
            token = token,
            previous = oldName,
            name = descriptor.meta.name,
            platforms = payload(descriptor.sources.keys.toList()),
        ))
        plan["error"]?.let { error(it.jsonPrimitive.content) }
        pending = PendingImport(token, script, plan.getValue("name").jsonPrimitive.content,
            TimeSource.Monotonic.markNow() + plan.getValue("ttlSeconds").jsonPrimitive.long.seconds, sourceUrl, previous)
        JsonObject(plan - "ttlSeconds")
    }

    private suspend fun sourcePlan(id: String, name: String, staged: PendingImport? = null, current: LxStoredScript? = null): JsonObject {
        val old = sources.getSource(id)
        val plan = hostResult<JsonObject>(HostApi.sourcePlan(
            cmd = if (staged == null) "rename" else "save",
            id = id,
            name = name,
            now = System.currentTimeMillis(),
            old = payload(old),
            default = staged?.name,
            new = staged != null && staged.previous == null,
            pending = pending?.previous?.id,
            changed = current?.source != staged?.script || current?.sourceUrl != staged?.sourceUrl,
            enabled = current?.enabled,
            conflict = staged?.previous?.let { it.source != current?.source || it.sourceUrl != current?.sourceUrl } ?: false,
        ))
        plan["error"]?.let { error(it.jsonPrimitive.content) }
        return plan
    }

    suspend fun confirmImport(token: String, displayName: String): JsonObject = changes.withLock {
        val candidate = pending
        hostResult<String?>(HostApi.scriptConfirm(candidate?.token, token, candidate?.deadline?.hasPassedNow()))
            ?.let { throw IllegalArgumentException(it) }
        val staged = requireNotNull(candidate)
        val previous = staged.previous?.let { customScript(it.id) }
        val id = previous?.id ?: UUID.randomUUID().toString()
        val plan = sourcePlan(id, displayName, staged, previous)
        withContext(NonCancellable) {
            try {
                if ("write" in plan) scripts.save(id, staged.script,
                    plan.getValue("enabled").jsonPrimitive.boolean, staged.sourceUrl)
                sources.upsert(workflowJson.decodeFromJsonElement(plan.getValue("source")))
            } catch (failure: Exception) {
                compensate(failure) {
                    when (plan["rollback"]?.jsonPrimitive?.content) {
                        "delete" -> scripts.delete(id)
                        "restore" -> requireNotNull(previous).run { scripts.save(id, source, enabled, sourceUrl) }
                        else -> Unit
                    }
                }
            }
            pending = null
            runtime.refreshFromStore()
        }
        reply(plan)
    }

    suspend fun rename(id: String, displayName: String): JsonObject = changes.withLock {
        customScript(id)
        val plan = sourcePlan(id, displayName)
        sources.upsert(workflowJson.decodeFromJsonElement(plan.getValue("source")))
        if (plan.getValue("clear").jsonPrimitive.boolean) pending = null
        reply(plan)
    }

    suspend fun delete(id: String): JsonObject = changes.withLock {
        val script = customScript(id)
        val source = sources.getSource(id)
        val plan = hostResult<JsonObject>(HostApi.scriptRemove(payload(source), id, pending?.previous?.id, script.name))
        val remove = plan.getValue("remove").jsonPrimitive.boolean
        withContext(NonCancellable) {
            if (remove) sources.deleteById(id)
            try {
                check(scripts.delete(id) || scripts.get(id) == null) { "未能删除脚本文件" }
            } catch (failure: Exception) {
                compensate(failure) { if (remove) sources.upsert(requireNotNull(source)) }
            }
            if (plan.getValue("clear").jsonPrimitive.boolean) pending = null
            runtime.refreshFromStore()
        }
        reply(plan)
    }

    private fun reply(plan: JsonObject) = JsonObject(plan.filterKeys { it == "message" })

    private suspend fun compensate(failure: Exception, restore: suspend () -> Unit): Nothing {
        try { restore() } catch (rollback: Exception) { failure.addSuppressed(rollback) }
        throw failure
    }

    suspend fun setEnabled(id: String, enabled: Boolean): JsonObject = changes.withLock {
        customScript(id)
        withContext(NonCancellable) {
            val saved = scripts.setEnabled(id, enabled)
            val plan = hostResult<JsonObject>(HostApi.scriptToggle(saved, enabled, scripts.get(id)?.enabled))
            plan["error"]?.let { error(it.jsonPrimitive.content) }
            runtime.refreshFromStore()
            plan
        }
    }

    private fun customScript(id: String): LxStoredScript =
        requireNotNull(scripts.get(id)?.takeUnless { it.isBuiltin }) { "找不到自定义在线音源" }

    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {
        withContext(NonCancellable) { builtinUpdater.setEnabled(enabled) }
        builtinSettings()
    }
}
