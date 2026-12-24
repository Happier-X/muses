package com.muses.player.core.download

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.data.repository.FavoriteSelection
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.model.download.DownloadTarget
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.first
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

/** 与曲库独立的持久队列；在线歌曲快照不会因进程退出而丢失。 */
class DownloadQueueStore(private val dataStore: DataStore<Preferences>) {
    private val key = stringPreferencesKey("download_queue_v1")
    private val targetKey = stringPreferencesKey("download_target_v1")
    private val json = Json { ignoreUnknownKeys = true }
    private fun decode(raw: String?): List<DownloadTask> = if (raw == null) emptyList() else json.decodeFromString(raw)
    val tasks = dataStore.data.map { decode(it[key]) }
    val defaultTarget = dataStore.data.map { prefs -> prefs[targetKey]?.let { json.decodeFromString<DownloadTarget>(it) } ?: DownloadTarget() }
    suspend fun setDefaultTarget(target: DownloadTarget) { dataStore.edit { it[targetKey] = json.encodeToString(target) } }
    suspend fun load() = tasks.first()

    suspend fun update(transform: (List<DownloadTask>) -> List<DownloadTask>) {
        dataStore.edit { it[key] = json.encodeToString(transform(decode(it[key]))) }
    }

    // 在同一笔事务内校验收藏及队列。只从本地收藏取歌曲快照，拒绝过期批次。
    suspend fun commitFavorites(plan: FavoriteBatch): Map<String, String>? {
        var accepted: Map<String, String>? = null
        dataStore.edit { prefs ->
            val queue = decode(prefs[key])
            if (queue.map { it.id } != plan.queue) return@edit
            val saved = json.decodeFromString<List<FavoriteSelection>>(prefs[stringPreferencesKey("favorite_songs_v1")] ?: "[]")
                .filter { it.liked }.associateBy { it.track.id }
            if (!saved.keys.containsAll(plan.selected) || !plan.selected.containsAll(plan.add)) return@edit
            val tasks = queue.associateBy { it.id }
            if (plan.remove.any { tasks[it]?.status != DownloadStatus.COMPLETED } ||
                plan.resume.any { (id, status) -> tasks[id]?.status?.name != status }) return@edit
            val selected = plan.selected.map { saved.getValue(it).track.toSong() }
            if ((plan.remove + plan.resume.keys).any { id ->
                    val song = tasks.getValue(id).track.toSong()
                    selected.none { com.muses.player.core.model.sameSong(it, song) }
                }) return@edit
            val quality = prefs[stringPreferencesKey("download_quality")] ?: "320k"
            val additions = plan.add.distinct().map {
                DownloadTask(java.util.UUID.randomUUID().toString(), saved.getValue(it).track, quality)
            }
            val keep = queue.filterNot { it.id in plan.remove }
            val addedIds = plan.add.toSet()
            if (keep.any { it.track.id in addedIds }) return@edit
            prefs[key] = json.encodeToString(keep + additions)
            accepted = plan.resume + additions.associate { it.id to it.status.name }
        }
        return accepted
    }

    suspend fun enqueue(task: DownloadTask): Boolean {
        var added = false
        update { existing ->
            if (existing.any { it.track.id == task.track.id }) existing
            else (existing + task).also { added = true }
        }
        return added
    }

    /** 进程中断后保留任务；必须由用户手动继续，不自动开始待下载项。 */
    suspend fun recoverInterrupted() = update { tasks -> tasks.map {
        if (it.status.active) it.copy(
            status = if (it.localAudioPath != null && it.target?.kind == com.muses.player.core.model.download.DownloadTargetKind.WEBDAV)
                DownloadStatus.PENDING_UPLOAD else DownloadStatus.PAUSED,
            error = if (it.localAudioPath != null) "本地文件已保留，点击继续" else "上次下载已中断，点击继续",
        ) else it
    } }
}

@kotlinx.serialization.Serializable
data class FavoriteBatch(
    val queue: List<String>,
    val selected: Set<String>,
    val add: List<String>,
    val remove: Set<String>,
    val resume: Map<String, String>,
)
