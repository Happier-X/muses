package com.muses.player.download

import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.model.download.DownloadStatus
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

class MyGoDownloads(private val manager: DownloadManager, private val favorites: FavoriteSongsStore) {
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
