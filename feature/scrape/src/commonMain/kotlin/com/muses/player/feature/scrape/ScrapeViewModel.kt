package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.OnlineTextMatchFailReason
import com.muses.player.core.model.scrape.OnlineTextMatchResult
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.cover.OnlineCoverMatchFailReason
import com.muses.player.core.scrape.cover.OnlineCoverMatchResult
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.writeback.WritebackInProgressException
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

class ScrapeViewModel(
    private val queueStore: ScrapeQueueStore,
    private val textMetaMatcher: TextMetaMatcher,
    private val coverMatcher: CoverMatcher,
    private val writebackOrchestrator: WritebackOrchestrator,
    private val songRepository: SongRepository,
    internal val workflowScope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),
) : BatchBindings() {
    private var matchingJob: Job? = null
    private var writebackJob: Job? = null
    private var interruptedPreview = ScrapePageState.Preview(emptyList())
    private var resultPreview = ScrapePageState.Preview(emptyList())
    private val reviewTracker = ReviewQueueTracker()
    val pendingReviewQueue: StateFlow<List<String>> = reviewTracker.queue
    var lastJournalId: String? = null
        private set

    internal val initialLoad = reloadQueue()

    init {
        workflowScope.launch { queueStore.updated.collect { reloadQueue() } }
    }

    fun reloadQueue() = workflowScope.launch {
            hostAttempt({
                val ids = queueStore.load().map { it.songId }
                _queueSongIds.value = ids
                val songs = songRepository.getSongs(ids)
                _queueTitles.value = songs.mapValues { it.value.title }

                val journal = writebackOrchestrator.getCurrentRollbackJournal()
            _pendingUndo.value = HostApi.Batch.batchProgressPending(
                journalId = journal?.journalId,
                saved = journal?.entries?.map { it.fileSaved },
            )
        }) { _ ->
                _errorMessage.value = HostApi.Review.batchIssue(operation = "load", busy = null)
            }
    }

    fun removeFromQueue(songIds: List<String>) {
        workflowScope.launch { queueStore.remove(songIds) }
    }

    fun clearQueue() {
        workflowScope.launch { queueStore.clear() }
    }

    private suspend fun matchTextAndCover(song: Song): Pair<OnlineTextMatchResult, OnlineCoverMatchResult> =
        coroutineScope {
            val query = HostApi.Batch.matchQuery(song.copy(lyrics = null))
        val text = async {
            hostAttempt({ textMetaMatcher.match(query.text) }) { _ -> OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.NETWORK) }
        }
        val cover = async {
            hostAttempt({ coverMatcher.match(query.cover) }) { _ -> OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NETWORK) }
        }
        text.await() to cover.await()
        }

    override fun dispatchBatch(operation: String, id: String?): String? {
        val page = _pageState.value
        val preview = page as? ScrapePageState.Preview
        val mode = when (page) {
            ScrapePageState.Queue -> "queue"
            is ScrapePageState.Matching -> "matching"
            is ScrapePageState.Preview -> "preview"
            is ScrapePageState.Writing -> "writing"
            is ScrapePageState.Result -> "result"
        }
        val review = preview?.takeIf { operation == "startReviewQueue" }
        val intent = HostApi.Batch.batchIntent(
            operation, mode, id, _pendingUndo.value?.journalId, (page as? ScrapePageState.Result)?.journalId,
            matchingJob?.isActive == true, _undoing.value,
            if (operation == "start") _queueSongIds.value else emptyList(), _throttledIds.value,
            review?.items.orEmpty().map { it.songId }, review?.noMatchIds.orEmpty(),
        ) ?: return null
        when (intent.effect) {
            "match" -> matchSongs(intent.ids, preview ?: ScrapePageState.Preview(emptyList()), requireNotNull(intent.start))
            "stop" -> { matchingJob?.cancel(); _pageState.value = interruptedPreview }
            "stopWriteback" -> writebackJob?.cancel()
            "undo" -> undo(requireNotNull(intent.id), intent.pending)
            "reviewWritebackFailure" -> _pageState.value = resultPreview.copy(
                items = resultPreview.items.batch("focus") { put("id", intent.id) })
            "startReviewQueue" -> return reviewTracker.start(intent.ids)
            "queue" -> {
                matchingJob?.cancel()
                _pageState.value = ScrapePageState.Queue
                _errorMessage.value = null
                reloadQueue()
            }
        }
        return null
    }

    private fun progress(cmd: String, missing: List<String>, input: JsonObjectBuilder.() -> Unit): MatchProgress =
        HostApi.Batch.batchProgress(cmd = cmd, missing = missing, failed = _throttledIds.value, fields = input).also {
            _throttledIds.value = it.failed
            _throttleMessage.value = it.message
        }

    private fun matchSongs(ids: List<String>, base: ScrapePageState.Preview, start: BatchStatus) {
        val retry = _pageState.value is ScrapePageState.Preview
        _errorMessage.value = null
        _throttledIds.value = start.failed
        _throttleMessage.value = start.message
        interruptedPreview = base
        _pageState.value = ScrapePageState.Matching(start.current, start.count, start.label)
        matchingJob = workflowScope.launch {
            val items = base.items.toMutableList()
            hostAttempt({
                ids.forEachIndexed { index, songId ->
                    _pageState.value = HostApi.Review.matchingRow(index = index, total = ids.size, title = _queueTitles.value[songId], active = false)
                    val song = songRepository.getSong(songId)
                    currentCoroutineContext().ensureActive()
                    val match = if (song == null) {
                        queueStore.remove(listOf(songId))
                        null
                    } else {
                        _pageState.value = HostApi.Review.matchingRow(index = index, total = ids.size, title = song.title, active = true)
                        if (retry) {
                            textMetaMatcher.invalidateNegativeCache(songId)
                            coverMatcher.invalidateNegativeCache(songId)
                        }
                        matchTextAndCover(song)
                    }
                    currentCoroutineContext().ensureActive()
                    val i = items.indexOfFirst { it.songId == songId }
                    val next = progress("match", interruptedPreview.noMatchIds) {
                        put("id", songId)
                        put("song", payload(song))
                        put("match", payload(match))
                        put("previous", payload(items.getOrNull(i)))
                    }
                    if (next.remove) items.removeAll { it.songId == songId }
                    next.item?.let { if (i < 0) items.add(it) else items[i] = it }
                    interruptedPreview = ScrapePageState.Preview(items.toList(), next.missing)
                }
            }) { _ ->
                currentCoroutineContext().ensureActive()
                _errorMessage.value = HostApi.Review.batchIssue(operation = "match", busy = null)
            }
            _pageState.value = interruptedPreview
        }
    }

    /** 停止网络匹配，保留已完成的候选；未处理歌曲仍在队列中。 */
    internal fun editPreview(body: JsonObject) = updatePreview { it.copy(items = it.items.applyPreview(body)) }

    override fun applyPreviewCommand(body: JsonObject) = editPreview(body)
    fun setWritebackSelection(fieldsBySong: Map<String, Set<String>>) = updatePreview { state ->
        state.copy(items = state.items.batch("byId") { put("selection", payload(fieldsBySong)) })
    }

    private inline fun updatePreview(transform: (ScrapePageState.Preview) -> ScrapePageState.Preview) {
        val state = _pageState.value as? ScrapePageState.Preview ?: return
        _pageState.value = transform(state)
    }

    fun dismissError() { _errorMessage.value = null }

    /** 写回中停止：已确认保存的歌曲保留在撤销记录中，未开始的歌曲不再写入。 */
    fun confirmWriteback() = confirmWriteback(emptyMap())

    fun confirmWriteback(reviewedCovers: Map<String, ByteArray>) {
        val state = _pageState.value as? ScrapePageState.Preview ?: return
        val selected = buildMap {
            for (part in state.items.chunked(64)) putAll(HostApi.Batch.previewChanges(part))
        }
        if (selected.isEmpty()) return
        _errorMessage.value = null
        _pageState.value = ScrapePageState.Writing(selected.size)
        writebackJob = workflowScope.launch {
            try {
                val songs = songRepository.getSongs(selected.keys.toList())
                val changes = selected.filterKeys { it in songs }
                if (changes.isEmpty()) {
                    _errorMessage.value = HostApi.Review.batchIssue(operation = "missing", busy = null)
                    _pageState.value = state
                    return@launch
                }
                val applied = writebackOrchestrator.applyScrapeChanges(
                    candidates = songs.values.map { ScrapeCandidate(it.id, it) },
                    checkedIds = changes.keys, changesMap = changes,
                    reviewedCovers = reviewedCovers,
                )
                lastJournalId = applied.journalId
                val next = progress("complete", state.noMatchIds) { put("results", payload(applied.results)) }
                resultPreview = state.copy(items = state.items.filterNot { it.songId in next.saved }, noMatchIds = next.missing)
                _pageState.value = ScrapePageState.Result(
                    applied.results, applied.journalId, state.items.associate { it.songId to it.songTitle },
                )
                hostAttempt({
                    queueStore.remove(next.saved.toList())
                    reloadQueue()
                }) { _ -> _errorMessage.value = HostApi.Review.batchIssue(operation = "refresh", busy = null) }
            } catch (e: CancellationException) {
                // 停止后回到候选页：已确认保存的歌曲保留在撤销记录中，未写入的仍在队列。
                val confirmed = withContext(NonCancellable) {
                    writebackOrchestrator.getCurrentRollbackJournal()?.entries?.count { it.fileSaved } ?: 0
                }
                _pageState.value = state
                _errorMessage.value = HostApi.Batch.batchProgressCancel(confirmed = confirmed)
                reloadQueue()
                throw e
            } catch (e: Exception) {
                _errorMessage.value = HostApi.Review.batchIssue(operation = "save", busy = (e as? WritebackInProgressException)?.message)
                _pageState.value = state
            } finally {
                writebackJob = null
            }
        }
    }

    private fun undo(id: String, pending: Boolean) {
        _undoing.value = true
        workflowScope.launch {
            try {
                val result = writebackOrchestrator.revertScrapeJournal(id)
                val plan = HostApi.Batch.batchProgressUndo(
                    pending = pending,
                    reverted = result.reverted,
                    failed = result.failed,
                    unconfirmed = result.unconfirmed,
                )
                if (plan.error != null) _errorMessage.value = plan.error else lastJournalId = null
                if (plan.queue) _pageState.value = ScrapePageState.Queue
                if (plan.refresh) reloadQueue().join()
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { _errorMessage.value = HostApi.Review.batchIssue(operation = "undo", busy = (e as? WritebackInProgressException)?.message) }
            finally { _undoing.value = false }
        }
    }

    fun discardPendingUndo() { discardPendingUndoJob() }

    internal fun discardPendingUndoJob(): Job? {
        val info = _pendingUndo.value ?: return null
        return workflowScope.launch {
            hostAttempt({
                writebackOrchestrator.discardRollbackJournal(info.journalId)
                reloadQueue().join()
            }) { e ->
                _errorMessage.value = HostApi.Review.batchIssue(operation = "discard", busy = (e as? WritebackInProgressException)?.message)
            }
        }
    }
    fun advanceReview(songId: String): String? = reviewTracker.advance(songId)
    fun cancelReviewQueue() { reviewTracker.cancel() }

    fun refreshAfterExternalWriteback(songId: String) {
        val state = _pageState.value as? ScrapePageState.Preview
        val next = HostApi.Review.afterSave(id = songId, items = state?.items.orEmpty().map { it.songId },
            missing = state?.noMatchIds.orEmpty(), failed = _throttledIds.value)
        if (state != null) _pageState.value = state.copy(
            items = next.retained.map(state.items::get), noMatchIds = next.missing)
        _throttledIds.value = next.failed
        if (next.clear) _throttleMessage.value = null
        workflowScope.launch {
            hostAttempt({ queueStore.remove(listOf(songId)) }) { _ -> _errorMessage.value = HostApi.Review.batchIssue(operation = "queue", busy = null) }
            reloadQueue()
        }
    }
}
