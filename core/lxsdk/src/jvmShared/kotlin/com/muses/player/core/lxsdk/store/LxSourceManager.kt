package com.muses.player.core.lxsdk.store

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.util.UUID
import kotlinx.coroutines.Dispatchers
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

    suspend fun list(): JsonObject {
        val stored = scripts.list()
        val names = sources.observeSources().first().associate { it.id to it.name }
        val builtinsEnabled = settings.builtinLxSourcesEnabled.first()
        val loaded = runtime.loadAll().associateBy { it.scriptId }
        return buildJsonObject {
            put("builtinsEnabled", builtinsEnabled)
            putJsonArray("scripts") {
                for (script in stored.filterNot { it.isBuiltin }) {
                    val runtimeScript = loaded[script.id]
                    add(buildJsonObject {
                        put("id", script.id)
                        put("name", names[script.id] ?: script.name)
                        put("author", script.meta.author)
                        put("version", script.meta.version)
                        put("description", script.meta.description)
                        put("enabled", script.enabled)
                        put("canUpdate", !script.sourceUrl.isNullOrBlank())
                        putJsonArray("platforms") { runtimeScript?.sources?.keys?.forEach { add(it) } }
                        if (script.enabled) runtimeScript?.loadError?.let { put("loadError", it) }
                    })
                }
            }
        }
    }

    suspend fun editDetails(id: String): JsonObject = changes.withLock {
        val script = customScript(id)
        val name = sources.getSource(id)?.name ?: script.name
        buildJsonObject {
            put("name", name)
            put("url", script.sourceUrl)
        }
    }

    suspend fun builtinSettings(): JsonObject {
        val enabled = settings.builtinLxSourcesEnabled.first()
        return buildJsonObject {
            put("enabled", enabled)
            put("status", builtinUpdater.status.value)
        }
    }

    suspend fun qualities(): JsonObject {
        val available = runtime.availableQualities()
        val preferred = PlaybackPreferences(settings).preferredQuality()
        return buildJsonObject {
            put("quality", preferred)
            putJsonArray("qualities") {
                for (quality in available) add(buildJsonObject {
                    put("key", quality.key)
                    put("label", quality.label)
                    put("highTier", quality.isHighTier)
                })
            }
        }
    }

    suspend fun validate(source: String): JsonObject = changes.withLock { stage(source) }

    suspend fun validateUrl(sourceUrl: String, replaceId: String? = null): JsonObject = changes.withLock {
        pending = null
        val previous = replaceId?.let { customScript(it) }
        val url = checkedUrl(sourceUrl)
        stage(downloadScript(url.toString()), sourceUrl = url.toString(), previous = previous)
    }

    suspend fun validateUpdate(id: String): JsonObject = changes.withLock {
        pending = null
        val current = customScript(id)
        val url = requireNotNull(current.sourceUrl) { "该脚本没有保存原始网址" }
        stage(downloadScript(url), sourceUrl = url, previous = current)
    }

    private suspend fun stage(source: String, sourceUrl: String? = null, previous: LxStoredScript? = null): JsonObject {
        pending = null
        val script = source.removePrefix("\uFEFF")
        require(script.isNotBlank()) { "脚本内容为空" }
        require(script.encodeToByteArray().size <= MAX_SCRIPT_BYTES) { "脚本超过 2 MiB" }
        val descriptor = runtime.validate(script)
        require(descriptor.sources.isNotEmpty()) { "脚本未声明可用的在线音源" }
        val name = previous?.let { sources.getSource(it.id)?.name ?: it.name }
            ?: descriptor.meta.name?.trim()?.takeIf { it.isNotEmpty() } ?: "自定义音源"
        val token = UUID.randomUUID().toString()
        pending = PendingImport(token, script, name, TimeSource.Monotonic.markNow() + 10.minutes, sourceUrl, previous)
        return buildJsonObject {
            put("token", token)
            put("name", name)
            put("author", descriptor.meta.author)
            put("version", descriptor.meta.version)
            put("unchanged", previous?.source == script)
            put("downloaded", sourceUrl != null)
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

    companion object {
        private const val MAX_SCRIPT_BYTES = 2 * 1024 * 1024

        private fun checkedUrl(value: String): URI {
            val uri = runCatching { URI(value.trim()) }.getOrNull()
            require(uri != null && uri.scheme?.lowercase() in listOf("http", "https") &&
                uri.host != null && uri.userInfo == null
            ) { "请输入有效的 HTTP 或 HTTPS 脚本网址" }
            return uri
        }

        private suspend fun downloadScript(value: String): String = withContext(Dispatchers.IO) {
            var url = checkedUrl(value)
            val deadline = TimeSource.Monotonic.markNow() + 1.minutes
            val checkTime = { check(deadline.hasNotPassedNow()) { "下载脚本超时" } }
            repeat(6) {
                checkTime()
                val connection = url.toURL().openConnection() as HttpURLConnection
                connection.instanceFollowRedirects = false
                connection.connectTimeout = 8_000
                connection.readTimeout = 8_000
                try {
                    val status = connection.responseCode
                    if (status in listOf(301, 302, 303, 307, 308)) {
                        val location = requireNotNull(connection.getHeaderField("Location")) { "网址重定向失败" }
                        url = checkedUrl(url.resolve(location).toString())
                    } else {
                        check(status in 200..299) { "下载脚本失败（HTTP $status）" }
                        return@withContext readScript(connection.inputStream, checkTime)
                    }
                } finally {
                    connection.disconnect()
                }
            }
            error("脚本网址重定向次数过多")
        }

        fun readScript(input: InputStream): String = readScript(input) {}

        private fun readScript(input: InputStream, checkTime: () -> Unit): String = input.use { stream ->
            val output = ByteArrayOutputStream()
            val buffer = ByteArray(8192)
            while (true) {
                checkTime()
                val count = stream.read(buffer)
                if (count < 0) break
                require(output.size() + count <= MAX_SCRIPT_BYTES) { "脚本超过 2 MiB" }
                output.write(buffer, 0, count)
            }
            output.toByteArray().decodeToString(throwOnInvalidSequence = true)
        }
    }
}
