package com.muses.player.core.lxsdk.store

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import java.io.ByteArrayOutputStream
import java.io.InputStream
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
) {
    private data class PendingImport(val token: String, val script: String, val name: String, val deadline: TimeMark)

    private val changes = Mutex()
    private var pending: PendingImport? = null

    suspend fun list(): JsonObject {
        val stored = scripts.list()
        val names = sources.observeSources().first().associate { it.id to it.name }
        val builtinsEnabled = settings.builtinLxSourcesEnabled.first()
        return buildJsonObject {
            put("builtinsEnabled", builtinsEnabled)
            putJsonArray("scripts") {
                for (script in stored.filterNot { it.isBuiltin }) add(buildJsonObject {
                    put("id", script.id)
                    put("name", names[script.id] ?: script.name)
                    put("author", script.meta.author)
                    put("version", script.meta.version)
                    put("enabled", script.enabled)
                })
            }
        }
    }

    suspend fun validate(source: String): JsonObject = changes.withLock {
        pending = null
        val script = source.removePrefix("\uFEFF")
        require(script.isNotBlank()) { "脚本内容为空" }
        require(script.encodeToByteArray().size <= MAX_SCRIPT_BYTES) { "脚本超过 2 MiB" }
        val descriptor = runtime.validate(script)
        require(descriptor.sources.isNotEmpty()) { "脚本未声明可用的在线音源" }
        val name = descriptor.meta.name?.trim()?.takeIf { it.isNotEmpty() } ?: "自定义音源"
        val token = UUID.randomUUID().toString()
        pending = PendingImport(token, script, name, TimeSource.Monotonic.markNow() + 10.minutes)
        buildJsonObject {
            put("token", token)
            put("name", name)
            put("author", descriptor.meta.author)
            put("version", descriptor.meta.version)
            putJsonArray("platforms") { descriptor.sources.keys.forEach { add(it) } }
        }
    }

    suspend fun confirmImport(token: String, displayName: String): JsonObject = changes.withLock {
        val staged = requireNotNull(pending?.takeIf { it.token == token && it.deadline.hasNotPassedNow() }) {
            "脚本校验已失效，请重新校验"
        }
        val name = displayName.trim().ifBlank { staged.name }
        val id = UUID.randomUUID().toString()
        val now = System.currentTimeMillis()
        withContext(NonCancellable) {
            scripts.save(id, staged.script)
            try {
                sources.upsert(Source(id, name, SourceType.ONLINE, path = id, createdAt = now, updatedAt = now))
            } catch (failure: Exception) {
                try {
                    scripts.delete(id)
                } catch (rollback: Exception) {
                    failure.addSuppressed(rollback)
                }
                throw failure
            }
            pending = null
            runtime.refreshFromStore()
        }
        buildJsonObject { put("message", "已导入「$name」") }
    }

    suspend fun setEnabled(id: String, enabled: Boolean): JsonObject = changes.withLock {
        val stored = scripts.get(id)
        require(stored != null && !stored.isBuiltin) { "找不到自定义在线音源" }
        withContext(NonCancellable) {
            check(scripts.setEnabled(id, enabled) && scripts.get(id)?.enabled == enabled) { "保存音源状态失败" }
            runtime.refreshFromStore()
        }
        buildJsonObject { put("message", if (enabled) "已启用在线音源" else "已停用在线音源") }
    }

    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {
        withContext(NonCancellable) {
            settings.setBuiltinLxSourcesEnabled(enabled)
            runtime.refreshFromStore()
        }
        buildJsonObject { put("message", if (enabled) "已启用内置音源" else "已关闭内置音源") }
    }

    companion object {
        private const val MAX_SCRIPT_BYTES = 2 * 1024 * 1024

        fun readScript(input: InputStream): String = input.use { stream ->
            val output = ByteArrayOutputStream()
            val buffer = ByteArray(8192)
            while (true) {
                val count = stream.read(buffer)
                if (count < 0) break
                require(output.size() + count <= MAX_SCRIPT_BYTES) { "脚本超过 2 MiB" }
                output.write(buffer, 0, count)
            }
            output.toByteArray().decodeToString(throwOnInvalidSequence = true)
        }
    }
}
