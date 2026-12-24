package com.muses.player.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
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
        val problem = hostResult<String>(HostApi.queueDownloadPreference(
            setting = action,
            value = value,
            absolute = action == "directory" && File(value).isAbsolute,
        ))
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
        return hostResult<DownloadTarget?>(HostApi.destinationTarget(key = key, sources = payload(sources))) ?: error("保存位置已变更，请重新选择")
    }

    fun pendingDuplicate(): JsonObject {
        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        return hostResult(HostApi.queueDuplicate(
            id = prompt.id,
            title = prompt.song.title,
            quality = prompt.quality,
            existing = payload(prompt.existing.map { it.id }),
        ))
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
        val plan = hostResult<JsonObject>(HostApi.downloadAction(action, id, value))
        fun field(name: String) = plan.getValue(name).jsonPrimitive.content
        plan["error"]?.let { error(it.jsonPrimitive.content) }
        when (field("operation")) {
            "duplicate" -> return pendingDuplicate()
            "startBatch" -> {
                val tasks = Json.decodeFromString<Map<String, String>>(field("batch"))
                manager.start(tasks.keys, manager.currentDefaultTarget(), tasks).join()
            }
            "retryScrapeBatch" -> manager.retryScrapeUploads(Json.decodeFromJsonElement<Set<String>>(plan.getValue("ids")))
            "pause" -> manager.pause(id).join()
            "exportScrapeUpload" -> manager.exportScrapeUploadFile(field("id"))
            "favoriteBatch" -> {
                val started = manager.startFavorites(Json.decodeFromString(field("batch")))
                return buildJsonObject { put("started", started) }
            }
            "respond" -> manager.respondToLibraryDuplicate(field("id"), plan.getValue("proceed").jsonPrimitive.boolean)
            "remove" -> manager.remove(field("id")).join()
            "export" -> manager.exportDownloadFile(field("id"))
            "configure" -> {
                val target = plan["target"]?.let { resolveTarget(it.jsonPrimitive.content) }
                if (target == null || authorizeTarget(target)) {
                    check(manager.configureTask(field("id"), target, plan["quality"]?.jsonPrimitive?.content)) { field("failure") }
                }
            }
            else -> error("未知的下载操作")
        }
        return buildJsonObject { }
    }

}
