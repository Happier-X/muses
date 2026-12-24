package com.muses.player.download

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTarget
import java.io.File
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
        val problem = HostApi.Library.queueDownloadPreference(
            setting = action,
            value = value,
            absolute = action == "directory" && File(value).isAbsolute,
        )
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
        return HostApi.Download.destinationTarget(key = key, sources = sources) ?: HostNotice.TargetChanged.fail()
    }

    fun pendingDuplicate(): JsonObject {
        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        return HostApi.Library.queueDuplicate(
            id = prompt.id,
            title = prompt.song.title,
            quality = prompt.quality,
            existing = prompt.existing.map { it.id },
        )
    }

    suspend fun snapshot(): JsonObject {
        manager.awaitReady()
        return HostApi.Download.downloadView(scheduled = manager.scheduledTaskIds(), retrying = manager.scheduledScrapeUploadIds(),
            active = manager.uploadingScrapeId.value, uploads = manager.pendingScrapeUploads.value.map {
                com.muses.player.core.scrape.UploadSummary(it.id, it.title, it.error, it.sourceId)
            })
    }

    suspend fun act(
        action: String,
        id: String?,
        value: String = "",
        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject {
        val plan = HostApi.Download.downloadAction(operation = action, id = id, value = value)
        plan.error?.let { error(it) }
        when (plan.operation) {
            "duplicate" -> return pendingDuplicate()
            "startBatch" -> manager.start(plan.tasks.keys, manager.currentDefaultTarget(), plan.tasks).join()
            "retryScrapeBatch" -> manager.retryScrapeUploads(plan.ids.toSet())
            "pause" -> manager.pause(id).join()
            "exportScrapeUpload" -> manager.exportScrapeUploadFile(plan.id)
            "favoriteBatch" -> {
                val started = manager.startFavorites(requireNotNull(plan.favorites))
                return buildJsonObject { put("started", started) }
            }
            "respond" -> manager.respondToLibraryDuplicate(plan.id, plan.proceed)
            "remove" -> manager.remove(plan.id).join()
            "export" -> manager.exportDownloadFile(plan.id)
            "configure" -> {
                val target = plan.target?.let { resolveTarget(it) }
                if (target == null || authorizeTarget(target)) {
                    check(manager.configureTask(plan.id, target, plan.quality)) { plan.failure }
                }
            }
            else -> HostNotice.DownloadAction.fail()
        }
        return buildJsonObject { }
    }

}
