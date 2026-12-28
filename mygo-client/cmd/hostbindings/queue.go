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
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

private suspend fun <R> queueTransaction(store: DataStore<Preferences>, read: (Preferences) -> R): R {
    var result: Result<R>? = null
    store.edit { result = Result.success(read(it)) }
    return checkNotNull(result).getOrThrow()
}

interface DownloadAudioFiles {
    fun stage(id: String, name: String): String
    fun finish(id: String, name: String, stage: String, written: Boolean): com.muses.player.download.CacheResult
    fun clean(id: String, event: String, name: String): Boolean
    fun embedRemote(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, urls: List<String>): com.muses.player.core.scrape.DownloadEmbedResult?
    fun embed(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, cover: ByteArray?): String?
    fun inspect(id: String, name: String): com.muses.player.core.media.scanner.DownloadInspection?
    fun backup(id: String, event: String): Boolean
}

interface DownloadQueueFile : DownloadAudioFiles {
    fun schedule(session: String, event: String, id: String?, requested: List<String>, uploading: Boolean): QueueScheduleStep
    fun read(): String?
    fun commit(previous: String?, next: String)
    fun insert(task: DownloadTask, previous: String?): DownloadCommit?
    fun remove(id: String): Boolean?
    fun favorites(plan: FavoriteBatch, saved: List<FavoriteSelection>, quality: String?): FavoriteQueueResult?
    fun execute(id: String, binding: String, arguments: kotlinx.serialization.json.JsonObject, embedded: String?): Boolean?
    fun dispatch(session: String, request: QueueTransition): QueueResult
    fun transition(request: QueueTransition): QueueResult
    fun progress(id: String, patch: TransferPatch): Boolean
}

// 由下载管理器在调度锁内调用。安卓沿用当前进程中的队列，桌面端由 Go 持有调度会话。
class DownloadScheduler internal constructor(private val file: DownloadQueueFile?) {
    private val session = java.util.UUID.randomUUID().toString()
    private var pending = emptyList<String>()
    private var active: String? = null
    private var starting: String? = null

    private fun send(event: String, id: String? = null, ids: List<String> = emptyList(), uploading: Boolean = false) =
        file?.schedule(session, event, id, ids, uploading)

    internal fun dispatch(request: QueueTransition) = checkNotNull(file).dispatch(session, request)
    fun open() { send("open") }
    fun reset() {
        send("reset")
        pending = emptyList()
        active = null
        starting = null
    }
    fun scheduled(): Set<String> = send("snapshot")?.scheduled?.toSet() ?: (pending.toSet() + listOfNotNull(active))

    fun add(ids: Set<String>, running: Boolean): Boolean {
        send("add", ids = ids.toList())?.let { return it.launch }
        val step = HostApi.Download.scheduleAdd(pending, ids, running, starting)
        pending = step.pending
        return step.launch
    }

    fun pause(id: String?): Boolean {
        send("pause", id)?.let { return it.cancel }
        val step = HostApi.Download.schedulePause(pending, active, id)
        pending = step.pending
        return step.cancel
    }

    fun begun(id: String) {
        send("begun", id)
        starting = null
    }

    suspend fun snapshot(store: DownloadQueueStore) = if (file == null) store.load() else emptyList()

    fun next(rows: List<DownloadTask>, uploading: Boolean): QueueScheduleStep {
        send("next", uploading = uploading)?.let { step ->
            val id = step.fileId ?: return step
            val all = Json.decodeFromString<List<DownloadTask>>(checkNotNull(file?.read()))
            return step.copy(task = all.first { it.id == id })
        }
        val step = HostApi.Download.scheduleNext(pending, rows.map { it.id }, rows.map { it.status }, uploading)
        pending = step.pending
        val task = rows.getOrNull(step.index)
        active = task?.id
        starting = active
        return QueueScheduleStep(task = task, stop = step.stop)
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
	b.WriteString(`class DownloadQueueStore(private val dataStore: DataStore<Preferences>, private val file: DownloadQueueFile? = null) {
    val audioFiles: DownloadAudioFiles? get() = file
    val scheduler = DownloadScheduler(file)
    private val queue = SavedData.downloads
    private val revision = MutableStateFlow(0L)
    private val lock = Mutex()
    val tasks = if (file == null) queue.observe(dataStore) else revision.map { load() }
    val defaultTarget = SavedData.target.observe(dataStore)
    suspend fun setDefaultTarget(target: DownloadTarget) = SavedData.target.save(dataStore, target)
    suspend fun load(): List<DownloadTask> {
        val raw = file?.read() ?: return queue.load(dataStore)
        return Json.decodeFromString(raw)
    }

    private suspend fun <R> transact(plan: (Preferences, List<DownloadTask>) -> Pair<List<DownloadTask>?, R>): R {
        val backend = file ?: return queue.transact(dataStore, plan)
        return lock.withLock {
            // 收藏和默认音质仍在同一偏好事务中核对，队列单独提交。
            var changed = false
            val result = queueTransaction(dataStore) { prefs ->
                val raw = backend.read()
                val rows = if (raw == null) queue.read(prefs) else Json.decodeFromString<List<DownloadTask>>(raw)
                val (next, value) = plan(prefs, rows)
                if (next != null && next != rows) {
                    backend.commit(raw, Json.encodeToString(next))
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
            lock.withLock { if (file.progress(id, patch)) revision.value++ }
            return
        }
        transact { _, rows ->
            val index = rows.indexOfFirst { it.id == id && it.status == patch.phase }
            if (index < 0) return@transact null to Unit
            val next = patch.merge(rows[index])
            if (next == rows[index]) null to Unit else rows.toMutableList().apply { set(index, next) } to Unit
        }
    }

    suspend fun execute(id: String, binding: String, embedded: String?, arguments: () -> kotlinx.serialization.json.JsonObject,
        apply: (DownloadTask) -> DownloadTask) {
        if (file != null) lock.withLock {
            file.execute(id, binding, arguments(), embedded)?.let { changed ->
                if (changed) revision.value++
                return
            }
        }
        update { rows -> rows.map { if (it.id == id) apply(it) else it } }
    }

    suspend fun commitFavorites(plan: FavoriteBatch): Map<String, String>? {
        if (file != null) lock.withLock {
            val result = queueTransaction(dataStore) { prefs ->
                val saved = SavedData.favorites.read(prefs).filter { it.liked && it.track.id in plan.selected }
                file.favorites(plan, saved, prefs[SavedData.quality])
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
            file.remove(id)?.let { changed ->
                if (changed) revision.value++
                return
            }
        }
        update { rows -> rows.filterNot { it.id == id } }
    }

    private suspend fun commit(task: DownloadTask, previous: String?): DownloadCommit {
        if (file != null) lock.withLock {
            file.insert(task, previous)?.let { edit ->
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
        // 安卓和首次迁移前的偏好队列仍需在宿主事务中读取。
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
            } else file.transition(QueueTransition(cmd, id, ids().toList(), expected, target, quality))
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
