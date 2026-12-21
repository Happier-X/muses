package com.muses.player.feature.scrape

import com.muses.player.core.data.dao.SongDao
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlin.io.encoding.Base64
import kotlin.random.Random
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/** 通过 MyGo 使用原刮削队列和匹配流程。 */
class MyGoScrape(
    private val store: ScrapeQueueStore,
    textMatcher: TextMetaMatcher,
    coverMatcher: CoverMatcher,
    private val orchestrator: WritebackOrchestrator,
    private val songs: SongRepository,
) {
    private val dispatcher = Dispatchers.Default.limitedParallelism(1)
    private val scope = CoroutineScope(SupervisorJob() + dispatcher)
    private val viewModel = ScrapeViewModel(store, textMatcher, coverMatcher, orchestrator, songs, scope)
    private val actions = Mutex()
    private var previewRevision = Random.nextLong(1L shl 51)
    private var lastPreview: ScrapePageState.Preview? = null
    private val writeableFields = setOf("title", "artist", "album", "lyrics", "cover")
    private data class HistoryReview(val token: Long, val preview: WritebackOrchestrator.HistoryPreview)
    private var historyReview: HistoryReview? = null
    private var historyRestoring = false
    private var historyVersion = 0
    private var historyMessage: String? = null

    suspend fun enqueueUntaggedAfterScan(settings: SettingsRepository, dao: SongDao) {
        if (!settings.autoScrapeEnabled.first()) return
        val ids = dao.getUntaggedSongIds()
        if (ids.isNotEmpty()) store.enqueue(ids)
    }

    suspend fun request(body: JsonObject): JsonObject {
        val action = body["action"]?.jsonPrimitive?.contentOrNull
        val id = body["id"]?.jsonPrimitive?.contentOrNull
        val revision = body["revision"]?.jsonPrimitive?.longOrNull
        if (action in setOf("history", "historyPreview", "historyCover", "restoreHistory")) {
            return historyRequest(requireNotNull(action), body)
        }
        val fields = body["fields"]?.jsonObject?.mapValues { (_, values) ->
            values.jsonArray.map { it.jsonPrimitive.content }.toSet()
        }.orEmpty()
        return request(action, id, revision, fields, body)
    }

    private suspend fun request(
        action: String?,
        id: String?,
        revision: Long?,
        fields: Map<String, Set<String>>,
        body: JsonObject,
    ): JsonObject = withContext(dispatcher) {
        viewModel.initialLoad.join()
        actions.withLock {
            var reviewFirstId: String? = null
            when (action) {
                null -> Unit
                "enqueue" -> {
                    requireQueue()
                    val songId = requireNotNull(id) { "缺少曲目编号" }
                    val song = songs.getSong(songId)
                    require(song != null && song.sourceType != SourceType.ONLINE) { "请选择曲库中的本地或 WebDAV 曲目" }
                    store.enqueue(listOf(songId))
                }
                "remove" -> {
                    requireQueue()
                    store.remove(listOf(requireNotNull(id)))
                }
                "clear" -> {
                    requireQueue()
                    store.clear()
                }
                "start" -> {
                    requireQueue()
                    viewModel.reloadQueue().join()
                    viewModel.startMatching()
                }
                "stop" -> viewModel.stopMatching()
                "queue" -> {
                    viewModel.backToQueue()
                    viewModel.reloadQueue().join()
                }
                "retry" -> viewModel.retrySingle(requireNotNull(id))
                "refreshQueue" -> if (viewModel.pageState.value == ScrapePageState.Queue) viewModel.reloadQueue().join()
                "dismissError" -> viewModel.dismissError()
                "retryThrottled" -> viewModel.retryThrottled()
                "toggleChecked", "toggleField", "setAllChecked", "setAllFields", "selectFields", "startReviewQueue" -> {
                    val preview = viewModel.pageState.value as? ScrapePageState.Preview
                        ?: error("匹配预览已变更，请刷新后重新查看")
                    check(revision == revisionOf(preview)) { "匹配预览已变更，请刷新后重新查看" }
                    val field = body["field"]?.jsonPrimitive?.contentOrNull
                    when (action) {
                        "toggleChecked" -> viewModel.toggleChecked(requireNotNull(id))
                        "toggleField" -> viewModel.toggleField(requireNotNull(id), requireNotNull(field))
                        "setAllChecked" -> viewModel.setAllChecked(body.getValue("checked").jsonPrimitive.boolean)
                        "setAllFields" -> viewModel.setAllFields(requireNotNull(field), body.getValue("checked").jsonPrimitive.boolean)
                        "selectFields" -> viewModel.selectFields(body.getValue("selected").jsonArray.map { it.jsonPrimitive.content }.toSet())
                        "startReviewQueue" -> reviewFirstId = viewModel.startReviewQueue()
                        else -> Unit
                    }
                }
                "advanceReview" -> reviewFirstId = viewModel.advanceReview(requireNotNull(id))
                "cancelReviewQueue" -> viewModel.cancelReviewQueue()
                "reviewWritebackFailure" -> viewModel.reviewWritebackFailure(requireNotNull(id))
                "discardPendingUndo" -> {
                    requireQueue()
                    check(!viewModel.undoing.value && id != null && viewModel.pendingUndo.value?.journalId == id) {
                        "撤销记录已变更，请刷新后重新确认"
                    }
                    viewModel.discardPendingUndoJob()?.join()
                }
                "review" -> {
                    val preview = viewModel.pageState.value as? ScrapePageState.Preview
                        ?: error("匹配预览已变更，请刷新后重新查看")
                    check(revision == revisionOf(preview)) { "匹配预览已变更，请刷新后重新查看" }
                    val item = preview.items.firstOrNull { it.songId == id } ?: error("候选已不存在")
                    return@withLock buildJsonObject { put("lyrics", item.resolvedLyrics()) }
                }
                "apply" -> {
                    val preview = viewModel.pageState.value as? ScrapePageState.Preview
                        ?: error("匹配预览已变更，请刷新后重新确认")
                    check(revision == revisionOf(preview) && !viewModel.undoing.value && !historyRestoring) { "匹配预览已变更，请刷新后重新确认" }
                    val available = preview.items.associate { it.songId to it.availableFields().intersect(writeableFields) }
                    require(fields.isNotEmpty() && fields.all { (songId, selected) ->
                        selected.isNotEmpty() && available[songId].orEmpty().containsAll(selected)
                    }) { "所选字段已变更，请重新确认" }
                    val current = songs.getSongs(fields.keys.toList())
                    check(preview.items.filter { it.songId in fields }.all { item ->
                        val song = current[item.songId] ?: return@all false
                        fields.getValue(item.songId).all { field ->
                            when (field) {
                                "title" -> song.title == item.currentTitle
                                "artist" -> song.artist == item.currentArtist
                                "album" -> song.album == item.currentAlbum
                                "lyrics" -> song.lyrics == item.currentLyrics
                                "cover" -> song.coverUri == item.currentCoverUri
                                else -> false
                            }
                        }
                    }) { "曲库中的歌曲信息已变化，请返回队列重新匹配" }
                    check(viewModel.pageState.value === preview) { "匹配预览已变更，请刷新后重新确认" }
                    viewModel.setWritebackSelection(fields)
                    viewModel.confirmWriteback()
                }
                "stopWriteback" -> viewModel.cancelWriteback()
                "undo" -> {
                    check(!historyRestoring && !viewModel.undoing.value && viewModel.pageState.value !is ScrapePageState.Writing &&
                        viewModel.pageState.value !is ScrapePageState.Matching) { "请等待当前操作结束" }
                    viewModel.reloadQueue().join()
                    val result = viewModel.pageState.value as? ScrapePageState.Result
                    val journal = viewModel.pendingUndo.value
                    check(!id.isNullOrBlank() && (result?.journalId == id || journal?.journalId == id)) { "撤销记录已变更，请刷新后重新确认" }
                    viewModel.dismissError()
                    if (result?.journalId == id) viewModel.undoLastWriteback()
                    else viewModel.undoPendingJournal()
                }
                else -> error("未知的刮削操作")
            }
            snapshot(reviewFirstId)
        }
    }

    suspend fun request(): JsonObject = request(buildJsonObject {})

    private suspend fun historyRequest(action: String, body: JsonObject): JsonObject = withContext(dispatcher) {
        actions.withLock {
            if (action == "history") return@withLock historySnapshot()
            requireQueue()
            check(!viewModel.undoing.value) { "请等待当前恢复结束" }
            if (action == "historyPreview") {
                historyReview = null
                val journal = requireNotNull(body["journalId"]?.jsonPrimitive?.contentOrNull)
                val song = requireNotNull(body["id"]?.jsonPrimitive?.contentOrNull)
                val review = HistoryReview(Random.nextLong(1, 1L shl 51), orchestrator.previewHistoricalEntry(journal, song))
                historyReview = review
                return@withLock historyPreviewSnapshot(review)
            }
            val token = body["token"]?.jsonPrimitive?.longOrNull
            val review = historyReview?.takeIf { it.token == token } ?: error("恢复预览已失效，请重新核对")
            if (action == "historyCover") {
                val bytes = requireNotNull(orchestrator.readHistoricalCover(review.preview)) { "没有可查看的主封面快照" }
                return@withLock buildJsonObject { put("image", Base64.Default.encode(bytes)) }
            }
            check(historyRestoreBlocker(review.preview) == null) { "此历史版本无法完整恢复，请重新核对" }
            historyReview = null
            historyMessage = null
            historyRestoring = true
            scope.launch {
                try {
                    val result = orchestrator.restoreHistoricalEntry(review.preview)
                    historyMessage = if (result.failed > 0 || result.reverted != 1) {
                        "历史恢复未完成，记录已保留；请核对文件后重试"
                    } else "已恢复标签，恢复前状态已保存为新版本"
                    viewModel.reloadQueue().join()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    historyMessage = e.message ?: "历史恢复失败，原记录已保留"
                } finally {
                    historyRestoring = false
                    historyVersion++
                }
            }
            historySnapshot()
        }
    }

    private suspend fun historySnapshot(): JsonObject {
        val restoring = historyRestoring
        val version = historyVersion
        val message = historyMessage
        val batches = orchestrator.getRollbackHistory()
        return buildJsonObject {
            put("restoring", restoring)
            put("version", version)
            put("message", message)
            putJsonArray("batches") {
                for (batch in batches) add(buildJsonObject {
                    put("id", batch.journalId)
                    put("date", batch.entries.firstOrNull()?.createdAt)
                    putJsonArray("songs") {
                        for (entry in batch.entries) add(buildJsonObject {
                            put("id", entry.songId)
                            put("title", entry.songBefore.title)
                            put("artist", entry.songBefore.artist)
                        })
                    }
                })
            }
        }
    }

    private fun historyRestoreBlocker(preview: WritebackOrchestrator.HistoryPreview): String? {
        val entry = preview.entry
        return when {
            !entry.fileSaved -> "该条文件写入尚未确认"
            preview.revision == null -> "当前文件无法核对版本，暂不支持从历史恢复。"
            (entry.changedFields?.contains("cover") != false) && entry.coverWritten && entry.coverSnapshot == null ->
                "没有可靠的主封面快照，暂不能完整恢复"
            else -> null
        }
    }

    private fun historyPreviewSnapshot(review: HistoryReview): JsonObject = buildJsonObject {
        val preview = review.preview
        val entry = preview.entry
        val target = entry.songBefore
        val current = preview.currentValues
        val fields = entry.changedFields ?: writeableFields
        put("token", review.token)
        put("date", entry.createdAt)
        put("fileSnapshotKnown", entry.fileSnapshotKnown)
        put("blocker", historyRestoreBlocker(preview))
        putJsonArray("changes") {
            fun change(field: String, label: String, from: String?, to: String?) {
                if (field in fields) add(buildJsonObject {
                    put("label", label)
                    put("current", from)
                    put("historical", to)
                })
            }
            change("title", "标题", current.title, target.title)
            change("artist", "歌手", current.artist, target.artist)
            change("album", "专辑", current.album, target.album)
            change("lyrics", "歌词", "当前 " + current.lyrics.orEmpty().length + " 字", "历史 " + target.lyrics.orEmpty().length + " 字")
        }
        if ("lyrics" in fields) put("historicalLyrics", target.lyrics?.take(300))
        if ("cover" in fields) {
            val cover = entry.coverSnapshot
            put("coverDescription", when {
                !entry.coverWritten -> "封面：仅恢复曲库展示地址"
                cover == null -> "封面：没有可靠的主封面快照，无法恢复本次全部字段"
                cover.isEmpty() -> "封面：恢复为无内嵌封面"
                else -> "封面：恢复保存的主封面字节（不含其他图片帧）"
            })
            put("hasHistoricalCover", entry.coverWritten && !cover.isNullOrEmpty())
        }
    }

    suspend fun refreshAfterSingleWriteback(songId: String) = withContext(dispatcher) {
        actions.withLock { viewModel.refreshAfterExternalWriteback(songId) }
    }

    private fun revisionOf(preview: ScrapePageState.Preview): Long {
        if (lastPreview !== preview) {
            lastPreview = preview
            previewRevision++
        }
        return previewRevision
    }

    private fun requireQueue() {
        check(viewModel.pageState.value == ScrapePageState.Queue) { "请先返回待匹配队列" }
        check(!historyRestoring) { "请等待历史恢复完成" }
    }

    private suspend fun snapshot(reviewFirstId: String?): JsonObject {
        val state = viewModel.pageState.value
        if (state !is ScrapePageState.Preview) {
            lastPreview = null
        }
        val ids = if (state == ScrapePageState.Queue) store.load().map { it.songId } else emptyList()
        val tracks = if (ids.isEmpty()) emptyMap() else songs.getSongs(ids)
        val titles = viewModel.queueTitles.value
        val undoing = viewModel.undoing.value
        return buildJsonObject {
            put("error", viewModel.errorMessage.value)
            put("undoing", undoing || historyRestoring)
            put("throttleMessage", viewModel.throttleMessage.value)
            put("rollbackCount", viewModel.rollbackHistory.value.size)
            put("remaining", if (state is ScrapePageState.Result) store.load().size else viewModel.queueSongIds.value.size)
            put("reviewFirstId", reviewFirstId)
            putJsonArray("reviewQueue") { viewModel.pendingReviewQueue.value.forEach { add(it) } }
            viewModel.pendingUndo.value?.let {
                putJsonObject("pendingUndo") {
                    put("id", it.journalId)
                    put("summary", pendingUndoSummaryText(it))
                }
            }
            when (state) {
                ScrapePageState.Queue -> {
                    put("stage", "queue")
                    putJsonArray("tracks") {
                        for (id in ids) {
                            val song = tracks[id]
                            add(buildJsonObject {
                                put("id", id)
                                put("title", song?.title ?: "待刮削歌曲")
                                put("artist", song?.artist)
                                put("album", song?.album)
                                put("hasCover", !song?.coverUri.isNullOrBlank())
                            })
                        }
                    }
                }
                is ScrapePageState.Matching -> {
                    put("stage", "matching")
                    put("current", state.current)
                    put("total", state.total)
                    put("currentItem", state.currentItem)
                }
                is ScrapePageState.Preview -> {
                    put("stage", "preview")
                    put("revision", revisionOf(state))
                    putJsonArray("candidates") {
                        for (item in state.items) add(buildJsonObject {
                            put("id", item.songId)
                            put("title", item.songTitle)
                            put("currentTitle", item.currentTitle)
                            put("artist", item.currentArtist)
                            put("album", item.currentAlbum)
                            put("resolvedTitle", item.resolvedTitle())
                            put("resolvedArtist", item.resolvedArtist())
                            put("resolvedAlbum", item.resolvedAlbum())
                            put("hasCurrentLyrics", !item.currentLyrics.isNullOrBlank())
                            put("coverUrl", item.coverUrl)
                            put("confidence", item.confidence)
                            putJsonArray("checkedFields") { item.checkedFields.forEach { add(it) } }
                            putJsonArray("failedRequests") { item.failedRequests.forEach { add(it) } }
                            put("hasCurrentCover", !item.currentCoverUri.isNullOrBlank())
                            putJsonArray("fields") {
                                for (field in item.availableFields().intersect(writeableFields)) add(field)
                            }
                        })
                    }
                    for ((key, missing) in listOf("unmatched" to state.noMatchIds, "networkFailed" to viewModel.throttledIds.value)) {
                        putJsonArray(key) {
                            for (id in missing) add(buildJsonObject {
                                put("id", id)
                                put("title", titles[id] ?: "待刮削歌曲")
                            })
                        }
                    }
                }
                is ScrapePageState.Writing -> {
                    put("stage", "writing")
                    put("total", state.count)
                }
                is ScrapePageState.Result -> {
                    put("stage", "result")
                    put("journalId", state.journalId)
                    put("summary", buildScrapeResultSummary(state.results).joinToString("\n"))
                    putJsonArray("results") {
                        for (item in state.results) add(buildJsonObject {
                            put("id", item.songId)
                            put("title", state.titles[item.songId] ?: "已处理歌曲")
                            put("status", item.status.wire)
                            put("fileCode", item.fileResult.code)
                            put("detail", writebackRowDetail(item))
                        })
                    }
                }
            }
        }
    }
}
