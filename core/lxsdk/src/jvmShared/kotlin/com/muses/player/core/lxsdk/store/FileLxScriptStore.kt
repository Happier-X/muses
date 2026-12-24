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

    private val directory get() = rootDir.absolutePath
    private fun initialBundles() = if (installed) null else bundles

    @Synchronized fun active(includeBuiltins: Boolean) =
        NativeApi.scriptsActive(directory = directory, bundles = initialBundles(), includeBuiltins = includeBuiltins)
            .also { installed = true }.map { it.getValue("id") to it.getValue("source") }

    fun applySync(body: JsonObject) = NativeApi.scriptsSync(directory = directory, bundles = bundles,
        baseline = body.getValue("baseline"), selection = body.getValue("selection"), entries = body["scripts"], original = body["originalScripts"])

    fun builtinIds() = NativeApi.scriptsIds(directory = directory, bundles = bundles)
    @Synchronized fun list() = NativeApi.scriptsList(directory = directory, bundles = initialBundles()).also { installed = true }
    fun get(id: String) = list().firstOrNull { it.id == id }
    fun save(id: String, source: String, enabled: Boolean = true, sourceUrl: String? = null) =
        NativeApi.scriptsSave(directory = directory, id = id, source = source, enabled = enabled, sourceUrl = sourceUrl)

    fun setEnabled(id: String, enabled: Boolean) = NativeApi.scriptsToggle(directory = directory, id = id, enabled = enabled)
    fun delete(id: String) = NativeApi.scriptsDelete(directory = directory, id = id)
    fun updateBuiltin(id: String, expectedSource: String, source: String, sourceUrl: String) =
        NativeApi.scriptsUpdate(directory = directory, bundles = bundles, id = id, expected = expectedSource, source = source, sourceUrl = sourceUrl)
}
