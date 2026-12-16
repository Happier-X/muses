package com.muses.player.core.appupdate

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private val stableTag = Regex("v[0-9]+\\.[0-9]+\\.[0-9]+")

suspend fun myGoAppUpdate(
    version: String,
    check: Boolean,
    assetNameForTag: (String) -> String,
): JsonObject {
    val release = if (check) {
        val latest = fetchRelease(version, assetNameForTag)
        require(latest != null && stableTag.matches(latest.tag)) { "检查更新失败，请稍后重试" }
        val current = version.removePrefix("v").substringBefore('-')
        latest.takeIf { compareVersions(it.tag.removePrefix("v"), current) > 0 }
    } else null
    return buildJsonObject {
        put("version", version)
        if (release != null) {
            put("tag", release.tag)
            put("assetName", release.name)
            put("notes", release.notes.trim().take(600))
            put("releasePage", "https://github.com/Happier-X/muses/releases/tag/${release.tag}")
        }
    }
}
