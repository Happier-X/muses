package com.muses.player.core.appupdate

import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private val stableTag = Regex("v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)")

internal fun isNewerStableRelease(tag: String, installedVersion: String): Boolean {
    if (!stableTag.matches(tag)) return false
    val installed = installedVersion.removePrefix("v").substringBefore('+').removeSuffix("-miui")
    val base = installed.substringBefore('-')
    if (!stableTag.matches("v$base")) return false
    for ((latest, current) in tag.removePrefix("v").split('.').zip(base.split('.'))) {
        val order = latest.length.compareTo(current.length).takeIf { it != 0 } ?: latest.compareTo(current)
        if (order != 0) return order > 0
    }
    return '-' in installed
}

suspend fun myGoAppUpdate(
    version: String,
    check: Boolean,
    settings: SettingsRepository,
    startup: Boolean = false,
    directory: File,
    allowAutomatic: Boolean = true,
    assetNameForTag: (String) -> String,
): JsonObject {
    val auto = settings.autoUpdateEnabled.first()
    val release = if (check) {
        updateLog("检查正式版本，当前版本 $version")
        val latest = fetchOfficialRelease(version, assetNameForTag)
        require(latest != null && stableTag.matches(latest.tag)) { "检查更新失败，请稍后重试" }
        require(latest.url == "https://github.com/Happier-X/muses/releases/download/${latest.tag}/${latest.name}") { "安装包地址无效" }
        latest.takeIf { isNewerStableRelease(it.tag, version) }.also { MyGoUpdateDownload.release = it }
    } else MyGoUpdateDownload.release
    if (startup && auto && allowAutomatic && release?.hasUpdateDigest() == true && settings.autoUpdateEnabled.first()) {
        MyGoUpdateDownload.request("auto-download", release.tag, directory)
    }
    return buildJsonObject {
        put("version", version)
        put("autoUpdate", auto)
        put("background", startup && auto && allowAutomatic && release?.hasUpdateDigest() == true)
        if (release != null) {
            put("tag", release.tag)
            put("assetName", release.name)
            put("notes", release.notes)
            put("releasePage", "https://github.com/Happier-X/muses/releases/tag/${release.tag}")
            put("sizeBytes", release.sizeBytes)
            put("unverified", !release.hasUpdateDigest())
        }
    }
}

suspend fun myGoAutoUpdatePreference(settings: SettingsRepository, enabled: Boolean): JsonObject {
    settings.setAutoUpdateEnabled(enabled)
    if (!enabled) MyGoUpdateDownload.cancelAutomatic()
    return buildJsonObject { put("autoUpdate", enabled) }
}

suspend fun myGoAutomaticInstaller(settings: SettingsRepository, directory: File): JsonObject =
    if (settings.autoUpdateEnabled.first()) MyGoUpdateDownload.automaticInstaller(directory) else buildJsonObject {}

fun myGoUpdateDownload(action: String, tag: String, directory: File): JsonObject =
    MyGoUpdateDownload.request(action, tag, directory)

suspend fun installMyGoUpdate(tag: String, directory: File, launch: suspend (File) -> String): JsonObject =
    MyGoUpdateDownload.install(tag, directory, launch)
