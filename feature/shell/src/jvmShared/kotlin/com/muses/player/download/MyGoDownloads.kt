package com.muses.player.download

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTarget
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

class MyGoDownloads(
    private val manager: DownloadManager,
    private val settings: SettingsRepository,
) {
    suspend fun enqueue(song: Song): JsonObject {
        val message = manager.enqueueSong(song)
        return buildJsonObject { put("message", message) }
    }

    suspend fun preferences(
        action: String? = null,
        value: String = "",
        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject {
        val problem = workflow<String>("queue") {
            put("cmd", "downloadPreference")
            put("setting", action)
            put("value", value)
            put("qualities", payload(LxQuality.entries.map { it.key }))
            put("absolute", action == "directory" && File(value).isAbsolute)
        }
        require(problem.isEmpty()) { problem }
        when (action) {
            "quality" -> settings.setDownloadPreferredQuality(value)
            "directory" -> settings.setDownloadDeviceDirectory(value)
            "target" -> {
                val target = resolveTarget(value)
                if (authorizeTarget(target)) manager.saveDefaultTarget(target)
            }
        }
        return buildJsonObject { }
    }

    // 授权前用当前音源校验完整路径，不能信任客户端传来的目录。
    private suspend fun resolveTarget(key: String): DownloadTarget {
        val sources = manager.currentSources()
        return workflow<DownloadTarget?>("destination") {
            put("cmd", "target")
            put("key", key)
            put("sources", payload(sources))
        } ?: error("保存位置已变更，请重新选择")
    }

    fun pendingDuplicate(): JsonObject {
        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        return workflow("queue") {
            put("cmd", "duplicate")
            put("id", prompt.id)
            put("title", prompt.song.title)
            put("quality", prompt.quality)
            put("existing", payload(prompt.existing.map { it.id }))
        }
    }

    @kotlinx.serialization.Serializable
    private data class Upload(val id: String, val title: String, val error: String?, val sourceId: String)

    suspend fun snapshot(): JsonObject {
        manager.awaitReady()
        return buildJsonObject {
            put("scheduledTaskIds", payload(manager.scheduledTaskIds().toList()))
            put("scheduledScrapeIds", payload(manager.scheduledScrapeUploadIds().toList()))
            put("scrapeUploading", manager.uploadingScrapeId.value)
            put("scrapeUploads", payload(manager.pendingScrapeUploads.value.map {
                Upload(it.id, it.title, it.error, it.sourceId)
            }))
        }
    }

    suspend fun act(
        action: String,
        id: String?,
        value: String = "",
        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject {
        when (action) {
            "duplicate" -> return pendingDuplicate()
            "startBatch" -> {
                val tasks = Json.decodeFromString<Map<String, String>>(value)
                manager.start(tasks.keys, manager.currentDefaultTarget(), tasks).join()
            }
            "retryScrapeBatch" -> manager.retryScrapeUploads(Json.decodeFromString<List<String>>(value).toSet())
            "pause" -> manager.pause(id).join()
            "retryScrapeUpload" -> manager.retryScrapeUploads(setOf(requireNotNull(id)))
            "exportScrapeUpload" -> manager.exportScrapeUploadFile(requireNotNull(id))
            "favoriteBatch" -> {
                val started = manager.startFavorites(Json.decodeFromString(value))
                return buildJsonObject { put("started", started) }
            }
            "confirm", "decline" -> manager.respondToLibraryDuplicate(requireNotNull(id), action == "confirm")
            "remove" -> manager.remove(requireNotNull(id)).join()
            "export" -> manager.exportDownloadFile(requireNotNull(id))
            "quality" -> {
                val quality = requireNotNull(LxQuality.fromKey(value)) { "无效的下载音质" }
                check(manager.configureTask(requireNotNull(id), quality = quality.key)) { "任务状态已变更，无法调整音质" }
            }
            "target" -> {
                val taskId = requireNotNull(id)
                val target = resolveTarget(value)
                if (authorizeTarget(target)) {
                    check(manager.configureTask(taskId, target = target)) { "任务状态已变更，无法调整保存位置" }
                }
            }
            else -> error("未知的下载操作")
        }
        return buildJsonObject { }
    }
}
