package com.muses.player.feature.scrape

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.scrape.text.evaluateTextMatch
import com.muses.player.core.scrape.text.groupTextCandidates
import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch
import com.muses.player.core.scrape.editmeta.EditCloudMetaResult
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
                            val input = review.matchInput()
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
            put("metadataLabel", metadataSourceLabel(sources.metadata))
            put("lyricsSource", sources.lyrics.wire)
            put("lyricsLabel", lyricsSourceLabel(sources.lyrics))
            putJsonArray("metadataOptions") {
                for (source in CloudPlatformId.entries) add(buildJsonObject {
                    put("key", source.wire)
                    put("label", metadataSourceLabel(source))
                })
            }
            putJsonArray("lyricsOptions") {
                for (source in CloudLyricsPlatformId.entries) add(buildJsonObject {
                    put("key", source.wire)
                    put("label", lyricsSourceLabel(source))
                })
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
            putJsonObject("diagnostics") {
                put("running", diagnostics.running)
                put("error", diagnostics.error)
                val query = diagnostics.query
                if (query != null) {
                    put("query", listOf(query.title, query.artist.orEmpty(), query.album.orEmpty()).joinToString(" · "))
                    put("sources", "${metadataSourceLabel(diagnostics.sources.metadata)} / ${lyricsSourceLabel(diagnostics.sources.lyrics)}")
                }
                put("completed", diagnostics.rows.size)
                val byTarget = diagnostics.rows.associateBy { it.target }
                putJsonArray("rows") {
                    for (target in diagnostics.targets) add(buildJsonObject {
                        put("source", scrapeSourceLabel(target.source))
                        put("dimension", target.dimension.name)
                        byTarget[target]?.let { result ->
                            put("status", result.status.name)
                            put("imageChecked", result.imageChecked)
                            put("candidateCount", result.candidateCount)
                            put("elapsedMs", result.elapsedMs)
                            put("failure", result.failure?.kind?.message)
                            put("httpStatus", result.failure?.httpStatus)
                        }
                    })
                }
            }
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
                    put("message", state.message)
                }
                is ScrapeReviewState.Review -> {
                    put("stage", "review")
                    put("title", state.song.title)
                    put("artist", state.song.artist)
                    put("album", state.song.album)
                    put("resolvedTitle", state.resolvedTitle())
                    put("resolvedArtist", state.resolvedArtist())
                    put("resolvedAlbum", state.resolvedAlbum())
                    put("hasCurrentCover", !state.song.coverUri.isNullOrBlank())
                    put("restoredDraft", state.restoredDraft)
                    put("draftBaselineChanged", state.draftBaselineChanged)
                    put("sourcesChanged", state.sources != sources)
                    put("candidateSources", "歌曲信息与封面 · " + metadataSourceLabel(state.sources.metadata) +
                        "；歌词 · " + lyricsSourceLabel(state.sources.lyrics) + " + AMLL")
                    put("retryingSources", state.retryingFailures)
                    val failedSources = (state.text.failedSources + state.cover.failedSources + state.lyrics.failedSources).distinct()
                    put("failedSourceCount", failedSources.size)
                    putJsonArray("sourceFailures") {
                        for (message in describeScrapeFailures(EditCloudMetaResult(state.text, state.cover, state.lyrics))) add(message)
                    }
                    put("selectedText", state.selectedTextIndex)
                    put("selectedCover", state.selectedCoverIndex ?: -1)
                    put("selectedLyrics", state.selectedLyricsIndex ?: -1)
                    putJsonArray("checked") { state.checkedFields.forEach { add(it) } }
                    putJsonArray("available") { selectableFields(state).forEach { add(it) } }
                    put("defaultText", state.text.defaultIndex)
                    val query = OnlineTextQuery(state.song.id, state.keyword.title,
                        artist = state.keyword.artist, album = state.keyword.album, durationSec = state.song.reviewDurationSec())
                    val selected = state.selectedHit?.copy(title = state.resolvedTitle(), artist = state.resolvedArtist(), album = state.resolvedAlbum())
                    if (selected != null) {
                        val evidence = evaluateTextMatch(selected, query)
                        val sourceWarnings = ReviewTextField.entries.flatMap { field ->
                            if (state.editedValue(field) != null) emptyList() else state.fieldHit(field)?.let { hit ->
                                evaluateTextMatch(hit, query).warnings.filter { "版本" in it || field in state.textFieldIndices }
                                    .map { field.label + "来源：" + it }
                            }.orEmpty()
                        }
                        putJsonArray("reasons") { evidence.reasons.forEach { add(it) } }
                        putJsonArray("warnings") { (evidence.warnings + sourceWarnings).distinct().forEach { add(it) } }
                        put("requiresReview", evidence.requiresReview)
                    }
                    putJsonArray("fieldSources") {
                        for (field in ReviewTextField.entries) add(buildJsonObject {
                            val edited = state.editedValue(field) != null
                            put("index", if (edited) -1 else state.textFieldIndices[field] ?: state.selectedTextIndex)
                            put("source", if (edited) "手动编辑" else state.fieldHit(field)
                                ?.takeIf { !field.value(it).isNullOrBlank() }?.let { scrapeSourceLabel(it.source.wire) })
                        })
                    }
                    put("wholeTextSelected", state.textFieldIndices.isEmpty() && ReviewTextField.entries.all { state.editedValue(it) == null })
                    putJsonArray("text") {
                        for (hit in state.text.items) add(buildJsonObject {
                            put("title", hit.title)
                            put("artist", hit.artist)
                            put("album", hit.album)
                            put("versionInfo", hit.versionInfo)
                            put("durationLabel", candidateDurationLabel(hit.durationSec))
                            put("source", scrapeSourceLabel(hit.source.wire))
                            putJsonArray("warnings") { evaluateTextMatch(hit, query).warnings.forEach { add(it) } }
                        })
                    }
                    putJsonArray("textGroups") {
                        for (group in groupTextCandidates(state.text.items)) add(buildJsonObject {
                            putJsonArray("indices") { group.candidateIndices.forEach { add(it) } }
                            putJsonArray("releases") {
                                for (release in group.releases) add(buildJsonObject {
                                    putJsonArray("indices") { release.candidateIndices.forEach { add(it) } }
                                })
                            }
                        })
                    }
                    putJsonArray("covers") {
                        for (candidate in state.cover.items) add(buildJsonObject {
                            put("url", candidate.remoteUrl)
                            put("source", scrapeSourceLabel(candidate.source.wire))
                        })
                    }
                    if (session.lyrics !== state.lyrics.items) {
                        session.lyrics = state.lyrics.items
                        session.lyricPreviews = state.lyrics.items.map(::lyricsCandidatePreview)
                    }
                    putJsonArray("lyrics") {
                        for ((index, candidate) in state.lyrics.items.withIndex()) add(buildJsonObject {
                            val preview = session.lyricPreviews[index]
                            put("source", scrapeSourceLabel(candidate.source))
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

// 桥接当前候选的有限字段，文件路径、音源地址和凭据均不跨出审核会话。
private fun ScrapeReviewState.Review.matchInput(): JsonObject = buildJsonObject {
    put("original", buildJsonObject {
        put("title", song.title.take(200))
        put("artist", song.artist.orEmpty().take(200))
        put("album", song.album.orEmpty().take(200))
        put("durationSec", song.durationMs.takeIf { it > 0 }?.div(1000.0) ?: song.durationSec.toDouble())
        put("titleSource", song.metaSources?.title?.wire ?: "unknown")
        put("artistSource", song.metaSources?.artist?.wire ?: "unknown")
        put("albumSource", song.metaSources?.album?.wire ?: "unknown")
        put("lyricsExcerpt", lyricsExcerpt(song.lyrics.orEmpty()))
    })
    put("search", buildJsonObject {
        put("title", keyword.title.take(200))
        put("artist", keyword.artist.take(200))
        put("album", keyword.album.take(200))
    })
    putJsonArray("textCandidates") {
        text.items.take(12).forEach { hit ->
            add(buildJsonObject {
                put("title", hit.title.orEmpty().take(200))
                put("artist", hit.artist.orEmpty().take(200))
                put("album", hit.album.orEmpty().take(200))
                put("source", hit.source.wire)
                com.muses.player.core.scrape.text.validTextDuration(hit.durationSec)?.let { put("durationSec", it) }
                hit.recordingId?.let { put("recordingId", it.take(200)) }
                hit.releaseId?.let { put("releaseId", it.take(200)) }
                hit.versionInfo?.let { put("versionInfo", it.take(200)) }
            })
        }
    }
    putJsonArray("lyricsCandidates") {
        lyrics.items.take(12).forEach { hit ->
            add(buildJsonObject {
                put("source", hit.source.take(40))
                put("format", hit.format.take(40))
                put("excerpt", lyricsExcerpt(hit.text))
            })
        }
    }
}

private fun lyricsExcerpt(text: String): String =
    if (text.length <= 1400) text else text.take(1000) + "\n（中间内容已省略）\n" + text.takeLast(400)
