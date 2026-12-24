package com.muses.player.download

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.HostOperation
import com.muses.player.core.scrape.sharedDispatch

import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.model.download.DownloadTarget
import kotlinx.serialization.json.*

/** 跨平台命令只在宿主读取正文。访问凭据和授权目录仍受平台权限约束。 */
class HostCommand(path: String, val body: JsonObject, verb: String? = null) {
    private val android = verb == null
    private val route = HostApi.Bridge.hostRoute(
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
    ): JsonObject = operation.sharedDispatch(
        onRuntime = online::runtimeState, onStageScript = online::stage,
        onRename = online::rename, onDelete = online::delete, onDeleteWithSongs = online::delete,
        onImport = online::confirmImport, onEnabled = online::setEnabled,
        onBuiltins = online::setBuiltins, onReadBuiltins = online::builtinSettings,
        onStoreRecommendations = store::store, onEditor = { store.configuration(includeKey = trusted) },
        onRecommendations = store::saveConfiguration, onReadRecommendations = { store.configuration() },
        onDownloadSnapshot = queue::snapshot,
        onDownloads = { action, id, value -> queue.act(action, id, value, authorize) },
        onDownloadSettings = { action, value ->
            queue.preferences(if (android) action else requireNotNull(action) { HostNotice.MissingAction.text }, value, authorize)
        },
    )
}
