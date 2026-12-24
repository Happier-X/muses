package com.muses.player.core.scrape.editmeta
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.scrape.cover.CoverProvider
import com.muses.player.core.scrape.text.rankTextHits
import com.muses.player.core.network.ProviderFailureKind
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.ProviderTimeoutException
import com.muses.player.core.network.providerFailureKind
import com.muses.player.core.network.captureProviderFailures
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withTimeoutOrNull

/**
 * 编辑页强制云端搜索 + 多候选编排（规格书 = src/features/editMeta/searchEditCloudMeta.ts + types.ts）。
 *
 * 与播放静默 matchOnline* 分离：不读负缓存 / 不做 not-needed 早退 / 不做补空过滤。
 * 不写库、不落盘、不碰播放状态。
 *
 * 歌词维度：按 PRD 边界，具体歌词 provider（含 AMLL 聚合库）由调用方通过
 * [LyricsSearchPort] 注入；本类只负责编排（收集/去重/粗排/截断）。
 */

// ── 类型（editMeta/types.ts 逐项对齐）────────────────────

/** 云端元信息来源平台（MusicTag 式选择） */
enum class CloudPlatformId(val wire: String) {
    ALL("all"), WY("wy"), TX("tx"), KG("kg"), KW("kw"), MG("mg"), ITUNES("itunes"), GD("gdstudio"), MUSICBRAINZ("musicbrainz"), LRCAPI("lrcapi"),
}

/** 云端歌词来源平台（无 iTunes，有 LRCLIB） */
enum class CloudLyricsPlatformId(val wire: String) {
    ALL("all"), WY("wy"), TX("tx"), KG("kg"), KW("kw"), MG("mg"), LRCLIB("lrclib"), GD("gdstudio"), LRCAPI("lrcapi"),
}

/** 云端搜索维度 */
enum class EditDimKey { TEXT, COVER, LYRICS }

/** 编辑页云端查询：以当前表单/种子字段为关键词，强制搜索 */
@kotlinx.serialization.Serializable
data class EditCloudMetaQuery(
    val songId: String,
    val title: String,
    val artist: String? = null,
    val album: String? = null,
    /** 秒；歌词源可用 */
    val durationSec: Double? = null,
)

enum class EditDimStatus(val wire: String) {
    OK("ok"), NO_MATCH("no-match"), NETWORK("network"), ABORTED("aborted"),
}

/** 单维候选结果 */
@kotlinx.serialization.Serializable
data class EditDimResult<T>(
    val status: EditDimStatus,
    val items: List<T>,
    /** 最优下标；无结果为 0 */
    val defaultIndex: Int = 0,
    /** 成功候选仍可使用；这些来源请求失败，可以重试。 */
    val failedSources: List<String> = emptyList(),
    val sourceFailures: List<EditSourceFailure> = emptyList(),
)

@kotlinx.serialization.Serializable
data class EditSourceFailure(val source: String, val kind: ProviderFailureKind, val httpStatus: Int? = null)

private fun sourceFailure(source: String, error: Exception) =
    EditSourceFailure(source, providerFailureKind(error), (error as? ProviderHttpException)?.status)

@kotlinx.serialization.Serializable
data class EditCoverCandidate(
    val remoteUrl: String,
    val source: com.muses.player.core.scrape.cover.OnlineCoverSource,
)

/** 歌词候选格式与来源 wire 值（features/lyrics/providers/types.ts 对齐） */
@kotlinx.serialization.Serializable
data class EditLyricsCandidate(
    val text: String,
    val format: String,
    val source: String,
    val translationText: String? = null,
)

@kotlinx.serialization.Serializable
data class EditCloudMetaResult(
    val text: EditDimResult<TextMetaHit>,
    val cover: EditDimResult<EditCoverCandidate>,
    val lyrics: EditDimResult<EditLyricsCandidate>,
)

@kotlinx.serialization.Serializable
data class SearchOptions(
    /** 每维最多保留候选数，默认 50，覆盖五个文本平台各自返回的前 10 条。 */
    val maxCandidates: Int? = null,
    /** 限定元信息来源平台（文本+封面）；默认全部平台混合 */
    val platform: CloudPlatformId = CloudPlatformId.ALL,
    /** 限定歌词来源平台；默认全部歌词平台 */
    val lyricsPlatform: CloudLyricsPlatformId = CloudLyricsPlatformId.ALL,
    /** 仅搜索指定维度；默认全部 */
    val dimensions: Set<EditDimKey> = setOf(EditDimKey.TEXT, EditDimKey.COVER, EditDimKey.LYRICS),
)

// ── 歌词 provider 接口缝（具体实现属歌词域，本任务不接线）──

/** 单条歌词命中 */
@kotlinx.serialization.Serializable
data class LyricsHit(
    val text: String,
    val format: String,
    val translationText: String? = null,
)

/** 歌词搜索端口：id 形如 wy/tx/qrc/lrclib/amll */
interface LyricsSearchPort {
    val id: String

    suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit?
}

/** 用户中止信号（对应 Web AbortSignal）：检查点抛出 [EditSearchAbortedException] */
fun interface AbortSignal {
    fun isAborted(): Boolean
}

/** 中止异常（Web AbortError 对应物） */
class EditSearchAbortedException : CancellationException("aborted")

// ── 编排器 ────────────────────────────────────────────────

class EditCloudMetaSearch(
    private val textProviders: List<com.muses.player.core.scrape.text.TextMetaProvider>,
    private val coverProviders: List<CoverProvider>,
    /**
     * 歌词 provider 全集（id → 端口）；平台过滤后参与。
     * AMLL 聚合库（TTML）应作为独立端口注入，始终参与、不随平台过滤。
     */
    private val lyricsPorts: List<LyricsSearchPort> = emptyList(),
    private val diagnosticCoverProbe: (suspend (String) -> Unit)? = null,
) {

    companion object {
        /** 审核页保留多个版本供人工选择。 */
        const val DEFAULT_MAX_CANDIDATES: Int = 50
        const val AMLL_PORT_ID: String = "amll"
    }

    fun diagnosticTargets(options: SearchOptions = SearchOptions()): List<SourceDiagnosticTarget> =
        workflow<List<String>>("sources") {
            put("options", payload(options))
            putJsonObject("ports") {
                put("TEXT", payload(textProviders.map { it.id.wire }))
                put("COVER", payload(coverProviders.map { it.id.wire }))
                put("LYRICS", payload(lyricsPorts.map { it.id }))
            }
        }.distinct().map { SourceDiagnosticTarget(it.substringAfter(':'), EditDimKey.valueOf(it.substringBefore(':'))) }

    suspend fun diagnose(
        query: EditCloudMetaQuery,
        options: SearchOptions = SearchOptions(),
        nowMs: () -> Long = { System.nanoTime() / 1_000_000 },
        onResult: (SourceDiagnosticResult) -> Unit,
    ) = kotlinx.coroutines.withContext(com.muses.player.core.network.ProviderDiagnosticContext) {
        require(query.title.isNotBlank() && query.songId.isNotBlank())
        for (target in diagnosticTargets(options)) {
            kotlinx.coroutines.currentCoroutineContext().ensureActive()
            val started = nowMs()
            var checkingImage = false
            val row = try {
                val result = requestSource {
                    val engine = EditCloudMetaSearch(
                        textProviders.filter { target.dimension == EditDimKey.TEXT && it.id.wire == target.source },
                        coverProviders.filter { target.dimension == EditDimKey.COVER && it.id.wire == target.source },
                        lyricsPorts.filter { target.dimension == EditDimKey.LYRICS && it.id == target.source },
                    )
                    val all = engine.search(query, SearchOptions(maxCandidates = 50, dimensions = setOf(target.dimension)))
                    val dim = when (target.dimension) {
                        EditDimKey.TEXT -> all.text
                        EditDimKey.COVER -> all.cover
                        EditDimKey.LYRICS -> all.lyrics
                    }
                    var status = when (dim.status) {
                        EditDimStatus.OK -> SourceDiagnosticStatus.OK
                        EditDimStatus.NO_MATCH -> SourceDiagnosticStatus.NO_MATCH
                        else -> SourceDiagnosticStatus.FAILED
                    }
                    if (target.dimension == EditDimKey.COVER && all.cover.items.isNotEmpty()) {
                        val probe = diagnosticCoverProbe
                        if (probe == null) status = SourceDiagnosticStatus.UNVERIFIED
                        else {
                            checkingImage = true
                            all.cover.items.forEach { probe(it.remoteUrl) }
                        }
                    }
                    SourceDiagnosticResult(target, status, 0, dim.items.size, dim.sourceFailures.firstOrNull(), checkingImage)
                }
                result
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                SourceDiagnosticResult(target, SourceDiagnosticStatus.FAILED, 0, failure = sourceFailure(target.source, e), imageChecked = checkingImage)
            }
            kotlinx.coroutines.currentCoroutineContext().ensureActive()
            onResult(row.copy(elapsedMs = (nowMs() - started).coerceAtLeast(0)))
        }
    }

    private class SourceResponse<T>(val value: T)

    /** 只折叠本次来源请求的超时，外层重搜取消仍正常传播。 */
    private suspend fun <T> requestSource(block: suspend () -> T): T {
        val response = withTimeoutOrNull(30_000L) { SourceResponse(captureProviderFailures(block)) }
            ?: throw ProviderTimeoutException()
        return response.value
    }

    private fun <T> emptyDim(): EditDimResult<T> = EditDimResult(EditDimStatus.NO_MATCH, emptyList())

    private suspend fun <P, T> collect(
        providers: List<P>, limit: Int, signal: AbortSignal?, id: (P) -> String,
        finish: (List<T>) -> List<T> = { it }, fetch: suspend (P) -> List<T>,
    ): EditDimResult<T> {
        val items = linkedSetOf<T>()
        val urls = mutableSetOf<String>()
        val errors = mutableListOf<EditSourceFailure>()
        var aborted = false
        for (p in providers) {
            if (items.size >= limit) break
            try {
                if (signal?.isAborted() == true) throw EditSearchAbortedException()
                val hits = fetch(p)
                if (signal?.isAborted() == true) throw EditSearchAbortedException()
                hits.filterTo(items) { it !is EditCoverCandidate || urls.add(it.remoteUrl.lowercase()) }
            } catch (e: EditSearchAbortedException) {
                aborted = true
                break
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                errors += sourceFailure(id(p), e)
            }
        }
        val rows = finish(items.toList())
        val status = when {
            rows.isNotEmpty() -> EditDimStatus.OK
            aborted -> EditDimStatus.ABORTED
            errors.isNotEmpty() -> EditDimStatus.NETWORK
            else -> EditDimStatus.NO_MATCH
        }
        return EditDimResult(status, rows, failedSources = errors.map { it.source }.distinct(), sourceFailures = errors.distinct())
    }

    private inline fun <reified T> candidate(dimension: EditDimKey, hit: T?): List<T> =
        if (hit == null) emptyList() else listOfNotNull(workflow<T?>("candidate") {
            put("dimension", dimension.name)
            put("hit", payload(hit))
        })

    suspend fun retryFailed(
        query: EditCloudMetaQuery,
        previous: EditCloudMetaResult,
        signal: AbortSignal? = null,
    ): EditCloudMetaResult {
        val retry = EditCloudMetaSearch(
            textProviders.filter { it.id.wire in previous.text.failedSources },
            coverProviders.filter { it.id.wire in previous.cover.failedSources },
            lyricsPorts.filter { it.id in previous.lyrics.failedSources },
        ).search(query, signal = signal)
        return EditCloudMetaResult(
            appendRetryResults(previous.text, retry.text),
            appendRetryResults(previous.cover, retry.cover),
            appendRetryResults(previous.lyrics, retry.lyrics),
        )
    }

    private fun <T> appendRetryResults(previous: EditDimResult<T>, retry: EditDimResult<T>): EditDimResult<T> {
        if (previous.failedSources.isEmpty()) return previous
        val items = (previous.items + retry.items).distinct()
        return retry.copy(
            status = if (items.isNotEmpty()) EditDimStatus.OK else retry.status,
            items = items,
            defaultIndex = if (previous.items.isNotEmpty()) previous.defaultIndex else retry.defaultIndex,
        )
    }

    /**
     * 并行拉取文本 / 封面 / 歌词多候选（编辑强制搜）。
     */
    suspend fun search(
        query: EditCloudMetaQuery,
        options: SearchOptions = SearchOptions(),
        signal: AbortSignal? = null,
    ): EditCloudMetaResult {
        val title = query.title.trim()
        val songId = query.songId.trim()
        val max = maxOf(1, options.maxCandidates ?: DEFAULT_MAX_CANDIDATES)
        if (title.isEmpty() || songId.isEmpty()) return EditCloudMetaResult(emptyDim(), emptyDim(), emptyDim())
        val q = query.copy(songId = songId, title = title, artist = query.artist?.trim()?.ifEmpty { null },
            album = query.album?.trim()?.ifEmpty { null })
        val tq = OnlineTextQuery(songId, title, artist = q.artist, album = q.album, durationSec = q.durationSec)
        val cq = com.muses.player.core.scrape.cover.OnlineCoverQuery(songId, title, q.artist, q.album)
        val targets = diagnosticTargets(options).toSet()
        fun selected(id: String, dim: EditDimKey) = SourceDiagnosticTarget(id, dim) in targets
        return coroutineScope {
            val text = async {
                collect(textProviders.filter { selected(it.id.wire, EditDimKey.TEXT) }, Int.MAX_VALUE, signal,
                    { it.id.wire }, { hits: List<TextMetaHit> -> rankTextHits(hits, tq, max) }) { provider ->
                    requestSource { provider.searchCandidates(tq) }
                        .filter { !it.title.isNullOrBlank() || !it.artist.isNullOrBlank() || !it.album.isNullOrBlank() }
                        .map { it.copy(source = provider.id) }
                }
            }
            val cover = async {
                collect(coverProviders.filter { selected(it.id.wire, EditDimKey.COVER) }, max, signal, { it.id.wire }) { provider ->
                    val url = requestSource { provider.searchCoverUrl(cq)?.takeIf(String::isNotBlank)
                        ?: q.album?.let { provider.searchCoverUrl(cq.copy(album = null)) } }
                    candidate(EditDimKey.COVER, url?.let { EditCoverCandidate(it, provider.id) })
                }
            }
            val lyrics = async {
                val ports = lyricsPorts.filter { selected(it.id, EditDimKey.LYRICS) }
                val ordered = ports.filter { it.id == AMLL_PORT_ID }.take(1) + ports.filter { it.id != AMLL_PORT_ID }
                collect(ordered, max, signal, { it.id }, { hits: List<EditLyricsCandidate> ->
                    hits.sortedByDescending { when (it.format) { "ttml", "yrc", "qrc" -> 2; "lrc" -> 1; else -> 0 } }
                }) { port ->
                    val hit = requestSource { port.searchLyrics(q)?.takeIf { it.text.isNotBlank() }
                        ?: q.album?.takeUnless { port.id == AMLL_PORT_ID }?.let { port.searchLyrics(q.copy(album = null)) } }
                    candidate(EditDimKey.LYRICS, hit?.let { EditLyricsCandidate(it.text, it.format, port.id, it.translationText) })
                }
            }
            EditCloudMetaResult(
                text = markAborted(text.await(), signal),
                cover = markAborted(cover.await(), signal),
                lyrics = markAborted(lyrics.await(), signal),
            )
        }
    }

    private fun <T> markAborted(dim: EditDimResult<T>, signal: AbortSignal?): EditDimResult<T> {
        if (signal != null && signal.isAborted() && dim.items.isEmpty() && dim.status == EditDimStatus.NO_MATCH) {
            return dim.copy(status = EditDimStatus.ABORTED)
        }
        return dim
    }
}
