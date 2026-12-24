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
        val id = requireNotNull(body.string("id")) { "缺少曲目编号" }
        val action = body.string("action").orEmpty()
        actions.withLock {
            if (action == "open") {
                check(active?.vm?.state?.value != ScrapeReviewState.Writing) { "请等待当前歌曲写回完成" }
                val song = songs.getSong(id) ?: error("歌曲已不在曲库中")
                require(song.sourceType != SourceType.ONLINE) { "在线曲目无法写回标签" }
                val ids = body["queue"]?.jsonArray?.map { it.jsonPrimitive.content } ?: queue.load().map { it.songId }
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
            val session = active?.takeIf { it.id == id }
                ?: if (action == "leave") return@withLock buildJsonObject {} else error("审核页已切换，请重新打开")
            val vm = session.vm
            val state = current(session)
            val review = state as? ScrapeReviewState.Review
            val output = workflow<JsonObject>("reviewCommand") {
                put("body", body)
                put("state", state.stage())
                put("revision", session.revision)
                put("matching", vm.aiState.value == ScrapeAiState.Matching)
                put("retrying", review?.retryingFailures)
                put("title", vm.keyword.value.title)
                when (action) {
                    "metadataSource" -> put("keys", payload(CloudPlatformId.entries.map { it.wire }))
                    "lyricsSource" -> put("keys", payload(CloudLyricsPlatformId.entries.map { it.wire }))
                    "text", "textField", "cover", "lyrics", "toggle", "edit", "editFields", "setChecked" ->
                        put("review", payload(review))
                }
            }
            output.string("error")?.let { error(it) }
            output["keyword"]?.let { vm.updateKeywords(workflowJson.decodeFromJsonElement(it)) }
            output["next"]?.let { vm.acceptSelection(workflowJson.decodeFromJsonElement(it)) }
            when (action) {
                "leave" -> {
                    if ("keyword" in output) drafts.awaitPendingWrites(id)
                    session.scope.cancel()
                    active = null
                    return@withLock buildJsonObject {}
                }
                "diagnose" -> vm.startSourceDiagnostics()
                "stopDiagnostics" -> vm.stopSourceDiagnostics()
                "cancelAi" -> vm.cancelAiMatching()
                "metadataSource" -> vm.updateMetadataSource(CloudPlatformId.entries[output.getValue("source").jsonPrimitive.int])
                "lyricsSource" -> vm.updateLyricsSource(CloudLyricsPlatformId.entries[output.getValue("source").jsonPrimitive.int])
                "lrcApi" -> lrcApiSettings.setBaseUrl(body.string("value").orEmpty())
                "clearSavedDraft" -> drafts.clear(id)
                "search" -> vm.search()
                "matchAi" -> {
                    val input = workflow<JsonObject>("aiInput") { put("state", payload(requireNotNull(review))) }
                    val seq = vm.beginAiMatching() ?: return@withLock snapshot(session)
                    return@withLock JsonObject(snapshot(session) + ("matchInput" to JsonObject(input + ("seq" to JsonPrimitive(seq)))))
                }
                "finishAi" -> vm.finishAiMatching(body.getValue("seq").jsonPrimitive.int,
                    output["decision"]?.let { workflowJson.decodeFromJsonElement<AiScrapeDecision>(it) }, body.string("error"))
                "retrySources" -> vm.retryFailedSources()
                "lyricsPreview" -> {
                    val index = body["index"]?.jsonPrimitive?.intOrNull ?: -1
                    val items = requireNotNull(review).lyrics.items
                    val candidate = items.getOrNull(index) ?: error("歌词候选已变更，请重新查看")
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
        val lrcApi = lrcApiSettings.readBaseUrl()
        return workflow<JsonObject>("reviewSnapshot") {
            put("revision", session.revision)
            put("songTitle", session.vm.currentSong?.title)
            put("keyword", payload(session.vm.keyword.value))
            put("error", session.vm.applyError.value)
            put("draftWriteFailed", draftWriteFailed)
            put("lrcApi", lrcApi)
            put("metadataPlatforms", payload(CloudPlatformId.entries.map { it.name }))
            put("lyricsPlatforms", payload(CloudLyricsPlatformId.entries.map { it.name }))
            put("matching", ai == ScrapeAiState.Matching)
            put("aiError", (ai as? ScrapeAiState.Failed)?.message)
            put("decision", payload((ai as? ScrapeAiState.Ready)?.decision))
            put("page", state.stage())
            if (state is ScrapeReviewState.Empty) put("reason", state.reason)
            if (state is ScrapeReviewState.Success) {
                put("writtenId", session.vm.lastWrittenSongId)
                put("nextId", state.nextSongId)
                put("coverSkipped", state.coverSkipped)
            }
            if (state is ScrapeReviewState.Review) put("previews", payload(
                session.lyricPreviews.map { mapOf("kind" to it.kind, "snippet" to it.snippet) }
            ))
            put("diagnostics", payload(session.vm.diagnostics.value))
            put("sources", payload(session.vm.searchSources.value))
            put("messages", payload(com.muses.player.core.network.ProviderFailureKind.entries.associate { it.name to it.message }))
            put("state", when (state) {
                is ScrapeReviewState.Review -> payload(state)
                is ScrapeReviewState.Empty -> payload(state.failures)
                else -> JsonNull
            })
        }
    }
}

private fun JsonObject.string(key: String): String? = this[key]?.jsonPrimitive?.contentOrNull

private fun ScrapeReviewState.stage() = when (this) {
    ScrapeReviewState.Searching -> "searching"
    ScrapeReviewState.Writing -> "writing"
    is ScrapeReviewState.Empty -> "empty"
    is ScrapeReviewState.Success -> "success"
    is ScrapeReviewState.Review -> "review"
}
