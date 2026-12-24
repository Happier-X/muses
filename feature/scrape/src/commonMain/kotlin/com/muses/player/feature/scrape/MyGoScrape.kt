package com.muses.player.feature.scrape
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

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
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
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
    private data class HistoryReview(val token: Long, val preview: com.muses.player.core.scrape.writeback.HistoryPreview)
    private var historyReview: HistoryReview? = null
    private var historyRestoring = false
    private var historyVersion = 0
    private var historyMessage: String? = null

    suspend fun enqueueUntaggedAfterScan(settings: SettingsRepository) {
        if (!settings.autoScrapeEnabled.first()) return
        val ids = GoLibrary.untaggedIds()
        if (ids.isNotEmpty()) store.enqueue(ids)
    }

    private fun plan(body: JsonObject, refreshed: Boolean = false): ScrapeAction {
        val page = viewModel.pageState.value
        val preview = page as? ScrapePageState.Preview
        return HostApi.Batch.scrapeAction(
            body = body, queue = page == ScrapePageState.Queue,
            running = page is ScrapePageState.Writing || page is ScrapePageState.Matching,
            busy = viewModel.undoing.value, pending = viewModel.pendingUndo.value?.journalId,
            result = (page as? ScrapePageState.Result)?.journalId, restoring = historyRestoring,
            token = historyReview?.token, refreshed = refreshed, revision = preview?.let(::revisionOf),
            items = preview?.items?.map { it.songId }
        ).also { it.error?.let { reason -> error(reason) } }
    }

    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {
        viewModel.initialLoad.join()
        actions.withLock {
            var reviewFirstId: String? = null
            val command = plan(body)
            val id = command.id
            val steps = ArrayDeque(command.steps)
            while (steps.isNotEmpty()) when (steps.removeFirst()) {
                "history" -> return@withLock historyRequest(command)
                "enqueue" -> {
                    val songId = requireNotNull(id) { HostNotice.MissingId.text }
                    HostApi.Review.reviewCheckSong(source = songs.getSong(songId)?.sourceType?.name, batch = true)?.let { error(it) }
                    store.enqueue(listOf(songId))
                }
                "remove" -> store.remove(listOf(requireNotNull(id)))
                "clear" -> store.clear()
                "start" -> viewModel.startMatching()
                "stop" -> viewModel.stopMatching()
                "queue" -> viewModel.backToQueue()
                "retry" -> viewModel.retrySingle(requireNotNull(id))
                "reload" -> viewModel.reloadQueue().join()
                "dismissError" -> viewModel.dismissError()
                "retryThrottled" -> viewModel.retryThrottled()
                "edit" -> viewModel.editPreview(body)
                "startReviewQueue" -> reviewFirstId = viewModel.startReviewQueue()
                "advanceReview" -> reviewFirstId = viewModel.advanceReview(requireNotNull(id))
                "cancelReviewQueue" -> viewModel.cancelReviewQueue()
                "reviewWritebackFailure" -> viewModel.reviewWritebackFailure(requireNotNull(id))
                "discardPendingUndo" -> viewModel.discardPendingUndoJob()?.join()
                "review" -> {
                    val preview = viewModel.pageState.value as ScrapePageState.Preview
                    val item = preview.items[command.index]
                    return@withLock buildJsonObject { put("lyrics", HostApi.Batch.previewLyrics(item)) }
                }
                "apply" -> {
                    val preview = viewModel.pageState.value as ScrapePageState.Preview
                    val fields = workflowJson.decodeFromJsonElement<Map<String, Set<String>>>(body.getValue("fields"))
                    val selected = command.selected.map(preview.items::get)
                    val current = songs.getSongs(fields.keys.toList())
                    for (part in selected.chunked(32)) {
                        val ids = part.map { it.songId }.toSet()
                        check(HostApi.Batch.checkSelection(
                            items = part,
                            fields = payload(fields.filterKeys { it in ids }),
                            current = payload(current.filterKeys { it in ids }),
                        )) { HostNotice.SelectionChanged.text }
                    }
                    check(viewModel.pageState.value === preview) { HostNotice.PreviewChanged.text }
                    viewModel.setWritebackSelection(fields)
                    viewModel.confirmWriteback()
                }
                "stopWriteback" -> viewModel.cancelWriteback()
                "verifyUndo" -> steps.addAll(plan(body, refreshed = true).steps)
                "undoLast" -> viewModel.undoLastWriteback()
                "undoPending" -> viewModel.undoPendingJournal()
                else -> HostNotice.ScrapeAction.fail()
            }
            snapshot(reviewFirstId)
        }
    }

    suspend fun request(): JsonObject = request(buildJsonObject {})

    private suspend fun historyRequest(command: ScrapeAction): JsonObject {
        val action = command.cmd
        if (action == "history") return historySnapshot()
        if (action == "historyPreview") {
            historyReview = null
            val journal = requireNotNull(command.journal)
            val song = requireNotNull(command.id)
            val review = HistoryReview(Random.nextLong(1, 1L shl 51), orchestrator.previewHistoricalEntry(journal, song))
            historyReview = review
            return historyPreviewSnapshot(review)
        }
        val review = requireNotNull(historyReview)
        if (action == "historyCover") {
            val bytes = requireNotNull(orchestrator.readHistoricalCover(review.preview)) { HostNotice.NoCoverSnapshot.text }
            return buildJsonObject { put("image", Base64.Default.encode(bytes)) }
        }
        check(historyPreviewSnapshot(review)["blocker"] == JsonNull) { HostNotice.RestoreBlocked.text }
        historyReview = null
        historyMessage = null
        historyRestoring = true
        scope.launch {
            try {
                val result = orchestrator.restoreHistoricalEntry(review.preview)
                historyMessage = HostApi.Batch.scrapePageHistory(reverted = result.reverted, failed = result.failed)
                viewModel.reloadQueue().join()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                historyMessage = HostNotice.RestoreFailed.detail(e)
            } finally {
                historyRestoring = false
                historyVersion++
            }
        }
        return historySnapshot()
    }

    private fun historySnapshot() = buildJsonObject {
        put("restoring", historyRestoring)
        put("version", historyVersion)
        put("message", historyMessage)
    }

    private fun historyPreviewSnapshot(review: HistoryReview): JsonObject = HostApi.Batch.historyPreview(
        token = review.token, entry = review.preview.entry.copy(coverSnapshot = null),
        coverSize = review.preview.entry.coverSnapshot?.length,
        hasRevision = review.preview.revision != null, current = review.preview.currentValues
    )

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

    private suspend fun snapshot(reviewFirstId: String?): JsonObject {
        val state = viewModel.pageState.value
        if (state !is ScrapePageState.Preview) {
            lastPreview = null
        }
        val ids = when (state) {
            ScrapePageState.Queue, is ScrapePageState.Result -> store.load().map { it.songId }
            else -> emptyList()
        }
        val preview = state as? ScrapePageState.Preview
        val page = HostApi.Batch.scrapePage(
            error = viewModel.errorMessage.value, undo = viewModel.undoing.value,
            restoring = historyRestoring, throttle = viewModel.throttleMessage.value,
            remaining = viewModel.queueSongIds.value.size, first = reviewFirstId,
            reviewQueue = viewModel.pendingReviewQueue.value, pending = viewModel.pendingUndo.value,
            queued = payload(ids), matching = state as? ScrapePageState.Matching,
            writing = state as? ScrapePageState.Writing, result = state as? ScrapePageState.Result,
            revision = preview?.let(::revisionOf), unmatched = preview?.noMatchIds,
            networkFailed = preview?.let { viewModel.throttledIds.value },
            titles = preview?.let { viewModel.queueTitles.value }
        )
        if (state !is ScrapePageState.Preview) return page
        val rows = state.items.chunked(64).flatMap { HostApi.Batch.previewSummary(it) }
        return JsonObject(page + ("candidates" to JsonArray(rows)))
    }
}
