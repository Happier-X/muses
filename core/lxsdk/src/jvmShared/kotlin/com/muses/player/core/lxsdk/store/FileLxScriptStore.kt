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
) : LxScriptStore {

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
            if (cmd == "ids" || cmd == "update" || cmd == "list" && !installed) put("bundles", payload(bundles))
            args()
        }
        val response = GoMetadata.request(request.toString().encodeToByteArray()).decodeToString()
        val data = Json.parseToJsonElement(response).jsonObject
        return workflowJson.decodeFromJsonElement(data["value"] ?: error("音源脚本读写失败"))
    }

    override fun builtinIds(): Set<String> = call("ids")
    @Synchronized override fun list(): List<LxStoredScript> =
        call<List<LxStoredScript>>("list").also { installed = true }

    override fun get(id: String) = list().firstOrNull { it.id == id }
    override fun save(id: String, source: String, enabled: Boolean, sourceUrl: String?): LxStoredScript =
        call("save", id) {
            put("source", source)
            put("enabled", enabled)
            put("sourceUrl", sourceUrl)
        }

    override fun setEnabled(id: String, enabled: Boolean): Boolean = call("toggle", id) { put("enabled", enabled) }
    override fun delete(id: String): Boolean = call("delete", id)

    fun updateBuiltin(id: String, expectedSource: String, source: String, sourceUrl: String): Boolean =
        call("update", id) {
            put("expected", expectedSource)
            put("source", source)
            put("sourceUrl", sourceUrl)
        }
}
