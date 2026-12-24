package com.muses.player.download

import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.decodeWebDavSourcePaths
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.download.DownloadTarget
import java.io.File
import kotlinx.serialization.json.Json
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

    fun pendingDuplicate(): JsonObject {
        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        return buildJsonObject {
            put("id", prompt.id)
            put("title", prompt.song.title)
            put("quality", prompt.quality)
            put("count", prompt.existing.size)
            putJsonArray("songIds") { prompt.existing.take(5).forEach { add(it.id) } }
        }
    }

    suspend fun snapshot(): JsonObject {
        manager.awaitReady()
        val scheduled = manager.scheduledTaskIds()
        val pendingScrape = manager.pendingScrapeUploads.value
        val uploadingScrape = manager.uploadingScrapeId.value
        return buildJsonObject {
            putJsonArray("scheduledTaskIds") { scheduled.forEach { add(it) } }
            put("preparingFavorites", manager.preparingFavoriteDownloads.value)
            putJsonArray("scheduledScrapeIds") { manager.scheduledScrapeUploadIds().forEach { add(it) } }
            put("scrapeUploading", uploadingScrape)
            putJsonArray("scrapeUploads") {
                for (task in pendingScrape) add(buildJsonObject {
                    put("id", task.id)
                    put("title", task.title)
                    put("error", task.error)
                    put("sourceId", task.sourceId)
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
            "startBatch" -> {
                val tasks = Json.decodeFromString<Map<String, String>>(value)
                manager.start(tasks.keys, manager.currentDefaultTarget(), tasks).join()
            }
            "retryScrapeBatch" -> manager.retryScrapeUploads(Json.decodeFromString<List<String>>(value).toSet())
            "pause" -> manager.pause(id).join()
            "retryScrapeUpload" -> manager.retryScrapeUploads(setOf(requireNotNull(id)))
            "exportScrapeUpload" -> manager.exportScrapeUploadFile(requireNotNull(id))
            "favorites" -> manager.downloadFavorites(favorites) { message = it }.join()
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
        return buildJsonObject { put("message", message) }
    }
}
