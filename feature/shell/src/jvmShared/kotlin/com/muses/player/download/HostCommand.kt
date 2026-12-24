package com.muses.player.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.model.download.DownloadTarget
import kotlinx.serialization.json.*

/** 跨平台命令只在宿主读取正文。访问凭据和授权目录仍受平台权限约束。 */
class HostCommand(path: String, val body: JsonObject, verb: String? = null) {
    private val android = verb == null
    fun text(key: String) = body[key]?.jsonPrimitive?.contentOrNull
    fun required(key: String) = requireNotNull(text(key)) { "缺少参数 $key" }
    fun flag(key: String) = body[key]?.jsonPrimitive?.booleanOrNull
    val name = hostResult<JsonObject>(HostApi.hostRoute(
        path = path,
        android = android,
        verb = verb,
        enabled = "enabled" in body,
        hasConfig = "baseUrl" in body,
        operation = (body["action"] as? JsonPrimitive)?.contentOrNull,
        cleanup = (body["cleanup"] as? JsonPrimitive)?.booleanOrNull,
    )).let { it["command"]?.jsonPrimitive?.content ?: error(it.getValue("error").jsonPrimitive.content) }

    fun pageIds() = body["pageIds"]?.jsonArray.orEmpty().map { it.jsonPrimitive.content }

    suspend fun sources(online: LxSourceManager): JsonObject = when (name) {
        "runtime" -> online.runtimeState(flag("includeBuiltins") == true)
        "stageScript" -> online.stage(required("script"), text("url")?.takeIf(String::isNotBlank), text("id")?.takeIf(String::isNotBlank))
        "rename" -> online.rename(required("id"), required("name"))
        "delete", "deleteWithSongs" -> online.delete(required("id"))
        "import" -> online.confirmImport(required("token"), text("name").orEmpty())
        "enabled" -> online.setEnabled(required("id"), requireNotNull(flag("enabled")) { "无效的开关状态" })
        "builtins" -> online.setBuiltins(requireNotNull(flag("enabled")) { "无效的开关状态" })
        "readBuiltins" -> online.builtinSettings()
        else -> error("未知的在线音源操作")
    }

    suspend fun recommendations(store: RecommendationStorage, trusted: Boolean): JsonObject = when (name) {
        "storeRecommendations" -> store.store(required("previous"), required("snapshot"))
        "editor" -> store.configuration(includeKey = trusted)
        "recommendations" -> store.saveConfiguration(text("baseUrl").orEmpty(), text("model").orEmpty(),
            text("apiKey").orEmpty(), text("serviceName"))
        "readRecommendations" -> store.configuration()
        else -> error("未知的推荐操作")
    }

    suspend fun downloads(queue: MyGoDownloads, authorize: suspend (DownloadTarget) -> Boolean = { true }): JsonObject =
        when (name) {
            "downloadSnapshot" -> queue.snapshot()
            "downloads" -> queue.act(required("action"), text("id")?.takeIf(String::isNotBlank), text("value").orEmpty(), authorize)
            "downloadSettings" -> queue.preferences(if (android) text("action")?.takeIf(String::isNotBlank) else required("action"),
                text("value").orEmpty(), authorize)
            else -> error("未知的下载操作")
        }
}
