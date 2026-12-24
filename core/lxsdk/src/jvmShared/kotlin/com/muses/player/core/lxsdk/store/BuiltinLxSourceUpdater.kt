package com.muses.player.core.lxsdk.store

import com.muses.player.core.scrape.workflow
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
        private const val API = "https://api.github.com/repos/guoyue2010/lxmusic-/contents"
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
            val now = clock()
            val begin = workflow<JsonObject>("sourceUpdate") {
                put("cmd", "begin")
                put("now", now)
                put("previous", runCatching { Json.parseToJsonElement(stateFile().readText()) }.getOrNull() ?: JsonNull)
            }
            begin["wait"]?.jsonPrimitive?.booleanOrNull?.let { return@withLock it }
            _status.value = begin.getValue("status").jsonPrimitive.content
            var version: String? = null
            var updated = 0
            var matched = 0
            var failed = false
            val complete = try {
                val root = get(API)
                version = requireNotNull(workflow<String?>("sourceUpdate") {
                    put("cmd", "directory")
                    put("raw", root)
                })
                val listing = get("$API/$version")
                val scripts = workflow<List<String>>("sourceUpdate") {
                    put("cmd", "scripts")
                    put("raw", listing)
                }
                val bundles = com.muses.player.core.scrape.payload(BundledLxScripts.load())
                for (url in scripts) {
                    if (!settings.builtinLxSourcesEnabled.first()) return@withLock true
                    try {
                        val raw = get(url)
                        val candidate = requireNotNull(workflow<JsonObject?>("sourceUpdate") {
                            put("cmd", "candidate")
                            put("raw", raw)
                            put("bundled", bundles)
                        })
                        val id = candidate["id"]?.jsonPrimitive?.content ?: continue
                        val current = store.get(id) ?: continue
                        matched++
                        val script = requireNotNull(candidate["script"]?.jsonPrimitive?.contentOrNull)
                        if (script == current.source) continue
                        require(repository.validate(script).sources.isNotEmpty()) { "脚本未声明可用音源" }
                        if (!settings.builtinLxSourcesEnabled.first()) return@withLock true
                        if (store.updateBuiltin(id, current.source, script, url)) updated++
                    } catch (e: CancellationException) { throw e }
                    catch (_: Exception) { failed = true }
                }
                if (matched > 0) repository.refreshFromStore()
                true
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) { false }
            val result = workflow<JsonObject>("sourceUpdate") {
                put("cmd", "finish")
                put("version", version)
                put("now", now)
                put("success", begin.getValue("success"))
                put("matched", matched)
                put("updated", updated)
                put("failed", failed)
                put("complete", complete)
            }
            val file = stateFile()
            file.parentFile?.mkdirs()
            file.writeText(result.getValue("state").toString())
            _status.value = result.getValue("status").jsonPrimitive.content
            result.getValue("ok").jsonPrimitive.boolean
        }
    }

    private suspend fun get(url: String): String = fetch?.invoke(url) ?: run {
        val response = Json.parseToJsonElement(http.requestResponseJson(url,
            """{"timeout":20000,"headers":{"User-Agent":"Muses","Accept":"application/vnd.github+json"}}""")).jsonObject
        require(response["statusCode"]?.jsonPrimitive?.intOrNull == 200) { "更新服务不可用" }
        response.getValue("body").jsonPrimitive.content
    }

    internal fun sanitize(id: String, source: String): String = requireNotNull(workflow<String?>("builtin") {
        put("cmd", "sanitize")
        put("id", id)
        put("source", source)
    }) { if (id == "builtin-xigua") "卡密通道配置已变化，保留旧版" else "音源需要卡密，保留旧版" }
}
