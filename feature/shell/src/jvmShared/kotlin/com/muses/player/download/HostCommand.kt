package com.muses.player.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.HostOperation

import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.model.download.DownloadTarget
import kotlinx.serialization.json.*

/** 跨平台命令只在宿主读取正文。访问凭据和授权目录仍受平台权限约束。 */
class HostCommand(path: String, val body: JsonObject, verb: String? = null) {
    private val android = verb == null
    private val route = HostApi.hostRoute(
        path = path,
        android = android,
        verb = verb,
        enabled = "enabled" in body,
        hasConfig = "baseUrl" in body,
        operation = (body["action"] as? JsonPrimitive)?.contentOrNull,
        cleanup = (body["cleanup"] as? JsonPrimitive)?.booleanOrNull,
    )
    val operation = HostOperation.read(route.command ?: error(requireNotNull(route.error)), body)

    suspend fun shared(
        online: LxSourceManager, queue: MyGoDownloads, store: RecommendationStorage,
        trusted: Boolean, authorize: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject = when (val op = operation) {
        is HostOperation.Runtime -> online.runtimeState(op.includeBuiltins)
        is HostOperation.StageScript -> online.stage(op.script, op.url, op.id)
        is HostOperation.Rename -> online.rename(op.id, op.name)
        is HostOperation.Delete -> online.delete(op.id)
        is HostOperation.DeleteWithSongs -> online.delete(op.id)
        is HostOperation.Import -> online.confirmImport(op.token, op.name)
        is HostOperation.Enabled -> online.setEnabled(op.id, op.enabled)
        is HostOperation.Builtins -> online.setBuiltins(op.enabled)
        HostOperation.ReadBuiltins -> online.builtinSettings()
        is HostOperation.StoreRecommendations -> store.store(op.previous, op.snapshot)
        HostOperation.Editor -> store.configuration(includeKey = trusted)
        is HostOperation.Recommendations -> store.saveConfiguration(op.baseUrl, op.model, op.apiKey, op.serviceName)
        HostOperation.ReadRecommendations -> store.configuration()
        HostOperation.DownloadSnapshot -> queue.snapshot()
        is HostOperation.Downloads -> queue.act(op.action, op.id, op.value, authorize)
        is HostOperation.DownloadSettings -> queue.preferences(
            if (android) op.action else requireNotNull(op.action) { "缺少参数 action" }, op.value, authorize)
        else -> error("不支持的宿主操作")
    }
}
