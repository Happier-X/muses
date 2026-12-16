package com.muses.player.feature.scrape

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 通过 MyGo 使用原刮削队列和匹配流程。 */
class MyGoScrape(
    private val store: ScrapeQueueStore,
    textMatcher: TextMetaMatcher,
    coverMatcher: CoverMatcher,
    orchestrator: WritebackOrchestrator,
    private val songs: SongRepository,
) {
    private val dispatcher = Dispatchers.Default.limitedParallelism(1)
    private val scope = CoroutineScope(SupervisorJob() + dispatcher)
    private val viewModel = ScrapeViewModel(store, textMatcher, coverMatcher, orchestrator, songs, scope)
    private val actions = Mutex()

    suspend fun request(action: String? = null, id: String? = null): JsonObject = withContext(dispatcher) {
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
                else -> error("未知的刮削操作")
            }
            snapshot()
        }
    }

    private fun requireQueue() {
        check(viewModel.pageState.value == ScrapePageState.Queue) { "请先返回待匹配队列" }
    }

    private suspend fun snapshot(): JsonObject {
        val state = viewModel.pageState.value
        val ids = if (state == ScrapePageState.Queue) store.load().map { it.songId } else emptyList()
        val tracks = if (ids.isEmpty()) emptyMap() else songs.getSongs(ids)
        val titles = viewModel.queueTitles.value
        return buildJsonObject {
            put("error", viewModel.errorMessage.value)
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
                else -> error("刮削队列正在处理")
            }
        }
    }
}
