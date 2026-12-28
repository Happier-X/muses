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

interface DownloadQueueFile {
    fun read(): String?
    fun commit(previous: String?, next: String)
    fun insert(task: DownloadTask, previous: String?): DownloadCommit?
    fun remove(id: String): Boolean?
    fun favorites(plan: FavoriteBatch, saved: List<FavoriteSelection>, quality: String?): FavoriteQueueResult?
    fun execute(id: String, binding: String, arguments: kotlinx.serialization.json.JsonObject, embedded: String?): Boolean?
    fun transition(request: QueueTransition): QueueResult
    fun progress(id: String, patch: TransferPatch): Boolean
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
	return b.String() + `    suspend fun transition(cmd: String, id: String? = null, ids: () -> Set<String> = { emptySet() },
        expected: Map<String, String>? = null, target: DownloadTarget? = null, quality: String? = null
    ): Set<String> {
        if (file != null) lock.withLock {
            val result = file.transition(QueueTransition(cmd, id, ids().toList(), expected, target, quality))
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
