package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.scrape.editmeta.AbortSignal
import com.muses.player.core.scrape.editmeta.CloudPlatformId
import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId
import com.muses.player.core.scrape.editmeta.EditCloudMetaResult
import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import com.muses.player.core.scrape.writeback.readLocalAudioRevision
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** 搜索词（title/artist/album 三输入，默认预填本地值） */
val ReviewKeyword.titleBlank: Boolean get() = title.isBlank()

/**
 * 单曲刮削审核编排：EditCloudMetaSearch 三维多候选查询 → 审核切换/勾选 → WritebackOrchestrator 写回。
 *
 * 协程红线：所有 catch 前置 rethrow CancellationException。引擎内部已把 AbortSignal 折算为
 * ABORTED 状态正常返回（EditSearchAbortedException 被引擎消化），VM 层只需保证
 * 重搜取消前次 job 时不吞其它 CancellationException。
 */
class ScrapeReviewViewModel constructor(
    songId: String?,
    queueCsv: String?,
    private val editCloudMetaSearch: EditCloudMetaSearch,
    private val songRepository: SongRepository,
    private val writebackOrchestrator: WritebackOrchestrator,
    private val queueStore: com.muses.player.core.scrape.queue.ScrapeQueueStore,
    private val draftStore: ScrapeReviewDraftStore? = null,
    private val readDraftFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,
    private val lrcApiSettings: com.muses.player.core.scrape.international.LrcApiSettingsStore? = null,
    internal val workflowScope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),
) : ReviewBindings() {
    private var draftFileRevision: String? = null
    private var draftSongBaseline: String? = null
    private var lastReview: ScrapeReviewState.Review? = null
    private var reviewState: ScrapeReviewState
        get() = _state.value
        set(value) {
            _state.value = value
            if (value is ScrapeReviewState.Review) {
                lastReview = value
                saveDraft()
            } else if (value is ScrapeReviewState.Success) {
                lastReview = null
                currentSong?.id?.let { draftStore?.clear(it) }
            }
        }

    private fun saveDraft() {
        lastReview?.let { draftStore?.save(reviewDraft(it, _keyword.value, _searchSources.value, draftFileRevision, draftSongBaseline ?: draftBaseline(it.song))) }
    }

    private var aiSeq = 0

    /** 搜索词输入（三输入框绑定源；横跨 Searching/Review/Empty 各态可编辑） */

    private var diagnosticJob: Job? = null
    private var diagnosticSeq = 0

    fun startSourceDiagnostics() {
        val song = currentSong ?: return
        val query = HostApi.Review.reviewDiagnosis(
            id = song.id, duration = song.reviewDurationSec(), keyword = _keyword.value,
            busy = _state.value == ScrapeReviewState.Writing || _state.value == ScrapeReviewState.Searching ||
                (_state.value as? ScrapeReviewState.Review)?.retryingFailures == true
        ) ?: return
        stopSourceDiagnostics()
        val seq = ++diagnosticSeq
        val sources = _searchSources.value
        _diagnostics.value = SourceDiagnosticsState(query = query, sources = sources, running = true,
            targets = editCloudMetaSearch.diagnosticTargets(sources.searchOptions()))
        fun receive(event: String, row: com.muses.player.core.scrape.editmeta.SourceDiagnosticResult? = null) {
            HostApi.Review.diagnosisEvent(event = event, expected = seq, actual = diagnosticSeq, state = _diagnostics.value, row = row)?.let { _diagnostics.value = it }
        }
        diagnosticJob = workflowScope.launch {
            try {
                editCloudMetaSearch.diagnose(query, sources.searchOptions()) { row ->
                    receive("row", row)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                receive("fail")
            } finally {
                receive("stop")
            }
        }
    }

    fun stopSourceDiagnostics() {
        ++diagnosticSeq
        diagnosticJob?.cancel()
        diagnosticJob = null
        _diagnostics.value = _diagnostics.value.copy(running = false)
    }

    /** 审核目标歌曲（写回时组装 ScrapeCandidate 快照） */
    var currentSong: Song? = null
        private set

    /** 最近一次写回的 songId（S3「应用并下一首」宿主推进待审队列用） */
    var lastWrittenSongId: String? = null
        private set

    /** 批量模式队列上下文（design §2.1：逗号分隔 songId；S3「应用并下一首」接线备用） */
    val reviewQueue: List<String>

    /** 队列中当前 songId 的下一首（无则 null） */
    private val nextSongId: String?

    /** 搜索代数：旧结果不得覆盖新结果 */
    private var searchSeq: Int = 0

    /** 当前搜索 job（重搜时取消前次） */
    private var searchJob: Job? = null

    /** 当前搜索的 abort 标志（重搜时置 true 中止前次查询的 provider 检查点） */
    private var searchAbortFlag: AtomicBoolean = AtomicBoolean(false)

    init {
        val nav = HostApi.Review.reviewLifecycleNavigation(queue = queueCsv, id = songId)
        reviewQueue = nav.queue
        nextSongId = nav.next
        workflowScope.launch {
            if (songId.isNullOrBlank()) {
                reviewState = ScrapeReviewState.Empty(HostNotice.MissingSong.text)
                return@launch
            }
            val song = songRepository.getSong(songId)
            if (song == null) {
                reviewState = ScrapeReviewState.Empty(HostNotice.SongDeleted.text)
                return@launch
            }
            currentSong = song
            val draft = hostAttempt({
                draftStore?.load(songId)
            }) { _ ->
                reportApplyError(HostNotice.DraftRead.text)
                null
            }
            if (draft != null) {
                hostAttempt({
                    draftFileRevision = readDraftFileRevision(song)
                    val restored = draft.restore(song, nextSongId, draftFileRevision)
                    draftFileRevision = draft.fileRevision
                    draftSongBaseline = draft.baseline
                    _keyword.value = draft.keyword
                    _searchSources.value = draft.sources
                    reviewState = restored
                    return@launch
                }) { _ ->
                    draftStore?.clear(songId)
                    reportApplyError(HostNotice.DraftIncompatible.text)
                }
            }
            _keyword.value = HostApi.Review.reviewSeed(title = song.title, artist = song.artist, album = song.album)
            search()
        }
    }

    val lrcApiBaseUrl = lrcApiSettings?.baseUrl ?: kotlinx.coroutines.flow.flowOf(com.muses.player.core.scrape.international.DEFAULT_LRC_API_URL)
    fun saveLrcApiBaseUrl(value: String) {
        workflowScope.launch {
            hostAttempt({
                lrcApiSettings?.setBaseUrl(value)
                _applyError.value = null
            }) { e -> reportApplyError(HostNotice.LrcSettings.detail(e)) }
        }
    }

    // ── 搜索词编辑 ─────────────────────────────────────────

    override fun edit(field: String, value: String, keyword: ReviewKeyword) {
        val next = HostApi.Review.reviewInput(keyword = keyword, sources = _searchSources.value, field = field, value = value)
        cancelAiMatching()
        _keyword.value = next.keyword
        _searchSources.value = next.sources
        saveDraft()
    }

    internal fun updateKeywords(keyword: ReviewKeyword) = edit("replace", "", keyword)
    // 仅在同一审核快照内接收一次 MyGo 返回的选择，手动编辑或取消会使旧编号失效。
    private var aiReview: ScrapeReviewState.Review? = null

    internal fun beginAiMatching(): Int? {
        val review = _state.value as? ScrapeReviewState.Review ?: return null
        val plan = HostApi.Review.reviewBegin(
            busy = _aiState.value == ScrapeAiState.Matching, retry = review.retryingFailures,
            texts = review.text.items.size, lyrics = review.lyrics.items.size, sequence = aiSeq
        ) ?: return null
        plan.error?.let {
            _aiState.value = ScrapeAiState.Failed(it)
            return null
        }
        aiReview = review
        _aiState.value = ScrapeAiState.Matching
        aiSeq = plan.sequence
        return aiSeq
    }

    internal fun finishAiMatching(seq: Int, decision: AiScrapeDecision?, error: String?) {
        val review = aiReview ?: return
        val plan = HostApi.Review.reviewComplete(sequence = seq, expected = aiSeq, current = _state.value === review, decision = decision, error = error, state = review) ?: return
        aiReview = null
        plan.review?.let { reviewState = it }
        _aiState.value = plan.error?.let { ScrapeAiState.Failed(it) }
            ?: plan.decision?.let { ScrapeAiState.Ready(it) } ?: ScrapeAiState.Idle
    }

    fun cancelAiMatching() {
        ++aiSeq
        aiReview = null
        _aiState.value = ScrapeAiState.Idle
    }

    // ── 查询（进入自动 + 改词重搜共用）──────────────────────

    /**
     * 三维云搜。重搜前：取消前次 job（挂起点立即取消）+ 置位 abort 标志
     * （引擎 provider 间检查点立即中止，折叠为 ABORTED 状态返回；旧结果按代数丢弃）。
     */
    fun search() {
        stopSourceDiagnostics()
        if (_state.value == ScrapeReviewState.Writing || _keyword.value.titleBlank) return
        launchSearch(currentSong ?: return, null)
    }

    fun retryFailedSources() {
        stopSourceDiagnostics()
        val review = _state.value as? ScrapeReviewState.Review ?: return
        if (!HostApi.Review.reviewRetry(busy = review.retryingFailures,
                text = review.text.failedSources, cover = review.cover.failedSources, lyrics = review.lyrics.failedSources)) return
        launchSearch(review.song, review)
    }

    private fun launchSearch(song: Song, previous: ScrapeReviewState.Review?) {
        val kw = previous?.keyword ?: _keyword.value
        val sources = previous?.sources ?: _searchSources.value
        _applyError.value = null
        cancelAiMatching()
        searchAbortFlag.set(true)
        searchJob?.cancel()
        val seq = ++searchSeq
        val flag = AtomicBoolean(false)
        searchAbortFlag = flag
        val signal = AbortSignal { flag.get() }
        reviewState = previous?.copy(retryingFailures = true) ?: ScrapeReviewState.Searching
        searchJob = workflowScope.launch {
            try {
                val fresh = previous?.song ?: songRepository.getSong(song.id) ?: HostNotice.SongRemoved.fail()
                val revision = if (previous == null) readDraftFileRevision(fresh) else draftFileRevision
                if (seq != searchSeq) return@launch
                val query = HostApi.Review.reviewQuery(id = fresh.id, keyword = kw, ms = fresh.durationMs, seconds = fresh.durationSec)
                val result = if (previous == null) editCloudMetaSearch.search(query, sources.searchOptions(), signal)
                    else editCloudMetaSearch.retryFailed(query, EditCloudMetaResult(previous.text, previous.cover, previous.lyrics), signal)
                if (seq != searchSeq) return@launch
                val latest = if (previous == null) null else (_state.value as? ScrapeReviewState.Review ?: return@launch)
                val plan = HostApi.Review.reviewResults(result = result,
                    current = latest?.let { JsonObject(payload(it).jsonObject - setOf("text", "cover", "lyrics")) } ?: JsonNull,
                    song = if (latest == null) payload(fresh) else JsonNull, sources = sources, next = nextSongId, keyword = kw)
                if (previous == null) {
                    currentSong = fresh
                    draftFileRevision = revision
                    draftSongBaseline = draftBaseline(fresh)
                }
                reviewState = plan.review ?: ScrapeReviewState.Empty(
                    requireNotNull(plan.error), result.takeIf { plan.failures })
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) {
                if (seq != searchSeq) return@launch
                if (previous == null) reviewState = ScrapeReviewState.Empty(HostNotice.SearchRetry.text)
                else reportApplyError(HostNotice.RetryFailed.text)
            } finally {
                if (seq == searchSeq && previous != null) {
                    val latest = _state.value as? ScrapeReviewState.Review
                    if (latest?.retryingFailures == true) reviewState = latest.copy(retryingFailures = false)
                }
            }
        }
    }

    internal fun acceptSelection(next: ScrapeReviewState.Review) {
        if (next == _state.value) return
        cancelAiMatching()
        reviewState = next
    }

    override fun select(command: String, index: Int, field: String, input: String) {
        val current = _state.value as? ScrapeReviewState.Review ?: return
        val next = current.select(command, index, field, input)
        if (next === current || (command == "field" && next == current)) return
        cancelAiMatching()
        reviewState = next
    }

    fun apply() = apply(null)

    fun apply(reviewedCover: ByteArray?) {
        stopSourceDiagnostics()
        val s = _state.value as? ScrapeReviewState.Review ?: return
        fun failed(plan: ReviewOutcome): Boolean {
            val error = plan.error ?: return false
            reviewState = if (plan.expired)
                s.copy(checkedFields = emptySet(), draftBaselineChanged = true) else s
            reportApplyError(error)
            return true
        }
        val decision = HostApi.Review.reviewLifecycleApply(
            state = s,
            matching = _aiState.value == ScrapeAiState.Matching,
            revision = draftFileRevision,
        ) ?: return
        _applyError.value = null
        if (failed(decision)) return
        cancelAiMatching()
        val song = s.song
        val changes = requireNotNull(decision.changes)
        reviewState = ScrapeReviewState.Writing
        workflowScope.launch {
            hostAttempt({
                val result = writebackOrchestrator.applyScrapeChanges(
                    candidates = listOf(ScrapeCandidate(songId = song.id, song = song, expectedFileRevision = draftFileRevision)),
                    checkedIds = setOf(song.id),
                    changesMap = mapOf(song.id to changes),
                    reviewedCovers = if (reviewedCover != null) mapOf(song.id to reviewedCover) else emptyMap(),
                )
                val outcome = HostApi.Review.reviewLifecycleFinish(row = result.results.singleOrNull())
                if (failed(outcome)) return@launch
                lastWrittenSongId = song.id
                // 写回成功即出队（与批量 confirmWriteback 语义一致，避免队列残留已处理歌曲）
                hostAttempt({
                    queueStore.remove(listOf(song.id))
                }) { _ ->
                    // 出队失败不阻断成功态（队列页 reloadQueue 有懒清理）
                }
                reviewState = ScrapeReviewState.Success(nextSongId, outcome.coverSkipped)
            }) { e ->
                reviewState = s
                reportApplyError(HostNotice.WriteRetry.detail(e))
            }
        }
    }

    private fun reportApplyError(message: String) {
        _applyError.value = message
    }
}
