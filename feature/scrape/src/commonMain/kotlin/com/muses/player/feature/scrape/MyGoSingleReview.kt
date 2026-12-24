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
import kotlinx.serialization.json.add
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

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
            val index = body["index"]?.jsonPrimitive?.intOrNull ?: -1
            val field = body.string("field").orEmpty()
            when (action) {
                "", "open" -> Unit
                "leave" -> {
                    check(state != ScrapeReviewState.Writing) { "请等待当前歌曲写回完成" }
                    if (body.string("title") != null) {
                        vm.updateKeywords(ReviewKeyword(body.string("title").orEmpty(), body.string("artist").orEmpty(), body.string("album").orEmpty()))
                        drafts.awaitPendingWrites(id)
                    }
                    session.scope.cancel()
                    active = null
                    return@withLock buildJsonObject {}
                }
                "diagnose" -> {
                    check(state is ScrapeReviewState.Review || state is ScrapeReviewState.Empty) { "请等待当前操作结束" }
                    body.string("title")?.let { title ->
                        vm.updateKeywords(ReviewKeyword(title, body.string("artist").orEmpty(), body.string("album").orEmpty()))
                    }
                    check(!vm.keyword.value.titleBlank) { "请输入歌名或搜索词" }
                    vm.startSourceDiagnostics()
                }
                "stopDiagnostics" -> vm.stopSourceDiagnostics()
                "cancelAi" -> vm.cancelAiMatching()
                "metadataSource", "lyricsSource" -> {
                    check(state is ScrapeReviewState.Review || state is ScrapeReviewState.Empty) { "请等待当前操作结束" }
                    val value = body.string("value")
                    if (action == "metadataSource") {
                        val source = CloudPlatformId.entries.firstOrNull { it.wire == value } ?: error("无效的歌曲信息来源")
                        vm.updateMetadataSource(source)
                    } else {
                        val source = CloudLyricsPlatformId.entries.firstOrNull { it.wire == value } ?: error("无效的歌词来源")
                        vm.updateLyricsSource(source)
                    }
                }
                "lrcApi" -> {
                    check(state is ScrapeReviewState.Review || state is ScrapeReviewState.Empty) { "请等待当前操作结束" }
                    lrcApiSettings.setBaseUrl(body.string("value").orEmpty())
                }
                "clearSavedDraft" -> {
                    check(state is ScrapeReviewState.Success) { "歌曲尚未写回" }
                    drafts.clear(id)
                }
                "search", "saveKeywords" -> {
                    check(state != ScrapeReviewState.Writing) { "写回正在进行" }
                    val title = body.string("title").orEmpty()
                    if (action == "search") require(title.isNotBlank()) { "请输入歌名或搜索词" }
                    else check(state is ScrapeReviewState.Review || state is ScrapeReviewState.Empty) { "请先加载审核候选" }
                    vm.updateKeywords(ReviewKeyword(title, body.string("artist").orEmpty(), body.string("album").orEmpty()))
                    if (action == "search") vm.search()
                }
                else -> {
                    val review = state as? ScrapeReviewState.Review ?: error("请先等待候选加载")
                    check(body["revision"]?.jsonPrimitive?.longOrNull == session.revision) { "候选已经变更，请重新确认" }
                    when (action) {
                        "matchAi" -> {
                            val input = workflow<JsonObject>("aiInput") { put("state", payload(review)) }
                            val seq = vm.beginAiMatching() ?: return@withLock snapshot(session)
                            return@withLock JsonObject(snapshot(session) + ("matchInput" to
                                JsonObject(input + ("seq" to kotlinx.serialization.json.JsonPrimitive(seq)))))
                        }
                        "finishAi" -> {
                            val seq = requireNotNull(body["seq"]?.jsonPrimitive?.intOrNull)
                            fun choice(key: String) = AiScrapeChoice(
                                body[key + "Index"]?.jsonPrimitive?.intOrNull?.takeIf { it in 0 until 12 },
                                body.string(key + "Reason").orEmpty().take(320),
                            )
                            val error = body.string("error")
                            vm.finishAiMatching(seq, if (error == null) AiScrapeDecision(choice("text"), choice("lyrics")) else null, error)
                        }
                        "retrySources" -> vm.retryFailedSources()
                        "text" -> vm.selectTextCandidate(index)
                        "textField" -> vm.selectTextFieldCandidate(
                            ReviewTextField.entries.firstOrNull { it.key == field } ?: error("无效字段"), index,
                        )
                        "cover" -> vm.selectCover(index)
                        "lyrics" -> vm.selectLyrics(index)
                        "toggle" -> vm.toggleField(field)
                        "edit" -> when (field) {
                            "title" -> vm.updateEditTitle(body.string("value").orEmpty())
                            "artist" -> vm.updateEditArtist(body.string("value").orEmpty())
                            "album" -> vm.updateEditAlbum(body.string("value").orEmpty())
                            else -> error("无效字段")
                        }
                        "lyricsPreview" -> {
                            val candidate = review.lyrics.items.getOrNull(index) ?: error("歌词候选已变更，请重新查看")
                            val preview = session.lyricPreviews.getOrNull(index)?.takeIf { session.lyrics === review.lyrics.items }
                                ?: lyricsCandidatePreview(candidate)
                            return@withLock buildJsonObject { put("text", preview.text ?: preview.snippet) }
                        }
                        "setChecked" -> {
                            val checked = body.getValue("checked").jsonPrimitive.boolean
                            val fields = if (checked) selectableFields(review) - review.checkedFields else review.checkedFields
                            fields.forEach(vm::toggleField)
                        }
                        "editFields" -> {
                            vm.updateEditTitle(body.string("title").orEmpty())
                            vm.updateEditArtist(body.string("artist").orEmpty())
                            vm.updateEditAlbum(body.string("album").orEmpty())
                        }
                        "apply" -> {
                            check(!review.retryingFailures) { "请等待失败来源重试完成" }
                            check(vm.aiState.value != ScrapeAiState.Matching) { "请先等待或取消 AI 匹配" }
                            vm.apply()
                        }
                        else -> error("未知的单曲审核操作")
                    }
                }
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
        val keyword = session.vm.keyword.value
        val sources = session.vm.searchSources.value
        val lrcApi = lrcApiSettings.readBaseUrl()
        val diagnostics = session.vm.diagnostics.value
        return buildJsonObject {
            put("revision", session.revision)
            put("songTitle", session.vm.currentSong?.title)
            put("titleQuery", keyword.title)
            put("artistQuery", keyword.artist)
            put("albumQuery", keyword.album)
            put("error", session.vm.applyError.value)
            put("draftWriteFailed", draftWriteFailed)
            put("lrcApi", lrcApi)
            put("metadataSource", sources.metadata.wire)
            put("lyricsSource", sources.lyrics.wire)
            putJsonArray("metadataKeys") { CloudPlatformId.entries.forEach { add(it.wire) } }
            putJsonArray("lyricsKeys") { CloudLyricsPlatformId.entries.forEach { add(it.wire) } }
            diagnostics.query?.let {
                put("diagnosticMetadata", diagnostics.sources.metadata.wire)
                put("diagnosticLyrics", diagnostics.sources.lyrics.wire)
            }
            putJsonObject("ai") {
                when (val ai = session.vm.aiState.value) {
                    ScrapeAiState.Idle -> Unit
                    ScrapeAiState.Matching -> put("running", true)
                    is ScrapeAiState.Failed -> put("error", ai.message)
                    is ScrapeAiState.Ready -> {
                        put("ready", true)
                        put("textIndex", ai.decision.text.index)
                        put("lyricsIndex", ai.decision.lyrics.index)
                        put("textReason", ai.decision.text.reason)
                        put("lyricsReason", ai.decision.lyrics.reason)
                    }
                }
            }
            val details = workflow<JsonObject>("single") {
                put("diagnostics", payload(diagnostics))
                put("sources", payload(sources))
                put("messages", payload(com.muses.player.core.network.ProviderFailureKind.entries.associate { it.name to it.message }))
                put("state", when (state) {
                    is ScrapeReviewState.Review -> payload(state)
                    is ScrapeReviewState.Empty -> payload(state.failures)
                    else -> JsonNull
                })
            }
            details.forEach { (k, v) -> put(k, v) }
            when (state) {
                ScrapeReviewState.Searching -> put("stage", "searching")
                ScrapeReviewState.Writing -> put("stage", "writing")
                is ScrapeReviewState.Empty -> {
                    put("stage", "empty")
                    if (state.reason == "暂无匹配") put("emptyReason", "未找到候选") else put("error", state.reason)
                }
                is ScrapeReviewState.Success -> {
                    put("stage", "success")
                    put("writtenId", session.vm.lastWrittenSongId)
                    put("nextId", state.nextSongId)
                    put("coverSkipped", state.coverSkipped)
                }
                is ScrapeReviewState.Review -> {
                    put("stage", "review")
                    if (session.lyrics !== state.lyrics.items) {
                        session.lyrics = state.lyrics.items
                        session.lyricPreviews = state.lyrics.items.map(::lyricsCandidatePreview)
                    }
                    putJsonArray("lyrics") {
                        for ((index, candidate) in state.lyrics.items.withIndex()) add(buildJsonObject {
                            val preview = session.lyricPreviews[index]
                            put("source", candidate.source)
                            put("kind", preview.kind)
                            put("snippet", preview.snippet)
                        })
                    }
                }
            }
        }
    }
}

private fun JsonObject.string(key: String): String? = this[key]?.jsonPrimitive?.contentOrNull
