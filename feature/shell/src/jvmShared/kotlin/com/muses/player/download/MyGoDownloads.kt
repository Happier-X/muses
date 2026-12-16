package com.muses.player.download

import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.model.download.DownloadTarget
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
            put("targetLabel", currentTarget?.label ?: "${target.label}（原目录不可用）")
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
    suspend fun snapshot(): JsonObject {
        val scheduled = manager.scheduledTaskIds()
        val tasks = manager.currentTasks()
        val duplicate = manager.libraryDuplicatePrompt.value
        val favoriteState = favorites.snapshot()
        return buildJsonObject {
            put("missingFavorites", favoriteState.missingOnlineSongs.size)
            put("preparingFavorites", manager.preparingFavoriteDownloads.value)
            putJsonArray("tasks") {
                for (task in tasks) add(buildJsonObject {
                    put("id", task.id)
                    put("title", task.track.title)
                    put("artist", task.track.artist)
                    put("status", task.status.name)
                    put("active", task.status.active || task.id in scheduled && task.status != DownloadStatus.COMPLETED)
                    val saving = task.status == DownloadStatus.SAVING || task.status == DownloadStatus.UPLOADING
                    put("bytes", if (saving) task.transferredBytes else task.downloadedBytes)
                    put("totalBytes", if (saving) task.transferTotalBytes else task.totalBytes)
                    put("error", task.error)
                    put("location", task.savedLocation)
                })
            }
            if (duplicate != null) putJsonObject("duplicate") {
                put("id", duplicate.id)
                put("message", duplicate.message(manager.availableSources.value.associate { it.id to it.name }))
            }
        }
    }

    suspend fun act(action: String, id: String?): JsonObject {
        when (action) {
            "start" -> {
                val scheduled = manager.scheduledTaskIds()
                val ids = manager.currentTasks().filter {
                    (id == null || id == it.id) && it.id !in scheduled &&
                        !it.status.active && it.status != DownloadStatus.COMPLETED
                }.mapTo(mutableSetOf()) { it.id }
                if (ids.isNotEmpty()) manager.startWithDefaultTarget(ids)
            }
            "pause" -> manager.pause(id).join()
            "favorites" -> manager.downloadFavorites(favorites).join()
            "confirm", "decline" -> manager.respondToLibraryDuplicate(requireNotNull(id), action == "confirm")
            else -> error("未知的下载操作")
        }
        return snapshot()
    }
}
