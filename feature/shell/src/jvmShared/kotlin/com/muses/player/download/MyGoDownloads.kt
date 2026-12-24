package com.muses.player.download

import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.decodeWebDavSourcePaths
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.model.download.DownloadTarget
import java.io.File
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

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
        when (action) {
            null -> Unit
            "quality" -> {
                require(LxQuality.fromKey(value) != null) { "无效的下载音质" }
                settings.setDownloadPreferredQuality(value)
            }
            "target" -> {
                val target = resolveTarget(value)
                if (authorizeTarget(target)) manager.saveDefaultTarget(target)
            }
            "directory" -> {
                require(value.isEmpty() || File(value).isAbsolute) { "请选择有效的下载目录" }
                settings.setDownloadDeviceDirectory(value)
            }
            else -> error("未知的下载设置")
        }
        return buildJsonObject { }
    }

    // 授权前用当前音源校验完整路径，不能信任客户端传来的目录。
    private suspend fun resolveTarget(key: String): DownloadTarget {
        if (key == "DEVICE::") return DownloadTarget()
        for (source in manager.currentSources()) {
            val prefix = "${source.type.name}:${source.id}:"
            if (!key.startsWith(prefix)) continue
            val path = key.removePrefix(prefix)
            when (source.type) {
                SourceType.LOCAL -> if (path.isNotBlank() && path == source.path)
                    return DownloadTarget(DownloadTargetKind.LOCAL, source.id, path, source.name)
                SourceType.WEBDAV -> {
                    val dirs = decodeWebDavSourcePaths(source.path).ifEmpty { listOf("/") }
                    if (path in dirs) return DownloadTarget(DownloadTargetKind.WEBDAV, source.id, path,
                        if (dirs.size == 1) source.name else "${source.name} · $path")
                }
                else -> Unit
            }
        }
        error("保存位置已变更，请重新选择")
    }

    suspend fun taskArtwork(taskId: String): String? =
        manager.currentTasks().firstOrNull { it.id == taskId }?.track?.coverUri?.takeIf(::isOnlineArtwork)

    private fun isOnlineArtwork(uri: String?): Boolean =
        uri?.let { it.startsWith("https://") || it.startsWith("http://") } == true

    suspend fun pendingDuplicate(): JsonObject {
        val duplicate = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        val sources = manager.currentSources().associate { it.id to it.name }
        return buildJsonObject {
            put("id", duplicate.id)
            put("title", duplicate.song.title)
            put("quality", duplicate.quality)
            put("count", duplicate.existing.size)
            putJsonArray("versions") {
                for (old in duplicate.existing.take(5)) add(buildJsonObject {
                    put("extension", old.path.substringBefore('?').substringBefore('#').substringAfterLast('/').substringAfterLast('.', "").take(8))
                    put("audioQuality", old.audioQuality)
                    put("source", sources[old.sourceId])
                    put("sourceType", old.sourceType.name)
                })
            }
        }
    }

    suspend fun snapshot(): JsonObject {
        manager.awaitReady()
        val scheduled = manager.scheduledTaskIds()
        val pendingScrape = manager.pendingScrapeUploads.value
        val scheduledScrape = manager.scheduledScrapeUploadIds()
        val uploadingScrape = manager.uploadingScrapeId.value
        return buildJsonObject {
            putJsonArray("scheduledTaskIds") { scheduled.forEach { add(it) } }
            put("preparingFavorites", manager.preparingFavoriteDownloads.value)
            put("scrapeScheduled", scheduledScrape.isNotEmpty())
            put("scrapeUploading", uploadingScrape)
            putJsonArray("scrapeUploads") {
                for (task in pendingScrape) add(buildJsonObject {
                    put("id", task.id)
                    put("title", task.title)
                    put("error", task.error)
                    put("sourceId", task.sourceId)
                    put("queued", task.id in scheduledScrape)
                    put("uploading", task.id == uploadingScrape)
                })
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
                val target = resolveTarget(value)
                if (authorizeTarget(target)) {
                    check(manager.configureTask(taskId, target = target)) { "任务状态已变更，无法调整保存位置" }
                }
            }
            else -> error("未知的下载操作")
        }
        return buildJsonObject { put("message", message) }
    }
}
