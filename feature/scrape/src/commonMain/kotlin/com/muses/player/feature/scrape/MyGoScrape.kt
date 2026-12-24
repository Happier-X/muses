package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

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
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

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
                    val selected = preview.items.filter { it.songId in fields }
                    require(selected.isNotEmpty() && selected.size == fields.size) { "所选字段已变更，请重新确认" }
                    val current = songs.getSongs(fields.keys.toList())
                    for (part in selected.chunked(32)) {
                        val ids = part.map { it.songId }.toSet()
                        check(workflow<Boolean>("checkSelection") {
                            put("items", payload(part))
                            put("fields", payload(fields.filterKeys { it in ids }))
                            put("current", payload(current.filterKeys { it in ids }))
                        }) { "曲库或所选字段已变化，请返回队列重新匹配" }
                    }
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
            check(historyPreviewSnapshot(review)["blocker"] == JsonNull) { "此历史版本无法完整恢复，请重新核对" }
            historyReview = null
            historyMessage = null
            historyRestoring = true
            scope.launch {
                try {
                    val result = orchestrator.restoreHistoricalEntry(review.preview)
                    historyMessage = workflow("scrapePage") {
                        put("cmd", "history")
                        put("reverted", result.reverted)
                        put("failed", result.failed)
                    }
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

    private fun historySnapshot() = buildJsonObject {
        put("restoring", historyRestoring)
        put("version", historyVersion)
        put("message", historyMessage)
    }

    private fun historyPreviewSnapshot(review: HistoryReview): JsonObject = workflow("historyPreview") {
        val preview = review.preview
        put("token", review.token)
        put("entry", payload(preview.entry.copy(coverSnapshot = null)))
        put("coverSize", preview.entry.coverSnapshot?.length)
        put("hasRevision", preview.revision != null)
        put("current", payload(preview.currentValues))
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
        val ids = when (state) {
            ScrapePageState.Queue, is ScrapePageState.Result -> store.load().map { it.songId }
            else -> emptyList()
        }
        val page = workflow<JsonObject>("scrapePage") {
            put("error", viewModel.errorMessage.value)
            put("undo", viewModel.undoing.value)
            put("restoring", historyRestoring)
            put("throttle", viewModel.throttleMessage.value)
            put("remaining", if (state is ScrapePageState.Result) ids.size else viewModel.queueSongIds.value.size)
            put("first", reviewFirstId)
            put("reviewQueue", payload(viewModel.pendingReviewQueue.value))
            put("pending", payload(viewModel.pendingUndo.value))
            when (state) {
                ScrapePageState.Queue -> {
                    put("page", "queue")
                    put("queued", payload(ids))
                }
                is ScrapePageState.Matching -> {
                    put("page", "matching")
                    put("data", payload(state))
                }
                is ScrapePageState.Writing -> {
                    put("page", "writing")
                    put("data", payload(state))
                }
                is ScrapePageState.Result -> {
                    put("page", "result")
                    put("data", payload(state))
                }
                is ScrapePageState.Preview -> {
                    put("page", "preview")
                    put("revision", revisionOf(state))
                    put("unmatched", payload(state.noMatchIds))
                    put("networkFailed", payload(viewModel.throttledIds.value))
                    put("titles", payload(viewModel.queueTitles.value))
                }
            }
        }
        if (state !is ScrapePageState.Preview) return page
        val rows = state.items.chunked(64).flatMap { it.batchPart<JsonArray>("summary") }
        return JsonObject(page + ("candidates" to JsonArray(rows)))
    }
}
