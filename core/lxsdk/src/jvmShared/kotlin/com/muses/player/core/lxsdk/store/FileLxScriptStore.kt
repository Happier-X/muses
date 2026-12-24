package com.muses.player.core.lxsdk.store

import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.scrape.*
import java.io.File
import kotlinx.serialization.json.*

class FileLxScriptStore(
    /**
     * 脚本目录供给。**必须懒求值**：Android 的 `PlatformDirs.appDataDir()` 依赖
     * `initPlatformDirs(context)` 先执行，若在构造时求值会在 Koin 解析链早期抛错
     * （实测崩溃：initPlatformDirs 未初始化就调用 appDataDir）。
     */
    private val rootDirProvider: () -> File = { File(PlatformDirs.appDataDir(), "lxscripts") },
    private val bundledScriptsProvider: () -> List<BundledLxScript> = { BundledLxScripts.load() },
) {

    /** 便捷构造：直接指定目录（测试/显式路径场景） */
    constructor(rootDir: File) : this(rootDirProvider = { rootDir }, bundledScriptsProvider = { emptyList() })

    private val rootDir: File by lazy(rootDirProvider)
    private val bundles by lazy { bundledScriptsProvider() }
    private var installed = false

    private inline fun <reified T> call(cmd: String, id: String = "", args: JsonObjectBuilder.() -> Unit = {}): T {
        val request = buildJsonObject {
            put("op", "scriptStore")
            put("directory", rootDir.absolutePath)
            put("cmd", cmd)
            put("id", id)
            if (cmd in listOf("ids", "update", "sync") || !installed && cmd in listOf("list", "active")) put("bundles", payload(bundles))
            args()
        }
        val response = GoMetadata.request(request.toString().encodeToByteArray()).decodeToString()
        val data = Json.parseToJsonElement(response).jsonObject
        return workflowJson.decodeFromJsonElement(data["value"] ?: error("音源脚本读写失败"))
    }

    @Synchronized fun active(includeBuiltins: Boolean): List<Pair<String, String>> =
        call<List<Map<String, String>>>("active") { put("includeBuiltins", includeBuiltins) }
            .also { installed = true }.map { it.getValue("id") to it.getValue("source") }

    fun applySync(body: JsonObject): JsonObject = call("sync") {
        put("baseline", body.getValue("baseline"))
        put("selection", body.getValue("selection"))
        body["scripts"]?.let { put("entries", it) }
        body["originalScripts"]?.let { put("original", it) }
    }

    fun builtinIds(): Set<String> = call("ids")
    @Synchronized fun list(): List<LxStoredScript> =
        call<List<LxStoredScript>>("list").also { installed = true }

    fun get(id: String) = list().firstOrNull { it.id == id }
    fun save(id: String, source: String, enabled: Boolean = true, sourceUrl: String? = null): LxStoredScript =
        call("save", id) {
            put("source", source)
            put("enabled", enabled)
            put("sourceUrl", sourceUrl)
        }

    fun setEnabled(id: String, enabled: Boolean): Boolean = call("toggle", id) { put("enabled", enabled) }
    fun delete(id: String): Boolean = call("delete", id)

    fun updateBuiltin(id: String, expectedSource: String, source: String, sourceUrl: String): Boolean =
        call("update", id) {
            put("expected", expectedSource)
            put("source", source)
            put("sourceUrl", sourceUrl)
        }
}
