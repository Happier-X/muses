package com.muses.player.core.download

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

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
            val saved = json.decodeFromString<List<FavoriteSelection>>(
                prefs[stringPreferencesKey("favorite_songs_v1")] ?: "[]"
            ).filter { it.liked }
            val indices = workflow<List<Int>?>("queue") {
                put("cmd", "favorites")
                put("queue", payload(queue.map { it.brief() }))
                put("plan", payload(plan))
                put("favorites", payload(saved.map { it.track.brief() }))
            } ?: return@edit
            val quality = prefs[stringPreferencesKey("download_quality")] ?: "320k"
            val additions = indices.map {
                DownloadTask(java.util.UUID.randomUUID().toString(), saved[it].track, quality)
            }
            val keep = queue.filterNot { it.id in plan.remove }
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
    suspend fun recoverInterrupted() = transition("recover")
    suspend fun pause(id: String?) = transition("pause", id)

    suspend fun transition(
        cmd: String, id: String? = null, ids: () -> Set<String> = { emptySet() },
        expected: Map<String, String>? = null, target: DownloadTarget? = null, quality: String? = null,
    ): Set<String> {
        var accepted = emptySet<String>()
        update { tasks ->
            val patches = workflow<Map<String, Patch>>("queue") {
                put("cmd", cmd)
                put("id", id)
                put("ids", payload(ids()))
                put("expected", payload(expected))
                put("quality", quality)
                put("queue", payload(tasks.map { it.brief() }))
            }
            accepted = patches.keys
            tasks.map { task ->
                val patch = patches[task.id] ?: return@map task
                when (cmd) {
                    "start" -> task.copy(target = task.target ?: target, error = null)
                    "configure" -> task.copy(target = target ?: task.target, quality = quality ?: task.quality)
                    else -> task.copy(status = requireNotNull(patch.status), error = patch.error ?: task.error)
                }
            }
        }
        return accepted
    }

}

@kotlinx.serialization.Serializable
data class FavoriteBatch(
    val queue: List<String>,
    val selected: Set<String>,
    val add: List<String>,
    val remove: Set<String>,
    val resume: Map<String, String>,
)

@kotlinx.serialization.Serializable
private data class Patch(val status: DownloadStatus? = null, val error: String? = null)

@kotlinx.serialization.Serializable
private data class TrackKey(val id: String, val title: String, val artist: String?)

@kotlinx.serialization.Serializable
private data class QueueRow(
    val id: String, val status: DownloadStatus, val active: Boolean, val local: Boolean,
    val webdav: Boolean, val track: TrackKey,
)

private fun com.muses.player.core.model.download.DownloadTrack.brief() = TrackKey(id, title, artist)
private fun DownloadTask.brief() = QueueRow(id, status, status.active, localAudioPath != null,
    target?.kind == com.muses.player.core.model.download.DownloadTargetKind.WEBDAV, track.brief())
