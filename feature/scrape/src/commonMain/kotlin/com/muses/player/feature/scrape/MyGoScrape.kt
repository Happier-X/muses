package com.muses.player.feature.scrape

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.writeback.CoverBytesFetcher
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlin.io.encoding.Base64
import kotlin.random.Random
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 通过 MyGo 使用原刮削队列和匹配流程。 */
class MyGoScrape(
    private val store: ScrapeQueueStore,
    textMatcher: TextMetaMatcher,
    coverMatcher: CoverMatcher,
    private val orchestrator: WritebackOrchestrator,
    private val songs: SongRepository,
    private val coverFetcher: CoverBytesFetcher,
) {
    private val dispatcher = Dispatchers.Default.limitedParallelism(1)
    private val scope = CoroutineScope(SupervisorJob() + dispatcher)
    private val viewModel = ScrapeViewModel(store, textMatcher, coverMatcher, orchestrator, songs, scope)
    private val actions = Mutex()
    private var previewRevision = Random.nextLong(1L shl 51)
    private var lastPreview: ScrapePageState.Preview? = null
    private data class ReviewedCover(val bytes: ByteArray, val token: Long)

    private val reviewedCovers = linkedMapOf<String, ReviewedCover>()
    private val writeableFields = setOf("title", "artist", "album", "lyrics", "cover")
    private data class HistoryReview(val token: Long, val preview: WritebackOrchestrator.HistoryPreview)
    private var historyReview: HistoryReview? = null
    private var historyRestoring = false
    private var historyVersion = 0
    private var historyMessage: String? = null

    suspend fun request(body: JsonObject): JsonObject {
        val action = body["action"]?.jsonPrimitive?.contentOrNull
        val id = body["id"]?.jsonPrimitive?.contentOrNull
        val revision = body["revision"]?.jsonPrimitive?.longOrNull
        if (action == "reviewCover") return reviewCover(requireNotNull(id), revision)
        if (action in setOf("history", "historyPreview", "historyCover", "restoreHistory")) {
            return historyRequest(requireNotNull(action), body)
        }
        val fields = body["fields"]?.jsonObject?.mapValues { (_, values) ->
            values.jsonArray.map { it.jsonPrimitive.content }.toSet()
        }.orEmpty()
        val covers = body["coverTokens"]?.jsonObject?.mapValues { (_, token) -> token.jsonPrimitive.longOrNull }.orEmpty()
        return request(action, id, revision, fields, covers)
    }

    private suspend fun request(
        action: String?,
        id: String?,
        revision: Long?,
        fields: Map<String, Set<String>>,
        coverTokens: Map<String, Long?>,
    ): JsonObject = withContext(dispatcher) {
        viewModel.initialLoad.join()
        actions.withLock {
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
                "queue" -> viewModel.backToQueue()
                "retry" -> viewModel.retrySingle(requireNotNull(id))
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
                    check(revision == revisionOf(preview) && !viewModel.undoing.value) { "匹配预览已变更，请刷新后重新确认" }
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
                    val covers = fields.filterValues { "cover" in it }.keys.associateWith { songId ->
                        val cover = reviewedCovers[songId]
                        val title = current[songId]?.title ?: "曲目"
                        check(cover != null && cover.token == coverTokens[songId]) { "「$title」的封面预览已失效，请重新查看并确认" }
                        cover.bytes
                    }
                    viewModel.setWritebackSelection(fields)
                    viewModel.confirmWriteback(covers)
                }
                "stopWriteback" -> viewModel.cancelWriteback()
                "undo" -> {
                    check(!historyRestoring && !viewModel.undoing.value && viewModel.pageState.value !is ScrapePageState.Writing &&
                        viewModel.pageState.value !is ScrapePageState.Matching) { "请等待当前操作结束" }
                    viewModel.reloadQueue().join()
                    val result = viewModel.pageState.value as? ScrapePageState.Result
                    val journal = viewModel.pendingUndo.value
                    check(!id.isNullOrBlank() && journal?.journalId == id) { "撤销记录已变更，请刷新后重新确认" }
                    viewModel.dismissError()
                    if (result?.journalId == id) viewModel.undoLastWriteback()
                    else viewModel.undoPendingJournal()
                }
                else -> error("未知的刮削操作")
            }
            snapshot()
        }
    }

    suspend fun request(): JsonObject = request(null, null, null, emptyMap(), emptyMap())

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
                    if (result.reverted > 0) historyVersion++
                    historyMessage = if (result.failed > 0 || result.reverted != 1) {
                        "历史恢复未完成，记录已保留，请核对文件后重试"
                    } else "已恢复标签，恢复前的状态已保存为新版本"
                    viewModel.reloadQueue().join()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    historyMessage = e.message ?: "历史恢复失败，原记录已保留"
                } finally {
                    historyRestoring = false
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
            preview.revision == null -> "当前文件无法核对版本，暂不能恢复"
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
        put("title", current.title)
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
            change("title", "歌名", current.title, target.title)
            change("artist", "艺术家", current.artist, target.artist)
            change("album", "专辑", current.album, target.album)
            change("lyrics", "歌词", current.lyrics?.take(300), target.lyrics?.take(300))
        }
        if ("cover" in fields) {
            val cover = entry.coverSnapshot
            put("coverDescription", when {
                !entry.coverWritten -> "只恢复曲库的封面显示地址"
                cover == null -> "没有可靠的主封面快照"
                cover.isEmpty() -> "恢复为无内嵌封面"
                else -> "恢复保存的主封面"
            })
            put("hasHistoricalCover", entry.coverWritten && !cover.isNullOrEmpty())
            put("hasCurrentCover", !current.coverUri.isNullOrBlank())
        }
    }

    suspend fun refreshAfterSingleWriteback(songId: String) = withContext(dispatcher) {
        actions.withLock { viewModel.refreshAfterExternalWriteback(songId) }
    }

    private suspend fun reviewCover(id: String, revision: Long?): JsonObject = withContext(dispatcher) {
        val (url, cached) = actions.withLock {
            val item = coverCandidate(id, revision)
            requireNotNull(item.coverUrl) to reviewedCovers[id]
        }
        val reviewed = cached ?: run {
            val bytes = requireNotNull(coverFetcher.fetch(url)?.takeIf { it.isNotEmpty() && it.size <= ScrapeHttp.MAX_COVER_BYTES }) {
                "候选封面无法读取，请稍后重试"
            }
            ReviewedCover(bytes, Random.nextLong(1, 1L shl 51))
        }
        val accepted = actions.withLock {
            coverCandidate(id, revision)
            val current = reviewedCovers.remove(id) ?: reviewed
            while (reviewedCovers.isNotEmpty() && reviewedCovers.values.sumOf { it.bytes.size } + current.bytes.size > 2 * ScrapeHttp.MAX_COVER_BYTES) {
                reviewedCovers.remove(reviewedCovers.keys.first())
            }
            reviewedCovers[id] = current
            current
        }
        buildJsonObject {
            put("image", Base64.Default.encode(accepted.bytes))
            put("token", accepted.token)
        }
    }

    private fun coverCandidate(id: String, revision: Long?): PreviewCandidate {
        val preview = viewModel.pageState.value as? ScrapePageState.Preview ?: error("匹配预览已变更，请重新查看")
        check(revision == revisionOf(preview)) { "匹配预览已变更，请重新查看" }
        val item = preview.items.firstOrNull { it.songId == id && "cover" in it.availableFields() }
            ?: error("没有可替换的封面候选")
        check(item.coverUrl?.let { it.startsWith("https://") || it.startsWith("http://") } == true) { "候选封面地址不可用" }
        return item
    }

    private fun revisionOf(preview: ScrapePageState.Preview): Long {
        if (lastPreview !== preview) {
            lastPreview = preview
            previewRevision++
            reviewedCovers.clear()
        }
        return previewRevision
    }

    private fun requireQueue() {
        check(viewModel.pageState.value == ScrapePageState.Queue) { "请先返回待匹配队列" }
        check(!historyRestoring) { "请等待历史恢复完成" }
    }

    private suspend fun snapshot(): JsonObject {
        val state = viewModel.pageState.value
        if (state !is ScrapePageState.Preview) {
            lastPreview = null
            reviewedCovers.clear()
        }
        val ids = if (state == ScrapePageState.Queue) store.load().map { it.songId } else emptyList()
        val tracks = if (ids.isEmpty()) emptyMap() else songs.getSongs(ids)
        val titles = viewModel.queueTitles.value
        val undoing = viewModel.undoing.value
        val journal = if (undoing || state is ScrapePageState.Writing || state is ScrapePageState.Matching) null
            else orchestrator.getCurrentRollbackJournal()?.takeIf { it.entries.isNotEmpty() }
        return buildJsonObject {
            put("error", viewModel.errorMessage.value)
            put("undoing", undoing || historyRestoring)
            journal?.let {
                put("undoId", it.journalId)
                put("undoCount", it.entries.size)
                put("unconfirmedCount", it.entries.count { entry -> !entry.fileSaved })
            }
            when (state) {
                ScrapePageState.Queue -> {
                    put("stage", "queue")
                    putJsonArray("tracks") {
                        for (id in ids) tracks[id]?.let { song ->
                            add(buildJsonObject {
                                put("id", song.id)
                                put("title", song.title)
                                put("artist", song.artist)
                                put("album", song.album)
                                put("hasCover", !song.coverUri.isNullOrBlank())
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
                            put("title", item.currentTitle)
                            put("artist", item.currentArtist)
                            put("album", item.currentAlbum)
                            put("matchedTitle", item.matchedTitle)
                            put("matchedArtist", item.matchedArtist)
                            put("matchedAlbum", item.matchedAlbum)
                            put("hasLyrics", !item.matchedLyrics.isNullOrBlank())
                            put("hasCover", !item.coverUrl.isNullOrBlank())
                            put("hasCurrentCover", !item.currentCoverUri.isNullOrBlank())
                            putJsonArray("fields") {
                                for (field in item.availableFields().intersect(writeableFields)) add(field)
                            }
                        })
                    }
                    val failed = viewModel.throttledIds.value.toSet()
                    putJsonArray("unmatched") {
                        for (id in (state.noMatchIds + failed).distinct()) add(buildJsonObject {
                            put("id", id)
                            put("title", titles[id] ?: "待刮削歌曲")
                            put("reason", if (id in failed) "网络请求失败" else "未找到候选")
                        })
                    }
                }
                is ScrapePageState.Writing -> {
                    put("stage", "writing")
                    put("total", state.count)
                }
                is ScrapePageState.Result -> {
                    put("stage", "result")
                    putJsonArray("results") {
                        for (item in state.results) add(buildJsonObject {
                            put("id", item.songId)
                            put("title", state.titles[item.songId] ?: "曲目")
                            put("status", item.status.wire)
                            put("error", item.error ?: item.fileResult.message)
                            put("libraryUpdated", item.libraryUpdated)
                            put("coverSkipped", item.coverSkipped)
                        })
                    }
                }
            }
        }
    }
}
