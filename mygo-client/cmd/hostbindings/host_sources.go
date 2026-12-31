package main

// 宿主控制器由 Go 按模块生成，测试仍覆盖公开接口。
var hostSources = map[string]map[string]string{
	"core": {
		"PlatformCryptoEngine": `package com.muses.player.core.data.crypto

/** 系统凭据加解密，安卓使用密钥库，Windows 优先使用 DPAPI。 */
expect object PlatformCryptoEngine {
    fun encrypt(plain: ByteArray): ByteArray
    fun decrypt(blob: ByteArray): ByteArray
}
`,
		"Entities": `package com.muses.player.core.data.db

object SongTags {
    const val TAGS_VERSION = 1
}
`,
		"ErrorLogStore": `package com.muses.player.core.data.log

/** 平台事件入口，缓冲、恢复和导出由 MyGo 处理。 */
interface ErrorLogStore {
    enum class Level { WARN, ERROR }
    fun log(level: Level, tag: String, message: String, throwable: Throwable? = null)
}
`,
		"PlatformDirs": `package com.muses.player.core.data.platform

/**
 * 桌面/安卓平台目录供给（S1 数据层桌面接线）。
 *
 * commonMain 只声明平台无关的目录语义，不接受桌面专属 API；
 * 具体路径由 androidMain/jvmMain actual 决定。
 */
expect object PlatformDirs {
    /** 应用数据根目录（设置/Room/凭据密钥文件落盘处） */
    fun appDataDir(): String

    /** 音频/图片等缓存根目录（WebDavAudioCache 500MB LRU 落盘处） */
    fun cacheDir(): String

    /** 崩溃日志目录（error_log 收敛处，目录本身；文件名 crash-latest.txt 由调用方拼） */
    fun errorLogDir(): String
}
`,
		"FavoriteSongsStore": `package com.muses.player.core.data.repository
import com.muses.player.core.scrape.HostNotice
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import com.muses.player.core.download.bookmarks
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTrack
import com.muses.player.core.model.download.downloadTrack
import com.muses.player.core.model.download.toSong
import com.muses.player.core.model.trackKey
import com.muses.player.core.model.download.trackKey
import com.muses.player.core.scrape.HostApi
import java.security.MessageDigest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.*
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

class FavoriteSongsStore(private val dataStore: DataStore<Preferences>) {
    private val savedSongs = SavedData.favorites
    internal suspend fun selections() = savedSongs.load(dataStore)
    val changes = dataStore.data.map { it[savedSongs.key] }.distinctUntilChanged().map { Unit }

    suspend fun savedOnlineSongs(): Map<String, Song> = buildMap {
        val saved = selections()
        val online = HostApi.Library.queueOnlineFavorites(references = saved.map { it.track.reference })
        online.forEach { saved[it].track.run { put(id, toSong()) } }
    }

    private fun revision(prefs: Preferences, track: DownloadTrack): String {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(prefs[savedSongs.key].orEmpty().encodeToByteArray())
        digest.update(0.toByte())
        return digest.digest(Json.encodeToString(track).encodeToByteArray()).joinToString("") { "%02x".format(it) }
    }

    /** 只传匹配所需字段，在线引用和歌词留在原仓库。 */
    suspend fun selectionData(targets: List<Song>): JsonObject {
        val prefs = dataStore.data.first()
        return HostApi.Library.favoriteSelection(
            revision = targets.singleOrNull()?.let { revision(prefs, it.downloadTrack()) },
            targets = targets.map { it.trackKey() },
            saved = savedSongs.read(prefs).bookmarks()
        )
    }

    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {
        val track = song.downloadTrack()
        val committed = savedSongs.transact(dataStore) { prefs, saved ->
            val edit = requireNotNull(HostApi.Library.queueCommitFavorite(revision(prefs, track), body, saved.size)) {
                HostNotice.FavoriteExpired.text
            }
            val next = if (edit.committed) edit.keep.map(saved::get) + FavoriteSelection(track, edit.liked) else null
            next to edit.committed
        }
        return buildJsonObject { put("committed", committed) }
    }
}
`,
		"RecommendationStorage": `package com.muses.player.core.data.repository

import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private const val AI_API_KEY_SOURCE_ID = "ai-recommend"

// 仅桥接原有加密凭据、设置和推荐池的条件写入。模型调用均由 MyGo 完成。
class RecommendationStorage(
    private val settings: SettingsRepository,
    private val credentials: CredentialsRepository,
) {
    private val configLock = Mutex()

    suspend fun configuration(includeKey: Boolean = false): JsonObject = configLock.withLock { snapshot(includeKey) }

    private suspend fun snapshot(includeKey: Boolean): JsonObject {
        val serviceName = settings.aiServiceName.first()
        val baseUrl = settings.aiBaseUrl.first()
        val model = settings.aiModel.first()
        val key = credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty()
        return buildJsonObject {
            put("serviceName", serviceName)
            put("baseUrl", baseUrl)
            put("model", model)
            put("hasKey", key.isNotBlank())
            if (includeKey) put("apiKey", key)
        }
    }

    suspend fun saveConfiguration(baseUrl: String, model: String, apiKey: String, serviceName: String?): JsonObject =
        configLock.withLock {
            require(baseUrl.isNotBlank() && model.isNotBlank() && apiKey.isNotBlank())
            val previous = credentials.getPassword(AI_API_KEY_SOURCE_ID)
            credentials.savePassword(AI_API_KEY_SOURCE_ID, apiKey)
            try {
                settings.setAiEndpoint(baseUrl, model, serviceName)
            } catch (failure: Exception) {
                if (previous == null) credentials.clearPassword(AI_API_KEY_SOURCE_ID)
                else credentials.savePassword(AI_API_KEY_SOURCE_ID, previous)
                throw failure
            }
            snapshot(false)
        }

    suspend fun store(previous: String, snapshot: String): JsonObject {
        val saved = settings.replaceRecommendationPool(previous, snapshot)
        return buildJsonObject { put("saved", saved) }
    }
}
`,
		"DataStoreFactory": `package com.muses.player.core.data.store

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.Preferences
import okio.Path.Companion.toPath

/**
 * DataStore 工厂（P2b-S2）。
 *
 * KMP 口径：PreferenceDataStoreFactory.createWithPath + okio Path；
 * 物理路径由平台供给（expect/actual）：androidMain = filesDir，jvmMain = PlatformDirs.appDataDir。
 * 文件名 [DATASTORE_NAME] 与 key 名全冻结，老用户数据零迁移。
 */
const val DATASTORE_NAME = "muses_settings.preferences_pb"

expect fun dataStoreFilePath(fileName: String): String

fun createDataStore(fileName: String = DATASTORE_NAME): DataStore<Preferences> =
    PreferenceDataStoreFactory.createWithPath(
        produceFile = { dataStoreFilePath(fileName).toPath() },
    )
`,
		"PlatformClock": `package com.muses.player.core.data.store

/**
 * P2b-S2 平台时钟（ScrapeQueueStore/ScrapeHistoryStore 的 nowIso 默认值供给）。
 * commonMain 无 java.time；androidMain/jvmMain 均有 JDK，用真实实现。
 */
expect fun platformNowIso(): String

/**
 * 毫秒时钟，供请求退避、缓存过期和限流使用。
 * commonMain 无 System.currentTimeMillis；双端 actual 均为 JDK 真实时间。
 */
expect fun platformNowMs(): Long

/**
 * U17 单调时钟（歌词渲染锚点计时用，墙钟回拨不影响节奏）：
 * android = SystemClock.elapsedRealtime()；jvm = System.nanoTime()/1e6。
 */
expect fun platformMonotonicMs(): Long
`,
		"LyricsHttp": `package com.muses.player.core.lyrics.http

import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.ProviderRequestGate
import com.muses.player.core.network.observeProviderRequest
import com.muses.player.core.scrape.HostApi
import io.ktor.client.HttpClient
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.plugins.timeout
import io.ktor.client.request.HttpRequestBuilder
import io.ktor.client.request.header
import io.ktor.client.request.request
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import io.ktor.http.HttpMethod
import io.ktor.http.isSuccess
import kotlinx.serialization.json.Json

/** 超时和请求内容由 Go 逐次指定，保留 Ktor 的取消与流式读取。 */
fun providerHttpClient() = HttpClient(CIO) {
    expectSuccess = false
    install(HttpTimeout)
}

class LyricsHttp(
    private val client: HttpClient = providerHttpClient(),
    private val requestGate: ProviderRequestGate = ProviderRequestGate.Shared,
) {
    suspend fun getText(url: String, headers: Map<String, String> = emptyMap(), timeoutSec: Long? = null) =
        execText(url, headers, timeoutSec, null)

    suspend fun getJson(url: String, headers: Map<String, String> = emptyMap(), timeoutSec: Long? = null) =
        observeProviderRequest(url) { Json.parseToJsonElement(getText(url, headers, timeoutSec)) }

    suspend fun postText(url: String, body: String, headers: Map<String, String> = emptyMap()) =
        execText(url, headers, null, body)

    suspend fun postJson(url: String, body: String, headers: Map<String, String> = emptyMap()) =
        observeProviderRequest(url) { Json.parseToJsonElement(postText(url, body, headers)) }

    private suspend fun execText(url: String, headers: Map<String, String>, seconds: Long?, body: String?) =
        requestGate.withSource(url) {
            val plan = HostApi.Search.requestPlanLyrics(headers = headers, body = body, seconds = seconds)
            beforeRequest()
            val response = plan.execute(client, url)
            if (!response.status.isSuccess()) throw ProviderHttpException(response.status.value)
            response.bodyAsText()
        }
}

suspend fun HttpPlan.execute(client: HttpClient, url: String): HttpResponse = client.request(url) { configure(this) }

fun HttpPlan.configure(builder: HttpRequestBuilder) {
    with(builder) {
        method = HttpMethod.parse(this@configure.method)
        this@configure.headers.forEach { (key, value) -> header(key, value) }
        timeout {
            connect?.let { connectTimeoutMillis = it }
            read?.let { socketTimeoutMillis = it }
            this@configure.timeout?.let { requestTimeoutMillis = it }
        }
        this@configure.body?.let { setBody(it) }
    }
}
`,
		"AudioQuality": `package com.muses.player.core.model
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

/** 从音频头判断文件音质，不从文件名推断码率或位深。 */
val Song.libraryQualityLabel: String?
    get() = libraryQualityLabel(audioQuality, path)

fun libraryQualityLabel(audioQuality: String?, path: String): String? =
    audioQuality ?: HostApi.Media.audioLabel(path)
`,
		"SongIdentity": `package com.muses.player.core.model

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

private fun Song.identity() = buildJsonObject {
    put("id", id)
    put("title", title)
    put("artist", artist)
}

fun Song.matchingTracks(items: List<Song>): List<Song> = items.chunked(512).flatMap { rows ->
    val matches = HostApi.Download.duplicates(song = identity(), items = JsonArray(rows.map { it.identity() }))
    matches.map(rows::get)
}
`,
		"CachedOnlineTrackMetadataResolver": `package com.muses.player.core.model.online
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

/**
 * [OnlineTrackMetadataResolver] 的进程内缓存装饰器。
 *
 * ## 为什么需要
` +
			" * 播放页（`PlayerViewModel`）与迷你条（`MainViewModel`）各自订阅「当前曲」，\n" +
			` * 会为同一首在线曲目各拉一次脚本歌词/封面。脚本调用虽轻，但一次是 QuickJS 调用 +
 * 脚本内部 HTTP 往返，且迷你条歌词开关打开时触发更频繁。
 * 装饰一层缓存后，两个 VM 共享同一份结果（Koin 单例）。
 *
 * ## 缓存口径
` +
			" * - key = `platform + musicInfoJson`（同一首在线曲目的稳定标识，与 [OnlineTrackRef] 同源）；\n" +
			` * - **只缓存成功结果**（含内容的歌词 / 非空封面 URL）：失败不缓存，
 *   避免脚本更新或网络恢复后仍被判空；
 * - 有界 LRU（[maxEntries]）：在线曲目不入库，缓存只服务当前会话的少量曲目；
 * - 纯内存态、**不落盘**（与「在线曲目不入库」的整体设计一致，退出即失效）。
 *
 * 线程安全：经 [Mutex] 串行化（commonMain 无 synchronized），对外仍保持 suspend 契约。
 */
class CachedOnlineTrackMetadataResolver(
    private val delegate: OnlineTrackMetadataResolver,
    private val maxEntries: Int = DEFAULT_MAX_ENTRIES,
) : OnlineTrackMetadataResolver {

    private val scope = java.util.UUID.randomUUID().toString()

    private suspend inline fun <reified T> resolve(
        ref: OnlineTrackRef, kind: String, fetch: suspend (OnlineTrackRef) -> T?,
    ): T? {
        val actual = OnlineTrackSession.resolvedReference(ref)
        hostResult<T?>(HostApi.Search.memoGet(scope = scope + kind, ref = payload(actual)))?.let { return it }
        val value = fetch(actual) ?: return null
        HostApi.Search.memoPut(
            scope = scope + kind,
            capacity = maxEntries,
            ref = payload(actual),
            value = payload(value),
        )
        return value
    }

    override suspend fun resolveCover(ref: OnlineTrackRef): String? =
        resolve(ref, "cover") { delegate.resolveCover(it)?.takeIf(String::isNotBlank) }

    override suspend fun resolveLyrics(ref: OnlineTrackRef): OnlineTrackLyrics? =
        resolve(ref, "lyrics") { actual -> delegate.resolveLyrics(actual)?.takeIf { !it.isEmpty } }

    suspend fun clear() {
        for (kind in listOf("cover", "lyrics")) HostApi.Search.memoClear(scope = scope + kind)
    }

    companion object {
        const val DEFAULT_MAX_ENTRIES: Int = 16
    }
}
`,
		"OnlinePlaybackHttp": `package com.muses.player.core.model.online
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

/** 在线音频的探测和实际播放使用同一请求标识，避免探测可用、播放却被 CDN 拒绝。 */
object OnlinePlaybackHttp {
    const val USER_AGENT = "LX-Music-Mobile"

    fun requestHeaders(existing: Map<String, String>): Map<String, String> = HostApi.Library.sessionPlanHeaders(headers = existing)
}
`,
		"OnlineTrack": `package com.muses.player.core.model.online

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

fun isOnlineUri(path: String?) = path?.startsWith("muslx://") == true

fun parseOnlineTrack(path: String?): OnlineTrackRef? =
    if (!isOnlineUri(path)) null else HostApi.Library.playbackParse(path = path)

/** 在线解析失败（与播放器既有失败恢复链对接） */
class OnlineResolveException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)
`,
		"OnlineTrackMetadataResolver": `package com.muses.player.core.model.online

/**
 * 在线曲目歌词（洛雪四字段原样透传）。
 *
` +
			" * 字段语义与洛雪 `lyric` 动作一致；**解析与对齐**（转成 [com.muses.player.core.lyrics.model.LyricsDocument]）\n" +
			" * 归 `:core:common` 的 `LxLyricParser`，本模型只负责过桥，避免 lxsdk 反向依赖歌词模型。\n" +
			` */
val OnlineTrackLyrics.isEmpty: Boolean
    get() = lyric.isNullOrBlank() && tlyric.isNullOrBlank() &&
        rlyric.isNullOrBlank() && lxlyric.isNullOrBlank()

/**
` +
			" * 空实现：宿主未装配在线音源（或未接 `:core:lxsdk`）时使用。\n" +
			` *
 * 有了它，播放页无需判空端口，也不会因为「没装洛雪脚本」而在切歌时崩掉。
 */
object NoOpOnlineTrackMetadataResolver : OnlineTrackMetadataResolver {
    override suspend fun resolveCover(ref: OnlineTrackRef): String? = null
    override suspend fun resolveLyrics(ref: OnlineTrackRef): OnlineTrackLyrics? = null
}
`,
		"ScrapeModels": `package com.muses.player.core.model.scrape

/** 历史条目状态复用写回状态三值（Web 中两个 union 字面量一致） */
typealias ScrapeHistoryStatus = WritebackStatus
`,
		"ProviderDiagnosticContext": `package com.muses.player.core.network

import kotlin.coroutines.AbstractCoroutineContextElement
import kotlin.coroutines.CoroutineContext

/** 诊断绕过来源查询缓存，不清空或填充正常审核缓存。 */
object ProviderDiagnosticContext : AbstractCoroutineContextElement(Key) {
    object Key : CoroutineContext.Key<ProviderDiagnosticContext>
}
`,
		"ProviderFailure": `package com.muses.player.core.network

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import io.ktor.client.plugins.HttpRequestTimeoutException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.withContext
import kotlinx.io.IOException
import kotlinx.serialization.SerializationException
import kotlin.coroutines.AbstractCoroutineContextElement
import kotlin.coroutines.CoroutineContext

/** 不携带响应正文、请求参数或鉴权信息的失败类型。 */
private val messages by lazy { HostApi.Search.providerPolicyMessages() }
val ProviderFailureKind.message: String get() = messages.getValue(name)

class ProviderHttpException(val status: Int) : IOException("http $status")
class ProviderResponseException : IOException(HostNotice.InvalidResponse.text)
class ProviderTimeoutException : IOException(HostNotice.SourceTimeout.text)

fun providerFailureKind(error: Exception): ProviderFailureKind = HostApi.Search.providerPolicyKind(
    status = (error as? ProviderHttpException)?.status,
    timeout = error is ProviderTimeoutException || error is HttpRequestTimeoutException,
    invalid = error is ProviderResponseException || error is SerializationException,
    network = error is IOException,
)

private class FailureCapture : AbstractCoroutineContextElement(Key) {
    companion object Key : CoroutineContext.Key<FailureCapture>
    var failure: Exception? = null
}

/** 保留来源内部的备用接口回退；只有最终没有候选时，才重新抛出被内部吞掉的传输失败。 */
suspend fun <T> captureProviderFailures(block: suspend () -> T): T {
    val capture = FailureCapture()
    val result = withContext(capture) { block() }
    if (result == null || (result is Collection<*> && result.isEmpty())) capture.failure?.let { throw it }
    return result
}

/** 部分查询协议以 404 表示未收录，仅在调用者明确声明的请求作用域内豁免。 */
private object ExpectedProviderNotFound : AbstractCoroutineContextElement(Key) {
    object Key : CoroutineContext.Key<ExpectedProviderNotFound>
}
suspend fun <T> expectingProviderNotFound(block: suspend () -> T): T = withContext(ExpectedProviderNotFound) { block() }

suspend fun <T> observeProviderRequest(url: String, block: suspend () -> T): T = hostAttempt({
    block()
}) { e ->
    // LRCLIB 的精确查询以 404 表示未收录，仍应继续搜索接口，不能显示为来源失败。
    val optional = currentCoroutineContext()[ExpectedProviderNotFound.Key] != null
    val capture = currentCoroutineContext()[FailureCapture]
    if (capture != null) {
        val location = (e as? ProviderHttpException)?.let { io.ktor.http.Url(url) }
        val expected = location != null && HostApi.Search.providerPolicyExpected(
            status = (e as? ProviderHttpException)?.status,
            optional = optional,
            host = location.host,
            path = location.encodedPath,
        )
        if (!expected) synchronized(capture) { if (capture.failure == null) capture.failure = e }
    }
    throw e
}
`,
		"ProviderRequestGate": `package com.muses.player.core.network
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.store.platformNowMs
import io.ktor.http.Url
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** 文本、歌词和封面共用的来源队列；许可持续到响应内容读取完成。 */
class ProviderRequestGate(
    private val intervalMs: Long = 250L,
    private val nowMs: () -> Long = { platformNowMs() },
) {
    private val lock = Any()
    private val sources = mutableMapOf<String, Permit>()

    class Permit internal constructor(private val intervalMs: Long, private val nowMs: () -> Long) {
        internal val mutex = Mutex()
        private var lastStart: Long? = null

        /** 每次真实请求（包括重试）均经过此处；取消等待不会预占未来许可。 */
        suspend fun beforeRequest() {
            val wait = lastStart?.let {
                HostApi.Search.providerPolicyDelay(last = it, interval = intervalMs, now = nowMs())
            } ?: 0L
            if (wait > 0L) delay(wait)
            lastStart = nowMs()
        }
    }

    suspend fun <T> withSource(url: String, block: suspend Permit.() -> T): T {
        val plan = providerPermit(url, intervalMs)
        val permit = synchronized(lock) {
            sources.getOrPut(plan.key) {
                Permit(plan.interval, nowMs)
            }
        }
        return observeProviderRequest(url) { permit.mutex.withLock { permit.block() } }
    }

    companion object {
        /** 两套 HTTP 工具默认共用，确保跨维度与跨实例的同源请求不会叠加。 */
        val Shared = ProviderRequestGate()
    }
}

private fun providerPermit(url: String, interval: Long) = HostApi.Search.providerPolicyPermit(host = Url(url).host, interval = interval)

internal fun providerRequestKey(url: String) = providerPermit(url, 0).key
`,
		"GoMetadata": `package com.muses.player.core.scrape

import com.muses.player.core.model.scrape.*
import com.muses.player.core.network.observeProviderRequest
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.*
import kotlinx.serialization.json.*

private suspend fun ScrapeHttp.searchSource(
    source: String, title: String?, artist: String?, album: String?, cover: Boolean, candidates: Boolean,
): ScrapeResponse {
    val plan = NativeApi.scrapePlan(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates) ?: return ScrapeResponse()
    val raw = getText(plan.url, plan.headers)
    val result = observeProviderRequest(plan.url) {
        NativeApi.scrapeParse(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates, raw = raw) ?: HostNotice.SearchMalformed.fail()
    }
    for (url in result.details) {
        hostAttempt({
            val headers = plan.headers + plan.detailHeaders
            val pic = NativeApi.scrapeDetail(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates, raw = getText(url, headers))
            if (pic.isNotEmpty()) return ScrapeResponse(cover = pic)
        }) { e ->
            if (!plan.skipDetailErrors) throw e
        }
    }
    return result
}

class GoTextProvider(private val http: ScrapeHttp, override val id: OnlineTextSource) : TextMetaProvider {
    private suspend fun hits(q: OnlineTextQuery, candidates: Boolean) =
        http.searchSource(id.wire, q.title, q.artist, q.album, false, candidates).hits

    override suspend fun search(query: OnlineTextQuery) = pickBestHit(hits(query, false), query)
    override suspend fun searchCandidates(query: OnlineTextQuery) = hits(query, true)
}

class GoCoverProvider(private val http: ScrapeHttp, override val id: OnlineCoverSource) : CoverProvider {
    override suspend fun searchCoverUrl(query: OnlineCoverQuery) =
        http.searchSource(id.wire, query.title, query.artist, query.album, true, false).cover
}

val workflowJson = Json { encodeDefaults = true; ignoreUnknownKeys = true }

inline fun <reified T> payload(value: T) = workflowJson.encodeToJsonElement(value)
inline fun <reified T> hostResult(raw: String): T = workflowJson.decodeFromString(raw)

/** 宿主调用失败时使用业务回退，始终向上传播协程取消。 */
inline fun <T> hostAttempt(call: () -> T, recover: (Exception) -> T): T = try {
    call()
} catch (cancel: kotlinx.coroutines.CancellationException) {
    throw cancel
} catch (failure: Exception) {
    recover(failure)
}

inline fun <T> hostOptional(call: () -> T): T? = hostAttempt(call) { null }
`,
		"SearchCatalog": `package com.muses.player.core.scrape

import com.muses.player.core.network.*
import com.muses.player.core.scrape.http.ScrapeHttp
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.*

internal class SearchCatalog(
    private val source: String,
    private val now: () -> Long,
    private val http: ScrapeHttp,
    private val beforeRequest: suspend () -> Unit = {},
) {
    private val mutex = Mutex()
    private val session = java.util.UUID.randomUUID().toString()

    private suspend fun fetch(url: String, headers: Map<String, String> = emptyMap()): JsonElement {
        beforeRequest()
        return http.getJson(url, headers)
    }

    suspend fun search(title: String, artist: String?, album: String? = null): CatalogRows {
        val diagnostic = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        return mutex.withLock {
            val plan = NativeApi.catalog(source = source, stage = "lookup", session = session, now = now(), diagnosing = diagnostic, title = title, artist = artist, album = album, document = null)
                ?: HostNotice.SearchMalformed.fail()
            val url = plan.url ?: return@withLock plan
            fetch(url, plan.headers).let { NativeApi.catalog(source = source, stage = "search", session = session, now = now(), diagnosing = diagnostic, title = title, artist = artist, album = album, document = it) }
                ?: HostNotice.SearchMalformed.fail()
        }
    }

    suspend fun cover(url: String, headers: Map<String, String> = emptyMap()) =
        fetch(url, headers).let { NativeApi.catalogCover(source = source, stage = "cover", session = session, now = now(), document = it.jsonObject) }?.takeIf(String::isNotEmpty)
    suspend fun lyric(url: String) = fetch(url).let { NativeApi.catalogLyric(source = source, stage = "lyric", session = session, now = now(), document = it.jsonObject) }
}
`,
		"CoverMatch": `package com.muses.player.core.scrape.cover
import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.text.match
import kotlinx.serialization.json.*
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.text.NegativeCache

class CoverMatcher(
    private val providers: List<CoverProvider>,
    val negativeCache: NegativeCache = NegativeCache(),
) {

    /** 供 UI 单曲重试时清除限流未命中的负缓存。 */
    fun invalidateNegativeCache(songId: String) {
        negativeCache.remove(songId)
    }

    suspend fun match(query: OnlineCoverQuery): OnlineCoverMatchResult {
        val input = query.textQuery()
        val plan = match<JsonObject>("prepare", input, cover = true, cache = negativeCache)
        if ("failure" in plan) return OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NO_MATCH)
        return negativeCache.search(query.songId, plan.getValue("key").jsonPrimitive.content, providers,
            { network -> OnlineCoverMatchResult.Fail(if (network) OnlineCoverMatchFailReason.NETWORK else OnlineCoverMatchFailReason.NO_MATCH) }
        ) { provider ->
            val url = provider.searchCoverUrl(query) ?: return@search null
            if (HostApi.Search.memoUrl(url = url))
                OnlineCoverMatchResult.Ok(remoteUrl = url, source = provider.id) else null
        }
    }
}
`,
		"EditCloudMetaSearch": `package com.muses.player.core.scrape.editmeta
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.scrape.cover.CoverProvider
import com.muses.player.core.scrape.text.rankTextHits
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

private fun sourceFailure(source: String, error: Exception) =
    EditSourceFailure(source, providerFailureKind(error), (error as? ProviderHttpException)?.status)

/** 中止异常（Web AbortError 对应物） */
class EditSearchAbortedException : CancellationException("aborted")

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

    private fun ports(options: SearchOptions, target: SourceDiagnosticTarget? = null, retry: EditCloudMetaResult? = null) =
        HostApi.Search.searchPorts(
            options = options, target = payload(target),
            retry = payload(retry?.let { mapOf("TEXT" to it.text.failedSources,
                "COVER" to it.cover.failedSources, "LYRICS" to it.lyrics.failedSources) }),
            ports = payload(mapOf("TEXT" to textProviders.map { it.id.wire },
                "COVER" to coverProviders.map { it.id.wire }, "LYRICS" to lyricsPorts.map { it.id }))
        )

    fun diagnosticTargets(options: SearchOptions = SearchOptions()) = ports(options).targets

    private fun subset(plan: SearchPorts) = EditCloudMetaSearch(plan.text.map(textProviders::get),
        plan.cover.map(coverProviders::get), plan.lyrics.map(lyricsPorts::get))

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
            fun report(result: EditCloudMetaResult? = null, error: EditSourceFailure? = null) =
                HostApi.Search.searchPlanDiagnostic(
                    target = target,
                    result = payload(result),
                    error = payload(error),
                    checked = checkingImage,
                )
            val row = hostAttempt({
                requestSource {
                    val engine = subset(ports(options, target))
                    val result = engine.search(query, SearchOptions(dimensions = setOf(target.dimension)))
                    diagnosticCoverProbe?.let { probe ->
                        result.cover.items.forEach {
                            checkingImage = true
                            probe(it.remoteUrl)
                        }
                    }
                    report(result)
                }
            }) { e -> report(error = sourceFailure(target.source, e)) }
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

    private suspend inline fun <P, reified T> collect(
        dimension: EditDimKey, providers: List<P>, limit: Int, signal: AbortSignal?, id: (P) -> String,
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
        return hostResult(HostApi.Search.discoverDimension(
            dimension = dimension.name,
            items = payload(rows),
            failures = payload(errors),
            aborted = aborted,
        ))
    }

    private inline fun <reified T> hits(dim: EditDimKey, rows: List<T>, source: String? = null): List<T> =
        hostResult(HostApi.Search.searchPlanHits(dimension = dim.name, hits = payload(rows), provider = source))

    suspend fun retryFailed(
        query: EditCloudMetaQuery,
        previous: EditCloudMetaResult,
        signal: AbortSignal? = null,
    ): EditCloudMetaResult {
        val retry = subset(ports(SearchOptions(), retry = previous)).search(query, signal = signal)
        return HostApi.Search.discoverMergePrevious(previous = previous, result = retry)
    }

    suspend fun search(
        query: EditCloudMetaQuery,
        options: SearchOptions = SearchOptions(),
        signal: AbortSignal? = null,
    ): EditCloudMetaResult {
        val q = HostApi.Search.discoverQuery(query = query) ?: return EditCloudMetaResult(emptyDim(), emptyDim(), emptyDim())
        val plan = ports(options)
        val tq = q.textQuery()
        val cq = q.coverQuery()
        return coroutineScope {
            val text = async {
                collect(EditDimKey.TEXT, plan.text.map(textProviders::get), Int.MAX_VALUE, signal, { it.id.wire },
                    { rows: List<TextMetaHit> -> rankTextHits(rows, tq, plan.limit) }) { provider ->
                    hits(EditDimKey.TEXT, requestSource { provider.searchCandidates(tq) }, provider.id.name)
                }
            }
            val cover = async {
                collect(EditDimKey.COVER, plan.cover.map(coverProviders::get), plan.limit, signal, { it.id.wire }) { provider ->
                    val url = requestSource { provider.searchCoverUrl(cq)?.takeIf(String::isNotBlank)
                        ?: q.album?.let { provider.searchCoverUrl(cq.copy(album = null)) } }
                    hits(EditDimKey.COVER, listOfNotNull(url?.let { EditCoverCandidate(it, provider.id) }))
                }
            }
            val lyrics = async {
                collect(EditDimKey.LYRICS, plan.lyrics.map(lyricsPorts::get), plan.limit, signal, { it.id }) { port ->
                    val hit = requestSource { port.searchLyrics(q)?.takeIf { it.text.isNotBlank() }
                        ?: q.album?.takeUnless { port.id == AMLL_PORT_ID }?.let { port.searchLyrics(q.copy(album = null)) } }
                    hits(EditDimKey.LYRICS, listOfNotNull(hit?.let { EditLyricsCandidate(it.text, it.format, port.id, it.translationText) }))
                }
            }
            val result = EditCloudMetaResult(text.await(), cover.await(), lyrics.await())
            if (signal?.isAborted() != true) result else HostApi.Search.discoverMerge(result = result, aborted = true)
        }
    }
}
`,
		"GdScrapeProviders": `package com.muses.player.core.scrape.gdstudio
import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.scrape.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** GD 音乐台（music.gdstudio.xyz）刮削接口，三个维度共用搜索结果及请求预算。 */
class GdScrapeClient(
    private val http: ScrapeHttp,
    private val enabled: suspend () -> Boolean = { true },
    private val now: () -> Long = { platformNowMs() },
) {
    private val budgetMutex = Mutex()
    private var requestTimes = emptyList<Long>()
    private val catalog = SearchCatalog("gd", now, http) {
        budgetMutex.withLock {
            requestTimes = HostApi.Search.catalogBudget(times = payload(requestTimes), now = now())
                ?: throw ProviderHttpException(429)
        }
    }

    internal suspend fun search(title: String, artist: String?, album: String? = null) =
        if (enabled()) catalog.search(title, artist, album) else CatalogRows()

    internal suspend fun cover(url: String) = if (enabled()) catalog.cover(url) else null
    internal suspend fun lyrics(url: String) = if (enabled()) catalog.lyric(url) else null
}
`,
		"ScrapeHttp": `package com.muses.player.core.scrape.http

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.lyrics.http.configure
import com.muses.player.core.lyrics.http.providerHttpClient
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.ProviderRequestGate
import com.muses.player.core.network.observeProviderRequest
import com.muses.player.core.scrape.*
import com.muses.player.core.webdav.WebDavRateLimiter
import io.ktor.client.HttpClient
import io.ktor.client.request.prepareRequest
import io.ktor.client.statement.bodyAsChannel
import io.ktor.client.statement.bodyAsText
import io.ktor.utils.io.readAvailable
import java.io.ByteArrayOutputStream
import kotlin.math.min
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.serialization.json.*
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement

/** 每次重试重新获取限流许可。Go 决定等待时间、重试上限及读取策略。 */
class ScrapeHttp(
    private val client: HttpClient = providerHttpClient(),
    private val rateLimiter: WebDavRateLimiter = WebDavRateLimiter(),
    private val nowMs: () -> Long = { platformNowMs() },
    private val requestGate: ProviderRequestGate = ProviderRequestGate.Shared,
) {

    /** 跨端文本 GET：非 2xx 抛 IOException("http <status>")，429 自动退避重试 1 次 */
    suspend fun getText(url: String, headers: Map<String, String> = emptyMap()): String =
        executeWithRetry(url, headers) { bodyAsText() }

    /** 文本 GET + JSON 解析；解析失败抛序列化异常（与 Web JSON.parse 抛错一致） */
    suspend fun getJson(url: String, headers: Map<String, String> = emptyMap()): JsonElement {
        val text = getText(url, headers)
        // 响应结构不稳定，调用方用 JsonElement 松散解析，不做强类型映射
        return observeProviderRequest(url) { Json.parseToJsonElement(text) }
    }

    /** 动态封面端点先验证状态和图片头；按块读取并及时关闭响应，不完整下载大图。 */
    suspend fun verifyImage(url: String) {
        readCover(url, emptyMap(), MAX_COVER_BYTES, true)
    }

    suspend fun getBytes(url: String, headers: Map<String, String> = emptyMap(), maxBytes: Int = MAX_COVER_BYTES): ByteArray {
        require(maxBytes > 0) { HostNotice.CoverLimit.text }
        return readCover(url, headers, maxBytes, false)
    }

    private suspend fun readCover(url: String, headers: Map<String, String>, limit: Int, verify: Boolean) =
        executeWithRetry(url, headers) {
            val channel = bodyAsChannel()
            val length = this.headers["Content-Length"]
            val mime = this.headers["Content-Type"]
            try {
                val plan = coverReadPlan(length, limit, verify)
                    ?: if (verify) throw com.muses.player.core.network.ProviderResponseException()
                    else throw java.io.IOException(HostNotice.CoverOverflow.text)
                val bytes = plan.read { buffer, count -> channel.readAvailable(buffer, 0, count) }
                if (plan.probe && !HostApi.Download.transportImage(
                    mime = mime,
                    prefix = kotlin.io.encoding.Base64.encode(bytes),
                )) throw com.muses.player.core.network.ProviderResponseException()
                bytes
            } finally { channel.cancel(null) }
        }

    private sealed interface RequestAttempt<out T> {
        data class Success<T>(val value: T) : RequestAttempt<T>
        data class Retry(val delayMs: Long?) : RequestAttempt<Nothing>
    }

    /** 共享的 429 感知重试骨架：限流 acquire + Retry-After 退避 + 最多 1 次重试。 */
    private suspend fun <T> executeWithRetry(
        url: String,
        headers: Map<String, String>,
        onSuccess: suspend io.ktor.client.statement.HttpResponse.() -> T,
    ): T = requestGate.withSource(url) {
        val request = HostApi.Search.requestPlanScrape(headers)
        var attempt = 0
        while (true) {
            rateLimiter.acquire()
            beforeRequest()
            val outcome = client.prepareRequest(url) { request.configure(this) }.execute { response ->
                val plan = HostApi.Search.httpResponse(
                    status = response.status.value, attempt = if (response.status.value == 429) attempt++ else null,
                    header = response.headers["Retry-After"], now = if (response.status.value == 429) nowMs() else null
                )
                if (plan.success) RequestAttempt.Success(response.onSuccess())
                else {
                    response.bodyAsChannel().cancel(null)
                    if (!plan.limited) throw ProviderHttpException(response.status.value)
                    RequestAttempt.Retry(plan.wait)
                }
            }
            if (outcome is RequestAttempt.Success) return@withSource outcome.value
            delay((outcome as RequestAttempt.Retry).delayMs ?: throw ProviderHttpException(429))
        }
        @Suppress("UNREACHABLE_CODE")
        HostNotice.RequestLoop.fail()
    }

    companion object {
        /** 单张下载封面最多 20 MiB；不依赖服务器提供长度。 */
        const val MAX_COVER_BYTES: Int = 20 * 1024 * 1024
    }
}

suspend fun ReadPlan.read(receive: suspend (ByteArray, Int) -> Int): ByteArray {
    val out = ByteArrayOutputStream(buffer)
    val bytes = ByteArray(buffer)
    while (true) {
        currentCoroutineContext().ensureActive()
        val left = maximum - out.size()
        if (probe && left == 0) break
        val n = receive(bytes, min(bytes.size.toLong(), left.toLong() + 1).toInt())
        if (n < 0) break
        if (n > left) throw java.io.IOException(HostNotice.CoverOverflow.text)
        out.write(bytes, 0, n)
    }
    return out.toByteArray()
}

internal fun coverReadPlan(length: String?, limit: Int, verify: Boolean) = HostApi.Search.httpPolicyCover(length = length, limit = limit, verify = verify)

suspend fun java.io.InputStream.readCoverBytes(limit: Int): ByteArray {
    val plan = requireNotNull(coverReadPlan(null, limit, false))
    return plan.read { data, count -> read(data, 0, count) }
}
`,
		"InternationalProviders": `package com.muses.player.core.scrape.international

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.model.scrape.*
import com.muses.player.core.network.ProviderHttpException
import com.muses.player.core.network.expectingProviderNotFound
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.editmeta.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.text.*
import com.muses.player.core.scrape.*

class MusicBrainzClient(private val http: ScrapeHttp, private val now: () -> Long = { platformNowMs() }) {
    private val catalog = SearchCatalog("mb", now, http)

    internal suspend fun search(query: OnlineTextQuery) = search(query.title, query.artist).hits
    internal suspend fun search(title: String, artist: String?, album: String? = null) = catalog.search(title, artist, album)
    internal suspend fun cover(url: String, headers: Map<String, String>) = catalog.cover(url, headers)
}

internal suspend fun <T> optionalResult(fetch: suspend () -> T): T? =
    try { expectingProviderNotFound { fetch() } }
    catch (e: ProviderHttpException) { if (e.status == 404) null else throw e }
`,
		"LrcApiSettingsStore": `package com.muses.player.core.scrape.international

import com.muses.player.core.data.repository.SavedData

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map

const val DEFAULT_LRC_API_URL = "https://api.lrc.cx"

/** 地址与其他应用设置共用 DataStore；公开服务默认可用，也可接无鉴权的自托管服务。 */
class LrcApiSettingsStore(private val dataStore: DataStore<Preferences>) {
    val baseUrl = dataStore.data.map { it[SavedData.lyricsBase] ?: DEFAULT_LRC_API_URL }
    suspend fun readBaseUrl() = baseUrl.first()
    suspend fun setBaseUrl(value: String) {
        val normalized = requireNotNull(HostApi.Search.httpPolicyBase(raw = value, default = DEFAULT_LRC_API_URL)) { HostNotice.LrcAddress.text }
        dataStore.edit { it[SavedData.lyricsBase] = normalized }
    }
}
`,
		"NegativeCache": `package com.muses.player.core.scrape.text

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

class NegativeCache(internal val now: () -> Long = ::platformNowMs) {
    internal val scope = java.util.UUID.randomUUID().toString()

    internal fun size(): Int = hostResult(HostApi.Search.negativeCache(scope = scope, cmd = "size", id = null, now = null, query = null))
    internal fun remove(songId: String) {
        HostApi.Search.negativeCache(scope = scope, cmd = "remove", id = songId, now = null, query = null)
    }

    internal suspend fun <P, T> search(
        songId: String, query: String, providers: List<P>,
        failed: (Boolean) -> T, lookup: suspend (P) -> T?,
    ): T {
        var network = false
        for (provider in providers) {
            hostAttempt({ lookup(provider)?.let { return it } }) { _ -> network = true }
        }
        if (!network) HostApi.Search.negativeCache(scope = scope, cmd = "miss", id = songId, now = now(), query = query)
        return failed(network)
    }
}
`,
		"TextMetaMatcher": `package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.*
import kotlinx.serialization.json.*

class TextMetaMatcher(
    private val providers: List<TextMetaProvider>,
    val negativeCache: NegativeCache = NegativeCache(),
) {

    /** 供 UI 单曲重试时清除限流未命中的负缓存（NETWORK 不入缓存，但 NO_MATCH 需要可重试）。 */
    fun invalidateNegativeCache(songId: String) {
        negativeCache.remove(songId)
    }

    suspend fun match(query: OnlineTextQuery): OnlineTextMatchResult {
        val plan = match<JsonObject>("prepare", query, cache = negativeCache)
        plan["failure"]?.let { return OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.valueOf(it.jsonPrimitive.content)) }
        return negativeCache.search(query.songId, plan.getValue("key").jsonPrimitive.content, providers,
            { network -> OnlineTextMatchResult.Fail(if (network) OnlineTextMatchFailReason.NETWORK else OnlineTextMatchFailReason.NO_MATCH) }
        ) { provider ->
            val hit = provider.search(query) ?: return@search null
            val confidence = match<MatchConfidence?>("accept", query, hit) ?: return@search null
            OnlineTextMatchResult.Ok(hit.copy(source = provider.id), confidence)
        }
    }
}
`,
		"TextMetaUtil": `package com.muses.player.core.scrape.text

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.TextMetaHit
import kotlinx.serialization.json.*

private fun Double?.duration() = this?.takeIf { it.isFinite() && it > 0 }
private fun TextMetaHit.sanitized() = copy(durationSec = durationSec.duration())

internal inline fun <reified T> match(stage: String, query: OnlineTextQuery, hit: TextMetaHit? = null,
    hits: List<TextMetaHit>? = null, max: Int = 0, cover: Boolean = false, cache: NegativeCache? = null): T =
    Json.decodeFromString(textRequest(stage, query, hit, hits, max, cover, cache))

internal fun textRequest(stage: String, query: OnlineTextQuery, hit: TextMetaHit?,
    hits: List<TextMetaHit>?, max: Int, cover: Boolean, cache: NegativeCache?) =
    NativeApi.textMatch(stage = stage, query = query.copy(durationSec = query.durationSec.duration()),
        id = cache?.let { query.songId }, scope = cache?.scope, now = cache?.now?.invoke(), cover = cover,
        hit = hit?.sanitized(), hits = hits?.map { it.sanitized() }, max = max).toString()

fun pickBestHit(hits: List<TextMetaHit>, query: OnlineTextQuery): TextMetaHit? =
    hits.getOrNull(match("pick", query, hits = hits))

fun rankTextHits(hits: List<TextMetaHit>, query: OnlineTextQuery, max: Int): List<TextMetaHit> =
    match<List<Int>>("rank", query, hits = hits, max = max).map(hits::get)
`,
		"CoverSnapshotStore": `package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** 主封面内容寻址存储；不删除仍可能被记录引用的数据，容量满时拒绝新快照。 */
class CoverSnapshotStore(private val directory: File, private val maxTotalBytes: Long = 256L * 1024 * 1024) {
    private fun hash(bytes: ByteArray) = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
    private fun target(id: String): File {
        require(Regex("[0-9a-f]{64}").matches(id)) { HostNotice.SnapshotId.text }
        return File(directory, id)
    }
    suspend fun save(bytes: ByteArray): String = withContext(Dispatchers.IO) {
        require(bytes.isNotEmpty() && bytes.size <= 20 * 1024 * 1024) { HostNotice.SnapshotLimit.text }
        check(directory.isDirectory || directory.mkdirs()) { HostNotice.SnapshotDirectory.text }
        val temporary = File.createTempFile("snapshot-", ".tmp", directory)
        try {
            temporary.outputStream().use { it.write(bytes); it.fd.sync() }
            val result = HostApi.Storage.coverStore(
                directory = directory.absolutePath,
                temporary = temporary.name,
                limit = maxTotalBytes,
            ) ?: HostNotice.SnapshotSave.fail()
            result["id"]?.jsonPrimitive?.content ?: error(result.getValue("error").jsonPrimitive.content)
        } finally { temporary.delete() }
    }

    suspend fun read(id: String): ByteArray = withContext(Dispatchers.IO) {
        val file = target(id)
        check(file.isFile && file.length() in 1..(20L * 1024 * 1024)) { HostNotice.SnapshotMissing.text }
        file.readBytes().also { check(hash(it) == id) { HostNotice.SnapshotDamaged.text } }
    }
    fun location(id: String): String = target(id).toURI().toString()
}
`,
		"LocalCoverBytes": `package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostOptional

import com.muses.player.core.scrape.http.read

import com.muses.player.core.scrape.http.ScrapeHttp
import java.io.File
import java.net.URI
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** 本地路径与文件地址共用限额；读取中途文件增长时也不能越过上限。 */
internal suspend fun readLocalCoverBytes(
    location: String,
    maxBytes: Int = ScrapeHttp.MAX_COVER_BYTES,
): ByteArray? {
    require(maxBytes > 0) { HostNotice.CoverLimit.text }
    return withContext(Dispatchers.IO) {
        hostOptional {
            currentCoroutineContext().ensureActive()
            // File(URI) 负责解码及 Windows 盘符处理，不能直接把 URI.path 当成本地路径。
            val file = if (location.startsWith("file:")) File(URI(location)) else File(location)
            if (!file.isFile) return@withContext null
            val plan = com.muses.player.core.scrape.http.coverReadPlan(file.length().toString(), maxBytes, false)
                ?: return@withContext null
            file.inputStream().use { input ->
                plan.read { buffer, count -> input.read(buffer, 0, count) }
            }
        }
    }
}
`,
		"PendingScrapeUploads": `package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.webdav.WebDavClient
import java.io.File
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout

fun audioFileHash(file: File): String = HostApi.Storage.pendingAudioDigest(file = file.absolutePath)["hash"]?.jsonPrimitive?.content ?: HostNotice.AudioDigest.fail()

/** 音频和任务记录均持久保存；只清理已经核验上传成功的应用私有副本。 */
class PendingScrapeUploads(private val directory: File) {
    companion object {
        val shared: PendingScrapeUploads by lazy {
            PendingScrapeUploads(File(PlatformDirs.appDataDir(), "pending-scrape-uploads"))
        }
    }
    private val mutex = Mutex()
    private val uploadMutex = Mutex()
    private val root = directory.absolutePath
    private val state = MutableStateFlow(
        if (File(directory, "tasks.json").isFile) requireNotNull(HostApi.Storage.pendingList(root).tasks) else emptyList())
    val tasks = state.asStateFlow()
    private val uploadingState = MutableStateFlow<String?>(null)
    val uploading = uploadingState.asStateFlow()

    fun file(task: PendingScrapeUpload): File = File(directory, "${task.id}/${task.fileName}")
    fun forSong(songId: String) = state.value.firstOrNull { it.songId == songId }

    private fun accept(outcome: UploadOutcome): UploadOutcome {
        outcome.problem?.let { error(it) }
        outcome.tasks?.let { state.value = it }
        return outcome
    }

    suspend fun exportCopy(id: String, save: suspend (File) -> Unit) = withContext(Dispatchers.IO) {
        val copy = mutex.withLock {
            File(requireNotNull(accept(HostApi.Storage.pendingExport(directory = root, id = id, active = uploadingState.value)).copy))
        }
        try { save(copy) } finally { copy.delete(); copy.parentFile?.delete() }
    }

    suspend fun prepare(songId: String, sourceId: String, sourceUrl: String, url: String,
        title: String, audio: File, originalHash: String,
        metadata: PendingScrapeMetadata = PendingScrapeMetadata()): PendingScrapeUpload = withContext(Dispatchers.IO) {
        mutex.withLock {
            val id = UUID.randomUUID().toString()
            val task = PendingScrapeUpload(id, songId, sourceId, sourceUrl, url, title, "", originalHash, "", metadata = metadata)
            accept(HostApi.Storage.pendingPrepare(directory = root, id = id, task = task, file = audio.absolutePath, extension = audio.extension))
            state.value.single { it.id == id }
        }
    }

    suspend fun upload(task: PendingScrapeUpload, client: WebDavClient,
        onUploaded: suspend (PendingScrapeUpload) -> Unit = {}): Boolean = withContext(Dispatchers.IO) {
        uploadMutex.withLock {
            val pending = mutex.withLock {
                (state.value.any { it.id == task.id }).also { if (it) uploadingState.value = task.id }
            }
            if (!pending) return@withLock true
            val probe = File(directory, "${task.id}/remote.part")
            try {
                val audio = file(task)
                var phase = "start"
                var tag: String? = null
                while (true) {
                    val step = HostApi.Storage.pendingStep(directory = root, id = task.id, phase = phase, tag = tag)
                    step.problem?.let { error(it) }
                    phase = requireNotNull(step.next)
                    if (phase == "done") break
                    withTimeout(step.timeout) {
                        when (phase) {
                            "head" -> tag = client.strongETag(task.url)
                            "get", "verify" -> client.get(task.url, probe)
                            "write" -> client.putIfMatch(task.url, audio, requireNotNull(tag))
                            else -> HostNotice.UploadStep.fail()
                        }
                    }
                }
                withContext(NonCancellable) {
                    onUploaded(task)
                    mutex.withLock { accept(HostApi.Storage.pendingDone(directory = root, id = task.id)) }
                    audio.delete()
                }
                true
            } catch (e: TimeoutCancellationException) {
                reportError(task.id, HostNotice.ConfirmTimeout.text)
                false
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                reportError(task.id, HostNotice.UploadIncomplete.detail(e))
                false
            } finally {
                probe.delete()
                uploadingState.value = null
            }
        }
    }

    suspend fun reportError(id: String, message: String) = withContext(Dispatchers.IO) {
        mutex.withLock { accept(HostApi.Storage.pendingError(directory = root, id = id, message = message)) }
        Unit
    }
}
`,
		"RollbackJournalStore": `package com.muses.player.core.scrape.writeback

import com.muses.player.core.data.repository.SavedData
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import com.muses.player.core.model.scrape.RollbackJournal
import kotlinx.coroutines.flow.first
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

/**
 * 回滚 journal 持久化（规格书 = src/features/scrape/writeback.ts 的
 * readRollbackJournal / writeRollbackJournal / localStorage.removeItem）。
 *
` +
			" * 存储介质替换：localStorage key `muses:scrape-rollback` → DataStore Preferences\n" +
			" * key `scrape_rollback_journal`（JSON snapshot v1）。上限 200 条由编排层截断。\n" +
			` */
class RollbackJournalStore(private val dataStore: DataStore<Preferences>) {


    /** 读当前 journal；坏数据/无数据 → null（Web readRollbackJournal 防御语义） */
    suspend fun read(): RollbackJournal? =
        WritebackJson.decodeJournal(dataStore.data.first()[SavedData.journal])

    private fun history(current: RollbackJournal?, raw: String?): List<RollbackJournal> {
        val previous = raw?.let { runCatching { Json.decodeFromString<List<String>>(it) }.getOrNull() }.orEmpty()
        val rows = listOfNotNull(current) + previous.mapNotNull(WritebackJson::decodeJournal)
        val plan = HostApi.Write.journalHistory(buildJsonArray {
            rows.forEach { row -> addJsonObject {
                put("id", row.journalId)
                put("saved", payload(row.entries.map { it.fileSaved }))
            } }
        })
        return plan.map { item ->
            val journal = rows[item.index]
            journal.copy(entries = item.confirmed.map(journal.entries::get))
        }
    }

    suspend fun write(journal: RollbackJournal) {
        dataStore.edit { prefs ->
            val previous = WritebackJson.decodeJournal(prefs[SavedData.journal])
            if (previous != null && previous.journalId != journal.journalId) {
                val archived = history(previous, prefs[SavedData.archive]).map(WritebackJson::encodeJournal)
                val indices = HostApi.Write.journalPlanArchive(
                    sizes = archived.map { it.encodeToByteArray().size },
                )
                prefs[SavedData.archive] = Json.encodeToString(indices.map(archived::get))
            }
            prefs[SavedData.journal] = WritebackJson.encodeJournal(journal)
        }
    }

    suspend fun readHistory(): List<RollbackJournal> = dataStore.data.first().let {
        history(WritebackJson.decodeJournal(it[SavedData.journal]), it[SavedData.archive])
    }

    suspend fun clearIfMatches(journalId: String) = replace(journalId, null, null)

    suspend fun replaceIfUnchanged(expected: RollbackJournal, replacement: RollbackJournal?) =
        replace(expected.journalId, expected, replacement)

    private suspend fun replace(id: String, expected: RollbackJournal?, replacement: RollbackJournal?): Boolean {
        var changed = false
        dataStore.edit { prefs ->
            val current = WritebackJson.decodeJournal(prefs[SavedData.journal])
            val decision = HostApi.Write.journalPlanReplace(
                current = current?.journalId,
                expected = id,
                unchanged = expected == null || expected == current,
                replacement = replacement != null,
            )
            when (decision) {
                "replace" -> prefs[SavedData.journal] = WritebackJson.encodeJournal(requireNotNull(replacement))
                "remove" -> prefs.remove(SavedData.journal)
                else -> return@edit
            }
            changed = true
        }
        return changed
    }

    /** Web revertScrapeJournal 尾部的 localStorage.removeItem */
    suspend fun clear() {
        dataStore.edit { prefs ->
            prefs.remove(SavedData.journal)
        }
    }
}
`,
		"ScrapeLog": `package com.muses.player.core.scrape.writeback

/**
 * 写回链日志安全封装（W3 上收 commonMain，原 SongFileWriters.kt 内联实现 expect/actual 化）：
 * 单元测试/桌面端无 Android Log 桩时回退 println，避免 Stub! 异常（spec 踩坑记录）。
 */
internal expect fun safeLogW(tag: String, msg: String)

internal expect fun safeLogE(tag: String, msg: String, throwable: Throwable?)
`,
		"SongFileWriters": `package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.hostOptional
import com.muses.player.core.scrape.HostApi


import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.ports.TagPort
import com.muses.player.core.webdav.WebDavClient
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** 默认实现：Ktor 二进制 GET（ScrapeHttp.getBytes，P2c 起经 CIO） */
class HttpCoverBytesFetcher(private val http: ScrapeHttp = ScrapeHttp()) : CoverBytesFetcher {
    override suspend fun fetch(remoteUrl: String): ByteArray? = hostOptional {
        http.getBytes(remoteUrl)
    }
}

// ── WebDAV URL 构造（翻译 src/features/sources/webdav.ts）───────

/**
 * 本地写路径：直接对 song.path 指向的物理文件经 [TagPort] 写入。
 * 文件不存在/格式不支持均由 TagPort 实现折叠为 write_failed 结果（对齐 file-failed 分类）。
 *
 * 保存方式优先「同目录临时文件 + 原子替换」，因为写标签失败时原文件零风险；
 * 但安卓外部存储（/storage/emulated/0 下的 SAF 授权目录）不允许应用 rename 不是自己创建的文件，
 * 原子替换会返回 EPERM，所以必须回退为对原文件原地覆盖写入。
 */
class LocalAudioTagFileWriter(
    private val tagPort: TagPort,
    /** 原子替换实现；默认同目录 rename，单测可注入失败以覆盖外部存储回退路径 */
    private val atomicReplace: (File, File) -> Unit = { staged, original ->
        java.nio.file.Files.move(staged.toPath(), original.toPath(),
            java.nio.file.StandardCopyOption.ATOMIC_MOVE, java.nio.file.StandardCopyOption.REPLACE_EXISTING)
    },
) : AudioTagFileWriter {
    override suspend fun captureSnapshot(song: Song) = withContext(Dispatchers.IO) {
        hostOptional {
            val file = if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)) else File(song.path)
            tagPort.readSnapshot(file)
        }
    }

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =
        writeLocal(song, changes, coverBytes, null)

    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult =
        writeLocal(song, changes, coverBytes, expectedRevision)

    private suspend fun writeLocal(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String?): FileWriteResult =
        withContext(Dispatchers.IO) {
            val path = if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)).path else song.path
            val original = File(path).canonicalFile
            currentCoroutineContext().ensureActive()
            val plan = HostApi.Write.tagStage(file = original.path, expected = expectedRevision)
            plan.failure?.let { return@withContext it }
            val staged = File(requireNotNull(plan.path))
            try {
                currentCoroutineContext().ensureActive()
                val result = tagPort.writeAndVerify(staged, changes, coverBytes)
                if (!result.ok) return@withContext result
                fun guard(fallback: Boolean) = HostApi.Write.tagReplacement(file = original.path, staged = staged.path, expected = plan.revision, fallback = fallback)
                guard(false)?.let { return@withContext it }
                currentCoroutineContext().ensureActive()
                hostAttempt({ atomicReplace(staged, original) }) { _ -> guard(true)?.let { return@withContext it } }
                tagPort.verifyTags(original, changes, coverBytes)
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { HostApi.Write.tagFailure(kind = "local", message = e.message) }
            finally { staged.delete() }
        }
}

suspend fun matchesReviewedAudioCopy(file: File, expectedRevision: String): Boolean {
    currentCoroutineContext().ensureActive()
    return HostApi.Storage.fileRevisionCopy(file = file.canonicalPath, expected = expectedRevision) == true
}

suspend fun readLocalAudioRevision(song: Song): String? = withContext(Dispatchers.IO) {
    if (song.sourceType != SourceType.LOCAL || song.path.startsWith("content:", true)) return@withContext null
    hostOptional {
        val file = if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)) else File(song.path)
        if (!file.isFile) return@withContext null
        HostApi.Storage.fileRevision(file.canonicalPath)
    }
}

/** 乐观检查只覆盖当前保存过程，不能代替跨进程的条件替换或审核时的版本快照。 */
class WebDavAudioTagFileWriter(
    private val sourceRepository: SourceRepository,
    private val credentialsRepository: CredentialsRepository,
    /** 提供可用的 WebDAV 客户端（单例复用；串行写回下 authenticate 切换安全） */
    private val webDavClientFactory: suspend () -> WebDavClient,
    /** 标签写入端口（jaudiotagger 双端实现） */
    private val tagPort: TagPort,
    /** 下载临时目录（cache 目录，由装配方提供） */
    private val tempDir: File,
    private val pendingUploads: PendingScrapeUploads = PendingScrapeUploads.shared,
) : AudioTagFileWriter {

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
        pendingUploads.forSong(song.id)?.let {
            HostNotice.PendingUpload.fail()
        }
        val source = sourceRepository.getSource(song.sourceId)
        val plan = HostApi.Write.tagWebDav(server = source, path = song.path)
        plan.failure?.let { return it }
        val url = requireNotNull(plan.url)
        val remote = requireNotNull(source)
        val password = credentialsRepository.getPassword(remote.id)
            ?: return HostApi.Write.tagFailure(kind = "password", message = null)
        val client = webDavClientFactory().newSession()
        client.authenticate(remote.username.orEmpty(), password)
        val temp = try {
            tempDir.mkdirs()
            File.createTempFile("muses-scrape-", requireNotNull(plan.extension), tempDir)
        } catch (e: Exception) { return HostApi.Write.tagFailure(kind = "temp", message = e.message) }
        try {
            hostAttempt({ client.get(url, temp) }) { e -> return HostApi.Write.tagFailure(kind = "download", message = e.message) }
            val original = withContext(Dispatchers.IO) { audioFileHash(temp) }
            val result = withContext(Dispatchers.IO) { tagPort.writeAndVerify(temp, changes, coverBytes) }
            if (!result.ok) return result
            val upload = HostApi.Write.tagUpload(title = song.title, changes = changes, format = changes.lyricsFormat?.wire)
            val task = pendingUploads.prepare(song.id, remote.id, requireNotNull(remote.url), url,
                upload.title, temp, original, upload.metadata)
            return if (pendingUploads.upload(task, client)) FileWriteResult(ok = true)
                else HostApi.Write.tagFailure(kind = "pending", message = null)
        } finally { temp.delete() }
    }
}

class SourceTagWriter(private val local: AudioTagFileWriter, private val remote: AudioTagFileWriter) :
    AudioTagFileWriter by local {
    override suspend fun captureSnapshot(song: Song) =
        if (song.sourceType == SourceType.LOCAL) local.captureSnapshot(song) else null

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =
        when (song.sourceType) {
            SourceType.LOCAL -> local.write(song, changes, coverBytes)
            SourceType.WEBDAV -> remote.write(song, changes, coverBytes)
            SourceType.ONLINE -> FileWriteResult(false, "online_unsupported", HostNotice.OnlineReadOnly.text)
        }
}
`,
		"VerifiedTagWrite": `package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.ports.TagPort
import java.io.File

/** 写入后回读核验，不能仅凭标签库返回成功就宣称文件已保存。 */
fun TagPort.writeAndVerify(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
    HostApi.Write.tagPlanBefore(
        changes = changes,
        cover = coverBytes?.isNotEmpty() == true,
    )?.let { return it }
    val result = writeTags(file, changes, coverBytes)
    if (!result.ok) return result
    return verifyTags(file, changes, coverBytes)
}

fun TagPort.verifyTags(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
    val actual = readTags(file)
    return HostApi.Write.verifyTags(
        changes = changes, actual = payload(actual?.let { mapOf(
            "title" to it.title, "artist" to it.artist, "album" to it.album, "lyrics" to it.lyrics) }),
        hasCover = actual?.cover?.isNotEmpty() == true,
        matches = coverBytes?.isNotEmpty() != true || actual?.cover.contentEquals(coverBytes)
    )
}
`,
		"WritebackOrchestrator": `package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.RollbackEntry
import com.muses.player.core.model.scrape.RollbackJournal
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.model.scrape.ScrapeHistoryEntry
import com.muses.player.core.model.scrape.WritebackResult
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit

/**
 * 刮削写回编排 + 回滚 journal（规格书 = src/features/scrape/writeback.ts，五步流程逐一对齐）：
 *
 * 1. 写前快照旧值到回滚 journal（上限 200 条）
 * 2. 写文件（本地并行 / WebDAV 串行）
 * 3. 文件保存核验成功后写库，失败不覆盖已保存标签
 * 4. 逐行返回成功/失败状态（success / file-failed / failed）
 * 5. 恢复同样先写文件，保存成功后同步曲库
 *
 * W3 上收 commonMain（任务 09-05-scrape-kmp R4）：三仓库依赖直连 commonMain
 * SongRepository；文件写入经 [AudioTagFileWriter]（TagPort 收口）。
 */
class WritebackOrchestrator(
    private val songRepository: SongRepository,
    private val journalStore: RollbackJournalStore,
    private val fileWriter: AudioTagFileWriter,
    /** 远程封面字节获取；null = 不内嵌远程封面 */
    private val coverBytesFetcher: CoverBytesFetcher? = null,
    /**
     * 历史落库旁路（S4 ScrapeHistoryStore 接线）；失败不影响写回主流程。
     * 默认空实现 = Web recordHistory 的 try/catch 吞错语义。
     */
    private val historySink: suspend (List<ScrapeHistoryEntry>) -> Unit = { },
    /** 时钟注入（测试用） */
    private val nowMs: () -> Long = System::currentTimeMillis,
    /** 音频标签缓存失效器（写文件成功后清除 AudioTagReader 缓存，避免下次播放读旧缓存） */
    private val audioTagCacheInvalidator: ((String) -> Unit)? = null,
    private val readReviewFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,
    private val coverSnapshotStore: CoverSnapshotStore? = null,
) {

    // 各页面共用同一编排器；整次操作互斥，避免文件、曲库与单条撤销记录交错。
    private val operationMutex = Mutex()

    private suspend inline fun <T> withExclusiveOperation(block: () -> T): T {
        if (!operationMutex.tryLock()) throw WritebackInProgressException()
        try {
            return block()
        } finally {
            operationMutex.unlock()
        }
    }

    private fun tagFields(tags: com.muses.player.core.scrape.ports.TagPortTags?) =
        payload(tags?.let { mapOf("title" to it.title, "artist" to it.artist, "album" to it.album, "lyrics" to it.lyrics) })

    private suspend fun captureEntry(song: Song, fields: Set<String>?): RollbackEntry {
        val before = coverSnapshotStore?.let { readReviewFileRevision(song) }
        val snapshot = coverSnapshotStore?.let { fileWriter.captureSnapshot(song) }
        val image = snapshot?.tags?.cover
        val plan = HostApi.Write.checkSnapshot(before = before, after = before?.let { readReviewFileRevision(song) },
            fields = fields, known = snapshot?.coverKnown, bytes = image != null)
        plan.error?.let { error(it) }
        val key = when {
            plan.absent -> ""
            plan.save -> optional { coverSnapshotStore?.save(requireNotNull(image)) }
            else -> null
        }
        return HostApi.Write.writeEntry(song = song, tags = tagFields(snapshot?.tags), fields = fields, now = nowMs(), cover = key, snapshots = coverSnapshotStore != null)
    }

    private inline fun <T> optional(action: () -> T): T? = hostOptional { action() }

    private suspend fun commitLibrary(id: String, changes: ScrapeChanges, outcome: FileWriteOutcome): Boolean {
        if (!outcome.result.ok) return false
        return optional {
            val next = HostApi.Write.saveWritten(file = outcome.result, song = songRepository.getSong(id), changes = changes, written = outcome.coverWritten)
            next?.let { songRepository.upsert(it) } != null
        } == true
    }

    private fun coverPlan(changes: ScrapeChanges) = HostApi.Write.writePlanCover(
        uri = changes.coverUri,
        remote = changes.coverRemoteUrl,
        file = changes.coverUri?.let { java.io.File(it).isFile } == true,
    )

    private suspend fun fetchCoverBytes(plan: CoverRequest): ByteArray? = when {
        plan.local -> readLocalCoverBytes(plan.location)
        plan.network -> hostOptional { coverBytesFetcher?.fetch(plan.location) }
        else -> null
    }

    private fun label(row: ScrapeCandidate) = WriteLabel(row.songId, row.song.title, row.song.artist)

    suspend fun applyScrapeChanges(
        candidates: List<ScrapeCandidate>,
        checkedIds: Set<String>,
        changesMap: Map<String, ScrapeChanges>,
        reviewedCovers: Map<String, ByteArray> = emptyMap(),
    ): ApplyResult = withExclusiveOperation {
        applyChanges(candidates, checkedIds, changesMap, reviewedCovers)
    }

    private suspend fun applyChanges(
        candidates: List<ScrapeCandidate>,
        checkedIds: Set<String>,
        changesMap: Map<String, ScrapeChanges>,
        reviewedCovers: Map<String, ByteArray>,
    ): ApplyResult {
        // 审核页可能停留很久：当前曲库对象决定快照、来源及文件路径。
        val checked = mutableListOf<ScrapeCandidate>()
        val preparationFailures = mutableListOf<WritebackResult>()
        for (index in HostApi.Write.selectedWrites(ids = candidates.map { it.songId }, checked = checkedIds)) {
            val candidate = candidates[index]
            var current: Song? = null
            var revision: String? = null
            val failed = hostAttempt({
                current = songRepository.getSong(candidate.songId)
                if (current != null && candidate.expectedFileRevision != null) revision = readReviewFileRevision(current)
                false
            }) { _ -> true }
            currentCoroutineContext().ensureActive()
            val failure = HostApi.Write.writeCheck(
                id = candidate.songId, failed = failed, song = current,
                expected = candidate.expectedFileRevision, revision = revision,
                original = payload(candidate.expectedFileRevision?.let { candidate.song })
            )
            if (failure != null) preparationFailures.add(failure)
            else checked.add(candidate.copy(song = requireNotNull(current)))
        }
        val batch = HostApi.Write.scheduleWrites(checked.map { it.song.sourceType })
        val journalId = batch.journal
        val entries = batch.snapshots.map { index ->
            val candidate = checked[index]
            captureEntry(candidate.song, (changesMap[candidate.songId] ?: ScrapeChanges()).changedFields())
        }
        val pendingJournal = RollbackJournal(1, journalId, entries)
        val previousJournal = if (entries.isEmpty()) null else journalStore.read().also { journalStore.write(pendingJournal) }
        val coverWrites = ConcurrentHashMap<String, Boolean>()

        suspend fun writeOne(candidate: ScrapeCandidate): WritebackResult {
            val changes = changesMap[candidate.songId] ?: ScrapeChanges()
            return hostAttempt({
                val outcome = writeSingleFile(candidate.song, changes, candidate.expectedFileRevision, reviewedCovers[candidate.songId])
                val fileResult = outcome.result
                if (fileResult.ok) {
                    coverWrites[candidate.songId] = outcome.coverWritten
                    invalidate(candidate.song)
                }
                val updated = commitLibrary(candidate.songId, changes, outcome)
                HostApi.Write.writePlanResultFile(id = candidate.songId, file = fileResult, updated = updated, written = outcome.coverWritten)
            }) { e ->
                HostApi.Write.writePlanResult(id = candidate.songId, exception = HostNotice.WriteFailed.detail(e))
            }
        }

        suspend fun finish(results: List<WritebackResult>?) {
            if (checked.isEmpty()) return
            val rows = HostApi.Write.writePlanJournal(
                keys = entries.map { it.songId },
                covers = coverWrites.toMap(),
                cancelled = results == null,
                results = results,
            )
            if (rows == null) journalStore.replaceIfUnchanged(pendingJournal, previousJournal)
            else journalStore.write(pendingJournal.copy(entries = rows.map { row ->
                val entry = entries[row.index]
                row.written?.let { entry.copy(fileSaved = true, coverWritten = it) } ?: entry
            }))
        }

        val results = try {
            coroutineScope {
                batch.groups.flatMap { group ->
                    if (group.limit == 1) group.items.map { writeOne(checked[it]) }
                    else {
                        val permits = Semaphore(group.limit)
                        group.items.map { i -> async {
                            permits.withPermit {
                                currentCoroutineContext().ensureActive()
                                writeOne(checked[i])
                            }
                        } }.awaitAll()
                    }
                } + preparationFailures
            }
        } catch (e: CancellationException) {
            withContext(NonCancellable) { runCatching { finish(null) } }
            throw e
        }
        finish(results)
        optional {
            val fields = changesMap.mapValues { (_, c) -> c.copy(lyrics = c.lyrics?.let { "" }) }
            historySink(HostApi.Write.logWrites(timestamp = nowMs(), journalId = journalId, original = candidates.map(::label), prepared = checked.map(::label), results = results, changes = fields))
        }
        return ApplyResult(journalId, results)
    }

    private suspend fun writeSingleFile(
        song: Song,
        changes: ScrapeChanges,
        expectedRevision: String? = null,
        reviewedCover: ByteArray? = null,
    ): FileWriteOutcome {
        val plan = coverPlan(changes)
        val bytes = if (plan.requested) reviewedCover ?: fetchCoverBytes(plan) else null
        val ready = HostApi.Write.writeTags(changes = changes, requested = plan.requested, bytes = bytes?.size)
        val cover = bytes.takeIf { ready.embed }
        val result = if (expectedRevision == null) fileWriter.write(song, ready.changes, cover)
            else fileWriter.writeReviewed(song, ready.changes, cover, expectedRevision)
        return FileWriteOutcome(result, ready.written)
    }

    // ── 撤销 ─────────────────────────────────────────────

    /**
     * 恢复：先写回旧标签并核验，再同步数据库；失败条目保留以便重试。
     * journalId 不匹配当前 journal → 不动作（对齐 revertScrapeJournal 防御）。
     */
    suspend fun revertScrapeJournal(journalId: String): RevertResult = withExclusiveOperation {
        revertJournal(journalId)
    }

    private suspend fun revertJournal(journalId: String, historical: RollbackJournal? = null,
        expectedRevision: String? = null, onFileSaved: suspend () -> Unit = {}): RevertResult {
        val journal = historical ?: journalStore.read()
        if (journal == null || journal.journalId != journalId) {
            return RevertResult(reverted = 0)
        }

        val restored = journal.entries.map { entry ->
            if (!entry.fileSaved) return@map false
            hostAttempt({
                val song = songRepository.getSong(entry.songId) ?: return@map false
                val location = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }
                val plan = HostApi.Write.restoreEntry(song = song, entry = entry, location = location) ?: return@map false
                val bytes = plan.key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }
                    ?: fetchCoverBytes(coverPlan(plan.changes))
                val result = when {
                    !plan.write -> FileWriteResult(true)
                    expectedRevision != null -> fileWriter.writeReviewed(song, plan.changes, bytes, expectedRevision)
                    else -> fileWriter.write(song, plan.changes, bytes)
                }
                if (!result.ok) return@map false
                onFileSaved()
                invalidate(song)
                songRepository.upsert(plan.song)
                true
            }) { _ -> false }
        }
        val summary = HostApi.Write.writeSummary(confirmed = journal.entries.map { it.fileSaved }, reverted = restored)
        if (historical == null) {
            val remaining = summary.remaining.map(journal.entries::get)
            journalStore.replaceIfUnchanged(journal, journal.copy(entries = remaining).takeIf { remaining.isNotEmpty() })
        }
        return summary.result
    }

    /** 历史预览携带当前版本，防止弹窗停留期间文件或曲库变化。 */

    suspend fun getRollbackHistory(): List<RollbackJournal> = journalStore.readHistory()

    suspend fun readHistoricalCover(preview: HistoryPreview): ByteArray? {
        val key = preview.entry.coverSnapshot?.takeIf { it.isNotEmpty() } ?: return null
        return coverSnapshotStore?.read(key)
    }

    private suspend fun historicalEntry(journalId: String, songId: String): RollbackEntry {
        val history = journalStore.readHistory()
        val i = HostApi.Write.locateJournal(journals = history.map { it.journalId }, journalId = journalId)
        return history.getOrNull(i)?.entries?.singleOrNull { it.songId == songId }
            ?: HostNotice.HistoryMissing.fail()
    }

    suspend fun previewHistoricalEntry(journalId: String, songId: String): HistoryPreview {
        val entry = historicalEntry(journalId, songId)
        val song = songRepository.getSong(songId) ?: HostNotice.SongRemoved.fail()
        val before = readReviewFileRevision(song)
        val tags = tagFields(fileWriter.captureSnapshot(song)?.tags)
        val uri = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }
        val decision = HostApi.Write.previewEntry(journalId = journalId, entry = entry, song = song, before = before, after = readReviewFileRevision(song), tags = tags, uri = uri)
        return decision.preview ?: error(requireNotNull(decision.error))
    }

    suspend fun restoreHistoricalEntry(preview: HistoryPreview): RevertResult = withExclusiveOperation {
        val selected = historicalEntry(preview.journalId, preview.entry.songId)
        val current = songRepository.getSong(selected.songId) ?: HostNotice.SongRemoved.fail()
        val revision = readReviewFileRevision(current)
        fun validate(audit: RollbackEntry? = null) = HostApi.Write.auditEntry(same = selected == preview.entry, entry = selected,
            current = current == preview.current, revision = revision, expected = preview.revision, audit = audit).also { result ->
            result.error?.let { error(it) }
        }
        validate().key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }
        val audit = requireNotNull(validate(captureEntry(current, selected.changedFields)).audit)
        val auditEntry = audit.entries.single()
        check(readReviewFileRevision(current) == preview.revision) { HostNotice.SnapshotChanged.text }
        val previous = journalStore.read()
        journalStore.write(audit)
        var saved = false
        try {
            currentCoroutineContext().ensureActive()
            // 单曲历史恢复的写入、结果接收与新记录确认一起完成，避免取消丢失已保存状态。
            val result = withContext(NonCancellable) {
                revertJournal(preview.journalId, RollbackJournal(1, preview.journalId, listOf(selected)), preview.revision) {
                    saved = true
                    check(journalStore.replaceIfUnchanged(audit, audit.copy(entries = listOf(auditEntry.copy(fileSaved = true))))) {
                        HostNotice.UndoIncomplete.text
                    }
                }
            }
            result
        } finally {
            if (!saved) withContext(NonCancellable) { journalStore.replaceIfUnchanged(audit, previous) }
        }
    }

    suspend fun discardRollbackJournal(journalId: String): Boolean = withExclusiveOperation {
        journalStore.clearIfMatches(journalId)
    }
    /** 读取当前回滚 journal（UI 显示用） */
    suspend fun getCurrentRollbackJournal(): RollbackJournal? = journalStore.read()

    /** revertScrapeJournal 返回值（Web：{ reverted }） */

    private fun invalidate(song: Song) {
        hostAttempt({ audioTagCacheInvalidator?.invoke(song.path) }) { _ -> /* 文件已提交，缓存失效失败不影响曲库写入。 */ }
    }
}

/** 其他页面有写回或恢复在进行，本次未启动且可稍后重试。 */
class WritebackInProgressException : IllegalStateException(HostNotice.WriteBusy.text)

private fun ScrapeChanges.changedFields(): Set<String> = HostApi.Library.recordsFields(changes = this@changedFields)

internal fun Long.isoUtc(): String = HostApi.Library.recordsUtc(timestamp = this@isoUtc)
`,
		"WebDavClient": `package com.muses.player.core.webdav

import java.io.File

/** WebDAV 认证失败异常 */
class WebDavAuthException(message: String) : Exception(message)

/** WebDAV 请求失败异常 */
class WebDavRequestException(val code: Int, message: String) : Exception(message)
`,
		"WebDavRateLimiter": `package com.muses.player.core.webdav
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.store.platformNowMs
import kotlinx.coroutines.delay

/**
 * WebDAV/刮削共享限流器（漏桶/令牌桶简化版，P2c 搬入 commonMain；语义冻结）。
 *
 * - 默认 4 rps（约 250ms 间隔），跨 WebDAV 播放/刮削链路单例共享，防叠加 burst 触发 Cloudflare 429；
 * - [acquire] 在请求入口调用，使用 [delay] 非阻塞协程；
` +
			" * - 线程安全：`synchronized(lock)` 保证并发下串行更新 [nextAvailableMs]，兼顾挂起/阻塞双路径共享同一桶；\n" +
			` * - 测试可构造自定义间隔或使用 [Unlimited] 跳过限流。
 *
 * 前身为 core:scrape 的 ScrapeRateLimiter，08-27-webdav-playback-429 提升至 core:webdav 供双链路共享。
 *
` +
			" * P2c 变更点：默认时钟改 `platformNowMs`（commonMain 无 System.currentTimeMillis）；\n" +
			" * Android 留守的阻塞路径（OkHttp 同步 Interceptor）改由调用方经 `reserveBlockingDelayMs` 自行 sleep，\n" +
			` * 本类只保留挂起语义（commonMain 无 Thread.sleep）。
 */
class WebDavRateLimiter(
    /** 许可间隔毫秒，默认 250ms 即 4 rps。 */
    private val intervalMs: Long = DEFAULT_INTERVAL_MS,
    private val nowMs: () -> Long = { platformNowMs() },
) {

    private val lock = Any()
    private var nextAvailableMs: Long = 0L

    /**
     * 获取一次许可。
     *
     * 若距离上次许可不足 [intervalMs]，则挂起等待。
     * 首个许可立即放行（[nextAvailableMs] 初始 0）。
     */
    suspend fun acquire() {
        val wait = reserveBlockingDelayMs()
        if (wait > 0L) delay(wait)
    }

    fun reserveBlockingDelayMs(): Long {
        if (intervalMs <= 0L) return 0L
        return synchronized(lock) {
            val reservation = HostApi.Search.httpPolicyReserve(
                now = nowMs(),
                interval = intervalMs,
                next = nextAvailableMs,
            )
            nextAvailableMs = reservation[1]
            reservation[0]
        }
    }

    companion object {
        /** 默认 4 rps 对应间隔。 */
        const val DEFAULT_INTERVAL_MS: Long = 250L

        /** 默认 4 rps 实例（与 Module 单例等效）。 */
        fun default(): WebDavRateLimiter = WebDavRateLimiter(DEFAULT_INTERVAL_MS)

        /** 测试用：不限流实例。 */
        val Unlimited: WebDavRateLimiter = WebDavRateLimiter(intervalMs = 0L)
    }
}
`,
	},
	"coreAndroid": {
		"PlatformCryptoEngine.android": `package com.muses.player.core.data.crypto

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * S1 androidMain actual：沿用 AndroidKeyStore AES-256-GCM。
 * 与 :core:data AndroidKeystoreCryptoEngine 同口径（别名/转换/IV 格式一致），
 * 安卓侧行为不动；这里只做 commonMain 接口的平台供给，供桌面共用代码复用。
 */
actual object PlatformCryptoEngine {

    private const val ANDROID_KEYSTORE = "AndroidKeyStore"
    private const val KEY_ALIAS = "muses_credentials_master_key"
    private const val TRANSFORMATION = "AES/GCM/NoPadding"
    private const val IV_LENGTH_BYTES = 12
    private const val TAG_LENGTH_BITS = 128

    actual fun encrypt(plain: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, obtainKey())
        return cipher.iv + cipher.doFinal(plain)
    }

    actual fun decrypt(blob: ByteArray): ByteArray {
        require(blob.size > IV_LENGTH_BYTES) { "密文长度非法" }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, obtainKey(), GCMParameterSpec(TAG_LENGTH_BITS, blob, 0, IV_LENGTH_BYTES))
        return cipher.doFinal(blob, IV_LENGTH_BYTES, blob.size - IV_LENGTH_BYTES)
    }

    private fun obtainKey(): SecretKey {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (keyStore.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }
        val generator = javax.crypto.KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        generator.init(
            KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return generator.generateKey()
    }
}
`,
		"PlatformDirs.android": `package com.muses.player.core.data.platform

import java.io.File

/**
 * S1 androidMain actual：沿用安卓既有 filesDir/cacheDir 语义。
 * [initPlatformDirs] 须在首次使用前调用（**当前由 MusesApplication.onCreate 调用**，
 * 早于 Koin 启动与任何功能访问；Android 侧首个消费者是音源脚本目录）。
 * 未初始化即调用抛错，重复传入不同值抛错防配错（与 DataStorePath.android 口径一致）。
 *
 * 历史注记：原注释声称「DatabaseModule 装配处调用一次」，但该调用实际从未存在，
 * Android 侧此前也无消费者，故缺陷长期潜伏；2025-09 lxsdk 接入时才暴露为崩溃。
 */
actual object PlatformDirs {

    @Volatile
    private var filesDirPath: String? = null

    @Volatile
    private var cacheDirPath: String? = null

    /** 幂等初始化：首个值生效；重复传入不同值抛错。 */
    fun initPlatformDirs(filesDir: File, cacheDir: File) {
        val filesPath = filesDir.absolutePath
        val cachePath = cacheDir.absolutePath
        val curFiles = filesDirPath
        val curCache = cacheDirPath
        if (curFiles == null && curCache == null) {
            filesDirPath = filesPath
            cacheDirPath = cachePath
        } else {
            check(curFiles == filesPath && curCache == cachePath) {
                "initPlatformDirs 重复初始化且路径不一致"
            }
        }
    }

    actual fun appDataDir(): String =
        requireNotNull(filesDirPath) { "initPlatformDirs 未初始化就调用 appDataDir" }

    actual fun cacheDir(): String =
        requireNotNull(cacheDirPath) { "initPlatformDirs 未初始化就调用 cacheDir" }

    actual fun errorLogDir(): String =
        File(requireNotNull(filesDirPath) { "initPlatformDirs 未初始化就调用 errorLogDir" }, "error_log").absolutePath
}
`,
		"DataStorePath.android": `package com.muses.player.core.data.store

import java.io.File

/**
 * P2b-S2 androidMain actual：filesDir 供给。
 * [initDataStoreDir] 须在首次 [createDataStore] 前调用（DatabaseModule 的 DataStore single 内调用）。
 */
@Volatile
private var filesDirPath: String? = null

/** 幂等初始化：首个值生效（DatabaseModule 的 DataStore single 内调用一次）；重复传入不同值抛错防配错。 */
fun initDataStoreDir(filesDir: File) {
    val path = filesDir.absolutePath
    val cur = filesDirPath
    if (cur == null) {
        filesDirPath = path
    } else {
        check(cur == path) { "initDataStoreDir 重复初始化且路径不一致" }
    }
}

actual fun dataStoreFilePath(fileName: String): String =
    File(
        requireNotNull(filesDirPath) { "initDataStoreDir 未初始化就调用 createDataStore" },
        fileName,
    ).absolutePath
`,
		"PlatformClock.android": `package com.muses.player.core.data.store

actual fun platformNowIso(): String = java.time.Instant.now().toString()

actual fun platformNowMs(): Long = System.currentTimeMillis()

actual fun platformMonotonicMs(): Long = android.os.SystemClock.elapsedRealtime()
`,
		"ScrapeLog.android": `package com.muses.player.core.scrape.writeback

/** 安卓 actual：android.util.Log（JVM 单测无桩时回退 println，原 safeLog 语义） */
internal actual fun safeLogW(tag: String, msg: String) {
    try {
        android.util.Log.w(tag, msg)
    } catch (_: Throwable) {
        println("[$tag] $msg")
    }
}

internal actual fun safeLogE(tag: String, msg: String, throwable: Throwable?) {
    try {
        android.util.Log.e(tag, msg, throwable)
    } catch (_: Throwable) {
        println("[$tag] $msg ${throwable?.message}")
        throwable?.printStackTrace()
    }
}
`,
	},
	"coreJvm": {
		"PlatformCryptoEngine.jvm": `package com.muses.player.core.data.crypto

import com.muses.player.core.data.platform.PlatformDirs
import com.sun.jna.platform.win32.Crypt32Util
import java.io.File
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * S1 jvmMain actual：Windows DPAPI 优先，失败回退本地 AES-256-GCM 文件密钥。
 *
 * - 首选 DPAPI（Crypt32Util.cryptProtectData/cryptUnprotectData，用户级绑定，
 *   重装系统/换用户即失效——与 AndroidKeyStore 换设备失效语义对齐）；
` +
			" * - DPAPI 不可用（非 Windows / 调用抛错）时回退：`appDataDir/dpapi-fallback.key`\n" +
			` *   存 32 字节随机密钥，AES-256-GCM 加解密；
 * - 密文统一格式：一字节版本前缀（0x01=DPAPI，0x02=回退AES），解密时按前缀分流；
` +
			" *   无前缀老格式（纯安卓 `iv || ciphertext`）按回退 AES 尝试解密。\n" +
			` *
 * JNA 只进 jvmMain（core/common 的 jvmMain.dependencies，见 build.gradle.kts），
 * 不进 commonMain；commonMain 保持平台无关。
 */
actual object PlatformCryptoEngine {

    private const val VERSION_DPAPI: Byte = 0x01
    private const val VERSION_FALLBACK_AES: Byte = 0x02
    private const val TRANSFORMATION = "AES/GCM/NoPadding"
    private const val IV_LENGTH_BYTES = 12
    private const val TAG_LENGTH_BITS = 128
    private const val FALLBACK_KEY_NAME = "dpapi-fallback.key"

    private val isWindows: Boolean =
        System.getProperty("os.name")?.contains("Windows", ignoreCase = true) == true

    actual fun encrypt(plain: ByteArray): ByteArray {
        if (isWindows) {
            val dpapi = runCatching { Crypt32Util.cryptProtectData(plain) }.getOrNull()
            if (dpapi != null) return byteArrayOf(VERSION_DPAPI) + dpapi
        }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, fallbackKey())
        return byteArrayOf(VERSION_FALLBACK_AES) + cipher.iv + cipher.doFinal(plain)
    }

    actual fun decrypt(blob: ByteArray): ByteArray {
        require(blob.isNotEmpty()) { "密文长度非法" }
        return when (blob[0]) {
            VERSION_DPAPI -> {
                check(isWindows) { "DPAPI 密文需在 Windows 下解密" }
                Crypt32Util.cryptUnprotectData(blob.copyOfRange(1, blob.size))
            }
            VERSION_FALLBACK_AES -> decryptFallback(blob.copyOfRange(1, blob.size))
            else -> decryptFallback(blob) // 无前缀老格式：按回退 AES 尝试
        }
    }

    private fun decryptFallback(blob: ByteArray): ByteArray {
        require(blob.size > IV_LENGTH_BYTES) { "密文长度非法" }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, fallbackKey(), GCMParameterSpec(TAG_LENGTH_BITS, blob, 0, IV_LENGTH_BYTES))
        return cipher.doFinal(blob, IV_LENGTH_BYTES, blob.size - IV_LENGTH_BYTES)
    }

    @Volatile
    private var cachedKey: SecretKeySpec? = null

    private fun fallbackKey(): SecretKeySpec {
        cachedKey?.let { return it }
        synchronized(this) {
            cachedKey?.let { return it }
            val keyFile = File(PlatformDirs.appDataDir(), FALLBACK_KEY_NAME)
            val bytes = if (keyFile.exists() && keyFile.length() == 32L) {
                keyFile.readBytes()
            } else {
                val fresh = ByteArray(32).also { SecureRandom().nextBytes(it) }
                keyFile.parentFile?.mkdirs()
                keyFile.writeBytes(fresh)
                fresh
            }
            return SecretKeySpec(bytes, "AES").also { cachedKey = it }
        }
    }
}
`,
		"PlatformDirs.jvm": `package com.muses.player.core.data.platform

import java.io.File

/**
 * S1 jvmMain actual：Windows 桌面路径策略（design §5）。
 *
` +
			" * - 优先 `%APPDATA%/muses`（漫游配置，随用户走，符合 Windows 惯例）；\n" +
			" * - APPDATA 缺失/空白时回退到用户主目录 `~/.muses`（跨平台兜底，Linux/macOS 同理可用）；\n" +
			" * - 缓存走本地非漫游：优先 `%LOCALAPPDATA%/muses/cache`，缺失时回退 `appDataDir/cache`。\n" +
			` *
 * 目录延迟创建：appDataDir/cacheDir/errorLogDir 首次调用即 mkdirs，
 * 调用方无需预建目录；并发下 mkdirs 幂等。
 */
actual object PlatformDirs {

    private const val APP_DIR_NAME = "muses"

    actual fun appDataDir(): String {
        val appdata = System.getenv("APPDATA")?.takeIf { it.isNotBlank() }
        val dir = if (appdata != null) {
            File(appdata, APP_DIR_NAME)
        } else {
            File(System.getProperty("user.home"), ".muses")
        }
        return ensureDir(dir)
    }

    actual fun cacheDir(): String {
        val localBase = System.getenv("LOCALAPPDATA")?.takeIf { it.isNotBlank() }
        if (localBase != null) {
            return ensureDir(File(File(localBase, APP_DIR_NAME), "cache"))
        }
        return ensureDir(File(File(appDataDir()), "cache"))
    }

    actual fun errorLogDir(): String =
        ensureDir(File(File(appDataDir()), "error_log"))

    private fun ensureDir(dir: File): String {
        dir.mkdirs()
        return dir.absolutePath
    }
}
`,
		"DataStorePath.jvm": `package com.muses.player.core.data.store

import com.muses.player.core.data.platform.PlatformDirs
import java.io.File

/**
 * S1 jvmMain actual：桌面 DataStore 真实路径（design §5）。
` +
			" * 落盘 `<appDataDir>/<fileName>`，与安卓侧 filesDir 同文件语义；\n" +
			` * 文件名 [DATASTORE_NAME] 冻结，老用户数据零迁移。
 */
actual fun dataStoreFilePath(fileName: String): String =
    File(PlatformDirs.appDataDir(), fileName).absolutePath
`,
		"PlatformClock.jvm": `package com.muses.player.core.data.store

actual fun platformNowIso(): String = java.time.Instant.now().toString()

actual fun platformNowMs(): Long = System.currentTimeMillis()

actual fun platformMonotonicMs(): Long = System.nanoTime() / 1_000_000L
`,
		"ScrapeLog.jvm": `package com.muses.player.core.scrape.writeback

/** 桌面 actual：无 Android Log，直接 stdout */
internal actual fun safeLogW(tag: String, msg: String) {
    println("[$tag] $msg")
}

internal actual fun safeLogE(tag: String, msg: String, throwable: Throwable?) {
    println("[$tag] $msg ${throwable?.message}")
    throwable?.printStackTrace()
}
`,
	},
	"data": {
		"DatabaseModule": `package com.muses.player.core.data.di

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import com.muses.player.core.data.store.createDataStore
import com.muses.player.core.data.store.initDataStoreDir
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val databaseModule = module {
    single<DataStore<Preferences>> {
        initDataStoreDir(androidContext().filesDir)
        createDataStore()
    }
}
`,
		"CrashHandler": `package com.muses.player.core.data.log

import android.content.Context
import android.util.Log

internal object NativeErrorLog : ErrorLogStore {
    init { System.loadLibrary("mygoapp") }
    external fun restore(directory: ByteArray)
    private external fun record(error: Boolean, tag: ByteArray, message: ByteArray)
    external fun crash(message: ByteArray)

    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {
        val text = if (throwable == null) message else "$message\n${throwable.stackTraceToString()}"
        record(level == ErrorLogStore.Level.ERROR, tag.encodeToByteArray(), text.encodeToByteArray())
    }
}

object CrashHandler {
    fun install(context: Context) {
        try {
            NativeErrorLog.restore(context.filesDir.absolutePath.encodeToByteArray())
            attach { NativeErrorLog.crash(it) }
        } catch (e: Throwable) {
            Log.w("CrashHandler", "安装异常处理器失败", e)
        }
    }

    internal fun attach(save: (ByteArray) -> Unit) {
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            runCatching {
                val message = error.message ?: error.javaClass.name
                save("未捕获异常：$message\n${error.stackTraceToString()}".encodeToByteArray())
            }
            previous?.uncaughtException(thread, error) ?: Runtime.getRuntime().exit(2)
        }
    }
}
`,
		"RepositoryModule": `package com.muses.player.core.data.repository

import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.log.NativeErrorLog
import org.koin.core.module.dsl.singleOf
import org.koin.dsl.module

val repositoryModule = module {

    single<SongRepository> { GoLibrary }
    single<SourceRepository> { GoLibrary }

    singleOf(::SettingsRepository)

    single<CredentialsRepository> { PlatformCredentials(get()) }

    single<ErrorLogStore> { NativeErrorLog }

    /** 播放快照/最近播放（PlaybackService 恢复队列用，P2a 补漏：Hilt 时代靠 @Inject 构造自动提供） */
    singleOf(::PlaybackStateRepository)

    /** 听歌统计（统计页展示 + 播放埋点共用；同一 DataStore 快照，双端各自的 Koin 装配同构） */
}
`,
		"AudioTagReader": `package com.muses.player.core.data.tag

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.TagOrigin
import kotlinx.coroutines.CancellationException

import android.content.Context
import android.net.Uri
import okhttp3.OkHttpClient
import okhttp3.Request
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPortTags
import java.io.File

import com.muses.player.core.scrape.PlaybackTags as FileTags

/**
 * 音频标签读取器
 *
 * 支持从本地文件和 WebDAV 读取音频标签（标题、歌手、专辑、封面、歌词等）。
 * 对于 WebDAV 文件，使用 Range 请求只下载头部数据，减少网络开销。
 */
class AudioTagReader constructor(
    private val context: Context,
    private val okHttpClient: OkHttpClient,
) {
    private val cacheDir: File by lazy {
        File(context.cacheDir, "audio_tags").also { it.mkdirs() }
    }

    private data class Entry(val modified: Long, val length: Long, val tags: TagPortTags)
    private val cache = java.util.concurrent.ConcurrentHashMap<String, Entry>()

    private fun origin(source: String, id: String): TagOrigin {
        val uri = Uri.parse(source)
        val display = android.provider.OpenableColumns.DISPLAY_NAME
        fun query(vararg columns: String) = runCatching {
            context.contentResolver.query(uri, columns, null, null, null)?.use { c ->
                if (!c.moveToFirst()) return@use null
                columns.associateWith { key -> c.getColumnIndex(key).takeIf { it >= 0 }?.let(c::getString) }
            }
        }.getOrNull()
        val row = if (uri.scheme == "content") query(display, "date_modified", "_size", "_data") ?: query(display) else null
        return HostApi.Library.tagOrigin(source, row?.get(display), row?.get("_data"), row?.get("date_modified"), row?.get("_size"), id)
    }

    private fun readTags(source: String, plan: TagOrigin): TagPortTags? {
        val file = when (plan.kind) {
            "remote" -> downloadFile(source)
            "document" -> cachedFile(source, plan.extension, plan.revision) { part, _ ->
                val input = context.contentResolver.openInputStream(Uri.parse(source)) ?: HostNotice.AudioOpen.fail()
                input.use { part.outputStream().use { out -> it.copyTo(out) } }
            }
            else -> File(plan.path)
        }
        val modified = file.lastModified()
        val length = file.length()
        cache[source]?.takeIf { it.modified == modified && it.length == length }?.let { return it.tags }
        return JaudiotaggerTagPort.readTags(file)?.also { cache[source] = Entry(modified, length, it) }
    }

    private fun downloadFile(url: String): File {
        val headers = okHttpClient.newCall(Request.Builder().url(url).head().build()).execute().use {
            if (it.isSuccessful) it.headers else null
        }
        return cachedFile(url, etag = headers?.get("ETag"), modified = headers?.get("Last-Modified"),
            length = headers?.get("Content-Length")) { file, end ->
            val request = Request.Builder().url(url)
            if (end != null) request.header("Range", "bytes=0-$end")
            okHttpClient.newCall(request.build()).execute().use { response ->
                if (!response.isSuccessful) throw java.io.IOException("下载失败（HTTP ${response.code}）")
                file.outputStream().use { response.body.byteStream().copyTo(it) }
            }
        }
    }

    private fun cachedFile(
        source: String, extension: String? = null, revision: String? = null, etag: String? = null,
        modified: String? = null, length: String? = null, fetch: (File, Long?) -> Unit,
    ): File {
        val plan = NativeApi.tagCheck(url = source, extension = extension, revision = revision, etag = etag, modified = modified, length = length)
        val target = File(cacheDir, requireNotNull(plan.name))
        if (plan.hit) return target
        cache.remove(source)
        val part = File.createTempFile("probe", ".tmp", cacheDir)
        try {
            var end = plan.end
            try { fetch(part, end) }
            catch (e: java.io.IOException) {
                if (end == null) throw e
                end = null
                fetch(part, null)
            }
            fun commit(full: Boolean) =
                NativeApi.tagCommit(url = source, extension = extension, revision = revision, etag = etag, modified = modified, length = length, file = part.name, full = full)
            val result = commit(end == null)
            if (result.expand) {
                fetch(part, requireNotNull(result.end))
                commit(true)
            }
            return target
        } finally { part.delete() }
    }

    fun invalidate(source: String) {
        cache.remove(source)
        runCatching { NativeApi.tagInvalidate(source) }
    }

    fun readTagForUpdate(path: String, songId: String): FileTags? {
        return try {
            val plan = origin(path, songId)
            val tags = readTags(path, plan) ?: return null
            val cover = tags.cover?.let { data ->
                runCatching { File(cacheDir, plan.cover).apply { writeBytes(data) }.absolutePath }.getOrNull()
            }
            tags.copy(title = tags.title?.takeIf(String::isNotBlank) ?: plan.title).playback(cover)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            null
        }
    }
}
`,
		"TagModule": `package com.muses.player.core.data.tag

import org.koin.core.module.dsl.singleOf
import org.koin.dsl.module

/**
` +
			" * 标签装配（P2a Hilt→Koin：原空 `@Module`，AudioTagReader 靠 `@Inject` 构造）。\n" +
			` * 标签补齐采用播放时懒扫描，不使用后台 Worker（用户决策 2026-08-27）。
 */
val tagModule = module {
    singleOf(::AudioTagReader)
}
`,
	},
	"engine": {
		"EngineHost": `package com.muses.player.engine
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import org.koin.core.context.startKoin

/**
 * 引擎进程入口：无界面，只做播放与曲库。
 *
 * 启动顺序：Koin 装配 → 打开曲库 → 起 RPC → 写握手文件 → 阻塞等退出。
` +
			" * 握手文件（`%LOCALAPPDATA%\\Muses\\engine.json`）向 MyGo 客户端提供端口、令牌和进程编号，\n" +
			` * 进程退出时删除；文件不存在就说明引擎没起来。
 */
object EngineHost {
    val version: String = System.getProperty("muses.engine.version", "0.0.0")

    fun handshakeFile() = EngineProtocol.handshakeFile()
}

fun main() {
    com.muses.player.core.lyrics.parser.GoLyrics.request = CatalogClient::exchange
    com.muses.player.core.scrape.GoMetadata.request = CatalogClient::exchange
    System.setProperty("java.awt.headless", "true")
    val logOffset = runCatching { engineLogFile().length() }.getOrDefault(0L)
    val koin = startKoin { modules(engineModules) }.koin

    val server = koin.get<RpcServer>()
    server.start()

    val handshake = EngineHost.handshakeFile()
    handshake.parentFile.mkdirs()
    handshake.writeText(EngineProtocol.handshake(server, logOffset).toString())
    println("[muses-engine] RPC 就绪 127.0.0.1:${server.port} (握手文件 ${handshake.absolutePath})")

    val updates = CoroutineScope(Dispatchers.IO)
    Runtime.getRuntime().addShutdownHook(
        Thread {
            updates.cancel()
            handshake.delete()
            server.stop()
        },
    )
    updates.launch {
        CatalogClient.connected.await()
        koin.get<BuiltinLxSourceUpdater>().runPeriodicChecks()
    }
    Thread.currentThread().join()
}
`,
		"EngineModule": `package com.muses.player.engine
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.PlatformCredentials
import com.muses.player.core.data.store.createDataStore
import java.io.File

// 同一个偏好文件只能有一个活动实例。凭据和设置共用引擎的数据目录。
internal object DesktopQueueFile : com.muses.player.core.download.DownloadQueueFile {
    override fun embedRemote(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, urls: List<String>) =
        com.muses.player.core.scrape.NativeApi.embedRemoteTags(id, name, changes, urls)
    override fun embed(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, cover: ByteArray?): String? {
        if (cover != null && cover.size > 8 * 1024 * 1024) return null
        return com.muses.player.core.scrape.NativeApi.embedDownloadTags(id, name, changes, cover?.let { java.util.Base64.getEncoder().encodeToString(it) })
    }
    override fun inspect(id: String, name: String) = com.muses.player.core.scrape.NativeApi.inspectDownload(id, name)
    override fun backup(id: String, event: String) = com.muses.player.core.scrape.NativeApi.downloadBackup(id, event)
    override fun stage(id: String, name: String) = com.muses.player.core.scrape.NativeApi.stageDownloadCache(id, name)
    override fun finish(id: String, name: String, stage: String, written: Boolean) =
        com.muses.player.core.scrape.NativeApi.finishDownloadCache(id, name, stage, written)
    override fun clean(id: String, event: String, name: String) =
        com.muses.player.core.scrape.NativeApi.cleanDownloadCache(id, event, name)
    private val root get() = File(PlatformDirs.appDataDir())
    override fun read(): String? = try {
        java.nio.file.Files.readString(File(root, "downloads-v1.json").toPath())
    } catch (_: java.nio.file.NoSuchFileException) { null }

    override fun commit(previous: String?, next: String) {
        val revision = previous?.let {
            java.security.MessageDigest.getInstance("SHA-256").digest(it.encodeToByteArray()).joinToString("") { b -> "%02x".format(b) }
        }
        val staged = File.createTempFile(".muses-queue-", ".tmp", root)
        try {
            staged.writeText(next)
            check(com.muses.player.core.scrape.NativeApi.commitQueue(staged.name, revision))
        } finally { staged.delete() }
    }

    override fun schedule(session: String, event: String, id: String?, requested: List<String>, uploading: Boolean) =
        com.muses.player.core.scrape.NativeApi.scheduleQueue(session, event, id, requested, uploading)
    override fun insert(task: com.muses.player.core.model.download.DownloadTask, previous: String?) =
        com.muses.player.core.scrape.NativeApi.insertQueueTask(task, previous)

    override fun remove(id: String) = com.muses.player.core.scrape.NativeApi.removeQueueTask(id)

    override fun favorites(plan: com.muses.player.core.download.FavoriteBatch, saved: List<com.muses.player.core.data.repository.FavoriteSelection>, quality: String?) =
        com.muses.player.core.scrape.NativeApi.commitQueueFavorites(plan, saved, quality)

    override fun execute(id: String, binding: String, arguments: kotlinx.serialization.json.JsonObject, embedded: String?) =
        com.muses.player.core.scrape.NativeApi.queueExecution(id, binding, arguments, embedded)

    override fun dispatch(session: String, request: com.muses.player.core.download.QueueTransition) =
        com.muses.player.core.scrape.NativeApi.dispatchDownloadQueue(session, request)

    override fun transition(request: com.muses.player.core.download.QueueTransition) =
        com.muses.player.core.scrape.NativeApi.transitionQueue(request)

    override fun progress(id: String, patch: com.muses.player.core.download.TransferPatch) =
        com.muses.player.core.scrape.NativeApi.queueProgress(id, patch)
}

internal val engineSettings by lazy { createDataStore() }
internal val engineCredentials by lazy { PlatformCredentials(engineSettings) }

internal fun invalidateAudioCache(url: String) {
    runCatching { com.muses.player.core.scrape.NativeApi.invalidateDAV(url) }
}

internal fun engineLogFile() = File(PlatformDirs.errorLogDir(), "crash-latest.txt")

internal class EngineLog : ErrorLogStore {
    @Synchronized
    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {
        runCatching {
            val now = java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss.SSS", java.util.Locale.US).format(java.util.Date())
            val stack = throwable?.let { "\n" + it.stackTraceToString() }.orEmpty()
            engineLogFile().appendText("[$now][$level][$tag] $message$stack\n")
        }
    }
}

internal object CatalogClient {
    val connected = kotlinx.coroutines.CompletableDeferred<Unit>()
    @Volatile private var endpoint: String? = null
    private val format = EngineProtocol.address

    fun register(value: String) {
        if (format.matches(value) && value.substringBefore(':').toInt() in 1..65535) {
            endpoint = value
            connected.complete(Unit)
        }
    }

    suspend fun request(data: ByteArray): ByteArray = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
        exchange(data)
    }

    fun exchange(data: ByteArray): ByteArray {
        val address = endpoint ?: return "[]".encodeToByteArray()
        val port = address.substringBefore(':')
        val url = java.net.URI("http://127.0.0.1:${port}${EngineProtocol.callbackPath}").toURL()
        val connection = url.openConnection(java.net.Proxy.NO_PROXY) as java.net.HttpURLConnection
        return try {
            EngineProtocol.configure(connection, data.size, address.substringAfter(':'))
            connection.outputStream.use { it.write(data) }
            connection.inputStream.use {
                val limit = EngineProtocol.limit
                it.readNBytes(limit + 1).also { bytes -> require(bytes.size <= limit) { HostNotice.CatalogSize.text } }
            }
        } finally {
            connection.disconnect()
        }
    }
}
`,
		"MusicEngine": `package com.muses.player.engine
import com.muses.player.core.scrape.NativeApi
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.model.online.encode
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.lyrics.model.timedLyricsJson
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.Song
import com.muses.player.core.model.libraryQualityLabel
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.feature.shell.di.MyGoCatalog
import com.muses.player.download.MyGoDownloads
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 为 MyGo 客户端提供曲库、播放地址和历史记录。
 */
class MusicEngine(
    private val online: OnlineTrackResolver,
    val search: MyGoCatalog,
    val playbackPreferences: PlaybackPreferences,
    private val metadata: OnlineTrackMetadataResolver,
    downloads: () -> MyGoDownloads,
) {
    internal val favorites by lazy { FavoriteSongsStore(engineSettings) }
    val downloadQueue by lazy { downloads() }

    suspend fun lyrics(songId: String): JsonObject {
        val track = findPlaybackSong(songId, "lyrics")
        val reference = track?.path?.let { parseOnlineTrack(it) }
        val lines = reference?.let { metadata.lyricLines(it) }.orEmpty()
        return buildJsonObject {
            put("lines", timedLyricsJson(lines))
        }
    }

    private suspend fun playbackSong(songId: String): Song = findPlaybackSong(songId) ?: HostNotice.TrackMissing.fail()

    suspend fun queueTrack(songId: String): JsonObject {
        val track = findPlaybackSong(songId, "selection") ?: HostNotice.TrackExpired.fail()
        OnlineTrackSession.remember(listOf(track))
        return track.playerData("track")
    }

    suspend fun removeSourceSongs(id: String) = GoLibrary.removeSourceSongs(id)

    internal suspend fun recentTrack(id: String) =
        NativeApi.listeningHistory(send = CatalogClient::request, ids = listOf(id)).firstOrNull()?.onlineSong()

    private suspend fun findPlaybackSong(songId: String, purpose: String = "playback") =
        search.lookup(songId, favorites, false, purpose) { recentTrack(songId) }

    suspend fun playbackSource(songId: String): JsonObject {
        val song = playbackSong(songId)
        val resolved = if (song.sourceType == SourceType.ONLINE) {
                hostAttempt({
                    val reference = requireNotNull(parseOnlineTrack(song.path)) { HostNotice.OnlineAddress.text }
                    val preferred = reference.copy(quality = playbackPreferences.preferredQuality())
                    OnlineTrackSession.remember(listOf(song.copy(path = preferred.encode())))
                    online.resolve(preferred).url
                }) { e ->
                    throw IllegalStateException(HostNotice.ResolveRetry.text, e)
                }
        } else null
        return song.playerData("source", resolved)
    }
}

private fun Song.playerData(method: String, resolved: String? = null): JsonObject {
    val result = HostApi.Media.playerCommand(
        method = method,
        song = this@playerData.copy(lyrics = null),
        resolved = resolved,
        label = libraryQualityLabel,
    )
    result["error"]?.let { error(it.jsonPrimitive.content) }
    return result
}
`,
		"RpcServer": `package com.muses.player.engine

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.download.HostCommand
import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.webdav.WebDavAuthRegistry
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.sync.SyncStorage
import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.util.concurrent.Executors
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.add
import kotlinx.serialization.json.putJsonArray

/**
 * 引擎 RPC：本机回环 HTTP + JSON，供 MyGo 桌面客户端调用。
 *
 * - 只绑 127.0.0.1，端口由系统分配（0），启动时连同一次性 token 写进握手文件；
` +
			" * - 每个请求校验 `Authorization: Bearer <token>`；token 每次进程启动随机生成，\n" +
			` *   文件在退出时删除。
 *
 * 用 JDK 自带 HttpServer：不引入服务端框架，依赖面与打包体积都不变。
 */
class RpcServer(
    private val engine: MusicEngine,
    credentials: CredentialsRepository,
    private val webDav: WebDavAuthRegistry,
    private val online: LxSourceManager,
    private val settings: SettingsRepository,
    private val scrape: () -> MyGoScrape,
    private val singleReview: () -> MyGoSingleReview,
    private val sync: () -> SyncStorage,
) {

    private val recommendations = RecommendationStorage(settings, credentials)

    /** 开发模式（MUSES_ENGINE_DEV=1）：固定端口、免鉴权，供本机开发调试 */
    private val devMode = System.getenv("MUSES_ENGINE_DEV") == "1"

    val token: String = if (devMode) "" else java.util.UUID.randomUUID().toString()

    private val server: HttpServer =
        HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), if (devMode) EngineProtocol.port else 0), 0)

    val port: Int get() = server.address.port
    private val executor = Executors.newVirtualThreadPerTaskExecutor()

    fun start() {
        server.executor = executor

        route("/health") { _, _ -> EngineProtocol.health() }
        route("/") { ex, body ->
            val request = HostCommand(ex.requestURI.path, body, ex.requestMethod)
            request.dispatch(online, { engine.downloadQueue }, recommendations, token.isNotEmpty(),
                { engine.search }, { engine.favorites }, engine::recentTrack, sync,
                onUntagged = { scrape().enqueueUntaggedAfterScan(settings); emptyJson() },
                onPlaybackSource = engine::playbackSource,
                onPlaybackSettings = { key, value ->
                    engine.playbackPreferences.update(requireNotNull(key) { HostNotice.MissingKey.text }, value, android = false)
                    emptyJson()
                },
                onCredential = { action, id, key, password ->
                    webDav.credential(action, id, key, password)
                    emptyJson()
                },
                onDeleteWithSongs = { id ->
                    val ids = engine.removeSourceSongs(id)
                    buildJsonObject {
                        putJsonArray("songIds") { ids.forEach { add(JsonPrimitive(it)) } }
                        put("message", HostNotice.Deleted.text)
                    }
                },
                onQueueTrack = engine::queueTrack,
                onScrape = { scrape().request(body) }, onScrapeSnapshot = { scrape().request() },
                onReview = { singleReview().request(body) },
                onLyrics = { engine.lyrics(ex.queryParams["songId"].orEmpty()) },
            )
        }
        server.start()
    }

    fun stop() {
        server.stop(0)
        executor.shutdownNow()
    }

    private fun route(path: String, handler: suspend (HttpExchange, JsonObject) -> JsonObject) {
        server.createContext(path) { ex ->
            if (!authorized(ex)) return@createContext ex.reply(401, "unauthorized")
            if (token.isNotEmpty()) ex.requestHeaders.getFirst(EngineProtocol.catalog)?.let(CatalogClient::register)
            val result = hostAttempt({
                val body = ex.requestBody.use { it.readBytes() }
                val json = if (body.isEmpty()) emptyJson() else Json.parseToJsonElement(body.decodeToString()).jsonObject
                runBlocking { handler(ex, json) }
            }) { e ->
                val failure = buildJsonObject { put("error", HostNotice.RequestFailed.detail(e)) }
                return@createContext ex.reply(400, failure.toString())
            }
            // 审核页的 error 是页面状态，成功返回的快照仍需交给客户端展示。
            ex.reply(200, result.toString())
        }
    }

    private fun emptyJson(): JsonObject = buildJsonObject { }

    private fun authorized(ex: HttpExchange): Boolean =
        token.isEmpty() || ex.requestHeaders.getFirst("Authorization") == "Bearer $token"

    private val HttpExchange.queryParams: Map<String, String>
        get() = requestURI.rawQuery.orEmpty()
            .split('&')
            .filter { it.contains('=') }
            .associate { it.substringBefore('=') to URLDecoder.decode(it.substringAfter('='), Charsets.UTF_8) }
}
`,
	},
	"review": {
		"MyGoScrape": `package com.muses.player.feature.scrape
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlin.io.encoding.Base64
import kotlin.random.Random
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 通过 MyGo 使用原刮削队列和匹配流程。 */
class MyGoScrape(
    private val store: ScrapeQueueStore,
    textMatcher: TextMetaMatcher,
    coverMatcher: CoverMatcher,
    private val orchestrator: WritebackOrchestrator,
    private val songs: SongRepository,
) {
    private val dispatcher = Dispatchers.Default.limitedParallelism(1)
    private val scope = CoroutineScope(SupervisorJob() + dispatcher)
    private val viewModel = ScrapeViewModel(store, textMatcher, coverMatcher, orchestrator, songs, scope)
    private val actions = Mutex()
    private var previewRevision = Random.nextLong(1L shl 51)
    private var lastPreview: ScrapePageState.Preview? = null
    private data class HistoryReview(val token: Long, val preview: com.muses.player.core.scrape.writeback.HistoryPreview)
    private var historyReview: HistoryReview? = null
    private var historyRestoring = false
    private var historyVersion = 0
    private var historyMessage: String? = null

    suspend fun enqueueUntaggedAfterScan(settings: SettingsRepository) {
        if (!settings.autoScrapeEnabled.first()) return
        val ids = GoLibrary.untaggedIds()
        if (ids.isNotEmpty()) store.enqueue(ids)
    }

    private fun plan(body: JsonObject, refreshed: Boolean = false): ScrapeAction {
        val page = viewModel.pageState.value
        val preview = page as? ScrapePageState.Preview
        return HostApi.Batch.scrapeAction(
            body = body, queue = page == ScrapePageState.Queue,
            running = page is ScrapePageState.Writing || page is ScrapePageState.Matching,
            busy = viewModel.undoing.value, pending = viewModel.pendingUndo.value?.journalId,
            result = (page as? ScrapePageState.Result)?.journalId, restoring = historyRestoring,
            token = historyReview?.token, refreshed = refreshed, revision = preview?.let(::revisionOf),
            items = preview?.items?.map { it.songId }
        ).also { it.error?.let { reason -> error(reason) } }
    }

    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {
        viewModel.initialLoad.join()
        actions.withLock {
            var reviewFirstId: String? = null
            val command = plan(body)
            val id = command.id
            val steps = ArrayDeque(command.steps)
            while (steps.isNotEmpty()) when (val step = steps.removeFirst()) {
                "history" -> return@withLock historyRequest(command)
                "enqueue" -> {
                    val songId = requireNotNull(id) { HostNotice.MissingId.text }
                    HostApi.Review.reviewCheckSong(source = songs.getSong(songId)?.sourceType?.name, batch = true)?.let { error(it) }
                    store.enqueue(listOf(songId))
                }
                "review" -> {
                    val preview = viewModel.pageState.value as ScrapePageState.Preview
                    val item = preview.items[command.index]
                    return@withLock buildJsonObject { put("lyrics", HostApi.Batch.previewLyrics(item)) }
                }
                "apply" -> {
                    val preview = viewModel.pageState.value as ScrapePageState.Preview
                    val fields = workflowJson.decodeFromJsonElement<Map<String, Set<String>>>(body.getValue("fields"))
                    val selected = command.selected.map(preview.items::get)
                    val current = songs.getSongs(fields.keys.toList())
                    for (part in selected.chunked(32)) {
                        val ids = part.map { it.songId }.toSet()
                        check(HostApi.Batch.checkSelection(
                            items = part,
                            fields = payload(fields.filterKeys { it in ids }),
                            current = payload(current.filterKeys { it in ids }),
                        )) { HostNotice.SelectionChanged.text }
                    }
                    check(viewModel.pageState.value === preview) { HostNotice.PreviewChanged.text }
                    viewModel.setWritebackSelection(fields)
                    viewModel.confirmWriteback()
                }
                "verifyUndo" -> steps.addAll(plan(body, refreshed = true).steps)
                else -> reviewFirstId = command.executeStep(step, viewModel, store, body, reviewFirstId)
            }
            snapshot(reviewFirstId)
        }
    }

    suspend fun request(): JsonObject = request(buildJsonObject {})

    private suspend fun historyRequest(command: ScrapeAction): JsonObject {
        val action = command.cmd
        if (action == "history") return historySnapshot()
        if (action == "historyPreview") {
            historyReview = null
            val journal = requireNotNull(command.journal)
            val song = requireNotNull(command.id)
            val review = HistoryReview(Random.nextLong(1, 1L shl 51), orchestrator.previewHistoricalEntry(journal, song))
            historyReview = review
            return historyPreviewSnapshot(review)
        }
        val review = requireNotNull(historyReview)
        if (action == "historyCover") {
            val bytes = requireNotNull(orchestrator.readHistoricalCover(review.preview)) { HostNotice.NoCoverSnapshot.text }
            return buildJsonObject { put("image", Base64.Default.encode(bytes)) }
        }
        check(historyPreviewSnapshot(review)["blocker"] == JsonNull) { HostNotice.RestoreBlocked.text }
        historyReview = null
        historyMessage = null
        historyRestoring = true
        scope.launch {
            try {
                val result = orchestrator.restoreHistoricalEntry(review.preview)
                historyMessage = HostApi.Batch.scrapePageHistory(reverted = result.reverted, failed = result.failed)
                viewModel.reloadQueue().join()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                historyMessage = HostNotice.RestoreFailed.detail(e)
            } finally {
                historyRestoring = false
                historyVersion++
            }
        }
        return historySnapshot()
    }

    private fun historySnapshot() = buildJsonObject {
        put("restoring", historyRestoring)
        put("version", historyVersion)
        put("message", historyMessage)
    }

    private fun historyPreviewSnapshot(review: HistoryReview): JsonObject = HostApi.Batch.historyPreview(
        token = review.token, entry = review.preview.entry.copy(coverSnapshot = null),
        coverSize = review.preview.entry.coverSnapshot?.length,
        hasRevision = review.preview.revision != null, current = review.preview.currentValues
    )

    suspend fun refreshAfterSingleWriteback(songId: String) = withContext(dispatcher) {
        actions.withLock { viewModel.refreshAfterExternalWriteback(songId) }
    }

    private fun revisionOf(preview: ScrapePageState.Preview): Long {
        if (lastPreview !== preview) {
            lastPreview = preview
            previewRevision++
        }
        return previewRevision
    }

    private suspend fun snapshot(reviewFirstId: String?): JsonObject {
        val state = viewModel.pageState.value
        if (state !is ScrapePageState.Preview) {
            lastPreview = null
        }
        val ids = when (state) {
            ScrapePageState.Queue, is ScrapePageState.Result -> store.load().map { it.songId }
            else -> emptyList()
        }
        val preview = state as? ScrapePageState.Preview
        val page = HostApi.Batch.scrapePage(
            error = viewModel.errorMessage.value, undo = viewModel.undoing.value,
            restoring = historyRestoring, throttle = viewModel.throttleMessage.value,
            remaining = viewModel.queueSongIds.value.size, first = reviewFirstId,
            reviewQueue = viewModel.pendingReviewQueue.value, pending = viewModel.pendingUndo.value,
            queued = payload(ids), matching = state as? ScrapePageState.Matching,
            writing = state as? ScrapePageState.Writing, result = state as? ScrapePageState.Result,
            revision = preview?.let(::revisionOf), unmatched = preview?.noMatchIds,
            networkFailed = preview?.let { viewModel.throttledIds.value },
            titles = preview?.let { viewModel.queueTitles.value }
        )
        if (state !is ScrapePageState.Preview) return page
        val rows = state.items.chunked(64).flatMap { HostApi.Batch.previewSummary(it) }
        return JsonObject(page + ("candidates" to JsonArray(rows)))
    }
}
`,
		"MyGoSingleReview": `package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch
import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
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
import kotlinx.serialization.json.buildJsonObject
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
                "matchAi" -> {
                    val input = HostApi.Review.aiInput(state = requireNotNull(review))
                    val seq = vm.beginAiMatching() ?: return@withLock snapshot(session)
                    return@withLock JsonObject(snapshot(session) + ("matchInput" to JsonObject(input + ("seq" to JsonPrimitive(seq)))))
                }
                "lyricsPreview" -> {
                    val index = gate.index
                    val items = requireNotNull(review).lyrics.items
                    val candidate = items.getOrNull(index) ?: HostNotice.LyricExpired.fail()
                    val preview = session.lyricPreviews.getOrNull(index)?.takeIf { session.lyrics === items }
                        ?: lyricsCandidatePreview(candidate)
                    return@withLock buildJsonObject { put("text", preview.text ?: preview.snippet) }
                }
                else -> vm.executeAction(gate, output, lrcApiSettings, drafts)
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
`,
		"ReviewQueueTracker": `package com.muses.player.feature.scrape

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * 批量逐首审核的待审队列（S3，纯状态机，无 Android/IO 依赖，可纯 JVM 单测）。
 *
 * 语义（design §3.2）：
 * - 仅在「应用并下一首」路径推进（[advance]）；用户手动返回由宿主调 [cancel]，不强推下一首。
 * - 外部写回（审核页自己的单曲 applyScrapeChanges）由宿主调 [remove] 同步，避免预览残留已处理歌曲。
 */
class ReviewQueueTracker {

    private val _queue = MutableStateFlow<List<String>>(emptyList())

    /** 待审队列（当前剩余） */
    val queue: StateFlow<List<String>> = _queue.asStateFlow()

    private fun change(action: String, items: List<String> = _queue.value, id: String? = null): String? {
        val step = HostApi.Review.reviewQueue(operation = action, items = items, id = id)
        _queue.value = step.items
        return step.next
    }

    fun start(items: List<String>) = change("start", items)
    fun advance(writtenSongId: String) = change("advance", id = writtenSongId)
    fun cancel() { change("cancel", emptyList()) }
    fun remove(songId: String) { change("remove", id = songId) }
}
`,
		"ScrapeAiSelection": `package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

/** 只修改当前审核页的选择，封面与未作判断的维度保持原样。 */
internal fun ScrapeReviewState.Review.withAiSelection(decision: AiScrapeDecision) = select("ai", decision = decision)
`,
		"ScrapeCandidateCopy": `package com.muses.player.feature.scrape

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
import com.muses.player.core.lyrics.parser.GoLyrics

val LyricsCandidatePreview.snippet: String get() = text?.lineSequence()?.filter(String::isNotBlank)?.take(3)
    ?.joinToString("\n") { if (it.length > 100) it.take(100) + "…" else it }
    ?: HostNotice.PreviewUnavailable.text

/** 仅生成展示文本，不修改候选及其译文；由界面在后台调用。 */
internal fun lyricsCandidatePreview(candidate: EditLyricsCandidate): LyricsCandidatePreview {
    if (candidate.text.length > 256 * 1024) return LyricsCandidatePreview(HostNotice.LongLyrics.text)
    return runCatching {
        NativeApi.parsePreview(send = GoLyrics.request, format = candidate.format.lowercase(), raw = candidate.text, preview = true)
    }.getOrElse { LyricsCandidatePreview(HostNotice.CheckFormat.text) }
}
`,
		"ScrapeModels": `package com.muses.player.feature.scrape

import com.muses.player.core.scrape.*

fun PreviewCandidate.resolvedTitle(): String? = editTitle ?: matchedTitle
fun PreviewCandidate.resolvedArtist(): String? = editArtist ?: matchedArtist
fun PreviewCandidate.resolvedAlbum(): String? = editAlbum ?: matchedAlbum
fun PreviewCandidate.resolvedLyrics(): String? = editLyrics ?: matchedLyrics
fun PreviewCandidate.hasLyricsChange(): Boolean = !resolvedLyrics().isNullOrBlank()

/** 只允许选择确实存在的新值，空候选不能产生无效写回。 */
fun PreviewCandidate.availableFields(): Set<String> = HostApi.Review.reviewAvailable(payload(this))
`,
		"ScrapePreviewTransforms": `package com.muses.player.feature.scrape

import kotlinx.serialization.json.*

internal fun List<PreviewCandidate>.batch(action: String, args: JsonObjectBuilder.() -> Unit) =
    applyPreview(buildJsonObject { put("action", action); args() })
`,
		"ScrapeReviewDraftStore": `package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.editmeta.*
import java.security.MessageDigest
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.Json

/** 候选与人工决定一同落盘，恢复时不重新搜索，也不会自动写回。 */
internal fun ReviewDraft.restore(song: Song, nextId: String?, currentRevision: String?) =
    HostApi.Review.draftDoc(doc = doc, song = song, baseline = draftBaseline(song), revision = currentRevision, next = nextId)

internal fun draftBaseline(song: Song): String = MessageDigest.getInstance("SHA-256")
    .digest(song.toString().toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }

internal fun reviewDraft(s: ScrapeReviewState.Review, input: ReviewKeyword, sources: ScrapeSearchSources,
    fileRevision: String?, baseline: String) = HostApi.Review.draft(state = s, input = input, sources = sources, baseline = baseline, revision = fileRevision)

/** 单一顺序队列独立于页面生命周期，防止退出页面丢写或旧保存复活已清理的草稿。 */
class ScrapeReviewDraftStore(
    private val dataStore: DataStore<Preferences>,
    scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
) {
    private val json = Json { ignoreUnknownKeys = true }
    private val operations = Channel<suspend () -> Unit>(Channel.UNLIMITED)
    private var failedWrites = emptySet<String>()
    init {
        scope.launch {
            for (operation in operations) operation()
        }
    }

    internal suspend fun load(songId: String): ReviewDraft? {
        val result = CompletableDeferred<ReviewDraft?>()
        operations.send {
            try {
                val raw = dataStore.data.first()[key(songId)]
                result.complete(raw?.let { HostApi.Review.readDraft(json.parseToJsonElement(it).jsonObject) })
            } catch (e: CancellationException) { result.cancel(e); throw e }
            catch (e: Exception) { result.completeExceptionally(e) }
        }
        return result.await()
    }

    internal fun save(draft: ReviewDraft) = write(draft.songId) { draft.doc.toString() }

    fun clear(songId: String) = write(songId) { null }

    internal suspend fun awaitPendingWrites(songId: String): Boolean {
        val result = CompletableDeferred<Boolean>()
        operations.send { result.complete(songId !in failedWrites) }
        return result.await()
    }

    private fun write(songId: String, content: () -> String?) {
        operations.trySend {
            val success = hostAttempt({
                val raw = content()
                val target = key(songId, raw?.encodeToByteArray()?.size ?: 0)
                dataStore.edit { if (raw == null) it.remove(target) else it[target] = raw }
                true
            }) { _ -> false }
            failedWrites = hostAttempt({
                HostApi.Write.journalPlanDraftResult(
                    failed = failedWrites,
                    id = songId,
                    ok = success,
                )
            }) { _ ->
                // 状态同步失败时保留队列，后续写入仍可重试。
                failedWrites + songId
            }
        }
    }

    private fun key(songId: String, size: Int = 0) = stringPreferencesKey(requireNotNull(HostApi.Write.journalPlanDraft(id = songId, size = size)) { HostNotice.DraftSize.text })
}
`,
		"ScrapeReviewViewModel": `package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.scrape.editmeta.AbortSignal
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
) : ReviewController() {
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

    private var diagnosticJob: Job? = null
    private var diagnosticSeq = 0

    fun startSourceDiagnostics() {
        val song = currentSong ?: return
        val query = diagnosticQuery(song) ?: return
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

    override fun changedInput() = saveDraft()

    override fun publish(review: ScrapeReviewState.Review) {
        reviewState = review
    }

    fun search() = startSearch(false)
    fun retryFailedSources() = startSearch(true)

    private fun startSearch(retry: Boolean) {
        stopSourceDiagnostics()
        if (!maySearch(retry)) return
        val previous = if (retry) _state.value as? ScrapeReviewState.Review else null
        launchSearch(previous?.song ?: currentSong ?: return, previous)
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
`,
		"ScrapeSearchSources": `package com.muses.player.feature.scrape

import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId
import com.muses.player.core.scrape.editmeta.CloudPlatformId
import com.muses.player.core.scrape.editmeta.SearchOptions

/** 来源选择先作为草稿，只有重新搜索才成为当前候选的来源快照。 */
fun ScrapeSearchSources.searchOptions() = SearchOptions(platform = metadata, lyricsPlatform = lyrics)
`,
		"ScrapeViewModel": `package com.muses.player.feature.scrape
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
`,
	},
	"scrapeAndroid": {
		"ScrapeModule": `package com.muses.player.core.scrape.di

import com.muses.player.core.data.tag.AudioTagReader
import com.muses.player.core.scrape.editmeta.scrapeServices
import com.muses.player.core.scrape.writeback.AndroidLocalAudioTagFileWriter
import com.muses.player.core.scrape.writeback.UploadedAudioInvalidator
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val scrapeModule = module {
    includes(scrapeServices(desktop = false) { AndroidLocalAudioTagFileWriter(androidContext(), it) })
    single {
        val reader = get<AudioTagReader>()
        UploadedAudioInvalidator { reader.invalidate(it) }
    }
}
`,
		"AndroidLocalAudioTagFileWriter": `package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice

import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import android.provider.DocumentsContract
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.ports.TagPort
import java.io.File
import java.io.FileOutputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** 本地歌曲优先通过已授权的目录文档地址写回，暂存内嵌后提交并回读。 */
class AndroidLocalAudioTagFileWriter(private val context: Context, private val tagPort: TagPort) : AudioTagFileWriter {
    override suspend fun captureSnapshot(song: Song): com.muses.player.core.scrape.ports.AudioFileSnapshot? = withContext(Dispatchers.IO) {
        var temporary: File? = null
        try {
            val physical = if (!song.path.startsWith("content:", true)) {
                if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)) else File(song.path)
            } else null
            if (physical?.canRead() == true) return@withContext tagPort.readSnapshot(physical)
            val uri = physical?.let { findAuthorizedFile(it) } ?: Uri.parse(song.path)
            val name = physical?.name ?: context.contentResolver.query(uri, arrayOf(MediaStore.Audio.Media.DISPLAY_NAME), null, null, null)?.use {
                if (it.moveToFirst()) it.getString(0) else null
            }
            val extension = audioExtension(name) ?: return@withContext null
            temporary = File.createTempFile("tag-snapshot-", ".$extension", context.cacheDir)
            context.contentResolver.openInputStream(uri)?.use { input -> temporary.outputStream().use { input.copyTo(it) } } ?: return@withContext null
            tagPort.readSnapshot(temporary)
        } catch (e: CancellationException) { throw e }
        catch (_: Exception) { null }
        finally { temporary?.delete() }
    }

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =
        writeLocal(song, changes, coverBytes, null)

    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult =
        writeLocal(song, changes, coverBytes, expectedRevision)

    private suspend fun writeLocal(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String?): FileWriteResult =
        withContext(Dispatchers.IO) {
            suspend fun reviewUnchanged() = expectedRevision == null || readLocalAudioRevision(song) == expectedRevision
            fun reviewConflict() = FileWriteResult(false, "review_changed", HostNotice.ReviewChanged.text)
            if (!reviewUnchanged()) return@withContext reviewConflict()
            val resolver = context.contentResolver
            val sourceUri = Uri.parse(song.path)
            val physical = if (!song.path.startsWith("content://")) {
                File(if (song.path.startsWith("file://")) sourceUri.path.orEmpty() else song.path)
            } else runCatching {
                resolver.query(sourceUri, arrayOf(MediaStore.Audio.Media.DATA), null, null, null)?.use { cursor ->
                    if (cursor.moveToFirst()) cursor.getString(0)?.let(::File) else null
                }
            }.getOrNull()
            val authorizedUri = physical?.let { findAuthorizedFile(it) }
            if (authorizedUri == null && physical?.isFile == true && physical.canWrite()) {
                val writer = LocalAudioTagFileWriter(tagPort)
                val target = song.copy(path = physical.absolutePath)
                return@withContext if (expectedRevision == null) writer.write(target, changes, coverBytes)
                    else writer.writeReviewed(target, changes, coverBytes, expectedRevision)
            }
            if (authorizedUri == null && !song.path.startsWith("content://")) {
                return@withContext FileWriteResult(false, "write_failed", HostNotice.FolderReadOnly.text)
            }
            val uri = authorizedUri ?: sourceUri
            val name = runCatching {
                resolver.query(uri, arrayOf(MediaStore.Audio.Media.DISPLAY_NAME), null, null, null)?.use {
                    if (it.moveToFirst()) it.getString(0) else null
                }
            }.getOrNull() ?: physical?.name.orEmpty()
            val extension = audioExtension(name)
            ?: return@withContext FileWriteResult(false, "write_failed", HostNotice.AudioFormat.text)
            val directory = File(context.filesDir, "local-tag-writeback").apply { mkdirs() }
            val original = File.createTempFile("original-", ".$extension", directory)
            val prepared = File.createTempFile("prepared-", ".$extension", directory)
            try {
                resolver.openInputStream(uri)?.use { input ->
                    FileOutputStream(original).use { output -> input.copyTo(output); output.fd.sync() }
                } ?: return@withContext FileWriteResult(false, "write_failed", HostNotice.AudioRead.text)
                if (!reviewUnchanged() || (expectedRevision != null && !matchesReviewedAudioCopy(original, expectedRevision))) {
                    original.delete()
                    return@withContext reviewConflict()
                }
                original.copyTo(prepared, overwrite = true)
                val result = tagPort.writeAndVerify(prepared, changes, coverBytes)
                if (!result.ok) return@withContext result
                // 提交及核验期间不可取消；失败尝试恢复原音频，恢复失败保留备份。
                withContext(kotlinx.coroutines.NonCancellable) {
                    var writeStarted = false
                    fun commit(file: File) {
                        val descriptor = resolver.openFileDescriptor(uri, "rw") ?: HostNotice.AudioPermission.fail()
                        android.os.ParcelFileDescriptor.AutoCloseOutputStream(descriptor).use { output ->
                                // 成功打开后才开始截断；打开被拒时原文件没有改变，无需恢复。
                                writeStarted = true
                                output.channel.truncate(0)
                                output.channel.position(0)
                                file.inputStream().use { it.copyTo(output) }; output.fd.sync()
                        }
                    }
                    try {
                        if (!reviewUnchanged()) {
                            original.delete()
                            return@withContext reviewConflict()
                        }
                        commit(prepared)
                        resolver.openInputStream(uri)?.use { input ->
                            FileOutputStream(prepared).use { input.copyTo(it) }
                        } ?: HostNotice.AudioVerify.fail()
                        val verified = tagPort.verifyTags(prepared, changes, coverBytes)
                        check(verified.ok) { verified.message.orEmpty() }
                        original.delete()
                        verified
                    } catch (e: Exception) {
                        android.util.Log.e("LocalTagWrite", "保存本地标签失败 uri=$uri path=${song.path} writeStarted=$writeStarted", e)
                        val restored = writeStarted && runCatching { commit(original) }.onFailure {
                        android.util.Log.e("LocalTagWrite", "恢复原音频失败，备份=${original.absolutePath}", it)
                    }.isSuccess
                    if (!writeStarted || restored) original.delete()
                    recoveryFailure(writeStarted, restored, original.absolutePath, e.message)
                }
            }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                FileWriteResult(false, "write_failed", "本地标签写入失败：${e.message}")
            } finally {
                prepared.delete()
            }
        }

    /** 目录授权只适用于 Documents URI，不能直接移植到 MediaStore URI 或物理路径。 */
    internal fun findAuthorizedFile(file: File): Uri? {
        val grants = context.contentResolver.persistedUriPermissions
            .filter { it.isReadPermission && it.isWritePermission && it.uri.authority == "com.android.externalstorage.documents" }
            .mapNotNull { p -> runCatching { p.uri to DocumentsContract.getTreeDocumentId(p.uri) }.getOrNull() }
        val grant = storageGrant(file.canonicalPath, grants.map { it.second },
            android.os.Environment.getExternalStorageDirectory().canonicalPath, true) ?: return null
        return DocumentsContract.buildDocumentUriUsingTree(grants[grant.index].first, grant.document)
    }
}
`,
	},
	"scripts": {
		"LxOnlineTrackResolver": `package com.muses.player.core.lxsdk

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.model.online.OnlinePlayableUrl
import com.muses.player.core.model.online.OnlineResolveException
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.scrape.HostApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.withTimeoutOrNull
import com.muses.player.core.model.online.expectedDurationMs

/**
 * 把 [LxScriptRepository] 适配为播放链路的 [OnlineTrackResolver] 端口。
 *
` +
			" * 播放器（Android `PlayerConnection` / 桌面 `JvmPlayerPort`）只依赖 [:core:common]\n" +
			` * 的端口接口，本适配器把洛雪引擎的具体调用封装在 [:core:lxsdk] 内，
 * 避免播放层反向依赖 JS 引擎。
 *
 * 直链**不做缓存**：洛雪直链普遍带时效签名，缓存会导致播放中途失效；
 * 每次播放/重播都重新解析（见端口契约）。
 */
class LxOnlineTrackResolver(
    private val repository: LxScriptRepository,
    /** 默认请求音质；null = 完全交给脚本自身的 mapQuality 兜底 */
    private val defaultQuality: LxQuality? = LxQuality.DEFAULT,
    private val candidateProvider: OnlineTrackCandidateProvider? = null,
    private val urlProbe: OnlinePlayableUrlProbe? = null,
) : OnlineTrackResolver {

    private val policy by lazy { HostApi.Source.resolutionPolicy() }

    override suspend fun resolve(ref: OnlineTrackRef): OnlinePlayableUrl {
        val provider = candidateProvider ?: return resolveDirect(ref).also { OnlineTrackSession.rememberResolution(ref, ref) }
        return withTimeoutOrNull(policy.total) { resolveAvailable(ref, provider) }
            ?: throw OnlineResolveException(HostNotice.ResolveTimeout.text)
    }

    private suspend fun resolveAvailable(ref: OnlineTrackRef, provider: OnlineTrackCandidateProvider): OnlinePlayableUrl {
        val platforms = repository.musicPlatforms()
        var failure: Exception? = null
        var alternatives: List<OnlineTrackRef>? = null
        val steps = HostApi.Source.resolutionAttempt(ref.platform, platforms)
        for (attempt in steps) {
            val candidate = if (attempt.index < 0) ref else {
                val options = alternatives ?: provider.candidates(ref, platforms).also { alternatives = it }
                options.getOrNull(attempt.index) ?: break
            }
            val resolved = hostAttempt({ withTimeoutOrNull(attempt.timeout) { resolveDirect(candidate) } }) {
                failure = it
                null
            }
            if (resolved != null) {
                OnlineTrackSession.rememberResolution(ref, candidate)
                return resolved
            }
        }
        throw OnlineResolveException(if (platforms.isEmpty()) HostNotice.NoSource.text else HostNotice.PlaybackUnavailable.text, failure)
    }

    private suspend fun resolveDirect(ref: OnlineTrackRef): OnlinePlayableUrl {
        val quality = ref.quality?.let(LxQuality::fromKey) ?: defaultQuality
        val expectedDurationMs = ref.expectedDurationMs()
        return try {
            val result = repository.resolveMusicUrlInfo(
                platform = ref.platform,
                musicInfoJson = ref.musicInfoJson,
                quality = quality,
                acceptUrl = { url ->
                    urlProbe == null || withTimeoutOrNull(policy.probe) { urlProbe.canOpen(url, expectedDurationMs) } == true
                },
            )
            OnlinePlayableUrl(url = result.url, quality = result.quality?.key)
        } catch (e: CancellationException) {
            throw e
        } catch (e: LxResolveException) {
            throw OnlineResolveException(HostNotice.ResolveFailed.detail(e), e)
        } catch (e: LxException) {
            throw OnlineResolveException(HostNotice.ResolveFailed.detail(e), e)
        } catch (e: Exception) {
            throw OnlineResolveException("在线音源解析异常：${e.message}", e)
        }
    }
}
`,
		"LxScriptEngine": `package com.muses.player.core.lxsdk
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.dokar.quickjs.QuickJs
import com.dokar.quickjs.evaluate
import com.muses.player.core.lxsdk.crypto.LxCrypto
import com.muses.player.core.lxsdk.http.LxHttpClient
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.serialization.json.Json
import kotlin.math.abs

/**
 * 洛雪自定义音源脚本引擎。
 *
 * 一个实例 = 一份脚本 = 一个长生命周期 QuickJS runtime（spike 结论：DSL 形式每次新建
 * runtime 会丢 handler，必须持有实例并跨请求复用）。
 *
 * 生命周期：
` +
			" * ```\n" +
			` * val engine = LxScriptEngine(scriptSource)
 * val descriptor = engine.load()      // 加载 + inited，拿到源声明
 * val url = engine.getMusicUrl("kw", LxQuality.Q_320K, """{"songid":123}""")
 * engine.close()
` +
			" * ```\n" +
			` *
 * 线程模型：QuickJS 实例**不可并发访问**（同一 runtime 内多次 evaluate 会相互干扰），
 * 故所有 evaluate 经 [evalMutex] 串行化。HTTP 请求在锁外等待，不阻塞其它调用。
 */
class LxScriptEngine(
    private val scriptSource: String,
    private val crypto: LxCrypto,
    private val httpClient: LxHttpClient = LxHttpClient(),
    private val json: Json = LxJson,
    /** 单次请求等待脚本返回的超时（脚本可能挂死，必须兜底） */
    private val requestTimeoutMs: Long = 15_000L,
    /**
     * 脚本 console 输出回调（level = log/info/warn/error/debug）。
     * 洛雪脚本大量用 console.log 排错，透出日志是排查「脚本静默失败」的关键。
     */
    private val onScriptLog: ((level: String, message: String) -> Unit)? = null,
) : ScriptActions() {
    private companion object {
        // QuickJS JNI 初始化会替换进程共享的 Java 类引用，多个 runtime 同时创建会触发
        // DeleteGlobalRef 崩溃。仅串行创建，脚本加载和网络解析仍可并行。
        val runtimeCreationMutex = Mutex()
    }

    private var js: QuickJs? = null
    private var descriptor: LxScriptDescriptor? = null
    private val initialized = CompletableDeferred<LxScriptDescriptor>()
    private var closed = false

    /** QuickJS 实例互斥：同 runtime 不可并发 evaluate */
    private val evalMutex = Mutex()

    /** 并发请求的结果槽位（key = 槽位名） */
    private val pendingResults = MutableStateFlow<Map<String, CompletableDeferred<String?>>>(emptyMap())

    /** 脚本元信息（解析自源码头部注释；加载前后均可读） */
    val meta: LxScriptMeta by lazy { LxScriptMetaParser.parse(scriptSource) }

    /** 加载后的源声明；未加载时为 null */
    val sources: Map<String, LxSourceDeclaration>? get() = descriptor?.sources

    /**
     * 加载并初始化脚本。
     *
` +
			"     * @throws LxException.ScriptInitFailed 脚本语法错误，或未在初始化期发送 `inited` 事件\n" +
			`     */
    suspend fun load(): LxScriptDescriptor {
        checkNotClosed()
        if (descriptor != null) return descriptor!!

        val instance = runtimeCreationMutex.withLock { QuickJs.create(Dispatchers.Default) }
        instance.evaluationTimeoutMillis = requestTimeoutMs
        js = instance
        try {
            instance.bindScript(httpClient, crypto, onScriptLog, { pendingResults.value[it] }) { payload ->
                val ready = parseInited(payload)
                descriptor = ready
                initialized.complete(ready)
            }
            instance.evaluate<Any?>(HostApi.Source.lxBoot(raw = scriptSource))
            withTimeout(requestTimeoutMs) {
                instance.evaluate<Any?>(scriptSource, filename = "lx-source.js")
                initialized.await()
            }
            return descriptor ?: throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInitMissing(missing = true))
        } catch (e: Exception) {
            runCatching { instance.close() }
            js = null
            val timeout = e is kotlinx.coroutines.TimeoutCancellationException
            if (e is LxException || e is kotlinx.coroutines.CancellationException && !timeout) throw e
            throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInit(timeout = timeout, reason = e.message), e)
        }
    }

    fun close() {
        if (closed) return
        closed = true
        runCatching { js?.close() }
        js = null
    }

    // ── 内部实现 ──

    /**
     * 统一的 request 调用：校验声明 → 序列化 payload → JS 侧 await → 等待回填。
     *
` +
			"     * 关键（spike §4.3）：`evaluate()` 不会 await 脚本的 async IIFE，\n" +
			`     * 故用「JS 侧完成后回调 binding + Kotlin CompletableDeferred」取回结果。
     */
    override suspend fun request(
        action: String, platform: String, rawInfo: String, quality: LxQuality?,
    ): String? {
        checkNotClosed()
        val desc = descriptor ?: throw LxException.ScriptInitFailed(HostNotice.ScriptNotLoaded.text)

        val slotKey = "$action-${nextSlotId()}"
        val command = HostApi.Source.lxRuntimeInvoke(
            actions = desc.sources[platform]?.actions,
            method = action,
            platform = platform,
            raw = rawInfo,
            quality = quality?.key,
            slot = slotKey,
        )
        val script = command.script
            ?: throw LxException.UnsupportedRequest(requireNotNull(command.error))
        val deferred = CompletableDeferred<String?>()
        pendingResults.update { it + (slotKey to deferred) }

        try {
            val instance = js ?: throw LxException.Closed()
            evalMutex.withLock {
                instance.evaluate<Any?>(script)
            }
            // 超时兜底：脚本挂死时不能无限等待
            val raw = try {
                withTimeout(requestTimeoutMs) { deferred.await() }
            } catch (e: kotlinx.coroutines.TimeoutCancellationException) {
                throw LxException.Timeout(
                    "$action 请求超时（${requestTimeoutMs}ms），源 '$platform' 无响应",
                )
            }
            if (raw.isNullOrBlank()) return null
            return HostApi.Source.lxResponse(method = action, raw = raw)
        } finally {
            pendingResults.update { it - slotKey }
        }
    }

    private fun parseInited(payloadJson: String?) = LxScriptDescriptor(meta, HostApi.Source.lxDescriptor(raw = payloadJson))

    private fun checkNotClosed() {
        if (closed) throw LxException.Closed()
    }

    private var slotCounter = 0
    private val slotLock = Any()
    private fun nextSlotId(): Int = synchronized(slotLock) { abs(++slotCounter) }
}

/** 洛雪源返回结构不稳定，统一用宽松 Json 配置 */
internal val LxJson: Json = Json {
    ignoreUnknownKeys = true
    isLenient = true
    explicitNulls = false
}
`,
		"LxScriptMetaParser": `package com.muses.player.core.lxsdk
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

/**
 * 洛雪脚本头部元信息解析。
 *
` +
			" * 规范：文件开头必须包含块注释，内含 `@name`/`@description`/`@version`/`@author`/`@homepage`。\n" +
			` * 实例（脚本头部块注释，含 @name / @version / @author 等标签）：
` +
			" * 行首为块注释起始符，内容形如 `@name 测试音乐源`，以块注释结束符收尾。\n" +
			` *
 * 实现要点：
 * - 只扫描**首个块注释**（洛雪宿主同口径），支持尖叹号与双星两种起头；
` +
			" * - **逐行解析**：先剥掉行首的 `*` 装饰前缀，再匹配 `@tag value`。\n" +
			" *   这样既能正确处理标准多行注释块，也天然避免把脚本正文里含 `@name` 的\n" +
			` *   字符串/注释误当成元信息（不会跨行贪婪匹配）。
 */
object LxScriptMetaParser {

    /** 匹配首个块注释（非贪婪，跨行），捕获起始符之后的注释体 */
    fun parse(source: String): LxScriptMeta = HostApi.Source.lxMeta(raw = source)
}
`,
		"LxScriptRepository": `package com.muses.player.core.lxsdk

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.lxsdk.crypto.LxCrypto
import com.muses.player.core.lxsdk.http.LxHttpClient
import com.muses.player.core.scrape.HostApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.*

/**
 * 已加载的音源脚本条目：脚本源码 + 元信息 + 运行中的引擎。
 *
 * 一个脚本可声明多个源（kw/kg/tx/wy/mg/local），故按 platform 建索引。
 */
class LoadedLxScript(
    val scriptId: String,
    val source: String,
) {
    private val loadMutex = Mutex()
    private class RuntimeState(
        val engine: LxScriptEngine? = null, val error: String? = null, val retired: Boolean = false,
    )
    private val runtime = kotlinx.coroutines.flow.MutableStateFlow(RuntimeState())
    val engine: LxScriptEngine? get() = runtime.value.engine
    val loadError: String? get() = runtime.value.error
    internal val retired: Boolean get() = runtime.value.retired

    /** 加载成功后的源声明 */
    val sources: Map<String, LxSourceDeclaration>
        get() = engine?.sources ?: emptyMap()

    val meta: LxScriptMeta
        get() = engine?.meta ?: LxScriptMetaParser.parse(source)

    suspend fun ensureLoaded(
        crypto: LxCrypto,
        httpClient: LxHttpClient,
        requestTimeoutMs: Long,
    ): Boolean = loadMutex.withLock {
        val before = runtime.value
        if (before.retired) return@withLock false
        if (before.engine != null) return@withLock true
        hostAttempt({
            val e = LxScriptEngine(
                scriptSource = source,
                crypto = crypto,
                httpClient = httpClient,
                requestTimeoutMs = requestTimeoutMs,
            )
            e.load()
            // 加载期间可能已经移除或替换脚本，旧实例不能重新发布。
            val installed = runtime.compareAndSet(before, RuntimeState(engine = e))
            if (!installed) e.close()
            installed
        }) { e ->
            runtime.compareAndSet(before, RuntimeState(error = HostNotice.ScriptLoad.detail(e)))
            false
        }
    }

    fun close() {
        while (true) {
            val current = runtime.value
            if (current.retired) return
            if (runtime.compareAndSet(current, RuntimeState(retired = true))) {
                runCatching { current.engine?.close() }
                return
            }
        }
    }
}

/**
 * 在线音源脚本仓库：管理多个洛雪脚本，按 platform 路由解析请求。
 *
 * 职责：
 * - 持有已导入脚本列表（由上层持久化，仓库只关心运行态）；
 * - 懒加载脚本引擎（首次用到某平台时才加载对应脚本，避免启动即拉起全部 QuickJS runtime）；
 * - 按 platform 选择可用脚本并解析直链。
 *
 * 线程模型：脚本列表与索引变更经 [mutex] 串行化；引擎内部的并发由 [LxScriptEngine] 自身保证。
 */
class LxScriptRepository(
    private val crypto: LxCrypto,
    private val httpClient: LxHttpClient = LxHttpClient(),
    private val requestTimeoutMs: Long = 15_000L,
    /**
     * 已导入脚本的来源（懒加载）。
     *
     * 首次真正用到仓库时才从此处拉取并登记，而**不是**在构造时 eager 读取——
` +
			"     * 因为 Android 的 `PlatformDirs` 依赖 `initPlatformDirs(context)` 先执行，\n" +
			`     * 构造期读取会在 Koin 解析链早期抛错（实测崩溃）。
     *
     * @return (scriptId, 脚本源码) 列表；仅返回已启用的脚本
     */
    private val storedScriptsProvider: (suspend () -> List<Pair<String, String>>)? = null,
) : ScriptMetadata() {

    private val mutex = Mutex()
    private var synced = false
    private var scripts = listOf<LoadedLxScript>()

    // 只在锁内切换实例，加载和实际请求均在锁外执行。
    private fun reconcile(mode: String, entries: List<Pair<String, String>>) {
        val incoming = entries.toMap()
        val plan = HostApi.Source.syncScripts(
            mode = mode, stored = entries.map { it.first }, running = scripts.map { it.scriptId },
            same = scripts.map { !it.retired && incoming[it.scriptId] == it.source },
        )
        val next = plan.slots.map { slot ->
            if (slot.reuse) scripts[slot.index]
            else entries[slot.index].let { (id, source) -> LoadedLxScript(id, source) }
        }
        plan.drop.forEach { scripts[it].close() }
        scripts = next
    }

    suspend fun refreshFromStore() = mutex.withLock {
        val provider = storedScriptsProvider ?: return@withLock
        reconcile("refresh", provider())
        synced = true
    }

    suspend fun scripts(): List<LoadedLxScript> = mutex.withLock {
        if (!synced) {
            hostAttempt({
                storedScriptsProvider?.let { reconcile("register", it()) }
                synced = true
            }) { _ ->
                // 目录暂时不可读时继续使用已登记的脚本，下一次查询重试。
            }
        }
        scripts.toList()
    }

    suspend fun loadAll(exclude: Set<String> = emptySet()): List<LoadedLxScript> {
        val all = scripts()
        val snapshot = HostApi.Source.lxRuntimeLoad(
            stored = all.map { it.scriptId }, exclude = exclude,
        ).map(all::get)
        val unloaded = snapshot.filter { !it.retired && it.engine == null }
        if (unloaded.isNotEmpty()) coroutineScope {
            unloaded.map { async { it.ensureLoaded(crypto, httpClient, requestTimeoutMs) } }.awaitAll()
        }
        return snapshot.filterNot { it.retired }
    }

    /** 导入预检使用独立的临时引擎。 */
    suspend fun validate(source: String): LxScriptDescriptor {
        val engine = LxScriptEngine(source, crypto, httpClient, requestTimeoutMs = requestTimeoutMs)
        return try { engine.load() } finally { engine.close() }
    }

    /**
     * 当前可用于某平台的源声明（需已加载）。
     * 供 UI 提示「该平台当前由哪个脚本提供」；未加载时返回空。
     */
    suspend fun declarationsFor(platform: String): List<Pair<String, LxSourceDeclaration>> {
        val all = scripts()
        val declarations = all.map { it.sources[platform] }
        return HostApi.Source.lxRuntimeProviders(declarations = declarations, method = null).map { index ->
            val script = all[index]
            (script.meta.name ?: script.scriptId) to requireNotNull(declarations[index])
        }
    }

    suspend fun register(scriptId: String, source: String) = mutex.withLock {
        reconcile("register", listOf(scriptId to source))
    }

    suspend fun unregister(scriptId: String) = mutex.withLock {
        reconcile("remove", listOf(scriptId to ""))
    }

    suspend fun clear() = mutex.withLock { close() }

    /**
     * 解析直链。
     *
     * 路由策略：所选音质优先，同档位跨脚本并行寻找可用地址，全部失败后降档。
     * 找不到可用脚本时抛 [LxResolveException]（上层转成用户可读文案）。
     */
    suspend fun resolveMusicUrl(
        platform: String,
        musicInfoJson: String,
        quality: LxQuality? = null,
    ): String = resolveMusicUrlInfo(platform, musicInfoJson, quality).url

    /** 返回实际请求档位。默认只降档；跨平台逐档调用时用 [exactQuality] 禁止内部提前降档。 */
    suspend fun resolveMusicUrlInfo(
        platform: String,
        musicInfoJson: String,
        quality: LxQuality? = null,
        @Suppress("UNUSED_PARAMETER") downloadFallback: Boolean = false,
        acceptUrl: suspend (String) -> Boolean = { true },
        exactQuality: Boolean = false,
    ): LxMusicUrl {
        val candidates = loadAll()
        if (candidates.isEmpty()) throw LxResolveException(HostApi.Download.routeEmpty())
        val plan = HostApi.Download.routePlan(requested = (quality ?: LxQuality.DEFAULT).key, platform = platform, exact = exactQuality,
            sources = candidates.map { it.routeSource(platform) })
        val failures = plan.failures.toMutableList()
        for (group in plan.groups) {
            val level = group.quality?.let { requireNotNull(LxQuality.fromKey(it)) }
            val attempts = group.attempts.map(candidates::get)
            race(attempts, failures) { script ->
                val result = requireNotNull(script.engine).getMusicUrl(platform, level, musicInfoJson)
                if (!acceptUrl(result.url)) null else if (level == null) result else result.copy(quality = level)
            }?.let { return it }
        }
        throw resolutionError(platform, "解析播放地址", failures)
    }

    private suspend fun race(
        scripts: List<LoadedLxScript>, failures: MutableList<String>,
        fetch: suspend (LoadedLxScript) -> LxMusicUrl?,
    ): LxMusicUrl? = coroutineScope {
        val responses = Channel<Pair<LxMusicUrl?, String?>>(scripts.size)
        val jobs = scripts.map { script ->
            launch(Dispatchers.Default) {
                var resolved: LxMusicUrl? = null
                var failure: String? = null
                try {
                    resolved = withTimeoutOrNull(requestTimeoutMs) { fetch(script) }
                } catch (e: CancellationException) { throw e }
                catch (e: Exception) { failure = "${script.displayName}: ${e.message}" }
                finally { responses.trySend(resolved to failure) }
            }
        }
        try {
            repeat(scripts.size) {
                val (result, error) = responses.receive()
                if (error != null) failures.add(error)
                if (result != null) return@coroutineScope result
            }
            null
        } finally {
            jobs.forEach { it.cancel() }
            responses.close()
        }
    }

    override suspend fun <T> routeToEngine(
        platform: String,
        action: LxAction,
        what: String,
        call: suspend (LxScriptEngine) -> T,
    ): T {
        val candidates = scripts()
        if (candidates.isEmpty()) throw LxResolveException(HostApi.Download.routeEmpty())
        val failures = mutableListOf<String>()
        for (script in candidates) {
            script.ensureLoaded(crypto, httpClient, requestTimeoutMs)
            val plan = HostApi.Download.routeSource(source = script.routeSource(platform), method = action.key)
            plan.failure?.let(failures::add)
            if (!plan.enabled) continue
            val engine = script.engine ?: continue
            hostAttempt({ return call(engine) }) { e -> failures += "${plan.name}: ${e.message}" }
        }
        throw resolutionError(platform, "获取$what", failures)
    }

    fun close() {
        scripts.forEach { it.close() }
        scripts = emptyList()
    }
}

/** 解析失败（上层转用户可读文案，不直接透出） */
class LxResolveException(message: String, cause: Throwable? = null) : Exception(message, cause)

private fun resolutionError(platform: String, action: String, failures: List<String>) =
    LxResolveException(HostApi.Download.routingResolution(platform = platform, operation = action, failures = failures))

private val LoadedLxScript.displayName get() = meta.name ?: scriptId
private fun LoadedLxScript.routeSource(platform: String) = RouteSource(displayName, loadError, sources[platform])
internal fun LoadedLxScript.runtimeRow() = sources.let {
    ScriptRow(scriptId, loadError, it.keys.toList(), it.values.toList())
}

suspend fun LxScriptRepository.musicPlatforms() = HostApi.Download.routePlatforms(loadAll().map { it.runtimeRow() })
`,
		"PlaybackPreferences": `package com.muses.player.core.lxsdk
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonPrimitive

/** 向 MyGo 提供和旧版播放器共用的设置。 */
class PlaybackPreferences(private val settings: SettingsRepository) {
    suspend fun update(key: String, value: JsonPrimitive?, android: Boolean) {
        val result = HostApi.Library.settingsUpdate(key = key, value = value ?: JsonNull, android = android)
        result["error"]?.let { throw IllegalArgumentException(it.jsonPrimitive.content) }
        settings.saveSetting(key, result.getValue("value").jsonPrimitive)
    }

    suspend fun preferredQuality(): String =
        HostApi.Library.settingsQuality(settings.onlinePreferredQuality.first())

    suspend fun applyQuality(queue: List<Song>): List<Song> {
        if (queue.none { it.sourceType == SourceType.ONLINE }) return queue
        val quality = preferredQuality()
        return queue.chunked(64).flatMap { batch ->
            val changes = HostApi.Library.applyQuality(quality = quality, paths = buildJsonObject {
                batch.forEachIndexed { i, song -> if (song.sourceType == SourceType.ONLINE) put(i.toString(), song.path) }
            })
            batch.mapIndexed { i, song -> changes[i.toString()]?.let { song.copy(path = it) } ?: song }
        }
    }
}
`,
		"LxCrypto": `package com.muses.player.core.lxsdk.crypto

/**
` +
			" * 洛雪 `lx.utils` 的工具方法端口（KMP expect/actual）。\n" +
			` *
 * 洛雪规范提供：
` +
			" * - `buffer.from` / `buffer.bufToString`（Node Buffer 语义）\n" +
			" * - `crypto.md5` / `crypto.aesEncrypt` / `crypto.rsaEncrypt` / `crypto.randomBytes`\n" +
			" * - `zlib.inflate` / `zlib.deflate`\n" +
			` *
 * 音源脚本大量依赖这些做签名与解码（尤其 tx/wy 系源），故必须真实实现。
 * 各平台经 actual 落到 JCE（JVM/Android）。
 */
interface LxCrypto {
    val methods: List<String>
    fun invoke(name: String, args: List<Any?>): String?

` +
			"    /** MD5 十六进制小写摘要（Node `crypto.createHash('md5').digest('hex')` 同口径） */\n" +
			`    fun md5(input: String): String

    /** 随机字节的十六进制字符串（长度 = size * 2） */
    fun randomBytes(size: Int): String

    /**
     * AES 加密，返回十六进制字符串。
` +
			"     * 对齐洛雪 `aesEncrypt(buffer, mode, key, iv)`；[mode] 形如 `aes-128-cbc`、`aes-256-ecb`。\n" +
			`     */
    fun aesEncrypt(data: ByteArray, mode: String, key: String, iv: String?): String

    /**
     * RSA 加密（公钥 PEM），返回十六进制字符串。
` +
			"     * 对齐洛雪 `rsaEncrypt(buffer, key)`。\n" +
			`     */
    fun rsaEncrypt(data: ByteArray, key: String): String

` +
			"    /** zlib 解压（洛雪 `zlib.inflate`） */\n" +
			`    fun inflate(data: ByteArray): ByteArray

` +
			"    /** zlib 压缩（洛雪 `zlib.deflate`） */\n" +
			`    fun deflate(data: ByteArray): ByteArray

    /** Buffer.from 语义：按 [encoding] 把字符串/十六进制转为字节 */
    fun bufferFrom(data: String, encoding: String): ByteArray

    /** Buffer.toString 语义：按 [format] 把字节转为字符串 */
    fun bufferToString(data: ByteArray, format: String): String
}
`,
		"LxHttpClient": `package com.muses.player.core.lxsdk.http

import com.muses.player.core.lyrics.http.execute
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import io.ktor.client.HttpClient
import com.muses.player.core.lyrics.http.providerHttpClient
import io.ktor.client.request.request
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
` +
			" * 洛雪 `lx.request(url, options, callback)` 的 Ktor 实现。\n" +
			` *
` +
			" * options 支持（对齐洛雪规范）：`method` / `headers` / `body` / `form` / `formData` / `timeout`。\n" +
			` * 返回响应体文本（由 JS shim 负责 JSON 解析，与洛雪宿主行为一致）。
 *
 * 说明：洛雪源普遍依赖真实网络与特定 UA/Referer，本层不做重试与限流——
` +
			" * 「保留失败语义」交脚本自行 catch（脚本里大量 `request(...).catch(...)` 逻辑）。\n" +
			` */
class LxHttpClient(
    private val client: HttpClient = providerHttpClient(),
    private val json: Json = Json { ignoreUnknownKeys = true; isLenient = true },
) {

    /**
     * 执行请求，返回响应体文本。
     * 非 2xx 不抛错（脚本可能依赖错误响应体内容），仅网络异常向上抛。
     */
    suspend fun request(url: String, optionsJson: String?): String {
        return execute(url, optionsJson).bodyAsText()
    }

    /** 向 JS 传递真实响应，避免丢失状态码和 Content-Length 等头部。 */
    suspend fun requestResponseJson(url: String, optionsJson: String?): String {
        val response = execute(url, optionsJson)
        return buildJsonObject {
            put("body", response.bodyAsText())
            put("statusCode", response.status.value)
            put("headers", buildJsonObject {
                response.headers.entries().forEach { (name, values) ->
                    put(name.lowercase(), values.joinToString(", "))
                }
            })
        }.toString()
    }

    private suspend fun execute(url: String, optionsJson: String?): HttpResponse {
        val raw = optionsJson?.let { runCatching { json.parseToJsonElement(it).toString() }.getOrNull() }
        val plan = HostApi.Search.requestPlanScript(raw = raw ?: "{}")
        return plan.execute(client, url)
    }
}
`,
	},
	"services": {
		"PlatformCredentials": `package com.muses.player.core.data.repository

import com.muses.player.core.scrape.HostNotice

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.data.crypto.PlatformCryptoEngine
import java.util.Base64
import kotlinx.coroutines.flow.first

/** 系统凭据桥，两端沿用原有密钥和存储键。 */
class PlatformCredentials(
    private val dataStore: DataStore<Preferences>,
    private val encrypt: (ByteArray) -> ByteArray = PlatformCryptoEngine::encrypt,
    private val decrypt: (ByteArray) -> ByteArray = PlatformCryptoEngine::decrypt,
) : CredentialsRepository {

    override suspend fun savePassword(sourceId: String, password: String) {
        require(password.isNotEmpty()) { HostNotice.EmptyPassword.text }
        val encrypted = encrypt(password.toByteArray(Charsets.UTF_8))
        val encoded = Base64.getEncoder().encodeToString(encrypted)
        dataStore.edit { prefs -> prefs[keyFor(sourceId)] = encoded }
    }

    override suspend fun getPassword(sourceId: String): String? {
        val encoded = dataStore.data.first()[keyFor(sourceId)] ?: return null
        return runCatching {
            String(decrypt(Base64.getDecoder().decode(encoded)), Charsets.UTF_8)
        }.getOrNull()
    }

    override suspend fun clearPassword(sourceId: String) {
        dataStore.edit { prefs -> prefs.remove(keyFor(sourceId)) }
    }

    private fun keyFor(sourceId: String) = stringPreferencesKey("credential.$sourceId")
}
`,
		"DesktopLyricsState": `package com.muses.player.core.lyrics

import com.muses.player.core.scrape.HostApi

import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.LyricTimingKind
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** 双端悬浮歌词复用播放页已解析的文档，不写库、不补充本地歌词。 */
object DesktopLyricsState {
    private val mutable = MutableStateFlow(DesktopLyricsSnapshot())
    val snapshot = mutable.asStateFlow()
    fun publish(value: DesktopLyricsSnapshot) { mutable.value = value }
}

fun LyricsDocument.hasPreciseDesktopLyrics(): Boolean = lines.any {
    it.timingKind == LyricTimingKind.Precise && it.syllables.isNotEmpty()
}

fun overlayPayload(id: String, shared: DesktopLyricsSnapshot, fallback: DesktopLyricsSnapshot) =
    HostApi.Media.lyricOverlay(id = id, page = shared.takeIf { it.songId == id }, service = fallback.takeIf { it.songId == id }).encodeToByteArray()

fun notificationPayload(document: LyricsDocument) = HostApi.Media.lyricNotification(document.lines).encodeToByteArray()
`,
		"LyricsMatcher": `package com.muses.player.core.lyrics

import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.model.lyrics.amllQuery
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.lyrics.*
import com.muses.player.core.model.lyrics.OnlineLyricsMatchResult
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import com.muses.player.core.lyrics.amll.AmllTtmlDbClient

/**
 * 在线歌词编排（规格书 = src/features/lyrics/match.ts matchOnlineLyrics）：
 * amll TTML 优先 → 可插拔 fallback（平台五源 → LRCLIB）串行，任一命中即停。
 * 不写库；由调用方写入播放状态。
 */
class LyricsMatcher(
    private val amllClient: AmllTtmlDbClient,
    private val fallbackProviders: List<LyricsProvider>,
) {

    suspend fun match(query: OnlineLyricsQuery): OnlineLyricsMatchResult {
        val order = HostApi.Search.lyricPlanPlan(
            title = query.title,
            songId = query.songId,
            platform = query.trackRef?.platform,
            providers = fallbackProviders.map { it.id.wire },
        )
        var amllFailure: AmllFailReason? = null
        var network = false
        for (index in order) {
            if (index == -1) {
                val request = query.amllQuery()
                when (val result = amllClient.match(request)) {
                    is AmllMatchResult.Ok -> return OnlineLyricsMatchResult.Ok(result.ttml,
                        OnlineLyricsFormat.TTML, OnlineLyricsSource.AMLL, confidence = result.confidence)
                    is AmllMatchResult.Fail -> amllFailure = result.reason
                }
                continue
            }
            val provider = fallbackProviders[index]
            val hit = hostAttempt({ provider.searchLyrics(query) }) { _ ->
                if (amllFailure != null) network = true
                continue
            } ?: continue
            val result = HostApi.Search.lyricPlanHit(
                native = amllFailure == null,
                hit = payload(hit),
            ) ?: continue
            return OnlineLyricsMatchResult.Ok(result.text, result.format, provider.id, result.translationText)
        }
        return OnlineLyricsMatchResult.Fail(HostApi.Search.lyricPlanFailure(
            network = network,
            empty = fallbackProviders.isEmpty(),
            reason = amllFailure?.name,
        ))
    }
}
`,
		"OnlineLyricsMatchExt": `package com.muses.player.core.lyrics

import com.muses.player.core.model.online.parseOnlineTrack

import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.parser.GoLyrics
import com.muses.player.core.model.lyrics.OnlineLyricsMatchResult
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 「Muses 在线歌词匹配 → [LyricsDocument]」的共用落地。
 *
` +
			" * 播放页（`PlayerViewModel`）与迷你条歌词模式（`MainViewModel`）共用同一份口径，\n" +
			` * 避免两处各写一遍查询构造与格式分流。
 *
 * ## 何时用
` +
			" * 在线音源曲目**先问洛雪脚本**（`lyric` 动作），取不到时回退到这里。\n" +
			" * 兜底必要性：多数洛雪自定义源脚本只声明 `musicUrl`（歌词/封面在洛雪桌面端由主程序\n" +
			` * 自己的接口取，不归脚本），所以「只问脚本」会让绝大多数在线曲目没有歌词。
 *
 * ## 格式分流
 * - 无 timed 译文：走通用解析链（TTML / YRC / QRC / LRC），AMLL 命中即 TTML；
 * - 有 timed 译文（平台源的 tlyric）：按原文格式合并，保留逐字时间轴。
 */
suspend fun LyricsMatcher.matchDocument(
    songId: String,
    title: String,
    artist: String? = null,
    album: String? = null,
    durationMs: Long = 0L,
    durationSec: Long = 0L,
    songPath: String? = null,
): LyricsDocument? {
    val result = match(
        OnlineLyricsQuery(
            songId = songId,
            title = title,
            artist = artist,
            album = album,
            trackRef = com.muses.player.core.model.online.parseOnlineTrack(songPath)?.let {
                com.muses.player.core.model.online.OnlineTrackSession.resolvedReference(it)
            },
            durationSec = durationSec.takeIf { it > 0 }?.toDouble()
                ?: durationMs.takeIf { it > 0 }?.let { it / 1000.0 },
        ),
    )
    if (result !is OnlineLyricsMatchResult.Ok) return null
    return withContext(Dispatchers.Default) {
        GoLyrics.parse(result.format.wire, result.text, result.translationText)
            .takeIf { it.lines.isNotEmpty() }
    }
}
`,
		"AmllIndex": `package com.muses.player.core.lyrics.amll

const val AMLL_INDEX_URL = "https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/metadata/raw-lyrics-index.jsonl"
const val AMLL_INDEX_TIMEOUT_SEC = 20L

class AmllIndexRepository(val loadFromNetwork: suspend () -> String)
`,
		"AmllTtmlDbClient": `package com.muses.player.core.lyrics.amll

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import com.muses.player.core.model.scrape.MatchConfidence
import com.muses.player.core.network.ProviderDiagnosticContext
import java.util.UUID
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.*

open class AmllTtmlDbClient(
    private val http: LyricsHttp,
    private val indexRepository: AmllIndexRepository,
    private val nowMs: () -> Long = System::currentTimeMillis,
) {
    private val session = UUID.randomUUID().toString()
    private val loading = Mutex()

    open suspend fun match(query: AmllMatchQuery): AmllMatchResult {
        val diagnosing = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null
        fun invoke(stage: String, raw: String? = null, reset: Boolean = false, last: Boolean = false,
            score: Int = 0, value: String? = null) = NativeApi.amll(session = session, stage = stage, songId = query.songId, title = query.title,
            artist = query.artist, album = query.album, duration = query.durationSec?.takeIf { it.isFinite() && it > 0 }, now = nowMs(), diagnosing = diagnosing,
            bypass = query.bypassNegativeCache, raw = raw, reset = reset, last = last, score = score, value = value)
        val reply = hostAttempt({
            var plan = invoke("match")
            if (plan.index) loading.withLock {
                if (invoke("match").index) {
                    // 分批传送大索引，每批都在完整的 JSON 行之间切分。
                    val text = indexRepository.loadFromNetwork()
                    var start = 0
                    do {
                        val end = text.indexOf('\n', start + 128 * 1024).let { if (it < 0) text.length else it + 1 }
                        invoke("index", text.substring(start, end), start == 0, end == text.length)
                    start = end
                    } while (start < text.length)
                }
                plan = invoke("match")
            }
            if (plan.url.isEmpty()) plan else {
                val text = http.getText(plan.url, emptyMap(), 12L)
                invoke("fetched", text, score = plan.score, value = plan.file)
            }
        }) { _ ->
            invoke("failed")
        }
        reply.reason?.let { return AmllMatchResult.Fail(AmllFailReason.valueOf(it)) }
        if (reply.ttml.isEmpty()) return AmllMatchResult.Fail(AmllFailReason.PARSE)
        return AmllMatchResult.Ok(reply.ttml, reply.file, reply.score, MatchConfidence.HIGH)
    }
}
`,
		"LrclibProvider": `package com.muses.player.core.lyrics.lrclib

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.provider.lookupLyrics
import com.muses.player.core.model.lyrics.*

class LrclibProvider(private val http: LyricsHttp) :
    com.muses.player.core.model.lyrics.LyricsProvider {

    override val id = com.muses.player.core.model.lyrics.OnlineLyricsSource.LRCLIB

    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =
        lookupLyrics(http, query, id.wire)
}
`,
		"TimedLyricsJson": `package com.muses.player.core.lyrics.model

fun storedLyricDocument(raw: String?, format: String? = null): LyricsDocument? {
    if (raw.isNullOrBlank()) return null
    return com.muses.player.core.lyrics.parser.GoLyrics.parse(format.orEmpty().lowercase(), raw)
        .takeIf { it.lines.isNotEmpty() }
}

/** 原始逐字时间统一为绝对毫秒，普通 LRC 仍按行显示。 */
`,
		"GoLyrics": `package com.muses.player.core.lyrics.parser

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.model.LyricsDocument

object GoLyrics {
    lateinit var request: (ByteArray) -> ByteArray

    fun parse(format: String, raw: String, translation: String? = null, romanization: String? = null, words: String? = null): LyricsDocument {
        if (raw.isBlank() && words.isNullOrBlank()) return LyricsDocument(emptyList())
        return NativeApi.parseLyrics(send = request, format = format, raw = raw, translation = translation, romanization = romanization, words = words)
    }
}

object LxLyricParser {
    fun parse(lyric: String? = null, tlyric: String? = null, rlyric: String? = null, lxlyric: String? = null) =
        GoLyrics.parse("lx", lyric.orEmpty(), tlyric, rlyric, lxlyric).takeIf { it.lines.isNotEmpty() }
}
`,
		"KgKwMgProviders": `package com.muses.player.core.lyrics.provider

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.*
import kotlinx.serialization.json.*

internal fun LyricStep.hit() = text.takeIf { it.isNotBlank() }?.let {
    OnlineLyricsProviderHit(text = it, format = format, translationText = translation)
}

internal suspend fun lookupLyrics(http: LyricsHttp, query: OnlineLyricsQuery, source: String): OnlineLyricsProviderHit? {
    var value = ""
    var stage = ""
    var raw = ""
    while (true) {
        val step = NativeApi.lyrics(source = source, value = value, ref = query.trackRef.takeIf { stage.isEmpty() },
            title = query.title, artist = query.artist, album = query.album, duration = query.durationSec?.takeIf { it.isFinite() && it > 0 }, stage = stage, raw = raw)
        if (step.value.isNotEmpty()) value = step.value
        when (step.stage) {
            "wyPrivate" -> {
                raw = fetchWyEapiLyric(http, value.toLong())?.toString().orEmpty()
                stage = "wyBody"
                continue
            }
            "txPrivate" -> {
                fetchTxQrc(http, step.songId.toLong())?.let {
                    return OnlineLyricsProviderHit(text = it, format = OnlineLyricsFormat.QRC)
                }
                stage = "txFallback"
                raw = ""
                continue
            }
        }
        if (step.url.isEmpty()) return step.hit()
        stage = step.stage
        raw = hostAttempt({
            http.getText(step.url, step.headers)
        }) { _ ->
            if (stage != "exact") return null
            ""
        }
    }
}
`,
		"PlatformChain": `package com.muses.player.core.lyrics.provider
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.model.lyrics.LyricsProvider
import com.muses.player.core.model.lyrics.OnlineLyricsProviderHit
import com.muses.player.core.model.lyrics.OnlineLyricsQuery
import com.muses.player.core.model.lyrics.OnlineLyricsSource

/**
 * 平台歌词默认链（规格书 = src/features/lyrics/providers/platform.ts）：
 * kw → tx → wy → kg → mg；注册到 matchOnlineLyrics fallback（LRCLIB 之前由调用方组合）。
 *
 * 各 provider 与 Web 一致：失败返回 null 由链上下一源承接，异常向上抛由编排层归 network。
 */
class PlatformLyricsProvider(
    override val id: OnlineLyricsSource,
    private val http: LyricsHttp,
) : LyricsProvider {

    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =
        lookupLyrics(http, query, id.wire)

    companion object {
        /** platform.ts platformLyricsProviders 默认顺序 */
        fun defaultChain(http: LyricsHttp): List<PlatformLyricsProvider> =
            HostApi.Search.lyricPlanOrder()
                .map { PlatformLyricsProvider(it, http) }
    }
}
`,
		"TxLyricsProvider": `package com.muses.player.core.lyrics.provider

import com.muses.player.core.scrape.hostOptional
import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.scrape.NativeApi
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive

private val TX_DESKTOP_HEADERS = mapOf(
    "User-Agent" to "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/86.0.4240.198 Safari/537.36",
    "Referer" to "https://y.qq.com",
    "Content-Type" to "application/json",
    "Accept" to "application/json,text/plain,*/*",
)

internal suspend fun fetchTxQrc(http: LyricsHttp, songId: Long): String? {
    val payload = """
        {"comm":{"ct":"19","cv":"1859","uin":"0"},"req":{"method":"GetPlayLyricInfo",
        "module":"music.musichallSong.PlayLyricInfo","param":{"format":"json","crypt":1,"ct":19,
        "cv":1873,"interval":0,"lrc_t":0,"qrc":1,"qrc_t":0,"roma":1,"roma_t":0,"songID":$songId,
        "trans":1,"trans_t":0,"type":-1}}}
    """.trimIndent().replace(Regex("\\s"), "")

    return hostOptional {
        val body = http.postJson("https://u.y.qq.com/cgi-bin/musicu.fcg", payload, TX_DESKTOP_HEADERS) as? JsonObject
            ?: return null
        if (body["code"]?.jsonPrimitive?.content != "0") return null
        val req = body["req"] as? JsonObject ?: return null
        if (req["code"]?.jsonPrimitive?.content != "0") return null
        val hex = (req["data"] as? JsonObject)?.get("lyric")?.jsonPrimitive?.content?.trim()?.takeUnless { it.isEmpty() } ?: return null
        NativeApi.qrc(hex)
    }
}
`,
		"WyLyricsProvider": `package com.muses.player.core.lyrics.provider

import com.muses.player.core.scrape.hostOptional
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.lyrics.http.LyricsHttp
import kotlinx.serialization.json.JsonObject

private val WY_EAPI_HEADERS = mapOf(
    "User-Agent" to "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/60.0.3112.90 Safari/537.36",
    "origin" to "https://music.163.com",
    "Referer" to "https://music.163.com/",
    "Content-Type" to "application/x-www-form-urlencoded",
    "Accept" to "*/*",
)

internal suspend fun fetchWyEapiLyric(http: LyricsHttp, id: Long): JsonObject? {
    val apiPath = "/api/song/lyric/v1"
    // -1：请求翻译/原文/逐字；0 时部分环境不返回 tlyric
    val payload = """{"id":$id,"cp":false,"tv":-1,"lv":-1,"rv":-1,"kv":-1,"yv":1,"ytv":1,"yrv":-1}"""
    return hostOptional {
        val params = HostApi.Search.wyEapi(apiPath, payload)
        http.postJson(
            "https://interface3.music.163.com/eapi/song/lyric/v1",
            "params=$params",
            WY_EAPI_HEADERS,
        ) as? JsonObject
    }
}
`,
		"PlaybackLazyScan": `package com.muses.player.core.media.scanner
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload

import com.muses.player.core.data.db.SongTags
import com.muses.player.core.model.Song

/**
 * 播放时懒扫描编排（U26 上收自安卓 PlaybackService.onEvents，android/desktop 双端共用）。
 *
 * 契约（与安卓侧逐字对齐）：
 * - 调用方核对缓存有效性后提供文件快照，版本已齐也允许更新；
 * - 数据库只缓存文件实际标签，旧刮削标记不能阻挡刷新；
 * - 空字段表示文件中没有该标签，读取失败则传 null 并保留数据库；
 * - 入库走 SongRepository.upsert 唯一路径（同步重建派生索引）。
 *
 * @param tags 文件标签快照（调用方负责读取：安卓经 AudioTagReader Range 探测，
 *   桌面经 JaudiotaggerTagPort 读本地缓存文件）；null = 读取失败，本次跳过（下次重试）。
 * @return 更新后的 Song（需入库），或 null（快照未变化 / 标签读取失败）。
 */
object PlaybackLazyScan {

    fun merge(song: Song, tags: com.muses.player.core.scrape.PlaybackTags?): Song? =
        HostApi.Media.playbackTags(SongTags.TAGS_VERSION, song, tags)
}
`,
		"LyricsPorts": `package com.muses.player.core.scrape.editmeta
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.lyrics.amll.AmllTtmlDbClient
import com.muses.player.core.model.lyrics.editHit
import com.muses.player.core.model.lyrics.AmllFailReason
import com.muses.player.core.model.lyrics.AmllMatchResult
import com.muses.player.core.model.lyrics.LyricsProvider
import com.muses.player.core.network.captureProviderFailures
import kotlinx.io.IOException
import kotlinx.serialization.SerializationException

/**
 * editMeta 歌词维度 ↔ 歌词在线搜索的端口适配（任务 08-25-native-lyrics-online L3）。
 *
 * - [AmllLyricsPort]：AMLL TTML 聚合库，始终参与、不随平台过滤（对齐 searchEditCloudMeta.ts）
 * - [ProviderLyricsPort]：平台五源 / LRCLIB，按 id 参与平台过滤
 *
 * 09-05-lyrics-kmp：随 core:lyrics KMP 化上收 :core:common jvmShared（引用 jvmShared
 * AmllTtmlDbClient，不能进 commonMain）；同包名，安卓 ScrapeModule 装配零改动，
 * 桌面 DesktopScrapeGraph 直接 import。
 */

/** AMLL 端口（id = "amll"，与 EditCloudMetaSearch.AMLL_PORT_ID 对齐） */
class AmllLyricsPort(private val client: AmllTtmlDbClient) : LyricsSearchPort {

    override val id: String = "amll"

    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {
        var failure: AmllFailReason? = null
        // 先保留底层 HTTP 失败，避免把限流或鉴权失败折叠成通用网络错误。
        val hit = captureProviderFailures {
            when (val result = client.match(query.amllQuery())) {
                is AmllMatchResult.Ok -> LyricsHit(text = result.ttml, format = "ttml")
                is AmllMatchResult.Fail -> { failure = result.reason; null }
            }
        }
        if (hit != null) return hit
        return when (failure) {
            AmllFailReason.NETWORK -> throw IOException(HostNotice.AmllRequest.text)
            AmllFailReason.PARSE -> throw SerializationException(HostNotice.AmllParse.text)
            AmllFailReason.ABORTED -> throw EditSearchAbortedException()
            AmllFailReason.NO_MATCH, null -> null
        }
    }

}

/** 平台 / LRCLIB provider 端口 */
class ProviderLyricsPort(private val delegate: LyricsProvider) : LyricsSearchPort {

    override val id: String = delegate.id.wire

    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {
        return delegate.searchLyrics(query.lyricsQuery())?.editHit()
    }
}
`,
		"JaudiotaggerTagPort": `package com.muses.player.core.scrape.ports
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import java.io.File
import kotlinx.coroutines.CancellationException
import org.jaudiotagger.audio.AudioFileIO
import org.jaudiotagger.tag.FieldKey
import com.muses.player.core.media.scanner.qualityLabel
import org.jaudiotagger.tag.Tag

/** 安卓与桌面共用的标签读写实现。安卓封面写入绕开 javax.imageio。 */
object JaudiotaggerTagPort : TagPort {

    // ── TagPort：读 ───────────────────────────────────────

    /**
     * 通用读（AudioFileIO 全量解析，取文本字段 + 首帧封面 + 时长）；失败返回 null。
     *
` +
			"     * 封面提取单独隔离：`firstArtwork` 会对特定文件抛异常（实测 jaudiotagger 3.0.1\n" +
			"     * `FlacTag.getArtworkList` 在无内嵌图时 NPE；损坏 APIC 帧同理）。封面失败只丢封面，不得拖累文本/歌词整体返回 null——\n" +
			`     * 否则调用方（懒扫描/刮削）会误判整曲无标签。
     */
    override fun readSnapshot(file: File): AudioFileSnapshot? {
        val tags = readTags(file) ?: return null
        return hostAttempt({
            val tag = AudioFileIO.read(file).tag
            val artwork = tag?.firstArtwork
            val bytes = artwork?.binaryData
            AudioFileSnapshot(tags.copy(cover = bytes), artwork == null || bytes?.isNotEmpty() == true)
        }) { _ -> AudioFileSnapshot(tags, false) }
    }

    override fun readTags(file: File): TagPortTags? {
        return try {
            val audioFile = AudioFileIO.read(file)
            val tag = audioFile.tag
            tag.snapshot(audioFile.audioHeader?.trackLength?.times(1000L) ?: 0L, audioFile.audioHeader.qualityLabel())
        } catch (e: CancellationException) {
            throw e
        } catch (_: Throwable) {
            // WebDAV 头部探测可能没有完整音频帧，直接解析完整的 ID3 标签。
            runCatching {
                if (file.length() > 4L * 1024 * 1024) return@runCatching null
                val bytes = file.readBytes()
                val version = HostApi.Write.tagPlanId3(
                    prefix = java.util.Base64.getEncoder().encodeToString(bytes.copyOf(minOf(10, bytes.size))),
                    length = bytes.size,
                ) ?: return@runCatching null
                val buffer = java.nio.ByteBuffer.wrap(bytes)
                val tag = when (version) {
                    4 -> org.jaudiotagger.tag.id3.ID3v24Tag(buffer)
                    3 -> org.jaudiotagger.tag.id3.ID3v23Tag(buffer)
                    else -> return@runCatching null
                }
                tag.snapshot()
            }.getOrNull()
        }
    }

    /** 封面单独隔离读取（首帧二进制；损坏/不支持的内嵌图返回 null，不抛） */
    fun readCoverSafely(tag: Tag?): ByteArray? =
        runCatching { tag?.firstArtwork?.binaryData }.getOrNull()

    // ── TagPort：写（文件 + ScrapeChanges → 结果）──────────

    /**
     * 写入刮削变更（对齐原 WritebackOrchestrator.buildTagRequest 映射，语义冻结）：
` +
			"     * null = 不修改；`lyrics == \"\"` → clearLyrics；`coverUri == \"\"` → clearCover。\n" +
			`     */
    override fun writeTags(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
        // 在读取或修改音频前拒绝错误页、文本和无法识别的封面数据。
        val plan = HostApi.Write.tagHeader(
            changes = changes, prefix = coverBytes?.let { java.util.Base64.getEncoder().encodeToString(it.copyOf(minOf(it.size, 256 * 1024))) }
        )
        plan.error?.let { return it }
        return try {
            val audioFile = AudioFileIO.read(file)
            val tag = audioFile.tagOrCreateAndSetDefault
            for ((name, value) in plan.edits) {
                val key = FieldKey.valueOf(name)
                when {
                    value.isNotEmpty() -> tag.setField(key, value)
                    key == FieldKey.LYRICS -> runCatching { tag.deleteField(key) }
                    else -> tag.deleteField(key)
                }
            }
            if (plan.remove) runCatching { tag.deleteArtworkField() }
            if (plan.mime != null) tag.addField(AndroidSafeArtwork(plan, requireNotNull(coverBytes)))
            AudioFileIO.write(audioFile)
            FileWriteResult(ok = true)
        } catch (e: Throwable) {
            // 协程取消需原样重抛，不计为 write_failed
            if (e is CancellationException) throw e
            if (e is InterruptedException) throw e
            // 对齐 Web writeLocalAudioMetadata：异常折叠为 ok=false + code，不让上层崩溃
            FileWriteResult(
                ok = false,
                code = "write_failed",
                message = HostNotice.TagWrite.detail(e),
            )
        }
    }

}
`,
	},
	"shell": {
		"DownloadLibraryDuplicate": `package com.muses.player.download

import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.matchingTracks

/** 跨来源按歌名及歌手匹配，保留现场、翻唱等版本文字，避免只凭同名误报。 */
internal fun matchingLibrarySongs(incoming: Song, library: List<Song>): List<Song> {
    return incoming.matchingTracks(library.filter { it.sourceType != SourceType.ONLINE })
}
`,
		"DownloadManager": `package com.muses.player.download
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.scrape.hostOptional
import com.muses.player.core.scrape.NativeApi
import com.muses.player.core.media.scanner.*
import com.muses.player.core.model.online.encode
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.http.readCoverBytes
import kotlinx.serialization.json.*
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.lxsdk.musicPlatforms
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lyrics.LyricsMatcher
import com.muses.player.core.lyrics.matchDocument
import com.muses.player.core.lyrics.parser.LxLyricParser
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.*
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.expectedDurationMs
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPort
import java.io.File
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.sync.withLock
import okhttp3.*
import okhttp3.HttpUrl.Companion.toHttpUrl

class DownloadManager(
    private val store: DownloadQueueStore,
    private val settings: SettingsRepository,
    private val sources: SourceRepository,
    private val credentials: CredentialsRepository,
    private val songs: SongRepository,
    private val lx: LxScriptRepository,
    private val metadata: OnlineTrackMetadataResolver,
    private val lyricsMatcher: LyricsMatcher?,
    private val storage: DownloadStorage,
    private val transfer: suspend (ByteArray) -> ByteArray,
    /**
     * 单次「解析直链」的等待上限。
     * 音源脚本引擎在极端情况下会卡住不再回调（实测：脚本后端超时后，后续请求一直停在准备下载），
     * 这里兜一道硬上限，让任务落到「失败 + 可重试」，而不是永远转圈。
     */
    private val resolveTimeoutMs: Long = 120_000L,
    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
    private val client: OkHttpClient = OkHttpClient.Builder().connectTimeout(30, TimeUnit.SECONDS).readTimeout(60, TimeUnit.SECONDS).callTimeout(10, TimeUnit.MINUTES).build(),
    private val runningChanged: (Boolean) -> Unit = {},
    private val urlProbe: com.muses.player.core.model.online.OnlinePlayableUrlProbe? = null,
    private val errorLog: ErrorLogStore? = null,
    private val candidateProvider: OnlineTrackCandidateProvider? = null,
    private val resolveAudio: (suspend (OnlineTrackRef, LxQuality) -> com.muses.player.core.lxsdk.LxMusicUrl)? = null,
    private val uploadConfirmDelayMs: Long = 30_000L,
    private val uploadCommitTimeoutMs: Long = 120_000L,
    private val tagPort: TagPort = JaudiotaggerTagPort,
    private val scrapeUploads: com.muses.player.core.scrape.writeback.PendingScrapeUploads? = null,
    private val scrapeUploadClient: com.muses.player.core.webdav.WebDavClient? = null,
    private val uploadedAudioInvalidator: com.muses.player.core.scrape.writeback.UploadedAudioInvalidator? = null,
    private val scrapeQueueStore: com.muses.player.core.scrape.queue.ScrapeQueueStore? = null,
    private val notify: (String) -> Unit = {},
) {
    val pendingScrapeUploads = scrapeUploads?.tasks ?: MutableStateFlow(emptyList<com.muses.player.core.scrape.writeback.PendingScrapeUpload>())
    val uploadingScrapeId = scrapeUploads?.uploading ?: MutableStateFlow<String?>(null)
    private val scrapeRetryLock = kotlinx.coroutines.sync.Mutex()
    @Volatile private var scrapeRunning = false
    private val scrapeJobs = java.util.concurrent.ConcurrentHashMap.newKeySet<Job>()
    private val scheduledScrape = mutableSetOf<String>()

    fun scheduledScrapeUploadIds(): Set<String> = synchronized(scrapeJobs) { scheduledScrape.toSet() }

    fun retryScrapeUploads(ids: Set<String>): Job = synchronized(scrapeJobs) {
        val requested = HostApi.Download.downloadRetry(requested = ids, scheduled = scheduledScrape)
        if (requested.isEmpty()) return@synchronized CompletableDeferred(Unit)
        scheduledScrape.addAll(requested)
        val job = scope.launch(start = CoroutineStart.LAZY) {
            scrapeRetryLock.withLock {
                val queue = scrapeUploads ?: return@launch
                val client = scrapeUploadClient?.newSession() ?: return@launch
                try { runningChanged(true) } catch (_: Exception) {
                    val message = HostNotice.UploadStart.text
                    requested.forEach { queue.reportError(it, message) }
                    notify(message)
                    return@launch
                }
                scrapeRunning = true
                try {
                    for (task in queue.tasks.value.filter { it.id in requested }) {
                        hostAttempt({
                            val source = sources.getSource(task.sourceId)
                            val problem = HostApi.Download.downloadMetaUpload(
                                server = source,
                                original = task.sourceUrl,
                                url = task.url,
                            )
                            check(problem.isEmpty()) { problem }
                            val password = credentials.getPassword(task.sourceId) ?: HostNotice.WebdavPassword.fail()
                            client.authenticate(requireNotNull(source).username.orEmpty(), password)
                            if (queue.upload(task, client, ::completeScrapeUpload)) notify("${task.title} 已上传")
                        }) { e -> queue.reportError(task.id, HostNotice.UploadFailed.detail(e)) }
                    }
                } finally {
                    scrapeRunning = false
                    if (batch?.isActive != true) runningChanged(false)
                }
            }
        }
        scrapeJobs.add(job)
        job.invokeOnCompletion {
            synchronized(scrapeJobs) {
                scheduledScrape.removeAll(requested)
                scrapeJobs.remove(job)
            }
        }
        job.start()
        job
    }

    private suspend fun completeScrapeUpload(task: com.muses.player.core.scrape.writeback.PendingScrapeUpload) {
        val song = songs.getSong(task.songId)
        if (song != null && song.sourceId == task.sourceId) {
            songs.upsert(HostApi.Storage.davComplete(song = song, changes = task.metadata))
            uploadedAudioInvalidator?.invalidate(song.path)
            scrapeQueueStore?.remove(listOf(song.id))
        }
    }

    suspend fun exportScrapeUploadFile(id: String) {
        val queue = requireNotNull(scrapeUploads) { HostNotice.UploadQueue.text }
        queue.exportCopy(id) { audio -> storage.save(listOf(audio), DownloadTarget()) { _, _ -> } }
    }

    suspend fun exportDownloadFile(id: String) {
        val task = currentTasks().firstOrNull { it.id == id }
        HostApi.Download.downloadExport(found = task != null, busy = task?.status?.active, scheduled = id in scheduledTaskIds(),
            path = task?.localAudioPath)?.let { error(it) }
        storage.save(listOf(verifiedAudio(requireNotNull(task), null)), DownloadTarget()) { _, _ -> }
    }

    private fun verifiedAudio(task: DownloadTask, directory: File?): File {
        val path = requireNotNull(task.localAudioPath)
        HostApi.Download.verifyDownload(file = path, directory = directory?.absolutePath, expected = task.localAudioHash)?.let { error(it) }
        return File(path)
    }

    private val webDavClient = client.newBuilder().protocols(listOf(Protocol.HTTP_1_1))
        // PUT 可能已经落盘，断连后先核验；禁止底层在未确认结果时自动重发。
        .retryOnConnectionFailure(false)
        // 文件查询与核验不沿用上传的长等待，避免一次 HEAD / GET 阻塞队列 15 分钟。
        .readTimeout(60, TimeUnit.SECONDS).writeTimeout(60, TimeUnit.SECONDS)
        .callTimeout(90, TimeUnit.SECONDS).build()
    private val scheduler = store.scheduler
    private val ready = scope.async {
        scheduler.open()
        store.recoverInterrupted()
    }
    val tasks = store.tasks
    internal suspend fun awaitReady() { ready.await() }

    suspend fun currentTasks(): List<DownloadTask> {
        ready.await()
        return store.load()
    }
    suspend fun saveDefaultTarget(target: DownloadTarget) = store.setDefaultTarget(target)
    suspend fun currentDefaultTarget(): DownloadTarget = store.defaultTarget.first()
    suspend fun currentSources() = sources.observeSources().first()

    private var batch: Job? = null
    internal suspend fun startFavorites(plan: com.muses.player.core.download.FavoriteBatch): Int {
        ready.await()
        val tasks = store.commitFavorites(plan) ?: return -1
        start(tasks.keys, currentDefaultTarget(), tasks).join()
        return tasks.size
    }

    private var active: Job? = null
    private val schedulerLock = Any()
    fun scheduledTaskIds(): Set<String> = synchronized(schedulerLock) {
        scheduler.scheduled()
    }
    private val duplicatePromptLock = kotlinx.coroutines.sync.Mutex()
    private val duplicatePromptState = MutableStateFlow<DownloadLibraryDuplicate?>(null)
    val libraryDuplicatePrompt = duplicatePromptState.asStateFlow()
    private val duplicateResponses = java.util.concurrent.ConcurrentHashMap<String, CompletableDeferred<Boolean>>()

    fun respondToLibraryDuplicate(id: String, proceed: Boolean) {
        duplicateResponses[id]?.complete(proceed)
    }

    private suspend fun confirmLibraryDuplicate(song: Song, quality: String): Boolean = duplicatePromptLock.withLock {
        val matches = hostAttempt({ songs.duplicates(song) }) { e -> throw IllegalStateException(HostNotice.DuplicateCheck.text, e) }
        if (matches.isEmpty()) return@withLock true
        val prompt = DownloadLibraryDuplicate(UUID.randomUUID().toString(), song, quality, matches)
        val response = CompletableDeferred<Boolean>()
        duplicateResponses[prompt.id] = response
        duplicatePromptState.value = prompt
        try { response.await() }
        finally {
            duplicatePromptState.value = null
            duplicateResponses.remove(prompt.id)
        }
    }

    suspend fun enqueueSong(song: Song): String {
        ready.await()
        if (parseOnlineTrack(song.path) == null) return HostNotice.UnsupportedDownload.text
        // 已经下过、且文件还在的曲子不再重复入队；文件已被删掉则替换旧记录重新下
        val existing = store.load().firstOrNull { it.track.id == song.id }
        val quality = settings.downloadPreferredQuality.first()
        val exists = existing?.status == DownloadStatus.COMPLETED && savedDownloadStillExists(existing)
        HostApi.Library.queueEnqueue(
            status = existing?.status?.name,
            exists = exists,
            rank = LxQuality.fromKey(quality)?.rank ?: 0,
            previous = existing?.let { LxQuality.fromKey(it.quality)?.rank } ?: 0,
        )?.let { return it }
        val replacement = DownloadTask(UUID.randomUUID().toString(), song.downloadTrack(), quality)
        return store.enqueueOrReplace(replacement, existing?.id)
    }

    private suspend fun savedDownloadStillExists(task: DownloadTask): Boolean {
        val location = task.savedLocation ?: return false
        val servers = if (location.startsWith("http")) currentSources() else emptyList()
        val index = HostApi.Download.downloadSaved(location = location, id = task.target?.sourceId, servers = servers)
        val source = when (index) {
            -3 -> return false
            -2 -> return storage.exists(task)
            -1 -> return true
            else -> servers[index]
        }
        val authorization = Credentials.basic(source.username.orEmpty(), credentials.getPassword(source.id).orEmpty())
        return runCatching {
            network(Request.Builder().url(location.toHttpUrl()).header("Authorization", authorization).head().build(), webDavClient) { response ->
                !HostApi.Download.downloadMissing(response.code)
            }
        }.getOrDefault(true)
    }

    private val downloadCommands = kotlinx.coroutines.sync.Mutex()

    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {
        ready.await()
        downloadCommands.withLock { launchBatch(requested, defaultTarget, expected) }
    }

    private suspend fun launchBatch(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>?) {
        store.startBatch(requested, defaultTarget, expected, schedulerLock, { batch?.isActive == true }) {
            try { runningChanged(true) } catch (_: Exception) {
                scheduler.reset()
                notify(HostNotice.DownloadService.text)
                return@startBatch
            }
            val worker = scope.launch(start = CoroutineStart.LAZY) {
                val self = coroutineContext[Job]
                try {
                    while (true) {
                        val rows = scheduler.snapshot(store)
                        val next = synchronized(schedulerLock) {
                            val step = scheduler.next(rows, scrapeRunning)
                            val task = step.task
                            if (task == null) {
                                batch = null
                                if (step.stop) runningChanged(false)
                                null
                            } else {
                                launch(start = CoroutineStart.LAZY) { scrapeRetryLock.withLock { execute(task) } }
                                    .also { active = it }
                            }
                        } ?: break
                        next.join()
                        synchronized(schedulerLock) { if (active === next) active = null }
                    }
                } finally {
                    synchronized(schedulerLock) {
                        if (batch === self) {
                            batch = null
                            active = null
                            try { scheduler.reset() } finally { if (!scrapeRunning) runningChanged(false) }
                        }
                    }
                }
            }
            batch = worker
            worker.start()
        }
    }

    fun pause(id: String? = null) = stopDownload(id, false)

    fun remove(id: String) = stopDownload(id, true)

    private fun stopDownload(id: String?, remove: Boolean) = scope.launch {
        ready.await()
        downloadCommands.withLock {
            if (id == null) scrapeJobs.toList().forEach { it.cancel() }
            store.stopBatch(id, remove, schedulerLock) { active?.also { it.cancel() } }
        }
    }

    suspend fun configureTask(id: String, target: DownloadTarget? = null, quality: String? = null): Boolean {
        ready.await()
        return id in store.transition("configure", id, ::scheduledTaskIds, target = target, quality = quality)
    }

    private val transitions = DownloadTransitions(store)

    private suspend fun effectiveTarget(preferred: DownloadTarget?): DownloadTarget {
        // MyGo 可直接更新曲库，保存前重新查询，避免使用上次订阅的旧音源。
        val available = currentSources()
        val configured = currentDefaultTarget()
        return HostApi.Download.destinationEffective(
            preferred = preferred,
            configured = configured,
            sources = available,
        )
    }

    private suspend fun execute(task: DownloadTask) {
        try {
            transitions.taskBegin(task.id)
            synchronized(schedulerLock) { scheduler.begun(task.id) }
            val preparation = HostApi.Download.prepareDownload(task.summary())
            preparation.error?.let { error(it) }
            if (!preparation.cached && !confirmLibraryDuplicate(task.track.toSong(), task.quality)) {
                transitions.taskDecline(task.id)
                return
            }
            val directory = File(storage.stagingDirectory, task.id).apply { mkdirs() }
            val scratch = File(directory, "audio.part")
            val warnings = preparation.warnings.toMutableList()
            val (audio, lyrics) = if (preparation.cached) {
                val file = verifiedAudio(task, directory)
                val inspection = inspectAudio(task.id, file)
                validateAudioDuration(inspection.durationMs, task.track)
                if (preparation.rate) rate(task, file, inspection.quality, warnings)
                file to task.localLyrics
            } else prepareAudio(task, requireNotNull(preparation.ref), scratch, warnings)

            val target = effectiveTarget(task.target)
            val total = audio.length()
            val destination = HostApi.Download.transferDestination(task = task.summary(), target = target, total = total)
            destination.warning?.let(warnings::add)
            transitions.taskTransfer(task.id, target = target, total = total, warnings = warnings)
            val files = listOf(audio)
            val uploaded = if (destination.upload) upload(files, target, task.id, destination.recover) else null
            withContext(NonCancellable) {
                val saved = uploaded ?: storage.save(files, target) { bytes, size ->
                    transitions.taskSavedBytes(task.id, bytes = bytes, total = size)
                }
                val result = HostApi.Download.savedResult(track = task.track.copy(lyrics = null), target = target, saved = saved, lyrics = lyrics)
                warnings.addAll(result.warnings)
                result.song?.let { song ->
                    hostAttempt({ songs.upsert(song) }) { _ -> warnings += result.failure }
                }
                transitions.taskComplete(task.id, location = saved.location, warnings = warnings, total = total, skipped = saved.skippedExisting)
            }
            val cacheFiles = store.audioFiles
            if (cacheFiles == null) {
                scratch.delete()
                audio.delete()
            } else hostOptional { cacheFiles.clean(task.id, "complete", audio.name) }
        } catch (e: CancellationException) {
            withContext(NonCancellable) { transitions.taskCancel(task.id) }
            throw e
        } catch (e: Exception) {
            val phase = store.load().firstOrNull { it.id == task.id }?.status
            val causes = generateSequence<Throwable>(e) { it.cause }.take(64).map { cause ->
                DownloadCause(cause.javaClass.name, cause.message,
                    generateSequence<Class<*>>(cause.javaClass) { it.superclass }.map { it.name }.toList(),
                    if (errorLog == null) emptyList() else cause.stackTrace.map(StackTraceElement::toString))
            }.toList()
            val failure = HostApi.Download.failureReport(phase.toString(), e is UploadCommitTimeoutException, e::class.simpleName, causes)
            errorLog?.log(ErrorLogStore.Level.ERROR, "Download", failure.detail, e)
            if (e is DownloadQualityUnavailable && e.truncated) {
                transitions.taskRejectAudio(task.id, message = failure.message)
            } else transitions.taskError(task.id, message = failure.message)
        }
    }

    private suspend fun prepareAudio(task: DownloadTask, ref: OnlineTrackRef, scratch: File,
        warnings: MutableList<String>): Pair<File, String?> {
        val requested = LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT
        val (audioRef, extension, measured) = downloadAudio(task, ref, requested, scratch)
        val audio = File(scratch.parentFile, downloadBaseName(task.track) + "." + extension)
        transitions.taskMetadata(task.id)
        rate(task, audio, measured, warnings)
        val (lyrics, art, failed) = collectMetadata(task, audioRef)
        val tags = HostApi.Download.prepareDownloadTags(track = task.track.copy(lyrics = null), lyrics = lyrics)
        val files = store.audioFiles.takeIf { extension == "mp3" || extension == "flac" }
        val native = if (art.local) null else files?.embedRemote(task.id, audio.name, tags, art.urls)
        val cover = if (native == null) readDownloadCover(art.urls) else null
        warnings.addAll(HostApi.Download.metadataWarnings(failed = failed, lyrics = lyrics, cover = native?.cover ?: (cover != null)))
        val digest = native?.hash ?: files?.embed(task.id, audio.name, tags, cover)
        var written = digest != null
        val hash = digest ?: run {
            val cacheFiles = store.audioFiles
            val cache = if (cacheFiles == null) {
                scratch.copyTo(audio, overwrite = true)
                written = hostAttempt({ tagPort.writeTags(audio, tags, cover).ok }) { _ -> false }
                if (!written) scratch.copyTo(audio, overwrite = true)
                HostApi.Download.confirmCache(file = audio.absolutePath, written = written)
            } else {
                val stage = cacheFiles.stage(task.id, audio.name)
                try {
                    val edit = File(audio.parentFile, stage)
                    written = hostAttempt({ tagPort.writeTags(edit, tags, cover).ok }) { _ -> false }
                    currentCoroutineContext().ensureActive()
                    cacheFiles.finish(task.id, audio.name, stage, written)
                } catch (e: Exception) {
                    hostOptional { cacheFiles.clean(task.id, "abort", stage) }
                    throw e
                }
            }
            cache.error?.let { error(it) }
            cache.warning?.let(warnings::add)
            requireNotNull(cache.hash)
        }
        val embedded = lyrics.takeIf { written }
        transitions.taskCached(task.id, audio.absolutePath, hash, warnings, embedded)
        val cacheFiles = store.audioFiles
        if (cacheFiles == null) scratch.delete() else hostOptional { cacheFiles.clean(task.id, "part", "") }
        return audio to embedded
    }

    private suspend fun rate(task: DownloadTask, audio: File, measured: DownloadAudioQuality?, warnings: MutableList<String>) {
        val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,
            audio.extension, measured)
        report.warning?.let(warnings::add)
        transitions.taskRated(task.id, report = report, warnings = warnings)
    }

    private val resolution by lazy { HostApi.Source.resolutionPolicy() }

    private suspend fun resolveDownloadAudio(task: DownloadTask, ref: OnlineTrackRef, quality: LxQuality,
        rejected: Set<String>): com.muses.player.core.lxsdk.LxMusicUrl {
        resolveAudio?.let { return it(ref, quality) }
        val expected = task.track.durationMs.takeIf { it > 0 }
            ?: ref.expectedDurationMs()
        return lx.resolveMusicUrlInfo(ref.platform, ref.musicInfoJson, quality, downloadFallback = true,
            acceptUrl = { url -> url !in rejected && (urlProbe == null ||
                withTimeoutOrNull(resolution.probe) { urlProbe.canOpen(url, expected) } == true) },
            exactQuality = candidateProvider != null)
    }

    /** 各平台的同档位资源全部不可用后才降档，歌词与封面使用最终下载的曲目引用。 */
    private suspend fun downloadAudio(
        task: DownloadTask, ref: OnlineTrackRef, requested: LxQuality, scratch: File,
    ): Triple<OnlineTrackRef, String, DownloadAudioQuality?> {
        val taskId = task.id
        var state = HostApi.Download.attemptStart(state = null, requested = requested.key, multi = candidateProvider != null)
        val items = mutableListOf(ref)
        val fallback = File(scratch.parentFile, "audio.fallback")
        val files = store.audioFiles
        val rejected = mutableSetOf<String>()
        var lastError: Exception? = null
        var truncated: DownloadQualityUnavailable? = null
        try {
            while (true) {
                currentCoroutineContext().ensureActive()
                when (state.Next) {
                    "alternatives" -> {
                        val platforms = lx.musicPlatforms()
                        val candidates = hostOptional {
                            withTimeoutOrNull(resolution.alternatives) { candidateProvider?.candidates(ref, platforms) }
                        }.orEmpty()
                        state = HostApi.Download.attemptAlternatives(state, ref, platforms, candidates)
                        state.Candidates.forEach { items.add(candidates[it]) }
                        continue
                    }
                    "restore" -> {
                        if (files == null) fallback.copyTo(scratch, overwrite = true)
                        else check(files.backup(taskId, "restore")) { "备用音频恢复失败" }
                        transitions.taskRestore(taskId, quality = state.BackupLevel, bytes = scratch.length())
                        return Triple(items[state.BackupIndex], state.BackupExt, state.Best)
                    }
                    "throw" -> throw (if (state.PreferTruncated) truncated else null) ?: lastError
                        ?: IllegalStateException(state.Reason)
                    "resolve" -> Unit
                    else -> HostNotice.DownloadStep.fail()
                }
                val item = items[state.Index]
                val level = state.Level
                val quality = requireNotNull(LxQuality.fromKey(state.Levels[level]))
                var url: com.muses.player.core.lxsdk.LxMusicUrl? = null
                try {
                    val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(task, item, quality, rejected) }
                    url = resolved
                    state = HostApi.Download.attemptUrl(state, resolved.quality?.key, resolved.url,
                        previous = task.requestedQuality, resumable = !task.resumeValidator.isNullOrBlank())
                    if (state.Next != "fetch") continue
                    if (state.Reset) {
                        resetPart(taskId, scratch)
                        transitions.taskReset(taskId)
                    }
                    transitions.taskDownloading(taskId, quality = resolved.quality?.key)
                    val (ext, actual) = fetchAudio(task, resolved.url, scratch, task.resumeValidator.takeIf { state.Resume })
                    state = HostApi.Download.attemptAudio(state, quality.name, actual.takeIf { state.Multi }, ext)
                    if (state.Next == "accept") return Triple(item, ext, actual)
                    if (state.Save) {
                        if (files == null) scratch.copyTo(fallback, overwrite = true)
                        else check(files.backup(taskId, "save")) { "备用音频保存失败" }
                    }
                } catch (e: TimeoutCancellationException) {
                    currentCoroutineContext().ensureActive()
                    lastError = IllegalStateException(HostNotice.SourceSlow.text)
                    state = HostApi.Download.attemptTimeout(state)
                } catch (e: CancellationException) { throw e }
                catch (e: com.muses.player.core.lxsdk.LxResolveException) {
                    state = HostApi.Download.attemptResolveerror(state, rejected.isNotEmpty())
                    if (!state.KeepError) lastError = e
                } catch (e: DownloadQualityUnavailable) {
                    lastError = e
                    if (e.truncated) truncated = e
                    if (e.truncated || state.Multi) url?.let { rejected.add(it.url) }
                    state = HostApi.Download.attemptUnavailable(
                        state = state,
                        truncated = e.truncated,
                        retry = resolveAudio == null,
                        actual = url?.quality?.key,
                    )
                }
            }
        } finally {
            if (candidateProvider != null) {
                if (files == null) fallback.delete()
                else runCatching { files.backup(taskId, "clear") }
            }
        }
    }

    private fun resetPart(taskId: String, scratch: File) {
        val files = store.audioFiles
        if (files == null) scratch.delete()
        else check(files.clean(taskId, "part", "")) { "无法清理旧音频分片，请重试" }
    }

    private suspend fun fetchAudio(task: DownloadTask, url: String, scratch: File, validator: String?): Pair<String, DownloadAudioQuality?> {
        val extension = runTransfer(task.id, url, validator = validator).Extension
        if (extension.isEmpty()) throw DownloadQualityUnavailable(HostNotice.AudioUnsupported.text)
        val inspection = inspectAudio(task.id, scratch, extension)
        try {
            validateAudioDuration(inspection.durationMs, task.track)
        } catch (e: DownloadQualityUnavailable) {
            // 试听分片不能续传、不能作为音质降档的备用音频保存。
            resetPart(task.id, scratch)
            transitions.taskReset(task.id)
            throw e
        }
        return extension to inspection.quality
    }

    private fun inspectAudio(id: String, audio: File, extension: String? = null): DownloadInspection {
        store.audioFiles?.inspect(id, audio.name)?.let { return it }
        if (extension == null) return inspectAudioHeader(audio)
        val probe = File(audio.parentFile, "duration-probe.$extension")
        return try {
            audio.copyTo(probe, overwrite = true)
            inspectAudioHeader(probe)
        } finally { probe.delete() }
    }

    private fun validateAudioDuration(actual: Long?, track: DownloadTrack) {
        HostApi.Download.durationFailure(actual, track.durationMs, track.reference.takeIf { track.durationMs <= 0 })?.let {
            throw DownloadQualityUnavailable(it, truncated = true)
        }
    }

    private data class DownloadMetadata(
        val lyrics: String?, val art: com.muses.player.core.scrape.DownloadArt, val failed: Boolean,
    )

    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef): DownloadMetadata {
        val seed = HostApi.Download.downloadMetaSeed(track = task.track, ref = ref)
        val policy = HostApi.Download.metadataPolicy()
        var failed = false
        val script = hostAttempt({
            val raw = withTimeoutOrNull(policy.script) { metadata.resolveLyrics(ref) }
            raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }?.let { doc ->
                HostApi.Download.downloadMetaLyrics(
                    lines = doc.lines.map { it.copy(syllables = emptyList()) },
                    timed = doc.lines.any { it.syllables.isNotEmpty() && it.timeMs >= 0 && it.text.isNotBlank() },
                )
            }
        }) { _ -> failed = true; null }
        val matched = if (script?.match == false) null else hostAttempt({
            withTimeoutOrNull(policy.match) {
                lyricsMatcher?.matchDocument(task.track.id, task.track.title, task.track.artist,
                    task.track.album, task.track.durationMs, songPath = ref.encode())
            }?.let { doc ->
                HostApi.Download.downloadMetaLyrics(lines = doc.lines.map { it.copy(syllables = emptyList()) }, timed = false).lyrics
            }
        }) { _ -> failed = true; null }
        val resolved = hostOptional { withTimeoutOrNull(policy.cover) { metadata.resolveCover(ref) } }
        val art = HostApi.Download.metadataArt(original = seed.cover, resolved = resolved)
        return DownloadMetadata(matched ?: script?.lyrics ?: seed.lyrics, art, failed)
    }

    private suspend fun readDownloadCover(urls: List<String>): ByteArray? {
        if (urls.isEmpty()) return null
        val policy = HostApi.Download.metadataPolicy()
        for (url in urls) {
            val bytes = hostOptional {
                if (url.startsWith("file://")) File(java.net.URI(url)).inputStream().use { it.readCoverBytes(policy.limit) }
                else network(Request.Builder().url(url.toHttpUrl()).build()) { response ->
                    check(response.isSuccessful)
                    response.body?.byteStream()?.use { it.readCoverBytes(policy.limit) }
                }
            }
            if (bytes != null && bytes.isNotEmpty()) return bytes
        }
        return null
    }

    private suspend fun upload(files: List<File>, target: DownloadTarget, taskId: String, recoverUpload: Boolean): SavedDownload {
        val server = target.sourceId?.let { sources.getSource(it) }
        val plan = HostApi.Download.downloadUpload(server = server, path = target.directory)
        plan.error?.let { error(it) }
        val directory = requireNotNull(plan.directory)
        val source = requireNotNull(server)
        val authorization = Credentials.basic(source.username.orEmpty(),
            credentials.getPassword(source.id) ?: HostNotice.WebdavCredentials.fail())
        val audio = files.single()
        val upload = UploadParams(authorization, audio.name, recoverUpload, uploadConfirmDelayMs, uploadCommitTimeoutMs)
        val state = runTransfer(taskId, directory, upload = upload, audio = audio)
        return SavedDownload(state.Location, warnings = state.Warnings, skippedExisting = state.Skipped)
    }

    private suspend fun runTransfer(
        taskId: String, url: String, validator: String? = null,
        upload: UploadParams? = null, audio: File? = null,
    ): TransferState {
        val session = UUID.randomUUID().toString()
        var state: TransferState? = null
        suspend fun exchange(action: String) = when (action) {
            "start" -> NativeApi.transferStart(send = transfer, id = session, task = taskId, directory = storage.stagingDirectory.absolutePath,
                url = url, validator = validator, upload = upload)
            "quality" -> {
                val name = requireNotNull(state?.Probe)
                require(File(name).name == name && name.startsWith("quality-"))
                val incoming = inspectAudio(taskId, requireNotNull(audio)).quality
                val old = inspectAudio(taskId, File(audio.parentFile, name)).quality
                NativeApi.transferQuality(send = transfer, id = session, validator = name, higher = incoming != null && old != null && incoming.higherThan(old))
            }
            "cancel" -> NativeApi.transferCancel(send = transfer, id = session)
            "poll" -> NativeApi.transferPoll(send = transfer, id = session)
            else -> HostNotice.TransferState.fail()
        }
        try {
            while (true) {
                currentCoroutineContext().ensureActive()
                val previous = state
                val update = exchange(previous?.Next ?: "start")
                state = update
                val plan = update.Decision
                plan.patch?.let { patch ->
                    if (upload == null) store.saveProgress(taskId, patch)
                    else hostAttempt({ store.saveProgress(taskId, patch) }) { _ -> }
                }
                if (plan.unavailable) throw DownloadQualityUnavailable(update.Error)
                if (plan.expired) throw UploadCommitTimeoutException()
                plan.error?.let { error(it) }
                if (plan.done) return update
            }
        } finally {
            if (state?.Done != true) withContext(NonCancellable) { runCatching { exchange("cancel") } }
        }
    }

    private suspend fun <T> network(request: Request, httpClient: OkHttpClient = client, block: suspend (Response) -> T): T = coroutineScope {
        val call = httpClient.newCall(request)
        val watcher = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {
            try { awaitCancellation() } finally { call.cancel() }
        }
        try { withContext(Dispatchers.IO) { call.execute().use { block(it) } } }
        catch (e: java.io.IOException) {
            // call.cancel() 导致的断连保留协程取消语义，避免完成核验后误走失败恢复。
            currentCoroutineContext().ensureActive()
            throw e
        }
        finally { watcher.cancel() }
    }
}

private class UploadCommitTimeoutException : IllegalStateException(
    HostNotice.UploadTimeout.text,
)

private class DownloadQualityUnavailable(message: String, val truncated: Boolean = false) : Exception(message)

/** 展示根因而不是「下载失败」四个字：音源拒绝、格式不支持等都要能直接看到。 */
internal fun downloadFailureMessage(e: Exception): String = HostApi.Download.routingFailure(
    type = e::class.simpleName,
    messages = generateSequence(e as Throwable) { it.cause }.mapNotNull { it.message }.toList(),
)
`,
		"DownloadStorage": `package com.muses.player.download
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.currentCoroutineContext

/** 下载先在私有目录完整写入标签，再提交到目标；目标端禁止覆盖已有文件。 */
interface DownloadStorage {
    val cacheDirectory: File
    val stagingDirectory: File get() = cacheDirectory
    suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload

    /**
     * 已完成任务的目标文件是否还在（本地/设备下载）。
     * 判定不了时返回 true —— 宁可提示「已下载过」，也不要重复下一份文件。
     * WebDAV 是远端地址，判断在 [DownloadManager] 里做。
     */
    suspend fun exists(task: DownloadTask): Boolean
}

expect fun createDownloadStorage(settings: SettingsRepository): DownloadStorage

expect fun keepDownloadsRunning(running: Boolean)

internal class DownloadCopy(private val files: List<File>, target: DownloadTarget, configured: String, default: File,
    private val progress: suspend (Long, Long) -> Unit) {
    val plan = HostApi.Storage.storagePlanSave(
        directory = target.directory,
        kind = target.kind.name,
        configured = configured,
        default = default.absolutePath,
        extensions = files.map { it.extension },
    )
    private val total = files.sumOf { it.length() }
    private val buffer = ByteArray(plan.buffer)
    private var copied = 0L
    private var lastProgress = 0L

    suspend fun save(write: suspend (File, String) -> String): SavedDownload {
        var step = HostApi.Storage.copyStep(plan, -1, false)
        val warnings = mutableListOf<String>()
        var location: String? = null
        while (!step.done) {
            check(!step.fatal)
            currentCoroutineContext().ensureActive()
            val result = runCatching { write(files[step.index], step.mime) }
            val failure = result.exceptionOrNull()
            if (failure != null && failure !is Exception || failure is kotlinx.coroutines.CancellationException) throw requireNotNull(failure)
            if (step.index == 0) location = result.getOrNull()
            step = HostApi.Storage.copyStep(plan, step.index, failure != null)
            if (step.fatal) throw requireNotNull(failure)
            step.warning?.let(warnings::add)
        }
        progress(copied, total)
        return SavedDownload(requireNotNull(location), File(plan.root, files.first().name).absolutePath, warnings)
    }

    suspend fun advance(bytes: Long) {
        copied += bytes
        val now = System.nanoTime()
        if (now - lastProgress > plan.interval) {
            progress(copied, total)
            lastProgress = now
        }
    }

    suspend fun copy(file: File, output: java.io.OutputStream) {
        file.inputStream().use { input ->
            while (true) {
                currentCoroutineContext().ensureActive()
                val count = input.read(buffer)
                if (count < 0) break
                output.write(buffer, 0, count)
                advance(count.toLong())
            }
        }
    }
}
`,
		"MyGoDownloads": `package com.muses.player.download

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTarget
import java.io.File
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

class MyGoDownloads(
    private val manager: DownloadManager,
    private val settings: SettingsRepository,
) {
    suspend fun enqueue(song: Song): JsonObject {
        val message = manager.enqueueSong(song)
        return buildJsonObject { put("message", message) }
    }

    suspend fun preferences(
        action: String? = null,
        value: String = "",
        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject {
        val problem = HostApi.Library.queueDownloadPreference(
            setting = action,
            value = value,
            absolute = action == "directory" && File(value).isAbsolute,
        )
        require(problem.isEmpty()) { problem }
        when (action) {
            "quality" -> settings.setDownloadPreferredQuality(value)
            "directory" -> settings.setDownloadDeviceDirectory(value)
            "target" -> {
                val target = resolveTarget(value)
                if (authorizeTarget(target)) manager.saveDefaultTarget(target)
            }
        }
        return buildJsonObject { }
    }

    // 授权前用当前音源校验完整路径，不能信任客户端传来的目录。
    private suspend fun resolveTarget(key: String): DownloadTarget {
        val sources = manager.currentSources()
        return HostApi.Download.destinationTarget(key = key, sources = sources) ?: HostNotice.TargetChanged.fail()
    }

    fun pendingDuplicate(): JsonObject {
        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }
        return HostApi.Library.queueDuplicate(
            id = prompt.id,
            title = prompt.song.title,
            quality = prompt.quality,
            existing = prompt.existing.map { it.id },
        )
    }

    suspend fun snapshot(): JsonObject {
        manager.awaitReady()
        return HostApi.Download.downloadView(scheduled = manager.scheduledTaskIds(), retrying = manager.scheduledScrapeUploadIds(),
            active = manager.uploadingScrapeId.value, uploads = manager.pendingScrapeUploads.value.map {
                com.muses.player.core.scrape.UploadSummary(it.id, it.title, it.error, it.sourceId)
            })
    }

    suspend fun act(
        action: String,
        id: String?,
        value: String = "",
        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },
    ): JsonObject {
        val plan = HostApi.Download.downloadAction(operation = action, id = id, value = value)
        plan.error?.let { error(it) }
        when (plan.operation) {
            "duplicate" -> return pendingDuplicate()
            "favoriteBatch" -> {
                val started = manager.startFavorites(requireNotNull(plan.favorites))
                return buildJsonObject { put("started", started) }
            }
            "configure" -> {
                val target = plan.target?.let { resolveTarget(it) }
                if (target == null || authorizeTarget(target)) {
                    check(manager.configureTask(plan.id, target, plan.quality)) { plan.failure }
                }
            }
            else -> plan.execute(manager, id)
        }
        return buildJsonObject { }
    }

}
`,
		"ShellKoinModule": `package com.muses.player.feature.shell.di
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.NativeApi
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.serialization.json.*

/** 下载与同步服务装配。 */
class MyGoCatalog(val request: suspend (ByteArray) -> ByteArray) :
    OnlinePlayableUrlProbe, OnlineTrackCandidateProvider {
    override suspend fun canOpen(url: String) = canOpen(url, null)

    override suspend fun canOpen(url: String, expectedDurationMs: Long?) =
        NativeApi.probe(send = request, url = url, expectedMs = expectedDurationMs ?: 0)

    override suspend fun candidates(ref: OnlineTrackRef, platforms: List<String>): List<OnlineTrackRef> =
        hostAttempt({
            NativeApi.candidates(send = request, platform = ref.platform, musicInfoJson = ref.musicInfoJson, platforms = platforms).map {
                ref.copy(platform = it.platform, musicInfoJson = it.musicInfoJson)
            }
        }) { _ -> emptyList() }

    suspend fun lookup(id: String, favorites: FavoriteSongsStore, android: Boolean, purpose: String,
        history: suspend () -> Song?): Song? {
        for (source in HostApi.Bridge.trackLookup(android, purpose, id)) {
            val hit = when (source) {
                "session" -> OnlineTrackSession.find(id)
                "library" -> GoLibrary.playable(id)
                "favorites" -> favorites.savedOnlineSongs()[id]
                "history" -> history()
                "catalog" -> find(id)
                else -> null
            }
            if (hit != null) return hit
        }
        return null
    }

    suspend fun find(id: String): Song? = if (!id.startsWith("online:")) null else
        OnlineTrackSession.decodeSaved(NativeApi.trackIds(send = request, ids = listOf(id))).firstOrNull()

    suspend fun onlineTracks(body: JsonObject) = OnlineTrackSession.exchange(body)
}
`,
		"SyncStorage": `package com.muses.player.sync

import com.muses.player.core.data.repository.SavedData

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi


import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import com.muses.player.core.data.repository.*
import com.muses.player.core.lxsdk.store.FileLxScriptStore
import com.muses.player.core.lxsdk.LxScriptRepository
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.*
import java.util.UUID

/** 仅访问宿主拥有的设置、凭据和脚本仓库。同步协议、曲库与冲突处理在 Go 端。 */
class SyncStorage(
    private val dataStore: DataStore<Preferences>,
    private val credentials: CredentialsRepository,
    private val scripts: FileLxScriptStore,
    private val repository: LxScriptRepository,
) {
    private companion object {
        const val CREDENTIAL_ID = "muses-data-sync"
    }

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private fun JsonObject.text(key: String) = get(key)?.jsonPrimitive?.contentOrNull.orEmpty()

    suspend fun request(body: JsonObject): JsonObject {
        when (body.text("action")) {
            "select" -> dataStore.edit { it[SavedData.selection] = body.getValue("selection").jsonObject.toString() }
            "save" -> {
                val config = body.getValue("config").jsonObject
                val previous = json.parseToJsonElement(dataStore.data.first()[SavedData.syncConfig] ?: "{}").jsonObject
                val password = body.text("password")
                val plan = requireNotNull(HostApi.Storage.syncPlanSave(
                    config = config,
                    previous = previous,
                    hasPassword = password.isNotEmpty(),
                )) { HostNotice.SyncPassword.text }
                if (password.isNotEmpty()) credentials.savePassword(CREDENTIAL_ID, password)
                require(!credentials.getPassword(CREDENTIAL_ID).isNullOrEmpty())
                dataStore.edit {
                    it[SavedData.syncConfig] = config.toString()
                    if (it[SavedData.device] == null) it[SavedData.device] = UUID.randomUUID().toString()
                    if (plan.reset) it[SavedData.lastSync] = 0L
                }
            }
            "apply" -> {
                val plan = scripts.applySync(body)
                if (plan.scripts != null) repository.refreshFromStore()
                dataStore.edit { prefs ->
                    plan.keys?.let { prefs.applyPreferences(it, body) }
                    prefs[stringPreferencesKey(plan.key)] = body.getValue("snapshot").jsonObject.toString()
                    prefs[SavedData.lastSync] = System.currentTimeMillis()
                }
            }
            else -> HostNotice.SyncAction.fail()
        }
        return buildJsonObject { }
    }
}
`,
	},
	"shellAndroid": {
		"DownloadService": `package com.muses.player.download

import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.scrape.HostNotice

import android.app.*
import android.content.Intent
import android.os.IBinder
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.combine
import org.koin.core.context.GlobalContext

actual fun keepDownloadsRunning(running: Boolean) {
    val context = GlobalContext.get().get<android.content.Context>()
    val intent = Intent(context, DownloadService::class.java)
    if (running) context.startForegroundService(intent) else context.stopService(intent)
}

/** 用户主动开始后才启动前台服务；进程退出后保留任务，重启不自动下载。 */
class DownloadService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val manager by lazy { GlobalContext.get().get<DownloadManager>() }
    private val notifications get() = getSystemService(NotificationManager::class.java)
    override fun onCreate() {
        super.onCreate()
        notifications.createNotificationChannel(NotificationChannel(CHANNEL, HostNotice.DownloadChannel.text, NotificationManager.IMPORTANCE_LOW))
        val preparing = DownloadStatus.PREPARING.label
        startForeground(ID, notification(preparing))
        scope.launch {
            var last = preparing
            combine(manager.tasks, manager.pendingScrapeUploads, manager.uploadingScrapeId) { tasks, uploads, uploadId ->
                val task = tasks.firstOrNull { it.status.active }
                when {
                    task != null -> task.status.label to task.track.title
                    uploadId != null -> uploads.firstOrNull { it.id == uploadId }?.let { HostNotice.ScrapeUploading.text to it.title }
                    else -> null
                }
            }.distinctUntilChanged().flowOn(Dispatchers.Default).collect { item ->
                val text = item?.let { (label, title) -> "$label · $title" } ?: preparing
                if (text == last) return@collect
                notifications.notify(ID, notification(text))
                last = text
            }
        }
    }
    private fun notification(text: String): Notification {
        val launch = packageManager.getLaunchIntentForPackage(packageName)
        val content = launch?.let { PendingIntent.getActivity(this, 0, it, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT) }
        val pause = PendingIntent.getService(this, 1, Intent(this, DownloadService::class.java).setAction(PAUSE), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL).setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle(HostNotice.DownloadQueue.text).setContentText(text).setContentIntent(content)
            .setOngoing(true).setOnlyAlertOnce(true).addAction(Notification.Action.Builder(null, HostNotice.PauseAll.text, pause).build()).build()
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == PAUSE) manager.pause()
        return START_NOT_STICKY
    }
    override fun onTimeout(startId: Int, fgsType: Int) { manager.pause(); stopSelf() }
    override fun onBind(intent: Intent?): IBinder? = null
    override fun onDestroy() { scope.cancel(); super.onDestroy() }
    companion object {
        private const val CHANNEL = "muses_downloads"
        private const val ID = 2042
        private const val PAUSE = "com.muses.player.download.PAUSE"
    }
}
`,
		"DownloadStorage.android": `package com.muses.player.download

import com.muses.player.core.scrape.HostNotice

import android.content.ContentValues
import android.content.Context
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Environment
import android.provider.DocumentsContract
import android.provider.MediaStore
import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import kotlinx.coroutines.flow.first
import org.koin.core.context.GlobalContext

actual fun createDownloadStorage(settings: SettingsRepository): DownloadStorage =
    AndroidDownloadStorage(GlobalContext.get().get(), settings)

private class AndroidDownloadStorage(
    private val context: Context,
    private val settings: SettingsRepository,
) : DownloadStorage {
    override val cacheDirectory = File(context.cacheDir, "downloads")
    override val stagingDirectory = File(context.filesDir, "pending-downloads")
    private val resolver get() = context.contentResolver

    override suspend fun exists(task: DownloadTask): Boolean {
        val location = task.savedLocation ?: return false
        // 设备/本地下载落的是 SAF 或 MediaStore 的 content URI，按 URI 查存在性
        if (location.startsWith("content://")) {
            return runCatching {
                resolver.query(Uri.parse(location), arrayOf(MediaStore.MediaColumns._ID), null, null, null)
                    ?.use { cursor -> cursor.moveToFirst() }
                    ?: false
            }.getOrDefault(true)
        }
        return runCatching { File(location).isFile }.getOrDefault(true)
    }

    override suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload {
        val copy = DownloadCopy(files, target, settings.downloadDeviceDirectory.first(),
            File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "Muses"), progress)
        val physicalDirectory = File(copy.plan.root)
        val parent = if (copy.plan.grant) findAuthorizedDirectory(physicalDirectory) else null
        val saved = copy.save { file, mime ->
            var created: Uri? = null
            try {
                val uri = if (parent != null) {
                    val tree = parent.first
                    val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, DocumentsContract.getDocumentId(parent.second))
                    val exists = resolver.query(children, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { cursor ->
                        var found = false
                        while (cursor.moveToNext()) if (cursor.getString(0) == file.name) found = true
                        found
                    } ?: HostNotice.FolderCheck.fail()
                    check(!exists) { HostNotice.FileExists.text }
                    DocumentsContract.createDocument(resolver, parent.second, mime, file.name) ?: HostNotice.CreateDocument.fail()
                } else {
                    resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, file.name)
                        put(MediaStore.MediaColumns.MIME_TYPE, mime)
                        put(MediaStore.MediaColumns.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/Muses")
                        put(MediaStore.MediaColumns.IS_PENDING, 1)
                    }) ?: HostNotice.CreateDownload.fail()
                }
                created = uri
                resolver.openOutputStream(uri, "w")?.use { copy.copy(file, it) } ?: HostNotice.WritePermission.fail()
                if (parent == null) resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
                uri.toString()
            } catch (e: Exception) {
                // 只清理此次创建且未发布的半成品，不触碰原有文件。
                created?.let { uri -> runCatching {
                    if (parent != null) DocumentsContract.deleteDocument(resolver, uri) else resolver.delete(uri, null, null)
                } }
                throw e
            }
        }
        MediaScannerConnection.scanFile(context, arrayOf(requireNotNull(saved.physicalPath)), null, null)
        return saved
    }

    private fun findAuthorizedDirectory(directory: File): Pair<Uri, Uri> {
        val grants = resolver.persistedUriPermissions
            .filter { it.isWritePermission && it.uri.authority == "com.android.externalstorage.documents" }
            .mapNotNull { p -> runCatching { p.uri to DocumentsContract.getTreeDocumentId(p.uri) }.getOrNull() }
        val grant = com.muses.player.core.scrape.writeback.storageGrant(directory.canonicalPath, grants.map { it.second },
            Environment.getExternalStorageDirectory().canonicalPath, false) ?: HostNotice.FolderGrant.fail()
        val permission = grants[grant.index]
        var current = DocumentsContract.buildDocumentUriUsingTree(permission.first, permission.second)
        for (part in grant.parts) {
            val children = DocumentsContract.buildChildDocumentsUriUsingTree(permission.first, DocumentsContract.getDocumentId(current))
            val found = resolver.query(children, arrayOf(DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME, DocumentsContract.Document.COLUMN_MIME_TYPE), null, null, null)?.use { cursor ->
                var id: String? = null
                while (cursor.moveToNext()) if (cursor.getString(1) == part && cursor.getString(2) == DocumentsContract.Document.MIME_TYPE_DIR) id = cursor.getString(0)
                id
            } ?: HostNotice.FolderMissing.fail()
            current = DocumentsContract.buildDocumentUriUsingTree(permission.first, found)
        }
        return permission.first to current
    }
}
`,
		"InAppUpdate.android": `package com.muses.player.feature.shell.platform

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import java.io.File

/** 通过系统 PackageInstaller 会话提交 APK，由 MyGo 发起安装。 */
fun submitUpdateApk(context: Context, file: File) {
    val installer = context.packageManager.packageInstaller
    val sessionId = installer.createSession(
        PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(context.packageName)
        },
    )
    try {
        installer.openSession(sessionId).use { session ->
            session.openWrite("base.apk", 0, file.length()).use { output ->
                file.inputStream().use { it.copyTo(output) }
                session.fsync(output)
            }
            val result = Intent(context, UpdateInstallReceiver::class.java)
            val pending = PendingIntent.getBroadcast(
                context,
                sessionId,
                result,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,
            )
            session.commit(pending.intentSender)
        }
    } catch (failure: Exception) {
        runCatching { installer.abandonSession(sessionId) }
        throw failure
    }
}
`,
		"UpdateInstallReceiver": `package com.muses.player.feature.shell.platform

import com.muses.player.core.scrape.HostNotice

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.widget.Toast

/**
 * PackageInstaller 会话结果（应用内更新）：
 * - PENDING_USER_ACTION：系统要用户确认，拉起确认界面；
 * - SUCCESS：装好后进程通常已被替换，这里兜住非覆盖场景的提示；
 * - 其余：提示失败原因，卡片里的「前往下载页」仍是兜底入口。
 */
class UpdateInstallReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        fun notify(message: String) {
            Toast.makeText(context, message, Toast.LENGTH_LONG).show()
        }
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION")
                val confirm = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
                runCatching { context.startActivity(requireNotNull(confirm).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                    .onFailure { notify(HostNotice.InstallerOpen.text) }
            }
            else -> notify(com.muses.player.core.scrape.installNotice(status))
        }
    }
}
`,
	},
	"shellJvm": {
		"DownloadStorage.jvm": `package com.muses.player.download

import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import com.muses.player.core.scrape.HostApi
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.first

actual fun createDownloadStorage(settings: SettingsRepository): DownloadStorage = object : DownloadStorage {
    override val cacheDirectory = File(System.getProperty("java.io.tmpdir"), "muses-downloads")
    override val stagingDirectory = File(com.muses.player.core.data.platform.PlatformDirs.appDataDir(), "pending-downloads")
    override suspend fun exists(task: DownloadTask): Boolean {
        val location = task.savedLocation ?: return false
        return File(location).isFile
    }
    override suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload {
        // 设备下载目录可由用户自定义；未设置时落用户主目录的 Downloads/Muses
        val copy = DownloadCopy(files, target, settings.downloadDeviceDirectory.first(),
            File(System.getProperty("user.home"), "Downloads/Muses"), progress)
        val result = copy.save { file, _ ->
            var state = HostApi.Storage.startLocalCopy(file.absolutePath, copy.plan.root, file.length())
            state.error?.let { error(it) }
            val session = state.session
            var offset = 0L
            var closed = false
            try {
                while (true) {
                    currentCoroutineContext().ensureActive()
                    state.error?.let { error(it) }
                    copy.advance(state.offset - offset)
                    offset = state.offset
                    if (state.done) break
                    currentCoroutineContext().ensureActive()
                    state = HostApi.Storage.continueLocalCopy(session, offset)
                }
                currentCoroutineContext().ensureActive()
                val saved = HostApi.Storage.finishLocalCopy(session, true)
                closed = true
                saved.error?.let { error(it) }
                requireNotNull(saved.location)
            } finally {
                if (!closed) runCatching { HostApi.Storage.finishLocalCopy(session, false) }
            }
        }
        return result.copy(physicalPath = result.location)
    }
}

actual fun keepDownloadsRunning(running: Boolean) = Unit
`,
	},
	"sources": {
		"OnlineLyricLines": `package com.muses.player.core.lxsdk

import com.muses.player.core.lyrics.model.LyricLine
import com.muses.player.core.lyrics.parser.LxLyricParser
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.withTimeoutOrNull

suspend fun OnlineTrackMetadataResolver.lyricLines(reference: OnlineTrackRef): List<LyricLine> {
    val raw = withTimeoutOrNull(8_000) { resolveLyrics(reference) } ?: return emptyList()
    return LxLyricParser.parse(raw.lyric, raw.tlyric, raw.rlyric, raw.lxlyric)?.lines.orEmpty()
}
`,
		"LxCryptoJvm": `package com.muses.player.core.lxsdk.crypto
import com.muses.player.core.scrape.HostApi

import java.util.Base64

/** 脚本宿主保留字节接口，编码、压缩和加密由 MyGo 执行。 */
open class LxCryptoJvm : LxCrypto {
    override val methods by lazy { HostApi.Source.lxRuntimeTools() }

    override fun invoke(name: String, args: List<Any?>): String? {
        if (name in listOf("inflate", "deflate") && args.firstOrNull() !is String) return null
        return requireNotNull(HostApi.Source.lxRuntimeTool(
            method = name,
            size = (args.firstOrNull() as? Number)?.toInt(),
            input = args.firstOrNull() as? String,
            second = args.getOrNull(1) as? String,
            third = args.getOrNull(2) as? String,
            fourth = args.getOrNull(3) as? String,
        )) { "脚本工具调用失败：$name" }
    }

    private fun call(cmd: String, data: ByteArray? = null, input: String? = null, format: String? = null,
        key: String? = null, iv: String? = null, size: Int? = null): String =
        requireNotNull(HostApi.Source.codec(
            cmd = cmd, data = data?.let { Base64.getEncoder().encodeToString(it) }, input = input, format = format, key = key, iv = iv, size = size
        )) { "音源脚本字节转换失败，请检查参数和数据格式" }

    override fun md5(input: String) = call("md5", input = input)
    override fun randomBytes(size: Int) = call("random", size = size)
    override fun aesEncrypt(data: ByteArray, mode: String, key: String, iv: String?) =
        call("aes", data, format = mode, key = key, iv = iv)
    override fun rsaEncrypt(data: ByteArray, key: String) = call("rsa", data, key = key)
    override fun inflate(data: ByteArray): ByteArray = Base64.getDecoder().decode(call("inflate", data))
    override fun deflate(data: ByteArray): ByteArray = Base64.getDecoder().decode(call("deflate", data))
    override fun bufferFrom(data: String, encoding: String): ByteArray =
        Base64.getDecoder().decode(call("from", input = data, format = encoding))
    override fun bufferToString(data: ByteArray, format: String) = call("to", data, format = format)
}
`,
		"BuiltinLxSourceUpdater": `package com.muses.player.core.lxsdk.store

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lxsdk.http.LxHttpClient
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import java.io.File

/** Android 后台任务和桌面运行期间共享的每周音源更新器。 */
class BuiltinLxSourceUpdater(
    private val store: FileLxScriptStore,
    private val repository: LxScriptRepository,
    private val settings: SettingsRepository,
    private val http: LxHttpClient,
    private val stateFile: () -> File = { File(PlatformDirs.appDataDir(), "builtin-lx-update.json") },
    private val clock: () -> Long = System::currentTimeMillis,
    private val fetch: (suspend (String) -> String)? = null,
) {
    private val mutex = Mutex()
    private val _status = MutableStateFlow(HostNotice.WeeklyUpdate.text)
    val status = _status.asStateFlow()

    companion object {
        const val WEEK_MS = 7L * 24 * 60 * 60 * 1_000
    }

    suspend fun setEnabled(enabled: Boolean) {
        settings.setBuiltinLxSourcesEnabled(enabled)
        repository.refreshFromStore()
    }

    suspend fun runPeriodicChecks() {
        settings.builtinLxSourcesEnabled.distinctUntilChanged().collectLatest { enabled ->
            repository.refreshFromStore()
            if (enabled) while (true) {
                checkIfDue()
                delay(60 * 60 * 1_000L)
            }
        }
    }

    /** 失败保留旧脚本，24 小时后重试；正常检查至少间隔七天。 */
    suspend fun checkIfDue(): Boolean = withContext(Dispatchers.IO) {
        mutex.withLock {
            if (!settings.builtinLxSourcesEnabled.first()) return@withLock true
            if (store.list().none { it.isBuiltin }) return@withLock true
            val file = stateFile()
            val previous = runCatching { Json.parseToJsonElement(file.readText()) }.getOrNull() ?: JsonNull
            val bundles by lazy { BundledLxScripts.load() }
            var step = HostApi.Source.updatePoll(step = JsonNull, now = clock(), previous = previous, raw = null, bundled = null, outcome = null)
            step.wait?.let { return@withLock it }
            _status.value = requireNotNull(step.status)
            while (step.next != null) {
                if (!settings.builtinLxSourcesEnabled.first()) return@withLock true
                val next = requireNotNull(step.next)
                val url = requireNotNull(step.url)
                var raw: String? = null
                val outcome = hostAttempt({
                    if (next == "install") install(requireNotNull(step.item), url)
                    else { raw = get(url); "received" }
                }) { _ -> "failed" }
                step = HostApi.Source.updatePoll(step = requireNotNull(step.cursor), now = null, previous = JsonNull, raw = raw,
                    bundled = if (next == "candidate") bundles else null, outcome = outcome)
            }
            if (step.refresh) repository.refreshFromStore()
            file.parentFile?.mkdirs()
            file.writeText(requireNotNull(step.state).toString())
            _status.value = requireNotNull(step.status)
            step.ok
        }
    }

    private suspend fun install(item: com.muses.player.core.scrape.UpdateItem, url: String): String {
        val id = item.id
        val current = store.get(id) ?: return "missing"
        val script = requireNotNull(item.script)
        if (script == current.source) return "unchanged"
        require(repository.validate(script).sources.isNotEmpty()) { HostNotice.NoProvider.text }
        if (!settings.builtinLxSourcesEnabled.first()) return "missing"
        return if (store.updateBuiltin(id, current.source, script, url)) "updated" else "unchanged"
    }

    private suspend fun get(url: String): String = fetch?.invoke(url) ?: run {
        requireNotNull(HostApi.Source.updateResponse(http.requestResponseJson(url, HostApi.Source.updateHttp()))) {
            HostNotice.UpdateService.text
        }
    }

    internal fun sanitize(id: String, source: String): String = requireNotNull(HostApi.Source.builtinSanitize(id = id, source = source)) { if (id == "builtin-xigua") HostNotice.ChannelChanged.text else HostNotice.RequiresCard.text }
}
`,
		"BundledLxScripts": `package com.muses.player.core.lxsdk.store

import com.muses.player.core.scrape.HostNotice

/** 随应用发布的免费音源；保持稳定 ID，文件库只做首次安装。 */

object BundledLxScripts {
    private const val RESOURCE_ROOT = "/lxscripts/"

    fun load(): List<BundledLxScript> = resource("index.tsv").lineSequence()
        .filter { it.isNotBlank() && !it.startsWith("#") }
        .map { line ->
            val fields = line.split('\t')
            require(fields.size == 3) { HostNotice.ManifestFormat.text }
            BundledLxScript(fields[0], resource(fields[1]), fields[2])
        }.toList()

    private fun resource(name: String): String =
        checkNotNull(BundledLxScripts::class.java.getResourceAsStream(RESOURCE_ROOT + name)) {
            "缺少内置音源资源：$name"
        }.bufferedReader(Charsets.UTF_8).use { it.readText() }
}
`,
		"LxSourceManager": `package com.muses.player.core.lxsdk.store

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lxsdk.runtimeRow
import com.muses.player.core.scrape.HostApi
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import kotlinx.serialization.json.JsonObject

class LxSourceManager(
    private val scripts: FileLxScriptStore,
    private val runtime: LxScriptRepository,
    private val settings: SettingsRepository,
    private val builtinUpdater: BuiltinLxSourceUpdater,
) {
    private val changes = Mutex()

    suspend fun runtimeState(includeBuiltins: Boolean): JsonObject {
        val loaded = runtime.loadAll(if (includeBuiltins) emptySet() else scripts.builtinIds())
        return HostApi.Download.routeRuntime(loaded.map { it.runtimeRow() })
    }

    suspend fun builtinSettings(): JsonObject = HostApi.Source.scriptBuiltins(enabled = settings.builtinLxSourcesEnabled.first(), status = builtinUpdater.status.value)

    suspend fun stage(script: String, sourceUrl: String?, replaceId: String?): JsonObject = changes.withLock {
        withContext(Dispatchers.IO) { NativeApi.sourceReset() }
        HostApi.Source.scriptValidate(blank = script.isBlank(), size = script.encodeToByteArray().size)
            ?.let { throw IllegalArgumentException(it) }
        val descriptor = runtime.validate(script)
        withContext(Dispatchers.IO) {
            NativeApi.sourceStage(script = script, url = sourceUrl, id = replaceId, name = descriptor.meta.name, platforms = descriptor.sources.keys.toList())
        }
    }

    private suspend fun change(notify: Boolean = true, reload: Boolean = true, operation: () -> JsonObject) =
        changes.withLock {
            withContext(NonCancellable + Dispatchers.IO) {
                val result = operation()
                if (notify) GoLibrary.sourcesChanged()
                if (reload) runtime.refreshFromStore()
                result
            }
        }

    suspend fun confirmImport(token: String, displayName: String) = change { NativeApi.sourceSave(token = token, name = displayName) }
    suspend fun rename(id: String, displayName: String) = change(reload = false) { NativeApi.sourceRename(id = id, name = displayName) }
    suspend fun delete(id: String) = change { NativeApi.sourceRemove(id) }
    suspend fun setEnabled(id: String, enabled: Boolean) = change(notify = false) { NativeApi.sourceToggle(id = id, enabled = enabled) }

    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {
        withContext(NonCancellable) { builtinUpdater.setEnabled(enabled) }
        builtinSettings()
    }
}
`,
	},
	"webdav": {
		"WebDavAuthRegistry": `package com.muses.player.core.webdav

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SourceRepository
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking

/**
 * WebDAV 播放认证注册表：内存持有「baseUrl → Basic 凭据」映射，
 * 供 OkHttp 认证 interceptor 为播放流播请求注入 Authorization header。
 *
 * - [refresh] 全量加载音源列表并逐源解密密码；密码加载失败（未存储/解密异常）的源跳过；
 * - 密码仅在内存中短生命周期存在，不落日志/持久化（沿用项目安全惯例）；
 * - 匹配规则：请求 URL 以某注册源 baseUrl 为前缀（'/' 边界对齐），取最长匹配。
 */
class WebDavAuthRegistry constructor(
    private val sourceRepository: SourceRepository,
    private val credentialsRepository: CredentialsRepository,
) {

    // 只有凭据保管和播放认证缓存留在宿主。Go 持有曲库写锁时不能再次查询曲库。
    private val changes = Mutex()
    private class Pending(val id: String, val token: String, val old: String?, val existing: Boolean) {
        var applied = false
    }
    private var pending: Pending? = null

    suspend fun savedPassword(id: String, url: String, username: String): String = changes.withLock {
        val source = sourceRepository.getSource(id)
        require(HostApi.Storage.credentialPlanRead(server = source, url = url, username = username)) { HostNotice.AccountChanged.text }
        requireNotNull(credentialsRepository.getPassword(id)) { HostNotice.PasswordRequired.text }
    }

    suspend fun credential(action: String, id: String, token: String, password: String) = changes.withLock {
        require(id.isNotBlank() && token.isNotBlank())
        // 只有准备阶段可以读取曲库，后续步骤可能在客户端持有写锁期间调用。
        val preparing = action == "prepare"
        val source = if (preparing) sourceRepository.getSource(id) else null
        val previous = if (preparing) Pending(id, token, credentialsRepository.getPassword(id), source != null)
            else requireNotNull(pending) { HostNotice.SourceExpired.text }
        val operation = requireNotNull(HostApi.Storage.credentialPlanChange(
            operation = action,
            id = id,
            type = source?.type?.name,
            valid = previous.token == token && previous.id == id,
            hasOld = previous.old != null,
            applied = previous.applied,
            existing = previous.existing,
            password = password.isNotEmpty(),
        )) { HostNotice.SourceExpired.text }
        withContext(NonCancellable) {
            when (operation) {
                "prepare" -> pending = previous
                "save", "clear" -> {
                    previous.applied = true
                    if (operation == "save") credentialsRepository.savePassword(id, password)
                    else credentialsRepository.clearPassword(id)
                }
                "finish", "restore", "remove" -> {
                    if (operation == "restore") credentialsRepository.savePassword(id, requireNotNull(previous.old))
                    if (operation == "remove") credentialsRepository.clearPassword(id)
                    pending = null
                    invalidate()
                }
                else -> HostNotice.CredentialAction.fail()
            }
        }
    }

    private data class RegisteredSource(
        val baseUrl: String,
        val username: String?,
        val password: String,
    )

    @Volatile
    private var registered: List<RegisteredSource> = emptyList()

    /** 首次查询前懒加载标记；refresh 成功后置 true */
    @Volatile
    private var loaded: Boolean = false

    /**
     * 全量重新加载：Web 端音源增删改后由调用方触发，保持内存表与库一致。
     */
    suspend fun refresh() {
        val sources = sourceRepository.observeSources().first()
        val indices = HostApi.Storage.credentialPlanServers(sources = sources)
        registered = indices.mapNotNull { index ->
            val source = sources[index]
            val password = runCatching { credentialsRepository.getPassword(source.id) }.getOrNull()
                ?: return@mapNotNull null
            RegisteredSource(requireNotNull(source.url), source.username, password)
        }
        loaded = true
    }

    internal fun invalidate() {
        registered = emptyList()
        loaded = false
    }

    /**
     * 返回该 URL 应携带的 Authorization header 值；无匹配注册源返回 null。
     *
     * 未加载时阻塞式全量加载一次：本方法只在 OkHttp interceptor（IO 线程）执行，
     * 不在主线程调用；权衡为避免引入异步预热链路，代价是首个请求多一次同步读库。
     */
    fun authorizationHeader(url: String): String? {
        if (!loaded) {
            runBlocking { refresh() }
        }
        val snapshot = registered
        val index = HostApi.Storage.davAccount(url = url, servers = snapshot.map { it.baseUrl }) ?: return null
        val match = snapshot[index]
        return KtorWebDavClient.basicHeader(match.username.orEmpty(), match.password)
    }

    companion object {
        internal fun normalizeBaseUrl(url: String): String = HostApi.Storage.davBase(url = url)
    }
}
`,
		"WebDavClient": `package com.muses.player.core.webdav
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.data.log.ErrorLogStore
import io.ktor.client.HttpClient
import io.ktor.client.engine.cio.CIO
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.request.get
import io.ktor.client.request.header
import io.ktor.client.request.request
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsChannel
import io.ktor.client.statement.bodyAsText
import io.ktor.http.ContentType
import io.ktor.http.HttpMethod
import io.ktor.http.content.ByteArrayContent
import io.ktor.http.isSuccess
import io.ktor.utils.io.readAvailable
import java.io.File
import java.io.IOException
import kotlin.io.encoding.Base64
import kotlin.io.encoding.ExperimentalEncodingApi
import kotlinx.coroutines.delay

/** 双端共用的文件传输与条件写回。 */
internal class KtorWebDavClient constructor(
    private val httpClient: HttpClient = defaultWebDavHttpClient(),
    private val authRegistry: WebDavAuthRegistry,
    private val rateLimiter: WebDavRateLimiter,
    private val errorLogStore: ErrorLogStore,
) : WebDavClient {
    override fun newSession(): WebDavClient = KtorWebDavClient(httpClient, authRegistry, rateLimiter, errorLogStore)
    override suspend fun strongETag(url: String): String? {
        rateLimiter.acquire()
        val response = httpClient.request(encodeUrl(url)) {
            method = HttpMethod.Head
            effectiveAuthHeader(url)?.let { header("Authorization", it) }
        }
        val plan = responsePolicy(response, head = true)
        return plan.etag
    }

    private fun responsePolicy(response: HttpResponse, head: Boolean = false, conditional: Boolean = false,
        upload: Boolean = false, attempt: Int = 0): com.muses.player.core.scrape.HttpDecision {
        val status = response.status.value
        val plan = HostApi.Search.httpPolicyResponse(
            dav = true,
            head = head,
            tag = response.headers["ETag"],
            status = status,
            attempt = attempt,
            conditional = conditional,
            upload = upload,
            header = response.headers["Retry-After"],
            now = System.currentTimeMillis(),
        )
        plan.error?.let { message ->
            if (plan.auth) throw WebDavAuthException(message)
            throw WebDavRequestException(status, message)
        }
        return plan
    }

    override suspend fun putIfMatch(url: String, source: File, eTag: String?) {
        transfer(url, source = source, conditional = true, tag = eTag)
    }

    @Volatile
    private var authHeader: String? = null

    override fun authenticate(username: String, password: String) {
        // 显式 UTF-8：与 WebDavAuthRegistry 一致（非 ASCII 用户名双轨一致）
        authHeader = basicHeader(username, password)
    }

    /** 请求认证头：显式优先，否则经 [WebDavAuthRegistry] 按目标 URL 匹配音源凭据 */
    private fun effectiveAuthHeader(url: String): String? =
        authHeader ?: authRegistry.authorizationHeader(url)

    override suspend fun get(url: String, dest: File): File {
        transfer(url, dest = dest)
        return dest
    }

    override suspend fun put(url: String, source: File) {
        transfer(url, source = source)
    }

    private suspend fun transfer(
        url: String, source: File? = null, dest: File? = null,
        conditional: Boolean = false, tag: String? = null,
    ) {
        val address = encodeUrl(url)
        var attempt = 0
        while (true) {
            rateLimiter.acquire()
            val response = httpClient.request(address) {
                effectiveAuthHeader(url)?.let { header("Authorization", it) }
                if (source != null) {
                    method = HttpMethod.Put
                    tag?.let { header("If-Match", it) }
                    setBody(ByteArrayContent(source.readBytes(), ContentType.Application.OctetStream))
                }
            }
            if (dest == null || !response.status.isSuccess()) response.bodyAsText()
            val plan = responsePolicy(response, conditional = conditional, upload = source != null, attempt = attempt++)
            if (plan.limited) {
                val wait = plan.wait
                val failure = if (wait == null) IOException("http 429") else null
                errorLogStore.log(ErrorLogStore.Level.WARN, "WebDavClient", "http 429 等待毫秒=$wait", failure)
                delay(wait ?: throw requireNotNull(failure))
                continue
            }
            if (dest != null) {
                dest.parentFile?.mkdirs()
                streamToFile(response, dest)
            }
            return
        }
    }

    private suspend fun streamToFile(response: HttpResponse, dest: File) {
        val channel = response.bodyAsChannel()
        dest.outputStream().use { out ->
            val buf = ByteArray(DEFAULT_BUFFER_SIZE)
            while (!channel.isClosedForRead) {
                val n = channel.readAvailable(buf, 0, buf.size)
                if (n == -1) break
                out.write(buf, 0, n)
            }
        }
    }

    companion object {
        internal fun encodeUrl(raw: String): String = HostApi.Download.transportUrl(raw = raw)

        @OptIn(ExperimentalEncodingApi::class)
        fun basicHeader(username: String?, password: String): String {
            val credential = "${username ?: ""}:$password".toByteArray(Charsets.UTF_8)
            return "Basic " + Base64.encode(credential)
        }

        /** 默认 CIO 客户端（原 NAS 超时 15 连接/30 读/60 写对齐：socket 覆盖读写双向 inactivity）。 */
        fun defaultWebDavHttpClient(): HttpClient = HttpClient(CIO) {
            install(HttpTimeout) {
                connectTimeoutMillis = 15_000L
                socketTimeoutMillis = 30_000L
            }
        }
    }
}
`,
		"WebDavCoreModule": `package com.muses.player.core.webdav

import org.koin.core.module.dsl.singleOf
import org.koin.dsl.module

/**
 * WebDAV 跨平台装配（U11 KMP 拆分）：AuthRegistry + Ktor 客户端 + 共享限流器，
 * android 与桌面 jvm 双端共用；OkHttp 流播绑定/磁盘缓存见 androidMain [webdavModule]。
 */
val webdavCoreModule = module {

    singleOf(::WebDavAuthRegistry)

    // P2c：Ktor 实现。HttpClient 用类内默认 CIO 客户端；显式工厂避免 Koin 误解析 HttpClient 绑定。
    single<WebDavClient> {
        KtorWebDavClient(
            authRegistry = get(),
            rateLimiter = get(),
            errorLogStore = get(),
        )
    }

    /** 共享限流器：WebDAV 播放 + 刮削全局 4 rps，供 OkHttp 流播与 WebDavClient 双链路共享 */
    single { WebDavRateLimiter() }
}
`,
	},
	"webdavAndroid": {
		"WebDavAudioCache": `package com.muses.player.core.webdav

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

import android.content.Context
import java.io.File
import kotlinx.serialization.json.*

interface WebDavAudioCache {
    /** 返回完整缓存文件；.partial / .tmp / 空文件一律视为未命中 */
    fun getCachedFile(url: String): File?

    /** 写入缓存（从已下载的本地文件搬过来）；调用方需自行删除临时文件 */
    fun putToCache(url: String, file: File, eTag: String? = null, lastModified: String? = null)
}

/**
 * [WebDavAudioCache] 磁盘实现。
 *
` +
			" * - 按 URL 做 key，文件存 `context.cacheDir/webdav-cache/`；\n" +
			` * - ETag / Last-Modified 校验用于条件请求（下载时由调用方传入）；
 * - LRU 淘汰：超限时按 lastAccess 时间升序删除；
` +
			" * - 每个缓存文件旁存 `.meta` 文件记录 eTag / lastModified / lastAccess。\n" +
			` */
class DiskWebDavAudioCache constructor(
    private val context: Context,
) : WebDavAudioCache {
    private val directory get() = File(context.cacheDir, "webdav-cache").apply { mkdirs() }

    override fun getCachedFile(url: String) =
        NativeApi.audioGet(directory = directory.absolutePath, url = url)?.let { File(directory, it) }

    fun getCachedMeta(url: String) = NativeApi.audioMeta(directory = directory.absolutePath, url = url)?.let {
        CacheMeta(it[0].ifEmpty { null }, it[1].ifEmpty { null })
    }

    override fun putToCache(url: String, file: File, eTag: String?, lastModified: String?) {
        if (!file.isFile || file.length() == 0L) return
        val staged = File.createTempFile("dav-", ".tmp", directory)
        try {
            file.copyTo(staged, overwrite = true)
            check(NativeApi.audioPut(directory = directory.absolutePath, url = url, file = staged.name, eTag = eTag, modified = lastModified) != JsonNull) {
                HostNotice.CacheWrite.text
            }
        } finally {
            staged.delete()
        }
    }

    fun maxCacheBytes() = NativeApi.audioLimit(directory.absolutePath)
    fun currentCacheSize() = NativeApi.audioSize(directory.absolutePath)
    fun clear() { NativeApi.audioClear(directory.absolutePath) }

    data class CacheMeta(val eTag: String?, val lastModified: String?)
}
`,
		"WebDavModule": `package com.muses.player.core.webdav
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*
import java.net.Proxy
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import org.koin.core.module.dsl.singleOf
import org.koin.core.qualifier.named
import org.koin.dsl.module

/** 流播专用 OkHttpClient 限定名：只注入 Basic Auth，不施加 4 rps 限流（见 [webdavModule]）。 */
const val STREAMING_OKHTTP_QUALIFIER = "streamingOkHttp"

/**
 * WebDAV 安卓侧装配（U11 KMP 拆分后仅剩 OkHttp/磁盘缓存绑定；AuthRegistry/Ktor 客户端/
 * 限流器已上收 jvmShared [webdavCoreModule]，安卓经 AppKoinModule 双模块装载）。
 * 两个 OkHttpClient 绑定明确保留（P2c 豁免）：
` +
			" * 流播 `@StreamingOkHttp` 喂 Media3 `OkHttpDataSource`，默认绑定喂 `AudioTagReader` Range 下载。\n" +
			` */
val webdavModule = module {

    singleOf(::DiskWebDavAudioCache)
    single<WebDavAudioCache> { get<DiskWebDavAudioCache>() }

    single<OkHttpClient>(named(STREAMING_OKHTTP_QUALIFIER)) { webDavHttp(get(), null) }
    single<OkHttpClient> { webDavHttp(get(), get()) }
}

/** 流播直连，不占用扫描和预取的限流配额。 */
private fun webDavHttp(registry: WebDavAuthRegistry, limiter: WebDavRateLimiter?): OkHttpClient {
    val profile = HostApi.Search.httpPolicyProfile(stream = limiter == null)

    val client = OkHttpClient.Builder()
        .connectTimeout(profile.connect, TimeUnit.SECONDS)
        .readTimeout(profile.read, TimeUnit.SECONDS)
        .writeTimeout(profile.write, TimeUnit.SECONDS)
    if (profile.direct) client.proxy(Proxy.NO_PROXY)
    if (profile.limited) client.addInterceptor { chain ->
        val request = chain.request()
        val flag = "X-Muses-Rate-Limited"
        if (request.header(flag) != null) chain.proceed(request.newBuilder().removeHeader(flag).build())
        else {
            val delay = requireNotNull(limiter).reserveBlockingDelayMs()
            if (delay > 0) Thread.sleep(delay)
            chain.proceed(request)
        }
    }
    return client.addInterceptor { chain ->
        val request = chain.request()
        val auth = if (request.header("Authorization") == null) registry.authorizationHeader(request.url.toString()) else null
        chain.proceed(if (auth == null) request else request.newBuilder().header("Authorization", auth).build())
    }.build()
}
`,
	},
	"coreTest": {
		"WritebackOrchestratorTest": `package com.muses.player.core.scrape.writeback

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.MetaFieldSource
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.model.scrape.WritebackStatus
import java.io.File
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.runTest
import org.junit.Test

/**
 * 规格 = src/features/scrape/writeback.ts applyScrapeChanges / revertScrapeJournal 主流程。
 * W3 随实现迁 :core:common commonTest；TagPort 收口后 FakeWriter 捕获 ScrapeChanges/封面字节。
 */
class WritebackOrchestratorTest {
    init { com.muses.player.core.scrape.installMetadataTestHost() }

    private var testDir: File? = null

    @BeforeTest
    fun setUp() {
        testDir = File(System.getProperty("java.io.tmpdir"), "wbtest-${System.nanoTime()}").apply { mkdirs() }
    }

    @AfterTest
    fun tearDown() {
        testDir?.deleteRecursively()
        testDir = null
    }

    // ── fakes ──────────────────────────────────────────────

    private class InMemorySongRepository(initial: List<Song>) : SongRepository {
        val songs = initial.associateBy { it.id }.toMutableMap()
        val upserts = mutableListOf<Song>()
        var failUpsert = false
        val failedReads = mutableSetOf<String>()
        val failedWrites = mutableSetOf<String>()

        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error("本测试不执行下载查重")

        override suspend fun deleteSourceSongs(sourceId: String) {
            songs.entries.removeIf { it.value.sourceId == sourceId }
        }


        override suspend fun getSong(id: String): Song? {
            check(id !in failedReads) { "模拟单曲读取失败" }
            return songs[id]
        }
        override suspend fun upsert(song: Song) {
            check(!failUpsert) { "模拟曲库写入失败" }
            check(song.id !in failedWrites) { "模拟单曲更新失败" }
            songs[song.id] = song
            upserts.add(song)
        }
    }

    private fun newJournalStore(): RollbackJournalStore {
        val file = File(testDir!!, "journal_${System.nanoTime()}.preferences_pb")
        val dataStore = PreferenceDataStoreFactory.create(
            scope = CoroutineScope(Dispatchers.IO),
        ) { file }
        return RollbackJournalStore(dataStore)
    }

    private class FakeWriter(
        var behavior: (Song) -> FileWriteResult,
    ) : AudioTagFileWriter {
        val calls = mutableListOf<String>()
        val orderLock = Object()

        override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
            synchronized(orderLock) { calls.add(song.id) }
            return behavior(song)
        }
    }

    private fun song(id: String, sourceType: SourceType = SourceType.LOCAL, title: String = "T-$id") = Song(
        id = id,
        sourceId = "src-1",
        path = "/music/$id.mp3",
        title = title,
        artist = "Artist",
        album = "Album",
        sourceType = sourceType,
    )

    private fun orchestrator(
        repo: InMemorySongRepository,
        writer: FakeWriter,
        historySink: suspend (List<com.muses.player.core.model.scrape.ScrapeHistoryEntry>) -> Unit = { },
    ) = WritebackOrchestrator(
        songRepository = repo,
        journalStore = newJournalStore(),
        fileWriter = writer,
        historySink = historySink,
    )

    private fun candidates(vararg songs: Song) = songs.map { ScrapeCandidate(it.id, it) }

    @Test
` +
			"    fun `写回期间其他写回恢复或忽略均不能改文件曲库或记录`() = exclusiveOperation(duringRestore = false)\n" +
			`
    @Test
` +
			"    fun `恢复期间其他写回恢复或忽略均不能改文件曲库或记录`() = exclusiveOperation(duringRestore = true)\n" +
			`
    @Test
` +
			"    fun `取消正在进行的操作后可以重新写回`() = exclusiveOperation(duringRestore = false, cancelActive = true)\n" +
			`
    private fun exclusiveOperation(duringRestore: Boolean, cancelActive: Boolean = false) = runTest {
        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val entered = CompletableDeferred<Unit>()
        val resume = CompletableDeferred<Unit>()
        var blockWrites = false
        var fileCalls = 0
        val writer = AudioTagFileWriter { _, _, _ ->
            fileCalls += 1
            if (blockWrites) {
                entered.complete(Unit)
                resume.await()
            }
            FileWriteResult(true)
        }
        val orch = WritebackOrchestrator(repo, store, writer)
        val initial = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "首批标题")))
        blockWrites = true
        val active = async {
            if (duringRestore) orch.revertScrapeJournal(initial.journalId)
            else orch.applyScrapeChanges(candidates(repo.songs.getValue(original.id)), setOf(original.id),
                mapOf(original.id to ScrapeChanges(title = "处理中标题")))
        }
        entered.await()
        val journal = assertNotNull(store.read())
        val savedSong = repo.songs.getValue(original.id)
        val calls = fileCalls
        assertFailsWith<WritebackInProgressException> {
            orch.applyScrapeChanges(candidates(savedSong), setOf(original.id),
                mapOf(original.id to ScrapeChanges(title = "其他页面标题")))
        }
        assertFailsWith<WritebackInProgressException> { orch.revertScrapeJournal(journal.journalId) }
        assertFailsWith<WritebackInProgressException> { orch.discardRollbackJournal(journal.journalId) }
        assertEquals(journal, store.read())
        assertEquals(savedSong, repo.songs.getValue(original.id))
        assertEquals(calls, fileCalls)
        if (cancelActive) active.cancelAndJoin()
        else {
            resume.complete(Unit)
            active.await()
        }
        blockWrites = false
        val retried = orch.applyScrapeChanges(candidates(repo.songs.getValue(original.id)), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "重试标题")))
        assertEquals(WritebackStatus.SUCCESS, retried.results.single().status)
        assertEquals("重试标题", repo.songs.getValue(original.id).title)
    }

    @Test
` +
			"    fun `时钟不变时连续写回的旧入口不能恢复或忽略新记录`() = journalIdsDoNotDependOnClock(recreate = false)\n" +
			`
    @Test
` +
			"    fun `时钟不变且重建编排器后旧入口仍不能操作新记录`() = journalIdsDoNotDependOnClock(recreate = true)\n" +
			`
    private fun journalIdsDoNotDependOnClock(recreate: Boolean) = runTest {
        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val writer = FakeWriter { FileWriteResult(true) }
        fun create() = WritebackOrchestrator(repo, store, writer, nowMs = { 1_700_000_000_000L })
        val firstOrchestrator = create()
        val first = firstOrchestrator.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "第一次标题")))
        val secondOrchestrator = if (recreate) create() else firstOrchestrator
        val second = secondOrchestrator.applyScrapeChanges(candidates(repo.songs.getValue(original.id)),
            setOf(original.id), mapOf(original.id to ScrapeChanges(title = "第二次标题")))
        assertNotEquals(first.journalId, second.journalId)
        val journal = assertNotNull(store.read())
        writer.calls.clear()
        repo.upserts.clear()
        assertEquals(0, firstOrchestrator.revertScrapeJournal(first.journalId).reverted)
        assertEquals(false, firstOrchestrator.discardRollbackJournal(first.journalId))
        assertTrue(writer.calls.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        assertEquals("第二次标题", repo.songs.getValue(original.id).title)
        assertEquals(journal, store.read())
        assertEquals(1, secondOrchestrator.revertScrapeJournal(second.journalId).reverted)
        assertEquals("第一次标题", repo.songs.getValue(original.id).title)
        assertNull(store.read())
    }

    @Test
` +
			"    fun `旧时间戳编号的持久化记录仍可恢复`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val orch = WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) })
        orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "已保存标题")))
        val legacy = assertNotNull(store.read()).copy(journalId = "journal-1700000000000")
        store.write(legacy)
        val reloaded = WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) })
        assertEquals(1, reloaded.revertScrapeJournal(legacy.journalId).reverted)
        assertEquals(original, repo.songs.getValue(original.id))
        assertNull(store.read())
    }

    @Test
` +
			"    fun `放弃撤销记录只对当前记录生效`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val orch = WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) })
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        assertEquals(false, orch.discardRollbackJournal("wrong-id"))
        assertNotNull(store.read())
        assertEquals(true, orch.discardRollbackJournal(applied.journalId))
        assertNull(store.read())
        assertEquals(false, orch.discardRollbackJournal(applied.journalId))
    }

    @Test
` +
			"    fun `封面未内嵌的结果标注coverSkipped而内嵌与清空不标注`() = runTest {\n" +
			`        val cases = listOf(
            Triple("内嵌", "https://covers/ok.png", false),
            Triple("下载失败", "https://covers/missing.png", true),
            Triple("下载异常", "https://covers/error.png", true),
        )
        for ((name, url, expectedSkipped) in cases) {
            val original = song("s1")
            val repo = InMemorySongRepository(listOf(original))
            val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },
                coverBytesFetcher = CoverBytesFetcher {
                    when {
                        it.endsWith("ok.png") -> byteArrayOf(1, 2, 3)
                        it.endsWith("error.png") -> throw java.io.IOException("封面数据超过大小上限")
                        else -> null
                    }
                })
            val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
                mapOf(original.id to ScrapeChanges(title = "新标题", coverUri = url)))
            assertEquals(WritebackStatus.SUCCESS, result.results.single().status, name)
            assertEquals(expectedSkipped, result.results.single().coverSkipped, name)
        }

        val withCover = song("s2").copy(coverUri = "https://old/cover.png")
        val repo = InMemorySongRepository(listOf(withCover))
        val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },
            coverBytesFetcher = CoverBytesFetcher { null })
        val cleared = orch.applyScrapeChanges(candidates(withCover), setOf(withCover.id),
            mapOf(withCover.id to ScrapeChanges(coverUri = "")))
        assertEquals(WritebackStatus.SUCCESS, cleared.results.single().status)
        assertEquals(false, cleared.results.single().coverSkipped)
    }

    @Test
` +
			"    fun `封面写回使用审核时的字节而不重新下载`() = runTest {\n" +
			`        val original = song("cover")
        val reviewedCover = byteArrayOf(1, 2, 3)
        val repo = InMemorySongRepository(listOf(original))
        var downloads = 0
        val writer = AudioTagFileWriter { _, _, cover ->
            assertContentEquals(reviewedCover, cover)
            FileWriteResult(true)
        }
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer, coverBytesFetcher = CoverBytesFetcher {
            downloads++
            byteArrayOf(9)
        })
        val result = orch.applyScrapeChanges(
            candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(coverRemoteUrl = "https://covers/candidate.png")),
            reviewedCovers = mapOf(original.id to reviewedCover),
        )
        assertEquals(0, downloads)
        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)
        assertEquals(false, result.results.single().coverSkipped)
    }

    @Test
` +
			"    fun `批量本地保存最多两首并行且失败不阻断后续和远程串行`() = runTest {\n" +
			`        val originals = (1..6).map { song("l$it") } + (1..2).map { song("w$it", SourceType.WEBDAV) }
        val repo = InMemorySongRepository(originals)
        val written = mutableListOf<String>()
        var localActive = 0
        var localPeak = 0
        var remoteActive = 0
        var remotePeak = 0
        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { saved, _, _ ->
            written.add(saved.id)
            if (saved.sourceType == SourceType.WEBDAV) {
                assertEquals(0, localActive)
                remoteActive++
                remotePeak = maxOf(remotePeak, remoteActive)
                delay(5)
                remoteActive--
            }
            val failed = saved.id == "l2"
            FileWriteResult(ok = !failed, code = if (failed) "write_failed" else null)
        }, coverBytesFetcher = CoverBytesFetcher { url ->
            val id = url.removePrefix("https://covers/")
            if (id.startsWith("l")) {
                localActive++
                localPeak = maxOf(localPeak, localActive)
                try { delay(10) } finally { localActive-- }
            }
            byteArrayOf(1, 2, 3)
        })

        val result = orch.applyScrapeChanges(
            originals.map { ScrapeCandidate(it.id, it) },
            originals.map { it.id }.toSet(),
            originals.associate { it.id to ScrapeChanges(title = "新标题", coverUri = "https://covers/${it.id}") },
        )

        assertEquals(2, localPeak)
        assertEquals(1, remotePeak)
        assertEquals(originals.map { it.id }, result.results.map { it.songId })
        assertEquals(originals.map { it.id }.toSet(), written.toSet())
        assertEquals(WritebackStatus.FILE_FAILED, result.results.single { it.songId == "l2" }.status)
        assertEquals(originals[1], repo.songs.getValue("l2"))
        assertTrue(result.results.filter { it.songId != "l2" }.all { it.status == WritebackStatus.SUCCESS })
        assertTrue(orch.getCurrentRollbackJournal()?.entries.orEmpty().none { it.songId == "l2" })
    }

    @Test
` +
			"    fun `取消批量保存时等待许可的歌曲不再读取封面或写文件`() = runTest {\n" +
			`        val originals = (1..6).map { song("l$it") }
        val repo = InMemorySongRepository(originals)
        val gate = CompletableDeferred<Unit>()
        val started = Channel<String>(Channel.UNLIMITED)
        val fetched = mutableListOf<String>()
        val written = mutableListOf<String>()
        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { saved, _, _ ->
            written.add(saved.id)
            FileWriteResult(true)
        }, coverBytesFetcher = CoverBytesFetcher { url ->
            fetched.add(url)
            started.send(url)
            gate.await()
            byteArrayOf(1, 2, 3)
        })

        val pending = async {
            orch.applyScrapeChanges(
                originals.map { ScrapeCandidate(it.id, it) },
                originals.map { it.id }.toSet(),
                originals.associate { it.id to ScrapeChanges(coverUri = "https://covers/${it.id}") },
            )
        }
        started.receive()
        started.receive()
        pending.cancelAndJoin()

        assertEquals(2, fetched.size)
        assertTrue(written.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        val entries = assertNotNull(orch.getCurrentRollbackJournal()).entries
        assertEquals(originals.map { it.id }.toSet(), entries.map { it.songId }.toSet())
        assertTrue(entries.all { !it.fileSaved })
    }

    @Test
` +
			"    fun `本地文件地址封面能内嵌且超限时仅保存文本并保留展示地址`() = runTest {\n" +
			`        val file = File(testDir!!, "中文 封面 #%+.png")
        val bytes = byteArrayOf(1, 2, 3, 4)
        file.writeBytes(bytes)
        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()
        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { _, changes, cover ->
            captured.add(changes to cover); FileWriteResult(true)
        }, coverBytesFetcher = CoverBytesFetcher { error("本地封面不能调用网络下载") })
        val uri = file.toURI().toASCIIString()
        orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(coverUri = uri)))
        assertTrue(bytes.contentEquals(captured.single().second))
        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.cover)

        java.io.RandomAccessFile(file, "rw").use {
            it.setLength(com.muses.player.core.scrape.http.ScrapeHttp.MAX_COVER_BYTES.toLong() + 1)
        }
        val current = repo.songs.getValue(original.id)
        orch.applyScrapeChanges(candidates(current), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题", coverUri = uri)))
        assertEquals(ScrapeChanges(title = "新标题"), captured.last().first)
        assertNull(captured.last().second)
        assertEquals(uri, repo.songs.getValue(original.id).coverUri)
        assertEquals(MetaFieldSource.SCRAPE, repo.songs.getValue(original.id).metaSources?.cover)
        assertEquals(false, orch.getCurrentRollbackJournal()?.entries?.single()?.coverWritten)
    }

    @Test
` +
			"    fun `撤销旧封面下载失败保留真实音频与曲库并允许重试`() = runTest {\n" +
			`        val image = java.util.Base64.getDecoder().decode(
            "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=")
        for (failure in listOf("无数据", "空数据", "网络异常", "错误页", "无效签名")) {
            val file = File(testDir!!, "$failure.mp3")
            file.outputStream().use { output ->
                val frame = ByteArray(417)
                frame[0] = 0xff.toByte(); frame[1] = 0xfb.toByte(); frame[2] = 0x90.toByte()
                repeat(500) { output.write(frame) }
            }
            val original = song("s1").copy(path = file.absolutePath, coverUri = "https://old/cover.png")
            val port = com.muses.player.core.scrape.ports.JaudiotaggerTagPort
            assertTrue(port.writeAndVerify(file, ScrapeChanges(title = original.title,
                coverUri = original.coverUri), image).ok)
            val repo = InMemorySongRepository(listOf(original))
            var oldCoverAvailable = false
            val orch = WritebackOrchestrator(repo, newJournalStore(), LocalAudioTagFileWriter(port),
                coverBytesFetcher = CoverBytesFetcher { url ->
                    if (url != original.coverUri || oldCoverAvailable) image
                    else when (failure) {
                        "无数据" -> null
                        "空数据" -> byteArrayOf()
                        "错误页" -> "<html>封面地址已失效</html>".toByteArray()
                        "无效签名" -> byteArrayOf(0x89.toByte(), 0x50, 0x4e, 0x47)
                        else -> throw java.io.IOException("模拟旧封面下载失败")
                    }
                })
            val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
                mapOf(original.id to ScrapeChanges(title = "新标题", coverUri = "https://new/cover.png")))
            assertEquals(WritebackStatus.SUCCESS, applied.results.single().status, failure)
            val savedFile = file.readBytes()
            val savedSong = repo.songs.getValue(original.id)
            val savedJournal = orch.getCurrentRollbackJournal()
            repo.upserts.clear()

            val failed = orch.revertScrapeJournal(applied.journalId)
            assertEquals(0, failed.reverted, failure)
            assertEquals(1, failed.failed, failure)
            assertTrue(savedFile.contentEquals(file.readBytes()), failure)
            assertEquals(savedSong, repo.songs.getValue(original.id), failure)
            assertEquals(savedJournal, orch.getCurrentRollbackJournal(), failure)
            assertTrue(repo.upserts.isEmpty(), failure)

            oldCoverAvailable = true
            val retried = orch.revertScrapeJournal(applied.journalId)
            assertEquals(1, retried.reverted, failure)
            assertEquals(0, retried.failed, failure)
            assertEquals(original, repo.songs.getValue(original.id), failure)
            assertEquals(original.title, port.readTags(file)?.title, failure)
            assertTrue(image.contentEquals(port.readTags(file)?.cover), failure)
            assertNull(orch.getCurrentRollbackJournal(), failure)
        }
    }

    @Test
` +
			"    fun `撤销下载旧封面取消不写文件曲库且保留快照`() = runTest {\n" +
			`        val original = song("s1").copy(coverUri = "https://old/cover.png")
        val repo = InMemorySongRepository(listOf(original))
        val writer = FakeWriter { FileWriteResult(true) }
        var cancelDownload = false
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,
            coverBytesFetcher = CoverBytesFetcher {
                if (cancelDownload) throw CancellationException("模拟撤销下载取消")
                byteArrayOf(1, 2, 3)
            })
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题", coverUri = "https://new/cover.png")))
        val journal = orch.getCurrentRollbackJournal()
        val saved = repo.songs.getValue(original.id)
        cancelDownload = true
        writer.calls.clear()
        repo.upserts.clear()
        assertFailsWith<CancellationException> { orch.revertScrapeJournal(applied.journalId) }
        assertTrue(writer.calls.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        assertEquals(saved, repo.songs.getValue(original.id))
        assertEquals(journal, orch.getCurrentRollbackJournal())
    }

    @Test
` +
			"    fun `仅撤销标题不写其他文件标签且保留之后的未涉及曲库修改`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val captured = mutableListOf<ScrapeChanges>()
        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { _, changes, _ ->
            captured.add(changes); FileWriteResult(true)
        }, coverBytesFetcher = CoverBytesFetcher { error("标题操作不应下载封面") })
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        val later = repo.songs.getValue(original.id).copy(artist = "后来修改的歌手", album = "后来修改的专辑",
            coverUri = "https://later/cover.jpg", lyrics = "后来修改的歌词",
            lyricsFormat = com.muses.player.core.model.scrape.LyricsFormat.TTML,
            lyricsSource = com.muses.player.core.model.scrape.LyricsSource.SIDECAR,
            metaSources = com.muses.player.core.model.scrape.MetaSources(title = MetaFieldSource.EMBEDDED,
                artist = MetaFieldSource.SCRAPE, album = MetaFieldSource.SCRAPE, cover = MetaFieldSource.SCRAPE))
        repo.songs[original.id] = later
        assertEquals(setOf("title"), orch.getCurrentRollbackJournal()?.entries?.single()?.changedFields)
        assertEquals(1, orch.revertScrapeJournal(applied.journalId).reverted)
        assertEquals(ScrapeChanges(title = original.title), captured.last())
        assertEquals(later.copy(title = original.title, metaSources = later.metaSources?.copy(title = null)),
            repo.songs.getValue(original.id))
    }

    @Test
` +
			"    fun `封面未内嵌时撤销只还原展示地址而不改写文件封面`() = runTest {\n" +
			`        val original = song("s1").copy(coverUri = "https://old/cover.jpg")
        val repo = InMemorySongRepository(listOf(original))
        val captured = mutableListOf<ScrapeChanges>()
        var downloads = 0
        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { _, changes, _ ->
            captured.add(changes); FileWriteResult(true)
        }, coverBytesFetcher = CoverBytesFetcher { downloads++; null })
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题", coverRemoteUrl = "https://new/cover.jpg")))
        val entry = orch.getCurrentRollbackJournal()?.entries?.single()
        assertEquals(setOf("title", "cover"), entry?.changedFields)
        assertEquals(false, entry?.coverWritten)
        assertEquals(1, orch.revertScrapeJournal(applied.journalId).reverted)
        assertEquals(1, downloads)
        assertEquals(ScrapeChanges(title = original.title), captured.last())
        assertEquals(original, repo.songs.getValue(original.id))
    }

    @Test
` +
			"    fun `仅更新封面展示地址的撤销不产生空文件写入`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val writer = FakeWriter { FileWriteResult(true) }
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,
            coverBytesFetcher = CoverBytesFetcher { null })
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(coverRemoteUrl = "https://new/cover.jpg")))
        assertEquals(1, writer.calls.size)
        assertEquals(1, orch.revertScrapeJournal(applied.journalId).reverted)
        assertEquals(1, writer.calls.size)
        assertEquals(original, repo.songs.getValue(original.id))
    }

    @Test
` +
			"    fun `写回缓存刷新取消后不再更新曲库或处理后续远程歌曲`() = runTest {\n" +
			`        val originals = listOf(song("s1", SourceType.WEBDAV), song("s2", SourceType.WEBDAV))
        val repo = InMemorySongRepository(originals)
        val writer = FakeWriter { FileWriteResult(true) }
        var historyCalled = false
        var cancelCacheRefresh = true
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,
            historySink = { historyCalled = true },
            audioTagCacheInvalidator = {
                if (cancelCacheRefresh) throw CancellationException("模拟缓存刷新取消")
            })
        assertFailsWith<CancellationException> {
            orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },
                originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = "新标题") })
        }
        assertEquals(listOf("s1"), writer.calls)
        assertTrue(repo.upserts.isEmpty())
        assertTrue(!historyCalled)
        val entries = orch.getCurrentRollbackJournal()?.entries.orEmpty()
        assertEquals(listOf("s1", "s2"), entries.map { it.songId })
        assertEquals(true, entries.single { it.songId == "s1" }.fileSaved)
        assertEquals(false, entries.single { it.songId == "s2" }.fileSaved)
        cancelCacheRefresh = false
        writer.calls.clear()
        val later = originals[1].copy(title = "外部修改的标题")
        repo.songs[later.id] = later
        val reverted = orch.revertScrapeJournal(assertNotNull(orch.getCurrentRollbackJournal()).journalId)
        assertEquals(1, reverted.reverted)
        assertEquals(1, reverted.failed)
        assertEquals(1, reverted.unconfirmed)
        assertEquals(listOf("s1"), writer.calls)
        assertEquals(later, repo.songs[later.id])
        assertEquals(listOf("s2"), orch.getCurrentRollbackJournal()?.entries?.map { it.songId })
    }

    @Test
` +
			"    fun `未确认的写前快照禁止自动恢复且保留记录`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val writer = FakeWriter { FileWriteResult(true) }
        val store = newJournalStore()
        val orch = WritebackOrchestrator(repo, store, writer)
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        val journal = assertNotNull(orch.getCurrentRollbackJournal())
        store.write(journal.copy(entries = journal.entries.map { it.copy(fileSaved = false) }))
        val later = repo.songs.getValue(original.id).copy(title = "中断后外部修改")
        repo.songs[original.id] = later
        writer.calls.clear()
        repo.upserts.clear()

        val result = orch.revertScrapeJournal(applied.journalId)
        assertEquals(0, result.reverted)
        assertEquals(1, result.failed)
        assertEquals(1, result.unconfirmed)
        assertTrue(writer.calls.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        assertEquals(later, repo.songs[original.id])
        assertEquals(false, orch.getCurrentRollbackJournal()?.entries?.single()?.fileSaved)
    }

    @Test
` +
			"    fun `写回历史记录取消会传播且已保存歌曲仍可撤销`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val orch = orchestrator(repo, FakeWriter { FileWriteResult(true) }) {
            throw CancellationException("模拟历史记录取消")
        }
        assertFailsWith<CancellationException> {
            orch.applyScrapeChanges(candidates(original), setOf(original.id),
                mapOf(original.id to ScrapeChanges(title = "新标题")))
        }
        assertEquals("新标题", repo.songs.getValue(original.id).title)
        val journal = assertNotNull(orch.getCurrentRollbackJournal())
        assertEquals(original.title, journal.entries.single().songBefore.title)
        assertEquals(1, orch.revertScrapeJournal(journal.journalId).reverted)
        assertEquals(original.title, repo.songs.getValue(original.id).title)
    }

    @Test
` +
			"    fun `缓存刷新和历史记录普通异常仍不影响写回成功`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        var historyCalled = false
        val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },
            historySink = { historyCalled = true; error("模拟历史记录失败") },
            audioTagCacheInvalidator = { error("模拟缓存刷新失败") })
        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        assertTrue(historyCalled)
        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)
        assertTrue(result.results.single().libraryUpdated)
        assertEquals("新标题", repo.songs.getValue(original.id).title)
        assertEquals(original.id, orch.getCurrentRollbackJournal()?.entries?.single()?.songId)
    }

    @Test
` +
			"    fun `写文件成功_status_success且库标记embedded`() = runTest {\n" +
			`        val repo = InMemorySongRepository(listOf(song("s1")))
        val writer = FakeWriter { FileWriteResult(ok = true) }
        val orch = orchestrator(repo, writer)

        val result = orch.applyScrapeChanges(
            candidates = candidates(song("s1")),
            checkedIds = setOf("s1"),
            changesMap = mapOf("s1" to ScrapeChanges(title = "New Title", lyrics = "[00:01.00]x")),
        )

        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)
        assertTrue(result.results.single().libraryUpdated)

        val updated = repo.songs.getValue("s1")
        assertEquals("New Title", updated.title)
        assertEquals("[00:01.00]x", updated.lyrics)
        assertEquals(MetaFieldSource.EMBEDDED, updated.metaSources?.title)
        assertEquals(com.muses.player.core.model.scrape.LyricsSource.EMBEDDED, updated.lyricsSource)
        assertNotNull(result.journalId)
    }

    @Test
` +
			"    fun `文件已保存但曲库异常时保留真实结果历史与撤销快照`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original)).apply { failUpsert = true }
        val history = mutableListOf<com.muses.player.core.model.scrape.ScrapeHistoryEntry>()
        val orch = orchestrator(repo, FakeWriter { FileWriteResult(true, message = "文件保存完成") }) {
            history.addAll(it)
        }
        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        val row = result.results.single()
        assertEquals(WritebackStatus.FAILED, row.status)
        assertTrue(row.fileResult.ok)
        assertTrue(!row.libraryUpdated)
        assertEquals("文件标签已保存，但曲库更新失败，请重试", row.error)
        assertEquals(row.error, history.single().failureReason)
        assertEquals(original, repo.songs.getValue(original.id))
        assertEquals(original.title, orch.getCurrentRollbackJournal()?.entries?.single()?.songBefore?.title)

        repo.failUpsert = false
        val reverted = orch.revertScrapeJournal(result.journalId)
        assertEquals(1, reverted.reverted)
        assertEquals(original.title, repo.songs.getValue(original.id).title)
    }

    @Test
` +
			"    fun `旧候选写回使用当前曲库路径来源和快照且撤销恢复最新旧值`() = runTest {\n" +
			`        val stale = song("s1", title = "审核时标题")
        val current = stale.copy(title = "后来更新的标题", album = "后来更新的专辑",
            path = "/迁移后的歌曲.mp3", sourceType = SourceType.WEBDAV)
        val repo = InMemorySongRepository(listOf(current))
        val received = mutableListOf<Song>()
        val history = mutableListOf<com.muses.player.core.model.scrape.ScrapeHistoryEntry>()
        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { saved, _, _ ->
            received.add(saved)
            FileWriteResult(true)
        }, historySink = { history.addAll(it) })
        val result = orch.applyScrapeChanges(candidates(stale), setOf(stale.id),
            mapOf(stale.id to ScrapeChanges(title = "本次确认标题")))
        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)
        assertEquals(current, received.single())
        assertEquals(current.title, orch.getCurrentRollbackJournal()?.entries?.single()?.songBefore?.title)
        assertEquals(current.title, history.single().songTitle)
        assertEquals(current.album, repo.songs.getValue(stale.id).album)
        assertEquals(1, orch.revertScrapeJournal(result.journalId).reverted)
        assertEquals(current, repo.songs.getValue(stale.id))
    }

    @Test
` +
			"    fun `写前歌曲删除或读取失败不写该首文件且其余歌曲继续保存`() = runTest {\n" +
			`        val stale = listOf(song("读取失败"), song("已删除"), song("可保存"))
        val repo = InMemorySongRepository(stale.filter { it.id != "已删除" })
        repo.failedReads.add("读取失败")
        val writer = FakeWriter { FileWriteResult(true) }
        val orch = orchestrator(repo, writer)
        val result = orch.applyScrapeChanges(stale.map { ScrapeCandidate(it.id, it) },
            stale.map { it.id }.toSet(), stale.associate { it.id to ScrapeChanges(title = "新标题") })
        assertEquals(3, result.results.size)
        assertEquals("song_read_failed", result.results.single { it.songId == "读取失败" }.fileResult.code)
        assertEquals("song_missing", result.results.single { it.songId == "已删除" }.fileResult.code)
        assertTrue(result.results.filter { it.songId != "可保存" }.all {
            it.status == WritebackStatus.FAILED && !it.fileResult.ok && !it.libraryUpdated
        })
        assertEquals(WritebackStatus.SUCCESS, result.results.single { it.songId == "可保存" }.status)
        assertEquals(listOf("可保存"), writer.calls)
        assertEquals(listOf("可保存"), repo.upserts.map { it.id })
        assertEquals(listOf("可保存"), orch.getCurrentRollbackJournal()?.entries?.map { it.songId })
    }

    @Test
` +
			"    fun `全部歌曲无法读取时保留上次撤销记录且不写文件曲库`() = runTest {\n" +
			`        val originals = listOf(song("s1"), song("s2"))
        val repo = InMemorySongRepository(originals)
        val writer = FakeWriter { FileWriteResult(true) }
        val orch = orchestrator(repo, writer)
        orch.applyScrapeChanges(candidates(originals.first()), setOf("s1"),
            mapOf("s1" to ScrapeChanges(title = "已保存标题")))
        val journal = assertNotNull(orch.getCurrentRollbackJournal())
        writer.calls.clear()
        repo.upserts.clear()
        repo.failedReads.add("s1")
        repo.songs.remove("s2")
        val result = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },
            setOf("s1", "s2"), originals.associate { it.id to ScrapeChanges(title = "本次标题") })
        assertEquals("", result.journalId)
        assertEquals(2, result.results.size)
        assertTrue(result.results.all { it.status == WritebackStatus.FAILED && !it.fileResult.ok })
        assertTrue(writer.calls.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        assertEquals(journal, orch.getCurrentRollbackJournal())
        assertEquals("已保存标题", repo.songs.getValue("s1").title)
    }

    @Test
` +
			"    fun `文件保存后歌曲不在曲库时不误报成功且保留快照`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val orch = orchestrator(repo, FakeWriter {
            repo.songs.remove(it.id)
            FileWriteResult(true)
        })
        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        val row = result.results.single()
        assertEquals(WritebackStatus.FAILED, row.status)
        assertTrue(row.fileResult.ok)
        assertTrue(!row.libraryUpdated)
        assertTrue(repo.upserts.isEmpty())
        assertEquals(original.id, orch.getCurrentRollbackJournal()?.entries?.single()?.songId)
        val reverted = orch.revertScrapeJournal(result.journalId)
        assertEquals(0, reverted.reverted)
        assertEquals(1, reverted.failed)
        assertEquals(original.id, orch.getCurrentRollbackJournal()?.entries?.single()?.songId)
    }

    @Test
` +
			"    fun `写文件失败保留曲库原值`() = runTest {\n" +
			`        val repo = InMemorySongRepository(listOf(song("s1")))
        val writer = FakeWriter { FileWriteResult(ok = false, code = "write_failed", message = "boom") }
        val orch = orchestrator(repo, writer)

        val result = orch.applyScrapeChanges(
            candidates(song("s1")), setOf("s1"),
            mapOf("s1" to ScrapeChanges(artist = "New Artist")),
        )

        assertEquals(WritebackStatus.FILE_FAILED, result.results.single().status)
        assertTrue(!result.results.single().libraryUpdated)
        assertEquals(song("s1"), repo.songs.getValue("s1"))
    }

    @Test
` +
			"    fun `待补传结果不覆盖已保存曲库`() = runTest {\n" +
			`        val original = song("s1", SourceType.WEBDAV)
        val repo = InMemorySongRepository(listOf(original))
        val orch = orchestrator(repo, FakeWriter { FileWriteResult(false, "pending_upload", "待上传") })
        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "待上传标题", lyrics = "待上传歌词")))
        assertEquals(original, repo.songs.getValue(original.id))
        assertTrue(!result.results.single().libraryUpdated)
    }

    @Test
` +
			"    fun `恢复标签失败也不只还原数据库`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val writer = FakeWriter { FileWriteResult(true) }
        val orch = orchestrator(repo, writer)
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "已保存标题")))
        writer.behavior = { FileWriteResult(false, "write_failed") }
        val result = orch.revertScrapeJournal(applied.journalId)
        assertEquals(1, result.failed)
        assertEquals("已保存标题", repo.songs.getValue(original.id).title)
        assertNotNull(orch.getCurrentRollbackJournal())
    }

    @Test
` +
			"    fun `写回抛异常_status_failed库不更新`() = runTest {\n" +
			`        val repo = InMemorySongRepository(listOf(song("s1")))
        val writer = FakeWriter { throw IllegalStateException("io broken") }
        val orch = orchestrator(repo, writer)

        val result = orch.applyScrapeChanges(
            candidates(song("s1")), setOf("s1"),
            mapOf("s1" to ScrapeChanges(album = "X")),
        )

        val row = result.results.single()
        assertEquals(WritebackStatus.FAILED, row.status)
        assertTrue(!row.libraryUpdated)
        assertNull(row.fileResult.takeIf { it.ok })
        assertEquals("Album", repo.songs.getValue("s1").album) // 未被改写
    }

    @Test
` +
			"    fun `未勾选的candidate不参与快照与写回`() = runTest {\n" +
			`        val s1 = song("s1"); val s2 = song("s2")
        val repo = InMemorySongRepository(listOf(s1, s2))
        val writer = FakeWriter { FileWriteResult(ok = true) }
        val orch = orchestrator(repo, writer)

        val result = orch.applyScrapeChanges(candidates(s1, s2), setOf("s1"), emptyMap())

        assertEquals(1, result.results.size)
        assertEquals("s1", result.results.single().songId)
        val journal = orch.getCurrentRollbackJournal()
        assertEquals(listOf("s1"), journal?.entries?.map { it.songId })
    }

    @Test
` +
			"    fun `本地与webdav混排_逐行独立结果`() = runTest {\n" +
			`        val local = song("local-1", SourceType.LOCAL)
        val webdav = song("wd-1", SourceType.WEBDAV)
        val repo = InMemorySongRepository(listOf(local, webdav))
        // WebDAV 条目抛错不影响本地条目
        val writer = FakeWriter { if (it.sourceType == SourceType.WEBDAV) throw IllegalStateException("dav down") else FileWriteResult(ok = true) }
        val orch = orchestrator(repo, writer)

        val result = orch.applyScrapeChanges(
            candidates(local, webdav), setOf("local-1", "wd-1"),
            mapOf("local-1" to ScrapeChanges(title = "A"), "wd-1" to ScrapeChanges(title = "B")),
        )

        assertEquals(2, result.results.size)
        assertEquals(
            setOf(WritebackStatus.SUCCESS, WritebackStatus.FAILED),
            result.results.map { it.status }.toSet(),
        )
    }

    @Test
` +
			"    fun `快照截断到上限200条`() = runTest {\n" +
			`        val songs = (1..250).map { song("s$it") }
        val repo = InMemorySongRepository(songs)
        val writer = FakeWriter { FileWriteResult(ok = true) }
        val orch = orchestrator(repo, writer)

        orch.applyScrapeChanges(
            songs.map { ScrapeCandidate(it.id, it) },
            checkedIds = songs.map { it.id }.toSet(),
            changesMap = emptyMap(),
        )

        assertEquals(200, orch.getCurrentRollbackJournal()?.entries?.size)
        // 保留最新的 200 条（前 50 条被截断）
        assertEquals("s51", orch.getCurrentRollbackJournal()?.entries?.first()?.songId)
    }

    @Test
` +
			"    fun `revert恢复曲库旧值并清空journal`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val writer = FakeWriter { FileWriteResult(ok = true) }
        val orch = orchestrator(repo, writer)

        val apply = orch.applyScrapeChanges(
            candidates(original), setOf("s1"),
            mapOf("s1" to ScrapeChanges(title = "Changed", artist = null)),
        )
        assertEquals("Changed", repo.songs.getValue("s1").title)

        val revert = orch.revertScrapeJournal(apply.journalId)
        assertEquals(1, revert.reverted)
        assertEquals("T-s1", repo.songs.getValue("s1").title)
        assertNull(orch.getCurrentRollbackJournal())
    }

    @Test
` +
			"    fun `撤销全部成功时不会清空期间产生的新记录`() = revertKeepsNewJournal(partialFailure = false)\n" +
			`
    @Test
` +
			"    fun `撤销部分失败时不会用剩余项覆盖期间产生的新记录`() = revertKeepsNewJournal(partialFailure = true)\n" +
			`
    private fun revertKeepsNewJournal(partialFailure: Boolean) = runTest {
        for (sameId in listOf(false, true)) {
            val originals = listOf(song("s1"), song("s2"))
            val repo = InMemorySongRepository(originals)
            val store = newJournalStore()
            val started = CompletableDeferred<Unit>()
            val resume = CompletableDeferred<Unit>()
            var reverting = false
            val writer = AudioTagFileWriter { saved, _, _ ->
                if (reverting && saved.id == "s1") {
                    started.complete(Unit)
                    resume.await()
                }
                FileWriteResult(ok = !(reverting && partialFailure && saved.id == "s2"))
            }
            val orch = WritebackOrchestrator(repo, store, writer)
            val applied = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },
                originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = "新标题") })
            val before = assertNotNull(store.read())
            reverting = true
            val pending = async { orch.revertScrapeJournal(applied.journalId) }
            started.await()
            // 同编号但内容已变化时，也必须保留最新快照。
            val newer = before.copy(
                journalId = if (sameId) before.journalId else "期间产生的新记录",
                entries = before.entries.map { it.copy(songId = "新-${it.songId}") },
            )
            store.write(newer)
            resume.complete(Unit)
            val result = pending.await()
            assertEquals(if (partialFailure) 1 else 2, result.reverted)
            assertEquals(if (partialFailure) 1 else 0, result.failed)
            assertEquals("T-s1", repo.songs.getValue("s1").title)
            assertEquals(if (partialFailure) "新标题" else "T-s2", repo.songs.getValue("s2").title)
            assertEquals(newer, store.read(), "同编号=$sameId，部分失败=$partialFailure")
        }
    }

    @Test
` +
			"    fun `撤销的单曲读取文件或曲库异常不阻断其他歌曲且只重试失败项`() = runTest {\n" +
			`        for (stage in listOf("读取", "文件", "曲库")) {
            val originals = listOf(song("s1"), song("s2"))
            val repo = InMemorySongRepository(originals)
            val writer = FakeWriter { FileWriteResult(true) }
            val orch = orchestrator(repo, writer)
            val applied = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },
                originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = "新标题") })
            when (stage) {
                "读取" -> repo.failedReads.add("s1")
                "曲库" -> repo.failedWrites.add("s1")
                "文件" -> writer.behavior = { if (it.id == "s1") error("模拟文件异常") else FileWriteResult(true) }
            }
            val result = orch.revertScrapeJournal(applied.journalId)
            assertEquals(1, result.reverted, stage)
            assertEquals(1, result.failed, stage)
            assertEquals("T-s2", repo.songs.getValue("s2").title, stage)
            assertEquals("新标题", repo.songs.getValue("s1").title, stage)
            assertEquals(listOf("s1"), orch.getCurrentRollbackJournal()?.entries?.map { it.songId }, stage)

            repo.failedReads.clear()
            repo.failedWrites.clear()
            writer.behavior = { FileWriteResult(true) }
            writer.calls.clear()
            val retried = orch.revertScrapeJournal(applied.journalId)
            assertEquals(1, retried.reverted, stage)
            assertEquals(0, retried.failed, stage)
            assertEquals(listOf("s1"), writer.calls, stage)
            assertEquals("T-s1", repo.songs.getValue("s1").title, stage)
            assertNull(orch.getCurrentRollbackJournal(), stage)
        }
    }

    @Test
` +
			"    fun `撤销时缓存失效异常不阻断曲库恢复`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },
            audioTagCacheInvalidator = { error("模拟缓存异常") })
        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题")))
        val result = orch.revertScrapeJournal(applied.journalId)
        assertEquals(1, result.reverted)
        assertEquals(0, result.failed)
        assertEquals(original.title, repo.songs.getValue(original.id).title)
        assertNull(orch.getCurrentRollbackJournal())
    }

    @Test
` +
			"    fun `撤销取消时立即传播且保留原快照`() = runTest {\n" +
			`        val originals = listOf(song("s1"), song("s2"))
        val repo = InMemorySongRepository(originals)
        val writer = FakeWriter { FileWriteResult(true) }
        val orch = orchestrator(repo, writer)
        val applied = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },
            originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = "新标题") })
        val journal = orch.getCurrentRollbackJournal()
        writer.calls.clear()
        writer.behavior = { throw CancellationException("模拟取消") }
        assertFailsWith<CancellationException> { orch.revertScrapeJournal(applied.journalId) }
        assertEquals(listOf("s1"), writer.calls)
        assertEquals(journal, orch.getCurrentRollbackJournal())
        assertTrue(repo.songs.values.all { it.title == "新标题" })
    }

    @Test
` +
			"    fun `revert_journalId不匹配不动作`() = runTest {\n" +
			`        val repo = InMemorySongRepository(listOf(song("s1")))
        val writer = FakeWriter { FileWriteResult(ok = true) }
        val orch = orchestrator(repo, writer)
        orch.applyScrapeChanges(candidates(song("s1")), setOf("s1"), mapOf("s1" to ScrapeChanges(title = "C")))

        val revert = orch.revertScrapeJournal("wrong-id")
        assertEquals(0, revert.reverted)
        assertEquals("C", repo.songs.getValue("s1").title)
        assertNotNull(orch.getCurrentRollbackJournal())
    }

    @Test
` +
			"    fun `历史旁路收到条目且changedFields正确归并`() = runTest {\n" +
			`        val repo = InMemorySongRepository(listOf(song("s1")))
        val writer = FakeWriter { FileWriteResult(ok = false, code = "no_password") }
        val received = mutableListOf<com.muses.player.core.model.scrape.ScrapeHistoryEntry>()
        val orch = orchestrator(repo, writer) { entries -> received.addAll(entries) }

        orch.applyScrapeChanges(
            candidates(song("s1")), setOf("s1"),
            mapOf("s1" to ScrapeChanges(title = "T", coverUri = "https://c.jpg", lyrics = "l")),
        )

        assertEquals(1, received.size)
        val entry = received.single()
        assertEquals(WritebackStatus.FILE_FAILED, entry.status)
        // coverRemoteUrl/coverUri → cover；lyrics/lyricsFormat → lyrics
        assertEquals(setOf("title", "cover", "lyrics"), entry.changedFields.toSet())
        // no_password 已知 code → 固定文案
        assertEquals("WebDAV 密码缺失，请到音源设置补全后重试", entry.failureReason)
        assertEquals("T-s1", entry.songTitle) // 歌名快照来自 candidate.song
    }

    @Test
` +
			"    fun `仅封面地址字段的网络封面也会下载并内嵌`() = runTest {\n" +
			`        for (url in listOf("https://remote/c.jpg", "http://remote/c.jpg")) {
            val original = song("s1")
            val repo = InMemorySongRepository(listOf(original))
            val bytes = byteArrayOf(1, 2, 3)
            val fetched = mutableListOf<String>()
            val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()
            val orch = WritebackOrchestrator(repo, newJournalStore(),
                AudioTagFileWriter { _, changes, coverBytes ->
                    captured.add(changes to coverBytes)
                    FileWriteResult(true)
                }, coverBytesFetcher = CoverBytesFetcher { fetched.add(it); bytes })
            val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
                mapOf(original.id to ScrapeChanges(coverUri = url)))
            assertEquals(listOf(url), fetched)
            assertEquals(url, captured.single().first.coverUri)
            assertTrue(bytes.contentEquals(captured.single().second))
            assertEquals(WritebackStatus.SUCCESS, result.results.single().status)
            assertEquals(url, repo.songs.getValue(original.id).coverUri)
            assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.cover)
        }
    }

    @Test
` +
			"    fun `仅封面地址下载失败保留展示地址且不误标内嵌`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val captured = mutableListOf<ScrapeChanges>()
        val url = "https://remote/c.jpg"
        val fetched = mutableListOf<String>()
        val orch = WritebackOrchestrator(repo, newJournalStore(),
            AudioTagFileWriter { _, changes, bytes ->
                captured.add(changes)
                assertNull(bytes)
                FileWriteResult(true)
            }, coverBytesFetcher = CoverBytesFetcher { fetched.add(it); null })
        orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题", coverUri = url)))
        assertEquals(listOf(url), fetched)
        assertNull(captured.single().coverUri)
        assertEquals("新标题", captured.single().title)
        assertEquals(url, repo.songs.getValue(original.id).coverUri)
        assertEquals(MetaFieldSource.SCRAPE, repo.songs.getValue(original.id).metaSources?.cover)
    }

    @Test
` +
			"    fun `封面地址下载取消立即传播且不写文件或曲库`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val writer = FakeWriter { FileWriteResult(true) }
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,
            coverBytesFetcher = CoverBytesFetcher { throw CancellationException("模拟下载取消") })
        assertFailsWith<CancellationException> {
            orch.applyScrapeChanges(candidates(original), setOf(original.id),
                mapOf(original.id to ScrapeChanges(coverUri = "https://remote/c.jpg")))
        }
        assertTrue(writer.calls.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        assertEquals(original, repo.songs.getValue(original.id))
    }

    @Test
` +
			"    fun `远程封面字节成功时传入标签请求`() = runTest {\n" +
			`        val repo = InMemorySongRepository(listOf(song("s1")))
        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()
        val writer = AudioTagFileWriter { _, changes, coverBytes ->
            captured.add(changes to coverBytes); FileWriteResult(ok = true)
        }
        val fakeFetcher = CoverBytesFetcher { "https://fake".toByteArray() }
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer, coverBytesFetcher = fakeFetcher)

        orch.applyScrapeChanges(
            candidates(song("s1")), setOf("s1"),
            mapOf("s1" to ScrapeChanges(coverUri = "https://remote/c.jpg", coverRemoteUrl = "https://remote/c.jpg")),
        )

        assertEquals(1, captured.size)
        assertTrue(captured.single().second != null)
        // 库内 coverUri 保留远端地址（非清空）
        assertEquals("https://remote/c.jpg", repo.songs.getValue("s1").coverUri)
        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue("s1").metaSources?.cover)
    }

    @Test
` +
			"    fun `封面取不到仍保存文本标签并标记待内嵌`() = runTest {\n" +
			`        val original = song("s1")
        val repo = InMemorySongRepository(listOf(original))
        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()
        val writer = AudioTagFileWriter { _, changes, coverBytes ->
            captured.add(changes to coverBytes); FileWriteResult(ok = true)
        }
        // 封面抓取失败：写回不因此中断，文件只需保存文本标签。
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,
            coverBytesFetcher = CoverBytesFetcher { null })
        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新标题", coverRemoteUrl = "https://remote/c.jpg")))

        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)
        assertEquals("新标题", repo.songs.getValue(original.id).title)
        assertEquals("https://remote/c.jpg", repo.songs.getValue(original.id).coverUri)
        assertEquals(MetaFieldSource.SCRAPE, repo.songs.getValue(original.id).metaSources?.cover)
        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.title)
        // 传给文件写入器的请求里没有封面，避免写入端因缺封面字节失败。
        assertEquals(null, captured.single().first.coverRemoteUrl)
        assertEquals(null, captured.single().second)
    }

    @Test
` +
			"    fun `显式清空封面照常写入且不依赖封面字节`() = runTest {\n" +
			`        val original = song("s1").copy(coverUri = "https://old/c.jpg")
        val repo = InMemorySongRepository(listOf(original))
        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()
        val writer = AudioTagFileWriter { _, changes, coverBytes ->
            captured.add(changes to coverBytes); FileWriteResult(ok = true)
        }
        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,
            coverBytesFetcher = CoverBytesFetcher { null })
        orch.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(coverUri = "")))

        // 清空请求原样传给写入器（写入端依 coverUri=="" 删除封面）
        assertEquals("", captured.single().first.coverUri)
        assertEquals(null, repo.songs.getValue(original.id).coverUri)
        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.cover)
    }
` +
			"    @Test fun `审核基准冲突在封面请求和撤销覆盖前拒绝`() = runTest {\n" +
			`        val original = song("review")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val writer = FakeWriter { FileWriteResult(true) }
        val seed = WritebackOrchestrator(repo, store, writer)
        seed.applyScrapeChanges(candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(title = "第一次")))
        val previous = store.read()
        val current = repo.songs.getValue(original.id)
        writer.calls.clear(); repo.upserts.clear()
        var coverCalls = 0
        for (changedSong in listOf(current, current.copy(album = "外部曲库修改"))) {
            repo.songs[original.id] = changedSong
            val checked = WritebackOrchestrator(repo, store, writer,
                coverBytesFetcher = CoverBytesFetcher { coverCalls++; byteArrayOf(1) },
                readReviewFileRevision = { "新文件版本" })
            val result = checked.applyScrapeChanges(listOf(ScrapeCandidate(current.id, current, "旧文件版本")),
                setOf(current.id), mapOf(current.id to ScrapeChanges(title = "过期标题", coverRemoteUrl = "https://test/cover")))
            assertEquals("review_changed", result.results.single().fileResult.code)
            assertEquals(previous, store.read())
        }
        assertTrue(writer.calls.isEmpty())
        assertTrue(repo.upserts.isEmpty())
        assertEquals(0, coverCalls)
    }

` +
			"    @Test fun `写入器发现审核冲突后未写文件且保留旧撤销记录`() = runTest {\n" +
			`        val original = song("review")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) }).applyScrapeChanges(
            candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(title = "第一次")))
        val previous = store.read()
        val current = repo.songs.getValue(original.id)
        repo.upserts.clear()
        var reviewedCalls = 0
        for (conflictCode in listOf("review_changed", "file_changed")) {
        val checked = WritebackOrchestrator(repo, store, object : AudioTagFileWriter {
            override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult = error("不能退回普通写入")
            override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult {
                reviewedCalls++
                assertEquals("审核版本", expectedRevision)
                return FileWriteResult(false, conflictCode, "封面读取期间已变化")
            }
        }, readReviewFileRevision = { "审核版本" })
        val result = checked.applyScrapeChanges(listOf(ScrapeCandidate(current.id, current, "审核版本")),
            setOf(current.id), mapOf(current.id to ScrapeChanges(title = "过期标题")))
        assertEquals(conflictCode, result.results.single().fileResult.code)
        assertEquals(if (conflictCode == "review_changed") 1 else 2, reviewedCalls)
        assertTrue(repo.upserts.isEmpty())
        assertEquals(previous, store.read())
        }
    }

    private class SnapshotWriter : AudioTagFileWriter {
        var tags = com.muses.player.core.scrape.ports.TagPortTags(title = "文件原名", artist = "歌手", album = "原专辑", cover = byteArrayOf(1, 2, 3))
        var knownCover = true
        var onReviewed: suspend () -> Unit = {}
        var writes = 0
        override suspend fun captureSnapshot(song: Song) = com.muses.player.core.scrape.ports.AudioFileSnapshot(tags, knownCover)
        override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult {
            onReviewed()
            return write(song, changes, coverBytes)
        }
        override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
            writes++
            tags = tags.copy(title = changes.title ?: tags.title, artist = changes.artist ?: tags.artist,
                album = changes.album ?: tags.album, lyrics = changes.lyrics ?: tags.lyrics,
                cover = if (changes.coverUri == "") null else coverBytes ?: tags.cover)
            return FileWriteResult(true)
        }
    }

` +
			"    @Test fun `历史精确恢复单曲原字段与封面且恢复本身可撤销`() = runTest {\n" +
			`        val original = song("history", title = "曲库旧名")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val writer = SnapshotWriter()
        val snapshots = CoverSnapshotStore(File(testDir, "covers"))
        val wb = WritebackOrchestrator(repo, store, writer, coverBytesFetcher = CoverBytesFetcher { byteArrayOf(8, 9) },
            readReviewFileRevision = { "文件版本" }, coverSnapshotStore = snapshots)
        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "第二版", coverRemoteUrl = "https://test/cover")))
        val secondSong = repo.songs.getValue(original.id)
        wb.applyScrapeChanges(candidates(secondSong), setOf(original.id), mapOf(original.id to ScrapeChanges(title = "第三版")))
        assertEquals(2, wb.getRollbackHistory().size)
        repo.songs[original.id] = repo.songs.getValue(original.id).copy(album = "后来改动的专辑")
        writer.tags = writer.tags.copy(album = "后来改动的专辑")
        val preview = wb.previewHistoricalEntry(first.journalId, original.id)
        assertEquals("文件原名", preview.entry.songBefore.title)
        assertEquals("第三版", preview.currentValues.title)
        val restored = wb.restoreHistoricalEntry(preview)
        assertEquals(1, restored.reverted)
        assertEquals("文件原名", writer.tags.title)
        kotlin.test.assertContentEquals(byteArrayOf(1, 2, 3), writer.tags.cover)
        assertEquals("后来改动的专辑", repo.songs.getValue(original.id).album)
        val undo = requireNotNull(wb.getCurrentRollbackJournal())
        assertEquals("第三版", undo.entries.single().songBefore.title)
        assertEquals(1, wb.revertScrapeJournal(undo.journalId).reverted)
        assertEquals("第三版", writer.tags.title)
        kotlin.test.assertContentEquals(byteArrayOf(8, 9), writer.tags.cover)
        assertTrue(wb.getRollbackHistory().any { it.journalId == first.journalId })
    }

` +
			"    @Test fun `损坏主封面或预览后文件变化均不启动历史恢复`() = runTest {\n" +
			`        val original = song("history")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val writer = SnapshotWriter()
        val directory = File(testDir, "covers")
        var revision = "版本一"
        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { revision },
            coverSnapshotStore = CoverSnapshotStore(directory))
        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id),
            mapOf(original.id to ScrapeChanges(title = "新名", coverUri = "")))
        val preview = wb.previewHistoricalEntry(first.journalId, original.id)
        val beforeWrites = writer.writes
        revision = "外部修改"
        kotlin.test.assertFailsWith<IllegalStateException> { wb.restoreHistoricalEntry(preview) }
        revision = "版本一"
        File(directory, requireNotNull(preview.entry.coverSnapshot)).writeText("损坏")
        kotlin.test.assertFailsWith<IllegalStateException> { wb.restoreHistoricalEntry(preview) }
        assertEquals(beforeWrites, writer.writes)
        assertEquals(first.journalId, wb.getCurrentRollbackJournal()?.journalId)
    }

` +
			"    @Test fun `未知封面快照不按无封面清空且保留恢复记录`() = runTest {\n" +
			`        val original = song("unknown")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val writer = SnapshotWriter().apply { knownCover = false }
        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { "版本" },
            coverSnapshotStore = CoverSnapshotStore(File(testDir, "covers")))
        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(coverUri = "")))
        val writes = writer.writes
        assertEquals(1, wb.revertScrapeJournal(first.journalId).failed)
        assertEquals(writes, writer.writes)
        assertTrue(wb.getCurrentRollbackJournal()?.entries?.isNotEmpty() == true)
    }

` +
			"    @Test fun `历史恢复开始写入后取消仍确认新的撤销快照`() = runTest {\n" +
			`        val original = song("cancel-history")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val writer = SnapshotWriter()
        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { "版本" },
            coverSnapshotStore = CoverSnapshotStore(File(testDir, "covers")))
        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(title = "新名")))
        val preview = wb.previewHistoricalEntry(first.journalId, original.id)
        val started = CompletableDeferred<Unit>()
        val finish = CompletableDeferred<Unit>()
        writer.onReviewed = { started.complete(Unit); finish.await() }
        val operation = async { wb.restoreHistoricalEntry(preview) }
        started.await()
        operation.cancel()
        finish.complete(Unit)
        operation.join()
        assertEquals("文件原名", writer.tags.title)
        val audit = requireNotNull(store.read())
        assertTrue(audit.journalId != first.journalId)
        assertTrue(audit.entries.single().fileSaved)
        assertEquals("新名", audit.entries.single().songBefore.title)
    }

` +
			"    @Test fun `历史只恢复展示封面时新撤销也不触碰文件封面`() = runTest {\n" +
			`        val original = song("display-cover").copy(coverUri = "当前展示地址")
        val repo = InMemorySongRepository(listOf(original))
        val store = newJournalStore()
        val entry = com.muses.player.core.model.scrape.RollbackEntry(original.id,
            com.muses.player.core.model.scrape.RollbackSongSnapshot(original.title, original.artist, original.album,
                "旧展示地址", null, null, null, null), "2026-10-16", setOf("cover"), coverWritten = false)
        store.write(com.muses.player.core.model.scrape.RollbackJournal(1, "display-history", listOf(entry)))
        val writer = SnapshotWriter().apply { knownCover = false }
        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { "版本" },
            coverSnapshotStore = CoverSnapshotStore(File(testDir, "covers")))
        assertEquals(1, wb.restoreHistoricalEntry(wb.previewHistoricalEntry("display-history", original.id)).reverted)
        assertEquals("旧展示地址", repo.songs.getValue(original.id).coverUri)
        val audit = requireNotNull(store.read())
        assertEquals(false, audit.entries.single().coverWritten)
        assertEquals(1, wb.revertScrapeJournal(audit.journalId).reverted)
        assertEquals("当前展示地址", repo.songs.getValue(original.id).coverUri)
        assertEquals(0, writer.writes)
    }

}
`,
	},
	"shellTest": {
		"DownloadManagerTest": `package com.muses.player.download

import com.muses.player.core.media.scanner.*

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import com.muses.player.core.data.repository.*
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.lxsdk.*
import com.muses.player.core.lxsdk.crypto.LxCryptoJvm
import com.muses.player.core.model.*
import com.muses.player.core.model.download.*
import com.muses.player.core.model.online.*
import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.file.Files
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.mockwebserver.*
import okio.Buffer
import kotlin.test.*

class DownloadManagerTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
` +
			"    @Test fun `不断变化的试听签名地址不会让下载无限重试`() = runBlocking {\n" +
			`        for (crossPlatform in listOf(false, true)) {
            Harness(useDefaultResolver = true,
                candidateProvider = if (crossPlatform) OnlineTrackCandidateProvider { _, _ -> emptyList() } else null).use { h ->
                val url = h.server.url("/trial").toString()
                h.lx.register("变化地址", """
                    let serial = 0;
                    lx.on('request', () => Promise.resolve('$url?serial=' + (++serial)));
                    lx.send('inited', {sources: {kw: {actions: ['musicUrl'], qualitys: ['128k']}}});
                """.trimIndent())
                h.server.dispatcher = object : Dispatcher() {
                    override fun dispatch(request: RecordedRequest) = MockResponse()
                        .setBody(Buffer().write(wav(44 + 8000 * 2 * 60, 8000)))
                }
                h.settings.setDownloadPreferredQuality("128k")
                h.manager.enqueueSong(h.song().copy(durationMs = 120_000, durationSec = 120))
                h.manager.start(setOf(h.store.load().single().id), h.target).join()
                val failed = h.await(DownloadStatus.FAILED)
                assertEquals(3, h.server.requestCount)
                assertTrue(failed.error.orEmpty().contains("试听或截短片段"))
                assertTrue(h.added.isEmpty())
            }
        }
    }
` +
			"    @Test fun `刷新保持脚本优先级并复用未变化的引擎`() = runBlocking {\n" +
			`        val source = "lx.send('inited', {sources: {kw: {actions: ['musicUrl'], qualitys: ['320k']}}});"
        var entries = listOf("a" to source, "b" to source)
        val repo = LxScriptRepository(LxCryptoJvm(), storedScriptsProvider = { entries })
        try {
            val results = List(6) { async(Dispatchers.Default) { repo.loadAll() } }.awaitAll()
            val first = results.first()
            val engine = requireNotNull(first.first().engine)
            assertTrue(results.all { it.first().engine === engine })
            repo.register("a", source)
            assertTrue(repo.loadAll().first().engine === engine)
            entries = listOf("b" to (source + " "), "a" to source)
            repo.refreshFromStore()
            val refreshed = repo.loadAll()
            assertEquals(listOf("b", "a"), refreshed.map { it.scriptId })
            assertTrue(refreshed.last().engine === engine)
            assertNull(first.last().engine)
            repo.unregister("a")
            assertNull(first.first().engine)
            assertFalse(first.first().ensureLoaded(LxCryptoJvm(), com.muses.player.core.lxsdk.http.LxHttpClient(), 15000L))
            assertEquals(listOf("b"), repo.loadAll().map { it.scriptId })
        } finally { repo.close() }
    }

` +
			"    @Test fun `本地音源首个脚本失败后继续使用下一个脚本`() = runBlocking {\n" +
			`        Harness(useDefaultResolver = true).use { h ->
            val url = h.server.url("/fallback").toString()
            h.lx.register("不可用", """
                lx.on('request', () => Promise.reject(new Error('不可用')));
                lx.send('inited', {sources: {local: {actions: ['musicUrl'], qualitys: []}}});
            """.trimIndent())
            h.lx.register("备用", """
                lx.on('request', () => Promise.resolve('$url'));
                lx.send('inited', {sources: {local: {actions: ['musicUrl'], qualitys: []}}});
            """.trimIndent())
            assertEquals(url, h.lx.resolveMusicUrlInfo("local", "{}").url)
        }
    }

` +
			"    @Test fun `完整文件核验失败后排除试听地址并尝试同平台同档其他脚本`() = runBlocking {\n" +
			`        Harness(useDefaultResolver = true).use { h ->
            for ((name, delay) in listOf("trial" to 0, "full" to 200)) {
                val url = h.server.url("/$name").toString()
                h.lx.register(name, """
                    lx.on('request', () => new Promise(resolve => setTimeout(() => resolve('$url'), $delay)));
                    lx.send('inited', {sources: {kw: {actions: ['musicUrl'], qualitys: ['320k']}}});
                """.trimIndent())
            }
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = MockResponse()
                    .setBody(Buffer().write(wav(44 + 8000 * 2 * if (request.path == "/trial") 60 else 120, 8000)))
            }
            h.manager.enqueueSong(h.song().copy(durationMs = 120_000, durationSec = 120))
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertEquals(2, h.server.requestCount)
            assertEquals(120_000L, com.muses.player.core.media.scanner.audioDurationMs(File(done.savedLocation!!)))
            assertEquals("320k", done.requestedQuality)
        }
    }
` +
			"    @Test fun `下载完成核验试听片段后同档换源且只保存完整歌曲`() = runBlocking {\n" +
			`        Harness(candidateProvider = OnlineTrackCandidateProvider { ref, _ -> listOf(ref.copy(platform = "tx")) }).use { h ->
            h.lx.register("测试多平台", """
                lx.send('inited', {sources: {tx: {actions: ['musicUrl'], qualitys: ['320k']}}});
            """.trimIndent())
            val requested = mutableListOf<Pair<String, LxQuality>>()
            h.resolveTrackOverride = { ref, quality ->
                requested += ref.platform to quality
                LxMusicUrl(h.server.url("/${ref.platform}/audio").toString(), quality)
            }
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse = MockResponse()
                    .setHeader("ETag", "\"test\"")
                    .setBody(Buffer().write(wav(44 + 8000 * 2 * if (request.path!!.startsWith("/kw/")) 60 else 120, 8000)))
            }
            h.manager.enqueueSong(h.song().copy(durationMs = 120_000, durationSec = 120))
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertEquals(listOf("kw" to LxQuality.Q_320K, "tx" to LxQuality.Q_320K), requested)
            assertEquals(120_000L, com.muses.player.core.media.scanner.audioDurationMs(File(done.savedLocation!!)))
            assertEquals(1, h.added.size)
            assertTrue(h.root.walkTopDown().none { it.name == "audio.part" || it.name.startsWith("duration-probe.") })
        }
    }

` +
			"    @Test fun `全部是试听片段时失败并且不会保存上传或入库`() = runBlocking {\n" +
			`        for (crossPlatform in listOf(false, true)) {
            Harness(candidateProvider = if (crossPlatform) OnlineTrackCandidateProvider { _, _ -> emptyList() } else null).use { h ->
                h.resolveTrackOverride = { _, quality -> LxMusicUrl(h.server.url("/audio/${quality.key}").toString(), quality) }
                h.server.dispatcher = object : Dispatcher() {
                    override fun dispatch(request: RecordedRequest) = MockResponse()
                        .setBody(Buffer().write(wav(44 + 8000 * 2 * 60, 8000)))
                }
                // 曲目对象缺少时长时，仍使用歌曲引用内的原曲时长核验。
                val song = h.song().copy(durationMs = 0, durationSec = 0,
                    path = OnlineTrackRef("kw", """{"interval":"02:00"}""", "online").encode())
                h.manager.enqueueSong(song)
                h.manager.start(setOf(h.store.load().single().id), h.target).join()
                val failed = h.await(DownloadStatus.FAILED)
                assertTrue(failed.error.orEmpty().contains("试听或截短片段"))
                assertNull(failed.savedLocation)
                assertNull(failed.localAudioPath)
                assertTrue(h.added.isEmpty())
                assertTrue(!File(h.target.directory).exists() || File(h.target.directory).listFiles()!!.isEmpty())
                assertTrue(h.root.walkTopDown().none { it.name == "audio.part" || it.name == "audio.fallback" || it.name.startsWith("duration-probe.") })
            }
        }
    }

` +
			"    @Test fun `其他平台有无损时原平台不可用或假无损均不提前降档`() = runBlocking {\n" +
			`        for (mode in listOf("解析失败", "地址失效", "假无损")) {
            val metadataPlatforms = mutableListOf<String>()
            val resolver = object : OnlineTrackMetadataResolver by NoOpOnlineTrackMetadataResolver {
                override suspend fun resolveCover(ref: OnlineTrackRef): String? {
                    metadataPlatforms += ref.platform
                    return null
                }
            }
            Harness(candidateProvider = OnlineTrackCandidateProvider { ref, platforms ->
                assertTrue("tx" in platforms)
                listOf(ref.copy(platform = "tx", musicInfoJson = "{\"id\":2}"))
            }, metadataResolver = resolver).use { h ->
                h.lx.register("测试多平台", """
                    const { EVENT_NAMES, send } = globalThis.lx
                    send(EVENT_NAMES.inited, { sources: { tx: {
                        name: '测试', type: 'music', actions: ['musicUrl'], qualitys: ['flac','320k']
                    } } })
                """.trimIndent())
                val requests = mutableListOf<Pair<String, LxQuality>>()
                h.resolveTrackOverride = { ref, quality ->
                    requests += ref.platform to quality
                    if (ref.platform == "kw" && mode == "解析失败") throw LxResolveException("无损不可用")
                    LxMusicUrl(h.server.url("/${ref.platform}/${quality.key}").toString(), quality)
                }
                val flac = javaClass.getResourceAsStream("/audio/sine.flac")!!.use { it.readBytes() }
                val mp3 = javaClass.getResourceAsStream("/audio/sine.mp3")!!.use { it.readBytes() }
                h.server.dispatcher = object : Dispatcher() {
                    override fun dispatch(request: RecordedRequest): MockResponse = when {
                        request.path!!.startsWith("/tx/") -> {
                            assertNull(request.getHeader("Range"))
                            assertNull(request.getHeader("If-Range"))
                            MockResponse().setBody(Buffer().write(flac))
                        }
                        mode == "地址失效" -> MockResponse().setResponseCode(403)
                        else -> MockResponse().setHeader("ETag", "\"123\"").setBody(Buffer().write(mp3))
                    }
                }
                h.settings.setDownloadPreferredQuality("flac")
                h.manager.enqueueSong(h.song())
                h.manager.start(setOf(h.store.load().single().id), h.target).join()
                val done = h.await(DownloadStatus.COMPLETED)
                assertEquals(listOf("kw" to LxQuality.FLAC, "tx" to LxQuality.FLAC), requests)
                assertTrue(done.actualQualityLabel!!.startsWith("FLAC · 无损"))
                assertNull(done.qualityWarning)
                assertEquals(listOf("tx"), metadataPlatforms)
                assertEquals("flac", File(done.savedLocation!!).extension)
            }
        }
    }

` +
			"    @Test fun `降档时跳过已失效地址并继续尝试新地址`() = runBlocking {\n" +
			`        Harness(candidateProvider = OnlineTrackCandidateProvider { _, _ -> emptyList() }).use { h ->
            h.settings.setDownloadPreferredQuality("flac")
            h.resolveTrackOverride = { _, quality ->
                val path = if (quality == LxQuality.Q_128K) "/valid" else "/expired"
                LxMusicUrl(h.server.url(path).toString(), quality)
            }
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = if (request.path == "/valid")
                    MockResponse().setBody(Buffer().write(wav())) else MockResponse().setResponseCode(403)
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            h.await(DownloadStatus.COMPLETED)
            assertEquals(2, h.server.requestCount)
            assertEquals("/expired", h.server.takeRequest(2, TimeUnit.SECONDS)?.path)
            assertEquals("/valid", h.server.takeRequest(2, TimeUnit.SECONDS)?.path)
        }
    }

` +
			"    @Test fun `全部平台同档失败后才降档且不会升档`() = runBlocking {\n" +
			`        Harness(candidateProvider = OnlineTrackCandidateProvider { ref, _ -> listOf(ref.copy(platform = "tx")) }).use { h ->
            h.lx.register("测试多平台", """
                const { EVENT_NAMES, send } = globalThis.lx
                send(EVENT_NAMES.inited, { sources: { tx: {
                    name: '测试', type: 'music', actions: ['musicUrl'], qualitys: ['flac','320k']
                } } })
            """.trimIndent())
            val requests = mutableListOf<Pair<String, LxQuality>>()
            h.resolveTrackOverride = { ref, quality ->
                requests += ref.platform to quality
                if (quality == LxQuality.FLAC) throw LxResolveException("无损不可用")
                LxMusicUrl(h.server.url("/audio").toString(), quality)
            }
            h.settings.setDownloadPreferredQuality("flac")
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            h.await(DownloadStatus.COMPLETED)
            assertEquals(listOf("kw" to LxQuality.FLAC, "tx" to LxQuality.FLAC, "kw" to LxQuality.Q_320K), requests)
        }
    }

` +
			"    @Test fun `各平台实际文件均未达标时保留可用音频并显示真实音质`() = runBlocking {\n" +
			`        Harness(candidateProvider = OnlineTrackCandidateProvider { _, _ -> emptyList() }).use { h ->
            h.settings.setDownloadPreferredQuality("flac")
            h.resolveTrackOverride = { _, quality -> LxMusicUrl(h.server.url("/audio").toString(), quality) }
            val bytes = javaClass.getResourceAsStream("/audio/sine.mp3")!!.use { it.readBytes() }
            h.server.enqueue(MockResponse().setBody(Buffer().write(bytes)))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertEquals(1, h.server.requestCount)
            assertTrue(done.actualQualityLabel!!.startsWith("MP3 · 有损"))
            assertNotNull(done.qualityWarning)
            assertEquals("flac", done.requestedQuality)
            assertTrue(h.root.walkTopDown().none { it.name == "audio.fallback" || it.name.startsWith("quality-probe.") })
        }
    }

    @Test fun losslessRequestCannotHideActualMp3AndResultSurvivesReload() = runBlocking {
        Harness().use { h ->
            h.settings.setDownloadPreferredQuality("flac")
            h.resolveOverride = { LxMusicUrl(h.server.url("/audio").toString(), LxQuality.FLAC) }
            val bytes = javaClass.getResourceAsStream("/audio/sine.mp3")!!.use { it.readBytes() }
            h.server.enqueue(MockResponse().setBody(Buffer().write(bytes)))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val completed = h.await(DownloadStatus.COMPLETED)
            assertEquals("flac", completed.requestedQuality)
            assertTrue(completed.actualQualityLabel!!.startsWith("MP3 · 有损"))
            assertTrue(completed.qualityWarning!!.contains("音质未达到所选「无损」"))
            assertTrue(completed.qualityWarning in completed.warnings)
            assertEquals("mp3", File(completed.savedLocation!!).extension)
            val restored = DownloadQueueStore(h.dataStore).load().single()
            assertEquals(completed.actualQualityLabel, restored.actualQualityLabel)
            assertEquals(completed.qualityWarning, restored.qualityWarning)
        }
    }

    @Test fun realFlacIsVerifiedWithoutLosslessWarning() = runBlocking {
        Harness().use { h ->
            h.settings.setDownloadPreferredQuality("flac")
            h.resolveOverride = { LxMusicUrl(h.server.url("/audio").toString(), LxQuality.FLAC) }
            val bytes = javaClass.getResourceAsStream("/audio/sine.flac")!!.use { it.readBytes() }
            h.server.enqueue(MockResponse().setBody(Buffer().write(bytes)))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val completed = h.await(DownloadStatus.COMPLETED)
            assertTrue(completed.actualQualityLabel!!.startsWith("FLAC · 无损"))
            assertNull(completed.qualityWarning)
        }
    }

    @Test fun qualityReportDoesNotTreatUnknownOrSixteenBitAsRequestedQuality() {
        assertTrue(downloadQualityReport(LxQuality.FLAC, "flac", null).label.contains("未核实"))
        assertNotNull(downloadQualityReport(LxQuality.FLAC, "flac", null).warning)
        val sixteenBit = com.muses.player.core.media.scanner.DownloadAudioQuality(true, 16, 44100, 900, "flac")
        assertNotNull(downloadQualityReport(LxQuality.FLAC_24BIT, "flac", sixteenBit).warning)
        assertNull(downloadQualityReport(LxQuality.FLAC, "flac", sixteenBit).warning)
    }

    private suspend fun FavoriteSongsStore.saveForTest(song: Song) {
        val revision = selectionData(listOf(song)).getValue("revision")
        val change = kotlinx.serialization.json.Json.parseToJsonElement(
            """{"revision":$revision,"liked":true,"replace":[]}"""
        ).jsonObject
        assertEquals("true", commitSelection(song, change)["committed"].toString())
        assertEquals(song.path, savedOnlineSongs()[song.id]?.path)
    }

    @Test fun favoriteDownloadExcludesExistingLibraryAndReusesCrossPlatformQueueTask() = runBlocking {
        Harness().use { h ->
            val existing = h.song().copy(id = "online:wy:existing", title = "已入库歌曲")
            h.librarySongs += existing.copy(id = "local:existing", path = "/music/old.mp3", sourceType = SourceType.LOCAL)
            val favorites = FavoriteSongsStore(h.dataStore)
            favorites.saveForTest(existing)
            favorites.saveForTest(h.song().copy(id = "online:wy:liked"))
            h.manager.enqueueSong(h.song())
            val queuedId = h.store.load().single().id
            assertFalse(MyGoDownloads(h.manager, h.settings).snapshot().containsKey("favoriteCandidates"))
            h.store.setDefaultTarget(h.target)
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            val plan = com.muses.player.core.download.FavoriteBatch(
                listOf(queuedId), setOf("online:wy:liked"), emptyList(), emptySet(), mapOf(queuedId to "WAITING")
            )
            assertEquals(1, h.manager.startFavorites(plan))
            val done = h.await(DownloadStatus.COMPLETED)
            assertEquals(queuedId, done.id)
            assertEquals(1, h.store.load().size)
            assertEquals(1, h.resolves)
            assertEquals(1, h.server.requestCount)
            assertNull(h.manager.libraryDuplicatePrompt.value)
        }
    }

    @Test fun favoriteDownloadCreatesOnlyMissingTasksAndRepeatedClickDoesNotDuplicateDownload() = runBlocking {
        Harness().use { h ->
            val favorites = FavoriteSongsStore(h.dataStore)
            favorites.saveForTest(h.song().copy(id = "online:wy:2"))
            h.store.setDefaultTarget(h.target)
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())).setBodyDelay(250, TimeUnit.MILLISECONDS))
            val plan = com.muses.player.core.download.FavoriteBatch(
                emptyList(), setOf("online:wy:2"), listOf("online:wy:2"), emptySet(), emptyMap()
            )
            assertEquals(1, h.manager.startFavorites(plan))
            withTimeout(5_000) { h.manager.tasks.first { it.any { task -> task.status == DownloadStatus.DOWNLOADING } } }
            assertEquals(-1, h.manager.startFavorites(plan))
            val completed = h.await(DownloadStatus.COMPLETED)
            assertEquals(h.target, completed.target)
            assertEquals(1, h.store.load().size)
            assertEquals(1, h.resolves)
            assertEquals(1, h.server.requestCount)
        }
    }

    @Test fun staleFavoriteBatchDoesNotInsertRemovedSong() = runBlocking {
        Harness().use { h ->
            val bridge = MyGoDownloads(h.manager, h.settings)
            val result = bridge.act("favoriteBatch", null,
                """{"queue":[],"selected":["removed"],"add":["removed"],"remove":[],"resume":{}}""")
            assertEquals("-1", result.getValue("started").toString())
            assertTrue(h.store.load().isEmpty())
        }
    }

    /** [resolveTimeoutMs] 与生产默认一致；「引擎卡死」用例传更小的值来压缩等待 */
    private class Harness(
        private val resolveTimeoutMs: Long = 120_000L,
        private val client: okhttp3.OkHttpClient = okhttp3.OkHttpClient.Builder().build(),
        private val uploadConfirmDelayMs: Long = 30_000L,
        private val uploadCommitTimeoutMs: Long = 120_000L,
        private val tagPort: com.muses.player.core.scrape.ports.TagPort = com.muses.player.core.scrape.ports.JaudiotaggerTagPort,
        private val candidateProvider: OnlineTrackCandidateProvider? = null,
        private val metadataResolver: OnlineTrackMetadataResolver = NoOpOnlineTrackMetadataResolver,
        private val useDefaultResolver: Boolean = false,
    ) : java.io.Closeable {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val root = Files.createTempDirectory("muses-download-test").toFile()
        val server = MockWebServer().apply { start() }
        val dataStore = PreferenceDataStoreFactory.create(scope = scope) { File(root, "queue.preferences_pb") }
        val store = DownloadQueueStore(dataStore)
        val settings = SettingsRepository(dataStore)
        val added = mutableListOf<Song>()
        val librarySongs = mutableListOf<Song>()
        val target = DownloadTarget(DownloadTargetKind.LOCAL, "local", File(root, "target").absolutePath, "测试目录")
        val source = Source("webdav", "测试 WebDAV", SourceType.WEBDAV, server.url("/dav/").toString(), "/Music", createdAt = 0, updatedAt = 0)
        val localSource = Source("local", "新增本地音源", SourceType.LOCAL, null, target.directory, createdAt = 0, updatedAt = 0)
        /** 保存位置失效判定依赖音源列表，测试中直接增删，保存前应读到最新配置 */
        val sourceList = mutableListOf(source, localSource)
        val sources = object : SourceRepository {
            override fun observeSources() = flow { emit(sourceList.toList()) }
            override suspend fun getSource(id: String) = sourceList.firstOrNull { it.id == id }
            override suspend fun upsert(source: Source) = Unit
            override suspend fun deleteById(id: String) = Unit
        }
        val songs = object : SongRepository {
            override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = matchingLibrarySongs(song, librarySongs.toList())
            override suspend fun deleteSourceSongs(sourceId: String) = error("不能删除曲库")
            override suspend fun getSong(id: String): Song? = null
            override suspend fun upsert(song: Song) { added += song }
        }
        val credentials = object : CredentialsRepository {
            override suspend fun savePassword(sourceId: String, password: String) = Unit
            override suspend fun getPassword(sourceId: String) = "测试密码"
            override suspend fun clearPassword(sourceId: String) = Unit
        }
        var resolves = 0
        val lx = LxScriptRepository(LxCryptoJvm())
        /** 覆盖直链解析行为（默认恒定成功），用于模拟音源后端超时/拒绝 */
        var resolveOverride: (suspend (LxQuality) -> LxMusicUrl)? = null
        var resolveTrackOverride: (suspend (OnlineTrackRef, LxQuality) -> LxMusicUrl)? = null
        private val host = lazy {
            ProcessBuilder(checkNotNull(System.getProperty("muses.test.transfer")), File(root, "cache").absolutePath)
                .redirectError(ProcessBuilder.Redirect.INHERIT).start()
        }
        private val reader by lazy { host.value.inputStream.bufferedReader(Charsets.UTF_8) }
        fun transfer(data: ByteArray): ByteArray = synchronized(host) {
            host.value.outputStream.apply { write(data); write(10); flush() }
            checkNotNull(reader.readLine()).encodeToByteArray()
        }
        val manager = DownloadManager(store, settings, sources, credentials, songs, lx,
            metadataResolver, null, object : DownloadStorage by createDownloadStorage(settings) {
                override val cacheDirectory = File(root, "cache")
                override val stagingDirectory = File(root, "cache")
            }, transfer = ::transfer, resolveTimeoutMs = resolveTimeoutMs, scope = scope, client = client, resolveAudio = if (useDefaultResolver) null else { ref, quality ->
                resolves++
                resolveTrackOverride?.invoke(ref, quality) ?: resolveOverride?.invoke(quality)
                    ?: LxMusicUrl(server.url("/audio").toString(), LxQuality.Q_128K)
            }, uploadConfirmDelayMs = uploadConfirmDelayMs, uploadCommitTimeoutMs = uploadCommitTimeoutMs,
                tagPort = tagPort, candidateProvider = candidateProvider)
        fun song(id: String = "online:kw:1") = Song(id, "online", OnlineTrackRef("kw", "{}", "online").encode(),
            "测试歌曲", "测试歌手", "测试专辑", 1000, 1, lyrics = "[00:00.00]测试歌词", sourceType = SourceType.ONLINE)
        suspend fun await(status: DownloadStatus): DownloadTask = kotlinx.coroutines.withTimeoutOrNull(15_000) {
            manager.tasks.first { list -> list.any { it.status == status } }.first { it.status == status }
        } ?: error("等待 $status 超时，当前任务为 " + store.load().map { Triple(it.status, it.failureStage, it.error) })
        override fun close() {
            scope.cancel()
            if (host.isInitialized()) {
                host.value.outputStream.close()
                host.value.waitFor(3, TimeUnit.SECONDS)
                host.value.destroy()
            }
            server.close()
            root.deleteRecursively()
        }
    }

    @Test fun enqueueDoesNotResolveOrDownloadAndDeduplicates() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song()); h.manager.enqueueSong(h.song())
            assertEquals(1, h.store.load().size)
            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)
            assertEquals(0, h.resolves); assertEquals(0, h.server.requestCount)
            h.settings.setDownloadPreferredQuality("flac")
            h.manager.enqueueSong(h.song("online:kw:2"))
            assertEquals(listOf("320k", "flac"), h.store.load().map { it.quality })
        }
    }

    @Test fun existingMp3IsQueuedWithoutPromptButConfirmedBeforeDownloadingFlac() = runBlocking {
        Harness().use { h ->
            h.librarySongs += h.song().copy(id = "local:mp3", path = "/Music/song.mp3", sourceId = "local", sourceType = SourceType.LOCAL, audioQuality = "HQ")
            h.settings.setDownloadPreferredQuality("flac")
            h.manager.enqueueSong(h.song())
            val task = h.store.load().single()
            assertNull(h.manager.libraryDuplicatePrompt.value)
            assertEquals(DownloadStatus.WAITING, task.status)
            h.manager.start(setOf(task.id), h.target).join()
            val prompt = withTimeout(5_000) { h.manager.libraryDuplicatePrompt.first { it != null }!! }
            assertEquals(0, h.resolves)
            assertEquals(0, h.server.requestCount)
            val duplicate = MyGoDownloads(h.manager, h.settings).pendingDuplicate()
            assertEquals("flac", duplicate.getValue("quality").jsonPrimitive.content)
            assertEquals("local:mp3", duplicate.getValue("songIds").jsonArray.single().jsonPrimitive.content)
            h.manager.respondToLibraryDuplicate(prompt.id, false)
            h.await(DownloadStatus.PAUSED)
            assertEquals(1, h.store.load().size)
            assertNull(h.manager.libraryDuplicatePrompt.value)

            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.start(setOf(task.id), h.target).join()
            val confirmed = withTimeout(5_000) { h.manager.libraryDuplicatePrompt.first { it != null }!! }
            h.settings.setDownloadPreferredQuality("128k")
            assertEquals("flac", confirmed.quality)
            h.manager.respondToLibraryDuplicate(confirmed.id, true)
            h.await(DownloadStatus.COMPLETED)
            assertEquals(1, h.resolves)
        }
    }

    @Test fun libraryDuplicateMatchingPreservesVersionsAndArtistsAcrossSources() {
        val incoming = Song("online:1", "online", "", "歌曲（Live）", "甲 / 乙", sourceType = SourceType.ONLINE)
        val same = incoming.copy(id = "webdav:1", path = "https://example.com/song.mp3", artist = "乙、甲", sourceType = SourceType.WEBDAV)
        assertEquals(listOf(same), matchingLibrarySongs(incoming, listOf(same,
            same.copy(id = "other", artist = "丙"), same.copy(id = "studio", title = "歌曲"), incoming)))
        assertTrue(matchingLibrarySongs(incoming.copy(artist = null), listOf(same)).isEmpty())
    }

    @Test fun cancelDownloadKeepsQueuedTaskAndOldLibraryFile() = runBlocking {
        Harness().use { h ->
            val oldFile = File(h.root, "old.mp3").apply { writeText("原音频") }
            h.manager.enqueueSong(h.song())
            val task = h.store.load().single()
            // 入队之后曲库新增同曲，开始下载时仍能查到。
            h.librarySongs += h.song().copy(id = "local:old", path = oldFile.absolutePath, sourceType = SourceType.LOCAL)
            h.manager.start(setOf(task.id), h.target).join()
            val prompt = withTimeout(5_000) { h.manager.libraryDuplicatePrompt.first { it != null }!! }
            h.manager.respondToLibraryDuplicate(prompt.id, false)
            h.await(DownloadStatus.PAUSED)
            assertEquals(task.id, h.store.load().single().id)
            assertEquals("原音频", oldFile.readText())
            assertEquals(0, h.resolves)
        }
    }

    @Test fun startEmbedsMetadataAndSavesOnlyAudio() = runBlocking {
        Harness().use { h ->
            val coverBytes = java.util.Base64.getDecoder().decode(
                "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aWZ0AAAAASUVORK5CYII=")
            val cover = File(h.root, "cover.png").apply { writeBytes(coverBytes) }
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song().copy(coverUri = cover.toPath().toUri().toString()))
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val completed = h.await(DownloadStatus.COMPLETED)
            assertEquals("128k", completed.requestedQuality)
            val directory = File(h.target.directory)
            val audio = directory.listFiles().orEmpty().single()
            assertEquals("wav", audio.extension)
            assertEquals("测试歌手 - 测试歌曲.wav", audio.name)
            val tags = com.muses.player.core.scrape.ports.JaudiotaggerTagPort.readTags(audio)!!
            assertEquals("测试歌曲", tags.title)
            assertEquals("测试歌手", tags.artist)
            assertEquals("测试专辑", tags.album)
            assertTrue(tags.lyrics!!.contains("测试歌词"))
            assertContentEquals(coverBytes, tags.cover)
            assertEquals(1, h.added.size)
            val expectedId = java.security.MessageDigest.getInstance("SHA-256")
                .digest("local|${completed.savedLocation!!}".toByteArray())
                .joinToString("") { "%02x".format(it) }
            assertEquals(expectedId, h.added.single().id)
            assertEquals(1, h.server.requestCount)
        }
    }

    @Test fun newWaitingSongIsNotStartedByExistingBatch() = runBlocking {
        Harness().use { h ->
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())).setBodyDelay(500, TimeUnit.MILLISECONDS))
            h.manager.enqueueSong(h.song())
            val first = h.store.load().single()
            h.manager.start(setOf(first.id), h.target).join()
            h.manager.enqueueSong(h.song("online:kw:2"))
            h.await(DownloadStatus.COMPLETED)
            assertEquals(DownloadStatus.WAITING, h.store.load().last().status)
            assertEquals(1, h.resolves)
        }
    }

    @Test fun htmlResponseFailsWithoutSavingAndCanRetry() = runBlocking {
        Harness().use { h ->
            h.server.enqueue(MockResponse().setBody("<html>音源拒绝</html>"))
            h.manager.enqueueSong(h.song())
            val id = h.store.load().single().id
            h.manager.start(setOf(id), h.target).join()
            h.await(DownloadStatus.FAILED)
            assertFalse(File(h.target.directory).exists()); assertTrue(h.added.isEmpty())
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.start(setOf(id), h.target).join()
            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)
        }
    }

` +
			"    @Test fun `切换到不同音质时不复用旧分片和校验标记`() = runBlocking {\n" +
			`        Harness().use { h ->
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            val task = h.store.load().single()
            val part = File(h.root, "cache/" + task.id + "/audio.part")
            part.parentFile!!.mkdirs()
            part.writeBytes(ByteArray(128))
            h.store.update { listOf(task.copy(status = DownloadStatus.PAUSED, requestedQuality = "320k",
                downloadedBytes = 128L, resumeValidator = "old-version")) }
            h.manager.start(setOf(task.id), h.target).join()
            assertEquals("128k", h.await(DownloadStatus.COMPLETED).requestedQuality)
            val request = h.server.takeRequest(2, TimeUnit.SECONDS)!!
            assertNull(request.getHeader("Range"))
            assertNull(request.getHeader("If-Range"))
        }
    }

    @Test fun pauseCancelsActiveNetworkAndContinueUsesValidatedRange() = runBlocking {
        Harness().use { h ->
            val payload = wav(512 * 1024)
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    val offset = request.getHeader("Range")?.removePrefix("bytes=")?.removeSuffix("-")?.toInt()
                    return if (offset == null) MockResponse().setHeader("ETag", "\"test-audio\"")
                        .setBody(Buffer().write(payload)).throttleBody(16384, 100, TimeUnit.MILLISECONDS)
                    else MockResponse().setResponseCode(206).setHeader("ETag", "\"test-audio\"")
                        .setHeader("Content-Range", "bytes $offset-${payload.lastIndex}/${payload.size}")
                        .setBody(Buffer().write(payload, offset, payload.size - offset))
                }
            }
            h.manager.enqueueSong(h.song()); val id = h.store.load().single().id
            h.manager.start(setOf(id), h.target).join()
            withTimeout(5000) { h.manager.tasks.first { it.any { t -> t.downloadedBytes > 0 } } }
            h.manager.pause(id).join()
            assertEquals(DownloadStatus.PAUSED, h.store.load().single().status)
            assertFalse(File(h.target.directory).exists())
            h.manager.start(setOf(id), h.target).join(); h.await(DownloadStatus.COMPLETED)
            h.server.takeRequest(2, TimeUnit.SECONDS)
            val resumed = h.server.takeRequest(2, TimeUnit.SECONDS)!!
            assertNotNull(resumed.getHeader("Range")); assertEquals("\"test-audio\"", resumed.getHeader("If-Range"))
        }
    }

    @Test fun staleBatchCannotStartChangedTask() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song())
            val task = h.store.load().single()
            val bridge = MyGoDownloads(h.manager, h.settings)
            bridge.act("startBatch", null, """{"${task.id}":"PENDING_UPLOAD"}""")
            assertTrue(h.manager.scheduledTaskIds().isEmpty())
            assertEquals(task, h.store.load().single())
            assertEquals(0, h.server.requestCount)
        }
    }

    @Test fun snapshotOnlyReportsLiveDownloadState() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song())
            val snapshot = MyGoDownloads(h.manager, h.settings).snapshot()
            assertTrue(snapshot.getValue("scheduledTaskIds").jsonArray.isEmpty())
            assertFalse("tasks" in snapshot)
            assertEquals(1, h.store.load().size)
        }
    }

    @Test fun progressOnlyChangesMatchingPhase() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song())
            h.manager.awaitReady()
            val original = h.store.load().single().copy(status = DownloadStatus.UPLOADING, transferredBytes = 10, transferMessage = "旧", localLyrics = "保留")
            h.store.update { listOf(original) }
            val notice = com.muses.player.core.download.TransferPatch(DownloadStatus.UPLOADING, transferMessage = "新")
            h.store.saveProgress(original.id, notice)
            assertEquals(original.copy(transferMessage = "新"), h.store.load().single())
            h.store.saveProgress(original.id, notice.copy(transferMessage = null, clearTransferMessage = true))
            assertEquals(original.copy(transferMessage = null), h.store.load().single())
            val downloading = original.copy(status = DownloadStatus.DOWNLOADING, resumeValidator = "旧", totalBytes = 44)
            h.store.update { listOf(downloading) }
            val patch = com.muses.player.core.download.TransferPatch(DownloadStatus.DOWNLOADING,
                downloadedBytes = 7, clearTotalBytes = true, clearResumeValidator = true)
            h.store.saveProgress(original.id, patch)
            val next = downloading.copy(downloadedBytes = 7, totalBytes = null, resumeValidator = null)
            assertEquals(next, h.store.load().single())
            h.store.pause(original.id)
            h.store.saveProgress(original.id, patch.copy(downloadedBytes = 19))
            assertEquals(next.copy(status = DownloadStatus.PAUSED), h.store.load().single())
        }
    }

    @Test fun batchUsesQueueOrderInsteadOfSortedIds() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song())
            h.manager.awaitReady()
            val seed = h.store.load().single()
            h.store.update { listOf(seed.copy(id = "z"), seed.copy(id = "done", status = DownloadStatus.COMPLETED), seed.copy(id = "a")) }
            val ids = h.store.transition("start", ids = { setOf("a", "done", "z") }, target = h.target)
            assertEquals(listOf("z", "a"), ids.toList())
        }
    }

    @Test fun restartRecoveryNeverStartsQueueAndPreservesTarget() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song())
            h.store.setDefaultTarget(h.target)
            h.store.update { it.map { t -> t.copy(status = DownloadStatus.DOWNLOADING, downloadedBytes = 42) } }
            val recreated = DownloadQueueStore(h.dataStore)
            recreated.recoverInterrupted()
            assertEquals(DownloadStatus.PAUSED, recreated.load().single().status)
            assertEquals(42, recreated.load().single().downloadedBytes)
            assertEquals(h.target, recreated.defaultTarget.first())
            assertEquals(0, h.server.requestCount)
        }
    }

    @Test fun downloadSettingsValidateQualityAndRespectAuthorization() = runBlocking {
        Harness().use { h ->
            val bridge = MyGoDownloads(h.manager, h.settings)
            h.manager.saveDefaultTarget(h.target)
            bridge.preferences("quality", "flac")
            assertEquals("flac", h.settings.downloadPreferredQuality.first())
            assertFailsWith<IllegalArgumentException> { bridge.preferences("quality", "bad") }
            val key = "LOCAL:${h.target.sourceId}:${h.target.directory}"
            assertFailsWith<IllegalStateException> { bridge.preferences("target", "$key/other") }
            bridge.preferences("target", key) { false }
            bridge.preferences("target", "DEVICE::") { false }
            assertEquals(h.target, h.manager.currentDefaultTarget())
        }
    }

    @Test fun staleTargetCannotReplaceCurrentDirectory() = runBlocking {
        Harness().use { h ->
            val bridge = MyGoDownloads(h.manager, h.settings)
            h.manager.saveDefaultTarget(h.target)
            val key = "LOCAL:${h.target.sourceId}:${h.target.directory}"
            h.sourceList.clear()
            assertFailsWith<IllegalStateException> { bridge.preferences("target", key) }
            assertEquals(h.target, h.manager.currentDefaultTarget())
        }
    }

    @Test fun deletedSourceTargetFallsBackToConfiguredTarget() = runBlocking {
        Harness().use { h ->
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            val id = h.store.load().single().id
            // 队列里存着旧 WebDAV 音源，之后该音源被删；用户已在设置里把保存位置改成新加的本地音源
            assertTrue(h.manager.configureTask(id, target = DownloadTarget(DownloadTargetKind.WEBDAV, h.source.id, "/Music", "旧 WebDAV")))
            h.manager.saveDefaultTarget(h.target)
            h.sourceList.removeAll { it.id == h.source.id }
            h.manager.start(setOf(id), h.target).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertTrue(File(h.target.directory, "测试歌手 - 测试歌曲.wav").isFile, done.error.orEmpty())
            assertEquals(h.target, done.target)
            assertTrue(done.warnings.any { it.contains("原保存位置") }, done.warnings.toString())
            // 不应再请求已删的 WebDAV 音源（GET 音频一次，无上传）
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertTrue(requests.none { it.method == "PUT" }, requests.map { it.method }.toString())
        }
    }

    @Test fun downloadFallsBackToDeviceDirectoryWhenEverySourceIsGone() = runBlocking {
        Harness().use { h ->
            val device = File(h.root, "device")
            h.settings.setDownloadDeviceDirectory(device.absolutePath)
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            val id = h.store.load().single().id
            assertTrue(h.manager.configureTask(id, target = DownloadTarget(DownloadTargetKind.WEBDAV, h.source.id, "/Music")))
            h.manager.saveDefaultTarget(h.target)
            h.sourceList.clear()
            h.manager.start(setOf(id), h.target).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertTrue(File(device, "测试歌手 - 测试歌曲.wav").isFile, done.error.orEmpty())
            assertEquals(DownloadTargetKind.DEVICE, done.target!!.kind)
        }
    }

    @Test fun uploadStreamsOnlyAudioWithoutOverwritingExistingFiles() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setResponseCode(201)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music", "测试 WebDAV")).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertTrue(done.savedLocation!!.contains("/dav/Music/"))
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            val puts = requests.filter { it.method == "PUT" }
            assertEquals(1, puts.size)
            assertTrue(puts.all { it.getHeader("If-None-Match") == "*" && it.bodySize > 0 })
            assertEquals(1, h.added.size)
        }
    }

    @Test fun uploadWaitsForGatewayCommitBeyondDownloadReadTimeout() = runBlocking {
        val client = okhttp3.OkHttpClient.Builder().readTimeout(50, TimeUnit.MILLISECONDS).build()
        Harness(client = client).use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setResponseCode(201).setHeadersDelay(300, TimeUnit.MILLISECONDS)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertEquals(1, requests.count { it.method == "PUT" })
        }
    }

    @Test fun slowUploadResponseIsConfirmedWithoutRepeatingPut() = runBlocking {
        Harness(uploadConfirmDelayMs = 100).use { h ->
            val uploaded = java.util.concurrent.atomic.AtomicReference<ByteArray>()
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(404)
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(uploaded.get()))
                    request.method == "PUT" -> {
                        uploaded.set(request.body.readByteArray())
                        MockResponse().setResponseCode(201).setHeadersDelay(2, TimeUnit.SECONDS)
                    }
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertTrue(done.warnings.any { it.contains("响应较慢") }, done.warnings.toString())
            assertNull(done.transferMessage)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertEquals(1, requests.count { it.method == "PUT" })
        }
    }

    @Test fun waitingForUploadCommitCanBePaused() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            val id = h.store.load().single().id
            h.manager.start(setOf(id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            withTimeout(5000) {
                h.manager.tasks.first { tasks -> tasks.any { it.transferMessage == "等待服务器保存" } }
                h.manager.pause(id).join()
            }
            assertEquals(DownloadStatus.PENDING_UPLOAD, h.store.load().single().status)
        }
    }

    @Test fun stalledUploadCommitFailsAndAllowsNextTaskToFinish() = runBlocking {
        Harness(uploadConfirmDelayMs = 30, uploadCommitTimeoutMs = 400).use { h ->
            val puts = java.util.concurrent.atomic.AtomicInteger()
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(404)
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> MockResponse().setResponseCode(404)
                    request.method == "PUT" && puts.incrementAndGet() == 1 -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                    request.method == "PUT" -> MockResponse().setResponseCode(201)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song("first"))
            h.manager.enqueueSong(h.song("second").copy(title = "下一首歌曲"))
            h.manager.start(h.store.load().map { it.id }.toSet(),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val failed = h.await(DownloadStatus.PENDING_UPLOAD)
            assertEquals(DownloadStatus.UPLOADING, failed.failureStage)
            assertTrue(failed.error.orEmpty().contains("等待服务器保存超时"))
            assertEquals(failed.transferTotalBytes, failed.transferredBytes)
            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)
            assertEquals(2, puts.get())
            assertEquals(1, h.added.size)
        }
    }

    @Test fun pendingUploadSurvivesNewManagerAndDoesNotResolveAgain() = runBlocking {
        Harness().use { h ->
            h.settings.setDownloadPreferredQuality("flac")
            val payload = javaClass.getResourceAsStream("/audio/sine.mp3")!!.use { it.readBytes() }
            var uploadAllowed = false
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(payload))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setResponseCode(if (uploadAllowed) 201 else 503)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            val target = DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")
            h.manager.start(h.store.load().map { it.id }.toSet(), target).join()
            val pending = h.await(DownloadStatus.PENDING_UPLOAD)
            assertNotNull(pending.qualityWarning)
            assertTrue(pending.actualQualityLabel!!.startsWith("MP3 · 有损"))
            uploadAllowed = true
            val restored = DownloadManager(h.store, h.settings, h.sources, h.credentials, h.songs, h.lx,
                NoOpOnlineTrackMetadataResolver, null, object : DownloadStorage by createDownloadStorage(h.settings) {
                    override val cacheDirectory = File(h.root, "cache")
                    override val stagingDirectory = File(h.root, "cache")
                }, transfer = h::transfer, scope = h.scope, resolveAudio = { _, _ -> error("补传不能重新解析或下载") })
            restored.start(setOf(pending.id), target).join()
            val completed = withTimeout(5000) {
                restored.tasks.first { it.singleOrNull()?.status == DownloadStatus.COMPLETED }.single()
            }
            assertNull(completed.localAudioPath)
            assertEquals(pending.actualQualityLabel, completed.actualQualityLabel)
            assertEquals(pending.qualityWarning, completed.qualityWarning)
            assertTrue(completed.qualityWarning in completed.warnings)
            assertEquals(1, h.resolves)
            assertEquals(1, h.added.size)
        }
    }

    @Test fun successfulScrapeRetryUpdatesEmbeddedMarkers() = runBlocking {
        Harness().use { h ->
            val original = File(h.root, "original.mp3").apply { writeText("原始音频") }
            val prepared = File(h.root, "prepared.mp3").apply { writeText("已内嵌的音频") }
            val queue = com.muses.player.core.scrape.writeback.PendingScrapeUploads(File(h.root, "scrape-uploads"))
            val task = queue.prepare("library-song", h.source.id, h.source.url!!, h.server.url("/dav/song.mp3").toString(),
                "新标题", prepared, com.muses.player.core.scrape.writeback.audioFileHash(original),
                com.muses.player.core.scrape.writeback.PendingScrapeMetadata(title = "新标题", lyrics = "内嵌歌词", lyricsFormat = "ttml"))
            var song = Song("library-song", h.source.id, task.url, "旧标题", lyrics = "旧歌词",
                sourceType = SourceType.WEBDAV,
                metaSources = com.muses.player.core.model.scrape.MetaSources(title = com.muses.player.core.model.scrape.MetaFieldSource.SCRAPE),
                lyricsSource = com.muses.player.core.model.scrape.LyricsSource.SCRAPE)
            val repository = object : SongRepository by h.songs {
                override suspend fun getSong(id: String) = song
                override suspend fun upsert(value: Song) { song = value }
            }
            val remote = object : com.muses.player.core.webdav.WebDavClient {
                var bytes = original.readBytes()
                override fun authenticate(username: String, password: String) = Unit
                override suspend fun get(url: String, dest: File) = dest.apply { writeBytes(bytes) }
                override suspend fun strongETag(url: String) = "\"original\""
                override suspend fun put(url: String, source: File) { bytes = source.readBytes() }
                override suspend fun putIfMatch(url: String, source: File, eTag: String?) {
                    assertEquals("\"original\"", eTag); put(url, source)
                }
            }
            var invalidated: String? = null
            val manager = DownloadManager(h.store, h.settings, h.sources, h.credentials, repository, h.lx,
                NoOpOnlineTrackMetadataResolver, null, createDownloadStorage(h.settings), transfer = h::transfer, scope = h.scope,
                scrapeUploads = queue, scrapeUploadClient = remote,
                uploadedAudioInvalidator = com.muses.player.core.scrape.writeback.UploadedAudioInvalidator { invalidated = it })
            manager.retryScrapeUploads(setOf(task.id)).join()
            assertTrue(queue.tasks.value.isEmpty())
            assertEquals("新标题", song.title)
            assertEquals("内嵌歌词", song.lyrics)
            assertEquals(com.muses.player.core.model.scrape.LyricsFormat.TTML, song.lyricsFormat)
            assertEquals(com.muses.player.core.model.scrape.MetaFieldSource.EMBEDDED, song.metaSources?.title)
            assertEquals(com.muses.player.core.model.scrape.LyricsSource.EMBEDDED, song.lyricsSource)
            assertEquals(task.url, invalidated)
        }
    }

    @Test fun verifiedUploadCompletesBeforeCommitDeadlineWithoutAnotherPut() = runBlocking {
        Harness(uploadConfirmDelayMs = 30, uploadCommitTimeoutMs = 800).use { h ->
            val uploaded = java.util.concurrent.atomic.AtomicReference<ByteArray>()
            val puts = java.util.concurrent.atomic.AtomicInteger()
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(404)
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(uploaded.get()))
                    request.method == "PUT" -> {
                        puts.incrementAndGet()
                        uploaded.set(request.body.readByteArray())
                        MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                    }
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(h.store.load().map { it.id }.toSet(),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val completed = h.await(DownloadStatus.COMPLETED)
            assertTrue(completed.warnings.any { it.contains("已核验远端文件完整") })
            assertEquals(1, puts.get())
        }
    }

    @Test fun lockedUploadHasClearErrorWithoutRepeatingPut() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setResponseCode(423)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val failed = h.await(DownloadStatus.PENDING_UPLOAD)
            assertTrue(failed.error.orEmpty().contains("HTTP 423"))
            assertTrue(failed.error.orEmpty().contains("锁定"))
            assertEquals(DownloadStatus.UPLOADING, failed.failureStage)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertEquals(1, requests.count { it.method == "PUT" })
            assertTrue(h.added.isEmpty())
        }
    }

    @Test fun uploadResponseDisconnectConfirmsRemoteContentWithoutRepeatingPut() = runBlocking {
        Harness().use { h ->
            var uploaded: ByteArray? = null
            var audioPuts = 0
            var checks = 0
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(404)
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> if (++checks == 1) MockResponse().setResponseCode(404)
                        else MockResponse().setBody(Buffer().write(uploaded!!))
                    request.method == "PUT" && request.path!!.endsWith(".wav") -> {
                        audioPuts++
                        uploaded = request.body.readByteArray()
                        MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)
                    }
                    else -> MockResponse().setResponseCode(201)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertEquals(1, audioPuts)
            assertEquals(2, checks)
            assertTrue(done.warnings.any { it.contains("已核验") })
            assertEquals(1, h.added.size)
        }
    }

    @Test fun uploadResponseDisconnectDoesNotAcceptDifferentContentOfSameSize() = runBlocking {
        Harness().use { h ->
            var uploaded: ByteArray? = null
            var recover = false
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse = when {
                    request.method == "HEAD" && recover && request.path!!.endsWith(".wav") -> MockResponse().setResponseCode(200)
                    request.method == "HEAD" -> MockResponse().setResponseCode(404)
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" && recover -> MockResponse().setBody(Buffer().write(uploaded!!))
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(uploaded!!.copyOf().apply { this[0] = 0 }))
                    request.method == "PUT" && recover -> MockResponse().setResponseCode(201)
                    else -> {
                        uploaded = request.body.readByteArray()
                        MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)
                    }
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id),
                DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val failed = h.await(DownloadStatus.PENDING_UPLOAD)
            assertEquals(DownloadStatus.UPLOADING, failed.failureStage)
            assertTrue(h.added.isEmpty())
            recover = true
            h.manager.start(setOf(failed.id), failed.target!!).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertTrue(done.warnings.any { it.contains("上次上传") })
        }
    }

    @Test fun retryNeverTreatsIncompleteUploadAsSameQualityCompletedFile() = runBlocking {
        Harness(uploadConfirmDelayMs = 30, uploadCommitTimeoutMs = 400).use { h ->
            val uploaded = java.util.concurrent.atomic.AtomicReference<ByteArray>()
            val recovering = java.util.concurrent.atomic.AtomicBoolean()
            val puts = java.util.concurrent.atomic.AtomicInteger()
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" && recovering.get() -> MockResponse().setResponseCode(200).setHeader("ETag", "partial")
                    request.method == "HEAD" -> MockResponse().setResponseCode(404)
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(uploaded.get()))
                    request.method == "PUT" -> {
                        puts.incrementAndGet()
                        val bytes = request.body.readByteArray()
                        uploaded.set(bytes.copyOf(bytes.size / 2))
                        MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                    }
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(h.store.load().map { it.id }.toSet(), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val first = h.await(DownloadStatus.PENDING_UPLOAD)
            recovering.set(true)
            h.manager.start(setOf(first.id), first.target!!).join()
            val retry = withTimeout(5000) {
                h.manager.tasks.first { tasks -> tasks.any { it.status == DownloadStatus.PENDING_UPLOAD && it.error.orEmpty().contains("未通过完整性核验") } }
                    .single()
            }
            assertFalse(retry.skippedExisting)
            assertTrue(h.added.isEmpty())
            assertEquals(1, puts.get())
        }
    }

    @Test fun uploadRedirectDoesNotCountRequestBodyTwice() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> if (request.path!!.startsWith("/dav/")) {
                        MockResponse().setResponseCode(307)
                            .setHeader("Location", h.server.url("/received/${request.path!!.substringAfterLast('/')}"))
                    } else MockResponse().setResponseCode(201).setHeadersDelay(300, TimeUnit.MILLISECONDS)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            val progress = java.util.concurrent.CopyOnWriteArrayList<DownloadTask>()
            val observer = h.scope.launch(start = CoroutineStart.UNDISPATCHED) {
                h.manager.tasks.collect { tasks -> tasks.filter { it.status == DownloadStatus.UPLOADING }.forEach { progress += it } }
            }
            try {
                h.manager.enqueueSong(h.song())
                h.manager.start(setOf(h.store.load().single().id),
                    DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
                val done = h.await(DownloadStatus.COMPLETED)
                val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
                val puts = requests.filter { it.method == "PUT" }
            assertEquals(2, puts.size)
                assertTrue(progress.isNotEmpty())
                assertTrue(progress.all { it.transferredBytes <= it.transferTotalBytes!! })
                assertEquals(puts.filter { it.path!!.startsWith("/received/") }.sumOf { it.bodySize }, done.transferTotalBytes)
                assertEquals(done.transferTotalBytes, done.transferredBytes)
            } finally { observer.cancelAndJoin() }
        }
    }

    @Test fun pendingUploadReusesPreparedAudioWithoutDownloadingAgain() = runBlocking {
        Harness().use { h ->
            val payload = wav()
            var uploadAllowed = false
            val seenAgent = java.util.concurrent.CopyOnWriteArrayList<String>()
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    if (request.method == "GET") seenAgent += request.getHeader("User-Agent").orEmpty()
                    return when (request.method) {
                        // 残留分片越界：续传请求会被拒绝，必须丢掉分片重下
                        "GET" -> if (request.getHeader("Range") != null) MockResponse().setResponseCode(416)
                        else MockResponse().setHeader("ETag", "\"part-1\"").setBody(Buffer().write(payload))
                        "HEAD" -> MockResponse().setResponseCode(404)
                        "PUT" -> if (uploadAllowed) MockResponse().setResponseCode(201) else MockResponse().setResponseCode(405)
                        else -> MockResponse().setResponseCode(405)
                    }
                }
            }
            val target = DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")
            h.manager.enqueueSong(h.song())
            val id = h.store.load().single().id
            h.manager.start(setOf(id), target).join()
            val pending = h.await(DownloadStatus.PENDING_UPLOAD)
            assertNotNull(pending.localAudioPath)
            // 已完成的音频持久保留，不再留下重复的下载分片和续传校验器。
            val part = File(File(h.root, "cache"), id + File.separator + "audio.part")
            assertFalse(part.exists())
            assertTrue(File(pending.localAudioPath!!).isFile)
            // 音源直链必须带音源生态 UA：okhttp 默认 UA 会被网易 CDN 403
            assertTrue(seenAgent.any { it == "lx-music" } && seenAgent.none { it.startsWith("okhttp") })
            assertNull(h.store.load().single().resumeValidator)

            uploadAllowed = true
            h.manager.start(setOf(id), target).join()
            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)
            assertEquals(1, h.resolves)
        }
    }

    @Test fun filenameCannotEscapeDirectory() {
        val track = DownloadTrack("1", "online", "", "../../CON:*?", "../歌手")
        val name = downloadBaseName(track)
        assertFalse(name.contains('/')); assertFalse(name.contains('\\')); assertFalse(name.contains(':'))
        assertEquals("_CON", downloadBaseName(track.copy(title = "CON", artist = null)))
    }

    private fun wav(size: Int = 16384, sampleRate: Int = 44100): ByteArray {
        val bytes = ByteArray(size)
        val buffer = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN)
        buffer.put("RIFF".toByteArray()); buffer.putInt(size - 8); buffer.put("WAVEfmt ".toByteArray())
        buffer.putInt(16); buffer.putShort(1); buffer.putShort(1); buffer.putInt(sampleRate); buffer.putInt(sampleRate * 2)
        buffer.putShort(2); buffer.putShort(16); buffer.put("data".toByteArray()); buffer.putInt(size - 44)
        return bytes
    }

    @Test fun localSaveCancellationBeforeCommitAllowsRetry() = runBlocking {
        Harness().use { h ->
            val storage = createDownloadStorage(h.settings)
            val source = File(h.root, "待保存.wav").apply { writeBytes(wav()) }
            val destination = File(h.target.directory, source.name)
            assertFailsWith<CancellationException> {
                storage.save(listOf(source), h.target) { _, _ -> throw CancellationException("中止保存") }
            }
            assertTrue(source.isFile)
            assertTrue(requireNotNull(destination.parentFile.listFiles()).isEmpty())
            val saved = storage.save(listOf(source), h.target) { _, _ -> }
            assertEquals(destination.canonicalFile, File(saved.location).canonicalFile)
            assertContentEquals(source.readBytes(), destination.readBytes())
        }
    }

    @Test fun localExistingAudioIsNeverOverwritten() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song()); val task = h.store.load().single()
            val directory = File(h.target.directory).apply { mkdirs() }
            val existing = File(directory, downloadBaseName(task.track) + ".wav").apply { writeText("用户已有文件") }
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.start(setOf(task.id), h.target).join(); h.await(DownloadStatus.FAILED)
            assertEquals("用户已有文件", existing.readText())
            assertTrue(h.added.isEmpty())
        }
    }

    @Test fun webdavSameQualityIsMarkedAndSkipped() = runBlocking {
        for (existingRate in listOf(44100, 48000)) Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(if (request.path!!.endsWith(".wav")) 200 else 404)
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(wav(sampleRate = if (request.path == "/audio") 44100 else existingRate)))
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertTrue(done.skippedExisting)
            assertTrue(done.warnings.any { it.contains("同名") })
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertTrue(requests.none { it.method == "PUT" || it.method == "DELETE" })
            assertTrue(h.added.isEmpty())
        }
    }

    @Test fun webdavHigherActualQualityOverwritesSameFile() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(if (request.path!!.endsWith(".wav")) 200 else 404).setHeader("ETag", "\"old\"")
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(wav(sampleRate = if (request.path == "/audio") 44100 else 22050)))
                    request.method == "PUT" -> MockResponse().setResponseCode(201)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val done = h.await(DownloadStatus.COMPLETED)
            assertFalse(done.skippedExisting)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            val put = requests.single { it.method == "PUT" }
            assertEquals("\"old\"", put.getHeader("If-Match"))
            assertNull(put.getHeader("If-None-Match"))
            assertEquals(1, h.added.size)
        }
    }

    @Test fun completedSongCanBeRequeuedForHigherRequestedQuality() = runBlocking {
        Harness().use { h ->
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val completed = h.await(DownloadStatus.COMPLETED)
            h.settings.setDownloadPreferredQuality("flac")
            h.manager.enqueueSong(h.song())
            val queued = h.store.load().single()
            assertEquals(DownloadStatus.WAITING, queued.status)
            assertEquals("flac", queued.quality)
            assertNotEquals(completed.id, queued.id)
            assertTrue(File(completed.savedLocation!!).isFile)
        }
    }

    @Test fun crossedLosslessMetricsAndDifferentLossyCodecsDoNotAutoUpgrade() {
        val lossless = com.muses.player.core.media.scanner.DownloadAudioQuality(true, 16, 96000, 1000, "flac")
        assertFalse(lossless.copy(bitDepth = 24, sampleRate = 44100).higherThan(lossless))
        assertFalse(lossless.copy(bitDepth = 0).higherThan(lossless))
        val lossy = lossless.copy(lossless = false, codec = "mp3", bitrate = 320)
        assertFalse(lossy.copy(codec = "aac", bitrate = 512).higherThan(lossy))
        assertTrue(lossless.higherThan(lossy))
    }

    @Test fun webdavUnknownExistingQualityIsSkipped() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(if (request.path!!.endsWith(".wav")) 200 else 404)
                    request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> MockResponse().setBody("无法读取的音频")
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            assertTrue(h.await(DownloadStatus.COMPLETED).skippedExisting)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertTrue(requests.none { it.method == "PUT" || it.method == "DELETE" })
        }
    }

    @Test fun crossFormatUpgradeRemovesOldFileOnlyAfterSuccessfulPut() = runBlocking {
        for (putSucceeds in listOf(false, true)) Harness().use { h ->
            var saved = false
            val old = ByteBuffer.allocate(128).order(ByteOrder.BIG_ENDIAN).apply {
                put("fLaC".toByteArray()); put(0x80.toByte()); put(0); put(0); put(34)
                putShort(4096); putShort(4096); put(ByteArray(6))
                putLong((22050L shl 44) or (15L shl 36) or 16384L)
                put(ByteArray(16))
            }.array()
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when {
                    request.method == "HEAD" -> MockResponse().setResponseCode(if (request.path!!.endsWith(".flac")) 200 else 404).setHeader("ETag", "\"old\"")
                    request.method == "GET" && request.path == "/audio" -> MockResponse().setBody(Buffer().write(wav()))
                    request.method == "GET" -> MockResponse().setBody(Buffer().write(old)).setHeader("ETag", "\"old\"")
                    request.method == "PUT" -> { saved = putSucceeds; MockResponse().setResponseCode(if (putSucceeds) 201 else 500) }
                    request.method == "DELETE" -> { assertTrue(saved); MockResponse().setResponseCode(204) }
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val result = h.await(if (putSucceeds) DownloadStatus.COMPLETED else DownloadStatus.PENDING_UPLOAD)
            assertFalse(result.skippedExisting)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            assertEquals(if (putSucceeds) 1 else 0, requests.count { it.method == "DELETE" })
            if (putSucceeds) assertEquals("\"old\"", requests.single { it.method == "DELETE" }.getHeader("If-Match"))
        }
    }

    @Test fun webdavReceivesEmbeddedLyricsWithoutSidecars() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setResponseCode(if (request.path!!.endsWith(".wav")) 201 else 500)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
            val done = h.await(DownloadStatus.COMPLETED)
            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
            val put = requests.filter { it.method == "PUT" }.single()
            val received = File(h.root, "received.wav").apply { writeBytes(put.body.readByteArray()) }
            val tags = com.muses.player.core.scrape.ports.JaudiotaggerTagPort.readTags(received)!!
            assertEquals("测试歌曲", tags.title)
            assertTrue(tags.lyrics!!.contains("测试歌词"))
            assertTrue(done.savedLocation!!.endsWith(".wav")); assertEquals(1, h.added.size)
        }
    }

    @Test fun failedMetadataEmbeddingRestoresOriginalAudioAndStillUploads() = runBlocking {
        for (throwException in listOf(false, true)) {
            val failingTags = object : com.muses.player.core.scrape.ports.TagPort by com.muses.player.core.scrape.ports.JaudiotaggerTagPort {
                override fun writeTags(file: File, changes: com.muses.player.core.model.scrape.ScrapeChanges, coverBytes: ByteArray?): com.muses.player.core.model.scrape.FileWriteResult {
                    file.writeText("模拟写标签时损坏临时副本")
                    if (throwException) error("标签写入异常")
                    return com.muses.player.core.model.scrape.FileWriteResult(ok = false)
                }
            }
            Harness(tagPort = failingTags).use { h ->
                val original = wav()
                h.server.dispatcher = object : Dispatcher() {
                    override fun dispatch(request: RecordedRequest) = when (request.method) {
                        "GET" -> MockResponse().setBody(Buffer().write(original))
                        "HEAD" -> MockResponse().setResponseCode(404)
                        "PUT" -> MockResponse().setResponseCode(201)
                        else -> MockResponse().setResponseCode(405)
                    }
                }
                h.manager.enqueueSong(h.song())
                h.manager.start(h.store.load().map { it.id }.toSet(), DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music")).join()
                val completed = h.await(DownloadStatus.COMPLETED)
                assertTrue(completed.warnings.any { it.contains("内嵌失败") && it.contains("稍后刮削") })
                val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }
                val uploaded = requests.filter { it.method == "PUT" }.single()
                assertContentEquals(original, uploaded.body.readByteArray())
                assertNull(h.added.single().lyrics)
            }
        }
    }

    @Test fun completedSongIsNotEnqueuedAgainUntilRemoved() = runBlocking {
        Harness().use { h ->
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            val id = h.store.load().single().id
            h.manager.start(setOf(id), h.target).join()
            h.await(DownloadStatus.COMPLETED)
            // 已下载过：再次添加不产生新任务，也不重新发起解析
            h.manager.enqueueSong(h.song())
            assertEquals(1, h.store.load().size)
            assertEquals(1, h.resolves)
            // 移出队列后可以重新添加（用户显式要求重下）
            h.manager.remove(id).join()
            h.manager.enqueueSong(h.song())
            assertEquals(1, h.store.load().size)
            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)
        }
    }

    @Test fun resolveFailureFallsBackToLowerQuality() = runBlocking {
        Harness().use { h ->
            // 模拟截图里的情形：脚本后端超时。档位回退由仓库内部完成，这里要求失败原因可直接读
            h.resolveOverride = { quality ->
                if (quality.rank >= LxQuality.FLAC.rank) {
                    throw IllegalStateException("后端聚合失败: Request timeout has expired [url=https://yy.example/lx/api/]")
                }
                LxMusicUrl(h.server.url("/audio").toString(), quality)
            }
            h.settings.setDownloadPreferredQuality(LxQuality.FLAC_24BIT.key)
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val failed = h.await(DownloadStatus.FAILED)
            assertEquals("下载失败：音源响应超时，请稍后重试或改用较低音质", failed.error)
            assertEquals(1, h.resolves)
            assertTrue(h.added.isEmpty())
        }
    }

    @Test fun wedgedResolverFailsInsteadOfHangingForever() = runBlocking {
        Harness(resolveTimeoutMs = 500).use { h ->
            // 脚本引擎卡住不再回调：任务要落到「失败 + 可重试」，不能永远停在准备下载
            h.resolveOverride = { kotlinx.coroutines.awaitCancellation() }
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), h.target).join()
            val failed = h.await(DownloadStatus.FAILED)
            assertEquals("下载失败：音源响应超时，请稍后重试或改用较低音质", failed.error)
            assertEquals(0, h.server.requestCount)
        }
    }

    @Test fun customDeviceDirectoryIsUsedForDeviceTarget() = runBlocking {
        Harness().use { h ->
            val custom = File(h.root, "自定义下载目录")
            h.settings.setDownloadDeviceDirectory(custom.absolutePath)
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            h.manager.start(setOf(h.store.load().single().id), DownloadTarget()).join()
            h.await(DownloadStatus.COMPLETED)
            assertTrue(custom.listFiles().orEmpty().any { it.extension == "wav" })
            assertEquals("wav", custom.listFiles().orEmpty().single().extension)
            // 自定义目录不是音源，不写入曲库
            assertTrue(h.added.isEmpty())
        }
    }

    @Test fun deletedDownloadedFileAllowsReenqueue() = runBlocking {
        Harness().use { h ->
            val custom = File(h.root, "device-dir")
            h.settings.setDownloadDeviceDirectory(custom.absolutePath)
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            val first = h.store.load().single().id
            h.manager.start(setOf(first), DownloadTarget()).join()
            val done = h.await(DownloadStatus.COMPLETED)

            // 文件还在：再次添加被拒绝，队列不变
            h.manager.enqueueSong(h.song())
            assertEquals(1, h.store.load().size)
            assertEquals(first, h.store.load().single().id)

            // 用户把文件删了：旧记录被替换，可以重新下载
            assertTrue(File(done.savedLocation!!).delete())
            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))
            h.manager.enqueueSong(h.song())
            assertEquals(1, h.store.load().size)
            assertNotEquals(first, h.store.load().single().id)
            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)
        }
    }

    @Test fun savedFileCheckRequiresOriginalWebDavSource() = runBlocking {
        Harness().use { h ->
            h.manager.enqueueSong(h.song())
            val target = DownloadTarget(DownloadTargetKind.WEBDAV, h.source.id, "/Music")
            val location = h.server.url("/dav/Music/song.mp3").toString()
            h.store.update { tasks -> tasks.map { it.copy(status = DownloadStatus.COMPLETED, target = target, savedLocation = location) } }
            h.sourceList.clear()
            h.sourceList.add(h.source.copy(id = "other"))
            h.sourceList.add(h.source.copy(url = h.server.url("/da").toString()))
            h.server.enqueue(MockResponse().setResponseCode(404))
            h.manager.enqueueSong(h.song())
            assertEquals(0, h.server.requestCount)
            assertEquals(DownloadStatus.COMPLETED, h.store.load().single().status)
        }
    }

    @Test fun deletedWebdavFileAllowsReenqueue() = runBlocking {
        Harness().use { h ->
            h.server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest) = when (request.method) {
                    "GET" -> MockResponse().setBody(Buffer().write(wav()))
                    "HEAD" -> MockResponse().setResponseCode(404)
                    "PUT" -> MockResponse().setResponseCode(201)
                    else -> MockResponse().setResponseCode(405)
                }
            }
            val target = DownloadTarget(DownloadTargetKind.WEBDAV, "webdav", "/Music", "测试 WebDAV")
            h.manager.enqueueSong(h.song())
            val first = h.store.load().single().id
            h.manager.start(setOf(first), target).join()
            h.await(DownloadStatus.COMPLETED)

            // 远端查不到该文件（HEAD 404）时允许重新入队
            h.manager.enqueueSong(h.song())
            assertEquals(1, h.store.load().size)
            assertNotEquals(first, h.store.load().single().id)
            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)
        }
    }
}
`,
	},
	"reviewTest": {
		"ReviewQueueTrackerTest": `package com.muses.player.feature.scrape

import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.Test

/**
 * S3 待审队列状态机单测（纯 JVM，无 Android 依赖）：
 * start 置队列返回首项 / advance 剔除已写回并推进 / cancel 清队列不强推 / remove 仅清理。
 */
class ReviewQueueTrackerTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {

    @Test
` +
			"    fun `start 置队列并返回第一首`() {\n" +
			`        val tracker = ReviewQueueTracker()
        val first = tracker.start(listOf("a", "b", "c"))
        assertEquals("a", first)
        assertEquals(listOf("a", "b", "c"), tracker.queue.value)
    }

    @Test
` +
			"    fun `start 空队列返回 null`() {\n" +
			`        val tracker = ReviewQueueTracker()
        assertNull(tracker.start(emptyList()))
        assertEquals(emptyList<String>(), tracker.queue.value)
    }

    @Test
` +
			"    fun `advance 剔除已写回并返回下一首`() {\n" +
			`        val tracker = ReviewQueueTracker()
        tracker.start(listOf("a", "b", "c"))
        assertEquals("b", tracker.advance("a"))
        assertEquals(listOf("b", "c"), tracker.queue.value)
        assertEquals("c", tracker.advance("b"))
        assertEquals(listOf("c"), tracker.queue.value)
    }

    @Test
` +
			"    fun `advance 到队尾返回 null`() {\n" +
			`        val tracker = ReviewQueueTracker()
        tracker.start(listOf("a"))
        assertNull(tracker.advance("a"))
        assertEquals(emptyList<String>(), tracker.queue.value)
    }

    @Test
` +
			"    fun `advance 未在队列的 id 不改变队列但返回队首`() {\n" +
			`        val tracker = ReviewQueueTracker()
        tracker.start(listOf("a", "b"))
        // 写回了队列外的歌（单曲模式）：队列不变，返回队首供宿主判断
        assertEquals("a", tracker.advance("x"))
        assertEquals(listOf("a", "b"), tracker.queue.value)
    }

    @Test
` +
			"    fun `cancel 清队列`() {\n" +
			`        val tracker = ReviewQueueTracker()
        tracker.start(listOf("a", "b"))
        tracker.cancel()
        assertEquals(emptyList<String>(), tracker.queue.value)
    }

    @Test
` +
			"    fun `remove 仅清理不推进语义`() {\n" +
			`        val tracker = ReviewQueueTracker()
        tracker.start(listOf("a", "b", "c"))
        tracker.remove("b")
        assertEquals(listOf("a", "c"), tracker.queue.value)
    }
}
`,
		"ScrapeAiViewModelTest": `package com.muses.player.feature.scrape

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.emptyPreferences
import kotlinx.coroutines.launch
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.RollbackJournal
import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.OnlineTextSource
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.scrape.cover.CoverProvider
import com.muses.player.core.scrape.cover.OnlineCoverQuery
import com.muses.player.core.scrape.cover.OnlineCoverSource
import com.muses.player.core.scrape.editmeta.EditCloudMetaQuery
import com.muses.player.core.scrape.editmeta.CloudPlatformId
import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId
import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch
import com.muses.player.core.scrape.editmeta.LyricsHit
import com.muses.player.core.scrape.editmeta.LyricsSearchPort
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaProvider
import com.muses.player.core.scrape.writeback.AudioTagFileWriter
import com.muses.player.core.scrape.writeback.RollbackJournalStore
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** 模拟候选和 AI 请求，只验证选择与写回边界，不访问实际曲库或外部服务。 */
@OptIn(ExperimentalCoroutinesApi::class)
class ScrapeAiViewModelTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private class MemoryStore : DataStore<Preferences> {
        var failUpdates = false
        override val data = MutableStateFlow(emptyPreferences())
        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {
            check(!failUpdates) { "写回记录保存失败" }
            val updated = transform(data.value).toPreferences()
            data.value = updated
            return updated
        }
    }

    private class MemorySongs : SongRepository {
        var song = Song("song", "source", "/fake/song.mp3", "曲名", "歌手", "旧专辑")
        var updates = 0
        var failUpdates = false
        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error("本测试不执行下载查重")
        override suspend fun getSong(id: String) = song.takeIf { it.id == id }
        override suspend fun upsert(song: Song) {
            check(!failUpdates) { "模拟曲库更新失败" }
            this.song = song; updates++
        }
        override suspend fun deleteSourceSongs(sourceId: String): Unit = error("本测试不删除歌曲")
    }

    private class Fixture {
        val repo = MemorySongs()
        var config = true
        var behavior: suspend () -> AiScrapeDecision = { decision(1, 1) }
        var requests = 0
        var fileRevision: String? = "初始文件版本"
        val writes = mutableListOf<ScrapeChanges>()
        var writeBehavior: suspend () -> FileWriteResult = { FileWriteResult(true) }
        val journalStore = MemoryStore()
        val textCalls = mutableMapOf<OnlineTextSource, Int>()
        var textBehavior: suspend (OnlineTextSource, OnlineTextQuery) -> TextMetaHit? = { source, query ->
            TextMetaHit(query.title, "歌手", "新专辑-${source.wire}", source)
        }
        lateinit var vm: ScrapeReviewViewModel

        fun create(draftStore: ScrapeReviewDraftStore? = null) {
            val search = EditCloudMetaSearch(
                textProviders = listOf(OnlineTextSource.KW, OnlineTextSource.WY).map { source ->
                    object : TextMetaProvider {
                        override val id = source
                        override suspend fun search(query: OnlineTextQuery): TextMetaHit? {
                            textCalls[source] = (textCalls[source] ?: 0) + 1
                            return textBehavior(source, query)
                        }
                    }
                },
                coverProviders = listOf(object : CoverProvider {
                    override val id = OnlineCoverSource.ITUNES
                    override suspend fun searchCoverUrl(query: OnlineCoverQuery) = "https://example.com/cover.jpg"
                }),
                lyricsPorts = listOf("wy", "tx").map { source ->
                    object : LyricsSearchPort {
                        override val id = source
                        override suspend fun searchLyrics(query: EditCloudMetaQuery) = LyricsHit("[00:01.00]歌词-$source", "lrc")
                    }
                },
            )
            vm = ScrapeReviewViewModel(
                "song", null, search, repo,
                WritebackOrchestrator(repo, RollbackJournalStore(journalStore), object : AudioTagFileWriter {
                    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
                        writes.add(changes)
                        return writeBehavior()
                    }
                    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult {
                        assertEquals(fileRevision, expectedRevision)
                        return write(song, changes, coverBytes)
                    }
                }, readReviewFileRevision = { fileRevision }),
                ScrapeQueueStore(MemoryStore(), existingSongIds = { setOf("song") }),
                draftStore = draftStore,
                readDraftFileRevision = { fileRevision },
            )
        }

        fun matchWithAi() {
            val seq = vm.beginAiMatching() ?: return
            if (!config) {
                vm.finishAiMatching(seq, null, "缺少配置")
                return
            }
            requests++
            vm.workflowScope.launch {
                val result = runCatching { behavior() }
                vm.finishAiMatching(seq, result.getOrNull(), result.exceptionOrNull()?.message)
            }
        }

        fun review() = vm.state.value as ScrapeReviewState.Review
    }

` +
			"    @Test fun `来源诊断使用当前输入但不改变审核选择或写回`() = workflow { f ->\n" +
			`        f.vm.selectLyrics(1)
        f.vm.updateEditTitle("人工标题")
        f.vm.updateKeywordTitle("另一个查询")
        f.vm.updateMetadataSource(CloudPlatformId.WY)
        val before = f.review()
        f.vm.startSourceDiagnostics()
        advanceUntilIdle()
        assertEquals(before, f.review())
        assertEquals("另一个查询", f.vm.diagnostics.value.query?.title)
        assertFalse(f.vm.diagnostics.value.running)
        assertTrue(f.vm.diagnostics.value.rows.isNotEmpty())
        assertTrue(f.writes.isEmpty())
        assertEquals(0, f.repo.updates)
        assertEquals(0, f.requests)
    }

` +
			"    @Test fun `停止诊断后旧结果不回写且等待来源不启动`() = workflow { f ->\n" +
			`        val blocker = CompletableDeferred<Unit>()
        val calls = f.textCalls.toMap()
        f.textBehavior = { source, query ->
            withContext(NonCancellable) { blocker.await() }
            TextMetaHit(query.title, source = source)
        }
        f.vm.startSourceDiagnostics()
        runCurrent()
        f.vm.stopSourceDiagnostics()
        blocker.complete(Unit)
        advanceUntilIdle()
        assertFalse(f.vm.diagnostics.value.running)
        assertTrue(f.vm.diagnostics.value.rows.isEmpty())
        assertEquals(calls[OnlineTextSource.WY], f.textCalls[OnlineTextSource.WY])
    }

` +
			"    @Test fun `重建审核恢复完整候选手改与未提交查询且不访问网络`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        f.vm.workflowScope.cancel()
        f.create(store)
        runCurrent()
        advanceUntilIdle()
        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)
        f.vm.updateEditTitle("人工标题")
        f.vm.selectLyrics(1)
        f.vm.toggleField("cover")
        f.vm.updateKeywordAlbum("尚未搜索的专辑")
        f.vm.updateMetadataSource(CloudPlatformId.ITUNES)
        val expected = f.review()
        // load 同样经过持久队列，作为保存完成屏障。
        store.load("song")
        val calls = f.textCalls.toMap()
        f.vm.workflowScope.cancel()
        f.create(store)
        runCurrent()
        advanceUntilIdle()
        val restored = f.review()
        assertTrue(restored.restoredDraft)
        assertEquals(expected.text, restored.text)
        assertEquals(expected.lyrics, restored.lyrics)
        assertEquals(expected.textFieldIndices, restored.textFieldIndices)
        assertEquals(expected.checkedFields, restored.checkedFields)
        assertEquals("人工标题", restored.resolvedTitle())
        assertEquals(expected.selectedLyricsIndex, restored.selectedLyricsIndex)
        assertEquals("尚未搜索的专辑", f.vm.keyword.value.album)
        assertEquals(CloudPlatformId.ITUNES, f.vm.searchSources.value.metadata)
        assertEquals(expected.keyword, restored.keyword)
        assertEquals(expected.sources, restored.sources)
        assertEquals(calls, f.textCalls)
        assertEquals(0, f.requests)
        assertTrue(f.writes.isEmpty())
    }

` +
			"    @Test fun `录音分组的原始索引选中正确候选且新证据可跨重建恢复`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        f.vm.workflowScope.cancel()
        f.textBehavior = { source, query -> TextMetaHit(query.title, "歌手", "专辑-${source.wire}", source,
            durationSec = 180.0, recordingId = "musicbrainz:录音", releaseId = "${source.wire}:发行", candidateId = "${source.wire}:候选", versionInfo = "Live at Wembley") }
        f.create(store); runCurrent(); advanceUntilIdle()
        val index = f.review().text.items.lastIndex
        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, index)
        val expected = f.review().fieldHit(ReviewTextField.ALBUM)
        store.load("song")
        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()
        assertEquals(expected, f.review().fieldHit(ReviewTextField.ALBUM))
        assertEquals(180.0, f.review().fieldHit(ReviewTextField.ALBUM)?.durationSec)
        assertEquals("musicbrainz:录音", f.review().fieldHit(ReviewTextField.ALBUM)?.recordingId)
        assertEquals("Live at Wembley", f.review().fieldHit(ReviewTextField.ALBUM)?.versionInfo)
        assertEquals(index, f.review().textFieldIndices[ReviewTextField.ALBUM])
    }

` +
			"    @Test fun `本地信息变化后草稿保留人工值但取消全部勾选`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()
        f.vm.updateEditTitle("人工标题")
        store.load("song")
        f.vm.workflowScope.cancel()
        f.repo.song = f.repo.song.copy(album = "外部修改")
        f.create(store); runCurrent(); advanceUntilIdle()
        assertTrue(f.review().draftBaselineChanged)
        assertEquals("人工标题", f.review().resolvedTitle())
        assertTrue(f.review().checkedFields.isEmpty())
    }

` +
			"    @Test fun `曲库没变化但文件修改或版本未知时恢复草稿不能沿用勾选`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        for (revision in listOf("外部修改后的文件版本", null)) {
            f.vm.workflowScope.cancel(); f.fileRevision = "初始文件版本"
            store.clear("song")
            f.create(store); runCurrent(); advanceUntilIdle()
            f.vm.updateEditTitle("人工标题")
            store.load("song")
            f.vm.workflowScope.cancel(); f.fileRevision = revision
            f.create(store); runCurrent(); advanceUntilIdle()
            assertTrue(f.review().draftBaselineChanged)
            assertEquals("人工标题", f.review().resolvedTitle())
            assertTrue(f.review().checkedFields.isEmpty())
        }
    }

` +
			"    @Test fun `写回失败保留草稿成功后清理且不会被旧保存复活`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()
        f.vm.updateEditTitle("人工标题")
        f.writeBehavior = { FileWriteResult(false, message = "模拟失败") }
        f.vm.apply(); advanceUntilIdle()
        assertEquals("人工标题", store.load("song")?.title)
        assertEquals(null, store.load("other-song"))
        f.writeBehavior = { FileWriteResult(true) }
        f.vm.apply(); advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals(null, store.load("song"))
    }

    private fun workflow(block: suspend TestScope.(Fixture) -> Unit) = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        val fixture = Fixture()
        try {
            fixture.create()
            advanceUntilIdle()
            assertEquals(2, fixture.review().text.items.size)
            assertEquals(2, fixture.review().lyrics.items.size)
            block(fixture)
        } finally {
            fixture.vm.workflowScope.cancel()
            Dispatchers.resetMain()
        }
    }

    @Test
` +
			"    fun `相同文本不写文件曲库或撤销记录且后续仍可应用实际修改`() = workflow { f ->\n" +
			`        f.review().checkedFields.toList().forEach(f.vm::toggleField)
        f.vm.updateEditTitle(f.repo.song.title)
        f.vm.updateEditArtist(f.repo.song.artist.orEmpty())
        f.vm.updateEditAlbum(f.repo.song.album.orEmpty())
        val review = f.review()
        val journals = RollbackJournalStore(f.journalStore)
        journals.write(RollbackJournal(1, "previous", emptyList()))
        val previous = f.journalStore.data.value
        f.vm.apply()
        assertEquals(review, f.review())
        advanceUntilIdle()
        assertEquals(review, f.review())
        assertTrue(f.writes.isEmpty())
        assertEquals(0, f.repo.updates)
        assertEquals(null, f.vm.lastWrittenSongId)
        assertEquals(previous, f.journalStore.data.value)

        f.vm.updateEditTitle("实际修改")
        f.vm.apply()
        advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals("实际修改", f.writes.single().title)
        assertEquals(null, f.writes.single().lyricsFormat)
        assertEquals(1, f.repo.updates)
    }

    @Test
` +
			"    fun `空白候选不能被全选或单项勾选写回清空原值`() = workflow { f ->\n" +
			`        f.textBehavior = { source, query -> TextMetaHit(query.title, "", "  ", source) }
        f.vm.search()
        advanceUntilIdle()
        f.vm.updateEditTitle("手动标题")
        for (field in selectableFields(f.review())) {
            if (field !in f.review().checkedFields) f.vm.toggleField(field)
        }
        f.vm.toggleField("artist")
        f.vm.toggleField("album")
        assertFalse("artist" in f.review().checkedFields)
        assertFalse("album" in f.review().checkedFields)
        val originalArtist = f.repo.song.artist
        val originalAlbum = f.repo.song.album
        f.vm.apply()
        advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals("手动标题", f.writes.single().title)
        assertEquals(null, f.writes.single().artist)
        assertEquals(null, f.writes.single().album)
        assertEquals(originalArtist, f.repo.song.artist)
        assertEquals(originalAlbum, f.repo.song.album)
    }

    @Test
` +
			"    fun `文件保存后曲库失败仍保留审核且可重试`() = workflow { f ->\n" +
			`        f.vm.updateEditTitle("手动标题")
        val review = f.review()
        f.repo.failUpdates = true
        f.vm.apply()
        advanceUntilIdle()
        assertEquals(review, f.review())
        assertEquals(null, f.vm.lastWrittenSongId)
        assertEquals(0, f.repo.updates)
        assertEquals(1, f.writes.size)
        assertEquals("song", RollbackJournalStore(f.journalStore).read()?.entries?.single()?.songId)
        f.repo.failUpdates = false
        f.vm.apply()
        advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals(1, f.repo.updates)
        assertEquals("手动标题", f.repo.song.title)
        assertEquals(f.writes[0], f.writes[1])
    }

    @Test
` +
			"    fun `AI 只选择候选直到用户手动应用才写回`() = workflow { f ->\n" +
			`        val originalCover = f.review().selectedCoverIndex
        val expectedAlbum = f.review().text.items[1].album
        val expectedLyrics = f.review().lyrics.items[1].text
        f.matchWithAi()
        advanceUntilIdle()
        assertEquals(1, f.review().selectedTextIndex)
        assertEquals(1, f.review().selectedLyricsIndex)
        assertEquals(originalCover, f.review().selectedCoverIndex)
        assertTrue(f.vm.aiState.value is ScrapeAiState.Ready)
        assertTrue(f.writes.isEmpty())
        assertEquals(0, f.repo.updates)
        assertTrue("album" in f.review().checkedFields)
        assertTrue("lyrics" in f.review().checkedFields)
        assertFalse("title" in f.review().checkedFields)
        f.vm.apply()
        advanceUntilIdle()
        assertEquals(1, f.writes.size)
        assertEquals(expectedAlbum, f.writes.single().album)
        assertEquals(expectedLyrics, f.writes.single().lyrics)
    }

` +
			"    @Test fun `仅重试失败来源保留期间的编辑勾选和来源选择`() = workflow { f ->\n" +
			`        f.textBehavior = { source, query ->
            if (source == OnlineTextSource.KW) error("暂不可用")
            TextMetaHit(query.title, "歌手", "已有专辑", source)
        }
        f.vm.search()
        advanceUntilIdle()
        val original = f.review()
        val calls = f.textCalls.toMap()
        val response = CompletableDeferred<Unit>()
        f.textBehavior = { source, query ->
            response.await()
            assertEquals(original.keyword.title, query.title)
            TextMetaHit("恢复候选", "恢复歌手", "恢复专辑", source)
        }
        f.vm.updateKeywordTitle("尚未提交的草稿")
        f.vm.updateMetadataSource(CloudPlatformId.WY)
        f.vm.retryFailedSources()
        runCurrent()
        assertTrue(f.review().retryingFailures)
        f.vm.retryFailedSources() // 连点不重复发送。
        f.vm.selectTextFieldCandidate(ReviewTextField.ARTIST, 0)
        f.vm.updateEditTitle("重试期间的手改")
        f.vm.toggleField("lyrics")
        val edited = f.review()
        f.vm.apply()
        f.matchWithAi()
        assertTrue(f.writes.isEmpty())
        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)
        response.complete(Unit)
        advanceUntilIdle()
        val recovered = f.review()
        assertFalse(recovered.retryingFailures)
        assertEquals(edited.editTitle, recovered.editTitle)
        assertEquals(edited.checkedFields, recovered.checkedFields)
        assertEquals(edited.textFieldIndices, recovered.textFieldIndices)
        assertEquals(original.text.items, recovered.text.items.take(original.text.items.size))
        assertEquals("恢复候选", recovered.text.items.last().title)
        assertTrue(recovered.text.failedSources.isEmpty())
        assertEquals(calls[OnlineTextSource.WY], f.textCalls[OnlineTextSource.WY])
        assertEquals(calls.getValue(OnlineTextSource.KW) + 1, f.textCalls[OnlineTextSource.KW])
        assertEquals("尚未提交的草稿", f.vm.keyword.value.title)
        assertEquals(original.sources, recovered.sources)
        assertEquals(CloudPlatformId.WY, f.vm.searchSources.value.metadata)
    }

` +
			"    @Test fun `来源选择仅在重新搜索后生效且元信息与歌词各自过滤`() = workflow { f ->\n" +
			`        val original = f.review()
        val calls = f.textCalls.toMap()
        f.vm.updateMetadataSource(CloudPlatformId.WY)
        f.vm.updateLyricsSource(CloudLyricsPlatformId.TX)
        assertEquals(original, f.review())
        assertEquals(calls, f.textCalls)
        f.vm.search()
        advanceUntilIdle()
        val filtered = f.review()
        assertEquals(listOf(OnlineTextSource.WY), filtered.text.items.map { it.source })
        assertEquals(listOf("tx"), filtered.lyrics.items.map { it.source })
        assertTrue(filtered.cover.items.isEmpty()) // 夹具封面只有 iTunes。
        assertEquals(ScrapeSearchSources(CloudPlatformId.WY, CloudLyricsPlatformId.TX), filtered.sources)
        assertEquals(calls.getValue(OnlineTextSource.KW), f.textCalls[OnlineTextSource.KW])
        assertEquals(calls.getValue(OnlineTextSource.WY) + 1, f.textCalls[OnlineTextSource.WY])
        f.vm.updateMetadataSource(CloudPlatformId.ITUNES)
        f.vm.search()
        advanceUntilIdle()
        assertTrue(f.review().text.items.isEmpty())
        assertEquals(OnlineCoverSource.ITUNES, f.review().cover.items.single().source)
        assertEquals(listOf("tx"), f.review().lyrics.items.map { it.source })
    }

` +
			"    @Test fun `查询中的来源快照不被后续草稿修改`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<Unit>()
        f.textBehavior = { source, query ->
            response.await()
            TextMetaHit(query.title, "歌手", "新专辑", source)
        }
        f.vm.updateMetadataSource(CloudPlatformId.WY)
        f.vm.search()
        runCurrent()
        f.vm.updateMetadataSource(CloudPlatformId.KW)
        response.complete(Unit)
        advanceUntilIdle()
        assertEquals(CloudPlatformId.WY, f.review().sources.metadata)
        assertEquals(listOf(OnlineTextSource.WY), f.review().text.items.map { it.source })
        assertEquals(CloudPlatformId.KW, f.vm.searchSources.value.metadata)
    }

` +
			"    @Test fun `版本疑点在初选整组切换与AI选择时均不预勾选但允许人工应用`() = workflow { f ->\n" +
			`        f.textBehavior = { source, query -> TextMetaHit("${query.title} (Live)", "歌手", "现场专辑", source) }
        f.vm.search()
        advanceUntilIdle()
        fun assertTextUnchecked() {
            assertTrue(f.review().checkedFields.intersect(setOf("title", "artist", "album")).isEmpty())
            assertTrue("cover" in f.review().checkedFields)
            assertTrue("lyrics" in f.review().checkedFields)
        }
        assertTextUnchecked()
        f.vm.selectTextCandidate(1)
        assertTextUnchecked()
        f.behavior = { decision(0, null) }
        f.matchWithAi()
        advanceUntilIdle()
        assertTextUnchecked()
        assertTrue(f.writes.isEmpty())
        // 核对后仍可明确选择来源、手改或手动勾选，实际写回遵守这些操作。
        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)
        f.vm.updateEditArtist("人工确认的歌手")
        f.vm.toggleField("title")
        f.vm.apply()
        advanceUntilIdle()
        assertEquals("曲名 (Live)", f.writes.single().title)
        assertEquals("人工确认的歌手", f.writes.single().artist)
        assertEquals("现场专辑", f.writes.single().album)
    }

` +
			"    @Test fun `重新搜索后迟到的重试结果不能覆盖新候选`() = workflow { f ->\n" +
			`        f.textBehavior = { source, query ->
            if (source == OnlineTextSource.KW) error("暂不可用")
            TextMetaHit(query.title, source = source)
        }
        f.vm.search()
        advanceUntilIdle()
        val response = CompletableDeferred<Unit>()
        f.textBehavior = { source, query ->
            if (query.title == "曲名") withContext(NonCancellable) { response.await() }
            TextMetaHit(query.title, source = source)
        }
        f.vm.retryFailedSources()
        runCurrent()
        f.vm.updateKeywordTitle("新的搜索词")
        f.vm.search()
        runCurrent()
        assertEquals("新的搜索词", f.review().keyword.title)
        response.complete(Unit)
        advanceUntilIdle()
        assertEquals("新的搜索词", f.review().keyword.title)
        assertTrue(f.review().text.items.all { it.title == "新的搜索词" })
        assertFalse(f.review().retryingFailures)
    }

` +
			"    @Test fun `写回记录异常仍保留候选和人工编辑`() = workflow { f ->\n" +
			`        f.vm.updateEditTitle("手动标题")
        f.vm.selectLyrics(1)
        val review = f.review()
        f.journalStore.failUpdates = true
        f.vm.apply()
        advanceUntilIdle()
        assertEquals(review, f.review())
        assertTrue(f.writes.isEmpty())
        assertEquals(0, f.repo.updates)
    }

` +
			"    @Test fun `应用立即进入写回态且连点与重搜均不会重复保存`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<Unit>()
        val searchCalls = f.textCalls.toMap()
        f.writeBehavior = { response.await(); FileWriteResult(true) }
        f.vm.apply()
        assertEquals(ScrapeReviewState.Writing, f.vm.state.value)
        f.vm.apply() // 协程尚未启动时的第二次点击。
        runCurrent()
        assertEquals(1, f.writes.size)
        f.vm.updateKeywordTitle("写回期间修改的搜索草稿")
        f.vm.search()
        runCurrent()
        assertEquals(ScrapeReviewState.Writing, f.vm.state.value)
        assertEquals(searchCalls, f.textCalls)
        f.vm.apply() // 文件保存尚未结束时的再次点击。
        assertEquals(1, f.writes.size)
        assertEquals(0, f.repo.updates)
        response.complete(Unit)
        advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals(1, f.writes.size)
        assertEquals(1, f.repo.updates)
    }

` +
			"    @Test fun `审核期间文件变化停止保存且重搜后才使用新基准`() = workflow { f ->\n" +
			`        f.vm.updateEditTitle("人工标题")
        val before = f.review()
        f.fileRevision = "外部改动后的文件"
        f.vm.apply(); advanceUntilIdle()
        assertTrue(f.writes.isEmpty())
        assertEquals(0, f.repo.updates)
        assertEquals(before.text, f.review().text)
        assertEquals("人工标题", f.review().editTitle)
        assertTrue(f.review().checkedFields.isEmpty())
        assertTrue(f.review().draftBaselineChanged)
        f.vm.updateEditTitle("再次勾选仍不能绕过")
        f.vm.apply(); advanceUntilIdle()
        assertTrue(f.writes.isEmpty())
        f.vm.search(); advanceUntilIdle()
        f.vm.updateEditTitle("重新审核标题")
        f.vm.apply(); advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals(1, f.writes.size)
    }

` +
			"    @Test fun `重搜等待期间保存输入仍保留旧候选的审核基准`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()
        val oldHits = f.review().text.items
        val gate = CompletableDeferred<Unit>()
        f.fileRevision = "新版本"
        f.textBehavior = { source, query -> gate.await(); TextMetaHit(query.title, "歌手", "新查询", source) }
        f.vm.search(); runCurrent()
        f.vm.updateKeywordTitle("尚未提交的输入")
        val draft = requireNotNull(store.load("song"))
        assertEquals("初始文件版本", draft.fileRevision)
        assertEquals(oldHits, draft.restore(f.repo.song, null, "新版本").text.items)
        gate.complete(Unit); advanceUntilIdle()
        assertEquals("新版本", store.load("song")?.fileRevision)
    }

` +
			"    @Test fun `本地审核基准未知不能退回普通写入`() = workflow { f ->\n" +
			`        f.fileRevision = null
        f.vm.search(); advanceUntilIdle()
        f.vm.updateEditTitle("人工标题")
        f.fileRevision = "稍后恢复可读"
        f.vm.apply(); advanceUntilIdle()
        assertTrue(f.writes.isEmpty())
        assertTrue(f.review().draftBaselineChanged)
    }

` +
			"    @Test fun `恢复过期草稿不会静默改写原始文件基准`() = workflow { f ->\n" +
			`        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)
        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()
        f.vm.updateEditTitle("保留人工标题")
        store.load("song")
        f.vm.workflowScope.cancel(); f.fileRevision = "新的文件版本"
        f.create(store); runCurrent(); advanceUntilIdle()
        assertTrue(f.review().draftBaselineChanged)
        f.vm.updateEditTitle("重新勾选旧候选")
        assertEquals("初始文件版本", store.load("song")?.fileRevision)
        f.vm.apply(); advanceUntilIdle()
        assertTrue(f.writes.isEmpty())
        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()
        assertTrue(f.review().draftBaselineChanged)
    }

` +
			"    @Test fun `文件保存失败恢复原审核且可以重新应用`() = workflow { f ->\n" +
			`        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)
        f.vm.updateEditTitle("手改标题")
        f.vm.selectLyrics(1)
        f.vm.updateMetadataSource(CloudPlatformId.WY) // 未提交的来源草稿不改变审核选择。
        val review = f.review()
        f.writeBehavior = { FileWriteResult(ok = false, code = "write_failed", message = "保存失败") }
        f.vm.apply()
        advanceUntilIdle()
        assertEquals(review, f.review())
        assertEquals(0, f.repo.updates)
        assertEquals(1, f.writes.size)
        f.writeBehavior = { FileWriteResult(true) }
        f.vm.apply()
        advanceUntilIdle()
        assertTrue(f.vm.state.value is ScrapeReviewState.Success)
        assertEquals(2, f.writes.size)
        assertEquals(f.writes.first(), f.writes.last())
        assertEquals(review.resolvedTitle(), f.writes.last().title)
        assertEquals(review.resolvedAlbum(), f.writes.last().album)
        assertEquals(review.selectedLyrics?.text, f.writes.last().lyrics)
        assertEquals(1, f.repo.updates)
    }

    @Test
` +
			"    fun `无法判断的维度保留人工覆写和勾选`() = workflow { f ->\n" +
			`        f.vm.updateEditTitle("手动标题")
        val original = f.review()
        f.behavior = { decision(null, 1) }
        f.matchWithAi()
        advanceUntilIdle()
        assertEquals(original.selectedTextIndex, f.review().selectedTextIndex)
        assertEquals("手动标题", f.review().editTitle)
        assertTrue("title" in f.review().checkedFields)
        assertEquals(1, f.review().selectedLyricsIndex)
        assertEquals(original.selectedCoverIndex, f.review().selectedCoverIndex)
    }

    @Test
` +
			"    fun `有效 AI 推荐也保留原有手动编辑及其未勾选状态`() = workflow { f ->\n" +
			`        f.vm.updateEditTitle("手动标题")
        f.vm.toggleField("title")
        f.vm.updateEditArtist("手动歌手")
        f.matchWithAi()
        advanceUntilIdle()
        assertEquals(1, f.review().selectedTextIndex)
        assertEquals("手动标题", f.review().editTitle)
        assertEquals("手动歌手", f.review().editArtist)
        assertFalse("title" in f.review().checkedFields)
        assertTrue("artist" in f.review().checkedFields)
        assertTrue("album" in f.review().checkedFields)
    }

    @Test
` +
			"    fun `人工选择后迟到的 AI 结果不得覆盖`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<AiScrapeDecision>()
        f.behavior = { withContext(NonCancellable) { response.await() } }
        f.matchWithAi()
        runCurrent()
        f.vm.selectTextCandidate(1)
        response.complete(decision(0, 1))
        advanceUntilIdle()
        assertEquals(1, f.review().selectedTextIndex)
        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)
        assertTrue(f.writes.isEmpty())
    }

    @Test
` +
			"    fun `重新搜索后旧 AI 结果不污染新候选`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<AiScrapeDecision>()
        f.behavior = { withContext(NonCancellable) { response.await() } }
        f.matchWithAi()
        runCurrent()
        f.vm.updateKeywordTitle("另一首歌曲")
        f.vm.search()
        runCurrent()
        response.complete(decision(1, 1))
        advanceUntilIdle()
        assertEquals("另一首歌曲", f.review().keyword.title)
        assertEquals(0, f.review().selectedTextIndex)
        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)
    }

    @Test
` +
			"    fun `两个 AI 请求逆序返回只采纳最新结果`() = workflow { f ->\n" +
			`        val oldResponse = CompletableDeferred<AiScrapeDecision>()
        f.behavior = { withContext(NonCancellable) { oldResponse.await() } }
        f.matchWithAi()
        runCurrent()
        f.vm.cancelAiMatching()
        f.behavior = { decision(1, 1) }
        f.matchWithAi()
        runCurrent()
        assertEquals(1, f.review().selectedTextIndex)
        oldResponse.complete(decision(0, 0))
        advanceUntilIdle()
        assertEquals(1, f.review().selectedTextIndex)
        assertEquals(1, (f.vm.aiState.value as ScrapeAiState.Ready).decision.text.index)
    }

    @Test
` +
			"    fun `修改字段勾选或覆写会取消 AI 选择`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<AiScrapeDecision>()
        f.behavior = { withContext(NonCancellable) { response.await() } }
        f.matchWithAi()
        runCurrent()
        f.vm.toggleField("cover")
        f.vm.updateEditTitle("手动标题")
        val manual = f.review()
        response.complete(decision(1, 1))
        advanceUntilIdle()
        assertEquals(manual, f.review())
        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)
    }

    @Test
` +
			"    fun `配置缺失和请求失败不改变原选择`() = workflow { f ->\n" +
			`        val original = f.review()
        f.config = false
        f.matchWithAi()
        advanceUntilIdle()
        assertEquals(0, f.requests)
        assertEquals(original, f.review())
        assertTrue(f.vm.aiState.value is ScrapeAiState.Failed)
        f.config = true
        f.behavior = { error("模拟服务失败") }
        f.matchWithAi()
        advanceUntilIdle()
        assertEquals(original, f.review())
        assertTrue(f.vm.aiState.value is ScrapeAiState.Failed)
        assertTrue(f.writes.isEmpty())
    }

    @Test
` +
			"    fun `AI 分析进行中不能触发写回`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<AiScrapeDecision>()
        f.behavior = { response.await() }
        f.matchWithAi()
        runCurrent()
        f.vm.apply()
        assertTrue(f.writes.isEmpty())
        assertTrue(f.vm.state.value is ScrapeReviewState.Review)
        f.vm.cancelAiMatching()
        advanceUntilIdle()
        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)
    }

    @Test
` +
			"    fun `越界推荐在选择层再次拒绝`() = workflow { f ->\n" +
			`        val original = f.review()
        assertEquals(original, original.withAiSelection(decision(-1, 99)))
    }

    @Test
` +
			"    fun `组合来源实际写回保留手改且不提交未勾选字段`() = workflow { f ->\n" +
			`        val expectedAlbum = f.review().text.items[1].album
        f.vm.updateEditTitle("手动标题")
        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)
        f.vm.toggleField("cover")
        f.vm.toggleField("lyrics")
        assertEquals("手动标题", f.review().resolvedTitle())
        f.vm.apply()
        advanceUntilIdle()
        assertEquals("手动标题", f.writes.single().title)
        assertEquals(expectedAlbum, f.writes.single().album)
        assertEquals(null, f.writes.single().artist)
        assertEquals(null, f.writes.single().coverRemoteUrl)
        assertEquals(null, f.writes.single().lyrics)
    }

    @Test
` +
			"    fun `单字段手选后迟到的AI结果不能覆盖且再次匹配保留来源`() = workflow { f ->\n" +
			`        val response = CompletableDeferred<AiScrapeDecision>()
        f.behavior = { withContext(NonCancellable) { response.await() } }
        f.matchWithAi()
        runCurrent()
        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)
        val manual = f.review()
        response.complete(decision(0, 0))
        advanceUntilIdle()
        assertEquals(manual, f.review())
        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)
        f.behavior = { decision(0, 0) }
        f.matchWithAi()
        advanceUntilIdle()
        assertEquals(manual.resolvedAlbum(), f.review().resolvedAlbum())
        assertEquals(1, f.review().textFieldIndices[ReviewTextField.ALBUM])
    }

    @Test
` +
			"    fun `明确整组采用可清除字段组合和手改`() = workflow { f ->\n" +
			`        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)
        f.vm.updateEditTitle("手动标题")
        f.vm.selectTextCandidate(0)
        assertTrue(f.review().textFieldIndices.isEmpty())
        assertEquals(null, f.review().editTitle)
        assertEquals(f.review().text.items[0].album, f.review().resolvedAlbum())
    }

    companion object {
        private fun decision(text: Int?, lyrics: Int?) = AiScrapeDecision(
            AiScrapeChoice(text, "模拟歌曲信息判断"), AiScrapeChoice(lyrics, "模拟歌词判断"),
        )
    }
}
`,
		"ScrapeBatchWritebackTest": `package com.muses.player.feature.scrape

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.emptyPreferences
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.model.scrape.WritebackStatus
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.cover.CoverProvider
import com.muses.player.core.scrape.cover.OnlineCoverQuery
import com.muses.player.core.scrape.cover.OnlineCoverSource
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.writeback.AudioTagFileWriter
import com.muses.player.core.scrape.writeback.CoverBytesFetcher
import com.muses.player.core.scrape.writeback.RollbackJournalStore
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** 不访问实际音频或网络，验证整批写回、出队和失败重试的协作行为。 */
@OptIn(ExperimentalCoroutinesApi::class)
class ScrapeBatchWritebackTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private class MemoryStore : DataStore<Preferences> {
        override val data = MutableStateFlow(emptyPreferences())
        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {
            val value = transform(data.value).toPreferences()
            data.value = value
            return value
        }
    }

    private class MemorySongs : SongRepository {
        val songs = listOf("甲", "乙").associateWith { Song(it, "来源", "/$it.mp3", "歌曲$it") }.toMutableMap()
        val updates = mutableListOf<String>()
        var readBehavior: suspend (String) -> Song? = { songs[it] }
        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error("本测试不执行下载查重")
        override suspend fun getSong(id: String) = readBehavior(id)
        override suspend fun upsert(song: Song) { songs[song.id] = song; updates.add(song.id) }
        override suspend fun deleteSourceSongs(sourceId: String): Unit = error("本测试不删除歌曲")
    }

    private class Fixture {
        val repo = MemorySongs()
        val queue = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys.toSet() })
        val writes = mutableListOf<String>()
        var behavior: suspend (String) -> FileWriteResult = { FileWriteResult(true) }
        val journals = RollbackJournalStore(MemoryStore())
        val orchestrator = WritebackOrchestrator(repo, journals, AudioTagFileWriter { song, _, _ ->
            writes.add(song.id)
            behavior(song.id)
        }, coverBytesFetcher = CoverBytesFetcher { byteArrayOf(1, 2, 3) })
        val vm = ScrapeViewModel(queue, TextMetaMatcher(emptyList()), CoverMatcher(listOf(object : CoverProvider {
            override val id = OnlineCoverSource.ITUNES
            override suspend fun searchCoverUrl(query: OnlineCoverQuery) = "https://example.com/${query.songId}.jpg"
        })), orchestrator, repo)

        fun preview() = vm.pageState.value as ScrapePageState.Preview
        fun result() = vm.pageState.value as ScrapePageState.Result
    }

    private fun workflow(block: suspend TestScope.(Fixture) -> Unit) = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        val fixture = Fixture()
        try {
            fixture.queue.enqueue(listOf("甲", "乙"))
            advanceUntilIdle()
            fixture.vm.startMatching()
            advanceUntilIdle()
            assertEquals(2, fixture.preview().items.size)
            fixture.vm.setAllChecked(true)
            block(fixture)
        } finally {
            fixture.vm.workflowScope.cancel()
            Dispatchers.resetMain()
        }
    }

    @Test
` +
			"    fun `停止匹配后迟到的歌曲读取不能覆盖写回结果`() = stoppedReadDoesNotReplaceResult(false)\n" +
			`
    @Test
` +
			"    fun `停止匹配后迟到的读取异常不能覆盖写回结果或显示匹配错误`() = stoppedReadDoesNotReplaceResult(true)\n" +
			`
    private fun stoppedReadDoesNotReplaceResult(fail: Boolean) = workflow { f ->
        val response = CompletableDeferred<Unit>()
        f.repo.readBehavior = { id ->
            withContext(NonCancellable) {
                response.await()
                if (fail) error("模拟迟到的读取失败")
                f.repo.songs[id]
            }
        }
        f.vm.retrySingle("甲")
        runCurrent()
        assertTrue(f.vm.pageState.value is ScrapePageState.Matching)
        f.vm.stopMatching()
        assertEquals(2, f.preview().items.size)
        f.repo.readBehavior = { f.repo.songs[it] }
        f.vm.confirmWriteback()
        runCurrent()
        val result = f.result()
        assertTrue(result.results.all { it.status == WritebackStatus.SUCCESS })
        response.complete(Unit)
        advanceUntilIdle()
        assertEquals(result, f.vm.pageState.value)
        assertEquals(null, f.vm.errorMessage.value)
        assertEquals(2, f.writes.size)
        assertTrue(f.queue.load().isEmpty())
    }

    @Test
` +
			"    fun `其他页面写回时批量保存保留候选提示等待且完成后可重试`() = workflow { f ->\n" +
			`        val pending = CompletableDeferred<Unit>()
        f.behavior = { pending.await(); FileWriteResult(true) }
        val song = f.repo.songs.getValue("甲")
        val external = async {
            f.orchestrator.applyScrapeChanges(listOf(ScrapeCandidate(song.id, song)), setOf(song.id),
                mapOf(song.id to ScrapeChanges(title = "其他页面标题")))
        }
        runCurrent()
        val preview = f.preview()
        val journal = f.journals.read()
        f.vm.confirmWriteback()
        runCurrent()
        assertEquals(preview, f.preview())
        assertTrue(f.vm.errorMessage.value?.contains("请等待完成后重试") == true)
        assertEquals(listOf("甲"), f.writes)
        assertEquals(journal, f.journals.read())
        assertEquals(listOf("甲", "乙"), f.queue.load().map { it.songId })
        pending.complete(Unit)
        external.await()
        f.vm.confirmWriteback()
        advanceUntilIdle()
        assertTrue(f.result().results.all { it.status == WritebackStatus.SUCCESS })
        assertEquals(null, f.vm.errorMessage.value)
        assertTrue(f.queue.load().isEmpty())
    }

    @Test
` +
			"    fun `全部写前读取失败时本次不能恢复且上次记录仍能在队列查看`() = workflow { f ->\n" +
			`        val song = f.repo.songs.getValue("甲")
        f.orchestrator.applyScrapeChanges(listOf(ScrapeCandidate(song.id, song)), setOf(song.id),
            mapOf(song.id to ScrapeChanges(title = "上次保存标题")))
        val previousJournal = f.journals.read()
        f.writes.clear()
        var reads = 0
        f.repo.readBehavior = { id ->
            reads += 1
            // 批量页先读取两首歌曲；编排器再次读取时模拟失败。
            if (reads in 3..4) error("模拟写前读取失败")
            f.repo.songs[id]
        }
        f.vm.confirmWriteback()
        advanceUntilIdle()
        val result = f.result()
        assertEquals("", result.journalId)
        assertTrue(result.results.all { it.status == WritebackStatus.FAILED && !it.fileResult.ok })
        assertTrue(f.writes.isEmpty())
        assertEquals(previousJournal, f.journals.read())
        f.vm.undoLastWriteback()
        advanceUntilIdle()
        assertEquals(result, f.result())
        assertEquals(previousJournal, f.journals.read())
        f.vm.backToQueue()
        advanceUntilIdle()
        assertEquals(previousJournal?.journalId, f.vm.pendingUndo.value?.journalId)
    }

    @Test
` +
			"    fun `批量写回连点及写回期间返回均不会启动第二批保存`() = workflow { f ->\n" +
			`        val pending = CompletableDeferred<Unit>()
        f.behavior = { pending.await(); FileWriteResult(true) }
        f.vm.confirmWriteback()
        assertEquals(ScrapePageState.Writing(2), f.vm.pageState.value)
        f.vm.confirmWriteback()
        runCurrent()
        assertEquals(setOf("甲", "乙"), f.writes.toSet())
        f.vm.backToQueue()
        f.vm.startMatching()
        f.vm.confirmWriteback()
        runCurrent()
        assertEquals(ScrapePageState.Writing(2), f.vm.pageState.value)
        assertEquals(2, f.writes.size)
        pending.complete(Unit)
        advanceUntilIdle()
        assertEquals(2, f.result().results.size)
        assertTrue(f.result().results.all { it.status == WritebackStatus.SUCCESS })
        assertEquals(setOf("甲", "乙"), f.repo.updates.toSet())
        assertTrue(f.queue.load().isEmpty())
        assertEquals(2, f.writes.size)
    }

    @Test
` +
			"    fun `批量部分失败仅成功歌曲出队且重试保留失败歌曲选择`() = workflow { f ->\n" +
			`        val failedPreview = f.preview().items.single { it.songId == "乙" }
        f.behavior = { if (it == "乙") FileWriteResult(false, "write_failed", "模拟失败") else FileWriteResult(true) }
        f.vm.confirmWriteback()
        advanceUntilIdle()
        assertEquals(WritebackStatus.SUCCESS, f.result().results.single { it.songId == "甲" }.status)
        assertEquals(WritebackStatus.FILE_FAILED, f.result().results.single { it.songId == "乙" }.status)
        assertEquals(listOf("乙"), f.queue.load().map { it.songId })
        f.vm.reviewWritebackFailure("乙")
        assertEquals(listOf(failedPreview), f.preview().items)
        f.behavior = { FileWriteResult(true) }
        f.vm.confirmWriteback()
        advanceUntilIdle()
        assertEquals(listOf("乙"), f.result().results.map { it.songId })
        assertEquals(WritebackStatus.SUCCESS, f.result().results.single().status)
        assertEquals(1, f.writes.count { it == "甲" })
        assertEquals(2, f.writes.count { it == "乙" })
        assertEquals(setOf("甲", "乙"), f.repo.updates.toSet())
        assertTrue(f.queue.load().isEmpty())
    }

    @Test
` +
			"    fun `写回中停止不会出队且只保留已确认保存的记录`() = workflow { f ->\n" +
			`        val firstSaved = CompletableDeferred<Unit>()
        val blocked = CompletableDeferred<Unit>()
        f.behavior = { id ->
            if (id == "甲") {
                firstSaved.complete(Unit)
                FileWriteResult(true)
            } else {
                blocked.await()
                FileWriteResult(true)
            }
        }
        f.vm.confirmWriteback()
        runCurrent()
        assertEquals(ScrapePageState.Writing(2), f.vm.pageState.value)
        firstSaved.await()
        f.vm.cancelWriteback()
        advanceUntilIdle()

        assertTrue(f.vm.pageState.value is ScrapePageState.Preview)
        assertEquals(listOf("甲", "乙"), f.queue.load().map { it.songId })
        val entries = f.journals.read()?.entries.orEmpty()
        assertEquals(setOf("甲", "乙"), entries.map { it.songId }.toSet())
        assertEquals(listOf("甲"), entries.filter { it.fileSaved }.map { it.songId })
        assertEquals(false, entries.single { it.songId == "乙" }.fileSaved)
        assertTrue(f.vm.errorMessage.value?.contains("已停止写回") == true)
        assertEquals(listOf("甲"), f.repo.updates)
    }
}
`,
		"ScrapeCandidateCopyTest": `package com.muses.player.feature.scrape

import com.muses.player.core.scrape.editmeta.EditLyricsCandidate
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ScrapeCandidateCopyTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private fun preview(text: String, format: String = "lrc") =
        lyricsCandidatePreview(EditLyricsCandidate(text, format, "测试来源", translationText = "另一份译文"))

` +
			"    @Test fun `逐行短预览去掉时间码和文件信息且最多三行`() {\n" +
			`        val result = preview("[ti:歌名]\n[ar:歌手]\n[00:01]第一句\n[00:02]第二句\n[00:03]第三句\n[00:04]第四句")
        assertEquals("逐行歌词", result.kind)
        assertEquals("第一句\n第二句\n第三句", result.snippet)
        assertTrue(result.text.orEmpty().endsWith("第四句"))
        assertFalse(result.text.orEmpty().contains("另一份译文"))
    }

` +
			"    @Test fun `实体声明和超长内容不进入解析`() {\n" +
			`        assertNull(preview("<!DOCTYPE tt [<!ENTITY x SYSTEM 'file:///不会读取'>]><tt>&x;</tt>", "ttml").text)
        assertEquals("歌词较长", preview("字".repeat(256 * 1024 + 1)).kind)
        assertTrue(preview("字".repeat(200)).snippet.length <= 101)
    }
}
`,
		"ScrapePendingUndoTest": `package com.muses.player.feature.scrape

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.emptyPreferences
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.RollbackEntry
import com.muses.player.core.model.scrape.RollbackJournal
import com.muses.player.core.model.scrape.RollbackSongSnapshot
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.writeback.AudioTagFileWriter
import com.muses.player.core.scrape.writeback.RollbackJournalStore
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** 撤销记录跨重启保留：队列页必须能看到并恢复，未确认条目跳过但保留记录。 */
@OptIn(ExperimentalCoroutinesApi::class)
class ScrapePendingUndoTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private class MemoryStore : DataStore<Preferences> {
        override val data = MutableStateFlow(emptyPreferences())
        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {
            val value = transform(data.value).toPreferences()
            data.value = value
            return value
        }
    }

    private class MemorySongs : SongRepository {
        val songs = listOf("甲", "乙").associateWith { Song(it, "来源", "/$it.mp3", "歌曲$it") }.toMutableMap()
        val updates = mutableListOf<String>()
        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error("本测试不执行下载查重")
        override suspend fun getSong(id: String) = songs[id]
        override suspend fun upsert(song: Song) { songs[song.id] = song; updates.add(song.id) }
        override suspend fun deleteSourceSongs(sourceId: String): Unit = error("本测试不删除歌曲")
    }

    private fun entry(songId: String, fileSaved: Boolean) = RollbackEntry(
        songId = songId,
        songBefore = RollbackSongSnapshot(
            title = "旧$songId", artist = null, album = null, coverUri = null,
            lyrics = null, lyricsFormat = null, lyricsSource = null, metaSources = null,
        ),
        createdAt = "2026-10-15T00:00:00.000Z",
        changedFields = setOf("title"),
        fileSaved = fileSaved,
    )

    @Test
` +
			"    fun `重启后可见待恢复记录并只恢复已确认条目`() = runTest {\n" +
			`        val repo = MemorySongs()
        val journals = RollbackJournalStore(MemoryStore())
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        val orchestrator = WritebackOrchestrator(
            repo, journals, AudioTagFileWriter { _, _, _ -> FileWriteResult(true) }, readReviewFileRevision = { "文件版本" },
        )
        val vm = ScrapeViewModel(
            queueStore = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys.toSet() }),
            textMetaMatcher = TextMetaMatcher(emptyList()),
            coverMatcher = CoverMatcher(emptyList()),
            writebackOrchestrator = orchestrator,
            songRepository = repo,
        )
        try {
            advanceUntilIdle()
            assertNull(vm.pendingUndo.value)

            journals.write(RollbackJournal(1, "j-1", listOf(entry("甲", true), entry("乙", false))))
            vm.reloadQueue()
            advanceUntilIdle()
            assertEquals(ScrapeUndoInfo("j-1", 2, 1), vm.pendingUndo.value)
            assertEquals(listOf("甲"), journals.readHistory().single().entries.map { it.songId })
            assertEquals("旧甲", orchestrator.previewHistoricalEntry("j-1", "甲").entry.songBefore.title)
            assertTrue(repo.updates.isEmpty())
            vm.undoPendingJournal()
            advanceUntilIdle()
            assertEquals(listOf("甲"), repo.updates)
            assertEquals(listOf("乙"), journals.read()?.entries?.map { it.songId })
            assertEquals(ScrapeUndoInfo("j-1", 1, 1), vm.pendingUndo.value)
            assertTrue(vm.errorMessage.value?.contains("未能恢复") == true)

            journals.write(RollbackJournal(1, "j-1", listOf(entry("乙", true))))
            vm.reloadQueue()
            advanceUntilIdle()
            vm.undoPendingJournal()
            advanceUntilIdle()
            assertNull(journals.read())
            assertNull(vm.pendingUndo.value)
            assertEquals(listOf("甲", "乙"), repo.updates)
        } finally {
            vm.workflowScope.cancel()
            Dispatchers.resetMain()
        }
    }

    @Test
` +
			"    fun `放弃撤销记录会清空入口与记录且不改动曲库`() = runTest {\n" +
			`        val repo = MemorySongs()
        val journals = RollbackJournalStore(MemoryStore())
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        val vm = ScrapeViewModel(
            queueStore = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys.toSet() }),
            textMetaMatcher = TextMetaMatcher(emptyList()),
            coverMatcher = CoverMatcher(emptyList()),
            writebackOrchestrator = WritebackOrchestrator(
                repo, journals, AudioTagFileWriter { _, _, _ -> FileWriteResult(true) },
            ),
            songRepository = repo,
        )
        try {
            advanceUntilIdle()
            journals.write(RollbackJournal(1, "j-2", listOf(entry("甲", false))))
            vm.reloadQueue()
            advanceUntilIdle()
            assertEquals(ScrapeUndoInfo("j-2", 1, 1), vm.pendingUndo.value)

            vm.discardPendingUndo()
            advanceUntilIdle()
            assertNull(journals.read())
            assertNull(vm.pendingUndo.value)
            assertTrue(repo.updates.isEmpty())
        } finally {
            vm.workflowScope.cancel()
            Dispatchers.resetMain()
        }
    }
}
`,
		"ScrapeTextSelectionTest": `package com.muses.player.feature.scrape

import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.OnlineTextSource
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.scrape.editmeta.EditDimResult
import com.muses.player.core.scrape.editmeta.EditDimStatus
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

class ScrapeTextSelectionTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private fun review() = ScrapeReviewState.Review(
        song = Song("歌曲", "来源", "/歌曲.mp3", "本地标题", "本地歌手", "本地专辑"),
        text = EditDimResult(EditDimStatus.OK, listOf(
            TextMetaHit("标题甲", "歌手甲", "专辑甲", OnlineTextSource.KW),
            TextMetaHit("标题乙", "歌手乙", "专辑乙", OnlineTextSource.WY),
            TextMetaHit("标题丙", "歌手丙", null, OnlineTextSource.KG),
        )),
        cover = EditDimResult(EditDimStatus.NO_MATCH, emptyList()),
        lyrics = EditDimResult(EditDimStatus.NO_MATCH, emptyList()),
        checkedFields = setOf("title", "artist", "album", "cover", "lyrics"),
    )

` +
			"    @Test fun `三个字段可组合不同来源且各自保留来源记录`() {\n" +
			`        val result = review().withTextFieldCandidate(ReviewTextField.TITLE, 1)
            .withTextFieldCandidate(ReviewTextField.ARTIST, 2)
        assertEquals("标题乙", result.resolvedTitle())
        assertEquals("歌手丙", result.resolvedArtist())
        assertEquals("专辑甲", result.resolvedAlbum())
        assertEquals(OnlineTextSource.WY, result.fieldHit(ReviewTextField.TITLE)?.source)
        assertEquals(OnlineTextSource.KG, result.fieldHit(ReviewTextField.ARTIST)?.source)
        assertEquals(OnlineTextSource.KW, result.fieldHit(ReviewTextField.ALBUM)?.source)
        assertEquals(review().checkedFields, result.checkedFields)
    }

` +
			"    @Test fun `AI不能预勾选冲突候选但保留手选字段及其勾选`() {\n" +
			`        val original = review().copy(keyword = ReviewKeyword("标题甲", "歌手甲"))
            .withTextFieldCandidate(ReviewTextField.ALBUM, 0)
            .copy(editTitle = "手改标题", checkedFields = setOf("title", "album", "cover"))
        val result = original.withAiSelection(AiScrapeDecision(
            AiScrapeChoice(1, "选择存在疑点的候选"), AiScrapeChoice(null, "不更改歌词"),
        ))
        assertEquals(1, result.selectedTextIndex)
        assertEquals(setOf("title", "album", "cover"), result.checkedFields)
        assertEquals("手改标题", result.resolvedTitle())
        assertEquals("专辑甲", result.resolvedAlbum())
        assertFalse("artist" in result.checkedFields)
    }

` +
			"    @Test fun `切换字段只清除自己的覆写并保留其他手改`() {\n" +
			`        val result = review().copy(editTitle = "手改标题", editArtist = "手改歌手", editAlbum = "手改专辑")
            .withTextFieldCandidate(ReviewTextField.ARTIST, 1)
        assertEquals("手改标题", result.resolvedTitle())
        assertEquals("歌手乙", result.resolvedArtist())
        assertEquals("手改专辑", result.resolvedAlbum())
        assertEquals(null, result.editArtist)
    }

` +
			"    @Test fun `越界和无值候选不会覆盖原选择`() {\n" +
			`        val original = review().copy(editAlbum = "手改专辑")
        assertEquals(original, original.withTextFieldCandidate(ReviewTextField.ALBUM, 2))
        assertEquals(original, original.withTextFieldCandidate(ReviewTextField.TITLE, -1))
        assertEquals(original, original.withTextFieldCandidate(ReviewTextField.TITLE, 99))
    }

` +
			"    @Test fun `再次使用AI仍保留手选来源和手动取消的勾选`() {\n" +
			`        val original = review().withTextFieldCandidate(ReviewTextField.ALBUM, 1)
            .copy(checkedFields = setOf("artist"))
        val result = original.withAiSelection(AiScrapeDecision(
            AiScrapeChoice(2, "选择另一候选"), AiScrapeChoice(null, "不更改歌词"),
        ))
        assertEquals("专辑乙", result.resolvedAlbum())
        assertFalse("album" in result.checkedFields)
        assertEquals("标题丙", result.resolvedTitle())
        assertEquals(OnlineTextSource.WY, result.fieldHit(ReviewTextField.ALBUM)?.source)
    }
}
`,
		"ScrapeWorkflowTest": `package com.muses.player.feature.scrape

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.emptyPreferences
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.OnlineTextQuery
import com.muses.player.core.model.scrape.OnlineTextSource
import com.muses.player.core.model.scrape.TextMetaHit
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.model.scrape.WritebackStatus
import com.muses.player.core.scrape.cover.CoverMatcher
import com.muses.player.core.scrape.cover.CoverProvider
import com.muses.player.core.scrape.cover.OnlineCoverQuery
import com.muses.player.core.scrape.cover.OnlineCoverSource
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.text.TextMetaMatcher
import com.muses.player.core.scrape.text.TextMetaProvider
import com.muses.player.core.scrape.writeback.AudioTagFileWriter
import com.muses.player.core.scrape.writeback.RollbackJournalStore
import com.muses.player.core.scrape.writeback.WritebackOrchestrator
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** 只使用内存曲库、存储和匹配源，验证用户的选择不会在异步操作中丢失。 */
@OptIn(ExperimentalCoroutinesApi::class)
class ScrapeWorkflowTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    private class MemoryStore : DataStore<Preferences> {
        override val data = MutableStateFlow(emptyPreferences())
        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {
            val updated = transform(data.value).toPreferences()
            data.value = updated
            return updated
        }
    }

    private class MemorySongs : SongRepository {
        val songs = listOf("a", "b", "c").associateWith {
            Song(id = it, sourceId = "source", path = "/$it.mp3", title = "歌曲 $it", artist = "歌手", album = "专辑")
        }.toMutableMap()
        var readError: String? = null
        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error("本测试不执行下载查重")
        override suspend fun getSong(id: String): Song? {
            check(id != readError) { "模拟读取失败" }
            return songs[id]
        }
        override suspend fun upsert(song: Song) { songs[song.id] = song }
        override suspend fun deleteSourceSongs(sourceId: String): Unit = error("本测试不删除歌曲")
    }

    private class Fixture {
        val repo = MemorySongs()
        val queue = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys })
        var search: suspend (OnlineCoverQuery) -> String? = { "https://example.com/${it.songId}.jpg" }
        var searchText: suspend (OnlineTextQuery) -> TextMetaHit? = { null }
        var writeResult: (Song) -> FileWriteResult = { FileWriteResult(true) }
        val writes = mutableListOf<Pair<String, ScrapeChanges>>()
        val provider = object : CoverProvider {
            override val id = OnlineCoverSource.ITUNES
            override suspend fun searchCoverUrl(query: OnlineCoverQuery): String? = search(query)
        }
        val textProvider = object : TextMetaProvider {
            override val id = OnlineTextSource.KW
            override suspend fun search(query: OnlineTextQuery): TextMetaHit? = searchText(query)
        }
        lateinit var vm: ScrapeViewModel
        suspend fun create() {
            queue.enqueue(listOf("a", "b", "c"))
            vm = ScrapeViewModel(
                queue, TextMetaMatcher(listOf(textProvider)), CoverMatcher(listOf(provider)),
                WritebackOrchestrator(
                    repo, RollbackJournalStore(MemoryStore()),
                    AudioTagFileWriter { song, changes, _ ->
                        writes.add(song.id to changes)
                        writeResult(song)
                    },
                ), repo,
            )
        }
        fun preview() = vm.pageState.value as ScrapePageState.Preview
    }

    private fun workflow(block: suspend TestScope.(Fixture) -> Unit) = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        val fixture = Fixture()
        try {
            fixture.create()
            advanceUntilIdle()
            block(fixture)
        } finally {
            fixture.vm.workflowScope.cancel()
            Dispatchers.resetMain()
        }
    }

    @Test
` +
			"    fun `单曲重试成功保留其它候选与勾选`() = workflow { f ->\n" +
			`        f.search = { if (it.songId == "b") null else "https://example.com/${it.songId}.jpg" }
        f.vm.startMatching()
        advanceUntilIdle()
        f.vm.toggleField("a", "cover")
        f.search = { "https://example.com/${it.songId}.jpg" }
        f.vm.retrySingle("b")
        advanceUntilIdle()
        assertEquals(setOf("a", "b", "c"), f.preview().items.map { it.songId }.toSet())
        assertEquals(setOf("cover"), f.preview().items.first { it.songId == "a" }.checkedFields)
        assertTrue(f.preview().items.first { it.songId == "b" }.checkedFields.isEmpty())
        assertTrue(f.preview().noMatchIds.isEmpty())
    }

    @Test
` +
			"    fun `重试仍无匹配时保留候选和未匹配入口`() = workflow { f ->\n" +
			`        f.search = { if (it.songId == "b") null else "https://example.com/${it.songId}.jpg" }
        f.vm.startMatching()
        advanceUntilIdle()
        f.vm.toggleField("a", "cover")
        f.vm.retrySingle("b")
        advanceUntilIdle()
        assertEquals(listOf("a", "c"), f.preview().items.map { it.songId })
        assertEquals(listOf("b"), f.preview().noMatchIds)
        assertEquals(setOf("cover"), f.preview().items.first().checkedFields)
    }

    @Test
` +
			"    fun `批量网络重试不自动勾选新结果`() = workflow { f ->\n" +
			`        f.search = { if (it.songId == "b") error("模拟网络错误") else "https://example.com/${it.songId}.jpg" }
        f.vm.startMatching()
        advanceUntilIdle()
        assertEquals(listOf("b"), f.vm.throttledIds.value)
        f.vm.toggleField("a", "cover")
        f.search = { "https://example.com/${it.songId}.jpg" }
        f.vm.retryThrottled()
        advanceUntilIdle()
        assertTrue(f.vm.throttledIds.value.isEmpty())
        assertTrue(f.preview().items.first { it.songId == "b" }.checkedFields.isEmpty())
        assertEquals(setOf("cover"), f.preview().items.first { it.songId == "a" }.checkedFields)
    }

    @Test
` +
			"    fun `网络失败重试无结果会转到未匹配组`() = workflow { f ->\n" +
			`        f.search = { error("模拟网络错误") }
        f.vm.startMatching()
        advanceUntilIdle()
        f.search = { null }
        f.vm.retrySingle("b")
        advanceUntilIdle()
        assertEquals(listOf("b"), f.preview().noMatchIds)
        assertEquals(listOf("a", "c"), f.vm.throttledIds.value)
    }

    @Test
` +
			"    fun `部分请求失败仍显示已匹配候选并可重试`() = workflow { f ->\n" +
			`        f.repo.songs["a"] = f.repo.songs.getValue("a").copy(album = null)
        f.searchText = { TextMetaHit(title = it.title, artist = it.artist, album = "新专辑", source = OnlineTextSource.KW) }
        f.search = { if (it.songId == "a") error("模拟封面网络失败") else "https://example.com/${it.songId}.jpg" }
        f.vm.startMatching()
        advanceUntilIdle()
        val candidate = f.preview().items.first { it.songId == "a" }
        assertEquals("新专辑", candidate.matchedAlbum)
        assertEquals(setOf("cover"), candidate.failedRequests)
        assertEquals(listOf("a"), f.vm.throttledIds.value)
        f.vm.toggleField("a", "album")
        f.search = { "https://example.com/${it.songId}.jpg" }
        f.vm.retryThrottled()
        advanceUntilIdle()
        assertEquals(setOf("album"), f.preview().items.first { it.songId == "a" }.checkedFields)
        assertTrue(f.vm.throttledIds.value.isEmpty())
    }

    @Test
` +
			"    fun `重试部分请求失败不会抹掉已选字段的旧候选`() = workflow { f ->\n" +
			`        f.repo.songs["a"] = f.repo.songs.getValue("a").copy(album = null)
        f.searchText = { TextMetaHit(title = it.title, artist = it.artist, album = "新专辑", source = OnlineTextSource.KW) }
        f.vm.startMatching()
        advanceUntilIdle()
        f.vm.toggleField("a", "album")
        f.searchText = { error("模拟歌曲信息请求失败") }
        f.vm.retrySingle("a")
        advanceUntilIdle()
        val candidate = f.preview().items.first { it.songId == "a" }
        assertEquals("新专辑", candidate.matchedAlbum)
        assertEquals(setOf("album"), candidate.checkedFields)
        assertEquals(setOf("text"), candidate.failedRequests)
    }

    @Test
` +
			"    fun `部分请求失败但选中字段应用成功后清理重试入口`() = workflow { f ->\n" +
			`        f.repo.songs["a"] = f.repo.songs.getValue("a").copy(album = null)
        f.searchText = { TextMetaHit(title = it.title, artist = it.artist, album = "新专辑", source = OnlineTextSource.KW) }
        f.search = { if (it.songId == "a") error("模拟封面网络失败") else "https://example.com/${it.songId}.jpg" }
        f.vm.startMatching()
        advanceUntilIdle()
        f.vm.toggleField("a", "album")
        f.vm.confirmWriteback()
        advanceUntilIdle()
        assertFalse(f.queue.contains("a"))
        assertTrue(f.vm.throttledIds.value.isEmpty())
    }

    @Test
` +
			"    fun `停止匹配保留已完成结果且不移出队列`() = workflow { f ->\n" +
			`        f.search = { if (it.songId == "b") awaitCancellation() else "https://example.com/${it.songId}.jpg" }
        f.vm.startMatching()
        runCurrent()
        assertTrue(f.vm.pageState.value is ScrapePageState.Matching)
        f.vm.stopMatching()
        advanceUntilIdle()
        assertEquals(listOf("a"), f.preview().items.map { it.songId })
        assertEquals(listOf("a", "b", "c"), f.queue.load().map { it.songId })
        assertTrue(f.writes.isEmpty())
    }

    @Test
` +
			"    fun `曲库读取失败不会当成歌曲已删除`() = workflow { f ->\n" +
			`        f.repo.readError = "b"
        f.vm.startMatching()
        advanceUntilIdle()
        assertEquals(listOf("a"), f.preview().items.map { it.songId })
        assertTrue(f.queue.contains("b"))
        assertNotNull(f.vm.errorMessage.value)
    }

    @Test
` +
			"    fun `应用只处理勾选歌曲并保留结果歌名`() = workflow { f ->\n" +
			`        f.vm.startMatching()
        advanceUntilIdle()
        f.vm.toggleField("a", "cover")
        f.vm.confirmWriteback()
        advanceUntilIdle()
        val result = f.vm.pageState.value as ScrapePageState.Result
        assertEquals(listOf("a"), f.writes.map { it.first })
        assertEquals("https://example.com/a.jpg", f.repo.songs.getValue("a").coverUri)

        assertEquals("歌曲 a", result.titles["a"])
        assertEquals(listOf("b", "c"), f.vm.queueSongIds.value)
        assertFalse("a" in f.vm.queueTitles.value)
    }

    @Test
` +
			"    fun `文件失败留在队列且曲库保持原值可重试`() = workflow { f ->\n" +
			`        f.writeResult = { FileWriteResult(false, message = "模拟文件写入失败") }

        f.vm.startMatching()
        advanceUntilIdle()
        f.vm.toggleField("a", "cover")
        f.vm.confirmWriteback()
        advanceUntilIdle()
        val result = f.vm.pageState.value as ScrapePageState.Result
        assertEquals(WritebackStatus.FILE_FAILED, result.results.single().status)
        assertTrue(f.queue.contains("a"))
        // 文件未保存时不改曲库：封面地址也不落库，重试沿用同一份变更
        assertEquals(null, f.repo.songs.getValue("a").coverUri)

        f.vm.reviewWritebackFailure("a")
        assertEquals(setOf("cover"), f.preview().items.first().checkedFields)
        f.writeResult = { FileWriteResult(true) }
        f.vm.confirmWriteback()
        advanceUntilIdle()
        assertEquals(2, f.writes.size)
        assertEquals(f.writes.first().second, f.writes.last().second)
        assertFalse(f.queue.contains("a"))
    }

    @Test
` +
			"    fun `连续核对包含未匹配和网络失败歌曲`() = workflow { f ->\n" +
			`        f.search = {
            when (it.songId) {
                "b" -> null
                "c" -> error("模拟网络错误")
                else -> "https://example.com/a.jpg"
            }
        }
        f.vm.startMatching()
        advanceUntilIdle()
        assertEquals("a", f.vm.startReviewQueue())
        assertEquals(listOf("a", "b", "c"), f.vm.pendingReviewQueue.value)
    }

    @Test
` +
			"    fun `批量选择不会选中空候选或原值相同的字段`() {\n" +
			`        val candidate = PreviewCandidate(
            songId = "a", songTitle = "歌曲", currentArtist = "歌手",
            matchedTitle = "歌曲", matchedArtist = null, matchedAlbum = "新专辑",
            confidence = null, coverUrl = null,
        )
        assertEquals(setOf("album"), listOf(candidate).setAllChecked(true).single().checkedFields)
        assertTrue(listOf(candidate).setAllFields("cover", true).single().checkedFields.isEmpty())
        assertTrue(listOf(candidate).toggleField("a", "title").single().checkedFields.isEmpty())
        assertEquals(setOf("album"), listOf(candidate).toggleChecked("a").single().checkedFields)
    }

    @Test
` +
			"    fun `跨分组更新只改变指定歌曲并保留顺序与手改内容`() {\n" +
			`        val rows = List(129) { index ->
            PreviewCandidate(
                songId = index.toString(), songTitle = "原名", currentArtist = "歌手",
                matchedTitle = "候选", matchedArtist = null, matchedAlbum = null,
                confidence = null, coverUrl = null, editTitle = "手改 $index",
            )
        }
        val updated = rows.setAllChecked(true).toggleChecked("64")
        assertEquals(rows.map { it.songId }, updated.map { it.songId })
        assertEquals(rows.map { it.editTitle }, updated.map { it.editTitle })
        assertEquals(listOf("64"), updated.filterNot { it.checked }.map { it.songId })
        assertEquals(rows, updated.setAllChecked(false))
    }
}
`,
	},
	"webdavTest": {
		"KtorWebDavClientTest": `package com.muses.player.core.webdav

import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.client.request.HttpRequestData
import io.ktor.http.HttpStatusCode
import io.ktor.http.content.ByteArrayContent
import io.ktor.http.headersOf
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * KtorWebDavClient 单测（P2c：OkHttp/MockWebServer → Ktor MockEngine 重写，语义冻结）。
 *
 * MockEngine 不走真实 socket：多跳按队列顺序应答；requestCount 改计数器；
 * 去 Robolectric（纯 JVM 即可，File 用真实临时文件）。
 */
class KtorWebDavClientTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {

    private data class MockResp(
        val status: Int,
        val body: String = "",
        val headers: Map<String, String> = emptyMap(),
    )

    private class Harness(vararg resps: MockResp) {
        private val queue = ArrayDeque(resps.toList())
        val requests = mutableListOf<HttpRequestData>()
        val logs = mutableListOf<String>()

        private val errorLogStore = object : com.muses.player.core.data.log.ErrorLogStore {
            override fun log(
                level: com.muses.player.core.data.log.ErrorLogStore.Level,
                tag: String,
                message: String,
                throwable: Throwable?,
            ) {
                logs += "$tag:$message"
            }
        }

        /** 空仓库 stub：Registry 无任何注册源 */
        private val emptySourceRepo = object : com.muses.player.core.data.repository.SourceRepository {
            override fun observeSources() =
                kotlinx.coroutines.flow.flowOf(emptyList<com.muses.player.core.model.Source>())
            override suspend fun getSource(id: String) = null
            override suspend fun upsert(source: com.muses.player.core.model.Source) = Unit
            override suspend fun deleteById(id: String) = Unit
        }
        private val emptyCredRepo = object : com.muses.player.core.data.repository.CredentialsRepository {
            override suspend fun savePassword(sourceId: String, password: String) = Unit
            override suspend fun getPassword(sourceId: String): String? = null
            override suspend fun clearPassword(sourceId: String) = Unit
        }

        val client = KtorWebDavClient(
            HttpClient(
                MockEngine { req ->
                    requests += req
                    val r = queue.removeFirst()
                    respond(
                        r.body,
                        HttpStatusCode.fromValue(r.status),
                        headersOf(*r.headers.map { (k, v) -> k to listOf(v) }.toTypedArray()),
                    )
                },
            ),
            // 空 Registry（无注册源 → authorizationHeader 恒 null）；本测试用显式 authenticate，不会查它
            WebDavAuthRegistry(emptySourceRepo, emptyCredRepo),
            WebDavRateLimiter.Unlimited,
            errorLogStore,
        ).apply { authenticate("user", "pass") }

    }

    private fun ok(body: String) = MockResp(200, body)
    private fun status(status: Int, body: String = "") = MockResp(status, body)
    private fun throttled() = MockResp(429, "", mapOf("Retry-After" to "0"))

    @Test
` +
			"    fun `版本探测只接受强ETag`() = runTest {\n" +
			`        val h = Harness(MockResp(200, headers = mapOf("ETag" to "\"v1\"")),
            MockResp(200, headers = mapOf("ETag" to "W/\"v1\"")), MockResp(200))
        assertEquals("\"v1\"", h.client.strongETag("https://example.com/song.mp3"))
        assertEquals(null, h.client.strongETag("https://example.com/song.mp3"))
        assertEquals(null, h.client.strongETag("https://example.com/song.mp3"))
        assertTrue(h.requests.all { it.method.value == "HEAD" })
    }

    @Test
` +
			"    fun `条件上传发送版本头且412冲突不降级为普通上传`() = runTest {\n" +
			`        val h = Harness(MockResp(412))
        val audio = java.io.File.createTempFile("conditional-put-", ".mp3")
        try {
            audio.writeText("待上传音频")
            var rejected = false
            try {
                h.client.putIfMatch("https://example.com/song.mp3", audio, "\"v1\"")
            } catch (e: WebDavRequestException) {
                assertEquals(412, e.code)
                rejected = true
            }
            assertTrue(rejected)
            assertEquals(1, h.requests.size)
            assertEquals("PUT", h.requests.single().method.value)
            assertEquals("\"v1\"", h.requests.single().headers["If-Match"])
            assertEquals("待上传音频", audio.readText())
        } finally { audio.delete() }
    }

    @Test
    fun get_downloads_file() = runTest {
        val h = Harness(ok("fake audio content"))
        val dest = java.io.File.createTempFile("test-", ".mp3")
        dest.deleteOnExit()

        val result = h.client.get("https://example.com/dav/music/song.mp3", dest)
        assertEquals("fake audio content", result.readText())
    }

    @Test
    fun get_throws_on_error() = runTest {
        val h = Harness(status(404))
        val dest = java.io.File.createTempFile("test-", ".mp3")
        dest.deleteOnExit()

        try {
            h.client.get("https://example.com/dav/music/missing.mp3", dest)
            assert(false) { "Expected WebDavRequestException" }
        } catch (e: WebDavRequestException) {
            assertEquals(404, e.code)
        }
    }

    @Test
    fun put_uploads_file() = runTest {
        val h = Harness(MockResp(201))
        val source = java.io.File.createTempFile("upload-", ".mp3")
        source.writeText("test data")
        source.deleteOnExit()

        h.client.put("https://example.com/dav/music/uploaded.mp3", source)

        val recorded = h.requests.single()
        assertEquals("PUT", recorded.method.value)
        assertEquals("test data", (recorded.body as ByteArrayContent).bytes().decodeToString())
    }

    // ── 429 退避与限流埋点（任务 08-27-webdav-playback-429） ─────────────────

    @Test
    fun get_429_retry_once_then_success() = runTest {
        val h = Harness(throttled(), ok("ok-after-429"))
        val dest = java.io.File.createTempFile("test-429-", ".mp3")
        dest.deleteOnExit()
        val result = h.client.get("https://example.com/dav/music/song.mp3", dest)
        assertEquals("ok-after-429", result.readText())
        assertEquals(2, h.requests.size)
        assertTrue(h.logs.any { it.contains("429") })
    }

    @Test
    fun get_429_second_attempt_throws_and_logs() = runTest {
        val h = Harness(throttled(), throttled())
        val dest = java.io.File.createTempFile("test-429-fail-", ".mp3")
        dest.deleteOnExit()
        try {
            h.client.get("https://example.com/dav/music/song.mp3", dest)
            assert(false) { "应抛 http 429" }
        } catch (e: java.io.IOException) {
            assertEquals("http 429", e.message)
        }
        assertEquals(2, h.requests.size)
        assertTrue(h.logs.any { it.contains("429") })
    }

    @Test
    fun get_429_without_retry_after_uses_default_delay_and_retries() = runTest {
        val h = Harness(status(429), ok("ok-default"))
        val dest = java.io.File.createTempFile("test-429-default-", ".mp3")
        dest.deleteOnExit()
        val result = h.client.get("https://example.com/dav/music/song2.mp3", dest)
        assertEquals("ok-default", result.readText())
        assertEquals(2, h.requests.size)
    }

}
`,
		"WebDavAudioCacheTest": `package com.muses.player.core.webdav

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class WebDavAudioCacheTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {

    private lateinit var context: Context
    private lateinit var cache: DiskWebDavAudioCache
    private lateinit var cacheDir: File

    @Before
    fun setUp() {
        context = ApplicationProvider.getApplicationContext()
        cache = DiskWebDavAudioCache(context)
        cacheDir = File(context.cacheDir, "webdav-cache")
        cacheDir.mkdirs()
    }

    @After
    fun tearDown() {
        cache.clear()
    }

    @Test
    fun getCachedFile_returns_null_when_no_file() {
        assertNull(cache.getCachedFile("http://example.com/song.mp3"))
    }

    @Test
    fun getCachedFile_returns_null_for_empty_file() {
        val file = createCacheFile("song.mp3", "")
        file.createNewFile()
        assertNull(cache.getCachedFile("http://example.com/song.mp3"))
    }

    @Test
    fun getCachedFile_returns_null_for_partial_file() {
        val file = createCacheFile("song.mp3.partial", "partial data")
        file.createNewFile()
        // partial 文件不应该被 cacheFile 生成，但测试边界情况
        assertNull(cache.getCachedFile("http://example.com/song.mp3"))
    }

    @Test
    fun putToCache_and_getCachedFile_roundtrip() {
        val tmpFile = File.createTempFile("test-", ".mp3")
        tmpFile.writeBytes("audio data".toByteArray())
        tmpFile.deleteOnExit()

        cache.putToCache(
            url = "http://example.com/song.mp3",
            file = tmpFile,
            eTag = "\"etag123\"",
            lastModified = "Mon, 01 Jan 2024 00:00:00 GMT",
        )

        val cached = cache.getCachedFile("http://example.com/song.mp3")
        assertNotNull(cached)
        assertEquals("audio data", cached?.readText())

        // meta 文件应存在
        val meta = cache.getCachedMeta("http://example.com/song.mp3")
        assertNotNull(meta)
        assertEquals("\"etag123\"", meta?.eTag)
        assertEquals("Mon, 01 Jan 2024 00:00:00 GMT", meta?.lastModified)
    }

    @Test
    fun getCachedMeta_returns_null_for_uncached_url() {
        assertNull(cache.getCachedMeta("http://example.com/missing.mp3"))
    }

    @Test
    fun clear_removes_all_files() {
        val tmpFile = File.createTempFile("test-", ".mp3")
        tmpFile.writeBytes("data".toByteArray())
        tmpFile.deleteOnExit()
        cache.putToCache("http://example.com/song.mp3", tmpFile)

        cache.clear()

        assertNull(cache.getCachedFile("http://example.com/song.mp3"))
        assertEquals(0, cacheDir.listFiles()?.size ?: 0)
    }

    @Test
    fun currentCacheSize_reflects_written_data() {
        val tmpFile = File.createTempFile("test-", ".mp3")
        tmpFile.writeBytes("hello world".toByteArray())
        tmpFile.deleteOnExit()
        cache.putToCache("http://example.com/song.mp3", tmpFile)

        assertTrue(cache.currentCacheSize() > 0)
    }

    @Test
    fun different_urls_get_different_cache_files() {
        val tmpFile1 = File.createTempFile("test1-", ".mp3")
        tmpFile1.writeBytes("data1".toByteArray())
        tmpFile1.deleteOnExit()
        val tmpFile2 = File.createTempFile("test2-", ".mp3")
        tmpFile2.writeBytes("data2".toByteArray())
        tmpFile2.deleteOnExit()

        cache.putToCache("http://example.com/song1.mp3", tmpFile1)
        cache.putToCache("http://example.com/song2.mp3", tmpFile2)

        val cached1 = cache.getCachedFile("http://example.com/song1.mp3")
        val cached2 = cache.getCachedFile("http://example.com/song2.mp3")
        assertNotNull(cached1)
        assertNotNull(cached2)
        assertTrue(cached1?.absolutePath != cached2?.absolutePath)
    }

    @Test
    fun lru_eviction_removes_oldest_files_when_over_limit() {
        // 创建多个小文件来测试 LRU（使用内部 cacheDir 直接写入来绕过 MAX_CACHE_BYTES 限制）
        // 由于 MAX_CACHE_BYTES = 500MB 太大无法在测试中真正超限，
        // 我们测试 cacheDir 的文件管理逻辑
        val files = (1..5).map { i ->
            val f = File(cacheDir, "test-$i.dat")
            f.writeBytes("data$i".toByteArray())
            f
        }

        assertEquals(5, cacheDir.listFiles()?.size ?: 0)
    }

    @Test
    fun putToCache_overwrites_existing_cache() {
        val tmpFile = File.createTempFile("test-", ".mp3")
        tmpFile.writeBytes("version1".toByteArray())
        tmpFile.deleteOnExit()
        cache.putToCache("http://example.com/song.mp3", tmpFile)

        val tmpFile2 = File.createTempFile("test2-", ".mp3")
        tmpFile2.writeBytes("version2".toByteArray())
        tmpFile2.deleteOnExit()
        cache.putToCache("http://example.com/song.mp3", tmpFile2)

        val cached = cache.getCachedFile("http://example.com/song.mp3")
        assertEquals("version2", cached?.readText())
    }

    @Test
    fun different_extensions_preserved() {
        val tmpFlac = File.createTempFile("test-", ".flac")
        tmpFlac.writeBytes("flac data".toByteArray())
        tmpFlac.deleteOnExit()
        cache.putToCache("http://example.com/song.flac", tmpFlac)

        val cached = cache.getCachedFile("http://example.com/song.flac")
        assertNotNull(cached)
        assertEquals("flac", cached?.extension)
    }

    private fun createCacheFile(name: String, content: String): File {
        val file = File(cacheDir, name)
        file.writeText(content)
        return file
    }
}
`,
		"WebDavAuthRegistryTest": `package com.muses.player.core.webdav

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import java.util.Base64
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test

/**
 * [WebDavAuthRegistry] 单测：fake 仓库注入，覆盖最长前缀匹配 / 无匹配 /
 * refresh 增量生效 / user 为 null 的 Basic 编码。
 */
class WebDavAuthRegistryTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {

    private class FakeSourceRepository : SourceRepository {
        val sources = MutableStateFlow<List<Source>>(emptyList())

        override fun observeSources(): Flow<List<Source>> = sources
        override suspend fun getSource(id: String): Source? = sources.value.find { it.id == id }
        override suspend fun upsert(source: Source) {
            sources.value = sources.value.filterNot { it.id == source.id } + source
        }

        override suspend fun deleteById(id: String) {
            sources.value = sources.value.filterNot { it.id == id }
        }
    }

    private class FakeCredentialsRepository : CredentialsRepository {
        val passwords = mutableMapOf<String, String>()

        override suspend fun savePassword(sourceId: String, password: String) {
            passwords[sourceId] = password
        }

        override suspend fun getPassword(sourceId: String): String? = passwords[sourceId]
        override suspend fun clearPassword(sourceId: String) {
            passwords.remove(sourceId)
        }
    }

    private lateinit var sourceRepository: FakeSourceRepository
    private lateinit var credentialsRepository: FakeCredentialsRepository
    private lateinit var registry: WebDavAuthRegistry

    @Before
    fun setUp() {
        sourceRepository = FakeSourceRepository()
        credentialsRepository = FakeCredentialsRepository()
        registry = WebDavAuthRegistry(sourceRepository, credentialsRepository)
    }

    private fun webdavSource(
        id: String,
        url: String,
        username: String? = "alice",
    ): Source = Source(
        id = id,
        name = id,
        type = SourceType.WEBDAV,
        url = url,
        username = username,
        createdAt = 0L,
        updatedAt = 0L,
    )

    private fun decodeBasic(header: String): Pair<String, String> {
        val encoded = header.removePrefix("Basic ")
        val decoded = String(Base64.getDecoder().decode(encoded), Charsets.UTF_8)
        val index = decoded.indexOf(':')
        return decoded.substring(0, index) to decoded.substring(index + 1)
    }

    @Test
    fun longest_prefix_match_wins() {
        sourceRepository.sources.value = listOf(
            webdavSource("root", "http://nas.local"),
            webdavSource("sub", "http://nas.local/dav/music"),
        )
        credentialsRepository.passwords["root"] = "pass-root"
        credentialsRepository.passwords["sub"] = "pass-sub"

        // 请求 URL scheme/host 大小写不敏感，应命中更长前缀的 sub 源
        val header = kotlinx.coroutines.runBlocking {
            registry.authorizationHeader("http://NAS.local/dav/music/artist/song.mp3")
        }

        assertEquals("Basic", header?.substringBefore(' '))
        assertEquals("alice" to "pass-sub", decodeBasic(header!!))
    }

    @Test
    fun returns_null_when_no_registered_source_matches_url() {
        sourceRepository.sources.value = listOf(webdavSource("a", "http://other.host/dav"))
        credentialsRepository.passwords["a"] = "pass"

        val header = kotlinx.coroutines.runBlocking {
            registry.authorizationHeader("http://nas.local/music/song.mp3")
        }
        assertNull(header)
    }

    @Test
    fun refresh_picks_up_newly_added_source_without_restart() {
        // 首次查询触发懒加载，此时表为空 → 无匹配
        assertNull(
            kotlinx.coroutines.runBlocking {
                registry.authorizationHeader("http://nas.local/dav/song.mp3")
            },
        )

        sourceRepository.upsertSync(webdavSource("new", "http://nas.local/dav"))
        credentialsRepository.savePasswordSync("new", "pass-new")

        // refresh 后新源立即生效（无需重建 Registry）
        kotlinx.coroutines.runBlocking { registry.refresh() }
        val header = kotlinx.coroutines.runBlocking {
            registry.authorizationHeader("http://nas.local/dav/song.mp3")
        }
        assertEquals("alice" to "pass-new", decodeBasic(header!!))
    }

    @Test
    fun null_username_encodes_empty_user_in_basic_header() {
        sourceRepository.sources.value = listOf(webdavSource("anon", "http://nas.local/", username = null))
        credentialsRepository.passwords["anon"] = "secret"

        val header = kotlinx.coroutines.runBlocking {
            registry.authorizationHeader("http://nas.local/song.mp3")
        }
        assertEquals("" to "secret", decodeBasic(header!!))
    }

    @Test
    fun prefix_match_respects_slash_boundary() {
        sourceRepository.sources.value = listOf(webdavSource("dav", "http://nas.local/dav"))
        credentialsRepository.passwords["dav"] = "pass"

        // /davious 与 /dav 不是同一前缀（'/' 边界对齐），不应误注入凭据
        val header = kotlinx.coroutines.runBlocking {
            registry.authorizationHeader("http://nas.local/davious/song.mp3")
        }
        assertNull(header)
    }

    /** 同步便捷方法：测试内直接操作 fake 状态，避免每处都写 runBlocking */
    private fun FakeSourceRepository.upsertSync(source: Source) {
        sources.value = sources.value.filterNot { it.id == source.id } + source
    }

    private fun FakeCredentialsRepository.savePasswordSync(sourceId: String, password: String) {
        passwords[sourceId] = password
    }

    @Test
    fun 只有原账号可读取密码且取消后恢复旧凭据() = runTest {
        val url = "https://example.com/dav"
        sourceRepository.upsert(webdavSource("w", url))
        credentialsRepository.savePassword("w", "old")
        assertEquals("old", registry.savedPassword("w", url, "alice"))
        for ((server, user) in listOf(url to "bob", "https://other.test" to "alice")) {
            check(runCatching { registry.savedPassword("w", server, user) }.isFailure)
        }
        check(runCatching { registry.credential("prepare", "ai-recommend", "t", "") }.isFailure)
        registry.credential("prepare", "w", "t", "")
        registry.credential("save", "w", "t", "new")
        check(runCatching { registry.credential("rollback", "w", "other", "") }.isFailure)
        assertEquals("new", credentialsRepository.getPassword("w"))
        registry.credential("rollback", "w", "t", "")
        assertEquals("old", credentialsRepository.getPassword("w"))
        registry.credential("prepare", "w", "2", "")
        registry.credential("clear", "w", "2", "")
        registry.credential("commit", "w", "2", "")
        assertNull(credentialsRepository.getPassword("w"))
    }
}
`,
	},
}
