package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 由 Go 的补丁类型决定可写列。丢弃错误和不更新错误是两个不同操作。
func renderQueue() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.core.download

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import com.muses.player.core.data.repository.*
import com.muses.player.core.model.download.*
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.NativeApi
import java.io.File
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.DecodeSequenceMode
import kotlinx.serialization.json.decodeToSequence

private suspend fun <R> queueTransaction(store: DataStore<Preferences>, read: (Preferences) -> R): R {
    var result: Result<R>? = null
    store.edit { result = Result.success(read(it)) }
    return checkNotNull(result).getOrThrow()
}

object DownloadAudioFiles {
    fun embedRemote(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, urls: List<String>) =
        com.muses.player.core.scrape.NativeApi.embedRemoteTags(id, name, changes, urls)
    fun embed(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, cover: ByteArray?): String? {
        if (cover != null && cover.size > 8 * 1024 * 1024) return null
        return com.muses.player.core.scrape.NativeApi.embedDownloadTags(id, name, changes, cover?.let { java.util.Base64.getEncoder().encodeToString(it) })
    }
    fun inspect(id: String, name: String) = com.muses.player.core.scrape.NativeApi.inspectDownload(id, name)
}

// 仅在宿主测试或尚未迁移的旧设置中使用偏好队列。
class DownloadScheduler internal constructor(private val file: File?) {
    private val session = java.util.UUID.randomUUID().toString()
    private fun send(event: String, id: String? = null, ids: List<String> = emptyList(), uploading: Boolean = false,
        running: Boolean = false, rows: List<DownloadTask> = emptyList()) =
        if (file != null) NativeApi.scheduleQueue(session, event, id, ids, uploading) else HostApi.Download.queueSchedule(
            session, event, id, ids, running, uploading, rows.map { it.id }, rows.map { it.status })

    internal fun dispatch(request: QueueTransition) = NativeApi.dispatchDownloadQueue(session, request)
    fun open() { send("open") }
    fun reset() { send("reset") }
    fun scheduled() = send("snapshot").scheduled.toSet()
    fun add(ids: Set<String>, running: Boolean) = send("add", ids = ids.toList(), running = running).launch
    fun pause(id: String?) = send("pause", id).cancel
    fun begun(id: String) { send("begun", id) }
    suspend fun snapshot(store: DownloadQueueStore) = if (file == null) store.load() else emptyList()
    @OptIn(kotlinx.serialization.ExperimentalSerializationApi::class)
    fun next(rows: List<DownloadTask>, uploading: Boolean): QueueScheduleStep {
        val step = send("next", uploading = uploading, rows = rows)
        val id = step.fileId ?: return step
        val task = if (file == null) rows.first { it.id == id } else file.inputStream().use { input ->
            Json.decodeToSequence<DownloadTask>(input, DecodeSequenceMode.ARRAY_WRAPPED).first { it.id == id }
        }
        return step.copy(task = task)
    }
}

private fun List<DownloadTask>.summaryRows() = map {
    QueueRow(it.id, it.status, it.localAudioPath != null, it.target?.kind?.name, it.track.trackKey())
}

internal fun List<FavoriteSelection>.bookmarks() = map { QueueBookmark(it.track.trackKey(), it.liked) }

`)
	for _, patch := range []reflect.Type{reflect.TypeFor[contract.QueuePatch](), reflect.TypeFor[contract.TransferPatch]()} {
		fmt.Fprintf(&b, "private fun %s.merge(row: DownloadTask) = row.copy(\n", patch.Name())
		for f := range patch.Fields() {
			if f.Type.Kind() != reflect.Pointer {
				continue
			}
			k := strings.Split(f.Tag.Get("json"), ",")[0]
			if _, ok := reflect.TypeFor[contract.DownloadTask]().FieldByName(f.Name); !ok {
				panic(f.Name)
			}
			prefix := ""
			if _, ok := patch.FieldByName("Clear" + f.Name); ok {
				prefix = "if (clear" + f.Name + ") null else "
			}
			fmt.Fprintf(&b, "    %s = %s%s ?: row.%s,\n", k, prefix, k, k)
		}
		b.WriteString(")\n\n")
	}
	b.WriteString(`class DownloadQueueStore(private val dataStore: DataStore<Preferences>, private val file: File? = null,
    val audioFiles: DownloadAudioFiles? = null) {
    val scheduler = DownloadScheduler(file)
    private val queue = SavedData.downloads
    private val revision = MutableStateFlow(0L)
    private val lock = Mutex()
    private val progress = MutableStateFlow(0L)
    val tasks = if (file == null) queue.observe(dataStore) else combine(revision, progress) { _, _ -> load() }
    // 进度变化不影响前台通知的标题及阶段。
    val activeDownload = revision.map { com.muses.player.core.scrape.hostOptional { NativeApi.queueNotification() } }
    val defaultTarget = SavedData.target.observe(dataStore)
    suspend fun setDefaultTarget(target: DownloadTarget) = SavedData.target.save(dataStore, target)
    // 直接从原始存储读取投影，避免恢复全部歌词、在线引用和传输详情。
    private val lookupJson = Json { ignoreUnknownKeys = true }
    suspend fun lookup(id: String, byTrack: Boolean = false): DownloadLookup? {
        if (file != null) return NativeApi.queueLookup(id, byTrack)
        val raw = dataStore.data.first()[queue.key] ?: return null
        return lookupJson.decodeFromString<List<DownloadLookup>>(raw).firstOrNull {
            (if (byTrack) it.track.id else it.id) == id
        }
    }
    suspend fun load(): List<DownloadTask> {
        val raw = file?.takeIf { it.exists() }?.readText() ?: return queue.load(dataStore)
        return Json.decodeFromString(raw)
    }

    // 超过单次回调上限时才整表提交。Go 持锁检查版本、校验临时文件并替换。
    private fun commitSnapshot(file: File, previous: String?, next: String) {
        val revision = previous?.let {
            java.security.MessageDigest.getInstance("SHA-256").digest(it.encodeToByteArray()).joinToString("") { b -> "%02x".format(b) }
        }
        val staged = File.createTempFile(".muses-queue-", ".tmp", file.parentFile)
        try {
            staged.writeText(next)
            check(NativeApi.commitQueue(staged.name, revision))
        } finally { staged.delete() }
    }

    private suspend fun <R> transact(plan: (Preferences, List<DownloadTask>) -> Pair<List<DownloadTask>?, R>): R {
        val backend = file ?: return queue.transact(dataStore, plan)
        return lock.withLock {
            // 收藏和默认音质仍在同一偏好事务中核对，队列单独提交。
            var changed = false
            val result = queueTransaction(dataStore) { prefs ->
                val raw = if (backend.exists()) backend.readText() else null
                val rows = if (raw == null) queue.read(prefs) else Json.decodeFromString<List<DownloadTask>>(raw)
                val (next, value) = plan(prefs, rows)
                if (next != null && next != rows) {
                    commitSnapshot(backend, raw, Json.encodeToString(next))
                    changed = true
                }
                value
            }
            if (changed) revision.value++
            result
        }
    }

    suspend fun update(transform: (List<DownloadTask>) -> List<DownloadTask>) =
        transact { _, rows -> transform(rows) to Unit }

    suspend fun saveProgress(id: String, patch: TransferPatch) {
        if (file != null) {
            lock.withLock { if (NativeApi.queueProgress(id, patch)) progress.value++ }
            return
        }
        transact { _, rows ->
            val index = rows.indexOfFirst { it.id == id && it.status == patch.phase }
            if (index < 0) return@transact null to Unit
            val next = patch.merge(rows[index])
            if (next == rows[index]) null to Unit else rows.toMutableList().apply { set(index, next) } to Unit
        }
    }

    suspend fun execute(id: String, binding: String, embedded: String?, arguments: () -> kotlinx.serialization.json.JsonObject) {
        val args = arguments()
        if (file != null) lock.withLock {
            NativeApi.queueExecution(id, binding, args, embedded)?.let { changed ->
                if (changed) revision.value++
                return
            }
        }
        transact { _, rows ->
            val index = rows.indexOfFirst { it.id == id }
            if (index < 0) return@transact null to Unit
            val row = rows[index]
            val change = HostApi.Download.downloadStep(binding, args, row.copy(track = row.track.copy(lyrics = null), localLyrics = null))
                ?: return@transact null to Unit
            val lyrics = when {
                change.useEmbedded -> embedded
                change.clearLyrics -> null
                else -> row.localLyrics
            }
            rows.toMutableList().apply { set(index, change.task.copy(track = row.track, localLyrics = lyrics)) } to Unit
        }
    }

    suspend fun commitFavorites(plan: FavoriteBatch): Map<String, String>? {
        if (file != null) lock.withLock {
            val result = queueTransaction(dataStore) { prefs ->
                val saved = SavedData.favorites.read(prefs).filter { it.liked && it.track.id in plan.selected }
                NativeApi.commitQueueFavorites(plan, saved, prefs[SavedData.quality])
            }
            if (result != null) {
                if (result.changed) revision.value++
                return result.accepted
            }
        }
        return commitFavoriteSnapshot(plan)
    }

    private suspend fun commitFavoriteSnapshot(plan: FavoriteBatch): Map<String, String>? = transact { prefs, rows ->
        val saved = SavedData.favorites.read(prefs)
        val edit = HostApi.Library.queueFavorites(rows.summaryRows(), plan, saved.bookmarks(), prefs[SavedData.quality])
        if (edit == null) null to null else {
            val extra = edit.add.map { DownloadTask(it.id, saved[it.source].track, it.quality) }
            (edit.keep.map(rows::get) + extra) to edit.accepted
        }
    }

    suspend fun remove(id: String) {
        if (file != null) lock.withLock {
            NativeApi.removeQueueTask(id)?.let { changed ->
                if (changed) revision.value++
                return
            }
        }
        update { rows -> rows.filterNot { it.id == id } }
    }

    private suspend fun commit(task: DownloadTask, previous: String?): DownloadCommit {
        if (file != null) lock.withLock {
            NativeApi.insertQueueTask(task, previous)?.let { edit ->
                if (edit.index != null) revision.value++
                return edit
            }
        }
        return transact { _, rows ->
            val edit = HostApi.Download.downloadCommit(task.track.id, previous, rows.summaryRows())
            val next = edit.index?.let { i ->
                if (i == -1) rows + task else rows.toMutableList().apply { set(i, task) }
            }
            next to edit
        }
    }
`)
	for _, op := range []struct{ name, param, arg, ret string }{{"enqueue", "", "null", "index != null"}, {"enqueueOrReplace", ", previous: String?", "previous", "message"}} {
		fmt.Fprintf(&b, "    suspend fun %s(task: DownloadTask%s) = commit(task, %s).%s\n", op.name, op.param, op.arg, op.ret)
	}
	for _, op := range []struct{ name, param, cmd string }{{"recoverInterrupted", "", "\"recover\""}, {"pause", "id: String?", "\"pause\", id"}} {
		fmt.Fprintf(&b, "    suspend fun %s(%s) = transition(%s)\n", op.name, op.param, op.cmd)
	}
	return b.String() + `    suspend fun stopBatch(id: String?, remove: Boolean, monitor: Any, cancel: () -> kotlinx.coroutines.Job?) {
        val request = QueueTransition(if (remove) "remove" else "pause", id, emptyList(), null, null, null)
        var stopping: kotlinx.coroutines.Job? = null
        val result = if (file == null) null else lock.withLock {
            synchronized(monitor) {
                scheduler.dispatch(request).also {
                    if (it.changed) revision.value++
                    if (it.stopToken != null) stopping = cancel()
                }
            }
        }
        if (result != null && !result.legacy) {
            val token = result.stopToken ?: return
            // 等待执行协程写回取消或保存结果，期间不占用队列锁。
            stopping?.join()
            lock.withLock {
                val done = scheduler.dispatch(request.copy(stopToken = token))
                check(!done.legacy && done.stopToken == null) { "下载队列已变化，请刷新后重试" }
                if (done.changed) revision.value++
            }
            return
        }
        val job = synchronized(monitor) { if (scheduler.pause(id)) cancel() else null }
        job?.join()
        if (remove) this.remove(requireNotNull(id)) else pause(id)
    }

    suspend fun startBatch(requested: Set<String>, target: DownloadTarget, expected: Map<String, String>?,
        monitor: Any, running: () -> Boolean, onLaunch: () -> Unit) {
        if (requested.isEmpty()) return
        if (file != null) lock.withLock {
            synchronized(monitor) {
                val result = scheduler.dispatch(QueueTransition("start", null, requested.toList(), expected, target, null))
                if (!result.legacy) {
                    if (result.changed) revision.value++
                    if (result.launch) onLaunch()
                    return
                }
            }
        }
        // 尚未迁移的旧偏好队列沿用宿主事务。
        val accepted = transition("start", ids = { requested }, expected = expected, target = target)
        if (accepted.isNotEmpty()) synchronized(monitor) {
            if (scheduler.add(accepted, running())) onLaunch()
        }
    }

    suspend fun transition(cmd: String, id: String? = null, ids: () -> Set<String> = { emptySet() },
        expected: Map<String, String>? = null, target: DownloadTarget? = null, quality: String? = null
    ): Set<String> {
        if (file != null) lock.withLock {
            val result = if (cmd == "configure") {
                scheduler.dispatch(QueueTransition(cmd, id, emptyList(), expected, target, quality))
            } else NativeApi.transitionQueue(QueueTransition(cmd, id, ids().toList(), expected, target, quality))
            if (!result.legacy) {
                if (result.changed) revision.value++
                return result.accepted.toSet()
            }
        }
        return transact { _, rows ->
            val edit = HostApi.Library.queue(cmd, id, ids(), expected, quality, rows.summaryRows(), target)
            val next = if (edit.patches.isEmpty()) null else rows.map { edit.patches[it.id]?.merge(it) ?: it }
            next?.takeUnless { it == rows } to edit.accepted.toSet()
        }
    }
}
`
}
