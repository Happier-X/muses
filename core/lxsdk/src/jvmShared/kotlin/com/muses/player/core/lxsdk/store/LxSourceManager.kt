package com.muses.player.core.lxsdk.store

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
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
import kotlin.time.Duration.Companion.minutes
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
        return buildJsonObject {
            putJsonArray("scripts") {
                for (script in loaded) add(buildJsonObject {
                    put("id", script.scriptId)
                    putJsonArray("platforms") { script.sources.keys.forEach { add(it) } }
                    putJsonArray("qualityKeys") {
                        for (source in script.sources.values) source.qualitys.forEach { add(it) }
                    }
                    put("loadError", script.loadError)
                })
            }
        }
    }

    suspend fun builtinSettings(): JsonObject {
        val enabled = settings.builtinLxSourcesEnabled.first()
        return buildJsonObject {
            put("enabled", enabled)
            put("status", builtinUpdater.status.value)
        }
    }

    suspend fun stage(script: String, sourceUrl: String?, replaceId: String?): JsonObject = changes.withLock {
        pending = null
        val previous = replaceId?.let { customScript(it) }
        require(script.isNotBlank()) { "脚本内容为空" }
        require(script.encodeToByteArray().size <= 2 * 1024 * 1024) { "脚本超过 2 MiB" }
        val descriptor = runtime.validate(script)
        require(descriptor.sources.isNotEmpty()) { "脚本未声明可用的在线音源" }
        val name = previous?.let { sources.getSource(it.id)?.name ?: it.name }
            ?: descriptor.meta.name?.trim()?.takeIf { it.isNotEmpty() } ?: "自定义音源"
        val token = UUID.randomUUID().toString()
        pending = PendingImport(token, script, name, TimeSource.Monotonic.markNow() + 10.minutes, sourceUrl, previous)
        buildJsonObject {
            put("token", token)
            put("name", name)
            putJsonArray("platforms") { descriptor.sources.keys.forEach { add(it) } }
        }
    }

    suspend fun confirmImport(token: String, displayName: String): JsonObject = changes.withLock {
        val staged = requireNotNull(pending?.takeIf { it.token == token && it.deadline.hasNotPassedNow() }) {
            "脚本校验已失效，请重新校验"
        }
        val name = displayName.trim().ifBlank { staged.name }
        val previous = staged.previous?.let {
            customScript(it.id).also { current ->
                require(current.source == it.source && current.sourceUrl == it.sourceUrl) {
                    "该脚本已发生变化，请重新检查更新"
                }
            }
        }
        val id = previous?.id ?: UUID.randomUUID().toString()
        val oldSource = previous?.let { sources.getSource(it.id) }
        require(oldSource == null || oldSource.type == SourceType.ONLINE) { "该音源无法更新" }
        val now = System.currentTimeMillis()
        val scriptChanged = previous == null || previous.source != staged.script || previous.sourceUrl != staged.sourceUrl
        withContext(NonCancellable) {
            try {
                if (scriptChanged) {
                    scripts.save(id, staged.script, enabled = previous?.enabled ?: true, sourceUrl = staged.sourceUrl)
                }
                sources.upsert(oldSource?.copy(name = name, updatedAt = now)
                    ?: Source(id, name, SourceType.ONLINE, path = id, createdAt = now, updatedAt = now))
            } catch (failure: Exception) {
                try {
                    if (previous == null) scripts.delete(id)
                    else if (scriptChanged) scripts.save(id, previous.source, previous.enabled, previous.sourceUrl)
                } catch (rollback: Exception) {
                    failure.addSuppressed(rollback)
                }
                throw failure
            }
            pending = null
            runtime.refreshFromStore()
        }
        buildJsonObject { put("message", if (previous == null) "已导入「$name」" else "已更新「$name」") }
    }

    suspend fun rename(id: String, displayName: String): JsonObject = changes.withLock {
        customScript(id)
        val name = displayName.trim()
        require(name.isNotEmpty()) { "请输入音源名称" }
        val source = sources.getSource(id)
        require(source == null || source.type == SourceType.ONLINE) { "该音源无法编辑" }
        val now = System.currentTimeMillis()
        sources.upsert(source?.copy(name = name, updatedAt = now)
            ?: Source(id, name, SourceType.ONLINE, path = id, createdAt = now, updatedAt = now))
        if (pending?.previous?.id == id) pending = null
        buildJsonObject { put("message", "已更新「$name」") }
    }

    suspend fun delete(id: String): JsonObject = changes.withLock {
        val script = customScript(id)
        val source = sources.getSource(id)?.takeIf { it.type == SourceType.ONLINE }
        withContext(NonCancellable) {
            if (source != null) sources.deleteById(id)
            try {
                check(scripts.delete(id) || scripts.get(id) == null) { "未能删除脚本文件" }
            } catch (failure: Exception) {
                if (source != null) {
                    try {
                        sources.upsert(source)
                    } catch (rollback: Exception) {
                        failure.addSuppressed(rollback)
                    }
                }
                throw failure
            }
            if (pending?.previous?.id == id) pending = null
            runtime.refreshFromStore()
        }
        buildJsonObject { put("message", "已删除「${source?.name ?: script.name}」") }
    }

    suspend fun setEnabled(id: String, enabled: Boolean): JsonObject = changes.withLock {
        customScript(id)
        withContext(NonCancellable) {
            check(scripts.setEnabled(id, enabled) && scripts.get(id)?.enabled == enabled) { "保存音源状态失败" }
            runtime.refreshFromStore()
        }
        buildJsonObject { put("message", if (enabled) "已启用在线音源" else "已停用在线音源") }
    }

    private fun customScript(id: String): LxStoredScript =
        requireNotNull(scripts.get(id)?.takeUnless { it.isBuiltin }) { "找不到自定义在线音源" }

    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {
        withContext(NonCancellable) { builtinUpdater.setEnabled(enabled) }
        builtinSettings()
    }
}
