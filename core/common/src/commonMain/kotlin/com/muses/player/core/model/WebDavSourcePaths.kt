package com.muses.player.core.model

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive

private const val WEB_DAV_PATHS_PREFIX = "muses:webdav-paths:v1:"

/** 兼容旧版单目录字段，以带版本前缀的 JSON 数组保存同账号下的多个目录。 */
fun encodeWebDavSourcePaths(paths: List<String>): String? {
    val normalized = paths.map(String::trim).filter(String::isNotEmpty).distinct()
    if (normalized.isEmpty()) return null
    if (normalized.size == 1) return normalized.single()
    val json = buildJsonArray { normalized.forEach { add(JsonPrimitive(it)) } }
    return WEB_DAV_PATHS_PREFIX + Json.encodeToString(JsonElement.serializer(), json)
}

/** 旧数据仍按单目录读取；遇到无效的多目录载荷时安全退回单目录。 */
fun decodeWebDavSourcePaths(path: String?): List<String> {
    if (path.isNullOrBlank()) return emptyList()
    if (!path.startsWith(WEB_DAV_PATHS_PREFIX)) return listOf(path)
    return runCatching {
        Json.parseToJsonElement(path.removePrefix(WEB_DAV_PATHS_PREFIX))
            .jsonArray
            .map { it.jsonPrimitive.content }
            .filter(String::isNotBlank)
    }.getOrElse { listOf(path) }
}

/** webdav.ts normalizeWebDavPath：保证前导斜杠、折叠连续斜杠、去尾斜杠 */
fun normalizeWebDavPath(path: String): String {
    var normalized = path.trim()
    if (!normalized.startsWith("/")) {
        normalized = "/$normalized"
    }
    normalized = normalized.replace(Regex("/+"), "/")
    if (normalized.length > 1 && normalized.endsWith("/")) {
        return normalized.dropLast(1)
    }
    return normalized
}

/** webdav.ts encodePath：逐段 encodeURIComponent 后以 / 连接 */
private fun encodeWebDavPath(path: String): String {
    val normalized = normalizeWebDavPath(path)
    if (normalized == "/") return "/"
    return "/" + normalized.split("/")
        .filter { it.isNotEmpty() }
        // 复用 S1 的 urlEncode（charset 名重载，规避 minSdk 26 下 API 33 限制）
        .joinToString("/") { segment ->
            com.muses.player.core.scrape.text.provider.urlEncode(segment)
        }
}

/** webdav.ts buildWebDavUrl：serverUrl 去尾斜杠 + 编码后路径 */
fun buildWebDavUrl(serverUrl: String, path: String): String =
    serverUrl.trim().trimEnd('/') + encodeWebDavPath(path)
