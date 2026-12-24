package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch
import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
import com.muses.player.core.scrape.editmeta.CloudPlatformId
import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId
import com.muses.player.core.scrape.international.LrcApiSettingsStore
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlin.random.Random
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

class MyGoSingleReview(
    private val queue: ScrapeQueueStore,
    private val search: EditCloudMetaSearch,
    private val orchestrator: WritebackOrchestrator,
    private val songs: SongRepository,
    private val drafts: ScrapeReviewDraftStore,
    private val lrcApiSettings: LrcApiSettingsStore,
    private val onSaved: suspend (String) -> Unit,
) {
    private val dispatcher = Dispatchers.Default.limitedParallelism(1)
    private val actions = Mutex()
    private var active: Session? = null
    private var revision = Random.nextLong(1L shl 51)

    private class Session(val id: String, val scope: CoroutineScope, val vm: ScrapeReviewViewModel) {
        var state: ScrapeReviewState? = null
        var revision = 0L
        val saved = CompletableDeferred<Unit>()
        var lyrics = emptyList<EditLyricsCandidate>()
        var lyricPreviews = emptyList<LyricsCandidatePreview>()
    }

    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {
        actions.withLock {
            val gate = HostApi.Review.reviewGate(body = body, current = active?.id, writing = active?.vm?.state?.value == ScrapeReviewState.Writing)
            gate.error?.let { error(it) }
            val id = gate.id ?: return@withLock buildJsonObject {}
            val action = gate.action
            if (action == "open") {
                HostApi.Review.reviewCheckSong(source = songs.getSong(id)?.sourceType?.name, batch = false)?.let { error(it) }
                val ids = gate.queue ?: queue.load().map { it.songId }
                active?.scope?.cancel()
                val scope = CoroutineScope(SupervisorJob() + dispatcher)
                val vm = ScrapeReviewViewModel(id, ids.joinToString(","), search, songs, orchestrator, queue,
                    draftStore = drafts, lrcApiSettings = lrcApiSettings, workflowScope = scope)
                val activeSession = Session(id, scope, vm)
                active = activeSession
                scope.launch {
                    vm.state.collect { state ->
                        if (state is ScrapeReviewState.Success && !activeSession.saved.isCompleted) {
                            try {
                                onSaved(id)
                            } finally {
                                activeSession.saved.complete(Unit)
                            }
                        }
                    }
                }
            }
            val session = requireNotNull(active)
            val vm = session.vm
            val state = current(session)
            val review = state as? ScrapeReviewState.Review
            val output = HostApi.Review.reviewAction(
                body = body, state = state.stage(), revision = session.revision,
                matching = vm.aiState.value == ScrapeAiState.Matching, retrying = review?.retryingFailures,
                title = vm.keyword.value.title, review = if (gate.selection) payload(review) else JsonNull
            )
            output.error?.let { error(it) }
            output.keyword?.let(vm::updateKeywords)
            output.next?.let(vm::acceptSelection)
            when (action) {
                "leave" -> {
                    if (output.keyword != null) drafts.awaitPendingWrites(id)
                    session.scope.cancel()
                    active = null
                    return@withLock buildJsonObject {}
                }
                "diagnose" -> vm.startSourceDiagnostics()
                "stopDiagnostics" -> vm.stopSourceDiagnostics()
                "cancelAi" -> vm.cancelAiMatching()
                "metadataSource" -> vm.updateMetadataSource(CloudPlatformId.entries[output.source])
                "lyricsSource" -> vm.updateLyricsSource(CloudLyricsPlatformId.entries[output.source])
                "lrcApi" -> lrcApiSettings.setBaseUrl(gate.value.orEmpty())
                "clearSavedDraft" -> drafts.clear(id)
                "search" -> vm.search()
                "matchAi" -> {
                    val input = HostApi.Review.aiInput(state = requireNotNull(review))
                    val seq = vm.beginAiMatching() ?: return@withLock snapshot(session)
                    return@withLock JsonObject(snapshot(session) + ("matchInput" to JsonObject(input + ("seq" to JsonPrimitive(seq)))))
                }
                "finishAi" -> vm.finishAiMatching(gate.sequence,
                    output.decision, gate.failure)
                "retrySources" -> vm.retryFailedSources()
                "lyricsPreview" -> {
                    val index = gate.index
                    val items = requireNotNull(review).lyrics.items
                    val candidate = items.getOrNull(index) ?: HostNotice.LyricExpired.fail()
                    val preview = session.lyricPreviews.getOrNull(index)?.takeIf { session.lyrics === items }
                        ?: lyricsCandidatePreview(candidate)
                    return@withLock buildJsonObject { put("text", preview.text ?: preview.snippet) }
                }
                "apply" -> vm.apply()
            }
            snapshot(session)
        }
    }

    private fun current(session: Session): ScrapeReviewState {
        val state = session.vm.state.value
        if (session.state !== state) {
            session.state = state
            session.revision = ++revision
        }
        return state
    }

    private suspend fun snapshot(session: Session): JsonObject {
        val draftWriteFailed = !drafts.awaitPendingWrites(session.id)
        val state = current(session)
        if (state is ScrapeReviewState.Success) session.saved.await()
        if (state is ScrapeReviewState.Review && session.lyrics !== state.lyrics.items) {
            session.lyrics = state.lyrics.items
            session.lyricPreviews = state.lyrics.items.map(::lyricsCandidatePreview)
        }
        val ai = session.vm.aiState.value
        val success = state as? ScrapeReviewState.Success
        val lrcApi = lrcApiSettings.readBaseUrl()
        return HostApi.Review.reviewSnapshot(
            revision = session.revision, songTitle = session.vm.currentSong?.title,
            keyword = session.vm.keyword.value, error = session.vm.applyError.value,
            draftWriteFailed = draftWriteFailed, lrcApi = lrcApi, matching = ai == ScrapeAiState.Matching,
            aiError = (ai as? ScrapeAiState.Failed)?.message, decision = (ai as? ScrapeAiState.Ready)?.decision,
            page = state.stage(), reason = (state as? ScrapeReviewState.Empty)?.reason,
            writtenId = session.vm.lastWrittenSongId, nextId = success?.nextSongId, coverSkipped = success?.coverSkipped,
            previews = if (state is ScrapeReviewState.Review) payload(session.lyricPreviews.map {
                mapOf("kind" to it.kind, "snippet" to it.snippet)
            }) else JsonNull,
            diagnostics = session.vm.diagnostics.value, sources = session.vm.searchSources.value,
            state = when (state) {
                is ScrapeReviewState.Review -> payload(state)
                is ScrapeReviewState.Empty -> payload(state.failures)
                else -> JsonNull
            }
        )
    }
}
