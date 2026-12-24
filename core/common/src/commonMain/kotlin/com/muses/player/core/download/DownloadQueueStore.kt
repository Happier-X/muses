package com.muses.player.core.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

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
            )
            val edit = hostResult<FavoriteEdit?>(HostApi.queueFavorites(
                queue = payload(queue.map { it.brief() }),
                plan = payload(plan),
                favorites = payload(saved.map { Bookmark(it.track.brief(), it.liked) }),
                quality = prefs[stringPreferencesKey("download_quality")],
            )) ?: return@edit
            prefs[key] = json.encodeToString(edit.keep.map(queue::get) + edit.add.map {
                DownloadTask(it.id, saved[it.source].track, it.quality)
            })
            accepted = edit.accepted
        }
        return accepted
    }

    @kotlinx.serialization.Serializable
    private data class Commit(val message: String, val index: Int? = null)

    // 检查与替换在同一笔事务内完成，旧任务已被移除时不能再次加入。
    private suspend fun commit(task: DownloadTask, previous: String?): Commit {
        lateinit var plan: Commit
        update { tasks ->
            plan = hostResult(HostApi.downloadCommit(task.track.id, previous, payload(tasks.map { it.brief() })))
            when (val index = plan.index) {
                null -> tasks
                -1 -> tasks + task
                else -> tasks.toMutableList().apply { this[index] = task }
            }
        }
        return plan
    }

    suspend fun enqueue(task: DownloadTask) = commit(task, null).index != null
    suspend fun enqueueOrReplace(task: DownloadTask, previous: String?) = commit(task, previous).message

    /** 进程中断后保留任务；必须由用户手动继续，不自动开始待下载项。 */
    suspend fun recoverInterrupted() = transition("recover")
    suspend fun pause(id: String?) = transition("pause", id)

    suspend fun transition(
        cmd: String, id: String? = null, ids: () -> Set<String> = { emptySet() },
        expected: Map<String, String>? = null, target: DownloadTarget? = null, quality: String? = null,
    ): Set<String> {
        var accepted = emptySet<String>()
        update { tasks ->
            val patches = hostResult<Map<String, Patch>>(HostApi.queue(
                cmd = cmd,
                id = id,
                ids = payload(ids()),
                expected = payload(expected),
                quality = quality,
                queue = payload(tasks.map { it.brief() }),
                target = payload(target),
            ))
            accepted = patches.keys
            tasks.map { task ->
                val patch = patches[task.id] ?: return@map task
                task.copy(status = patch.status ?: task.status, target = patch.target ?: task.target,
                    quality = patch.quality ?: task.quality,
                    error = if (patch.clearError) null else patch.error ?: task.error)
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
private data class Patch(val status: DownloadStatus? = null, val error: String? = null,
    val target: DownloadTarget? = null, val quality: String? = null, val clearError: Boolean = false)

@kotlinx.serialization.Serializable
private data class Bookmark(val track: TrackKey, val liked: Boolean)
@kotlinx.serialization.Serializable
private data class Addition(val id: String, val source: Int, val quality: String)
@kotlinx.serialization.Serializable
private data class FavoriteEdit(val keep: List<Int>, val add: List<Addition>, val accepted: Map<String, String>)

@kotlinx.serialization.Serializable
private data class TrackKey(val id: String, val title: String, val artist: String?)

@kotlinx.serialization.Serializable
private data class QueueRow(
    val id: String, val status: DownloadStatus, val local: Boolean, val kind: String?, val track: TrackKey,
)

private fun com.muses.player.core.model.download.DownloadTrack.brief() = TrackKey(id, title, artist)
private fun DownloadTask.brief() = QueueRow(id, status, localAudioPath != null, target?.kind?.name, track.brief())
