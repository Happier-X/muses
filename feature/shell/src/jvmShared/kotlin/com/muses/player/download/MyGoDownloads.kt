package com.muses.player.download

import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.download.downloadTargetAvailable
import java.io.File
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

class MyGoDownloads(
    private val manager: DownloadManager,
    private val favorites: FavoriteSongsStore,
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
        val sources = manager.currentSources()
        val targets = downloadTargetOptions(sources)
        when (action) {
            null -> Unit
            "quality" -> {
                require(LxQuality.fromKey(value) != null) { "无效的下载音质" }
                settings.setDownloadPreferredQuality(value)
            }
            "target" -> {
                val target = targets.firstOrNull { it.clientKey() == value } ?: error("保存位置已变更，请重新选择")
                if (authorizeTarget(target)) manager.saveDefaultTarget(target)
            }
            "directory" -> {
                require(value.isEmpty() || File(value).isAbsolute) { "请选择有效的下载目录" }
                settings.setDownloadDeviceDirectory(value)
            }
            else -> error("未知的下载设置")
        }
        val target = manager.currentDefaultTarget()
        val currentTarget = targets.firstOrNull { it.clientKey() == target.clientKey() }
        val quality = settings.downloadPreferredQuality.first()
        val directory = settings.downloadDeviceDirectory.first()
        return buildJsonObject {
            put("quality", quality)
            put("directory", directory)
            put("target", currentTarget?.clientKey() ?: "")
            val targetLabel = currentTarget?.label ?: target.label
            put("targetLabel", targetLabel + if (downloadTargetAvailable(target, sources)) "" else "（音源已删除）")
            putJsonArray("qualities") {
                for (qualityOption in LxQuality.entries) add(buildJsonObject {
                    put("key", qualityOption.key)
                    put("label", qualityOption.label)
                })
            }
            putJsonArray("targets") {
                for (option in targets) add(buildJsonObject {
                    put("key", option.clientKey())
                    put("label", option.label)
                })
            }
        }
    }

    private fun DownloadTarget.clientKey(): String = "${kind.name}:${sourceId.orEmpty()}:$directory"
    suspend fun taskArtwork(taskId: String): String? =
        manager.currentTasks().firstOrNull { it.id == taskId }?.track?.coverUri?.takeIf(::isOnlineArtwork)

    private fun isOnlineArtwork(uri: String?): Boolean =
        uri?.let { it.startsWith("https://") || it.startsWith("http://") } == true

    suspend fun pendingDuplicate(): JsonObject {
        val duplicate = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        val sources = manager.currentSources().associate { it.id to it.name }
        return buildJsonObject {
            put("id", duplicate.id)
            put("message", duplicate.message(sources))
        }
    }

    suspend fun snapshot(message: String? = null): JsonObject {
        val scheduled = manager.scheduledTaskIds()
        val tasks = manager.currentTasks()
        val sources = manager.currentSources()
        val targetsByKey = downloadTargetOptions(sources).associateBy { it.clientKey() }
        val defaultTarget = manager.currentDefaultTarget()
        val duplicate = manager.libraryDuplicatePrompt.value
        val favoriteState = favorites.snapshot()
        val pendingScrape = manager.pendingScrapeUploads.value
        val scheduledScrape = manager.scheduledScrapeUploadIds()
        val uploadingScrape = manager.uploadingScrapeId.value
        return buildJsonObject {
            put("message", message)
            put("missingFavorites", favoriteState.missingOnlineSongs.size)
            put("preparingFavorites", manager.preparingFavoriteDownloads.value)
            put("scrapeScheduled", scheduledScrape.isNotEmpty())
            put("scrapeUploading", uploadingScrape)
            putJsonArray("scrapeUploads") {
                for (task in pendingScrape) add(buildJsonObject {
                    put("id", task.id)
                    put("title", task.title)
                    put("error", task.error)
                    put("source", sources.firstOrNull { it.id == task.sourceId }?.name ?: "原 WebDAV 音源不可用")
                    put("queued", task.id in scheduledScrape)
                    put("uploading", task.id == uploadingScrape)
                })
            }
            putJsonArray("tasks") {
                for (task in tasks) add(buildJsonObject {
                    put("id", task.id)
                    put("songId", task.track.id)
                    put("title", task.track.title)
                    put("artist", task.track.artist)
                    put("album", task.track.album)
                    if (isOnlineArtwork(task.track.coverUri)) put("coverId", "download:" + task.id)
                    put("status", task.status.name)
                    put("active", task.status.active || task.id in scheduled && task.status != DownloadStatus.COMPLETED)
                    val saving = task.status in listOf(DownloadStatus.SAVING, DownloadStatus.UPLOADING, DownloadStatus.PENDING_UPLOAD) ||
                        task.status == DownloadStatus.FAILED && (task.failureStage in listOf(DownloadStatus.SAVING, DownloadStatus.UPLOADING) ||
                            task.failureStage == null && task.transferTotalBytes != null)
                    val target = task.target ?: defaultTarget
                    val targetLabel = targetsByKey[target.clientKey()]?.label ?: target.label
                    put("targetLabel", targetLabel)
                    put("targetUnavailable", !downloadTargetAvailable(target, sources))
                    put("targetKey", task.target?.clientKey())
                    put("qualityKey", task.quality)
                    put("quality", LxQuality.fromKey(task.quality)?.label ?: task.quality)
                    put("requestedQuality", task.requestedQuality?.let { LxQuality.fromKey(it)?.label ?: it })
                    put("actualQuality", task.actualQualityLabel)
                    put("hasLocalAudio", task.localAudioPath != null)
                    put("qualityWarning", task.qualityWarning)
                    put("warnings", task.warnings.filter { it != task.qualityWarning }.distinct().joinToString("\n"))
                    val statusDetail = when {
                        task.skippedExisting -> "同名歌曲，已跳过"
                        task.status == DownloadStatus.UPLOADING -> task.transferMessage
                        task.status == DownloadStatus.FAILED && saving ->
                            if (target.kind == DownloadTargetKind.WEBDAV) "上传失败" else "保存失败"
                        else -> null
                    }
                    put("statusDetail", statusDetail)
                    put("bytes", if (saving) task.transferredBytes else task.downloadedBytes)
                    put("totalBytes", if (saving) task.transferTotalBytes else task.totalBytes)
                    put("error", task.error)
                    put("location", task.savedLocation)
                })
            }
            if (duplicate != null) putJsonObject("duplicate") {
                put("id", duplicate.id)
                put("message", duplicate.message(sources.associate { it.id to it.name }))
            }
        }
    }

    suspend fun act(
        action: String,
        id: String?,
        value: String = "",
        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject {
        var message: String? = null
        when (action) {
            "duplicate" -> return pendingDuplicate()
            "start" -> {
                val scheduled = manager.scheduledTaskIds()
                val ids = manager.currentTasks().filter {
                    (id == null || id == it.id) && it.id !in scheduled &&
                        !it.status.active && it.status != DownloadStatus.COMPLETED
                }.mapTo(mutableSetOf()) { it.id }
                if (ids.isNotEmpty()) manager.startWithDefaultTarget(ids)
            }
            "pause" -> manager.pause(id).join()
            "retryUploads" -> {
                val ids = manager.currentTasks().filter { it.status == DownloadStatus.PENDING_UPLOAD }.mapTo(mutableSetOf()) { it.id } -
                    manager.scheduledTaskIds()
                if (ids.isNotEmpty()) manager.startWithDefaultTarget(ids)
                manager.retryScrapeUploads(manager.pendingScrapeUploads.value.mapTo(mutableSetOf()) { it.id })
            }
            "retryScrapeUpload" -> manager.retryScrapeUploads(setOf(requireNotNull(id)))
            "exportScrapeUpload" -> {
                manager.exportScrapeUploadFile(requireNotNull(id))
                message = "已导出到设备下载目录，待补传任务仍保留"
            }
            "favorites" -> manager.downloadFavorites(favorites) { message = it }.join()
            "confirm", "decline" -> manager.respondToLibraryDuplicate(requireNotNull(id), action == "confirm")
            "remove" -> manager.remove(requireNotNull(id)).join()
            "export" -> {
                manager.exportDownloadFile(requireNotNull(id))
                message = "已导出到设备下载目录，待上传任务仍保留"
            }
            "quality" -> {
                val quality = requireNotNull(LxQuality.fromKey(value)) { "无效的下载音质" }
                check(manager.configureTask(requireNotNull(id), quality = quality.key)) { "任务状态已变更，无法调整音质" }
            }
            "target" -> {
                val taskId = requireNotNull(id)
                val target = downloadTargetOptions(manager.currentSources()).firstOrNull { it.clientKey() == value }
                    ?: error("保存位置已变更，请重新选择")
                if (authorizeTarget(target)) {
                    check(manager.configureTask(taskId, target = target)) { "任务状态已变更，无法调整保存位置" }
                }
            }
            else -> error("未知的下载操作")
        }
        return snapshot(message)
    }
}
