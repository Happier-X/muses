package com.muses.player.core.lxsdk.store
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lxsdk.http.LxHttpClient
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import java.io.File

/** Android 后台任务和桌面运行期间共享的每周音源更新器。 */
class BuiltinLxSourceUpdater(
    private val store: FileLxScriptStore,
    private val repository: LxScriptRepository,
    private val settings: SettingsRepository,
    private val http: LxHttpClient,
    private val stateFile: () -> File = { File(PlatformDirs.appDataDir(), "builtin-lx-update.json") },
    private val clock: () -> Long = System::currentTimeMillis,
    private val fetch: (suspend (String) -> String)? = null,
) {
    private val mutex = Mutex()
    private val _status = MutableStateFlow("每周自动检查更新")
    val status = _status.asStateFlow()

    companion object {
        const val WEEK_MS = 7L * 24 * 60 * 60 * 1_000
    }

    suspend fun setEnabled(enabled: Boolean) {
        settings.setBuiltinLxSourcesEnabled(enabled)
        repository.refreshFromStore()
    }

    suspend fun runPeriodicChecks() {
        settings.builtinLxSourcesEnabled.distinctUntilChanged().collectLatest { enabled ->
            repository.refreshFromStore()
            if (enabled) while (true) {
                checkIfDue()
                delay(60 * 60 * 1_000L)
            }
        }
    }

    /** 失败保留旧脚本，24 小时后重试；正常检查至少间隔七天。 */
    suspend fun checkIfDue(): Boolean = withContext(Dispatchers.IO) {
        mutex.withLock {
            if (!settings.builtinLxSourcesEnabled.first()) return@withLock true
            if (store.list().none { it.isBuiltin }) return@withLock true
            val file = stateFile()
            val previous = runCatching { Json.parseToJsonElement(file.readText()) }.getOrNull() ?: JsonNull
            val bundles by lazy { com.muses.player.core.scrape.payload(BundledLxScripts.load()) }
            var step = hostResult<JsonObject>(HostApi.sourceUpdateStep(JsonNull, clock(), previous, null, JsonNull, null))
            step["wait"]?.jsonPrimitive?.booleanOrNull?.let { return@withLock it }
            _status.value = step.getValue("status").jsonPrimitive.content
            while ("next" in step) {
                if (!settings.builtinLxSourcesEnabled.first()) return@withLock true
                val next = step.getValue("next").jsonPrimitive.content
                val url = step.getValue("url").jsonPrimitive.content
                var raw: String? = null
                val outcome = try {
                    if (next == "install") install(step.getValue("item").jsonObject, url)
                    else { raw = get(url); "received" }
                } catch (e: CancellationException) { throw e }
                catch (_: Exception) { "failed" }
                step = hostResult(HostApi.sourceUpdateStep(step, null, JsonNull, raw,
                    if (next == "candidate") bundles else JsonNull, outcome))
            }
            if (step.getValue("refresh").jsonPrimitive.boolean) repository.refreshFromStore()
            file.parentFile?.mkdirs()
            file.writeText(step.getValue("state").toString())
            _status.value = step.getValue("status").jsonPrimitive.content
            step.getValue("ok").jsonPrimitive.boolean
        }
    }

    private suspend fun install(item: JsonObject, url: String): String {
        val id = item.getValue("id").jsonPrimitive.content
        val current = store.get(id) ?: return "missing"
        val script = requireNotNull(item["script"]?.jsonPrimitive?.contentOrNull)
        if (script == current.source) return "unchanged"
        require(repository.validate(script).sources.isNotEmpty()) { "脚本未声明可用音源" }
        if (!settings.builtinLxSourcesEnabled.first()) return "missing"
        return if (store.updateBuiltin(id, current.source, script, url)) "updated" else "unchanged"
    }

    private suspend fun get(url: String): String = fetch?.invoke(url) ?: run {
        val response = Json.parseToJsonElement(http.requestResponseJson(url,
            """{"timeout":20000,"headers":{"User-Agent":"Muses","Accept":"application/vnd.github+json"}}""")).jsonObject
        require(response["statusCode"]?.jsonPrimitive?.intOrNull == 200) { "更新服务不可用" }
        response.getValue("body").jsonPrimitive.content
    }

    internal fun sanitize(id: String, source: String): String = requireNotNull(hostResult<String?>(HostApi.builtinSanitize(id = id, source = source))) { if (id == "builtin-xigua") "卡密通道配置已变化，保留旧版" else "音源需要卡密，保留旧版" }
}
