package com.muses.player.core.appupdate

import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import java.time.LocalDate
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private val stableTag = Regex("v[0-9]+\\.[0-9]+\\.[0-9]+")
private val startupCheck = Mutex()

suspend fun myGoAppUpdate(
    version: String,
    check: Boolean,
    startupSettings: SettingsRepository? = null,
    assetNameForTag: (String) -> String,
): JsonObject {
    val shouldCheck = check && (startupSettings == null || startupCheck.withLock {
        val today = LocalDate.now().toEpochDay()
        if (startupSettings.lastUpdateCheckDay.first() == today) return@withLock false
        startupSettings.setLastUpdateCheckDay(today)
        true
    })
    val release = if (shouldCheck) {
        val latest = fetchRelease(version, assetNameForTag)
        require(latest != null && stableTag.matches(latest.tag)) { "检查更新失败，请稍后重试" }
        val current = version.removePrefix("v").substringBefore('-')
        latest.takeIf { compareVersions(it.tag.removePrefix("v"), current) > 0 }.also { MyGoUpdateDownload.release = it }
    } else null
    return buildJsonObject {
        put("version", version)
        if (release != null) {
            put("tag", release.tag)
            put("assetName", release.name)
            put("notes", release.notes.trim().take(600))
            put("releasePage", "https://github.com/Happier-X/muses/releases/tag/${release.tag}")
            put("sizeBytes", release.sizeBytes)
        }
    }
}

fun myGoUpdateDownload(action: String, tag: String, directory: File): JsonObject =
    MyGoUpdateDownload.request(action, tag, directory)

suspend fun installMyGoUpdate(tag: String, directory: File, launch: suspend (File) -> String): JsonObject =
    MyGoUpdateDownload.install(tag, directory, launch)
