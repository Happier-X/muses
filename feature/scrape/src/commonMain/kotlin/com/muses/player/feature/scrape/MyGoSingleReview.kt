package com.muses.player.feature.scrape

import com.muses.player.core.ai.AiScrapeMatcher
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch
import com.muses.player.core.scrape.editmeta.EditDimKey
import com.muses.player.core.scrape.editmeta.EditCloudMetaResult
import com.muses.player.core.scrape.editmeta.CloudPlatformId
import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId
import com.muses.player.core.scrape.international.LrcApiSettingsStore
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.writeback.CoverBytesFetcher
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlin.io.encoding.Base64
import kotlin.random.Random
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
    private val aiMatcher: AiScrapeMatcher,
    private val coverFetcher: CoverBytesFetcher,
    private val drafts: ScrapeReviewDraftStore,
    private val settings: SettingsRepository,
    private val credentials: CredentialsRepository,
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
        var approvedCoverUrl: String? = null
        var approvedCover: ByteArray? = null
        var previewedCoverUrl: String? = null
        var previewedCover: ByteArray? = null
        var previewToken: Long? = null
    }

    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {
        val id = requireNotNull(body.string("id")) { "缺少曲目编号" }
        val action = body.string("action").orEmpty()
        if (action == "previewCover") return@withContext previewCover(id, body["revision"]?.jsonPrimitive?.longOrNull)
        actions.withLock {
            if (action == "open" && active?.id != id) {
                check(active?.vm?.state?.value != ScrapeReviewState.Writing) { "请等待当前歌曲写回完成" }
                val song = songs.getSong(id) ?: error("歌曲已不在曲库中")
                require(song.sourceType != SourceType.ONLINE) { "在线曲目无法写回标签" }
                val ids = queue.load().map { it.songId }
                active?.scope?.cancel()
                val scope = CoroutineScope(SupervisorJob() + dispatcher)
                val vm = ScrapeReviewViewModel(id, ids.joinToString(","), search, songs, orchestrator, queue,
                    aiMatcher, { readScrapeAiConfig(settings, credentials) }, draftStore = drafts, workerScope = scope)
                active = Session(id, scope, vm)
                scope.launch {
                    vm.state.collect { state ->
                        if (state is ScrapeReviewState.Success) onSaved(id)
                    }
                }
            }
            val session = active?.takeIf { it.id == id } ?: error("审核页已切换，请重新打开")
            val vm = session.vm
            val state = current(session)
            val index = body["index"]?.jsonPrimitive?.intOrNull ?: -1
            val field = body.string("field").orEmpty()
            when (action) {
                "", "open" -> Unit
                "diagnose" -> {
                    check(state is ScrapeReviewState.Review || state is ScrapeReviewState.Empty) { "请等待当前操作结束" }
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
                    else check(state is ScrapeReviewState.Review) { "请先加载审核候选" }
                    vm.updateKeywords(ReviewKeyword(title, body.string("artist").orEmpty(), body.string("album").orEmpty()))
                    if (action == "search") vm.search()
                }
                else -> {
                    val review = state as? ScrapeReviewState.Review ?: error("请先等待候选加载")
                    check(body["revision"]?.jsonPrimitive?.longOrNull == session.revision) { "候选已经变更，请重新确认" }
                    when (action) {
                        "matchAi" -> vm.matchWithAi()
                        "retrySources" -> vm.retryFailedSources()
                        "text" -> vm.selectTextCandidate(index)
                        "textField" -> vm.selectTextFieldCandidate(
                            ReviewTextField.entries.firstOrNull { it.key == field } ?: error("无效字段"), index,
                        )
                        "cover" -> vm.selectCover(index)
                        "approveCover" -> {
                            val token = body["token"]?.jsonPrimitive?.longOrNull
                            val url = review.selectedCover?.remoteUrl
                            check(token != null && token == session.previewToken && url != null && url == session.previewedCoverUrl) {
                                "封面候选已变更，请重新查看"
                            }
                            session.approvedCoverUrl = url
                            session.approvedCover = requireNotNull(session.previewedCover)
                            if ("cover" !in review.checkedFields) vm.toggleField("cover")
                        }
                        "lyrics" -> vm.selectLyrics(index)
                        "toggle" -> vm.toggleField(field)
                        "edit" -> when (field) {
                            "title" -> vm.updateEditTitle(body.string("value").orEmpty())
                            "artist" -> vm.updateEditArtist(body.string("value").orEmpty())
                            "album" -> vm.updateEditAlbum(body.string("value").orEmpty())
                            else -> error("无效字段")
                        }
                        "previewLyrics" -> return@withLock buildJsonObject { put("lyrics", review.selectedLyrics?.text) }
                        "apply" -> {
                            check(!review.retryingFailures) { "请等待失败来源重试完成" }
                            check(vm.aiState.value != ScrapeAiState.Matching) { "请先等待或取消 AI 匹配" }
                            val image = if ("cover" in review.checkedFields) {
                                val url = review.selectedCover?.remoteUrl
                                check(url != null && url == session.approvedCoverUrl) { "请先查看并确认所选封面" }
                                requireNotNull(session.approvedCover) { "封面预览已失效" }
                            } else null
                            vm.apply(image)
                        }
                        else -> error("未知的单曲审核操作")
                    }
                }
            }
            snapshot(session)
        }
    }

    private suspend fun previewCover(id: String, expected: Long?): JsonObject {
        val session = active?.takeIf { it.id == id } ?: error("审核页已切换")
        val review = current(session) as? ScrapeReviewState.Review ?: error("请先等待候选加载")
        check(session.revision == expected) { "候选已经变更，请重新查看" }
        val url = review.selectedCover?.remoteUrl ?: error("请先选择封面候选")
        check(url.startsWith("https://") || url.startsWith("http://")) { "候选封面地址不可用" }
        val bytes = requireNotNull(coverFetcher.fetch(url)?.takeIf { it.isNotEmpty() }) { "候选封面无法读取" }
        check(active === session && current(session) === review) { "候选已经变更，请重新查看" }
        val token = Random.nextLong(1, 1L shl 51)
        session.previewedCoverUrl = url
        session.previewedCover = bytes
        session.previewToken = token
        return buildJsonObject {
            put("image", Base64.Default.encode(bytes))
            put("token", token)
        }
    }

    private fun current(session: Session): ScrapeReviewState {
        val state = session.vm.state.value
        if (session.state !== state) {
            session.state = state
            session.revision = ++revision
            if (state is ScrapeReviewState.Searching) {
                session.approvedCover = null
                session.approvedCoverUrl = null
                session.previewedCover = null
                session.previewedCoverUrl = null
                session.previewToken = null
            }
        }
        return state
    }

    private suspend fun snapshot(session: Session): JsonObject {
        val draftWriteFailed = !drafts.awaitPendingWrites(session.id)
        val state = current(session)
        val keyword = session.vm.keyword.value
        val sources = session.vm.searchSources.value
        val lrcApi = lrcApiSettings.readBaseUrl()
        val diagnostics = session.vm.diagnostics.value
        return buildJsonObject {
            put("revision", session.revision)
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
                        put("suggested", ai.decision.text.index != null || ai.decision.lyrics.index != null)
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
                    put("query", listOfNotNull(query.title, query.artist, query.album).joinToString(" · "))
                    put("sources", "${metadataSourceLabel(diagnostics.sources.metadata)} / ${lyricsSourceLabel(diagnostics.sources.lyrics)}")
                }
                put("completed", diagnostics.rows.size)
                val byTarget = diagnostics.rows.associateBy { it.target }
                putJsonArray("rows") {
                    for (target in diagnostics.targets) add(buildJsonObject {
                        put("source", scrapeSourceLabel(target.source))
                        put("dimension", when (target.dimension) {
                            EditDimKey.TEXT -> "歌曲信息"
                            EditDimKey.COVER -> "封面"
                            EditDimKey.LYRICS -> "歌词"
                        })
                        put("summary", byTarget[target]?.let(::diagnosticSummary)
                            ?: if (diagnostics.running) "等待结果" else "未执行")
                    })
                }
            }
            when (state) {
                ScrapeReviewState.Searching -> put("stage", "searching")
                ScrapeReviewState.Writing -> put("stage", "writing")
                is ScrapeReviewState.Empty -> {
                    put("stage", "empty")
                    put("error", state.reason)
                }
                is ScrapeReviewState.Success -> {
                    put("stage", "success")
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
                    put("candidateSources", "${metadataSourceLabel(state.sources.metadata)} / ${lyricsSourceLabel(state.sources.lyrics)}")
                    put("retryingSources", state.retryingFailures)
                    put("canRetrySources", (state.text.failedSources + state.cover.failedSources + state.lyrics.failedSources).isNotEmpty())
                    putJsonArray("sourceFailures") {
                        for (message in describeScrapeFailures(EditCloudMetaResult(state.text, state.cover, state.lyrics))) add(message)
                    }
                    put("coverApproved", state.selectedCover?.remoteUrl?.let { it == session.approvedCoverUrl } == true)
                    put("selectedText", state.selectedTextIndex)
                    put("selectedCover", state.selectedCoverIndex ?: -1)
                    put("selectedLyrics", state.selectedLyricsIndex ?: -1)
                    putJsonArray("checked") { state.checkedFields.forEach { add(it) } }
                    putJsonArray("available") { selectableFields(state).forEach { add(it) } }
                    putJsonArray("text") {
                        for (hit in state.text.items) add(buildJsonObject {
                            put("label", listOfNotNull(hit.title, hit.artist, hit.album, hit.versionInfo).joinToString(" · "))
                            put("source", hit.source.wire)
                        })
                    }
                    putJsonArray("covers") { state.cover.items.forEach { add(it.source.wire) } }
                    putJsonArray("lyrics") { state.lyrics.items.forEach { add(it.source + " · " + it.format) } }
                }
            }
        }
    }
}

private fun JsonObject.string(key: String): String? = this[key]?.jsonPrimitive?.contentOrNull
