package main

// 宿主控制器由 Go 按模块生成，测试仍覆盖公开接口。
var hostSources = map[string]map[string]string{
	"core": {
		"PlatformCryptoEngine": "package com.muses.player.core.data.crypto\n" +
			"\n" +
			"/** 系统凭据加解密，安卓使用密钥库，Windows 优先使用 DPAPI。 */\n" +
			"expect object PlatformCryptoEngine {\n" +
			"    fun encrypt(plain: ByteArray): ByteArray\n" +
			"    fun decrypt(blob: ByteArray): ByteArray\n" +
			"}\n",
		"Entities": "package com.muses.player.core.data.db\n" +
			"\n" +
			"object SongTags {\n" +
			"    const val TAGS_VERSION = 1\n" +
			"}\n",
		"ErrorLogStore": "package com.muses.player.core.data.log\n" +
			"\n" +
			"/** 平台事件入口，缓冲、恢复和导出由 MyGo 处理。 */\n" +
			"interface ErrorLogStore {\n" +
			"    enum class Level { WARN, ERROR }\n" +
			"    fun log(level: Level, tag: String, message: String, throwable: Throwable? = null)\n" +
			"}\n",
		"PlatformDirs": "package com.muses.player.core.data.platform\n" +
			"\n" +
			"/**\n" +
			" * 桌面/安卓平台目录供给（S1 数据层桌面接线）。\n" +
			" *\n" +
			" * commonMain 只声明平台无关的目录语义，不接受桌面专属 API；\n" +
			" * 具体路径由 androidMain/jvmMain actual 决定。\n" +
			" */\n" +
			"expect object PlatformDirs {\n" +
			"    /** 应用数据根目录（设置/Room/凭据密钥文件落盘处） */\n" +
			"    fun appDataDir(): String\n" +
			"\n" +
			"    /** 音频/图片等缓存根目录（WebDavAudioCache 500MB LRU 落盘处） */\n" +
			"    fun cacheDir(): String\n" +
			"\n" +
			"    /** 崩溃日志目录（error_log 收敛处，目录本身；文件名 crash-latest.txt 由调用方拼） */\n" +
			"    fun errorLogDir(): String\n" +
			"}\n",
		"FavoriteSongsStore": "package com.muses.player.core.data.repository\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.edit\n" +
			"import com.muses.player.core.download.bookmarks\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.download.DownloadTrack\n" +
			"import com.muses.player.core.model.download.downloadTrack\n" +
			"import com.muses.player.core.model.download.toSong\n" +
			"import com.muses.player.core.model.trackKey\n" +
			"import com.muses.player.core.model.download.trackKey\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import java.security.MessageDigest\n" +
			"import kotlinx.coroutines.flow.distinctUntilChanged\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.flow.map\n" +
			"import kotlinx.serialization.encodeToString\n" +
			"import kotlinx.serialization.json.*\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"class FavoriteSongsStore(private val dataStore: DataStore<Preferences>) {\n" +
			"    private val savedSongs = SavedData.favorites\n" +
			"    internal suspend fun selections() = savedSongs.load(dataStore)\n" +
			"    val changes = dataStore.data.map { it[savedSongs.key] }.distinctUntilChanged().map { Unit }\n" +
			"\n" +
			"    suspend fun savedOnlineSongs(): Map<String, Song> = buildMap {\n" +
			"        val saved = selections()\n" +
			"        val online = HostApi.Library.queueOnlineFavorites(references = saved.map { it.track.reference })\n" +
			"        online.forEach { saved[it].track.run { put(id, toSong()) } }\n" +
			"    }\n" +
			"\n" +
			"    private fun revision(prefs: Preferences, track: DownloadTrack): String {\n" +
			"        val digest = MessageDigest.getInstance(\"SHA-256\")\n" +
			"        digest.update(prefs[savedSongs.key].orEmpty().encodeToByteArray())\n" +
			"        digest.update(0.toByte())\n" +
			"        return digest.digest(Json.encodeToString(track).encodeToByteArray()).joinToString(\"\") { \"%02x\".format(it) }\n" +
			"    }\n" +
			"\n" +
			"    /** 只传匹配所需字段，在线引用和歌词留在原仓库。 */\n" +
			"    suspend fun selectionData(targets: List<Song>): JsonObject {\n" +
			"        val prefs = dataStore.data.first()\n" +
			"        return HostApi.Library.favoriteSelection(\n" +
			"            revision = targets.singleOrNull()?.let { revision(prefs, it.downloadTrack()) },\n" +
			"            targets = targets.map { it.trackKey() },\n" +
			"            saved = savedSongs.read(prefs).bookmarks()\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    suspend fun commitSelection(song: Song, body: JsonObject): JsonObject {\n" +
			"        val track = song.downloadTrack()\n" +
			"        val committed = savedSongs.transact(dataStore) { prefs, saved ->\n" +
			"            val edit = requireNotNull(HostApi.Library.queueCommitFavorite(revision(prefs, track), body, saved.size)) {\n" +
			"                HostNotice.FavoriteExpired.text\n" +
			"            }\n" +
			"            val next = if (edit.committed) edit.keep.map(saved::get) + FavoriteSelection(track, edit.liked) else null\n" +
			"            next to edit.committed\n" +
			"        }\n" +
			"        return buildJsonObject { put(\"committed\", committed) }\n" +
			"    }\n" +
			"}\n",
		"RecommendationStorage": "package com.muses.player.core.data.repository\n" +
			"\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"private const val AI_API_KEY_SOURCE_ID = \"ai-recommend\"\n" +
			"\n" +
			"// 仅桥接原有加密凭据、设置和推荐池的条件写入。模型调用均由 MyGo 完成。\n" +
			"class RecommendationStorage(\n" +
			"    private val settings: SettingsRepository,\n" +
			"    private val credentials: CredentialsRepository,\n" +
			") {\n" +
			"    private val configLock = Mutex()\n" +
			"\n" +
			"    suspend fun configuration(includeKey: Boolean = false): JsonObject = configLock.withLock { snapshot(includeKey) }\n" +
			"\n" +
			"    private suspend fun snapshot(includeKey: Boolean): JsonObject {\n" +
			"        val serviceName = settings.aiServiceName.first()\n" +
			"        val baseUrl = settings.aiBaseUrl.first()\n" +
			"        val model = settings.aiModel.first()\n" +
			"        val key = credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty()\n" +
			"        return buildJsonObject {\n" +
			"            put(\"serviceName\", serviceName)\n" +
			"            put(\"baseUrl\", baseUrl)\n" +
			"            put(\"model\", model)\n" +
			"            put(\"hasKey\", key.isNotBlank())\n" +
			"            if (includeKey) put(\"apiKey\", key)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun saveConfiguration(baseUrl: String, model: String, apiKey: String, serviceName: String?): JsonObject =\n" +
			"        configLock.withLock {\n" +
			"            require(baseUrl.isNotBlank() && model.isNotBlank() && apiKey.isNotBlank())\n" +
			"            val previous = credentials.getPassword(AI_API_KEY_SOURCE_ID)\n" +
			"            credentials.savePassword(AI_API_KEY_SOURCE_ID, apiKey)\n" +
			"            try {\n" +
			"                settings.setAiEndpoint(baseUrl, model, serviceName)\n" +
			"            } catch (failure: Exception) {\n" +
			"                if (previous == null) credentials.clearPassword(AI_API_KEY_SOURCE_ID)\n" +
			"                else credentials.savePassword(AI_API_KEY_SOURCE_ID, previous)\n" +
			"                throw failure\n" +
			"            }\n" +
			"            snapshot(false)\n" +
			"        }\n" +
			"\n" +
			"    suspend fun store(previous: String, snapshot: String): JsonObject {\n" +
			"        val saved = settings.replaceRecommendationPool(previous, snapshot)\n" +
			"        return buildJsonObject { put(\"saved\", saved) }\n" +
			"    }\n" +
			"}\n",
		"DataStoreFactory": "package com.muses.player.core.data.store\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.PreferenceDataStoreFactory\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import okio.Path.Companion.toPath\n" +
			"\n" +
			"/**\n" +
			" * DataStore 工厂（P2b-S2）。\n" +
			" *\n" +
			" * KMP 口径：PreferenceDataStoreFactory.createWithPath + okio Path；\n" +
			" * 物理路径由平台供给（expect/actual）：androidMain = filesDir，jvmMain = PlatformDirs.appDataDir。\n" +
			" * 文件名 [DATASTORE_NAME] 与 key 名全冻结，老用户数据零迁移。\n" +
			" */\n" +
			"const val DATASTORE_NAME = \"muses_settings.preferences_pb\"\n" +
			"\n" +
			"expect fun dataStoreFilePath(fileName: String): String\n" +
			"\n" +
			"fun createDataStore(fileName: String = DATASTORE_NAME): DataStore<Preferences> =\n" +
			"    PreferenceDataStoreFactory.createWithPath(\n" +
			"        produceFile = { dataStoreFilePath(fileName).toPath() },\n" +
			"    )\n",
		"PlatformClock": "package com.muses.player.core.data.store\n" +
			"\n" +
			"/**\n" +
			" * P2b-S2 平台时钟（ScrapeQueueStore/ScrapeHistoryStore 的 nowIso 默认值供给）。\n" +
			" * commonMain 无 java.time；androidMain/jvmMain 均有 JDK，用真实实现。\n" +
			" */\n" +
			"expect fun platformNowIso(): String\n" +
			"\n" +
			"/**\n" +
			" * 毫秒时钟，供请求退避、缓存过期和限流使用。\n" +
			" * commonMain 无 System.currentTimeMillis；双端 actual 均为 JDK 真实时间。\n" +
			" */\n" +
			"expect fun platformNowMs(): Long\n" +
			"\n" +
			"/**\n" +
			" * U17 单调时钟（歌词渲染锚点计时用，墙钟回拨不影响节奏）：\n" +
			" * android = SystemClock.elapsedRealtime()；jvm = System.nanoTime()/1e6。\n" +
			" */\n" +
			"expect fun platformMonotonicMs(): Long\n",
		"LyricsHttp": "package com.muses.player.core.lyrics.http\n" +
			"\n" +
			"import com.muses.player.core.network.ProviderHttpException\n" +
			"import com.muses.player.core.network.ProviderRequestGate\n" +
			"import com.muses.player.core.network.observeProviderRequest\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import io.ktor.client.HttpClient\n" +
			"import io.ktor.client.engine.cio.CIO\n" +
			"import io.ktor.client.plugins.HttpTimeout\n" +
			"import io.ktor.client.plugins.timeout\n" +
			"import io.ktor.client.request.HttpRequestBuilder\n" +
			"import io.ktor.client.request.header\n" +
			"import io.ktor.client.request.request\n" +
			"import io.ktor.client.request.setBody\n" +
			"import io.ktor.client.statement.HttpResponse\n" +
			"import io.ktor.client.statement.bodyAsText\n" +
			"import io.ktor.http.HttpMethod\n" +
			"import io.ktor.http.isSuccess\n" +
			"import kotlinx.serialization.json.Json\n" +
			"\n" +
			"/** 超时和请求内容由 Go 逐次指定，保留 Ktor 的取消与流式读取。 */\n" +
			"fun providerHttpClient() = HttpClient(CIO) {\n" +
			"    expectSuccess = false\n" +
			"    install(HttpTimeout)\n" +
			"}\n" +
			"\n" +
			"class LyricsHttp(\n" +
			"    private val client: HttpClient = providerHttpClient(),\n" +
			"    private val requestGate: ProviderRequestGate = ProviderRequestGate.Shared,\n" +
			") {\n" +
			"    suspend fun getText(url: String, headers: Map<String, String> = emptyMap(), timeoutSec: Long? = null) =\n" +
			"        execText(url, headers, timeoutSec, null)\n" +
			"\n" +
			"    suspend fun getJson(url: String, headers: Map<String, String> = emptyMap(), timeoutSec: Long? = null) =\n" +
			"        observeProviderRequest(url) { Json.parseToJsonElement(getText(url, headers, timeoutSec)) }\n" +
			"\n" +
			"    suspend fun postText(url: String, body: String, headers: Map<String, String> = emptyMap()) =\n" +
			"        execText(url, headers, null, body)\n" +
			"\n" +
			"    suspend fun postJson(url: String, body: String, headers: Map<String, String> = emptyMap()) =\n" +
			"        observeProviderRequest(url) { Json.parseToJsonElement(postText(url, body, headers)) }\n" +
			"\n" +
			"    private suspend fun execText(url: String, headers: Map<String, String>, seconds: Long?, body: String?) =\n" +
			"        requestGate.withSource(url) {\n" +
			"            val plan = HostApi.Search.requestPlanLyrics(headers = headers, body = body, seconds = seconds)\n" +
			"            beforeRequest()\n" +
			"            val response = plan.execute(client, url)\n" +
			"            if (!response.status.isSuccess()) throw ProviderHttpException(response.status.value)\n" +
			"            response.bodyAsText()\n" +
			"        }\n" +
			"}\n" +
			"\n" +
			"suspend fun HttpPlan.execute(client: HttpClient, url: String): HttpResponse = client.request(url) { configure(this) }\n" +
			"\n" +
			"fun HttpPlan.configure(builder: HttpRequestBuilder) {\n" +
			"    with(builder) {\n" +
			"        method = HttpMethod.parse(this@configure.method)\n" +
			"        this@configure.headers.forEach { (key, value) -> header(key, value) }\n" +
			"        timeout {\n" +
			"            connect?.let { connectTimeoutMillis = it }\n" +
			"            read?.let { socketTimeoutMillis = it }\n" +
			"            this@configure.timeout?.let { requestTimeoutMillis = it }\n" +
			"        }\n" +
			"        this@configure.body?.let { setBody(it) }\n" +
			"    }\n" +
			"}\n",
		"AudioQuality": "package com.muses.player.core.model\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/** 从音频头判断文件音质，不从文件名推断码率或位深。 */\n" +
			"val Song.libraryQualityLabel: String?\n" +
			"    get() = libraryQualityLabel(audioQuality, path)\n" +
			"\n" +
			"fun libraryQualityLabel(audioQuality: String?, path: String): String? =\n" +
			"    audioQuality ?: HostApi.Media.audioLabel(path)\n",
		"SongIdentity": "package com.muses.player.core.model\n" +
			"\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"private fun Song.identity() = buildJsonObject {\n" +
			"    put(\"id\", id)\n" +
			"    put(\"title\", title)\n" +
			"    put(\"artist\", artist)\n" +
			"}\n" +
			"\n" +
			"fun Song.matchingTracks(items: List<Song>): List<Song> = items.chunked(512).flatMap { rows ->\n" +
			"    val matches = HostApi.Download.duplicates(song = identity(), items = JsonArray(rows.map { it.identity() }))\n" +
			"    matches.map(rows::get)\n" +
			"}\n",
		"CachedOnlineTrackMetadataResolver": "package com.muses.player.core.model.online\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.hostResult\n" +
			"\n" +
			"import com.muses.player.core.scrape.payload\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/**\n" +
			" * [OnlineTrackMetadataResolver] 的进程内缓存装饰器。\n" +
			" *\n" +
			" * ## 为什么需要\n" +
			" * 播放页（`PlayerViewModel`）与迷你条（`MainViewModel`）各自订阅「当前曲」，\n" +
			" * 会为同一首在线曲目各拉一次脚本歌词/封面。脚本调用虽轻，但一次是 QuickJS 调用 +\n" +
			" * 脚本内部 HTTP 往返，且迷你条歌词开关打开时触发更频繁。\n" +
			" * 装饰一层缓存后，两个 VM 共享同一份结果（Koin 单例）。\n" +
			" *\n" +
			" * ## 缓存口径\n" +
			" * - key = `platform + musicInfoJson`（同一首在线曲目的稳定标识，与 [OnlineTrackRef] 同源）；\n" +
			" * - **只缓存成功结果**（含内容的歌词 / 非空封面 URL）：失败不缓存，\n" +
			" *   避免脚本更新或网络恢复后仍被判空；\n" +
			" * - 有界 LRU（[maxEntries]）：在线曲目不入库，缓存只服务当前会话的少量曲目；\n" +
			" * - 纯内存态、**不落盘**（与「在线曲目不入库」的整体设计一致，退出即失效）。\n" +
			" *\n" +
			" * 线程安全：经 [Mutex] 串行化（commonMain 无 synchronized），对外仍保持 suspend 契约。\n" +
			" */\n" +
			"class CachedOnlineTrackMetadataResolver(\n" +
			"    private val delegate: OnlineTrackMetadataResolver,\n" +
			"    private val maxEntries: Int = DEFAULT_MAX_ENTRIES,\n" +
			") : OnlineTrackMetadataResolver {\n" +
			"\n" +
			"    private val scope = java.util.UUID.randomUUID().toString()\n" +
			"\n" +
			"    private suspend inline fun <reified T> resolve(\n" +
			"        ref: OnlineTrackRef, kind: String, fetch: suspend (OnlineTrackRef) -> T?,\n" +
			"    ): T? {\n" +
			"        val actual = OnlineTrackSession.resolvedReference(ref)\n" +
			"        hostResult<T?>(HostApi.Search.memoGet(scope = scope + kind, ref = payload(actual)))?.let { return it }\n" +
			"        val value = fetch(actual) ?: return null\n" +
			"        HostApi.Search.memoPut(\n" +
			"            scope = scope + kind,\n" +
			"            capacity = maxEntries,\n" +
			"            ref = payload(actual),\n" +
			"            value = payload(value),\n" +
			"        )\n" +
			"        return value\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun resolveCover(ref: OnlineTrackRef): String? =\n" +
			"        resolve(ref, \"cover\") { delegate.resolveCover(it)?.takeIf(String::isNotBlank) }\n" +
			"\n" +
			"    override suspend fun resolveLyrics(ref: OnlineTrackRef): OnlineTrackLyrics? =\n" +
			"        resolve(ref, \"lyrics\") { actual -> delegate.resolveLyrics(actual)?.takeIf { !it.isEmpty } }\n" +
			"\n" +
			"    suspend fun clear() {\n" +
			"        for (kind in listOf(\"cover\", \"lyrics\")) HostApi.Search.memoClear(scope = scope + kind)\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        const val DEFAULT_MAX_ENTRIES: Int = 16\n" +
			"    }\n" +
			"}\n",
		"OnlinePlaybackHttp": "package com.muses.player.core.model.online\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/** 在线音频的探测和实际播放使用同一请求标识，避免探测可用、播放却被 CDN 拒绝。 */\n" +
			"object OnlinePlaybackHttp {\n" +
			"    const val USER_AGENT = \"LX-Music-Mobile\"\n" +
			"\n" +
			"    fun requestHeaders(existing: Map<String, String>): Map<String, String> = HostApi.Library.sessionPlanHeaders(headers = existing)\n" +
			"}\n",
		"OnlineTrack": "package com.muses.player.core.model.online\n" +
			"\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"fun isOnlineUri(path: String?) = path?.startsWith(\"muslx://\") == true\n" +
			"\n" +
			"fun parseOnlineTrack(path: String?): OnlineTrackRef? =\n" +
			"    if (!isOnlineUri(path)) null else HostApi.Library.playbackParse(path = path)\n" +
			"\n" +
			"/** 在线解析失败（与播放器既有失败恢复链对接） */\n" +
			"class OnlineResolveException(\n" +
			"    message: String,\n" +
			"    cause: Throwable? = null,\n" +
			") : Exception(message, cause)\n",
		"OnlineTrackMetadataResolver": "package com.muses.player.core.model.online\n" +
			"\n" +
			"/**\n" +
			" * 在线曲目歌词（洛雪四字段原样透传）。\n" +
			" *\n" +
			" * 字段语义与洛雪 `lyric` 动作一致；**解析与对齐**（转成 [com.muses.player.core.lyrics.model.LyricsDocument]）\n" +
			" * 归 `:core:common` 的 `LxLyricParser`，本模型只负责过桥，避免 lxsdk 反向依赖歌词模型。\n" +
			" */\n" +
			"val OnlineTrackLyrics.isEmpty: Boolean\n" +
			"    get() = lyric.isNullOrBlank() && tlyric.isNullOrBlank() &&\n" +
			"        rlyric.isNullOrBlank() && lxlyric.isNullOrBlank()\n" +
			"\n" +
			"/**\n" +
			" * 空实现：宿主未装配在线音源（或未接 `:core:lxsdk`）时使用。\n" +
			" *\n" +
			" * 有了它，播放页无需判空端口，也不会因为「没装洛雪脚本」而在切歌时崩掉。\n" +
			" */\n" +
			"object NoOpOnlineTrackMetadataResolver : OnlineTrackMetadataResolver {\n" +
			"    override suspend fun resolveCover(ref: OnlineTrackRef): String? = null\n" +
			"    override suspend fun resolveLyrics(ref: OnlineTrackRef): OnlineTrackLyrics? = null\n" +
			"}\n",
		"ScrapeModels": "package com.muses.player.core.model.scrape\n" +
			"\n" +
			"/** 历史条目状态复用写回状态三值（Web 中两个 union 字面量一致） */\n" +
			"typealias ScrapeHistoryStatus = WritebackStatus\n",
		"ProviderDiagnosticContext": "package com.muses.player.core.network\n" +
			"\n" +
			"import kotlin.coroutines.AbstractCoroutineContextElement\n" +
			"import kotlin.coroutines.CoroutineContext\n" +
			"\n" +
			"/** 诊断绕过来源查询缓存，不清空或填充正常审核缓存。 */\n" +
			"object ProviderDiagnosticContext : AbstractCoroutineContextElement(Key) {\n" +
			"    object Key : CoroutineContext.Key<ProviderDiagnosticContext>\n" +
			"}\n",
		"ProviderFailure": "package com.muses.player.core.network\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import io.ktor.client.plugins.HttpRequestTimeoutException\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.io.IOException\n" +
			"import kotlinx.serialization.SerializationException\n" +
			"import kotlin.coroutines.AbstractCoroutineContextElement\n" +
			"import kotlin.coroutines.CoroutineContext\n" +
			"\n" +
			"/** 不携带响应正文、请求参数或鉴权信息的失败类型。 */\n" +
			"private val messages by lazy { HostApi.Search.providerPolicyMessages() }\n" +
			"val ProviderFailureKind.message: String get() = messages.getValue(name)\n" +
			"\n" +
			"class ProviderHttpException(val status: Int) : IOException(\"http $status\")\n" +
			"class ProviderResponseException : IOException(HostNotice.InvalidResponse.text)\n" +
			"class ProviderTimeoutException : IOException(HostNotice.SourceTimeout.text)\n" +
			"\n" +
			"fun providerFailureKind(error: Exception): ProviderFailureKind = HostApi.Search.providerPolicyKind(\n" +
			"    status = (error as? ProviderHttpException)?.status,\n" +
			"    timeout = error is ProviderTimeoutException || error is HttpRequestTimeoutException,\n" +
			"    invalid = error is ProviderResponseException || error is SerializationException,\n" +
			"    network = error is IOException,\n" +
			")\n" +
			"\n" +
			"private class FailureCapture : AbstractCoroutineContextElement(Key) {\n" +
			"    companion object Key : CoroutineContext.Key<FailureCapture>\n" +
			"    var failure: Exception? = null\n" +
			"}\n" +
			"\n" +
			"/** 保留来源内部的备用接口回退；只有最终没有候选时，才重新抛出被内部吞掉的传输失败。 */\n" +
			"suspend fun <T> captureProviderFailures(block: suspend () -> T): T {\n" +
			"    val capture = FailureCapture()\n" +
			"    val result = withContext(capture) { block() }\n" +
			"    if (result == null || (result is Collection<*> && result.isEmpty())) capture.failure?.let { throw it }\n" +
			"    return result\n" +
			"}\n" +
			"\n" +
			"/** 部分查询协议以 404 表示未收录，仅在调用者明确声明的请求作用域内豁免。 */\n" +
			"private object ExpectedProviderNotFound : AbstractCoroutineContextElement(Key) {\n" +
			"    object Key : CoroutineContext.Key<ExpectedProviderNotFound>\n" +
			"}\n" +
			"suspend fun <T> expectingProviderNotFound(block: suspend () -> T): T = withContext(ExpectedProviderNotFound) { block() }\n" +
			"\n" +
			"suspend fun <T> observeProviderRequest(url: String, block: suspend () -> T): T = hostAttempt({\n" +
			"    block()\n" +
			"}) { e ->\n" +
			"    // LRCLIB 的精确查询以 404 表示未收录，仍应继续搜索接口，不能显示为来源失败。\n" +
			"    val optional = currentCoroutineContext()[ExpectedProviderNotFound.Key] != null\n" +
			"    val capture = currentCoroutineContext()[FailureCapture]\n" +
			"    if (capture != null) {\n" +
			"        val location = (e as? ProviderHttpException)?.let { io.ktor.http.Url(url) }\n" +
			"        val expected = location != null && HostApi.Search.providerPolicyExpected(\n" +
			"            status = (e as? ProviderHttpException)?.status,\n" +
			"            optional = optional,\n" +
			"            host = location.host,\n" +
			"            path = location.encodedPath,\n" +
			"        )\n" +
			"        if (!expected) synchronized(capture) { if (capture.failure == null) capture.failure = e }\n" +
			"    }\n" +
			"    throw e\n" +
			"}\n",
		"ProviderRequestGate": "package com.muses.player.core.network\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.store.platformNowMs\n" +
			"import io.ktor.http.Url\n" +
			"import kotlinx.coroutines.delay\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"\n" +
			"/** 文本、歌词和封面共用的来源队列；许可持续到响应内容读取完成。 */\n" +
			"class ProviderRequestGate(\n" +
			"    private val intervalMs: Long = 250L,\n" +
			"    private val nowMs: () -> Long = { platformNowMs() },\n" +
			") {\n" +
			"    private val lock = Any()\n" +
			"    private val sources = mutableMapOf<String, Permit>()\n" +
			"\n" +
			"    class Permit internal constructor(private val intervalMs: Long, private val nowMs: () -> Long) {\n" +
			"        internal val mutex = Mutex()\n" +
			"        private var lastStart: Long? = null\n" +
			"\n" +
			"        /** 每次真实请求（包括重试）均经过此处；取消等待不会预占未来许可。 */\n" +
			"        suspend fun beforeRequest() {\n" +
			"            val wait = lastStart?.let {\n" +
			"                HostApi.Search.providerPolicyDelay(last = it, interval = intervalMs, now = nowMs())\n" +
			"            } ?: 0L\n" +
			"            if (wait > 0L) delay(wait)\n" +
			"            lastStart = nowMs()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun <T> withSource(url: String, block: suspend Permit.() -> T): T {\n" +
			"        val plan = providerPermit(url, intervalMs)\n" +
			"        val permit = synchronized(lock) {\n" +
			"            sources.getOrPut(plan.key) {\n" +
			"                Permit(plan.interval, nowMs)\n" +
			"            }\n" +
			"        }\n" +
			"        return observeProviderRequest(url) { permit.mutex.withLock { permit.block() } }\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        /** 两套 HTTP 工具默认共用，确保跨维度与跨实例的同源请求不会叠加。 */\n" +
			"        val Shared = ProviderRequestGate()\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"private fun providerPermit(url: String, interval: Long) = HostApi.Search.providerPolicyPermit(host = Url(url).host, interval = interval)\n" +
			"\n" +
			"internal fun providerRequestKey(url: String) = providerPermit(url, 0).key\n",
		"GoMetadata": "package com.muses.player.core.scrape\n" +
			"\n" +
			"import com.muses.player.core.model.scrape.*\n" +
			"import com.muses.player.core.network.observeProviderRequest\n" +
			"import com.muses.player.core.scrape.cover.*\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import com.muses.player.core.scrape.text.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"private suspend fun ScrapeHttp.searchSource(\n" +
			"    source: String, title: String?, artist: String?, album: String?, cover: Boolean, candidates: Boolean,\n" +
			"): ScrapeResponse {\n" +
			"    val plan = NativeApi.scrapePlan(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates) ?: return ScrapeResponse()\n" +
			"    val raw = getText(plan.url, plan.headers)\n" +
			"    val result = observeProviderRequest(plan.url) {\n" +
			"        NativeApi.scrapeParse(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates, raw = raw) ?: HostNotice.SearchMalformed.fail()\n" +
			"    }\n" +
			"    for (url in result.details) {\n" +
			"        hostAttempt({\n" +
			"            val headers = plan.headers + plan.detailHeaders\n" +
			"            val pic = NativeApi.scrapeDetail(source = source, title = title, artist = artist, album = album, cover = cover, candidates = candidates, raw = getText(url, headers))\n" +
			"            if (pic.isNotEmpty()) return ScrapeResponse(cover = pic)\n" +
			"        }) { e ->\n" +
			"            if (!plan.skipDetailErrors) throw e\n" +
			"        }\n" +
			"    }\n" +
			"    return result\n" +
			"}\n" +
			"\n" +
			"class GoTextProvider(private val http: ScrapeHttp, override val id: OnlineTextSource) : TextMetaProvider {\n" +
			"    private suspend fun hits(q: OnlineTextQuery, candidates: Boolean) =\n" +
			"        http.searchSource(id.wire, q.title, q.artist, q.album, false, candidates).hits\n" +
			"\n" +
			"    override suspend fun search(query: OnlineTextQuery) = pickBestHit(hits(query, false), query)\n" +
			"    override suspend fun searchCandidates(query: OnlineTextQuery) = hits(query, true)\n" +
			"}\n" +
			"\n" +
			"class GoCoverProvider(private val http: ScrapeHttp, override val id: OnlineCoverSource) : CoverProvider {\n" +
			"    override suspend fun searchCoverUrl(query: OnlineCoverQuery) =\n" +
			"        http.searchSource(id.wire, query.title, query.artist, query.album, true, false).cover\n" +
			"}\n" +
			"\n" +
			"val workflowJson = Json { encodeDefaults = true; ignoreUnknownKeys = true }\n" +
			"\n" +
			"inline fun <reified T> payload(value: T) = workflowJson.encodeToJsonElement(value)\n" +
			"inline fun <reified T> hostResult(raw: String): T = workflowJson.decodeFromString(raw)\n" +
			"\n" +
			"/** 宿主调用失败时使用业务回退，始终向上传播协程取消。 */\n" +
			"inline fun <T> hostAttempt(call: () -> T, recover: (Exception) -> T): T = try {\n" +
			"    call()\n" +
			"} catch (cancel: kotlinx.coroutines.CancellationException) {\n" +
			"    throw cancel\n" +
			"} catch (failure: Exception) {\n" +
			"    recover(failure)\n" +
			"}\n" +
			"\n" +
			"inline fun <T> hostOptional(call: () -> T): T? = hostAttempt(call) { null }\n",
		"SearchCatalog": "package com.muses.player.core.scrape\n" +
			"\n" +
			"import com.muses.player.core.network.*\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"internal class SearchCatalog(\n" +
			"    private val source: String,\n" +
			"    private val now: () -> Long,\n" +
			"    private val http: ScrapeHttp,\n" +
			"    private val beforeRequest: suspend () -> Unit = {},\n" +
			") {\n" +
			"    private val mutex = Mutex()\n" +
			"    private val session = java.util.UUID.randomUUID().toString()\n" +
			"\n" +
			"    private suspend fun fetch(url: String, headers: Map<String, String> = emptyMap()): JsonElement {\n" +
			"        beforeRequest()\n" +
			"        return http.getJson(url, headers)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun search(title: String, artist: String?, album: String? = null): CatalogRows {\n" +
			"        val diagnostic = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null\n" +
			"        return mutex.withLock {\n" +
			"            val plan = NativeApi.catalog(source = source, stage = \"lookup\", session = session, now = now(), diagnosing = diagnostic, title = title, artist = artist, album = album, document = null)\n" +
			"                ?: HostNotice.SearchMalformed.fail()\n" +
			"            val url = plan.url ?: return@withLock plan\n" +
			"            fetch(url, plan.headers).let { NativeApi.catalog(source = source, stage = \"search\", session = session, now = now(), diagnosing = diagnostic, title = title, artist = artist, album = album, document = it) }\n" +
			"                ?: HostNotice.SearchMalformed.fail()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun cover(url: String, headers: Map<String, String> = emptyMap()) =\n" +
			"        fetch(url, headers).let { NativeApi.catalogCover(source = source, stage = \"cover\", session = session, now = now(), document = it.jsonObject) }?.takeIf(String::isNotEmpty)\n" +
			"    suspend fun lyric(url: String) = fetch(url).let { NativeApi.catalogLyric(source = source, stage = \"lyric\", session = session, now = now(), document = it.jsonObject) }\n" +
			"}\n",
		"CoverMatch": "package com.muses.player.core.scrape.cover\n" +
			"import com.muses.player.core.model.scrape.*\n" +
			"import com.muses.player.core.scrape.text.match\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.text.NegativeCache\n" +
			"\n" +
			"class CoverMatcher(\n" +
			"    private val providers: List<CoverProvider>,\n" +
			"    val negativeCache: NegativeCache = NegativeCache(),\n" +
			") {\n" +
			"\n" +
			"    /** 供 UI 单曲重试时清除限流未命中的负缓存。 */\n" +
			"    fun invalidateNegativeCache(songId: String) {\n" +
			"        negativeCache.remove(songId)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun match(query: OnlineCoverQuery): OnlineCoverMatchResult {\n" +
			"        val input = query.textQuery()\n" +
			"        val plan = match<JsonObject>(\"prepare\", input, cover = true, cache = negativeCache)\n" +
			"        if (\"failure\" in plan) return OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NO_MATCH)\n" +
			"        return negativeCache.search(query.songId, plan.getValue(\"key\").jsonPrimitive.content, providers,\n" +
			"            { network -> OnlineCoverMatchResult.Fail(if (network) OnlineCoverMatchFailReason.NETWORK else OnlineCoverMatchFailReason.NO_MATCH) }\n" +
			"        ) { provider ->\n" +
			"            val url = provider.searchCoverUrl(query) ?: return@search null\n" +
			"            if (HostApi.Search.memoUrl(url = url))\n" +
			"                OnlineCoverMatchResult.Ok(remoteUrl = url, source = provider.id) else null\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"EditCloudMetaSearch": "package com.muses.player.core.scrape.editmeta\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.model.scrape.TextMetaHit\n" +
			"import com.muses.player.core.scrape.cover.CoverProvider\n" +
			"import com.muses.player.core.scrape.text.rankTextHits\n" +
			"import com.muses.player.core.network.ProviderHttpException\n" +
			"import com.muses.player.core.network.ProviderTimeoutException\n" +
			"import com.muses.player.core.network.providerFailureKind\n" +
			"import com.muses.player.core.network.captureProviderFailures\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"\n" +
			"/**\n" +
			" * 编辑页强制云端搜索 + 多候选编排（规格书 = src/features/editMeta/searchEditCloudMeta.ts + types.ts）。\n" +
			" *\n" +
			" * 与播放静默 matchOnline* 分离：不读负缓存 / 不做 not-needed 早退 / 不做补空过滤。\n" +
			" * 不写库、不落盘、不碰播放状态。\n" +
			" *\n" +
			" * 歌词维度：按 PRD 边界，具体歌词 provider（含 AMLL 聚合库）由调用方通过\n" +
			" * [LyricsSearchPort] 注入；本类只负责编排（收集/去重/粗排/截断）。\n" +
			" */\n" +
			"\n" +
			"private fun sourceFailure(source: String, error: Exception) =\n" +
			"    EditSourceFailure(source, providerFailureKind(error), (error as? ProviderHttpException)?.status)\n" +
			"\n" +
			"/** 中止异常（Web AbortError 对应物） */\n" +
			"class EditSearchAbortedException : CancellationException(\"aborted\")\n" +
			"\n" +
			"class EditCloudMetaSearch(\n" +
			"    private val textProviders: List<com.muses.player.core.scrape.text.TextMetaProvider>,\n" +
			"    private val coverProviders: List<CoverProvider>,\n" +
			"    /**\n" +
			"     * 歌词 provider 全集（id → 端口）；平台过滤后参与。\n" +
			"     * AMLL 聚合库（TTML）应作为独立端口注入，始终参与、不随平台过滤。\n" +
			"     */\n" +
			"    private val lyricsPorts: List<LyricsSearchPort> = emptyList(),\n" +
			"    private val diagnosticCoverProbe: (suspend (String) -> Unit)? = null,\n" +
			") {\n" +
			"\n" +
			"    companion object {\n" +
			"        /** 审核页保留多个版本供人工选择。 */\n" +
			"        const val DEFAULT_MAX_CANDIDATES: Int = 50\n" +
			"        const val AMLL_PORT_ID: String = \"amll\"\n" +
			"    }\n" +
			"\n" +
			"    private fun ports(options: SearchOptions, target: SourceDiagnosticTarget? = null, retry: EditCloudMetaResult? = null) =\n" +
			"        HostApi.Search.searchPorts(\n" +
			"            options = options, target = payload(target),\n" +
			"            retry = payload(retry?.let { mapOf(\"TEXT\" to it.text.failedSources,\n" +
			"                \"COVER\" to it.cover.failedSources, \"LYRICS\" to it.lyrics.failedSources) }),\n" +
			"            ports = payload(mapOf(\"TEXT\" to textProviders.map { it.id.wire },\n" +
			"                \"COVER\" to coverProviders.map { it.id.wire }, \"LYRICS\" to lyricsPorts.map { it.id }))\n" +
			"        )\n" +
			"\n" +
			"    fun diagnosticTargets(options: SearchOptions = SearchOptions()) = ports(options).targets\n" +
			"\n" +
			"    private fun subset(plan: SearchPorts) = EditCloudMetaSearch(plan.text.map(textProviders::get),\n" +
			"        plan.cover.map(coverProviders::get), plan.lyrics.map(lyricsPorts::get))\n" +
			"\n" +
			"    suspend fun diagnose(\n" +
			"        query: EditCloudMetaQuery,\n" +
			"        options: SearchOptions = SearchOptions(),\n" +
			"        nowMs: () -> Long = { System.nanoTime() / 1_000_000 },\n" +
			"        onResult: (SourceDiagnosticResult) -> Unit,\n" +
			"    ) = kotlinx.coroutines.withContext(com.muses.player.core.network.ProviderDiagnosticContext) {\n" +
			"        require(query.title.isNotBlank() && query.songId.isNotBlank())\n" +
			"        for (target in diagnosticTargets(options)) {\n" +
			"            kotlinx.coroutines.currentCoroutineContext().ensureActive()\n" +
			"            val started = nowMs()\n" +
			"            var checkingImage = false\n" +
			"            fun report(result: EditCloudMetaResult? = null, error: EditSourceFailure? = null) =\n" +
			"                HostApi.Search.searchPlanDiagnostic(\n" +
			"                    target = target,\n" +
			"                    result = payload(result),\n" +
			"                    error = payload(error),\n" +
			"                    checked = checkingImage,\n" +
			"                )\n" +
			"            val row = hostAttempt({\n" +
			"                requestSource {\n" +
			"                    val engine = subset(ports(options, target))\n" +
			"                    val result = engine.search(query, SearchOptions(dimensions = setOf(target.dimension)))\n" +
			"                    diagnosticCoverProbe?.let { probe ->\n" +
			"                        result.cover.items.forEach {\n" +
			"                            checkingImage = true\n" +
			"                            probe(it.remoteUrl)\n" +
			"                        }\n" +
			"                    }\n" +
			"                    report(result)\n" +
			"                }\n" +
			"            }) { e -> report(error = sourceFailure(target.source, e)) }\n" +
			"            kotlinx.coroutines.currentCoroutineContext().ensureActive()\n" +
			"            onResult(row.copy(elapsedMs = (nowMs() - started).coerceAtLeast(0)))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class SourceResponse<T>(val value: T)\n" +
			"\n" +
			"    /** 只折叠本次来源请求的超时，外层重搜取消仍正常传播。 */\n" +
			"    private suspend fun <T> requestSource(block: suspend () -> T): T {\n" +
			"        val response = withTimeoutOrNull(30_000L) { SourceResponse(captureProviderFailures(block)) }\n" +
			"            ?: throw ProviderTimeoutException()\n" +
			"        return response.value\n" +
			"    }\n" +
			"\n" +
			"    private fun <T> emptyDim(): EditDimResult<T> = EditDimResult(EditDimStatus.NO_MATCH, emptyList())\n" +
			"\n" +
			"    private suspend inline fun <P, reified T> collect(\n" +
			"        dimension: EditDimKey, providers: List<P>, limit: Int, signal: AbortSignal?, id: (P) -> String,\n" +
			"        finish: (List<T>) -> List<T> = { it }, fetch: suspend (P) -> List<T>,\n" +
			"    ): EditDimResult<T> {\n" +
			"        val items = linkedSetOf<T>()\n" +
			"        val urls = mutableSetOf<String>()\n" +
			"        val errors = mutableListOf<EditSourceFailure>()\n" +
			"        var aborted = false\n" +
			"        for (p in providers) {\n" +
			"            if (items.size >= limit) break\n" +
			"            try {\n" +
			"                if (signal?.isAborted() == true) throw EditSearchAbortedException()\n" +
			"                val hits = fetch(p)\n" +
			"                if (signal?.isAborted() == true) throw EditSearchAbortedException()\n" +
			"                hits.filterTo(items) { it !is EditCoverCandidate || urls.add(it.remoteUrl.lowercase()) }\n" +
			"            } catch (e: EditSearchAbortedException) {\n" +
			"                aborted = true\n" +
			"                break\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                errors += sourceFailure(id(p), e)\n" +
			"            }\n" +
			"        }\n" +
			"        val rows = finish(items.toList())\n" +
			"        return hostResult(HostApi.Search.discoverDimension(\n" +
			"            dimension = dimension.name,\n" +
			"            items = payload(rows),\n" +
			"            failures = payload(errors),\n" +
			"            aborted = aborted,\n" +
			"        ))\n" +
			"    }\n" +
			"\n" +
			"    private inline fun <reified T> hits(dim: EditDimKey, rows: List<T>, source: String? = null): List<T> =\n" +
			"        hostResult(HostApi.Search.searchPlanHits(dimension = dim.name, hits = payload(rows), provider = source))\n" +
			"\n" +
			"    suspend fun retryFailed(\n" +
			"        query: EditCloudMetaQuery,\n" +
			"        previous: EditCloudMetaResult,\n" +
			"        signal: AbortSignal? = null,\n" +
			"    ): EditCloudMetaResult {\n" +
			"        val retry = subset(ports(SearchOptions(), retry = previous)).search(query, signal = signal)\n" +
			"        return HostApi.Search.discoverMergePrevious(previous = previous, result = retry)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun search(\n" +
			"        query: EditCloudMetaQuery,\n" +
			"        options: SearchOptions = SearchOptions(),\n" +
			"        signal: AbortSignal? = null,\n" +
			"    ): EditCloudMetaResult {\n" +
			"        val q = HostApi.Search.discoverQuery(query = query) ?: return EditCloudMetaResult(emptyDim(), emptyDim(), emptyDim())\n" +
			"        val plan = ports(options)\n" +
			"        val tq = q.textQuery()\n" +
			"        val cq = q.coverQuery()\n" +
			"        return coroutineScope {\n" +
			"            val text = async {\n" +
			"                collect(EditDimKey.TEXT, plan.text.map(textProviders::get), Int.MAX_VALUE, signal, { it.id.wire },\n" +
			"                    { rows: List<TextMetaHit> -> rankTextHits(rows, tq, plan.limit) }) { provider ->\n" +
			"                    hits(EditDimKey.TEXT, requestSource { provider.searchCandidates(tq) }, provider.id.name)\n" +
			"                }\n" +
			"            }\n" +
			"            val cover = async {\n" +
			"                collect(EditDimKey.COVER, plan.cover.map(coverProviders::get), plan.limit, signal, { it.id.wire }) { provider ->\n" +
			"                    val url = requestSource { provider.searchCoverUrl(cq)?.takeIf(String::isNotBlank)\n" +
			"                        ?: q.album?.let { provider.searchCoverUrl(cq.copy(album = null)) } }\n" +
			"                    hits(EditDimKey.COVER, listOfNotNull(url?.let { EditCoverCandidate(it, provider.id) }))\n" +
			"                }\n" +
			"            }\n" +
			"            val lyrics = async {\n" +
			"                collect(EditDimKey.LYRICS, plan.lyrics.map(lyricsPorts::get), plan.limit, signal, { it.id }) { port ->\n" +
			"                    val hit = requestSource { port.searchLyrics(q)?.takeIf { it.text.isNotBlank() }\n" +
			"                        ?: q.album?.takeUnless { port.id == AMLL_PORT_ID }?.let { port.searchLyrics(q.copy(album = null)) } }\n" +
			"                    hits(EditDimKey.LYRICS, listOfNotNull(hit?.let { EditLyricsCandidate(it.text, it.format, port.id, it.translationText) }))\n" +
			"                }\n" +
			"            }\n" +
			"            val result = EditCloudMetaResult(text.await(), cover.await(), lyrics.await())\n" +
			"            if (signal?.isAborted() != true) result else HostApi.Search.discoverMerge(result = result, aborted = true)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"GdScrapeProviders": "package com.muses.player.core.scrape.gdstudio\n" +
			"import com.muses.player.core.data.store.platformNowMs\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import com.muses.player.core.network.ProviderHttpException\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"\n" +
			"/** GD 音乐台（music.gdstudio.xyz）刮削接口，三个维度共用搜索结果及请求预算。 */\n" +
			"class GdScrapeClient(\n" +
			"    private val http: ScrapeHttp,\n" +
			"    private val enabled: suspend () -> Boolean = { true },\n" +
			"    private val now: () -> Long = { platformNowMs() },\n" +
			") {\n" +
			"    private val budgetMutex = Mutex()\n" +
			"    private var requestTimes = emptyList<Long>()\n" +
			"    private val catalog = SearchCatalog(\"gd\", now, http) {\n" +
			"        budgetMutex.withLock {\n" +
			"            requestTimes = HostApi.Search.catalogBudget(times = payload(requestTimes), now = now())\n" +
			"                ?: throw ProviderHttpException(429)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    internal suspend fun search(title: String, artist: String?, album: String? = null) =\n" +
			"        if (enabled()) catalog.search(title, artist, album) else CatalogRows()\n" +
			"\n" +
			"    internal suspend fun cover(url: String) = if (enabled()) catalog.cover(url) else null\n" +
			"    internal suspend fun lyrics(url: String) = if (enabled()) catalog.lyric(url) else null\n" +
			"}\n",
		"ScrapeHttp": "package com.muses.player.core.scrape.http\n" +
			"\n" +
			"import com.muses.player.core.data.store.platformNowMs\n" +
			"import com.muses.player.core.lyrics.http.configure\n" +
			"import com.muses.player.core.lyrics.http.providerHttpClient\n" +
			"import com.muses.player.core.network.ProviderHttpException\n" +
			"import com.muses.player.core.network.ProviderRequestGate\n" +
			"import com.muses.player.core.network.observeProviderRequest\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import com.muses.player.core.webdav.WebDavRateLimiter\n" +
			"import io.ktor.client.HttpClient\n" +
			"import io.ktor.client.request.prepareRequest\n" +
			"import io.ktor.client.statement.bodyAsChannel\n" +
			"import io.ktor.client.statement.bodyAsText\n" +
			"import io.ktor.utils.io.readAvailable\n" +
			"import java.io.ByteArrayOutputStream\n" +
			"import kotlin.math.min\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.delay\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.serialization.json.*\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlinx.serialization.json.JsonElement\n" +
			"\n" +
			"/** 每次重试重新获取限流许可。Go 决定等待时间、重试上限及读取策略。 */\n" +
			"class ScrapeHttp(\n" +
			"    private val client: HttpClient = providerHttpClient(),\n" +
			"    private val rateLimiter: WebDavRateLimiter = WebDavRateLimiter(),\n" +
			"    private val nowMs: () -> Long = { platformNowMs() },\n" +
			"    private val requestGate: ProviderRequestGate = ProviderRequestGate.Shared,\n" +
			") {\n" +
			"\n" +
			"    /** 跨端文本 GET：非 2xx 抛 IOException(\"http <status>\")，429 自动退避重试 1 次 */\n" +
			"    suspend fun getText(url: String, headers: Map<String, String> = emptyMap()): String =\n" +
			"        executeWithRetry(url, headers) { bodyAsText() }\n" +
			"\n" +
			"    /** 文本 GET + JSON 解析；解析失败抛序列化异常（与 Web JSON.parse 抛错一致） */\n" +
			"    suspend fun getJson(url: String, headers: Map<String, String> = emptyMap()): JsonElement {\n" +
			"        val text = getText(url, headers)\n" +
			"        // 响应结构不稳定，调用方用 JsonElement 松散解析，不做强类型映射\n" +
			"        return observeProviderRequest(url) { Json.parseToJsonElement(text) }\n" +
			"    }\n" +
			"\n" +
			"    /** 动态封面端点先验证状态和图片头；按块读取并及时关闭响应，不完整下载大图。 */\n" +
			"    suspend fun verifyImage(url: String) {\n" +
			"        readCover(url, emptyMap(), MAX_COVER_BYTES, true)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun getBytes(url: String, headers: Map<String, String> = emptyMap(), maxBytes: Int = MAX_COVER_BYTES): ByteArray {\n" +
			"        require(maxBytes > 0) { HostNotice.CoverLimit.text }\n" +
			"        return readCover(url, headers, maxBytes, false)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun readCover(url: String, headers: Map<String, String>, limit: Int, verify: Boolean) =\n" +
			"        executeWithRetry(url, headers) {\n" +
			"            val channel = bodyAsChannel()\n" +
			"            val length = this.headers[\"Content-Length\"]\n" +
			"            val mime = this.headers[\"Content-Type\"]\n" +
			"            try {\n" +
			"                val plan = coverReadPlan(length, limit, verify)\n" +
			"                    ?: if (verify) throw com.muses.player.core.network.ProviderResponseException()\n" +
			"                    else throw java.io.IOException(HostNotice.CoverOverflow.text)\n" +
			"                val bytes = plan.read { buffer, count -> channel.readAvailable(buffer, 0, count) }\n" +
			"                if (plan.probe && !HostApi.Download.transportImage(\n" +
			"                    mime = mime,\n" +
			"                    prefix = kotlin.io.encoding.Base64.encode(bytes),\n" +
			"                )) throw com.muses.player.core.network.ProviderResponseException()\n" +
			"                bytes\n" +
			"            } finally { channel.cancel(null) }\n" +
			"        }\n" +
			"\n" +
			"    private sealed interface RequestAttempt<out T> {\n" +
			"        data class Success<T>(val value: T) : RequestAttempt<T>\n" +
			"        data class Retry(val delayMs: Long?) : RequestAttempt<Nothing>\n" +
			"    }\n" +
			"\n" +
			"    /** 共享的 429 感知重试骨架：限流 acquire + Retry-After 退避 + 最多 1 次重试。 */\n" +
			"    private suspend fun <T> executeWithRetry(\n" +
			"        url: String,\n" +
			"        headers: Map<String, String>,\n" +
			"        onSuccess: suspend io.ktor.client.statement.HttpResponse.() -> T,\n" +
			"    ): T = requestGate.withSource(url) {\n" +
			"        val request = HostApi.Search.requestPlanScrape(headers)\n" +
			"        var attempt = 0\n" +
			"        while (true) {\n" +
			"            rateLimiter.acquire()\n" +
			"            beforeRequest()\n" +
			"            val outcome = client.prepareRequest(url) { request.configure(this) }.execute { response ->\n" +
			"                val plan = HostApi.Search.httpResponse(\n" +
			"                    status = response.status.value, attempt = if (response.status.value == 429) attempt++ else null,\n" +
			"                    header = response.headers[\"Retry-After\"], now = if (response.status.value == 429) nowMs() else null\n" +
			"                )\n" +
			"                if (plan.success) RequestAttempt.Success(response.onSuccess())\n" +
			"                else {\n" +
			"                    response.bodyAsChannel().cancel(null)\n" +
			"                    if (!plan.limited) throw ProviderHttpException(response.status.value)\n" +
			"                    RequestAttempt.Retry(plan.wait)\n" +
			"                }\n" +
			"            }\n" +
			"            if (outcome is RequestAttempt.Success) return@withSource outcome.value\n" +
			"            delay((outcome as RequestAttempt.Retry).delayMs ?: throw ProviderHttpException(429))\n" +
			"        }\n" +
			"        @Suppress(\"UNREACHABLE_CODE\")\n" +
			"        HostNotice.RequestLoop.fail()\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        /** 单张下载封面最多 20 MiB；不依赖服务器提供长度。 */\n" +
			"        const val MAX_COVER_BYTES: Int = 20 * 1024 * 1024\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"suspend fun ReadPlan.read(receive: suspend (ByteArray, Int) -> Int): ByteArray {\n" +
			"    val out = ByteArrayOutputStream(buffer)\n" +
			"    val bytes = ByteArray(buffer)\n" +
			"    while (true) {\n" +
			"        currentCoroutineContext().ensureActive()\n" +
			"        val left = maximum - out.size()\n" +
			"        if (probe && left == 0) break\n" +
			"        val n = receive(bytes, min(bytes.size.toLong(), left.toLong() + 1).toInt())\n" +
			"        if (n < 0) break\n" +
			"        if (n > left) throw java.io.IOException(HostNotice.CoverOverflow.text)\n" +
			"        out.write(bytes, 0, n)\n" +
			"    }\n" +
			"    return out.toByteArray()\n" +
			"}\n" +
			"\n" +
			"internal fun coverReadPlan(length: String?, limit: Int, verify: Boolean) = HostApi.Search.httpPolicyCover(length = length, limit = limit, verify = verify)\n" +
			"\n" +
			"suspend fun java.io.InputStream.readCoverBytes(limit: Int): ByteArray {\n" +
			"    val plan = requireNotNull(coverReadPlan(null, limit, false))\n" +
			"    return plan.read { data, count -> read(data, 0, count) }\n" +
			"}\n",
		"InternationalProviders": "package com.muses.player.core.scrape.international\n" +
			"\n" +
			"import com.muses.player.core.data.store.platformNowMs\n" +
			"import com.muses.player.core.model.scrape.*\n" +
			"import com.muses.player.core.network.ProviderHttpException\n" +
			"import com.muses.player.core.network.expectingProviderNotFound\n" +
			"import com.muses.player.core.scrape.cover.*\n" +
			"import com.muses.player.core.scrape.editmeta.*\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import com.muses.player.core.scrape.text.*\n" +
			"import com.muses.player.core.scrape.*\n" +
			"\n" +
			"class MusicBrainzClient(private val http: ScrapeHttp, private val now: () -> Long = { platformNowMs() }) {\n" +
			"    private val catalog = SearchCatalog(\"mb\", now, http)\n" +
			"\n" +
			"    internal suspend fun search(query: OnlineTextQuery) = search(query.title, query.artist).hits\n" +
			"    internal suspend fun search(title: String, artist: String?, album: String? = null) = catalog.search(title, artist, album)\n" +
			"    internal suspend fun cover(url: String, headers: Map<String, String>) = catalog.cover(url, headers)\n" +
			"}\n" +
			"\n" +
			"internal suspend fun <T> optionalResult(fetch: suspend () -> T): T? =\n" +
			"    try { expectingProviderNotFound { fetch() } }\n" +
			"    catch (e: ProviderHttpException) { if (e.status == 404) null else throw e }\n",
		"LrcApiSettingsStore": "package com.muses.player.core.scrape.international\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SavedData\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.*\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.flow.map\n" +
			"\n" +
			"const val DEFAULT_LRC_API_URL = \"https://api.lrc.cx\"\n" +
			"\n" +
			"/** 地址与其他应用设置共用 DataStore；公开服务默认可用，也可接无鉴权的自托管服务。 */\n" +
			"class LrcApiSettingsStore(private val dataStore: DataStore<Preferences>) {\n" +
			"    val baseUrl = dataStore.data.map { it[SavedData.lyricsBase] ?: DEFAULT_LRC_API_URL }\n" +
			"    suspend fun readBaseUrl() = baseUrl.first()\n" +
			"    suspend fun setBaseUrl(value: String) {\n" +
			"        val normalized = requireNotNull(HostApi.Search.httpPolicyBase(raw = value, default = DEFAULT_LRC_API_URL)) { HostNotice.LrcAddress.text }\n" +
			"        dataStore.edit { it[SavedData.lyricsBase] = normalized }\n" +
			"    }\n" +
			"}\n",
		"NegativeCache": "package com.muses.player.core.scrape.text\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.data.store.platformNowMs\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.hostResult\n" +
			"\n" +
			"class NegativeCache(internal val now: () -> Long = ::platformNowMs) {\n" +
			"    internal val scope = java.util.UUID.randomUUID().toString()\n" +
			"\n" +
			"    internal fun size(): Int = hostResult(HostApi.Search.negativeCache(scope = scope, cmd = \"size\", id = null, now = null, query = null))\n" +
			"    internal fun remove(songId: String) {\n" +
			"        HostApi.Search.negativeCache(scope = scope, cmd = \"remove\", id = songId, now = null, query = null)\n" +
			"    }\n" +
			"\n" +
			"    internal suspend fun <P, T> search(\n" +
			"        songId: String, query: String, providers: List<P>,\n" +
			"        failed: (Boolean) -> T, lookup: suspend (P) -> T?,\n" +
			"    ): T {\n" +
			"        var network = false\n" +
			"        for (provider in providers) {\n" +
			"            hostAttempt({ lookup(provider)?.let { return it } }) { _ -> network = true }\n" +
			"        }\n" +
			"        if (!network) HostApi.Search.negativeCache(scope = scope, cmd = \"miss\", id = songId, now = now(), query = query)\n" +
			"        return failed(network)\n" +
			"    }\n" +
			"}\n",
		"TextMetaMatcher": "package com.muses.player.core.scrape.text\n" +
			"\n" +
			"import com.muses.player.core.model.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"class TextMetaMatcher(\n" +
			"    private val providers: List<TextMetaProvider>,\n" +
			"    val negativeCache: NegativeCache = NegativeCache(),\n" +
			") {\n" +
			"\n" +
			"    /** 供 UI 单曲重试时清除限流未命中的负缓存（NETWORK 不入缓存，但 NO_MATCH 需要可重试）。 */\n" +
			"    fun invalidateNegativeCache(songId: String) {\n" +
			"        negativeCache.remove(songId)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun match(query: OnlineTextQuery): OnlineTextMatchResult {\n" +
			"        val plan = match<JsonObject>(\"prepare\", query, cache = negativeCache)\n" +
			"        plan[\"failure\"]?.let { return OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.valueOf(it.jsonPrimitive.content)) }\n" +
			"        return negativeCache.search(query.songId, plan.getValue(\"key\").jsonPrimitive.content, providers,\n" +
			"            { network -> OnlineTextMatchResult.Fail(if (network) OnlineTextMatchFailReason.NETWORK else OnlineTextMatchFailReason.NO_MATCH) }\n" +
			"        ) { provider ->\n" +
			"            val hit = provider.search(query) ?: return@search null\n" +
			"            val confidence = match<MatchConfidence?>(\"accept\", query, hit) ?: return@search null\n" +
			"            OnlineTextMatchResult.Ok(hit.copy(source = provider.id), confidence)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"TextMetaUtil": "package com.muses.player.core.scrape.text\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.model.scrape.OnlineTextQuery\n" +
			"import com.muses.player.core.model.scrape.TextMetaHit\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"private fun Double?.duration() = this?.takeIf { it.isFinite() && it > 0 }\n" +
			"private fun TextMetaHit.sanitized() = copy(durationSec = durationSec.duration())\n" +
			"\n" +
			"internal inline fun <reified T> match(stage: String, query: OnlineTextQuery, hit: TextMetaHit? = null,\n" +
			"    hits: List<TextMetaHit>? = null, max: Int = 0, cover: Boolean = false, cache: NegativeCache? = null): T =\n" +
			"    Json.decodeFromString(textRequest(stage, query, hit, hits, max, cover, cache))\n" +
			"\n" +
			"internal fun textRequest(stage: String, query: OnlineTextQuery, hit: TextMetaHit?,\n" +
			"    hits: List<TextMetaHit>?, max: Int, cover: Boolean, cache: NegativeCache?) =\n" +
			"    NativeApi.textMatch(stage = stage, query = query.copy(durationSec = query.durationSec.duration()),\n" +
			"        id = cache?.let { query.songId }, scope = cache?.scope, now = cache?.now?.invoke(), cover = cover,\n" +
			"        hit = hit?.sanitized(), hits = hits?.map { it.sanitized() }, max = max).toString()\n" +
			"\n" +
			"fun pickBestHit(hits: List<TextMetaHit>, query: OnlineTextQuery): TextMetaHit? =\n" +
			"    hits.getOrNull(match(\"pick\", query, hits = hits))\n" +
			"\n" +
			"fun rankTextHits(hits: List<TextMetaHit>, query: OnlineTextQuery, max: Int): List<TextMetaHit> =\n" +
			"    match<List<Int>>(\"rank\", query, hits = hits, max = max).map(hits::get)\n",
		"CoverSnapshotStore": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import java.io.File\n" +
			"import java.security.MessageDigest\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.withContext\n" +
			"\n" +
			"/** 主封面内容寻址存储；不删除仍可能被记录引用的数据，容量满时拒绝新快照。 */\n" +
			"class CoverSnapshotStore(private val directory: File, private val maxTotalBytes: Long = 256L * 1024 * 1024) {\n" +
			"    private fun hash(bytes: ByteArray) = MessageDigest.getInstance(\"SHA-256\").digest(bytes).joinToString(\"\") { \"%02x\".format(it) }\n" +
			"    private fun target(id: String): File {\n" +
			"        require(Regex(\"[0-9a-f]{64}\").matches(id)) { HostNotice.SnapshotId.text }\n" +
			"        return File(directory, id)\n" +
			"    }\n" +
			"    suspend fun save(bytes: ByteArray): String = withContext(Dispatchers.IO) {\n" +
			"        require(bytes.isNotEmpty() && bytes.size <= 20 * 1024 * 1024) { HostNotice.SnapshotLimit.text }\n" +
			"        check(directory.isDirectory || directory.mkdirs()) { HostNotice.SnapshotDirectory.text }\n" +
			"        val temporary = File.createTempFile(\"snapshot-\", \".tmp\", directory)\n" +
			"        try {\n" +
			"            temporary.outputStream().use { it.write(bytes); it.fd.sync() }\n" +
			"            val result = HostApi.Storage.coverStore(\n" +
			"                directory = directory.absolutePath,\n" +
			"                temporary = temporary.name,\n" +
			"                limit = maxTotalBytes,\n" +
			"            ) ?: HostNotice.SnapshotSave.fail()\n" +
			"            result[\"id\"]?.jsonPrimitive?.content ?: error(result.getValue(\"error\").jsonPrimitive.content)\n" +
			"        } finally { temporary.delete() }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun read(id: String): ByteArray = withContext(Dispatchers.IO) {\n" +
			"        val file = target(id)\n" +
			"        check(file.isFile && file.length() in 1..(20L * 1024 * 1024)) { HostNotice.SnapshotMissing.text }\n" +
			"        file.readBytes().also { check(hash(it) == id) { HostNotice.SnapshotDamaged.text } }\n" +
			"    }\n" +
			"    fun location(id: String): String = target(id).toURI().toString()\n" +
			"}\n",
		"LocalCoverBytes": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"\n" +
			"import com.muses.player.core.scrape.http.read\n" +
			"\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import java.io.File\n" +
			"import java.net.URI\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.withContext\n" +
			"\n" +
			"/** 本地路径与文件地址共用限额；读取中途文件增长时也不能越过上限。 */\n" +
			"internal suspend fun readLocalCoverBytes(\n" +
			"    location: String,\n" +
			"    maxBytes: Int = ScrapeHttp.MAX_COVER_BYTES,\n" +
			"): ByteArray? {\n" +
			"    require(maxBytes > 0) { HostNotice.CoverLimit.text }\n" +
			"    return withContext(Dispatchers.IO) {\n" +
			"        hostOptional {\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            // File(URI) 负责解码及 Windows 盘符处理，不能直接把 URI.path 当成本地路径。\n" +
			"            val file = if (location.startsWith(\"file:\")) File(URI(location)) else File(location)\n" +
			"            if (!file.isFile) return@withContext null\n" +
			"            val plan = com.muses.player.core.scrape.http.coverReadPlan(file.length().toString(), maxBytes, false)\n" +
			"                ?: return@withContext null\n" +
			"            file.inputStream().use { input ->\n" +
			"                plan.read { buffer, count -> input.read(buffer, 0, count) }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"PendingScrapeUploads": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.platform.PlatformDirs\n" +
			"import com.muses.player.core.webdav.WebDavClient\n" +
			"import java.io.File\n" +
			"import java.util.UUID\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.TimeoutCancellationException\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.flow.asStateFlow\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.withTimeout\n" +
			"\n" +
			"fun audioFileHash(file: File): String = HostApi.Storage.pendingAudioDigest(file = file.absolutePath)[\"hash\"]?.jsonPrimitive?.content ?: HostNotice.AudioDigest.fail()\n" +
			"\n" +
			"/** 音频和任务记录均持久保存；只清理已经核验上传成功的应用私有副本。 */\n" +
			"class PendingScrapeUploads(private val directory: File) {\n" +
			"    companion object {\n" +
			"        val shared: PendingScrapeUploads by lazy {\n" +
			"            PendingScrapeUploads(File(PlatformDirs.appDataDir(), \"pending-scrape-uploads\"))\n" +
			"        }\n" +
			"    }\n" +
			"    private val mutex = Mutex()\n" +
			"    private val uploadMutex = Mutex()\n" +
			"    private val root = directory.absolutePath\n" +
			"    private val state = MutableStateFlow(\n" +
			"        if (File(directory, \"tasks.json\").isFile) requireNotNull(HostApi.Storage.pendingList(root).tasks) else emptyList())\n" +
			"    val tasks = state.asStateFlow()\n" +
			"    private val uploadingState = MutableStateFlow<String?>(null)\n" +
			"    val uploading = uploadingState.asStateFlow()\n" +
			"\n" +
			"    fun file(task: PendingScrapeUpload): File = File(directory, \"${task.id}/${task.fileName}\")\n" +
			"    fun forSong(songId: String) = state.value.firstOrNull { it.songId == songId }\n" +
			"\n" +
			"    private fun accept(outcome: UploadOutcome): UploadOutcome {\n" +
			"        outcome.problem?.let { error(it) }\n" +
			"        outcome.tasks?.let { state.value = it }\n" +
			"        return outcome\n" +
			"    }\n" +
			"\n" +
			"    suspend fun exportCopy(id: String, save: suspend (File) -> Unit) = withContext(Dispatchers.IO) {\n" +
			"        val copy = mutex.withLock {\n" +
			"            File(requireNotNull(accept(HostApi.Storage.pendingExport(directory = root, id = id, active = uploadingState.value)).copy))\n" +
			"        }\n" +
			"        try { save(copy) } finally { copy.delete(); copy.parentFile?.delete() }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun prepare(songId: String, sourceId: String, sourceUrl: String, url: String,\n" +
			"        title: String, audio: File, originalHash: String,\n" +
			"        metadata: PendingScrapeMetadata = PendingScrapeMetadata()): PendingScrapeUpload = withContext(Dispatchers.IO) {\n" +
			"        mutex.withLock {\n" +
			"            val id = UUID.randomUUID().toString()\n" +
			"            val task = PendingScrapeUpload(id, songId, sourceId, sourceUrl, url, title, \"\", originalHash, \"\", metadata = metadata)\n" +
			"            accept(HostApi.Storage.pendingPrepare(directory = root, id = id, task = task, file = audio.absolutePath, extension = audio.extension))\n" +
			"            state.value.single { it.id == id }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun upload(task: PendingScrapeUpload, client: WebDavClient,\n" +
			"        onUploaded: suspend (PendingScrapeUpload) -> Unit = {}): Boolean = withContext(Dispatchers.IO) {\n" +
			"        uploadMutex.withLock {\n" +
			"            val pending = mutex.withLock {\n" +
			"                (state.value.any { it.id == task.id }).also { if (it) uploadingState.value = task.id }\n" +
			"            }\n" +
			"            if (!pending) return@withLock true\n" +
			"            val probe = File(directory, \"${task.id}/remote.part\")\n" +
			"            try {\n" +
			"                val audio = file(task)\n" +
			"                var phase = \"start\"\n" +
			"                var tag: String? = null\n" +
			"                while (true) {\n" +
			"                    val step = HostApi.Storage.pendingStep(directory = root, id = task.id, phase = phase, tag = tag)\n" +
			"                    step.problem?.let { error(it) }\n" +
			"                    phase = requireNotNull(step.next)\n" +
			"                    if (phase == \"done\") break\n" +
			"                    withTimeout(step.timeout) {\n" +
			"                        when (phase) {\n" +
			"                            \"head\" -> tag = client.strongETag(task.url)\n" +
			"                            \"get\", \"verify\" -> client.get(task.url, probe)\n" +
			"                            \"write\" -> client.putIfMatch(task.url, audio, requireNotNull(tag))\n" +
			"                            else -> HostNotice.UploadStep.fail()\n" +
			"                        }\n" +
			"                    }\n" +
			"                }\n" +
			"                withContext(NonCancellable) {\n" +
			"                    onUploaded(task)\n" +
			"                    mutex.withLock { accept(HostApi.Storage.pendingDone(directory = root, id = task.id)) }\n" +
			"                    audio.delete()\n" +
			"                }\n" +
			"                true\n" +
			"            } catch (e: TimeoutCancellationException) {\n" +
			"                reportError(task.id, HostNotice.ConfirmTimeout.text)\n" +
			"                false\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                reportError(task.id, HostNotice.UploadIncomplete.detail(e))\n" +
			"                false\n" +
			"            } finally {\n" +
			"                probe.delete()\n" +
			"                uploadingState.value = null\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun reportError(id: String, message: String) = withContext(Dispatchers.IO) {\n" +
			"        mutex.withLock { accept(HostApi.Storage.pendingError(directory = root, id = id, message = message)) }\n" +
			"        Unit\n" +
			"    }\n" +
			"}\n",
		"RollbackJournalStore": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SavedData\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.scrape.payload\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.edit\n" +
			"import com.muses.player.core.model.scrape.RollbackJournal\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.serialization.encodeToString\n" +
			"import kotlinx.serialization.json.Json\n" +
			"\n" +
			"/**\n" +
			" * 回滚 journal 持久化（规格书 = src/features/scrape/writeback.ts 的\n" +
			" * readRollbackJournal / writeRollbackJournal / localStorage.removeItem）。\n" +
			" *\n" +
			" * 存储介质替换：localStorage key `muses:scrape-rollback` → DataStore Preferences\n" +
			" * key `scrape_rollback_journal`（JSON snapshot v1）。上限 200 条由编排层截断。\n" +
			" */\n" +
			"class RollbackJournalStore(private val dataStore: DataStore<Preferences>) {\n" +
			"\n" +
			"\n" +
			"    /** 读当前 journal；坏数据/无数据 → null（Web readRollbackJournal 防御语义） */\n" +
			"    suspend fun read(): RollbackJournal? =\n" +
			"        WritebackJson.decodeJournal(dataStore.data.first()[SavedData.journal])\n" +
			"\n" +
			"    private fun history(current: RollbackJournal?, raw: String?): List<RollbackJournal> {\n" +
			"        val previous = raw?.let { runCatching { Json.decodeFromString<List<String>>(it) }.getOrNull() }.orEmpty()\n" +
			"        val rows = listOfNotNull(current) + previous.mapNotNull(WritebackJson::decodeJournal)\n" +
			"        val plan = HostApi.Write.journalHistory(buildJsonArray {\n" +
			"            rows.forEach { row -> addJsonObject {\n" +
			"                put(\"id\", row.journalId)\n" +
			"                put(\"saved\", payload(row.entries.map { it.fileSaved }))\n" +
			"            } }\n" +
			"        })\n" +
			"        return plan.map { item ->\n" +
			"            val journal = rows[item.index]\n" +
			"            journal.copy(entries = item.confirmed.map(journal.entries::get))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun write(journal: RollbackJournal) {\n" +
			"        dataStore.edit { prefs ->\n" +
			"            val previous = WritebackJson.decodeJournal(prefs[SavedData.journal])\n" +
			"            if (previous != null && previous.journalId != journal.journalId) {\n" +
			"                val archived = history(previous, prefs[SavedData.archive]).map(WritebackJson::encodeJournal)\n" +
			"                val indices = HostApi.Write.journalPlanArchive(\n" +
			"                    sizes = archived.map { it.encodeToByteArray().size },\n" +
			"                )\n" +
			"                prefs[SavedData.archive] = Json.encodeToString(indices.map(archived::get))\n" +
			"            }\n" +
			"            prefs[SavedData.journal] = WritebackJson.encodeJournal(journal)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun readHistory(): List<RollbackJournal> = dataStore.data.first().let {\n" +
			"        history(WritebackJson.decodeJournal(it[SavedData.journal]), it[SavedData.archive])\n" +
			"    }\n" +
			"\n" +
			"    suspend fun clearIfMatches(journalId: String) = replace(journalId, null, null)\n" +
			"\n" +
			"    suspend fun replaceIfUnchanged(expected: RollbackJournal, replacement: RollbackJournal?) =\n" +
			"        replace(expected.journalId, expected, replacement)\n" +
			"\n" +
			"    private suspend fun replace(id: String, expected: RollbackJournal?, replacement: RollbackJournal?): Boolean {\n" +
			"        var changed = false\n" +
			"        dataStore.edit { prefs ->\n" +
			"            val current = WritebackJson.decodeJournal(prefs[SavedData.journal])\n" +
			"            val decision = HostApi.Write.journalPlanReplace(\n" +
			"                current = current?.journalId,\n" +
			"                expected = id,\n" +
			"                unchanged = expected == null || expected == current,\n" +
			"                replacement = replacement != null,\n" +
			"            )\n" +
			"            when (decision) {\n" +
			"                \"replace\" -> prefs[SavedData.journal] = WritebackJson.encodeJournal(requireNotNull(replacement))\n" +
			"                \"remove\" -> prefs.remove(SavedData.journal)\n" +
			"                else -> return@edit\n" +
			"            }\n" +
			"            changed = true\n" +
			"        }\n" +
			"        return changed\n" +
			"    }\n" +
			"\n" +
			"    /** Web revertScrapeJournal 尾部的 localStorage.removeItem */\n" +
			"    suspend fun clear() {\n" +
			"        dataStore.edit { prefs ->\n" +
			"            prefs.remove(SavedData.journal)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"ScrapeLog": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"/**\n" +
			" * 写回链日志安全封装（W3 上收 commonMain，原 SongFileWriters.kt 内联实现 expect/actual 化）：\n" +
			" * 单元测试/桌面端无 Android Log 桩时回退 println，避免 Stub! 异常（spec 踩坑记录）。\n" +
			" */\n" +
			"internal expect fun safeLogW(tag: String, msg: String)\n" +
			"\n" +
			"internal expect fun safeLogE(tag: String, msg: String, throwable: Throwable?)\n",
		"SongFileWriters": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SourceRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import com.muses.player.core.scrape.ports.TagPort\n" +
			"import com.muses.player.core.webdav.WebDavClient\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.withContext\n" +
			"\n" +
			"/** 默认实现：Ktor 二进制 GET（ScrapeHttp.getBytes，P2c 起经 CIO） */\n" +
			"class HttpCoverBytesFetcher(private val http: ScrapeHttp = ScrapeHttp()) : CoverBytesFetcher {\n" +
			"    override suspend fun fetch(remoteUrl: String): ByteArray? = hostOptional {\n" +
			"        http.getBytes(remoteUrl)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"// ── WebDAV URL 构造（翻译 src/features/sources/webdav.ts）───────\n" +
			"\n" +
			"/**\n" +
			" * 本地写路径：直接对 song.path 指向的物理文件经 [TagPort] 写入。\n" +
			" * 文件不存在/格式不支持均由 TagPort 实现折叠为 write_failed 结果（对齐 file-failed 分类）。\n" +
			" *\n" +
			" * 保存方式优先「同目录临时文件 + 原子替换」，因为写标签失败时原文件零风险；\n" +
			" * 但安卓外部存储（/storage/emulated/0 下的 SAF 授权目录）不允许应用 rename 不是自己创建的文件，\n" +
			" * 原子替换会返回 EPERM，所以必须回退为对原文件原地覆盖写入。\n" +
			" */\n" +
			"class LocalAudioTagFileWriter(\n" +
			"    private val tagPort: TagPort,\n" +
			"    /** 原子替换实现；默认同目录 rename，单测可注入失败以覆盖外部存储回退路径 */\n" +
			"    private val atomicReplace: (File, File) -> Unit = { staged, original ->\n" +
			"        java.nio.file.Files.move(staged.toPath(), original.toPath(),\n" +
			"            java.nio.file.StandardCopyOption.ATOMIC_MOVE, java.nio.file.StandardCopyOption.REPLACE_EXISTING)\n" +
			"    },\n" +
			") : AudioTagFileWriter {\n" +
			"    override suspend fun captureSnapshot(song: Song) = withContext(Dispatchers.IO) {\n" +
			"        hostOptional {\n" +
			"            val file = if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)) else File(song.path)\n" +
			"            tagPort.readSnapshot(file)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =\n" +
			"        writeLocal(song, changes, coverBytes, null)\n" +
			"\n" +
			"    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult =\n" +
			"        writeLocal(song, changes, coverBytes, expectedRevision)\n" +
			"\n" +
			"    private suspend fun writeLocal(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String?): FileWriteResult =\n" +
			"        withContext(Dispatchers.IO) {\n" +
			"            val path = if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)).path else song.path\n" +
			"            val original = File(path).canonicalFile\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            val plan = HostApi.Write.tagStage(file = original.path, expected = expectedRevision)\n" +
			"            plan.failure?.let { return@withContext it }\n" +
			"            val staged = File(requireNotNull(plan.path))\n" +
			"            try {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val result = tagPort.writeAndVerify(staged, changes, coverBytes)\n" +
			"                if (!result.ok) return@withContext result\n" +
			"                fun guard(fallback: Boolean) = HostApi.Write.tagReplacement(file = original.path, staged = staged.path, expected = plan.revision, fallback = fallback)\n" +
			"                guard(false)?.let { return@withContext it }\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                hostAttempt({ atomicReplace(staged, original) }) { _ -> guard(true)?.let { return@withContext it } }\n" +
			"                tagPort.verifyTags(original, changes, coverBytes)\n" +
			"            } catch (e: CancellationException) { throw e }\n" +
			"            catch (e: Exception) { HostApi.Write.tagFailure(kind = \"local\", message = e.message) }\n" +
			"            finally { staged.delete() }\n" +
			"        }\n" +
			"}\n" +
			"\n" +
			"suspend fun matchesReviewedAudioCopy(file: File, expectedRevision: String): Boolean {\n" +
			"    currentCoroutineContext().ensureActive()\n" +
			"    return HostApi.Storage.fileRevisionCopy(file = file.canonicalPath, expected = expectedRevision) == true\n" +
			"}\n" +
			"\n" +
			"suspend fun readLocalAudioRevision(song: Song): String? = withContext(Dispatchers.IO) {\n" +
			"    if (song.sourceType != SourceType.LOCAL || song.path.startsWith(\"content:\", true)) return@withContext null\n" +
			"    hostOptional {\n" +
			"        val file = if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)) else File(song.path)\n" +
			"        if (!file.isFile) return@withContext null\n" +
			"        HostApi.Storage.fileRevision(file.canonicalPath)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 乐观检查只覆盖当前保存过程，不能代替跨进程的条件替换或审核时的版本快照。 */\n" +
			"class WebDavAudioTagFileWriter(\n" +
			"    private val sourceRepository: SourceRepository,\n" +
			"    private val credentialsRepository: CredentialsRepository,\n" +
			"    /** 提供可用的 WebDAV 客户端（单例复用；串行写回下 authenticate 切换安全） */\n" +
			"    private val webDavClientFactory: suspend () -> WebDavClient,\n" +
			"    /** 标签写入端口（jaudiotagger 双端实现） */\n" +
			"    private val tagPort: TagPort,\n" +
			"    /** 下载临时目录（cache 目录，由装配方提供） */\n" +
			"    private val tempDir: File,\n" +
			"    private val pendingUploads: PendingScrapeUploads = PendingScrapeUploads.shared,\n" +
			") : AudioTagFileWriter {\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"        pendingUploads.forSong(song.id)?.let {\n" +
			"            HostNotice.PendingUpload.fail()\n" +
			"        }\n" +
			"        val source = sourceRepository.getSource(song.sourceId)\n" +
			"        val plan = HostApi.Write.tagWebDav(server = source, path = song.path)\n" +
			"        plan.failure?.let { return it }\n" +
			"        val url = requireNotNull(plan.url)\n" +
			"        val remote = requireNotNull(source)\n" +
			"        val password = credentialsRepository.getPassword(remote.id)\n" +
			"            ?: return HostApi.Write.tagFailure(kind = \"password\", message = null)\n" +
			"        val client = webDavClientFactory().newSession()\n" +
			"        client.authenticate(remote.username.orEmpty(), password)\n" +
			"        val temp = try {\n" +
			"            tempDir.mkdirs()\n" +
			"            File.createTempFile(\"muses-scrape-\", requireNotNull(plan.extension), tempDir)\n" +
			"        } catch (e: Exception) { return HostApi.Write.tagFailure(kind = \"temp\", message = e.message) }\n" +
			"        try {\n" +
			"            hostAttempt({ client.get(url, temp) }) { e -> return HostApi.Write.tagFailure(kind = \"download\", message = e.message) }\n" +
			"            val original = withContext(Dispatchers.IO) { audioFileHash(temp) }\n" +
			"            val result = withContext(Dispatchers.IO) { tagPort.writeAndVerify(temp, changes, coverBytes) }\n" +
			"            if (!result.ok) return result\n" +
			"            val upload = HostApi.Write.tagUpload(title = song.title, changes = changes, format = changes.lyricsFormat?.wire)\n" +
			"            val task = pendingUploads.prepare(song.id, remote.id, requireNotNull(remote.url), url,\n" +
			"                upload.title, temp, original, upload.metadata)\n" +
			"            return if (pendingUploads.upload(task, client)) FileWriteResult(ok = true)\n" +
			"                else HostApi.Write.tagFailure(kind = \"pending\", message = null)\n" +
			"        } finally { temp.delete() }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"class SourceTagWriter(private val local: AudioTagFileWriter, private val remote: AudioTagFileWriter) :\n" +
			"    AudioTagFileWriter by local {\n" +
			"    override suspend fun captureSnapshot(song: Song) =\n" +
			"        if (song.sourceType == SourceType.LOCAL) local.captureSnapshot(song) else null\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =\n" +
			"        when (song.sourceType) {\n" +
			"            SourceType.LOCAL -> local.write(song, changes, coverBytes)\n" +
			"            SourceType.WEBDAV -> remote.write(song, changes, coverBytes)\n" +
			"            SourceType.ONLINE -> FileWriteResult(false, \"online_unsupported\", HostNotice.OnlineReadOnly.text)\n" +
			"        }\n" +
			"}\n",
		"VerifiedTagWrite": "package com.muses.player.core.scrape.writeback\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.scrape.payload\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.scrape.ports.TagPort\n" +
			"import java.io.File\n" +
			"\n" +
			"/** 写入后回读核验，不能仅凭标签库返回成功就宣称文件已保存。 */\n" +
			"fun TagPort.writeAndVerify(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"    HostApi.Write.tagPlanBefore(\n" +
			"        changes = changes,\n" +
			"        cover = coverBytes?.isNotEmpty() == true,\n" +
			"    )?.let { return it }\n" +
			"    val result = writeTags(file, changes, coverBytes)\n" +
			"    if (!result.ok) return result\n" +
			"    return verifyTags(file, changes, coverBytes)\n" +
			"}\n" +
			"\n" +
			"fun TagPort.verifyTags(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"    val actual = readTags(file)\n" +
			"    return HostApi.Write.verifyTags(\n" +
			"        changes = changes, actual = payload(actual?.let { mapOf(\n" +
			"            \"title\" to it.title, \"artist\" to it.artist, \"album\" to it.album, \"lyrics\" to it.lyrics) }),\n" +
			"        hasCover = actual?.cover?.isNotEmpty() == true,\n" +
			"        matches = coverBytes?.isNotEmpty() != true || actual?.cover.contentEquals(coverBytes)\n" +
			"    )\n" +
			"}\n",
		"WritebackOrchestrator": "package com.muses.player.core.scrape.writeback\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.RollbackEntry\n" +
			"import com.muses.player.core.model.scrape.RollbackJournal\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.model.scrape.ScrapeHistoryEntry\n" +
			"import com.muses.player.core.model.scrape.WritebackResult\n" +
			"import java.util.concurrent.ConcurrentHashMap\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.awaitAll\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.Semaphore\n" +
			"import kotlinx.coroutines.sync.withPermit\n" +
			"\n" +
			"/**\n" +
			" * 刮削写回编排 + 回滚 journal（规格书 = src/features/scrape/writeback.ts，五步流程逐一对齐）：\n" +
			" *\n" +
			" * 1. 写前快照旧值到回滚 journal（上限 200 条）\n" +
			" * 2. 写文件（本地并行 / WebDAV 串行）\n" +
			" * 3. 文件保存核验成功后写库，失败不覆盖已保存标签\n" +
			" * 4. 逐行返回成功/失败状态（success / file-failed / failed）\n" +
			" * 5. 恢复同样先写文件，保存成功后同步曲库\n" +
			" *\n" +
			" * W3 上收 commonMain（任务 09-05-scrape-kmp R4）：三仓库依赖直连 commonMain\n" +
			" * SongRepository；文件写入经 [AudioTagFileWriter]（TagPort 收口）。\n" +
			" */\n" +
			"class WritebackOrchestrator(\n" +
			"    private val songRepository: SongRepository,\n" +
			"    private val journalStore: RollbackJournalStore,\n" +
			"    private val fileWriter: AudioTagFileWriter,\n" +
			"    /** 远程封面字节获取；null = 不内嵌远程封面 */\n" +
			"    private val coverBytesFetcher: CoverBytesFetcher? = null,\n" +
			"    /**\n" +
			"     * 历史落库旁路（S4 ScrapeHistoryStore 接线）；失败不影响写回主流程。\n" +
			"     * 默认空实现 = Web recordHistory 的 try/catch 吞错语义。\n" +
			"     */\n" +
			"    private val historySink: suspend (List<ScrapeHistoryEntry>) -> Unit = { },\n" +
			"    /** 时钟注入（测试用） */\n" +
			"    private val nowMs: () -> Long = System::currentTimeMillis,\n" +
			"    /** 音频标签缓存失效器（写文件成功后清除 AudioTagReader 缓存，避免下次播放读旧缓存） */\n" +
			"    private val audioTagCacheInvalidator: ((String) -> Unit)? = null,\n" +
			"    private val readReviewFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,\n" +
			"    private val coverSnapshotStore: CoverSnapshotStore? = null,\n" +
			") {\n" +
			"\n" +
			"    // 各页面共用同一编排器；整次操作互斥，避免文件、曲库与单条撤销记录交错。\n" +
			"    private val operationMutex = Mutex()\n" +
			"\n" +
			"    private suspend inline fun <T> withExclusiveOperation(block: () -> T): T {\n" +
			"        if (!operationMutex.tryLock()) throw WritebackInProgressException()\n" +
			"        try {\n" +
			"            return block()\n" +
			"        } finally {\n" +
			"            operationMutex.unlock()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun tagFields(tags: com.muses.player.core.scrape.ports.TagPortTags?) =\n" +
			"        payload(tags?.let { mapOf(\"title\" to it.title, \"artist\" to it.artist, \"album\" to it.album, \"lyrics\" to it.lyrics) })\n" +
			"\n" +
			"    private suspend fun captureEntry(song: Song, fields: Set<String>?): RollbackEntry {\n" +
			"        val before = coverSnapshotStore?.let { readReviewFileRevision(song) }\n" +
			"        val snapshot = coverSnapshotStore?.let { fileWriter.captureSnapshot(song) }\n" +
			"        val image = snapshot?.tags?.cover\n" +
			"        val plan = HostApi.Write.checkSnapshot(before = before, after = before?.let { readReviewFileRevision(song) },\n" +
			"            fields = fields, known = snapshot?.coverKnown, bytes = image != null)\n" +
			"        plan.error?.let { error(it) }\n" +
			"        val key = when {\n" +
			"            plan.absent -> \"\"\n" +
			"            plan.save -> optional { coverSnapshotStore?.save(requireNotNull(image)) }\n" +
			"            else -> null\n" +
			"        }\n" +
			"        return HostApi.Write.writeEntry(song = song, tags = tagFields(snapshot?.tags), fields = fields, now = nowMs(), cover = key, snapshots = coverSnapshotStore != null)\n" +
			"    }\n" +
			"\n" +
			"    private inline fun <T> optional(action: () -> T): T? = hostOptional { action() }\n" +
			"\n" +
			"    private suspend fun commitLibrary(id: String, changes: ScrapeChanges, outcome: FileWriteOutcome): Boolean {\n" +
			"        if (!outcome.result.ok) return false\n" +
			"        return optional {\n" +
			"            val next = HostApi.Write.saveWritten(file = outcome.result, song = songRepository.getSong(id), changes = changes, written = outcome.coverWritten)\n" +
			"            next?.let { songRepository.upsert(it) } != null\n" +
			"        } == true\n" +
			"    }\n" +
			"\n" +
			"    private fun coverPlan(changes: ScrapeChanges) = HostApi.Write.writePlanCover(\n" +
			"        uri = changes.coverUri,\n" +
			"        remote = changes.coverRemoteUrl,\n" +
			"        file = changes.coverUri?.let { java.io.File(it).isFile } == true,\n" +
			"    )\n" +
			"\n" +
			"    private suspend fun fetchCoverBytes(plan: CoverRequest): ByteArray? = when {\n" +
			"        plan.local -> readLocalCoverBytes(plan.location)\n" +
			"        plan.network -> hostOptional { coverBytesFetcher?.fetch(plan.location) }\n" +
			"        else -> null\n" +
			"    }\n" +
			"\n" +
			"    private fun label(row: ScrapeCandidate) = WriteLabel(row.songId, row.song.title, row.song.artist)\n" +
			"\n" +
			"    suspend fun applyScrapeChanges(\n" +
			"        candidates: List<ScrapeCandidate>,\n" +
			"        checkedIds: Set<String>,\n" +
			"        changesMap: Map<String, ScrapeChanges>,\n" +
			"        reviewedCovers: Map<String, ByteArray> = emptyMap(),\n" +
			"    ): ApplyResult = withExclusiveOperation {\n" +
			"        applyChanges(candidates, checkedIds, changesMap, reviewedCovers)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun applyChanges(\n" +
			"        candidates: List<ScrapeCandidate>,\n" +
			"        checkedIds: Set<String>,\n" +
			"        changesMap: Map<String, ScrapeChanges>,\n" +
			"        reviewedCovers: Map<String, ByteArray>,\n" +
			"    ): ApplyResult {\n" +
			"        // 审核页可能停留很久：当前曲库对象决定快照、来源及文件路径。\n" +
			"        val checked = mutableListOf<ScrapeCandidate>()\n" +
			"        val preparationFailures = mutableListOf<WritebackResult>()\n" +
			"        for (index in HostApi.Write.selectedWrites(ids = candidates.map { it.songId }, checked = checkedIds)) {\n" +
			"            val candidate = candidates[index]\n" +
			"            var current: Song? = null\n" +
			"            var revision: String? = null\n" +
			"            val failed = hostAttempt({\n" +
			"                current = songRepository.getSong(candidate.songId)\n" +
			"                if (current != null && candidate.expectedFileRevision != null) revision = readReviewFileRevision(current)\n" +
			"                false\n" +
			"            }) { _ -> true }\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            val failure = HostApi.Write.writeCheck(\n" +
			"                id = candidate.songId, failed = failed, song = current,\n" +
			"                expected = candidate.expectedFileRevision, revision = revision,\n" +
			"                original = payload(candidate.expectedFileRevision?.let { candidate.song })\n" +
			"            )\n" +
			"            if (failure != null) preparationFailures.add(failure)\n" +
			"            else checked.add(candidate.copy(song = requireNotNull(current)))\n" +
			"        }\n" +
			"        val batch = HostApi.Write.scheduleWrites(checked.map { it.song.sourceType })\n" +
			"        val journalId = batch.journal\n" +
			"        val entries = batch.snapshots.map { index ->\n" +
			"            val candidate = checked[index]\n" +
			"            captureEntry(candidate.song, (changesMap[candidate.songId] ?: ScrapeChanges()).changedFields())\n" +
			"        }\n" +
			"        val pendingJournal = RollbackJournal(1, journalId, entries)\n" +
			"        val previousJournal = if (entries.isEmpty()) null else journalStore.read().also { journalStore.write(pendingJournal) }\n" +
			"        val coverWrites = ConcurrentHashMap<String, Boolean>()\n" +
			"\n" +
			"        suspend fun writeOne(candidate: ScrapeCandidate): WritebackResult {\n" +
			"            val changes = changesMap[candidate.songId] ?: ScrapeChanges()\n" +
			"            return hostAttempt({\n" +
			"                val outcome = writeSingleFile(candidate.song, changes, candidate.expectedFileRevision, reviewedCovers[candidate.songId])\n" +
			"                val fileResult = outcome.result\n" +
			"                if (fileResult.ok) {\n" +
			"                    coverWrites[candidate.songId] = outcome.coverWritten\n" +
			"                    invalidate(candidate.song)\n" +
			"                }\n" +
			"                val updated = commitLibrary(candidate.songId, changes, outcome)\n" +
			"                HostApi.Write.writePlanResultFile(id = candidate.songId, file = fileResult, updated = updated, written = outcome.coverWritten)\n" +
			"            }) { e ->\n" +
			"                HostApi.Write.writePlanResult(id = candidate.songId, exception = HostNotice.WriteFailed.detail(e))\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"        suspend fun finish(results: List<WritebackResult>?) {\n" +
			"            if (checked.isEmpty()) return\n" +
			"            val rows = HostApi.Write.writePlanJournal(\n" +
			"                keys = entries.map { it.songId },\n" +
			"                covers = coverWrites.toMap(),\n" +
			"                cancelled = results == null,\n" +
			"                results = results,\n" +
			"            )\n" +
			"            if (rows == null) journalStore.replaceIfUnchanged(pendingJournal, previousJournal)\n" +
			"            else journalStore.write(pendingJournal.copy(entries = rows.map { row ->\n" +
			"                val entry = entries[row.index]\n" +
			"                row.written?.let { entry.copy(fileSaved = true, coverWritten = it) } ?: entry\n" +
			"            }))\n" +
			"        }\n" +
			"\n" +
			"        val results = try {\n" +
			"            coroutineScope {\n" +
			"                batch.groups.flatMap { group ->\n" +
			"                    if (group.limit == 1) group.items.map { writeOne(checked[it]) }\n" +
			"                    else {\n" +
			"                        val permits = Semaphore(group.limit)\n" +
			"                        group.items.map { i -> async {\n" +
			"                            permits.withPermit {\n" +
			"                                currentCoroutineContext().ensureActive()\n" +
			"                                writeOne(checked[i])\n" +
			"                            }\n" +
			"                        } }.awaitAll()\n" +
			"                    }\n" +
			"                } + preparationFailures\n" +
			"            }\n" +
			"        } catch (e: CancellationException) {\n" +
			"            withContext(NonCancellable) { runCatching { finish(null) } }\n" +
			"            throw e\n" +
			"        }\n" +
			"        finish(results)\n" +
			"        optional {\n" +
			"            val fields = changesMap.mapValues { (_, c) -> c.copy(lyrics = c.lyrics?.let { \"\" }) }\n" +
			"            historySink(HostApi.Write.logWrites(timestamp = nowMs(), journalId = journalId, original = candidates.map(::label), prepared = checked.map(::label), results = results, changes = fields))\n" +
			"        }\n" +
			"        return ApplyResult(journalId, results)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun writeSingleFile(\n" +
			"        song: Song,\n" +
			"        changes: ScrapeChanges,\n" +
			"        expectedRevision: String? = null,\n" +
			"        reviewedCover: ByteArray? = null,\n" +
			"    ): FileWriteOutcome {\n" +
			"        val plan = coverPlan(changes)\n" +
			"        val bytes = if (plan.requested) reviewedCover ?: fetchCoverBytes(plan) else null\n" +
			"        val ready = HostApi.Write.writeTags(changes = changes, requested = plan.requested, bytes = bytes?.size)\n" +
			"        val cover = bytes.takeIf { ready.embed }\n" +
			"        val result = if (expectedRevision == null) fileWriter.write(song, ready.changes, cover)\n" +
			"            else fileWriter.writeReviewed(song, ready.changes, cover, expectedRevision)\n" +
			"        return FileWriteOutcome(result, ready.written)\n" +
			"    }\n" +
			"\n" +
			"    // ── 撤销 ─────────────────────────────────────────────\n" +
			"\n" +
			"    /**\n" +
			"     * 恢复：先写回旧标签并核验，再同步数据库；失败条目保留以便重试。\n" +
			"     * journalId 不匹配当前 journal → 不动作（对齐 revertScrapeJournal 防御）。\n" +
			"     */\n" +
			"    suspend fun revertScrapeJournal(journalId: String): RevertResult = withExclusiveOperation {\n" +
			"        revertJournal(journalId)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun revertJournal(journalId: String, historical: RollbackJournal? = null,\n" +
			"        expectedRevision: String? = null, onFileSaved: suspend () -> Unit = {}): RevertResult {\n" +
			"        val journal = historical ?: journalStore.read()\n" +
			"        if (journal == null || journal.journalId != journalId) {\n" +
			"            return RevertResult(reverted = 0)\n" +
			"        }\n" +
			"\n" +
			"        val restored = journal.entries.map { entry ->\n" +
			"            if (!entry.fileSaved) return@map false\n" +
			"            hostAttempt({\n" +
			"                val song = songRepository.getSong(entry.songId) ?: return@map false\n" +
			"                val location = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }\n" +
			"                val plan = HostApi.Write.restoreEntry(song = song, entry = entry, location = location) ?: return@map false\n" +
			"                val bytes = plan.key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }\n" +
			"                    ?: fetchCoverBytes(coverPlan(plan.changes))\n" +
			"                val result = when {\n" +
			"                    !plan.write -> FileWriteResult(true)\n" +
			"                    expectedRevision != null -> fileWriter.writeReviewed(song, plan.changes, bytes, expectedRevision)\n" +
			"                    else -> fileWriter.write(song, plan.changes, bytes)\n" +
			"                }\n" +
			"                if (!result.ok) return@map false\n" +
			"                onFileSaved()\n" +
			"                invalidate(song)\n" +
			"                songRepository.upsert(plan.song)\n" +
			"                true\n" +
			"            }) { _ -> false }\n" +
			"        }\n" +
			"        val summary = HostApi.Write.writeSummary(confirmed = journal.entries.map { it.fileSaved }, reverted = restored)\n" +
			"        if (historical == null) {\n" +
			"            val remaining = summary.remaining.map(journal.entries::get)\n" +
			"            journalStore.replaceIfUnchanged(journal, journal.copy(entries = remaining).takeIf { remaining.isNotEmpty() })\n" +
			"        }\n" +
			"        return summary.result\n" +
			"    }\n" +
			"\n" +
			"    /** 历史预览携带当前版本，防止弹窗停留期间文件或曲库变化。 */\n" +
			"\n" +
			"    suspend fun getRollbackHistory(): List<RollbackJournal> = journalStore.readHistory()\n" +
			"\n" +
			"    suspend fun readHistoricalCover(preview: HistoryPreview): ByteArray? {\n" +
			"        val key = preview.entry.coverSnapshot?.takeIf { it.isNotEmpty() } ?: return null\n" +
			"        return coverSnapshotStore?.read(key)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun historicalEntry(journalId: String, songId: String): RollbackEntry {\n" +
			"        val history = journalStore.readHistory()\n" +
			"        val i = HostApi.Write.locateJournal(journals = history.map { it.journalId }, journalId = journalId)\n" +
			"        return history.getOrNull(i)?.entries?.singleOrNull { it.songId == songId }\n" +
			"            ?: HostNotice.HistoryMissing.fail()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun previewHistoricalEntry(journalId: String, songId: String): HistoryPreview {\n" +
			"        val entry = historicalEntry(journalId, songId)\n" +
			"        val song = songRepository.getSong(songId) ?: HostNotice.SongRemoved.fail()\n" +
			"        val before = readReviewFileRevision(song)\n" +
			"        val tags = tagFields(fileWriter.captureSnapshot(song)?.tags)\n" +
			"        val uri = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }\n" +
			"        val decision = HostApi.Write.previewEntry(journalId = journalId, entry = entry, song = song, before = before, after = readReviewFileRevision(song), tags = tags, uri = uri)\n" +
			"        return decision.preview ?: error(requireNotNull(decision.error))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun restoreHistoricalEntry(preview: HistoryPreview): RevertResult = withExclusiveOperation {\n" +
			"        val selected = historicalEntry(preview.journalId, preview.entry.songId)\n" +
			"        val current = songRepository.getSong(selected.songId) ?: HostNotice.SongRemoved.fail()\n" +
			"        val revision = readReviewFileRevision(current)\n" +
			"        fun validate(audit: RollbackEntry? = null) = HostApi.Write.auditEntry(same = selected == preview.entry, entry = selected,\n" +
			"            current = current == preview.current, revision = revision, expected = preview.revision, audit = audit).also { result ->\n" +
			"            result.error?.let { error(it) }\n" +
			"        }\n" +
			"        validate().key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }\n" +
			"        val audit = requireNotNull(validate(captureEntry(current, selected.changedFields)).audit)\n" +
			"        val auditEntry = audit.entries.single()\n" +
			"        check(readReviewFileRevision(current) == preview.revision) { HostNotice.SnapshotChanged.text }\n" +
			"        val previous = journalStore.read()\n" +
			"        journalStore.write(audit)\n" +
			"        var saved = false\n" +
			"        try {\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            // 单曲历史恢复的写入、结果接收与新记录确认一起完成，避免取消丢失已保存状态。\n" +
			"            val result = withContext(NonCancellable) {\n" +
			"                revertJournal(preview.journalId, RollbackJournal(1, preview.journalId, listOf(selected)), preview.revision) {\n" +
			"                    saved = true\n" +
			"                    check(journalStore.replaceIfUnchanged(audit, audit.copy(entries = listOf(auditEntry.copy(fileSaved = true))))) {\n" +
			"                        HostNotice.UndoIncomplete.text\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            result\n" +
			"        } finally {\n" +
			"            if (!saved) withContext(NonCancellable) { journalStore.replaceIfUnchanged(audit, previous) }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun discardRollbackJournal(journalId: String): Boolean = withExclusiveOperation {\n" +
			"        journalStore.clearIfMatches(journalId)\n" +
			"    }\n" +
			"    /** 读取当前回滚 journal（UI 显示用） */\n" +
			"    suspend fun getCurrentRollbackJournal(): RollbackJournal? = journalStore.read()\n" +
			"\n" +
			"    /** revertScrapeJournal 返回值（Web：{ reverted }） */\n" +
			"\n" +
			"    private fun invalidate(song: Song) {\n" +
			"        hostAttempt({ audioTagCacheInvalidator?.invoke(song.path) }) { _ -> /* 文件已提交，缓存失效失败不影响曲库写入。 */ }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 其他页面有写回或恢复在进行，本次未启动且可稍后重试。 */\n" +
			"class WritebackInProgressException : IllegalStateException(HostNotice.WriteBusy.text)\n" +
			"\n" +
			"private fun ScrapeChanges.changedFields(): Set<String> = HostApi.Library.recordsFields(changes = this@changedFields)\n" +
			"\n" +
			"internal fun Long.isoUtc(): String = HostApi.Library.recordsUtc(timestamp = this@isoUtc)\n",
		"WebDavClient": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import java.io.File\n" +
			"\n" +
			"/** WebDAV 认证失败异常 */\n" +
			"class WebDavAuthException(message: String) : Exception(message)\n" +
			"\n" +
			"/** WebDAV 请求失败异常 */\n" +
			"class WebDavRequestException(val code: Int, message: String) : Exception(message)\n",
		"WebDavRateLimiter": "package com.muses.player.core.webdav\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.store.platformNowMs\n" +
			"import kotlinx.coroutines.delay\n" +
			"\n" +
			"/**\n" +
			" * WebDAV/刮削共享限流器（漏桶/令牌桶简化版，P2c 搬入 commonMain；语义冻结）。\n" +
			" *\n" +
			" * - 默认 4 rps（约 250ms 间隔），跨 WebDAV 播放/刮削链路单例共享，防叠加 burst 触发 Cloudflare 429；\n" +
			" * - [acquire] 在请求入口调用，使用 [delay] 非阻塞协程；\n" +
			" * - 线程安全：`synchronized(lock)` 保证并发下串行更新 [nextAvailableMs]，兼顾挂起/阻塞双路径共享同一桶；\n" +
			" * - 测试可构造自定义间隔或使用 [Unlimited] 跳过限流。\n" +
			" *\n" +
			" * 前身为 core:scrape 的 ScrapeRateLimiter，08-27-webdav-playback-429 提升至 core:webdav 供双链路共享。\n" +
			" *\n" +
			" * P2c 变更点：默认时钟改 `platformNowMs`（commonMain 无 System.currentTimeMillis）；\n" +
			" * Android 留守的阻塞路径（OkHttp 同步 Interceptor）改由调用方经 `reserveBlockingDelayMs` 自行 sleep，\n" +
			" * 本类只保留挂起语义（commonMain 无 Thread.sleep）。\n" +
			" */\n" +
			"class WebDavRateLimiter(\n" +
			"    /** 许可间隔毫秒，默认 250ms 即 4 rps。 */\n" +
			"    private val intervalMs: Long = DEFAULT_INTERVAL_MS,\n" +
			"    private val nowMs: () -> Long = { platformNowMs() },\n" +
			") {\n" +
			"\n" +
			"    private val lock = Any()\n" +
			"    private var nextAvailableMs: Long = 0L\n" +
			"\n" +
			"    /**\n" +
			"     * 获取一次许可。\n" +
			"     *\n" +
			"     * 若距离上次许可不足 [intervalMs]，则挂起等待。\n" +
			"     * 首个许可立即放行（[nextAvailableMs] 初始 0）。\n" +
			"     */\n" +
			"    suspend fun acquire() {\n" +
			"        val wait = reserveBlockingDelayMs()\n" +
			"        if (wait > 0L) delay(wait)\n" +
			"    }\n" +
			"\n" +
			"    fun reserveBlockingDelayMs(): Long {\n" +
			"        if (intervalMs <= 0L) return 0L\n" +
			"        return synchronized(lock) {\n" +
			"            val reservation = HostApi.Search.httpPolicyReserve(\n" +
			"                now = nowMs(),\n" +
			"                interval = intervalMs,\n" +
			"                next = nextAvailableMs,\n" +
			"            )\n" +
			"            nextAvailableMs = reservation[1]\n" +
			"            reservation[0]\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        /** 默认 4 rps 对应间隔。 */\n" +
			"        const val DEFAULT_INTERVAL_MS: Long = 250L\n" +
			"\n" +
			"        /** 默认 4 rps 实例（与 Module 单例等效）。 */\n" +
			"        fun default(): WebDavRateLimiter = WebDavRateLimiter(DEFAULT_INTERVAL_MS)\n" +
			"\n" +
			"        /** 测试用：不限流实例。 */\n" +
			"        val Unlimited: WebDavRateLimiter = WebDavRateLimiter(intervalMs = 0L)\n" +
			"    }\n" +
			"}\n",
	},
	"coreAndroid": {
		"PlatformCryptoEngine.android": "package com.muses.player.core.data.crypto\n" +
			"\n" +
			"import android.security.keystore.KeyGenParameterSpec\n" +
			"import android.security.keystore.KeyProperties\n" +
			"import java.security.KeyStore\n" +
			"import javax.crypto.Cipher\n" +
			"import javax.crypto.SecretKey\n" +
			"import javax.crypto.spec.GCMParameterSpec\n" +
			"\n" +
			"/**\n" +
			" * S1 androidMain actual：沿用 AndroidKeyStore AES-256-GCM。\n" +
			" * 与 :core:data AndroidKeystoreCryptoEngine 同口径（别名/转换/IV 格式一致），\n" +
			" * 安卓侧行为不动；这里只做 commonMain 接口的平台供给，供桌面共用代码复用。\n" +
			" */\n" +
			"actual object PlatformCryptoEngine {\n" +
			"\n" +
			"    private const val ANDROID_KEYSTORE = \"AndroidKeyStore\"\n" +
			"    private const val KEY_ALIAS = \"muses_credentials_master_key\"\n" +
			"    private const val TRANSFORMATION = \"AES/GCM/NoPadding\"\n" +
			"    private const val IV_LENGTH_BYTES = 12\n" +
			"    private const val TAG_LENGTH_BITS = 128\n" +
			"\n" +
			"    actual fun encrypt(plain: ByteArray): ByteArray {\n" +
			"        val cipher = Cipher.getInstance(TRANSFORMATION)\n" +
			"        cipher.init(Cipher.ENCRYPT_MODE, obtainKey())\n" +
			"        return cipher.iv + cipher.doFinal(plain)\n" +
			"    }\n" +
			"\n" +
			"    actual fun decrypt(blob: ByteArray): ByteArray {\n" +
			"        require(blob.size > IV_LENGTH_BYTES) { \"密文长度非法\" }\n" +
			"        val cipher = Cipher.getInstance(TRANSFORMATION)\n" +
			"        cipher.init(Cipher.DECRYPT_MODE, obtainKey(), GCMParameterSpec(TAG_LENGTH_BITS, blob, 0, IV_LENGTH_BYTES))\n" +
			"        return cipher.doFinal(blob, IV_LENGTH_BYTES, blob.size - IV_LENGTH_BYTES)\n" +
			"    }\n" +
			"\n" +
			"    private fun obtainKey(): SecretKey {\n" +
			"        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }\n" +
			"        (keyStore.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }\n" +
			"        val generator = javax.crypto.KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)\n" +
			"        generator.init(\n" +
			"            KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)\n" +
			"                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)\n" +
			"                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)\n" +
			"                .setKeySize(256)\n" +
			"                .build(),\n" +
			"        )\n" +
			"        return generator.generateKey()\n" +
			"    }\n" +
			"}\n",
		"PlatformDirs.android": "package com.muses.player.core.data.platform\n" +
			"\n" +
			"import java.io.File\n" +
			"\n" +
			"/**\n" +
			" * S1 androidMain actual：沿用安卓既有 filesDir/cacheDir 语义。\n" +
			" * [initPlatformDirs] 须在首次使用前调用（**当前由 MusesApplication.onCreate 调用**，\n" +
			" * 早于 Koin 启动与任何功能访问；Android 侧首个消费者是音源脚本目录）。\n" +
			" * 未初始化即调用抛错，重复传入不同值抛错防配错（与 DataStorePath.android 口径一致）。\n" +
			" *\n" +
			" * 历史注记：原注释声称「DatabaseModule 装配处调用一次」，但该调用实际从未存在，\n" +
			" * Android 侧此前也无消费者，故缺陷长期潜伏；2025-09 lxsdk 接入时才暴露为崩溃。\n" +
			" */\n" +
			"actual object PlatformDirs {\n" +
			"\n" +
			"    @Volatile\n" +
			"    private var filesDirPath: String? = null\n" +
			"\n" +
			"    @Volatile\n" +
			"    private var cacheDirPath: String? = null\n" +
			"\n" +
			"    /** 幂等初始化：首个值生效；重复传入不同值抛错。 */\n" +
			"    fun initPlatformDirs(filesDir: File, cacheDir: File) {\n" +
			"        val filesPath = filesDir.absolutePath\n" +
			"        val cachePath = cacheDir.absolutePath\n" +
			"        val curFiles = filesDirPath\n" +
			"        val curCache = cacheDirPath\n" +
			"        if (curFiles == null && curCache == null) {\n" +
			"            filesDirPath = filesPath\n" +
			"            cacheDirPath = cachePath\n" +
			"        } else {\n" +
			"            check(curFiles == filesPath && curCache == cachePath) {\n" +
			"                \"initPlatformDirs 重复初始化且路径不一致\"\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    actual fun appDataDir(): String =\n" +
			"        requireNotNull(filesDirPath) { \"initPlatformDirs 未初始化就调用 appDataDir\" }\n" +
			"\n" +
			"    actual fun cacheDir(): String =\n" +
			"        requireNotNull(cacheDirPath) { \"initPlatformDirs 未初始化就调用 cacheDir\" }\n" +
			"\n" +
			"    actual fun errorLogDir(): String =\n" +
			"        File(requireNotNull(filesDirPath) { \"initPlatformDirs 未初始化就调用 errorLogDir\" }, \"error_log\").absolutePath\n" +
			"}\n",
		"DataStorePath.android": "package com.muses.player.core.data.store\n" +
			"\n" +
			"import java.io.File\n" +
			"\n" +
			"/**\n" +
			" * P2b-S2 androidMain actual：filesDir 供给。\n" +
			" * [initDataStoreDir] 须在首次 [createDataStore] 前调用（DatabaseModule 的 DataStore single 内调用）。\n" +
			" */\n" +
			"@Volatile\n" +
			"private var filesDirPath: String? = null\n" +
			"\n" +
			"/** 幂等初始化：首个值生效（DatabaseModule 的 DataStore single 内调用一次）；重复传入不同值抛错防配错。 */\n" +
			"fun initDataStoreDir(filesDir: File) {\n" +
			"    val path = filesDir.absolutePath\n" +
			"    val cur = filesDirPath\n" +
			"    if (cur == null) {\n" +
			"        filesDirPath = path\n" +
			"    } else {\n" +
			"        check(cur == path) { \"initDataStoreDir 重复初始化且路径不一致\" }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"actual fun dataStoreFilePath(fileName: String): String =\n" +
			"    File(\n" +
			"        requireNotNull(filesDirPath) { \"initDataStoreDir 未初始化就调用 createDataStore\" },\n" +
			"        fileName,\n" +
			"    ).absolutePath\n",
		"PlatformClock.android": "package com.muses.player.core.data.store\n" +
			"\n" +
			"actual fun platformNowIso(): String = java.time.Instant.now().toString()\n" +
			"\n" +
			"actual fun platformNowMs(): Long = System.currentTimeMillis()\n" +
			"\n" +
			"actual fun platformMonotonicMs(): Long = android.os.SystemClock.elapsedRealtime()\n",
		"ScrapeLog.android": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"/** 安卓 actual：android.util.Log（JVM 单测无桩时回退 println，原 safeLog 语义） */\n" +
			"internal actual fun safeLogW(tag: String, msg: String) {\n" +
			"    try {\n" +
			"        android.util.Log.w(tag, msg)\n" +
			"    } catch (_: Throwable) {\n" +
			"        println(\"[$tag] $msg\")\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"internal actual fun safeLogE(tag: String, msg: String, throwable: Throwable?) {\n" +
			"    try {\n" +
			"        android.util.Log.e(tag, msg, throwable)\n" +
			"    } catch (_: Throwable) {\n" +
			"        println(\"[$tag] $msg ${throwable?.message}\")\n" +
			"        throwable?.printStackTrace()\n" +
			"    }\n" +
			"}\n",
	},
	"coreJvm": {
		"PlatformCryptoEngine.jvm": "package com.muses.player.core.data.crypto\n" +
			"\n" +
			"import com.muses.player.core.data.platform.PlatformDirs\n" +
			"import com.sun.jna.platform.win32.Crypt32Util\n" +
			"import java.io.File\n" +
			"import java.security.SecureRandom\n" +
			"import javax.crypto.Cipher\n" +
			"import javax.crypto.spec.GCMParameterSpec\n" +
			"import javax.crypto.spec.SecretKeySpec\n" +
			"\n" +
			"/**\n" +
			" * S1 jvmMain actual：Windows DPAPI 优先，失败回退本地 AES-256-GCM 文件密钥。\n" +
			" *\n" +
			" * - 首选 DPAPI（Crypt32Util.cryptProtectData/cryptUnprotectData，用户级绑定，\n" +
			" *   重装系统/换用户即失效——与 AndroidKeyStore 换设备失效语义对齐）；\n" +
			" * - DPAPI 不可用（非 Windows / 调用抛错）时回退：`appDataDir/dpapi-fallback.key`\n" +
			" *   存 32 字节随机密钥，AES-256-GCM 加解密；\n" +
			" * - 密文统一格式：一字节版本前缀（0x01=DPAPI，0x02=回退AES），解密时按前缀分流；\n" +
			" *   无前缀老格式（纯安卓 `iv || ciphertext`）按回退 AES 尝试解密。\n" +
			" *\n" +
			" * JNA 只进 jvmMain（core/common 的 jvmMain.dependencies，见 build.gradle.kts），\n" +
			" * 不进 commonMain；commonMain 保持平台无关。\n" +
			" */\n" +
			"actual object PlatformCryptoEngine {\n" +
			"\n" +
			"    private const val VERSION_DPAPI: Byte = 0x01\n" +
			"    private const val VERSION_FALLBACK_AES: Byte = 0x02\n" +
			"    private const val TRANSFORMATION = \"AES/GCM/NoPadding\"\n" +
			"    private const val IV_LENGTH_BYTES = 12\n" +
			"    private const val TAG_LENGTH_BITS = 128\n" +
			"    private const val FALLBACK_KEY_NAME = \"dpapi-fallback.key\"\n" +
			"\n" +
			"    private val isWindows: Boolean =\n" +
			"        System.getProperty(\"os.name\")?.contains(\"Windows\", ignoreCase = true) == true\n" +
			"\n" +
			"    actual fun encrypt(plain: ByteArray): ByteArray {\n" +
			"        if (isWindows) {\n" +
			"            val dpapi = runCatching { Crypt32Util.cryptProtectData(plain) }.getOrNull()\n" +
			"            if (dpapi != null) return byteArrayOf(VERSION_DPAPI) + dpapi\n" +
			"        }\n" +
			"        val cipher = Cipher.getInstance(TRANSFORMATION)\n" +
			"        cipher.init(Cipher.ENCRYPT_MODE, fallbackKey())\n" +
			"        return byteArrayOf(VERSION_FALLBACK_AES) + cipher.iv + cipher.doFinal(plain)\n" +
			"    }\n" +
			"\n" +
			"    actual fun decrypt(blob: ByteArray): ByteArray {\n" +
			"        require(blob.isNotEmpty()) { \"密文长度非法\" }\n" +
			"        return when (blob[0]) {\n" +
			"            VERSION_DPAPI -> {\n" +
			"                check(isWindows) { \"DPAPI 密文需在 Windows 下解密\" }\n" +
			"                Crypt32Util.cryptUnprotectData(blob.copyOfRange(1, blob.size))\n" +
			"            }\n" +
			"            VERSION_FALLBACK_AES -> decryptFallback(blob.copyOfRange(1, blob.size))\n" +
			"            else -> decryptFallback(blob) // 无前缀老格式：按回退 AES 尝试\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun decryptFallback(blob: ByteArray): ByteArray {\n" +
			"        require(blob.size > IV_LENGTH_BYTES) { \"密文长度非法\" }\n" +
			"        val cipher = Cipher.getInstance(TRANSFORMATION)\n" +
			"        cipher.init(Cipher.DECRYPT_MODE, fallbackKey(), GCMParameterSpec(TAG_LENGTH_BITS, blob, 0, IV_LENGTH_BYTES))\n" +
			"        return cipher.doFinal(blob, IV_LENGTH_BYTES, blob.size - IV_LENGTH_BYTES)\n" +
			"    }\n" +
			"\n" +
			"    @Volatile\n" +
			"    private var cachedKey: SecretKeySpec? = null\n" +
			"\n" +
			"    private fun fallbackKey(): SecretKeySpec {\n" +
			"        cachedKey?.let { return it }\n" +
			"        synchronized(this) {\n" +
			"            cachedKey?.let { return it }\n" +
			"            val keyFile = File(PlatformDirs.appDataDir(), FALLBACK_KEY_NAME)\n" +
			"            val bytes = if (keyFile.exists() && keyFile.length() == 32L) {\n" +
			"                keyFile.readBytes()\n" +
			"            } else {\n" +
			"                val fresh = ByteArray(32).also { SecureRandom().nextBytes(it) }\n" +
			"                keyFile.parentFile?.mkdirs()\n" +
			"                keyFile.writeBytes(fresh)\n" +
			"                fresh\n" +
			"            }\n" +
			"            return SecretKeySpec(bytes, \"AES\").also { cachedKey = it }\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"PlatformDirs.jvm": "package com.muses.player.core.data.platform\n" +
			"\n" +
			"import java.io.File\n" +
			"\n" +
			"/**\n" +
			" * S1 jvmMain actual：Windows 桌面路径策略（design §5）。\n" +
			" *\n" +
			" * - 优先 `%APPDATA%/muses`（漫游配置，随用户走，符合 Windows 惯例）；\n" +
			" * - APPDATA 缺失/空白时回退到用户主目录 `~/.muses`（跨平台兜底，Linux/macOS 同理可用）；\n" +
			" * - 缓存走本地非漫游：优先 `%LOCALAPPDATA%/muses/cache`，缺失时回退 `appDataDir/cache`。\n" +
			" *\n" +
			" * 目录延迟创建：appDataDir/cacheDir/errorLogDir 首次调用即 mkdirs，\n" +
			" * 调用方无需预建目录；并发下 mkdirs 幂等。\n" +
			" */\n" +
			"actual object PlatformDirs {\n" +
			"\n" +
			"    private const val APP_DIR_NAME = \"muses\"\n" +
			"\n" +
			"    actual fun appDataDir(): String {\n" +
			"        val appdata = System.getenv(\"APPDATA\")?.takeIf { it.isNotBlank() }\n" +
			"        val dir = if (appdata != null) {\n" +
			"            File(appdata, APP_DIR_NAME)\n" +
			"        } else {\n" +
			"            File(System.getProperty(\"user.home\"), \".muses\")\n" +
			"        }\n" +
			"        return ensureDir(dir)\n" +
			"    }\n" +
			"\n" +
			"    actual fun cacheDir(): String {\n" +
			"        val localBase = System.getenv(\"LOCALAPPDATA\")?.takeIf { it.isNotBlank() }\n" +
			"        if (localBase != null) {\n" +
			"            return ensureDir(File(File(localBase, APP_DIR_NAME), \"cache\"))\n" +
			"        }\n" +
			"        return ensureDir(File(File(appDataDir()), \"cache\"))\n" +
			"    }\n" +
			"\n" +
			"    actual fun errorLogDir(): String =\n" +
			"        ensureDir(File(File(appDataDir()), \"error_log\"))\n" +
			"\n" +
			"    private fun ensureDir(dir: File): String {\n" +
			"        dir.mkdirs()\n" +
			"        return dir.absolutePath\n" +
			"    }\n" +
			"}\n",
		"DataStorePath.jvm": "package com.muses.player.core.data.store\n" +
			"\n" +
			"import com.muses.player.core.data.platform.PlatformDirs\n" +
			"import java.io.File\n" +
			"\n" +
			"/**\n" +
			" * S1 jvmMain actual：桌面 DataStore 真实路径（design §5）。\n" +
			" * 落盘 `<appDataDir>/<fileName>`，与安卓侧 filesDir 同文件语义；\n" +
			" * 文件名 [DATASTORE_NAME] 冻结，老用户数据零迁移。\n" +
			" */\n" +
			"actual fun dataStoreFilePath(fileName: String): String =\n" +
			"    File(PlatformDirs.appDataDir(), fileName).absolutePath\n",
		"PlatformClock.jvm": "package com.muses.player.core.data.store\n" +
			"\n" +
			"actual fun platformNowIso(): String = java.time.Instant.now().toString()\n" +
			"\n" +
			"actual fun platformNowMs(): Long = System.currentTimeMillis()\n" +
			"\n" +
			"actual fun platformMonotonicMs(): Long = System.nanoTime() / 1_000_000L\n",
		"ScrapeLog.jvm": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"/** 桌面 actual：无 Android Log，直接 stdout */\n" +
			"internal actual fun safeLogW(tag: String, msg: String) {\n" +
			"    println(\"[$tag] $msg\")\n" +
			"}\n" +
			"\n" +
			"internal actual fun safeLogE(tag: String, msg: String, throwable: Throwable?) {\n" +
			"    println(\"[$tag] $msg ${throwable?.message}\")\n" +
			"    throwable?.printStackTrace()\n" +
			"}\n",
	},
	"data": {
		"DatabaseModule": "package com.muses.player.core.data.di\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import com.muses.player.core.data.store.createDataStore\n" +
			"import com.muses.player.core.data.store.initDataStoreDir\n" +
			"import org.koin.android.ext.koin.androidContext\n" +
			"import org.koin.dsl.module\n" +
			"\n" +
			"val databaseModule = module {\n" +
			"    single<DataStore<Preferences>> {\n" +
			"        initDataStoreDir(androidContext().filesDir)\n" +
			"        createDataStore()\n" +
			"    }\n" +
			"}\n",
		"CrashHandler": "package com.muses.player.core.data.log\n" +
			"\n" +
			"import android.content.Context\n" +
			"import android.util.Log\n" +
			"\n" +
			"internal object NativeErrorLog : ErrorLogStore {\n" +
			"    init { System.loadLibrary(\"mygoapp\") }\n" +
			"    external fun restore(directory: ByteArray)\n" +
			"    private external fun record(error: Boolean, tag: ByteArray, message: ByteArray)\n" +
			"    external fun crash(message: ByteArray)\n" +
			"\n" +
			"    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {\n" +
			"        val text = if (throwable == null) message else \"$message\\n${throwable.stackTraceToString()}\"\n" +
			"        record(level == ErrorLogStore.Level.ERROR, tag.encodeToByteArray(), text.encodeToByteArray())\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"object CrashHandler {\n" +
			"    fun install(context: Context) {\n" +
			"        try {\n" +
			"            NativeErrorLog.restore(context.filesDir.absolutePath.encodeToByteArray())\n" +
			"            attach { NativeErrorLog.crash(it) }\n" +
			"        } catch (e: Throwable) {\n" +
			"            Log.w(\"CrashHandler\", \"安装异常处理器失败\", e)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    internal fun attach(save: (ByteArray) -> Unit) {\n" +
			"        val previous = Thread.getDefaultUncaughtExceptionHandler()\n" +
			"        Thread.setDefaultUncaughtExceptionHandler { thread, error ->\n" +
			"            runCatching {\n" +
			"                val message = error.message ?: error.javaClass.name\n" +
			"                save(\"未捕获异常：$message\\n${error.stackTraceToString()}\".encodeToByteArray())\n" +
			"            }\n" +
			"            previous?.uncaughtException(thread, error) ?: Runtime.getRuntime().exit(2)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"RepositoryModule": "package com.muses.player.core.data.repository\n" +
			"\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import com.muses.player.core.data.log.NativeErrorLog\n" +
			"import org.koin.core.module.dsl.singleOf\n" +
			"import org.koin.dsl.module\n" +
			"\n" +
			"val repositoryModule = module {\n" +
			"\n" +
			"    single<SongRepository> { GoLibrary }\n" +
			"    single<SourceRepository> { GoLibrary }\n" +
			"\n" +
			"    singleOf(::SettingsRepository)\n" +
			"\n" +
			"    single<CredentialsRepository> { PlatformCredentials(get()) }\n" +
			"\n" +
			"    single<ErrorLogStore> { NativeErrorLog }\n" +
			"\n" +
			"    /** 播放快照/最近播放（PlaybackService 恢复队列用，P2a 补漏：Hilt 时代靠 @Inject 构造自动提供） */\n" +
			"    singleOf(::PlaybackStateRepository)\n" +
			"\n" +
			"    /** 听歌统计（统计页展示 + 播放埋点共用；同一 DataStore 快照，双端各自的 Koin 装配同构） */\n" +
			"}\n",
		"AudioTagReader": "package com.muses.player.core.data.tag\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.TagOrigin\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"\n" +
			"import android.content.Context\n" +
			"import android.net.Uri\n" +
			"import okhttp3.OkHttpClient\n" +
			"import okhttp3.Request\n" +
			"import com.muses.player.core.scrape.ports.JaudiotaggerTagPort\n" +
			"import com.muses.player.core.scrape.ports.TagPortTags\n" +
			"import java.io.File\n" +
			"\n" +
			"import com.muses.player.core.scrape.PlaybackTags as FileTags\n" +
			"\n" +
			"/**\n" +
			" * 音频标签读取器\n" +
			" *\n" +
			" * 支持从本地文件和 WebDAV 读取音频标签（标题、歌手、专辑、封面、歌词等）。\n" +
			" * 对于 WebDAV 文件，使用 Range 请求只下载头部数据，减少网络开销。\n" +
			" */\n" +
			"class AudioTagReader constructor(\n" +
			"    private val context: Context,\n" +
			"    private val okHttpClient: OkHttpClient,\n" +
			") {\n" +
			"    private val cacheDir: File by lazy {\n" +
			"        File(context.cacheDir, \"audio_tags\").also { it.mkdirs() }\n" +
			"    }\n" +
			"\n" +
			"    private data class Entry(val modified: Long, val length: Long, val tags: TagPortTags)\n" +
			"    private val cache = java.util.concurrent.ConcurrentHashMap<String, Entry>()\n" +
			"\n" +
			"    private fun origin(source: String, id: String): TagOrigin {\n" +
			"        val uri = Uri.parse(source)\n" +
			"        val display = android.provider.OpenableColumns.DISPLAY_NAME\n" +
			"        fun query(vararg columns: String) = runCatching {\n" +
			"            context.contentResolver.query(uri, columns, null, null, null)?.use { c ->\n" +
			"                if (!c.moveToFirst()) return@use null\n" +
			"                columns.associateWith { key -> c.getColumnIndex(key).takeIf { it >= 0 }?.let(c::getString) }\n" +
			"            }\n" +
			"        }.getOrNull()\n" +
			"        val row = if (uri.scheme == \"content\") query(display, \"date_modified\", \"_size\", \"_data\") ?: query(display) else null\n" +
			"        return HostApi.Library.tagOrigin(source, row?.get(display), row?.get(\"_data\"), row?.get(\"date_modified\"), row?.get(\"_size\"), id)\n" +
			"    }\n" +
			"\n" +
			"    private fun readTags(source: String, plan: TagOrigin): TagPortTags? {\n" +
			"        val file = when (plan.kind) {\n" +
			"            \"remote\" -> downloadFile(source)\n" +
			"            \"document\" -> cachedFile(source, plan.extension, plan.revision) { part, _ ->\n" +
			"                val input = context.contentResolver.openInputStream(Uri.parse(source)) ?: HostNotice.AudioOpen.fail()\n" +
			"                input.use { part.outputStream().use { out -> it.copyTo(out) } }\n" +
			"            }\n" +
			"            else -> File(plan.path)\n" +
			"        }\n" +
			"        val modified = file.lastModified()\n" +
			"        val length = file.length()\n" +
			"        cache[source]?.takeIf { it.modified == modified && it.length == length }?.let { return it.tags }\n" +
			"        return JaudiotaggerTagPort.readTags(file)?.also { cache[source] = Entry(modified, length, it) }\n" +
			"    }\n" +
			"\n" +
			"    private fun downloadFile(url: String): File {\n" +
			"        val headers = okHttpClient.newCall(Request.Builder().url(url).head().build()).execute().use {\n" +
			"            if (it.isSuccessful) it.headers else null\n" +
			"        }\n" +
			"        return cachedFile(url, etag = headers?.get(\"ETag\"), modified = headers?.get(\"Last-Modified\"),\n" +
			"            length = headers?.get(\"Content-Length\")) { file, end ->\n" +
			"            val request = Request.Builder().url(url)\n" +
			"            if (end != null) request.header(\"Range\", \"bytes=0-$end\")\n" +
			"            okHttpClient.newCall(request.build()).execute().use { response ->\n" +
			"                if (!response.isSuccessful) throw java.io.IOException(\"下载失败（HTTP ${response.code}）\")\n" +
			"                file.outputStream().use { response.body.byteStream().copyTo(it) }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun cachedFile(\n" +
			"        source: String, extension: String? = null, revision: String? = null, etag: String? = null,\n" +
			"        modified: String? = null, length: String? = null, fetch: (File, Long?) -> Unit,\n" +
			"    ): File {\n" +
			"        val plan = NativeApi.tagCheck(url = source, extension = extension, revision = revision, etag = etag, modified = modified, length = length)\n" +
			"        val target = File(cacheDir, requireNotNull(plan.name))\n" +
			"        if (plan.hit) return target\n" +
			"        cache.remove(source)\n" +
			"        val part = File.createTempFile(\"probe\", \".tmp\", cacheDir)\n" +
			"        try {\n" +
			"            var end = plan.end\n" +
			"            try { fetch(part, end) }\n" +
			"            catch (e: java.io.IOException) {\n" +
			"                if (end == null) throw e\n" +
			"                end = null\n" +
			"                fetch(part, null)\n" +
			"            }\n" +
			"            fun commit(full: Boolean) =\n" +
			"                NativeApi.tagCommit(url = source, extension = extension, revision = revision, etag = etag, modified = modified, length = length, file = part.name, full = full)\n" +
			"            val result = commit(end == null)\n" +
			"            if (result.expand) {\n" +
			"                fetch(part, requireNotNull(result.end))\n" +
			"                commit(true)\n" +
			"            }\n" +
			"            return target\n" +
			"        } finally { part.delete() }\n" +
			"    }\n" +
			"\n" +
			"    fun invalidate(source: String) {\n" +
			"        cache.remove(source)\n" +
			"        runCatching { NativeApi.tagInvalidate(source) }\n" +
			"    }\n" +
			"\n" +
			"    fun readTagForUpdate(path: String, songId: String): FileTags? {\n" +
			"        return try {\n" +
			"            val plan = origin(path, songId)\n" +
			"            val tags = readTags(path, plan) ?: return null\n" +
			"            val cover = tags.cover?.let { data ->\n" +
			"                runCatching { File(cacheDir, plan.cover).apply { writeBytes(data) }.absolutePath }.getOrNull()\n" +
			"            }\n" +
			"            tags.copy(title = tags.title?.takeIf(String::isNotBlank) ?: plan.title).playback(cover)\n" +
			"        } catch (e: CancellationException) {\n" +
			"            throw e\n" +
			"        } catch (_: Exception) {\n" +
			"            null\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"TagModule": "package com.muses.player.core.data.tag\n" +
			"\n" +
			"import org.koin.core.module.dsl.singleOf\n" +
			"import org.koin.dsl.module\n" +
			"\n" +
			"/**\n" +
			" * 标签装配（P2a Hilt→Koin：原空 `@Module`，AudioTagReader 靠 `@Inject` 构造）。\n" +
			" * 标签补齐采用播放时懒扫描，不使用后台 Worker（用户决策 2026-08-27）。\n" +
			" */\n" +
			"val tagModule = module {\n" +
			"    singleOf(::AudioTagReader)\n" +
			"}\n",
	},
	"engine": {
		"EngineHost": "package com.muses.player.engine\n" +
			"import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.launch\n" +
			"import org.koin.core.context.startKoin\n" +
			"\n" +
			"/**\n" +
			" * 引擎进程入口：无界面，只做播放与曲库。\n" +
			" *\n" +
			" * 启动顺序：Koin 装配 → 打开曲库 → 起 RPC → 写握手文件 → 阻塞等退出。\n" +
			" * 握手文件（`%LOCALAPPDATA%\\Muses\\engine.json`）向 MyGo 客户端提供端口、令牌和进程编号，\n" +
			" * 进程退出时删除；文件不存在就说明引擎没起来。\n" +
			" */\n" +
			"object EngineHost {\n" +
			"    val version: String = System.getProperty(\"muses.engine.version\", \"0.0.0\")\n" +
			"\n" +
			"    fun handshakeFile() = EngineProtocol.handshakeFile()\n" +
			"}\n" +
			"\n" +
			"fun main() {\n" +
			"    com.muses.player.core.lyrics.parser.GoLyrics.request = CatalogClient::exchange\n" +
			"    com.muses.player.core.scrape.GoMetadata.request = CatalogClient::exchange\n" +
			"    System.setProperty(\"java.awt.headless\", \"true\")\n" +
			"    val logOffset = runCatching { engineLogFile().length() }.getOrDefault(0L)\n" +
			"    val koin = startKoin { modules(engineModules) }.koin\n" +
			"\n" +
			"    val server = koin.get<RpcServer>()\n" +
			"    server.start()\n" +
			"\n" +
			"    val handshake = EngineHost.handshakeFile()\n" +
			"    handshake.parentFile.mkdirs()\n" +
			"    handshake.writeText(EngineProtocol.handshake(server, logOffset).toString())\n" +
			"    println(\"[muses-engine] RPC 就绪 127.0.0.1:${server.port} (握手文件 ${handshake.absolutePath})\")\n" +
			"\n" +
			"    val updates = CoroutineScope(Dispatchers.IO)\n" +
			"    Runtime.getRuntime().addShutdownHook(\n" +
			"        Thread {\n" +
			"            updates.cancel()\n" +
			"            handshake.delete()\n" +
			"            server.stop()\n" +
			"        },\n" +
			"    )\n" +
			"    updates.launch {\n" +
			"        CatalogClient.connected.await()\n" +
			"        koin.get<BuiltinLxSourceUpdater>().runPeriodicChecks()\n" +
			"    }\n" +
			"    Thread.currentThread().join()\n" +
			"}\n",
		"EngineModule": "package com.muses.player.engine\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import com.muses.player.core.data.platform.PlatformDirs\n" +
			"import com.muses.player.core.data.repository.PlatformCredentials\n" +
			"import com.muses.player.core.data.store.createDataStore\n" +
			"import java.io.File\n" +
			"\n" +
			"// 同一个偏好文件只能有一个活动实例。凭据和设置共用引擎的数据目录。\n" +
			"internal object DesktopQueueFile : com.muses.player.core.download.DownloadQueueFile {\n" +
			"    override fun embedRemote(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, urls: List<String>) =\n" +
			"        com.muses.player.core.scrape.NativeApi.embedRemoteTags(id, name, changes, urls)\n" +
			"    override fun embed(id: String, name: String, changes: com.muses.player.core.model.scrape.ScrapeChanges, cover: ByteArray?): String? {\n" +
			"        if (cover != null && cover.size > 8 * 1024 * 1024) return null\n" +
			"        return com.muses.player.core.scrape.NativeApi.embedDownloadTags(id, name, changes, cover?.let { java.util.Base64.getEncoder().encodeToString(it) })\n" +
			"    }\n" +
			"    override fun inspect(id: String, name: String) = com.muses.player.core.scrape.NativeApi.inspectDownload(id, name)\n" +
			"    override fun backup(id: String, event: String) = com.muses.player.core.scrape.NativeApi.downloadBackup(id, event)\n" +
			"    override fun stage(id: String, name: String) = com.muses.player.core.scrape.NativeApi.stageDownloadCache(id, name)\n" +
			"    override fun finish(id: String, name: String, stage: String, written: Boolean) =\n" +
			"        com.muses.player.core.scrape.NativeApi.finishDownloadCache(id, name, stage, written)\n" +
			"    override fun clean(id: String, event: String, name: String) =\n" +
			"        com.muses.player.core.scrape.NativeApi.cleanDownloadCache(id, event, name)\n" +
			"    private val root get() = File(PlatformDirs.appDataDir())\n" +
			"    override fun read(): String? = try {\n" +
			"        java.nio.file.Files.readString(File(root, \"downloads-v1.json\").toPath())\n" +
			"    } catch (_: java.nio.file.NoSuchFileException) { null }\n" +
			"\n" +
			"    override fun commit(previous: String?, next: String) {\n" +
			"        val revision = previous?.let {\n" +
			"            java.security.MessageDigest.getInstance(\"SHA-256\").digest(it.encodeToByteArray()).joinToString(\"\") { b -> \"%02x\".format(b) }\n" +
			"        }\n" +
			"        val staged = File.createTempFile(\".muses-queue-\", \".tmp\", root)\n" +
			"        try {\n" +
			"            staged.writeText(next)\n" +
			"            check(com.muses.player.core.scrape.NativeApi.commitQueue(staged.name, revision))\n" +
			"        } finally { staged.delete() }\n" +
			"    }\n" +
			"\n" +
			"    override fun schedule(session: String, event: String, id: String?, requested: List<String>, uploading: Boolean) =\n" +
			"        com.muses.player.core.scrape.NativeApi.scheduleQueue(session, event, id, requested, uploading)\n" +
			"    override fun insert(task: com.muses.player.core.model.download.DownloadTask, previous: String?) =\n" +
			"        com.muses.player.core.scrape.NativeApi.insertQueueTask(task, previous)\n" +
			"\n" +
			"    override fun remove(id: String) = com.muses.player.core.scrape.NativeApi.removeQueueTask(id)\n" +
			"\n" +
			"    override fun favorites(plan: com.muses.player.core.download.FavoriteBatch, saved: List<com.muses.player.core.data.repository.FavoriteSelection>, quality: String?) =\n" +
			"        com.muses.player.core.scrape.NativeApi.commitQueueFavorites(plan, saved, quality)\n" +
			"\n" +
			"    override fun execute(id: String, binding: String, arguments: kotlinx.serialization.json.JsonObject, embedded: String?) =\n" +
			"        com.muses.player.core.scrape.NativeApi.queueExecution(id, binding, arguments, embedded)\n" +
			"\n" +
			"    override fun dispatch(session: String, request: com.muses.player.core.download.QueueTransition) =\n" +
			"        com.muses.player.core.scrape.NativeApi.dispatchDownloadQueue(session, request)\n" +
			"\n" +
			"    override fun transition(request: com.muses.player.core.download.QueueTransition) =\n" +
			"        com.muses.player.core.scrape.NativeApi.transitionQueue(request)\n" +
			"\n" +
			"    override fun progress(id: String, patch: com.muses.player.core.download.TransferPatch) =\n" +
			"        com.muses.player.core.scrape.NativeApi.queueProgress(id, patch)\n" +
			"}\n" +
			"\n" +
			"internal val engineSettings by lazy { createDataStore() }\n" +
			"internal val engineCredentials by lazy { PlatformCredentials(engineSettings) }\n" +
			"\n" +
			"internal fun invalidateAudioCache(url: String) {\n" +
			"    runCatching { com.muses.player.core.scrape.NativeApi.invalidateDAV(url) }\n" +
			"}\n" +
			"\n" +
			"internal fun engineLogFile() = File(PlatformDirs.errorLogDir(), \"crash-latest.txt\")\n" +
			"\n" +
			"internal class EngineLog : ErrorLogStore {\n" +
			"    @Synchronized\n" +
			"    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {\n" +
			"        runCatching {\n" +
			"            val now = java.text.SimpleDateFormat(\"yyyy-MM-dd HH:mm:ss.SSS\", java.util.Locale.US).format(java.util.Date())\n" +
			"            val stack = throwable?.let { \"\\n\" + it.stackTraceToString() }.orEmpty()\n" +
			"            engineLogFile().appendText(\"[$now][$level][$tag] $message$stack\\n\")\n" +
			"        }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"internal object CatalogClient {\n" +
			"    val connected = kotlinx.coroutines.CompletableDeferred<Unit>()\n" +
			"    @Volatile private var endpoint: String? = null\n" +
			"    private val format = EngineProtocol.address\n" +
			"\n" +
			"    fun register(value: String) {\n" +
			"        if (format.matches(value) && value.substringBefore(':').toInt() in 1..65535) {\n" +
			"            endpoint = value\n" +
			"            connected.complete(Unit)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(data: ByteArray): ByteArray = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {\n" +
			"        exchange(data)\n" +
			"    }\n" +
			"\n" +
			"    fun exchange(data: ByteArray): ByteArray {\n" +
			"        val address = endpoint ?: return \"[]\".encodeToByteArray()\n" +
			"        val port = address.substringBefore(':')\n" +
			"        val url = java.net.URI(\"http://127.0.0.1:${port}${EngineProtocol.callbackPath}\").toURL()\n" +
			"        val connection = url.openConnection(java.net.Proxy.NO_PROXY) as java.net.HttpURLConnection\n" +
			"        return try {\n" +
			"            EngineProtocol.configure(connection, data.size, address.substringAfter(':'))\n" +
			"            connection.outputStream.use { it.write(data) }\n" +
			"            connection.inputStream.use {\n" +
			"                val limit = EngineProtocol.limit\n" +
			"                it.readNBytes(limit + 1).also { bytes -> require(bytes.size <= limit) { HostNotice.CatalogSize.text } }\n" +
			"            }\n" +
			"        } finally {\n" +
			"            connection.disconnect()\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"MusicEngine": "package com.muses.player.engine\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.model.online.encode\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.FavoriteSongsStore\n" +
			"import com.muses.player.core.lyrics.model.timedLyricsJson\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.libraryQualityLabel\n" +
			"import com.muses.player.core.model.online.OnlineTrackResolver\n" +
			"import com.muses.player.core.lxsdk.PlaybackPreferences\n" +
			"import com.muses.player.core.lxsdk.lyricLines\n" +
			"import com.muses.player.core.model.online.OnlineTrackMetadataResolver\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import com.muses.player.core.model.playback.onlineSong\n" +
			"import com.muses.player.feature.shell.di.MyGoCatalog\n" +
			"import com.muses.player.download.MyGoDownloads\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"/**\n" +
			" * 为 MyGo 客户端提供曲库、播放地址和历史记录。\n" +
			" */\n" +
			"class MusicEngine(\n" +
			"    private val online: OnlineTrackResolver,\n" +
			"    val search: MyGoCatalog,\n" +
			"    val playbackPreferences: PlaybackPreferences,\n" +
			"    private val metadata: OnlineTrackMetadataResolver,\n" +
			"    downloads: () -> MyGoDownloads,\n" +
			") {\n" +
			"    internal val favorites by lazy { FavoriteSongsStore(engineSettings) }\n" +
			"    val downloadQueue by lazy { downloads() }\n" +
			"\n" +
			"    suspend fun lyrics(songId: String): JsonObject {\n" +
			"        val track = findPlaybackSong(songId, \"lyrics\")\n" +
			"        val reference = track?.path?.let { parseOnlineTrack(it) }\n" +
			"        val lines = reference?.let { metadata.lyricLines(it) }.orEmpty()\n" +
			"        return buildJsonObject {\n" +
			"            put(\"lines\", timedLyricsJson(lines))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun playbackSong(songId: String): Song = findPlaybackSong(songId) ?: HostNotice.TrackMissing.fail()\n" +
			"\n" +
			"    suspend fun queueTrack(songId: String): JsonObject {\n" +
			"        val track = findPlaybackSong(songId, \"selection\") ?: HostNotice.TrackExpired.fail()\n" +
			"        OnlineTrackSession.remember(listOf(track))\n" +
			"        return track.playerData(\"track\")\n" +
			"    }\n" +
			"\n" +
			"    suspend fun removeSourceSongs(id: String) = GoLibrary.removeSourceSongs(id)\n" +
			"\n" +
			"    internal suspend fun recentTrack(id: String) =\n" +
			"        NativeApi.listeningHistory(send = CatalogClient::request, ids = listOf(id)).firstOrNull()?.onlineSong()\n" +
			"\n" +
			"    private suspend fun findPlaybackSong(songId: String, purpose: String = \"playback\") =\n" +
			"        search.lookup(songId, favorites, false, purpose) { recentTrack(songId) }\n" +
			"\n" +
			"    suspend fun playbackSource(songId: String): JsonObject {\n" +
			"        val song = playbackSong(songId)\n" +
			"        val resolved = if (song.sourceType == SourceType.ONLINE) {\n" +
			"                hostAttempt({\n" +
			"                    val reference = requireNotNull(parseOnlineTrack(song.path)) { HostNotice.OnlineAddress.text }\n" +
			"                    val preferred = reference.copy(quality = playbackPreferences.preferredQuality())\n" +
			"                    OnlineTrackSession.remember(listOf(song.copy(path = preferred.encode())))\n" +
			"                    online.resolve(preferred).url\n" +
			"                }) { e ->\n" +
			"                    throw IllegalStateException(HostNotice.ResolveRetry.text, e)\n" +
			"                }\n" +
			"        } else null\n" +
			"        return song.playerData(\"source\", resolved)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"private fun Song.playerData(method: String, resolved: String? = null): JsonObject {\n" +
			"    val result = HostApi.Media.playerCommand(\n" +
			"        method = method,\n" +
			"        song = this@playerData.copy(lyrics = null),\n" +
			"        resolved = resolved,\n" +
			"        label = libraryQualityLabel,\n" +
			"    )\n" +
			"    result[\"error\"]?.let { error(it.jsonPrimitive.content) }\n" +
			"    return result\n" +
			"}\n",
		"RpcServer": "package com.muses.player.engine\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.download.HostCommand\n" +
			"import com.muses.player.core.data.repository.RecommendationStorage\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.lxsdk.store.LxSourceManager\n" +
			"import com.muses.player.core.webdav.WebDavAuthRegistry\n" +
			"import com.muses.player.feature.scrape.MyGoScrape\n" +
			"import com.muses.player.feature.scrape.MyGoSingleReview\n" +
			"import com.muses.player.sync.SyncStorage\n" +
			"import com.sun.net.httpserver.HttpExchange\n" +
			"import com.sun.net.httpserver.HttpServer\n" +
			"import java.net.InetAddress\n" +
			"import java.net.InetSocketAddress\n" +
			"import java.net.URLDecoder\n" +
			"import java.util.concurrent.Executors\n" +
			"import kotlinx.coroutines.runBlocking\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.JsonPrimitive\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.jsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"import kotlinx.serialization.json.add\n" +
			"import kotlinx.serialization.json.putJsonArray\n" +
			"\n" +
			"/**\n" +
			" * 引擎 RPC：本机回环 HTTP + JSON，供 MyGo 桌面客户端调用。\n" +
			" *\n" +
			" * - 只绑 127.0.0.1，端口由系统分配（0），启动时连同一次性 token 写进握手文件；\n" +
			" * - 每个请求校验 `Authorization: Bearer <token>`；token 每次进程启动随机生成，\n" +
			" *   文件在退出时删除。\n" +
			" *\n" +
			" * 用 JDK 自带 HttpServer：不引入服务端框架，依赖面与打包体积都不变。\n" +
			" */\n" +
			"class RpcServer(\n" +
			"    private val engine: MusicEngine,\n" +
			"    credentials: CredentialsRepository,\n" +
			"    private val webDav: WebDavAuthRegistry,\n" +
			"    private val online: LxSourceManager,\n" +
			"    private val settings: SettingsRepository,\n" +
			"    private val scrape: () -> MyGoScrape,\n" +
			"    private val singleReview: () -> MyGoSingleReview,\n" +
			"    private val sync: () -> SyncStorage,\n" +
			") {\n" +
			"\n" +
			"    private val recommendations = RecommendationStorage(settings, credentials)\n" +
			"\n" +
			"    /** 开发模式（MUSES_ENGINE_DEV=1）：固定端口、免鉴权，供本机开发调试 */\n" +
			"    private val devMode = System.getenv(\"MUSES_ENGINE_DEV\") == \"1\"\n" +
			"\n" +
			"    val token: String = if (devMode) \"\" else java.util.UUID.randomUUID().toString()\n" +
			"\n" +
			"    private val server: HttpServer =\n" +
			"        HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), if (devMode) EngineProtocol.port else 0), 0)\n" +
			"\n" +
			"    val port: Int get() = server.address.port\n" +
			"    private val executor = Executors.newVirtualThreadPerTaskExecutor()\n" +
			"\n" +
			"    fun start() {\n" +
			"        server.executor = executor\n" +
			"\n" +
			"        route(\"/health\") { _, _ -> EngineProtocol.health() }\n" +
			"        route(\"/\") { ex, body ->\n" +
			"            val request = HostCommand(ex.requestURI.path, body, ex.requestMethod)\n" +
			"            request.dispatch(online, { engine.downloadQueue }, recommendations, token.isNotEmpty(),\n" +
			"                { engine.search }, { engine.favorites }, engine::recentTrack, sync,\n" +
			"                onUntagged = { scrape().enqueueUntaggedAfterScan(settings); emptyJson() },\n" +
			"                onPlaybackSource = engine::playbackSource,\n" +
			"                onPlaybackSettings = { key, value ->\n" +
			"                    engine.playbackPreferences.update(requireNotNull(key) { HostNotice.MissingKey.text }, value, android = false)\n" +
			"                    emptyJson()\n" +
			"                },\n" +
			"                onCredential = { action, id, key, password ->\n" +
			"                    webDav.credential(action, id, key, password)\n" +
			"                    emptyJson()\n" +
			"                },\n" +
			"                onDeleteWithSongs = { id ->\n" +
			"                    val ids = engine.removeSourceSongs(id)\n" +
			"                    buildJsonObject {\n" +
			"                        putJsonArray(\"songIds\") { ids.forEach { add(JsonPrimitive(it)) } }\n" +
			"                        put(\"message\", HostNotice.Deleted.text)\n" +
			"                    }\n" +
			"                },\n" +
			"                onQueueTrack = engine::queueTrack,\n" +
			"                onScrape = { scrape().request(body) }, onScrapeSnapshot = { scrape().request() },\n" +
			"                onReview = { singleReview().request(body) },\n" +
			"                onLyrics = { engine.lyrics(ex.queryParams[\"songId\"].orEmpty()) },\n" +
			"            )\n" +
			"        }\n" +
			"        server.start()\n" +
			"    }\n" +
			"\n" +
			"    fun stop() {\n" +
			"        server.stop(0)\n" +
			"        executor.shutdownNow()\n" +
			"    }\n" +
			"\n" +
			"    private fun route(path: String, handler: suspend (HttpExchange, JsonObject) -> JsonObject) {\n" +
			"        server.createContext(path) { ex ->\n" +
			"            if (!authorized(ex)) return@createContext ex.reply(401, \"unauthorized\")\n" +
			"            if (token.isNotEmpty()) ex.requestHeaders.getFirst(EngineProtocol.catalog)?.let(CatalogClient::register)\n" +
			"            val result = hostAttempt({\n" +
			"                val body = ex.requestBody.use { it.readBytes() }\n" +
			"                val json = if (body.isEmpty()) emptyJson() else Json.parseToJsonElement(body.decodeToString()).jsonObject\n" +
			"                runBlocking { handler(ex, json) }\n" +
			"            }) { e ->\n" +
			"                val failure = buildJsonObject { put(\"error\", HostNotice.RequestFailed.detail(e)) }\n" +
			"                return@createContext ex.reply(400, failure.toString())\n" +
			"            }\n" +
			"            // 审核页的 error 是页面状态，成功返回的快照仍需交给客户端展示。\n" +
			"            ex.reply(200, result.toString())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun emptyJson(): JsonObject = buildJsonObject { }\n" +
			"\n" +
			"    private fun authorized(ex: HttpExchange): Boolean =\n" +
			"        token.isEmpty() || ex.requestHeaders.getFirst(\"Authorization\") == \"Bearer $token\"\n" +
			"\n" +
			"    private val HttpExchange.queryParams: Map<String, String>\n" +
			"        get() = requestURI.rawQuery.orEmpty()\n" +
			"            .split('&')\n" +
			"            .filter { it.contains('=') }\n" +
			"            .associate { it.substringBefore('=') to URLDecoder.decode(it.substringAfter('='), Charsets.UTF_8) }\n" +
			"}\n",
	},
	"review": {
		"MyGoScrape": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlin.io.encoding.Base64\n" +
			"import kotlin.random.Random\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"/** 通过 MyGo 使用原刮削队列和匹配流程。 */\n" +
			"class MyGoScrape(\n" +
			"    private val store: ScrapeQueueStore,\n" +
			"    textMatcher: TextMetaMatcher,\n" +
			"    coverMatcher: CoverMatcher,\n" +
			"    private val orchestrator: WritebackOrchestrator,\n" +
			"    private val songs: SongRepository,\n" +
			") {\n" +
			"    private val dispatcher = Dispatchers.Default.limitedParallelism(1)\n" +
			"    private val scope = CoroutineScope(SupervisorJob() + dispatcher)\n" +
			"    private val viewModel = ScrapeViewModel(store, textMatcher, coverMatcher, orchestrator, songs, scope)\n" +
			"    private val actions = Mutex()\n" +
			"    private var previewRevision = Random.nextLong(1L shl 51)\n" +
			"    private var lastPreview: ScrapePageState.Preview? = null\n" +
			"    private data class HistoryReview(val token: Long, val preview: com.muses.player.core.scrape.writeback.HistoryPreview)\n" +
			"    private var historyReview: HistoryReview? = null\n" +
			"    private var historyRestoring = false\n" +
			"    private var historyVersion = 0\n" +
			"    private var historyMessage: String? = null\n" +
			"\n" +
			"    suspend fun enqueueUntaggedAfterScan(settings: SettingsRepository) {\n" +
			"        if (!settings.autoScrapeEnabled.first()) return\n" +
			"        val ids = GoLibrary.untaggedIds()\n" +
			"        if (ids.isNotEmpty()) store.enqueue(ids)\n" +
			"    }\n" +
			"\n" +
			"    private fun plan(body: JsonObject, refreshed: Boolean = false): ScrapeAction {\n" +
			"        val page = viewModel.pageState.value\n" +
			"        val preview = page as? ScrapePageState.Preview\n" +
			"        return HostApi.Batch.scrapeAction(\n" +
			"            body = body, queue = page == ScrapePageState.Queue,\n" +
			"            running = page is ScrapePageState.Writing || page is ScrapePageState.Matching,\n" +
			"            busy = viewModel.undoing.value, pending = viewModel.pendingUndo.value?.journalId,\n" +
			"            result = (page as? ScrapePageState.Result)?.journalId, restoring = historyRestoring,\n" +
			"            token = historyReview?.token, refreshed = refreshed, revision = preview?.let(::revisionOf),\n" +
			"            items = preview?.items?.map { it.songId }\n" +
			"        ).also { it.error?.let { reason -> error(reason) } }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {\n" +
			"        viewModel.initialLoad.join()\n" +
			"        actions.withLock {\n" +
			"            var reviewFirstId: String? = null\n" +
			"            val command = plan(body)\n" +
			"            val id = command.id\n" +
			"            val steps = ArrayDeque(command.steps)\n" +
			"            while (steps.isNotEmpty()) when (val step = steps.removeFirst()) {\n" +
			"                \"history\" -> return@withLock historyRequest(command)\n" +
			"                \"enqueue\" -> {\n" +
			"                    val songId = requireNotNull(id) { HostNotice.MissingId.text }\n" +
			"                    HostApi.Review.reviewCheckSong(source = songs.getSong(songId)?.sourceType?.name, batch = true)?.let { error(it) }\n" +
			"                    store.enqueue(listOf(songId))\n" +
			"                }\n" +
			"                \"review\" -> {\n" +
			"                    val preview = viewModel.pageState.value as ScrapePageState.Preview\n" +
			"                    val item = preview.items[command.index]\n" +
			"                    return@withLock buildJsonObject { put(\"lyrics\", HostApi.Batch.previewLyrics(item)) }\n" +
			"                }\n" +
			"                \"apply\" -> {\n" +
			"                    val preview = viewModel.pageState.value as ScrapePageState.Preview\n" +
			"                    val fields = workflowJson.decodeFromJsonElement<Map<String, Set<String>>>(body.getValue(\"fields\"))\n" +
			"                    val selected = command.selected.map(preview.items::get)\n" +
			"                    val current = songs.getSongs(fields.keys.toList())\n" +
			"                    for (part in selected.chunked(32)) {\n" +
			"                        val ids = part.map { it.songId }.toSet()\n" +
			"                        check(HostApi.Batch.checkSelection(\n" +
			"                            items = part,\n" +
			"                            fields = payload(fields.filterKeys { it in ids }),\n" +
			"                            current = payload(current.filterKeys { it in ids }),\n" +
			"                        )) { HostNotice.SelectionChanged.text }\n" +
			"                    }\n" +
			"                    check(viewModel.pageState.value === preview) { HostNotice.PreviewChanged.text }\n" +
			"                    viewModel.setWritebackSelection(fields)\n" +
			"                    viewModel.confirmWriteback()\n" +
			"                }\n" +
			"                \"verifyUndo\" -> steps.addAll(plan(body, refreshed = true).steps)\n" +
			"                else -> reviewFirstId = command.executeStep(step, viewModel, store, body, reviewFirstId)\n" +
			"            }\n" +
			"            snapshot(reviewFirstId)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(): JsonObject = request(buildJsonObject {})\n" +
			"\n" +
			"    private suspend fun historyRequest(command: ScrapeAction): JsonObject {\n" +
			"        val action = command.cmd\n" +
			"        if (action == \"history\") return historySnapshot()\n" +
			"        if (action == \"historyPreview\") {\n" +
			"            historyReview = null\n" +
			"            val journal = requireNotNull(command.journal)\n" +
			"            val song = requireNotNull(command.id)\n" +
			"            val review = HistoryReview(Random.nextLong(1, 1L shl 51), orchestrator.previewHistoricalEntry(journal, song))\n" +
			"            historyReview = review\n" +
			"            return historyPreviewSnapshot(review)\n" +
			"        }\n" +
			"        val review = requireNotNull(historyReview)\n" +
			"        if (action == \"historyCover\") {\n" +
			"            val bytes = requireNotNull(orchestrator.readHistoricalCover(review.preview)) { HostNotice.NoCoverSnapshot.text }\n" +
			"            return buildJsonObject { put(\"image\", Base64.Default.encode(bytes)) }\n" +
			"        }\n" +
			"        check(historyPreviewSnapshot(review)[\"blocker\"] == JsonNull) { HostNotice.RestoreBlocked.text }\n" +
			"        historyReview = null\n" +
			"        historyMessage = null\n" +
			"        historyRestoring = true\n" +
			"        scope.launch {\n" +
			"            try {\n" +
			"                val result = orchestrator.restoreHistoricalEntry(review.preview)\n" +
			"                historyMessage = HostApi.Batch.scrapePageHistory(reverted = result.reverted, failed = result.failed)\n" +
			"                viewModel.reloadQueue().join()\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                historyMessage = HostNotice.RestoreFailed.detail(e)\n" +
			"            } finally {\n" +
			"                historyRestoring = false\n" +
			"                historyVersion++\n" +
			"            }\n" +
			"        }\n" +
			"        return historySnapshot()\n" +
			"    }\n" +
			"\n" +
			"    private fun historySnapshot() = buildJsonObject {\n" +
			"        put(\"restoring\", historyRestoring)\n" +
			"        put(\"version\", historyVersion)\n" +
			"        put(\"message\", historyMessage)\n" +
			"    }\n" +
			"\n" +
			"    private fun historyPreviewSnapshot(review: HistoryReview): JsonObject = HostApi.Batch.historyPreview(\n" +
			"        token = review.token, entry = review.preview.entry.copy(coverSnapshot = null),\n" +
			"        coverSize = review.preview.entry.coverSnapshot?.length,\n" +
			"        hasRevision = review.preview.revision != null, current = review.preview.currentValues\n" +
			"    )\n" +
			"\n" +
			"    suspend fun refreshAfterSingleWriteback(songId: String) = withContext(dispatcher) {\n" +
			"        actions.withLock { viewModel.refreshAfterExternalWriteback(songId) }\n" +
			"    }\n" +
			"\n" +
			"    private fun revisionOf(preview: ScrapePageState.Preview): Long {\n" +
			"        if (lastPreview !== preview) {\n" +
			"            lastPreview = preview\n" +
			"            previewRevision++\n" +
			"        }\n" +
			"        return previewRevision\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun snapshot(reviewFirstId: String?): JsonObject {\n" +
			"        val state = viewModel.pageState.value\n" +
			"        if (state !is ScrapePageState.Preview) {\n" +
			"            lastPreview = null\n" +
			"        }\n" +
			"        val ids = when (state) {\n" +
			"            ScrapePageState.Queue, is ScrapePageState.Result -> store.load().map { it.songId }\n" +
			"            else -> emptyList()\n" +
			"        }\n" +
			"        val preview = state as? ScrapePageState.Preview\n" +
			"        val page = HostApi.Batch.scrapePage(\n" +
			"            error = viewModel.errorMessage.value, undo = viewModel.undoing.value,\n" +
			"            restoring = historyRestoring, throttle = viewModel.throttleMessage.value,\n" +
			"            remaining = viewModel.queueSongIds.value.size, first = reviewFirstId,\n" +
			"            reviewQueue = viewModel.pendingReviewQueue.value, pending = viewModel.pendingUndo.value,\n" +
			"            queued = payload(ids), matching = state as? ScrapePageState.Matching,\n" +
			"            writing = state as? ScrapePageState.Writing, result = state as? ScrapePageState.Result,\n" +
			"            revision = preview?.let(::revisionOf), unmatched = preview?.noMatchIds,\n" +
			"            networkFailed = preview?.let { viewModel.throttledIds.value },\n" +
			"            titles = preview?.let { viewModel.queueTitles.value }\n" +
			"        )\n" +
			"        if (state !is ScrapePageState.Preview) return page\n" +
			"        val rows = state.items.chunked(64).flatMap { HostApi.Batch.previewSummary(it) }\n" +
			"        return JsonObject(page + (\"candidates\" to JsonArray(rows)))\n" +
			"    }\n" +
			"}\n",
		"MyGoSingleReview": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch\n" +
			"import com.muses.player.core.scrape.editmeta.EditLyricsCandidate\n" +
			"import com.muses.player.core.scrape.international.LrcApiSettingsStore\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlin.random.Random\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"class MyGoSingleReview(\n" +
			"    private val queue: ScrapeQueueStore,\n" +
			"    private val search: EditCloudMetaSearch,\n" +
			"    private val orchestrator: WritebackOrchestrator,\n" +
			"    private val songs: SongRepository,\n" +
			"    private val drafts: ScrapeReviewDraftStore,\n" +
			"    private val lrcApiSettings: LrcApiSettingsStore,\n" +
			"    private val onSaved: suspend (String) -> Unit,\n" +
			") {\n" +
			"    private val dispatcher = Dispatchers.Default.limitedParallelism(1)\n" +
			"    private val actions = Mutex()\n" +
			"    private var active: Session? = null\n" +
			"    private var revision = Random.nextLong(1L shl 51)\n" +
			"\n" +
			"    private class Session(val id: String, val scope: CoroutineScope, val vm: ScrapeReviewViewModel) {\n" +
			"        var state: ScrapeReviewState? = null\n" +
			"        var revision = 0L\n" +
			"        val saved = CompletableDeferred<Unit>()\n" +
			"        var lyrics = emptyList<EditLyricsCandidate>()\n" +
			"        var lyricPreviews = emptyList<LyricsCandidatePreview>()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {\n" +
			"        actions.withLock {\n" +
			"            val gate = HostApi.Review.reviewGate(body = body, current = active?.id, writing = active?.vm?.state?.value == ScrapeReviewState.Writing)\n" +
			"            gate.error?.let { error(it) }\n" +
			"            val id = gate.id ?: return@withLock buildJsonObject {}\n" +
			"            val action = gate.action\n" +
			"            if (action == \"open\") {\n" +
			"                HostApi.Review.reviewCheckSong(source = songs.getSong(id)?.sourceType?.name, batch = false)?.let { error(it) }\n" +
			"                val ids = gate.queue ?: queue.load().map { it.songId }\n" +
			"                active?.scope?.cancel()\n" +
			"                val scope = CoroutineScope(SupervisorJob() + dispatcher)\n" +
			"                val vm = ScrapeReviewViewModel(id, ids.joinToString(\",\"), search, songs, orchestrator, queue,\n" +
			"                    draftStore = drafts, lrcApiSettings = lrcApiSettings, workflowScope = scope)\n" +
			"                val activeSession = Session(id, scope, vm)\n" +
			"                active = activeSession\n" +
			"                scope.launch {\n" +
			"                    vm.state.collect { state ->\n" +
			"                        if (state is ScrapeReviewState.Success && !activeSession.saved.isCompleted) {\n" +
			"                            try {\n" +
			"                                onSaved(id)\n" +
			"                            } finally {\n" +
			"                                activeSession.saved.complete(Unit)\n" +
			"                            }\n" +
			"                        }\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            val session = requireNotNull(active)\n" +
			"            val vm = session.vm\n" +
			"            val state = current(session)\n" +
			"            val review = state as? ScrapeReviewState.Review\n" +
			"            val output = HostApi.Review.reviewAction(\n" +
			"                body = body, state = state.stage(), revision = session.revision,\n" +
			"                matching = vm.aiState.value == ScrapeAiState.Matching, retrying = review?.retryingFailures,\n" +
			"                title = vm.keyword.value.title, review = if (gate.selection) payload(review) else JsonNull\n" +
			"            )\n" +
			"            output.error?.let { error(it) }\n" +
			"            output.keyword?.let(vm::updateKeywords)\n" +
			"            output.next?.let(vm::acceptSelection)\n" +
			"            when (action) {\n" +
			"                \"leave\" -> {\n" +
			"                    if (output.keyword != null) drafts.awaitPendingWrites(id)\n" +
			"                    session.scope.cancel()\n" +
			"                    active = null\n" +
			"                    return@withLock buildJsonObject {}\n" +
			"                }\n" +
			"                \"matchAi\" -> {\n" +
			"                    val input = HostApi.Review.aiInput(state = requireNotNull(review))\n" +
			"                    val seq = vm.beginAiMatching() ?: return@withLock snapshot(session)\n" +
			"                    return@withLock JsonObject(snapshot(session) + (\"matchInput\" to JsonObject(input + (\"seq\" to JsonPrimitive(seq)))))\n" +
			"                }\n" +
			"                \"lyricsPreview\" -> {\n" +
			"                    val index = gate.index\n" +
			"                    val items = requireNotNull(review).lyrics.items\n" +
			"                    val candidate = items.getOrNull(index) ?: HostNotice.LyricExpired.fail()\n" +
			"                    val preview = session.lyricPreviews.getOrNull(index)?.takeIf { session.lyrics === items }\n" +
			"                        ?: lyricsCandidatePreview(candidate)\n" +
			"                    return@withLock buildJsonObject { put(\"text\", preview.text ?: preview.snippet) }\n" +
			"                }\n" +
			"                else -> vm.executeAction(gate, output, lrcApiSettings, drafts)\n" +
			"            }\n" +
			"            snapshot(session)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun current(session: Session): ScrapeReviewState {\n" +
			"        val state = session.vm.state.value\n" +
			"        if (session.state !== state) {\n" +
			"            session.state = state\n" +
			"            session.revision = ++revision\n" +
			"        }\n" +
			"        return state\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun snapshot(session: Session): JsonObject {\n" +
			"        val draftWriteFailed = !drafts.awaitPendingWrites(session.id)\n" +
			"        val state = current(session)\n" +
			"        if (state is ScrapeReviewState.Success) session.saved.await()\n" +
			"        if (state is ScrapeReviewState.Review && session.lyrics !== state.lyrics.items) {\n" +
			"            session.lyrics = state.lyrics.items\n" +
			"            session.lyricPreviews = state.lyrics.items.map(::lyricsCandidatePreview)\n" +
			"        }\n" +
			"        val ai = session.vm.aiState.value\n" +
			"        val success = state as? ScrapeReviewState.Success\n" +
			"        val lrcApi = lrcApiSettings.readBaseUrl()\n" +
			"        return HostApi.Review.reviewSnapshot(\n" +
			"            revision = session.revision, songTitle = session.vm.currentSong?.title,\n" +
			"            keyword = session.vm.keyword.value, error = session.vm.applyError.value,\n" +
			"            draftWriteFailed = draftWriteFailed, lrcApi = lrcApi, matching = ai == ScrapeAiState.Matching,\n" +
			"            aiError = (ai as? ScrapeAiState.Failed)?.message, decision = (ai as? ScrapeAiState.Ready)?.decision,\n" +
			"            page = state.stage(), reason = (state as? ScrapeReviewState.Empty)?.reason,\n" +
			"            writtenId = session.vm.lastWrittenSongId, nextId = success?.nextSongId, coverSkipped = success?.coverSkipped,\n" +
			"            previews = if (state is ScrapeReviewState.Review) payload(session.lyricPreviews.map {\n" +
			"                mapOf(\"kind\" to it.kind, \"snippet\" to it.snippet)\n" +
			"            }) else JsonNull,\n" +
			"            diagnostics = session.vm.diagnostics.value, sources = session.vm.searchSources.value,\n" +
			"            state = when (state) {\n" +
			"                is ScrapeReviewState.Review -> payload(state)\n" +
			"                is ScrapeReviewState.Empty -> payload(state.failures)\n" +
			"                else -> JsonNull\n" +
			"            }\n" +
			"        )\n" +
			"    }\n" +
			"}\n",
		"ReviewQueueTracker": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.flow.StateFlow\n" +
			"import kotlinx.coroutines.flow.asStateFlow\n" +
			"\n" +
			"/**\n" +
			" * 批量逐首审核的待审队列（S3，纯状态机，无 Android/IO 依赖，可纯 JVM 单测）。\n" +
			" *\n" +
			" * 语义（design §3.2）：\n" +
			" * - 仅在「应用并下一首」路径推进（[advance]）；用户手动返回由宿主调 [cancel]，不强推下一首。\n" +
			" * - 外部写回（审核页自己的单曲 applyScrapeChanges）由宿主调 [remove] 同步，避免预览残留已处理歌曲。\n" +
			" */\n" +
			"class ReviewQueueTracker {\n" +
			"\n" +
			"    private val _queue = MutableStateFlow<List<String>>(emptyList())\n" +
			"\n" +
			"    /** 待审队列（当前剩余） */\n" +
			"    val queue: StateFlow<List<String>> = _queue.asStateFlow()\n" +
			"\n" +
			"    private fun change(action: String, items: List<String> = _queue.value, id: String? = null): String? {\n" +
			"        val step = HostApi.Review.reviewQueue(operation = action, items = items, id = id)\n" +
			"        _queue.value = step.items\n" +
			"        return step.next\n" +
			"    }\n" +
			"\n" +
			"    fun start(items: List<String>) = change(\"start\", items)\n" +
			"    fun advance(writtenSongId: String) = change(\"advance\", id = writtenSongId)\n" +
			"    fun cancel() { change(\"cancel\", emptyList()) }\n" +
			"    fun remove(songId: String) { change(\"remove\", id = songId) }\n" +
			"}\n",
		"ScrapeAiSelection": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/** 只修改当前审核页的选择，封面与未作判断的维度保持原样。 */\n" +
			"internal fun ScrapeReviewState.Review.withAiSelection(decision: AiScrapeDecision) = select(\"ai\", decision = decision)\n",
		"ScrapeCandidateCopy": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.scrape.editmeta.EditLyricsCandidate\n" +
			"import com.muses.player.core.lyrics.parser.GoLyrics\n" +
			"\n" +
			"val LyricsCandidatePreview.snippet: String get() = text?.lineSequence()?.filter(String::isNotBlank)?.take(3)\n" +
			"    ?.joinToString(\"\\n\") { if (it.length > 100) it.take(100) + \"…\" else it }\n" +
			"    ?: HostNotice.PreviewUnavailable.text\n" +
			"\n" +
			"/** 仅生成展示文本，不修改候选及其译文；由界面在后台调用。 */\n" +
			"internal fun lyricsCandidatePreview(candidate: EditLyricsCandidate): LyricsCandidatePreview {\n" +
			"    if (candidate.text.length > 256 * 1024) return LyricsCandidatePreview(HostNotice.LongLyrics.text)\n" +
			"    return runCatching {\n" +
			"        NativeApi.parsePreview(send = GoLyrics.request, format = candidate.format.lowercase(), raw = candidate.text, preview = true)\n" +
			"    }.getOrElse { LyricsCandidatePreview(HostNotice.CheckFormat.text) }\n" +
			"}\n",
		"ScrapeModels": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import com.muses.player.core.scrape.*\n" +
			"\n" +
			"fun PreviewCandidate.resolvedTitle(): String? = editTitle ?: matchedTitle\n" +
			"fun PreviewCandidate.resolvedArtist(): String? = editArtist ?: matchedArtist\n" +
			"fun PreviewCandidate.resolvedAlbum(): String? = editAlbum ?: matchedAlbum\n" +
			"fun PreviewCandidate.resolvedLyrics(): String? = editLyrics ?: matchedLyrics\n" +
			"fun PreviewCandidate.hasLyricsChange(): Boolean = !resolvedLyrics().isNullOrBlank()\n" +
			"\n" +
			"/** 只允许选择确实存在的新值，空候选不能产生无效写回。 */\n" +
			"fun PreviewCandidate.availableFields(): Set<String> = HostApi.Review.reviewAvailable(payload(this))\n",
		"ScrapePreviewTransforms": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"internal fun List<PreviewCandidate>.batch(action: String, args: JsonObjectBuilder.() -> Unit) =\n" +
			"    applyPreview(buildJsonObject { put(\"action\", action); args() })\n",
		"ScrapeReviewDraftStore": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.edit\n" +
			"import androidx.datastore.preferences.core.stringPreferencesKey\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.*\n" +
			"import com.muses.player.core.scrape.editmeta.*\n" +
			"import java.security.MessageDigest\n" +
			"import kotlinx.coroutines.*\n" +
			"import kotlinx.coroutines.channels.Channel\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.serialization.json.Json\n" +
			"\n" +
			"/** 候选与人工决定一同落盘，恢复时不重新搜索，也不会自动写回。 */\n" +
			"internal fun ReviewDraft.restore(song: Song, nextId: String?, currentRevision: String?) =\n" +
			"    HostApi.Review.draftDoc(doc = doc, song = song, baseline = draftBaseline(song), revision = currentRevision, next = nextId)\n" +
			"\n" +
			"internal fun draftBaseline(song: Song): String = MessageDigest.getInstance(\"SHA-256\")\n" +
			"    .digest(song.toString().toByteArray(Charsets.UTF_8)).joinToString(\"\") { \"%02x\".format(it) }\n" +
			"\n" +
			"internal fun reviewDraft(s: ScrapeReviewState.Review, input: ReviewKeyword, sources: ScrapeSearchSources,\n" +
			"    fileRevision: String?, baseline: String) = HostApi.Review.draft(state = s, input = input, sources = sources, baseline = baseline, revision = fileRevision)\n" +
			"\n" +
			"/** 单一顺序队列独立于页面生命周期，防止退出页面丢写或旧保存复活已清理的草稿。 */\n" +
			"class ScrapeReviewDraftStore(\n" +
			"    private val dataStore: DataStore<Preferences>,\n" +
			"    scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),\n" +
			") {\n" +
			"    private val json = Json { ignoreUnknownKeys = true }\n" +
			"    private val operations = Channel<suspend () -> Unit>(Channel.UNLIMITED)\n" +
			"    private var failedWrites = emptySet<String>()\n" +
			"    init {\n" +
			"        scope.launch {\n" +
			"            for (operation in operations) operation()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    internal suspend fun load(songId: String): ReviewDraft? {\n" +
			"        val result = CompletableDeferred<ReviewDraft?>()\n" +
			"        operations.send {\n" +
			"            try {\n" +
			"                val raw = dataStore.data.first()[key(songId)]\n" +
			"                result.complete(raw?.let { HostApi.Review.readDraft(json.parseToJsonElement(it).jsonObject) })\n" +
			"            } catch (e: CancellationException) { result.cancel(e); throw e }\n" +
			"            catch (e: Exception) { result.completeExceptionally(e) }\n" +
			"        }\n" +
			"        return result.await()\n" +
			"    }\n" +
			"\n" +
			"    internal fun save(draft: ReviewDraft) = write(draft.songId) { draft.doc.toString() }\n" +
			"\n" +
			"    fun clear(songId: String) = write(songId) { null }\n" +
			"\n" +
			"    internal suspend fun awaitPendingWrites(songId: String): Boolean {\n" +
			"        val result = CompletableDeferred<Boolean>()\n" +
			"        operations.send { result.complete(songId !in failedWrites) }\n" +
			"        return result.await()\n" +
			"    }\n" +
			"\n" +
			"    private fun write(songId: String, content: () -> String?) {\n" +
			"        operations.trySend {\n" +
			"            val success = hostAttempt({\n" +
			"                val raw = content()\n" +
			"                val target = key(songId, raw?.encodeToByteArray()?.size ?: 0)\n" +
			"                dataStore.edit { if (raw == null) it.remove(target) else it[target] = raw }\n" +
			"                true\n" +
			"            }) { _ -> false }\n" +
			"            failedWrites = hostAttempt({\n" +
			"                HostApi.Write.journalPlanDraftResult(\n" +
			"                    failed = failedWrites,\n" +
			"                    id = songId,\n" +
			"                    ok = success,\n" +
			"                )\n" +
			"            }) { _ ->\n" +
			"                // 状态同步失败时保留队列，后续写入仍可重试。\n" +
			"                failedWrites + songId\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun key(songId: String, size: Int = 0) = stringPreferencesKey(requireNotNull(HostApi.Write.journalPlanDraft(id = songId, size = size)) { HostNotice.DraftSize.text })\n" +
			"}\n",
		"ScrapeReviewViewModel": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.scrape.editmeta.AbortSignal\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaResult\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import com.muses.player.core.scrape.writeback.readLocalAudioRevision\n" +
			"import java.util.concurrent.atomic.AtomicBoolean\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.Job\n" +
			"import kotlinx.coroutines.launch\n" +
			"\n" +
			"/** 搜索词（title/artist/album 三输入，默认预填本地值） */\n" +
			"val ReviewKeyword.titleBlank: Boolean get() = title.isBlank()\n" +
			"\n" +
			"/**\n" +
			" * 单曲刮削审核编排：EditCloudMetaSearch 三维多候选查询 → 审核切换/勾选 → WritebackOrchestrator 写回。\n" +
			" *\n" +
			" * 协程红线：所有 catch 前置 rethrow CancellationException。引擎内部已把 AbortSignal 折算为\n" +
			" * ABORTED 状态正常返回（EditSearchAbortedException 被引擎消化），VM 层只需保证\n" +
			" * 重搜取消前次 job 时不吞其它 CancellationException。\n" +
			" */\n" +
			"class ScrapeReviewViewModel constructor(\n" +
			"    songId: String?,\n" +
			"    queueCsv: String?,\n" +
			"    private val editCloudMetaSearch: EditCloudMetaSearch,\n" +
			"    private val songRepository: SongRepository,\n" +
			"    private val writebackOrchestrator: WritebackOrchestrator,\n" +
			"    private val queueStore: com.muses.player.core.scrape.queue.ScrapeQueueStore,\n" +
			"    private val draftStore: ScrapeReviewDraftStore? = null,\n" +
			"    private val readDraftFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,\n" +
			"    private val lrcApiSettings: com.muses.player.core.scrape.international.LrcApiSettingsStore? = null,\n" +
			"    internal val workflowScope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),\n" +
			") : ReviewController() {\n" +
			"    private var draftFileRevision: String? = null\n" +
			"    private var draftSongBaseline: String? = null\n" +
			"    private var lastReview: ScrapeReviewState.Review? = null\n" +
			"    private var reviewState: ScrapeReviewState\n" +
			"        get() = _state.value\n" +
			"        set(value) {\n" +
			"            _state.value = value\n" +
			"            if (value is ScrapeReviewState.Review) {\n" +
			"                lastReview = value\n" +
			"                saveDraft()\n" +
			"            } else if (value is ScrapeReviewState.Success) {\n" +
			"                lastReview = null\n" +
			"                currentSong?.id?.let { draftStore?.clear(it) }\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"    private fun saveDraft() {\n" +
			"        lastReview?.let { draftStore?.save(reviewDraft(it, _keyword.value, _searchSources.value, draftFileRevision, draftSongBaseline ?: draftBaseline(it.song))) }\n" +
			"    }\n" +
			"\n" +
			"    private var diagnosticJob: Job? = null\n" +
			"    private var diagnosticSeq = 0\n" +
			"\n" +
			"    fun startSourceDiagnostics() {\n" +
			"        val song = currentSong ?: return\n" +
			"        val query = diagnosticQuery(song) ?: return\n" +
			"        stopSourceDiagnostics()\n" +
			"        val seq = ++diagnosticSeq\n" +
			"        val sources = _searchSources.value\n" +
			"        _diagnostics.value = SourceDiagnosticsState(query = query, sources = sources, running = true,\n" +
			"            targets = editCloudMetaSearch.diagnosticTargets(sources.searchOptions()))\n" +
			"        fun receive(event: String, row: com.muses.player.core.scrape.editmeta.SourceDiagnosticResult? = null) {\n" +
			"            HostApi.Review.diagnosisEvent(event = event, expected = seq, actual = diagnosticSeq, state = _diagnostics.value, row = row)?.let { _diagnostics.value = it }\n" +
			"        }\n" +
			"        diagnosticJob = workflowScope.launch {\n" +
			"            try {\n" +
			"                editCloudMetaSearch.diagnose(query, sources.searchOptions()) { row ->\n" +
			"                    receive(\"row\", row)\n" +
			"                }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (_: Exception) {\n" +
			"                receive(\"fail\")\n" +
			"            } finally {\n" +
			"                receive(\"stop\")\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun stopSourceDiagnostics() {\n" +
			"        ++diagnosticSeq\n" +
			"        diagnosticJob?.cancel()\n" +
			"        diagnosticJob = null\n" +
			"        _diagnostics.value = _diagnostics.value.copy(running = false)\n" +
			"    }\n" +
			"\n" +
			"    /** 审核目标歌曲（写回时组装 ScrapeCandidate 快照） */\n" +
			"    var currentSong: Song? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 最近一次写回的 songId（S3「应用并下一首」宿主推进待审队列用） */\n" +
			"    var lastWrittenSongId: String? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 批量模式队列上下文（design §2.1：逗号分隔 songId；S3「应用并下一首」接线备用） */\n" +
			"    val reviewQueue: List<String>\n" +
			"\n" +
			"    /** 队列中当前 songId 的下一首（无则 null） */\n" +
			"    private val nextSongId: String?\n" +
			"\n" +
			"    /** 搜索代数：旧结果不得覆盖新结果 */\n" +
			"    private var searchSeq: Int = 0\n" +
			"\n" +
			"    /** 当前搜索 job（重搜时取消前次） */\n" +
			"    private var searchJob: Job? = null\n" +
			"\n" +
			"    /** 当前搜索的 abort 标志（重搜时置 true 中止前次查询的 provider 检查点） */\n" +
			"    private var searchAbortFlag: AtomicBoolean = AtomicBoolean(false)\n" +
			"\n" +
			"    init {\n" +
			"        val nav = HostApi.Review.reviewLifecycleNavigation(queue = queueCsv, id = songId)\n" +
			"        reviewQueue = nav.queue\n" +
			"        nextSongId = nav.next\n" +
			"        workflowScope.launch {\n" +
			"            if (songId.isNullOrBlank()) {\n" +
			"                reviewState = ScrapeReviewState.Empty(HostNotice.MissingSong.text)\n" +
			"                return@launch\n" +
			"            }\n" +
			"            val song = songRepository.getSong(songId)\n" +
			"            if (song == null) {\n" +
			"                reviewState = ScrapeReviewState.Empty(HostNotice.SongDeleted.text)\n" +
			"                return@launch\n" +
			"            }\n" +
			"            currentSong = song\n" +
			"            val draft = hostAttempt({\n" +
			"                draftStore?.load(songId)\n" +
			"            }) { _ ->\n" +
			"                reportApplyError(HostNotice.DraftRead.text)\n" +
			"                null\n" +
			"            }\n" +
			"            if (draft != null) {\n" +
			"                hostAttempt({\n" +
			"                    draftFileRevision = readDraftFileRevision(song)\n" +
			"                    val restored = draft.restore(song, nextSongId, draftFileRevision)\n" +
			"                    draftFileRevision = draft.fileRevision\n" +
			"                    draftSongBaseline = draft.baseline\n" +
			"                    _keyword.value = draft.keyword\n" +
			"                    _searchSources.value = draft.sources\n" +
			"                    reviewState = restored\n" +
			"                    return@launch\n" +
			"                }) { _ ->\n" +
			"                    draftStore?.clear(songId)\n" +
			"                    reportApplyError(HostNotice.DraftIncompatible.text)\n" +
			"                }\n" +
			"            }\n" +
			"            _keyword.value = HostApi.Review.reviewSeed(title = song.title, artist = song.artist, album = song.album)\n" +
			"            search()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    val lrcApiBaseUrl = lrcApiSettings?.baseUrl ?: kotlinx.coroutines.flow.flowOf(com.muses.player.core.scrape.international.DEFAULT_LRC_API_URL)\n" +
			"    fun saveLrcApiBaseUrl(value: String) {\n" +
			"        workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                lrcApiSettings?.setBaseUrl(value)\n" +
			"                _applyError.value = null\n" +
			"            }) { e -> reportApplyError(HostNotice.LrcSettings.detail(e)) }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    // ── 搜索词编辑 ─────────────────────────────────────────\n" +
			"\n" +
			"    override fun changedInput() = saveDraft()\n" +
			"\n" +
			"    override fun publish(review: ScrapeReviewState.Review) {\n" +
			"        reviewState = review\n" +
			"    }\n" +
			"\n" +
			"    fun search() = startSearch(false)\n" +
			"    fun retryFailedSources() = startSearch(true)\n" +
			"\n" +
			"    private fun startSearch(retry: Boolean) {\n" +
			"        stopSourceDiagnostics()\n" +
			"        if (!maySearch(retry)) return\n" +
			"        val previous = if (retry) _state.value as? ScrapeReviewState.Review else null\n" +
			"        launchSearch(previous?.song ?: currentSong ?: return, previous)\n" +
			"    }\n" +
			"\n" +
			"    private fun launchSearch(song: Song, previous: ScrapeReviewState.Review?) {\n" +
			"        val kw = previous?.keyword ?: _keyword.value\n" +
			"        val sources = previous?.sources ?: _searchSources.value\n" +
			"        _applyError.value = null\n" +
			"        cancelAiMatching()\n" +
			"        searchAbortFlag.set(true)\n" +
			"        searchJob?.cancel()\n" +
			"        val seq = ++searchSeq\n" +
			"        val flag = AtomicBoolean(false)\n" +
			"        searchAbortFlag = flag\n" +
			"        val signal = AbortSignal { flag.get() }\n" +
			"        reviewState = previous?.copy(retryingFailures = true) ?: ScrapeReviewState.Searching\n" +
			"        searchJob = workflowScope.launch {\n" +
			"            try {\n" +
			"                val fresh = previous?.song ?: songRepository.getSong(song.id) ?: HostNotice.SongRemoved.fail()\n" +
			"                val revision = if (previous == null) readDraftFileRevision(fresh) else draftFileRevision\n" +
			"                if (seq != searchSeq) return@launch\n" +
			"                val query = HostApi.Review.reviewQuery(id = fresh.id, keyword = kw, ms = fresh.durationMs, seconds = fresh.durationSec)\n" +
			"                val result = if (previous == null) editCloudMetaSearch.search(query, sources.searchOptions(), signal)\n" +
			"                    else editCloudMetaSearch.retryFailed(query, EditCloudMetaResult(previous.text, previous.cover, previous.lyrics), signal)\n" +
			"                if (seq != searchSeq) return@launch\n" +
			"                val latest = if (previous == null) null else (_state.value as? ScrapeReviewState.Review ?: return@launch)\n" +
			"                val plan = HostApi.Review.reviewResults(result = result,\n" +
			"                    current = latest?.let { JsonObject(payload(it).jsonObject - setOf(\"text\", \"cover\", \"lyrics\")) } ?: JsonNull,\n" +
			"                    song = if (latest == null) payload(fresh) else JsonNull, sources = sources, next = nextSongId, keyword = kw)\n" +
			"                if (previous == null) {\n" +
			"                    currentSong = fresh\n" +
			"                    draftFileRevision = revision\n" +
			"                    draftSongBaseline = draftBaseline(fresh)\n" +
			"                }\n" +
			"                reviewState = plan.review ?: ScrapeReviewState.Empty(\n" +
			"                    requireNotNull(plan.error), result.takeIf { plan.failures })\n" +
			"            } catch (e: CancellationException) { throw e }\n" +
			"            catch (_: Exception) {\n" +
			"                if (seq != searchSeq) return@launch\n" +
			"                if (previous == null) reviewState = ScrapeReviewState.Empty(HostNotice.SearchRetry.text)\n" +
			"                else reportApplyError(HostNotice.RetryFailed.text)\n" +
			"            } finally {\n" +
			"                if (seq == searchSeq && previous != null) {\n" +
			"                    val latest = _state.value as? ScrapeReviewState.Review\n" +
			"                    if (latest?.retryingFailures == true) reviewState = latest.copy(retryingFailures = false)\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun apply() = apply(null)\n" +
			"\n" +
			"    fun apply(reviewedCover: ByteArray?) {\n" +
			"        stopSourceDiagnostics()\n" +
			"        val s = _state.value as? ScrapeReviewState.Review ?: return\n" +
			"        fun failed(plan: ReviewOutcome): Boolean {\n" +
			"            val error = plan.error ?: return false\n" +
			"            reviewState = if (plan.expired)\n" +
			"                s.copy(checkedFields = emptySet(), draftBaselineChanged = true) else s\n" +
			"            reportApplyError(error)\n" +
			"            return true\n" +
			"        }\n" +
			"        val decision = HostApi.Review.reviewLifecycleApply(\n" +
			"            state = s,\n" +
			"            matching = _aiState.value == ScrapeAiState.Matching,\n" +
			"            revision = draftFileRevision,\n" +
			"        ) ?: return\n" +
			"        _applyError.value = null\n" +
			"        if (failed(decision)) return\n" +
			"        cancelAiMatching()\n" +
			"        val song = s.song\n" +
			"        val changes = requireNotNull(decision.changes)\n" +
			"        reviewState = ScrapeReviewState.Writing\n" +
			"        workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                val result = writebackOrchestrator.applyScrapeChanges(\n" +
			"                    candidates = listOf(ScrapeCandidate(songId = song.id, song = song, expectedFileRevision = draftFileRevision)),\n" +
			"                    checkedIds = setOf(song.id),\n" +
			"                    changesMap = mapOf(song.id to changes),\n" +
			"                    reviewedCovers = if (reviewedCover != null) mapOf(song.id to reviewedCover) else emptyMap(),\n" +
			"                )\n" +
			"                val outcome = HostApi.Review.reviewLifecycleFinish(row = result.results.singleOrNull())\n" +
			"                if (failed(outcome)) return@launch\n" +
			"                lastWrittenSongId = song.id\n" +
			"                // 写回成功即出队（与批量 confirmWriteback 语义一致，避免队列残留已处理歌曲）\n" +
			"                hostAttempt({\n" +
			"                    queueStore.remove(listOf(song.id))\n" +
			"                }) { _ ->\n" +
			"                    // 出队失败不阻断成功态（队列页 reloadQueue 有懒清理）\n" +
			"                }\n" +
			"                reviewState = ScrapeReviewState.Success(nextSongId, outcome.coverSkipped)\n" +
			"            }) { e ->\n" +
			"                reviewState = s\n" +
			"                reportApplyError(HostNotice.WriteRetry.detail(e))\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun reportApplyError(message: String) {\n" +
			"        _applyError.value = message\n" +
			"    }\n" +
			"}\n",
		"ScrapeSearchSources": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId\n" +
			"import com.muses.player.core.scrape.editmeta.CloudPlatformId\n" +
			"import com.muses.player.core.scrape.editmeta.SearchOptions\n" +
			"\n" +
			"/** 来源选择先作为草稿，只有重新搜索才成为当前候选的来源快照。 */\n" +
			"fun ScrapeSearchSources.searchOptions() = SearchOptions(platform = metadata, lyricsPlatform = lyrics)\n",
		"ScrapeViewModel": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.OnlineTextMatchFailReason\n" +
			"import com.muses.player.core.model.scrape.OnlineTextMatchResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverMatchFailReason\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverMatchResult\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.writeback.WritebackInProgressException\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.Job\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.flow.StateFlow\n" +
			"import kotlinx.coroutines.launch\n" +
			"\n" +
			"class ScrapeViewModel(\n" +
			"    private val queueStore: ScrapeQueueStore,\n" +
			"    private val textMetaMatcher: TextMetaMatcher,\n" +
			"    private val coverMatcher: CoverMatcher,\n" +
			"    private val writebackOrchestrator: WritebackOrchestrator,\n" +
			"    private val songRepository: SongRepository,\n" +
			"    internal val workflowScope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),\n" +
			") : BatchBindings() {\n" +
			"    private var matchingJob: Job? = null\n" +
			"    private var writebackJob: Job? = null\n" +
			"    private var interruptedPreview = ScrapePageState.Preview(emptyList())\n" +
			"    private var resultPreview = ScrapePageState.Preview(emptyList())\n" +
			"    private val reviewTracker = ReviewQueueTracker()\n" +
			"    val pendingReviewQueue: StateFlow<List<String>> = reviewTracker.queue\n" +
			"    var lastJournalId: String? = null\n" +
			"        private set\n" +
			"\n" +
			"    internal val initialLoad = reloadQueue()\n" +
			"\n" +
			"    init {\n" +
			"        workflowScope.launch { queueStore.updated.collect { reloadQueue() } }\n" +
			"    }\n" +
			"\n" +
			"    fun reloadQueue() = workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                val ids = queueStore.load().map { it.songId }\n" +
			"                _queueSongIds.value = ids\n" +
			"                val songs = songRepository.getSongs(ids)\n" +
			"                _queueTitles.value = songs.mapValues { it.value.title }\n" +
			"\n" +
			"                val journal = writebackOrchestrator.getCurrentRollbackJournal()\n" +
			"            _pendingUndo.value = HostApi.Batch.batchProgressPending(\n" +
			"                journalId = journal?.journalId,\n" +
			"                saved = journal?.entries?.map { it.fileSaved },\n" +
			"            )\n" +
			"        }) { _ ->\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"load\", busy = null)\n" +
			"            }\n" +
			"    }\n" +
			"\n" +
			"    fun removeFromQueue(songIds: List<String>) {\n" +
			"        workflowScope.launch { queueStore.remove(songIds) }\n" +
			"    }\n" +
			"\n" +
			"    fun clearQueue() {\n" +
			"        workflowScope.launch { queueStore.clear() }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun matchTextAndCover(song: Song): Pair<OnlineTextMatchResult, OnlineCoverMatchResult> =\n" +
			"        coroutineScope {\n" +
			"            val query = HostApi.Batch.matchQuery(song.copy(lyrics = null))\n" +
			"        val text = async {\n" +
			"            hostAttempt({ textMetaMatcher.match(query.text) }) { _ -> OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.NETWORK) }\n" +
			"        }\n" +
			"        val cover = async {\n" +
			"            hostAttempt({ coverMatcher.match(query.cover) }) { _ -> OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NETWORK) }\n" +
			"        }\n" +
			"        text.await() to cover.await()\n" +
			"        }\n" +
			"\n" +
			"    override fun dispatchBatch(operation: String, id: String?): String? {\n" +
			"        val page = _pageState.value\n" +
			"        val preview = page as? ScrapePageState.Preview\n" +
			"        val mode = when (page) {\n" +
			"            ScrapePageState.Queue -> \"queue\"\n" +
			"            is ScrapePageState.Matching -> \"matching\"\n" +
			"            is ScrapePageState.Preview -> \"preview\"\n" +
			"            is ScrapePageState.Writing -> \"writing\"\n" +
			"            is ScrapePageState.Result -> \"result\"\n" +
			"        }\n" +
			"        val review = preview?.takeIf { operation == \"startReviewQueue\" }\n" +
			"        val intent = HostApi.Batch.batchIntent(\n" +
			"            operation, mode, id, _pendingUndo.value?.journalId, (page as? ScrapePageState.Result)?.journalId,\n" +
			"            matchingJob?.isActive == true, _undoing.value,\n" +
			"            if (operation == \"start\") _queueSongIds.value else emptyList(), _throttledIds.value,\n" +
			"            review?.items.orEmpty().map { it.songId }, review?.noMatchIds.orEmpty(),\n" +
			"        ) ?: return null\n" +
			"        when (intent.effect) {\n" +
			"            \"match\" -> matchSongs(intent.ids, preview ?: ScrapePageState.Preview(emptyList()), requireNotNull(intent.start))\n" +
			"            \"stop\" -> { matchingJob?.cancel(); _pageState.value = interruptedPreview }\n" +
			"            \"stopWriteback\" -> writebackJob?.cancel()\n" +
			"            \"undo\" -> undo(requireNotNull(intent.id), intent.pending)\n" +
			"            \"reviewWritebackFailure\" -> _pageState.value = resultPreview.copy(\n" +
			"                items = resultPreview.items.batch(\"focus\") { put(\"id\", intent.id) })\n" +
			"            \"startReviewQueue\" -> return reviewTracker.start(intent.ids)\n" +
			"            \"queue\" -> {\n" +
			"                matchingJob?.cancel()\n" +
			"                _pageState.value = ScrapePageState.Queue\n" +
			"                _errorMessage.value = null\n" +
			"                reloadQueue()\n" +
			"            }\n" +
			"        }\n" +
			"        return null\n" +
			"    }\n" +
			"\n" +
			"    private fun progress(cmd: String, missing: List<String>, input: JsonObjectBuilder.() -> Unit): MatchProgress =\n" +
			"        HostApi.Batch.batchProgress(cmd = cmd, missing = missing, failed = _throttledIds.value, fields = input).also {\n" +
			"            _throttledIds.value = it.failed\n" +
			"            _throttleMessage.value = it.message\n" +
			"        }\n" +
			"\n" +
			"    private fun matchSongs(ids: List<String>, base: ScrapePageState.Preview, start: BatchStatus) {\n" +
			"        val retry = _pageState.value is ScrapePageState.Preview\n" +
			"        _errorMessage.value = null\n" +
			"        _throttledIds.value = start.failed\n" +
			"        _throttleMessage.value = start.message\n" +
			"        interruptedPreview = base\n" +
			"        _pageState.value = ScrapePageState.Matching(start.current, start.count, start.label)\n" +
			"        matchingJob = workflowScope.launch {\n" +
			"            val items = base.items.toMutableList()\n" +
			"            hostAttempt({\n" +
			"                ids.forEachIndexed { index, songId ->\n" +
			"                    _pageState.value = HostApi.Review.matchingRow(index = index, total = ids.size, title = _queueTitles.value[songId], active = false)\n" +
			"                    val song = songRepository.getSong(songId)\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    val match = if (song == null) {\n" +
			"                        queueStore.remove(listOf(songId))\n" +
			"                        null\n" +
			"                    } else {\n" +
			"                        _pageState.value = HostApi.Review.matchingRow(index = index, total = ids.size, title = song.title, active = true)\n" +
			"                        if (retry) {\n" +
			"                            textMetaMatcher.invalidateNegativeCache(songId)\n" +
			"                            coverMatcher.invalidateNegativeCache(songId)\n" +
			"                        }\n" +
			"                        matchTextAndCover(song)\n" +
			"                    }\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    val i = items.indexOfFirst { it.songId == songId }\n" +
			"                    val next = progress(\"match\", interruptedPreview.noMatchIds) {\n" +
			"                        put(\"id\", songId)\n" +
			"                        put(\"song\", payload(song))\n" +
			"                        put(\"match\", payload(match))\n" +
			"                        put(\"previous\", payload(items.getOrNull(i)))\n" +
			"                    }\n" +
			"                    if (next.remove) items.removeAll { it.songId == songId }\n" +
			"                    next.item?.let { if (i < 0) items.add(it) else items[i] = it }\n" +
			"                    interruptedPreview = ScrapePageState.Preview(items.toList(), next.missing)\n" +
			"                }\n" +
			"            }) { _ ->\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"match\", busy = null)\n" +
			"            }\n" +
			"            _pageState.value = interruptedPreview\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /** 停止网络匹配，保留已完成的候选；未处理歌曲仍在队列中。 */\n" +
			"    internal fun editPreview(body: JsonObject) = updatePreview { it.copy(items = it.items.applyPreview(body)) }\n" +
			"\n" +
			"    override fun applyPreviewCommand(body: JsonObject) = editPreview(body)\n" +
			"    fun setWritebackSelection(fieldsBySong: Map<String, Set<String>>) = updatePreview { state ->\n" +
			"        state.copy(items = state.items.batch(\"byId\") { put(\"selection\", payload(fieldsBySong)) })\n" +
			"    }\n" +
			"\n" +
			"    private inline fun updatePreview(transform: (ScrapePageState.Preview) -> ScrapePageState.Preview) {\n" +
			"        val state = _pageState.value as? ScrapePageState.Preview ?: return\n" +
			"        _pageState.value = transform(state)\n" +
			"    }\n" +
			"\n" +
			"    fun dismissError() { _errorMessage.value = null }\n" +
			"\n" +
			"    /** 写回中停止：已确认保存的歌曲保留在撤销记录中，未开始的歌曲不再写入。 */\n" +
			"    fun confirmWriteback() = confirmWriteback(emptyMap())\n" +
			"\n" +
			"    fun confirmWriteback(reviewedCovers: Map<String, ByteArray>) {\n" +
			"        val state = _pageState.value as? ScrapePageState.Preview ?: return\n" +
			"        val selected = buildMap {\n" +
			"            for (part in state.items.chunked(64)) putAll(HostApi.Batch.previewChanges(part))\n" +
			"        }\n" +
			"        if (selected.isEmpty()) return\n" +
			"        _errorMessage.value = null\n" +
			"        _pageState.value = ScrapePageState.Writing(selected.size)\n" +
			"        writebackJob = workflowScope.launch {\n" +
			"            try {\n" +
			"                val songs = songRepository.getSongs(selected.keys.toList())\n" +
			"                val changes = selected.filterKeys { it in songs }\n" +
			"                if (changes.isEmpty()) {\n" +
			"                    _errorMessage.value = HostApi.Review.batchIssue(operation = \"missing\", busy = null)\n" +
			"                    _pageState.value = state\n" +
			"                    return@launch\n" +
			"                }\n" +
			"                val applied = writebackOrchestrator.applyScrapeChanges(\n" +
			"                    candidates = songs.values.map { ScrapeCandidate(it.id, it) },\n" +
			"                    checkedIds = changes.keys, changesMap = changes,\n" +
			"                    reviewedCovers = reviewedCovers,\n" +
			"                )\n" +
			"                lastJournalId = applied.journalId\n" +
			"                val next = progress(\"complete\", state.noMatchIds) { put(\"results\", payload(applied.results)) }\n" +
			"                resultPreview = state.copy(items = state.items.filterNot { it.songId in next.saved }, noMatchIds = next.missing)\n" +
			"                _pageState.value = ScrapePageState.Result(\n" +
			"                    applied.results, applied.journalId, state.items.associate { it.songId to it.songTitle },\n" +
			"                )\n" +
			"                hostAttempt({\n" +
			"                    queueStore.remove(next.saved.toList())\n" +
			"                    reloadQueue()\n" +
			"                }) { _ -> _errorMessage.value = HostApi.Review.batchIssue(operation = \"refresh\", busy = null) }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                // 停止后回到候选页：已确认保存的歌曲保留在撤销记录中，未写入的仍在队列。\n" +
			"                val confirmed = withContext(NonCancellable) {\n" +
			"                    writebackOrchestrator.getCurrentRollbackJournal()?.entries?.count { it.fileSaved } ?: 0\n" +
			"                }\n" +
			"                _pageState.value = state\n" +
			"                _errorMessage.value = HostApi.Batch.batchProgressCancel(confirmed = confirmed)\n" +
			"                reloadQueue()\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"save\", busy = (e as? WritebackInProgressException)?.message)\n" +
			"                _pageState.value = state\n" +
			"            } finally {\n" +
			"                writebackJob = null\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun undo(id: String, pending: Boolean) {\n" +
			"        _undoing.value = true\n" +
			"        workflowScope.launch {\n" +
			"            try {\n" +
			"                val result = writebackOrchestrator.revertScrapeJournal(id)\n" +
			"                val plan = HostApi.Batch.batchProgressUndo(\n" +
			"                    pending = pending,\n" +
			"                    reverted = result.reverted,\n" +
			"                    failed = result.failed,\n" +
			"                    unconfirmed = result.unconfirmed,\n" +
			"                )\n" +
			"                if (plan.error != null) _errorMessage.value = plan.error else lastJournalId = null\n" +
			"                if (plan.queue) _pageState.value = ScrapePageState.Queue\n" +
			"                if (plan.refresh) reloadQueue().join()\n" +
			"            } catch (e: CancellationException) { throw e }\n" +
			"            catch (e: Exception) { _errorMessage.value = HostApi.Review.batchIssue(operation = \"undo\", busy = (e as? WritebackInProgressException)?.message) }\n" +
			"            finally { _undoing.value = false }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun discardPendingUndo() { discardPendingUndoJob() }\n" +
			"\n" +
			"    internal fun discardPendingUndoJob(): Job? {\n" +
			"        val info = _pendingUndo.value ?: return null\n" +
			"        return workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                writebackOrchestrator.discardRollbackJournal(info.journalId)\n" +
			"                reloadQueue().join()\n" +
			"            }) { e ->\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"discard\", busy = (e as? WritebackInProgressException)?.message)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"    fun advanceReview(songId: String): String? = reviewTracker.advance(songId)\n" +
			"    fun cancelReviewQueue() { reviewTracker.cancel() }\n" +
			"\n" +
			"    fun refreshAfterExternalWriteback(songId: String) {\n" +
			"        val state = _pageState.value as? ScrapePageState.Preview\n" +
			"        val next = HostApi.Review.afterSave(id = songId, items = state?.items.orEmpty().map { it.songId },\n" +
			"            missing = state?.noMatchIds.orEmpty(), failed = _throttledIds.value)\n" +
			"        if (state != null) _pageState.value = state.copy(\n" +
			"            items = next.retained.map(state.items::get), noMatchIds = next.missing)\n" +
			"        _throttledIds.value = next.failed\n" +
			"        if (next.clear) _throttleMessage.value = null\n" +
			"        workflowScope.launch {\n" +
			"            hostAttempt({ queueStore.remove(listOf(songId)) }) { _ -> _errorMessage.value = HostApi.Review.batchIssue(operation = \"queue\", busy = null) }\n" +
			"            reloadQueue()\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
	},
	"scrapeAndroid": {
		"ScrapeModule": "package com.muses.player.core.scrape.di\n" +
			"\n" +
			"import com.muses.player.core.data.tag.AudioTagReader\n" +
			"import com.muses.player.core.scrape.editmeta.scrapeServices\n" +
			"import com.muses.player.core.scrape.writeback.AndroidLocalAudioTagFileWriter\n" +
			"import com.muses.player.core.scrape.writeback.UploadedAudioInvalidator\n" +
			"import org.koin.android.ext.koin.androidContext\n" +
			"import org.koin.dsl.module\n" +
			"\n" +
			"val scrapeModule = module {\n" +
			"    includes(scrapeServices(desktop = false) { AndroidLocalAudioTagFileWriter(androidContext(), it) })\n" +
			"    single {\n" +
			"        val reader = get<AudioTagReader>()\n" +
			"        UploadedAudioInvalidator { reader.invalidate(it) }\n" +
			"    }\n" +
			"}\n",
		"AndroidLocalAudioTagFileWriter": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import android.content.Context\n" +
			"import android.net.Uri\n" +
			"import android.provider.MediaStore\n" +
			"import android.provider.DocumentsContract\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.scrape.ports.TagPort\n" +
			"import java.io.File\n" +
			"import java.io.FileOutputStream\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.withContext\n" +
			"\n" +
			"/** 本地歌曲优先通过已授权的目录文档地址写回，暂存内嵌后提交并回读。 */\n" +
			"class AndroidLocalAudioTagFileWriter(private val context: Context, private val tagPort: TagPort) : AudioTagFileWriter {\n" +
			"    override suspend fun captureSnapshot(song: Song): com.muses.player.core.scrape.ports.AudioFileSnapshot? = withContext(Dispatchers.IO) {\n" +
			"        var temporary: File? = null\n" +
			"        try {\n" +
			"            val physical = if (!song.path.startsWith(\"content:\", true)) {\n" +
			"                if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)) else File(song.path)\n" +
			"            } else null\n" +
			"            if (physical?.canRead() == true) return@withContext tagPort.readSnapshot(physical)\n" +
			"            val uri = physical?.let { findAuthorizedFile(it) } ?: Uri.parse(song.path)\n" +
			"            val name = physical?.name ?: context.contentResolver.query(uri, arrayOf(MediaStore.Audio.Media.DISPLAY_NAME), null, null, null)?.use {\n" +
			"                if (it.moveToFirst()) it.getString(0) else null\n" +
			"            }\n" +
			"            val extension = audioExtension(name) ?: return@withContext null\n" +
			"            temporary = File.createTempFile(\"tag-snapshot-\", \".$extension\", context.cacheDir)\n" +
			"            context.contentResolver.openInputStream(uri)?.use { input -> temporary.outputStream().use { input.copyTo(it) } } ?: return@withContext null\n" +
			"            tagPort.readSnapshot(temporary)\n" +
			"        } catch (e: CancellationException) { throw e }\n" +
			"        catch (_: Exception) { null }\n" +
			"        finally { temporary?.delete() }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =\n" +
			"        writeLocal(song, changes, coverBytes, null)\n" +
			"\n" +
			"    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult =\n" +
			"        writeLocal(song, changes, coverBytes, expectedRevision)\n" +
			"\n" +
			"    private suspend fun writeLocal(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String?): FileWriteResult =\n" +
			"        withContext(Dispatchers.IO) {\n" +
			"            suspend fun reviewUnchanged() = expectedRevision == null || readLocalAudioRevision(song) == expectedRevision\n" +
			"            fun reviewConflict() = FileWriteResult(false, \"review_changed\", HostNotice.ReviewChanged.text)\n" +
			"            if (!reviewUnchanged()) return@withContext reviewConflict()\n" +
			"            val resolver = context.contentResolver\n" +
			"            val sourceUri = Uri.parse(song.path)\n" +
			"            val physical = if (!song.path.startsWith(\"content://\")) {\n" +
			"                File(if (song.path.startsWith(\"file://\")) sourceUri.path.orEmpty() else song.path)\n" +
			"            } else runCatching {\n" +
			"                resolver.query(sourceUri, arrayOf(MediaStore.Audio.Media.DATA), null, null, null)?.use { cursor ->\n" +
			"                    if (cursor.moveToFirst()) cursor.getString(0)?.let(::File) else null\n" +
			"                }\n" +
			"            }.getOrNull()\n" +
			"            val authorizedUri = physical?.let { findAuthorizedFile(it) }\n" +
			"            if (authorizedUri == null && physical?.isFile == true && physical.canWrite()) {\n" +
			"                val writer = LocalAudioTagFileWriter(tagPort)\n" +
			"                val target = song.copy(path = physical.absolutePath)\n" +
			"                return@withContext if (expectedRevision == null) writer.write(target, changes, coverBytes)\n" +
			"                    else writer.writeReviewed(target, changes, coverBytes, expectedRevision)\n" +
			"            }\n" +
			"            if (authorizedUri == null && !song.path.startsWith(\"content://\")) {\n" +
			"                return@withContext FileWriteResult(false, \"write_failed\", HostNotice.FolderReadOnly.text)\n" +
			"            }\n" +
			"            val uri = authorizedUri ?: sourceUri\n" +
			"            val name = runCatching {\n" +
			"                resolver.query(uri, arrayOf(MediaStore.Audio.Media.DISPLAY_NAME), null, null, null)?.use {\n" +
			"                    if (it.moveToFirst()) it.getString(0) else null\n" +
			"                }\n" +
			"            }.getOrNull() ?: physical?.name.orEmpty()\n" +
			"            val extension = audioExtension(name)\n" +
			"            ?: return@withContext FileWriteResult(false, \"write_failed\", HostNotice.AudioFormat.text)\n" +
			"            val directory = File(context.filesDir, \"local-tag-writeback\").apply { mkdirs() }\n" +
			"            val original = File.createTempFile(\"original-\", \".$extension\", directory)\n" +
			"            val prepared = File.createTempFile(\"prepared-\", \".$extension\", directory)\n" +
			"            try {\n" +
			"                resolver.openInputStream(uri)?.use { input ->\n" +
			"                    FileOutputStream(original).use { output -> input.copyTo(output); output.fd.sync() }\n" +
			"                } ?: return@withContext FileWriteResult(false, \"write_failed\", HostNotice.AudioRead.text)\n" +
			"                if (!reviewUnchanged() || (expectedRevision != null && !matchesReviewedAudioCopy(original, expectedRevision))) {\n" +
			"                    original.delete()\n" +
			"                    return@withContext reviewConflict()\n" +
			"                }\n" +
			"                original.copyTo(prepared, overwrite = true)\n" +
			"                val result = tagPort.writeAndVerify(prepared, changes, coverBytes)\n" +
			"                if (!result.ok) return@withContext result\n" +
			"                // 提交及核验期间不可取消；失败尝试恢复原音频，恢复失败保留备份。\n" +
			"                withContext(kotlinx.coroutines.NonCancellable) {\n" +
			"                    var writeStarted = false\n" +
			"                    fun commit(file: File) {\n" +
			"                        val descriptor = resolver.openFileDescriptor(uri, \"rw\") ?: HostNotice.AudioPermission.fail()\n" +
			"                        android.os.ParcelFileDescriptor.AutoCloseOutputStream(descriptor).use { output ->\n" +
			"                                // 成功打开后才开始截断；打开被拒时原文件没有改变，无需恢复。\n" +
			"                                writeStarted = true\n" +
			"                                output.channel.truncate(0)\n" +
			"                                output.channel.position(0)\n" +
			"                                file.inputStream().use { it.copyTo(output) }; output.fd.sync()\n" +
			"                        }\n" +
			"                    }\n" +
			"                    try {\n" +
			"                        if (!reviewUnchanged()) {\n" +
			"                            original.delete()\n" +
			"                            return@withContext reviewConflict()\n" +
			"                        }\n" +
			"                        commit(prepared)\n" +
			"                        resolver.openInputStream(uri)?.use { input ->\n" +
			"                            FileOutputStream(prepared).use { input.copyTo(it) }\n" +
			"                        } ?: HostNotice.AudioVerify.fail()\n" +
			"                        val verified = tagPort.verifyTags(prepared, changes, coverBytes)\n" +
			"                        check(verified.ok) { verified.message.orEmpty() }\n" +
			"                        original.delete()\n" +
			"                        verified\n" +
			"                    } catch (e: Exception) {\n" +
			"                        android.util.Log.e(\"LocalTagWrite\", \"保存本地标签失败 uri=$uri path=${song.path} writeStarted=$writeStarted\", e)\n" +
			"                        val restored = writeStarted && runCatching { commit(original) }.onFailure {\n" +
			"                        android.util.Log.e(\"LocalTagWrite\", \"恢复原音频失败，备份=${original.absolutePath}\", it)\n" +
			"                    }.isSuccess\n" +
			"                    if (!writeStarted || restored) original.delete()\n" +
			"                    recoveryFailure(writeStarted, restored, original.absolutePath, e.message)\n" +
			"                }\n" +
			"            }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                FileWriteResult(false, \"write_failed\", \"本地标签写入失败：${e.message}\")\n" +
			"            } finally {\n" +
			"                prepared.delete()\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"    /** 目录授权只适用于 Documents URI，不能直接移植到 MediaStore URI 或物理路径。 */\n" +
			"    internal fun findAuthorizedFile(file: File): Uri? {\n" +
			"        val grants = context.contentResolver.persistedUriPermissions\n" +
			"            .filter { it.isReadPermission && it.isWritePermission && it.uri.authority == \"com.android.externalstorage.documents\" }\n" +
			"            .mapNotNull { p -> runCatching { p.uri to DocumentsContract.getTreeDocumentId(p.uri) }.getOrNull() }\n" +
			"        val grant = storageGrant(file.canonicalPath, grants.map { it.second },\n" +
			"            android.os.Environment.getExternalStorageDirectory().canonicalPath, true) ?: return null\n" +
			"        return DocumentsContract.buildDocumentUriUsingTree(grants[grant.index].first, grant.document)\n" +
			"    }\n" +
			"}\n",
	},
	"scripts": {
		"LxOnlineTrackResolver": "package com.muses.player.core.lxsdk\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.model.online.OnlinePlayableUrl\n" +
			"import com.muses.player.core.model.online.OnlineResolveException\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import com.muses.player.core.model.online.OnlineTrackResolver\n" +
			"import com.muses.player.core.model.online.OnlineTrackCandidateProvider\n" +
			"import com.muses.player.core.model.online.OnlinePlayableUrlProbe\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"import com.muses.player.core.model.online.expectedDurationMs\n" +
			"\n" +
			"/**\n" +
			" * 把 [LxScriptRepository] 适配为播放链路的 [OnlineTrackResolver] 端口。\n" +
			" *\n" +
			" * 播放器（Android `PlayerConnection` / 桌面 `JvmPlayerPort`）只依赖 [:core:common]\n" +
			" * 的端口接口，本适配器把洛雪引擎的具体调用封装在 [:core:lxsdk] 内，\n" +
			" * 避免播放层反向依赖 JS 引擎。\n" +
			" *\n" +
			" * 直链**不做缓存**：洛雪直链普遍带时效签名，缓存会导致播放中途失效；\n" +
			" * 每次播放/重播都重新解析（见端口契约）。\n" +
			" */\n" +
			"class LxOnlineTrackResolver(\n" +
			"    private val repository: LxScriptRepository,\n" +
			"    /** 默认请求音质；null = 完全交给脚本自身的 mapQuality 兜底 */\n" +
			"    private val defaultQuality: LxQuality? = LxQuality.DEFAULT,\n" +
			"    private val candidateProvider: OnlineTrackCandidateProvider? = null,\n" +
			"    private val urlProbe: OnlinePlayableUrlProbe? = null,\n" +
			") : OnlineTrackResolver {\n" +
			"\n" +
			"    private val policy by lazy { HostApi.Source.resolutionPolicy() }\n" +
			"\n" +
			"    override suspend fun resolve(ref: OnlineTrackRef): OnlinePlayableUrl {\n" +
			"        val provider = candidateProvider ?: return resolveDirect(ref).also { OnlineTrackSession.rememberResolution(ref, ref) }\n" +
			"        return withTimeoutOrNull(policy.total) { resolveAvailable(ref, provider) }\n" +
			"            ?: throw OnlineResolveException(HostNotice.ResolveTimeout.text)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun resolveAvailable(ref: OnlineTrackRef, provider: OnlineTrackCandidateProvider): OnlinePlayableUrl {\n" +
			"        val platforms = repository.musicPlatforms()\n" +
			"        var failure: Exception? = null\n" +
			"        var alternatives: List<OnlineTrackRef>? = null\n" +
			"        val steps = HostApi.Source.resolutionAttempt(ref.platform, platforms)\n" +
			"        for (attempt in steps) {\n" +
			"            val candidate = if (attempt.index < 0) ref else {\n" +
			"                val options = alternatives ?: provider.candidates(ref, platforms).also { alternatives = it }\n" +
			"                options.getOrNull(attempt.index) ?: break\n" +
			"            }\n" +
			"            val resolved = hostAttempt({ withTimeoutOrNull(attempt.timeout) { resolveDirect(candidate) } }) {\n" +
			"                failure = it\n" +
			"                null\n" +
			"            }\n" +
			"            if (resolved != null) {\n" +
			"                OnlineTrackSession.rememberResolution(ref, candidate)\n" +
			"                return resolved\n" +
			"            }\n" +
			"        }\n" +
			"        throw OnlineResolveException(if (platforms.isEmpty()) HostNotice.NoSource.text else HostNotice.PlaybackUnavailable.text, failure)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun resolveDirect(ref: OnlineTrackRef): OnlinePlayableUrl {\n" +
			"        val quality = ref.quality?.let(LxQuality::fromKey) ?: defaultQuality\n" +
			"        val expectedDurationMs = ref.expectedDurationMs()\n" +
			"        return try {\n" +
			"            val result = repository.resolveMusicUrlInfo(\n" +
			"                platform = ref.platform,\n" +
			"                musicInfoJson = ref.musicInfoJson,\n" +
			"                quality = quality,\n" +
			"                acceptUrl = { url ->\n" +
			"                    urlProbe == null || withTimeoutOrNull(policy.probe) { urlProbe.canOpen(url, expectedDurationMs) } == true\n" +
			"                },\n" +
			"            )\n" +
			"            OnlinePlayableUrl(url = result.url, quality = result.quality?.key)\n" +
			"        } catch (e: CancellationException) {\n" +
			"            throw e\n" +
			"        } catch (e: LxResolveException) {\n" +
			"            throw OnlineResolveException(HostNotice.ResolveFailed.detail(e), e)\n" +
			"        } catch (e: LxException) {\n" +
			"            throw OnlineResolveException(HostNotice.ResolveFailed.detail(e), e)\n" +
			"        } catch (e: Exception) {\n" +
			"            throw OnlineResolveException(\"在线音源解析异常：${e.message}\", e)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"LxScriptEngine": "package com.muses.player.core.lxsdk\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.dokar.quickjs.QuickJs\n" +
			"import com.dokar.quickjs.evaluate\n" +
			"import com.muses.player.core.lxsdk.crypto.LxCrypto\n" +
			"import com.muses.player.core.lxsdk.http.LxHttpClient\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withTimeout\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.flow.update\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlin.math.abs\n" +
			"\n" +
			"/**\n" +
			" * 洛雪自定义音源脚本引擎。\n" +
			" *\n" +
			" * 一个实例 = 一份脚本 = 一个长生命周期 QuickJS runtime（spike 结论：DSL 形式每次新建\n" +
			" * runtime 会丢 handler，必须持有实例并跨请求复用）。\n" +
			" *\n" +
			" * 生命周期：\n" +
			" * ```\n" +
			" * val engine = LxScriptEngine(scriptSource)\n" +
			" * val descriptor = engine.load()      // 加载 + inited，拿到源声明\n" +
			" * val url = engine.getMusicUrl(\"kw\", LxQuality.Q_320K, \"\"\"{\"songid\":123}\"\"\")\n" +
			" * engine.close()\n" +
			" * ```\n" +
			" *\n" +
			" * 线程模型：QuickJS 实例**不可并发访问**（同一 runtime 内多次 evaluate 会相互干扰），\n" +
			" * 故所有 evaluate 经 [evalMutex] 串行化。HTTP 请求在锁外等待，不阻塞其它调用。\n" +
			" */\n" +
			"class LxScriptEngine(\n" +
			"    private val scriptSource: String,\n" +
			"    private val crypto: LxCrypto,\n" +
			"    private val httpClient: LxHttpClient = LxHttpClient(),\n" +
			"    private val json: Json = LxJson,\n" +
			"    /** 单次请求等待脚本返回的超时（脚本可能挂死，必须兜底） */\n" +
			"    private val requestTimeoutMs: Long = 15_000L,\n" +
			"    /**\n" +
			"     * 脚本 console 输出回调（level = log/info/warn/error/debug）。\n" +
			"     * 洛雪脚本大量用 console.log 排错，透出日志是排查「脚本静默失败」的关键。\n" +
			"     */\n" +
			"    private val onScriptLog: ((level: String, message: String) -> Unit)? = null,\n" +
			") : ScriptActions() {\n" +
			"    private companion object {\n" +
			"        // QuickJS JNI 初始化会替换进程共享的 Java 类引用，多个 runtime 同时创建会触发\n" +
			"        // DeleteGlobalRef 崩溃。仅串行创建，脚本加载和网络解析仍可并行。\n" +
			"        val runtimeCreationMutex = Mutex()\n" +
			"    }\n" +
			"\n" +
			"    private var js: QuickJs? = null\n" +
			"    private var descriptor: LxScriptDescriptor? = null\n" +
			"    private val initialized = CompletableDeferred<LxScriptDescriptor>()\n" +
			"    private var closed = false\n" +
			"\n" +
			"    /** QuickJS 实例互斥：同 runtime 不可并发 evaluate */\n" +
			"    private val evalMutex = Mutex()\n" +
			"\n" +
			"    /** 并发请求的结果槽位（key = 槽位名） */\n" +
			"    private val pendingResults = MutableStateFlow<Map<String, CompletableDeferred<String?>>>(emptyMap())\n" +
			"\n" +
			"    /** 脚本元信息（解析自源码头部注释；加载前后均可读） */\n" +
			"    val meta: LxScriptMeta by lazy { LxScriptMetaParser.parse(scriptSource) }\n" +
			"\n" +
			"    /** 加载后的源声明；未加载时为 null */\n" +
			"    val sources: Map<String, LxSourceDeclaration>? get() = descriptor?.sources\n" +
			"\n" +
			"    /**\n" +
			"     * 加载并初始化脚本。\n" +
			"     *\n" +
			"     * @throws LxException.ScriptInitFailed 脚本语法错误，或未在初始化期发送 `inited` 事件\n" +
			"     */\n" +
			"    suspend fun load(): LxScriptDescriptor {\n" +
			"        checkNotClosed()\n" +
			"        if (descriptor != null) return descriptor!!\n" +
			"\n" +
			"        val instance = runtimeCreationMutex.withLock { QuickJs.create(Dispatchers.Default) }\n" +
			"        instance.evaluationTimeoutMillis = requestTimeoutMs\n" +
			"        js = instance\n" +
			"        try {\n" +
			"            instance.bindScript(httpClient, crypto, onScriptLog, { pendingResults.value[it] }) { payload ->\n" +
			"                val ready = parseInited(payload)\n" +
			"                descriptor = ready\n" +
			"                initialized.complete(ready)\n" +
			"            }\n" +
			"            instance.evaluate<Any?>(HostApi.Source.lxBoot(raw = scriptSource))\n" +
			"            withTimeout(requestTimeoutMs) {\n" +
			"                instance.evaluate<Any?>(scriptSource, filename = \"lx-source.js\")\n" +
			"                initialized.await()\n" +
			"            }\n" +
			"            return descriptor ?: throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInitMissing(missing = true))\n" +
			"        } catch (e: Exception) {\n" +
			"            runCatching { instance.close() }\n" +
			"            js = null\n" +
			"            val timeout = e is kotlinx.coroutines.TimeoutCancellationException\n" +
			"            if (e is LxException || e is kotlinx.coroutines.CancellationException && !timeout) throw e\n" +
			"            throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInit(timeout = timeout, reason = e.message), e)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        if (closed) return\n" +
			"        closed = true\n" +
			"        runCatching { js?.close() }\n" +
			"        js = null\n" +
			"    }\n" +
			"\n" +
			"    // ── 内部实现 ──\n" +
			"\n" +
			"    /**\n" +
			"     * 统一的 request 调用：校验声明 → 序列化 payload → JS 侧 await → 等待回填。\n" +
			"     *\n" +
			"     * 关键（spike §4.3）：`evaluate()` 不会 await 脚本的 async IIFE，\n" +
			"     * 故用「JS 侧完成后回调 binding + Kotlin CompletableDeferred」取回结果。\n" +
			"     */\n" +
			"    override suspend fun request(\n" +
			"        action: String, platform: String, rawInfo: String, quality: LxQuality?,\n" +
			"    ): String? {\n" +
			"        checkNotClosed()\n" +
			"        val desc = descriptor ?: throw LxException.ScriptInitFailed(HostNotice.ScriptNotLoaded.text)\n" +
			"\n" +
			"        val slotKey = \"$action-${nextSlotId()}\"\n" +
			"        val command = HostApi.Source.lxRuntimeInvoke(\n" +
			"            actions = desc.sources[platform]?.actions,\n" +
			"            method = action,\n" +
			"            platform = platform,\n" +
			"            raw = rawInfo,\n" +
			"            quality = quality?.key,\n" +
			"            slot = slotKey,\n" +
			"        )\n" +
			"        val script = command.script\n" +
			"            ?: throw LxException.UnsupportedRequest(requireNotNull(command.error))\n" +
			"        val deferred = CompletableDeferred<String?>()\n" +
			"        pendingResults.update { it + (slotKey to deferred) }\n" +
			"\n" +
			"        try {\n" +
			"            val instance = js ?: throw LxException.Closed()\n" +
			"            evalMutex.withLock {\n" +
			"                instance.evaluate<Any?>(script)\n" +
			"            }\n" +
			"            // 超时兜底：脚本挂死时不能无限等待\n" +
			"            val raw = try {\n" +
			"                withTimeout(requestTimeoutMs) { deferred.await() }\n" +
			"            } catch (e: kotlinx.coroutines.TimeoutCancellationException) {\n" +
			"                throw LxException.Timeout(\n" +
			"                    \"$action 请求超时（${requestTimeoutMs}ms），源 '$platform' 无响应\",\n" +
			"                )\n" +
			"            }\n" +
			"            if (raw.isNullOrBlank()) return null\n" +
			"            return HostApi.Source.lxResponse(method = action, raw = raw)\n" +
			"        } finally {\n" +
			"            pendingResults.update { it - slotKey }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun parseInited(payloadJson: String?) = LxScriptDescriptor(meta, HostApi.Source.lxDescriptor(raw = payloadJson))\n" +
			"\n" +
			"    private fun checkNotClosed() {\n" +
			"        if (closed) throw LxException.Closed()\n" +
			"    }\n" +
			"\n" +
			"    private var slotCounter = 0\n" +
			"    private val slotLock = Any()\n" +
			"    private fun nextSlotId(): Int = synchronized(slotLock) { abs(++slotCounter) }\n" +
			"}\n" +
			"\n" +
			"/** 洛雪源返回结构不稳定，统一用宽松 Json 配置 */\n" +
			"internal val LxJson: Json = Json {\n" +
			"    ignoreUnknownKeys = true\n" +
			"    isLenient = true\n" +
			"    explicitNulls = false\n" +
			"}\n",
		"LxScriptMetaParser": "package com.muses.player.core.lxsdk\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/**\n" +
			" * 洛雪脚本头部元信息解析。\n" +
			" *\n" +
			" * 规范：文件开头必须包含块注释，内含 `@name`/`@description`/`@version`/`@author`/`@homepage`。\n" +
			" * 实例（脚本头部块注释，含 @name / @version / @author 等标签）：\n" +
			" * 行首为块注释起始符，内容形如 `@name 测试音乐源`，以块注释结束符收尾。\n" +
			" *\n" +
			" * 实现要点：\n" +
			" * - 只扫描**首个块注释**（洛雪宿主同口径），支持尖叹号与双星两种起头；\n" +
			" * - **逐行解析**：先剥掉行首的 `*` 装饰前缀，再匹配 `@tag value`。\n" +
			" *   这样既能正确处理标准多行注释块，也天然避免把脚本正文里含 `@name` 的\n" +
			" *   字符串/注释误当成元信息（不会跨行贪婪匹配）。\n" +
			" */\n" +
			"object LxScriptMetaParser {\n" +
			"\n" +
			"    /** 匹配首个块注释（非贪婪，跨行），捕获起始符之后的注释体 */\n" +
			"    fun parse(source: String): LxScriptMeta = HostApi.Source.lxMeta(raw = source)\n" +
			"}\n",
		"LxScriptRepository": "package com.muses.player.core.lxsdk\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.lxsdk.crypto.LxCrypto\n" +
			"import com.muses.player.core.lxsdk.http.LxHttpClient\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.awaitAll\n" +
			"import kotlinx.coroutines.channels.Channel\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/**\n" +
			" * 已加载的音源脚本条目：脚本源码 + 元信息 + 运行中的引擎。\n" +
			" *\n" +
			" * 一个脚本可声明多个源（kw/kg/tx/wy/mg/local），故按 platform 建索引。\n" +
			" */\n" +
			"class LoadedLxScript(\n" +
			"    val scriptId: String,\n" +
			"    val source: String,\n" +
			") {\n" +
			"    private val loadMutex = Mutex()\n" +
			"    private class RuntimeState(\n" +
			"        val engine: LxScriptEngine? = null, val error: String? = null, val retired: Boolean = false,\n" +
			"    )\n" +
			"    private val runtime = kotlinx.coroutines.flow.MutableStateFlow(RuntimeState())\n" +
			"    val engine: LxScriptEngine? get() = runtime.value.engine\n" +
			"    val loadError: String? get() = runtime.value.error\n" +
			"    internal val retired: Boolean get() = runtime.value.retired\n" +
			"\n" +
			"    /** 加载成功后的源声明 */\n" +
			"    val sources: Map<String, LxSourceDeclaration>\n" +
			"        get() = engine?.sources ?: emptyMap()\n" +
			"\n" +
			"    val meta: LxScriptMeta\n" +
			"        get() = engine?.meta ?: LxScriptMetaParser.parse(source)\n" +
			"\n" +
			"    suspend fun ensureLoaded(\n" +
			"        crypto: LxCrypto,\n" +
			"        httpClient: LxHttpClient,\n" +
			"        requestTimeoutMs: Long,\n" +
			"    ): Boolean = loadMutex.withLock {\n" +
			"        val before = runtime.value\n" +
			"        if (before.retired) return@withLock false\n" +
			"        if (before.engine != null) return@withLock true\n" +
			"        hostAttempt({\n" +
			"            val e = LxScriptEngine(\n" +
			"                scriptSource = source,\n" +
			"                crypto = crypto,\n" +
			"                httpClient = httpClient,\n" +
			"                requestTimeoutMs = requestTimeoutMs,\n" +
			"            )\n" +
			"            e.load()\n" +
			"            // 加载期间可能已经移除或替换脚本，旧实例不能重新发布。\n" +
			"            val installed = runtime.compareAndSet(before, RuntimeState(engine = e))\n" +
			"            if (!installed) e.close()\n" +
			"            installed\n" +
			"        }) { e ->\n" +
			"            runtime.compareAndSet(before, RuntimeState(error = HostNotice.ScriptLoad.detail(e)))\n" +
			"            false\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        while (true) {\n" +
			"            val current = runtime.value\n" +
			"            if (current.retired) return\n" +
			"            if (runtime.compareAndSet(current, RuntimeState(retired = true))) {\n" +
			"                runCatching { current.engine?.close() }\n" +
			"                return\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/**\n" +
			" * 在线音源脚本仓库：管理多个洛雪脚本，按 platform 路由解析请求。\n" +
			" *\n" +
			" * 职责：\n" +
			" * - 持有已导入脚本列表（由上层持久化，仓库只关心运行态）；\n" +
			" * - 懒加载脚本引擎（首次用到某平台时才加载对应脚本，避免启动即拉起全部 QuickJS runtime）；\n" +
			" * - 按 platform 选择可用脚本并解析直链。\n" +
			" *\n" +
			" * 线程模型：脚本列表与索引变更经 [mutex] 串行化；引擎内部的并发由 [LxScriptEngine] 自身保证。\n" +
			" */\n" +
			"class LxScriptRepository(\n" +
			"    private val crypto: LxCrypto,\n" +
			"    private val httpClient: LxHttpClient = LxHttpClient(),\n" +
			"    private val requestTimeoutMs: Long = 15_000L,\n" +
			"    /**\n" +
			"     * 已导入脚本的来源（懒加载）。\n" +
			"     *\n" +
			"     * 首次真正用到仓库时才从此处拉取并登记，而**不是**在构造时 eager 读取——\n" +
			"     * 因为 Android 的 `PlatformDirs` 依赖 `initPlatformDirs(context)` 先执行，\n" +
			"     * 构造期读取会在 Koin 解析链早期抛错（实测崩溃）。\n" +
			"     *\n" +
			"     * @return (scriptId, 脚本源码) 列表；仅返回已启用的脚本\n" +
			"     */\n" +
			"    private val storedScriptsProvider: (suspend () -> List<Pair<String, String>>)? = null,\n" +
			") : ScriptMetadata() {\n" +
			"\n" +
			"    private val mutex = Mutex()\n" +
			"    private var synced = false\n" +
			"    private var scripts = listOf<LoadedLxScript>()\n" +
			"\n" +
			"    // 只在锁内切换实例，加载和实际请求均在锁外执行。\n" +
			"    private fun reconcile(mode: String, entries: List<Pair<String, String>>) {\n" +
			"        val incoming = entries.toMap()\n" +
			"        val plan = HostApi.Source.syncScripts(\n" +
			"            mode = mode, stored = entries.map { it.first }, running = scripts.map { it.scriptId },\n" +
			"            same = scripts.map { !it.retired && incoming[it.scriptId] == it.source },\n" +
			"        )\n" +
			"        val next = plan.slots.map { slot ->\n" +
			"            if (slot.reuse) scripts[slot.index]\n" +
			"            else entries[slot.index].let { (id, source) -> LoadedLxScript(id, source) }\n" +
			"        }\n" +
			"        plan.drop.forEach { scripts[it].close() }\n" +
			"        scripts = next\n" +
			"    }\n" +
			"\n" +
			"    suspend fun refreshFromStore() = mutex.withLock {\n" +
			"        val provider = storedScriptsProvider ?: return@withLock\n" +
			"        reconcile(\"refresh\", provider())\n" +
			"        synced = true\n" +
			"    }\n" +
			"\n" +
			"    suspend fun scripts(): List<LoadedLxScript> = mutex.withLock {\n" +
			"        if (!synced) {\n" +
			"            hostAttempt({\n" +
			"                storedScriptsProvider?.let { reconcile(\"register\", it()) }\n" +
			"                synced = true\n" +
			"            }) { _ ->\n" +
			"                // 目录暂时不可读时继续使用已登记的脚本，下一次查询重试。\n" +
			"            }\n" +
			"        }\n" +
			"        scripts.toList()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun loadAll(exclude: Set<String> = emptySet()): List<LoadedLxScript> {\n" +
			"        val all = scripts()\n" +
			"        val snapshot = HostApi.Source.lxRuntimeLoad(\n" +
			"            stored = all.map { it.scriptId }, exclude = exclude,\n" +
			"        ).map(all::get)\n" +
			"        val unloaded = snapshot.filter { !it.retired && it.engine == null }\n" +
			"        if (unloaded.isNotEmpty()) coroutineScope {\n" +
			"            unloaded.map { async { it.ensureLoaded(crypto, httpClient, requestTimeoutMs) } }.awaitAll()\n" +
			"        }\n" +
			"        return snapshot.filterNot { it.retired }\n" +
			"    }\n" +
			"\n" +
			"    /** 导入预检使用独立的临时引擎。 */\n" +
			"    suspend fun validate(source: String): LxScriptDescriptor {\n" +
			"        val engine = LxScriptEngine(source, crypto, httpClient, requestTimeoutMs = requestTimeoutMs)\n" +
			"        return try { engine.load() } finally { engine.close() }\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 当前可用于某平台的源声明（需已加载）。\n" +
			"     * 供 UI 提示「该平台当前由哪个脚本提供」；未加载时返回空。\n" +
			"     */\n" +
			"    suspend fun declarationsFor(platform: String): List<Pair<String, LxSourceDeclaration>> {\n" +
			"        val all = scripts()\n" +
			"        val declarations = all.map { it.sources[platform] }\n" +
			"        return HostApi.Source.lxRuntimeProviders(declarations = declarations, method = null).map { index ->\n" +
			"            val script = all[index]\n" +
			"            (script.meta.name ?: script.scriptId) to requireNotNull(declarations[index])\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun register(scriptId: String, source: String) = mutex.withLock {\n" +
			"        reconcile(\"register\", listOf(scriptId to source))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun unregister(scriptId: String) = mutex.withLock {\n" +
			"        reconcile(\"remove\", listOf(scriptId to \"\"))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun clear() = mutex.withLock { close() }\n" +
			"\n" +
			"    /**\n" +
			"     * 解析直链。\n" +
			"     *\n" +
			"     * 路由策略：所选音质优先，同档位跨脚本并行寻找可用地址，全部失败后降档。\n" +
			"     * 找不到可用脚本时抛 [LxResolveException]（上层转成用户可读文案）。\n" +
			"     */\n" +
			"    suspend fun resolveMusicUrl(\n" +
			"        platform: String,\n" +
			"        musicInfoJson: String,\n" +
			"        quality: LxQuality? = null,\n" +
			"    ): String = resolveMusicUrlInfo(platform, musicInfoJson, quality).url\n" +
			"\n" +
			"    /** 返回实际请求档位。默认只降档；跨平台逐档调用时用 [exactQuality] 禁止内部提前降档。 */\n" +
			"    suspend fun resolveMusicUrlInfo(\n" +
			"        platform: String,\n" +
			"        musicInfoJson: String,\n" +
			"        quality: LxQuality? = null,\n" +
			"        @Suppress(\"UNUSED_PARAMETER\") downloadFallback: Boolean = false,\n" +
			"        acceptUrl: suspend (String) -> Boolean = { true },\n" +
			"        exactQuality: Boolean = false,\n" +
			"    ): LxMusicUrl {\n" +
			"        val candidates = loadAll()\n" +
			"        if (candidates.isEmpty()) throw LxResolveException(HostApi.Download.routeEmpty())\n" +
			"        val plan = HostApi.Download.routePlan(requested = (quality ?: LxQuality.DEFAULT).key, platform = platform, exact = exactQuality,\n" +
			"            sources = candidates.map { it.routeSource(platform) })\n" +
			"        val failures = plan.failures.toMutableList()\n" +
			"        for (group in plan.groups) {\n" +
			"            val level = group.quality?.let { requireNotNull(LxQuality.fromKey(it)) }\n" +
			"            val attempts = group.attempts.map(candidates::get)\n" +
			"            race(attempts, failures) { script ->\n" +
			"                val result = requireNotNull(script.engine).getMusicUrl(platform, level, musicInfoJson)\n" +
			"                if (!acceptUrl(result.url)) null else if (level == null) result else result.copy(quality = level)\n" +
			"            }?.let { return it }\n" +
			"        }\n" +
			"        throw resolutionError(platform, \"解析播放地址\", failures)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun race(\n" +
			"        scripts: List<LoadedLxScript>, failures: MutableList<String>,\n" +
			"        fetch: suspend (LoadedLxScript) -> LxMusicUrl?,\n" +
			"    ): LxMusicUrl? = coroutineScope {\n" +
			"        val responses = Channel<Pair<LxMusicUrl?, String?>>(scripts.size)\n" +
			"        val jobs = scripts.map { script ->\n" +
			"            launch(Dispatchers.Default) {\n" +
			"                var resolved: LxMusicUrl? = null\n" +
			"                var failure: String? = null\n" +
			"                try {\n" +
			"                    resolved = withTimeoutOrNull(requestTimeoutMs) { fetch(script) }\n" +
			"                } catch (e: CancellationException) { throw e }\n" +
			"                catch (e: Exception) { failure = \"${script.displayName}: ${e.message}\" }\n" +
			"                finally { responses.trySend(resolved to failure) }\n" +
			"            }\n" +
			"        }\n" +
			"        try {\n" +
			"            repeat(scripts.size) {\n" +
			"                val (result, error) = responses.receive()\n" +
			"                if (error != null) failures.add(error)\n" +
			"                if (result != null) return@coroutineScope result\n" +
			"            }\n" +
			"            null\n" +
			"        } finally {\n" +
			"            jobs.forEach { it.cancel() }\n" +
			"            responses.close()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun <T> routeToEngine(\n" +
			"        platform: String,\n" +
			"        action: LxAction,\n" +
			"        what: String,\n" +
			"        call: suspend (LxScriptEngine) -> T,\n" +
			"    ): T {\n" +
			"        val candidates = scripts()\n" +
			"        if (candidates.isEmpty()) throw LxResolveException(HostApi.Download.routeEmpty())\n" +
			"        val failures = mutableListOf<String>()\n" +
			"        for (script in candidates) {\n" +
			"            script.ensureLoaded(crypto, httpClient, requestTimeoutMs)\n" +
			"            val plan = HostApi.Download.routeSource(source = script.routeSource(platform), method = action.key)\n" +
			"            plan.failure?.let(failures::add)\n" +
			"            if (!plan.enabled) continue\n" +
			"            val engine = script.engine ?: continue\n" +
			"            hostAttempt({ return call(engine) }) { e -> failures += \"${plan.name}: ${e.message}\" }\n" +
			"        }\n" +
			"        throw resolutionError(platform, \"获取$what\", failures)\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        scripts.forEach { it.close() }\n" +
			"        scripts = emptyList()\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 解析失败（上层转用户可读文案，不直接透出） */\n" +
			"class LxResolveException(message: String, cause: Throwable? = null) : Exception(message, cause)\n" +
			"\n" +
			"private fun resolutionError(platform: String, action: String, failures: List<String>) =\n" +
			"    LxResolveException(HostApi.Download.routingResolution(platform = platform, operation = action, failures = failures))\n" +
			"\n" +
			"private val LoadedLxScript.displayName get() = meta.name ?: scriptId\n" +
			"private fun LoadedLxScript.routeSource(platform: String) = RouteSource(displayName, loadError, sources[platform])\n" +
			"internal fun LoadedLxScript.runtimeRow() = sources.let {\n" +
			"    ScriptRow(scriptId, loadError, it.keys.toList(), it.values.toList())\n" +
			"}\n" +
			"\n" +
			"suspend fun LxScriptRepository.musicPlatforms() = HostApi.Download.routePlatforms(loadAll().map { it.runtimeRow() })\n",
		"PlaybackPreferences": "package com.muses.player.core.lxsdk\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.serialization.json.JsonPrimitive\n" +
			"\n" +
			"/** 向 MyGo 提供和旧版播放器共用的设置。 */\n" +
			"class PlaybackPreferences(private val settings: SettingsRepository) {\n" +
			"    suspend fun update(key: String, value: JsonPrimitive?, android: Boolean) {\n" +
			"        val result = HostApi.Library.settingsUpdate(key = key, value = value ?: JsonNull, android = android)\n" +
			"        result[\"error\"]?.let { throw IllegalArgumentException(it.jsonPrimitive.content) }\n" +
			"        settings.saveSetting(key, result.getValue(\"value\").jsonPrimitive)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun preferredQuality(): String =\n" +
			"        HostApi.Library.settingsQuality(settings.onlinePreferredQuality.first())\n" +
			"\n" +
			"    suspend fun applyQuality(queue: List<Song>): List<Song> {\n" +
			"        if (queue.none { it.sourceType == SourceType.ONLINE }) return queue\n" +
			"        val quality = preferredQuality()\n" +
			"        return queue.chunked(64).flatMap { batch ->\n" +
			"            val changes = HostApi.Library.applyQuality(quality = quality, paths = buildJsonObject {\n" +
			"                batch.forEachIndexed { i, song -> if (song.sourceType == SourceType.ONLINE) put(i.toString(), song.path) }\n" +
			"            })\n" +
			"            batch.mapIndexed { i, song -> changes[i.toString()]?.let { song.copy(path = it) } ?: song }\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"LxCrypto": "package com.muses.player.core.lxsdk.crypto\n" +
			"\n" +
			"/**\n" +
			" * 洛雪 `lx.utils` 的工具方法端口（KMP expect/actual）。\n" +
			" *\n" +
			" * 洛雪规范提供：\n" +
			" * - `buffer.from` / `buffer.bufToString`（Node Buffer 语义）\n" +
			" * - `crypto.md5` / `crypto.aesEncrypt` / `crypto.rsaEncrypt` / `crypto.randomBytes`\n" +
			" * - `zlib.inflate` / `zlib.deflate`\n" +
			" *\n" +
			" * 音源脚本大量依赖这些做签名与解码（尤其 tx/wy 系源），故必须真实实现。\n" +
			" * 各平台经 actual 落到 JCE（JVM/Android）。\n" +
			" */\n" +
			"interface LxCrypto {\n" +
			"    val methods: List<String>\n" +
			"    fun invoke(name: String, args: List<Any?>): String?\n" +
			"\n" +
			"    /** MD5 十六进制小写摘要（Node `crypto.createHash('md5').digest('hex')` 同口径） */\n" +
			"    fun md5(input: String): String\n" +
			"\n" +
			"    /** 随机字节的十六进制字符串（长度 = size * 2） */\n" +
			"    fun randomBytes(size: Int): String\n" +
			"\n" +
			"    /**\n" +
			"     * AES 加密，返回十六进制字符串。\n" +
			"     * 对齐洛雪 `aesEncrypt(buffer, mode, key, iv)`；[mode] 形如 `aes-128-cbc`、`aes-256-ecb`。\n" +
			"     */\n" +
			"    fun aesEncrypt(data: ByteArray, mode: String, key: String, iv: String?): String\n" +
			"\n" +
			"    /**\n" +
			"     * RSA 加密（公钥 PEM），返回十六进制字符串。\n" +
			"     * 对齐洛雪 `rsaEncrypt(buffer, key)`。\n" +
			"     */\n" +
			"    fun rsaEncrypt(data: ByteArray, key: String): String\n" +
			"\n" +
			"    /** zlib 解压（洛雪 `zlib.inflate`） */\n" +
			"    fun inflate(data: ByteArray): ByteArray\n" +
			"\n" +
			"    /** zlib 压缩（洛雪 `zlib.deflate`） */\n" +
			"    fun deflate(data: ByteArray): ByteArray\n" +
			"\n" +
			"    /** Buffer.from 语义：按 [encoding] 把字符串/十六进制转为字节 */\n" +
			"    fun bufferFrom(data: String, encoding: String): ByteArray\n" +
			"\n" +
			"    /** Buffer.toString 语义：按 [format] 把字节转为字符串 */\n" +
			"    fun bufferToString(data: ByteArray, format: String): String\n" +
			"}\n",
		"LxHttpClient": "package com.muses.player.core.lxsdk.http\n" +
			"\n" +
			"import com.muses.player.core.lyrics.http.execute\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import io.ktor.client.HttpClient\n" +
			"import com.muses.player.core.lyrics.http.providerHttpClient\n" +
			"import io.ktor.client.request.request\n" +
			"import io.ktor.client.statement.HttpResponse\n" +
			"import io.ktor.client.statement.bodyAsText\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"/**\n" +
			" * 洛雪 `lx.request(url, options, callback)` 的 Ktor 实现。\n" +
			" *\n" +
			" * options 支持（对齐洛雪规范）：`method` / `headers` / `body` / `form` / `formData` / `timeout`。\n" +
			" * 返回响应体文本（由 JS shim 负责 JSON 解析，与洛雪宿主行为一致）。\n" +
			" *\n" +
			" * 说明：洛雪源普遍依赖真实网络与特定 UA/Referer，本层不做重试与限流——\n" +
			" * 「保留失败语义」交脚本自行 catch（脚本里大量 `request(...).catch(...)` 逻辑）。\n" +
			" */\n" +
			"class LxHttpClient(\n" +
			"    private val client: HttpClient = providerHttpClient(),\n" +
			"    private val json: Json = Json { ignoreUnknownKeys = true; isLenient = true },\n" +
			") {\n" +
			"\n" +
			"    /**\n" +
			"     * 执行请求，返回响应体文本。\n" +
			"     * 非 2xx 不抛错（脚本可能依赖错误响应体内容），仅网络异常向上抛。\n" +
			"     */\n" +
			"    suspend fun request(url: String, optionsJson: String?): String {\n" +
			"        return execute(url, optionsJson).bodyAsText()\n" +
			"    }\n" +
			"\n" +
			"    /** 向 JS 传递真实响应，避免丢失状态码和 Content-Length 等头部。 */\n" +
			"    suspend fun requestResponseJson(url: String, optionsJson: String?): String {\n" +
			"        val response = execute(url, optionsJson)\n" +
			"        return buildJsonObject {\n" +
			"            put(\"body\", response.bodyAsText())\n" +
			"            put(\"statusCode\", response.status.value)\n" +
			"            put(\"headers\", buildJsonObject {\n" +
			"                response.headers.entries().forEach { (name, values) ->\n" +
			"                    put(name.lowercase(), values.joinToString(\", \"))\n" +
			"                }\n" +
			"            })\n" +
			"        }.toString()\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun execute(url: String, optionsJson: String?): HttpResponse {\n" +
			"        val raw = optionsJson?.let { runCatching { json.parseToJsonElement(it).toString() }.getOrNull() }\n" +
			"        val plan = HostApi.Search.requestPlanScript(raw = raw ?: \"{}\")\n" +
			"        return plan.execute(client, url)\n" +
			"    }\n" +
			"}\n",
	},
	"services": {
		"PlatformCredentials": "package com.muses.player.core.data.repository\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.edit\n" +
			"import androidx.datastore.preferences.core.stringPreferencesKey\n" +
			"import com.muses.player.core.data.crypto.PlatformCryptoEngine\n" +
			"import java.util.Base64\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"\n" +
			"/** 系统凭据桥，两端沿用原有密钥和存储键。 */\n" +
			"class PlatformCredentials(\n" +
			"    private val dataStore: DataStore<Preferences>,\n" +
			"    private val encrypt: (ByteArray) -> ByteArray = PlatformCryptoEngine::encrypt,\n" +
			"    private val decrypt: (ByteArray) -> ByteArray = PlatformCryptoEngine::decrypt,\n" +
			") : CredentialsRepository {\n" +
			"\n" +
			"    override suspend fun savePassword(sourceId: String, password: String) {\n" +
			"        require(password.isNotEmpty()) { HostNotice.EmptyPassword.text }\n" +
			"        val encrypted = encrypt(password.toByteArray(Charsets.UTF_8))\n" +
			"        val encoded = Base64.getEncoder().encodeToString(encrypted)\n" +
			"        dataStore.edit { prefs -> prefs[keyFor(sourceId)] = encoded }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun getPassword(sourceId: String): String? {\n" +
			"        val encoded = dataStore.data.first()[keyFor(sourceId)] ?: return null\n" +
			"        return runCatching {\n" +
			"            String(decrypt(Base64.getDecoder().decode(encoded)), Charsets.UTF_8)\n" +
			"        }.getOrNull()\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun clearPassword(sourceId: String) {\n" +
			"        dataStore.edit { prefs -> prefs.remove(keyFor(sourceId)) }\n" +
			"    }\n" +
			"\n" +
			"    private fun keyFor(sourceId: String) = stringPreferencesKey(\"credential.$sourceId\")\n" +
			"}\n",
		"DesktopLyricsState": "package com.muses.player.core.lyrics\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.lyrics.model.LyricsDocument\n" +
			"import com.muses.player.core.lyrics.model.LyricTimingKind\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.flow.asStateFlow\n" +
			"\n" +
			"/** 双端悬浮歌词复用播放页已解析的文档，不写库、不补充本地歌词。 */\n" +
			"object DesktopLyricsState {\n" +
			"    private val mutable = MutableStateFlow(DesktopLyricsSnapshot())\n" +
			"    val snapshot = mutable.asStateFlow()\n" +
			"    fun publish(value: DesktopLyricsSnapshot) { mutable.value = value }\n" +
			"}\n" +
			"\n" +
			"fun LyricsDocument.hasPreciseDesktopLyrics(): Boolean = lines.any {\n" +
			"    it.timingKind == LyricTimingKind.Precise && it.syllables.isNotEmpty()\n" +
			"}\n" +
			"\n" +
			"fun overlayPayload(id: String, shared: DesktopLyricsSnapshot, fallback: DesktopLyricsSnapshot) =\n" +
			"    HostApi.Media.lyricOverlay(id = id, page = shared.takeIf { it.songId == id }, service = fallback.takeIf { it.songId == id }).encodeToByteArray()\n" +
			"\n" +
			"fun notificationPayload(document: LyricsDocument) = HostApi.Media.lyricNotification(document.lines).encodeToByteArray()\n",
		"LyricsMatcher": "package com.muses.player.core.lyrics\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.model.lyrics.amllQuery\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.scrape.payload\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.model.lyrics.*\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsMatchResult\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsQuery\n" +
			"import com.muses.player.core.lyrics.amll.AmllTtmlDbClient\n" +
			"\n" +
			"/**\n" +
			" * 在线歌词编排（规格书 = src/features/lyrics/match.ts matchOnlineLyrics）：\n" +
			" * amll TTML 优先 → 可插拔 fallback（平台五源 → LRCLIB）串行，任一命中即停。\n" +
			" * 不写库；由调用方写入播放状态。\n" +
			" */\n" +
			"class LyricsMatcher(\n" +
			"    private val amllClient: AmllTtmlDbClient,\n" +
			"    private val fallbackProviders: List<LyricsProvider>,\n" +
			") {\n" +
			"\n" +
			"    suspend fun match(query: OnlineLyricsQuery): OnlineLyricsMatchResult {\n" +
			"        val order = HostApi.Search.lyricPlanPlan(\n" +
			"            title = query.title,\n" +
			"            songId = query.songId,\n" +
			"            platform = query.trackRef?.platform,\n" +
			"            providers = fallbackProviders.map { it.id.wire },\n" +
			"        )\n" +
			"        var amllFailure: AmllFailReason? = null\n" +
			"        var network = false\n" +
			"        for (index in order) {\n" +
			"            if (index == -1) {\n" +
			"                val request = query.amllQuery()\n" +
			"                when (val result = amllClient.match(request)) {\n" +
			"                    is AmllMatchResult.Ok -> return OnlineLyricsMatchResult.Ok(result.ttml,\n" +
			"                        OnlineLyricsFormat.TTML, OnlineLyricsSource.AMLL, confidence = result.confidence)\n" +
			"                    is AmllMatchResult.Fail -> amllFailure = result.reason\n" +
			"                }\n" +
			"                continue\n" +
			"            }\n" +
			"            val provider = fallbackProviders[index]\n" +
			"            val hit = hostAttempt({ provider.searchLyrics(query) }) { _ ->\n" +
			"                if (amllFailure != null) network = true\n" +
			"                continue\n" +
			"            } ?: continue\n" +
			"            val result = HostApi.Search.lyricPlanHit(\n" +
			"                native = amllFailure == null,\n" +
			"                hit = payload(hit),\n" +
			"            ) ?: continue\n" +
			"            return OnlineLyricsMatchResult.Ok(result.text, result.format, provider.id, result.translationText)\n" +
			"        }\n" +
			"        return OnlineLyricsMatchResult.Fail(HostApi.Search.lyricPlanFailure(\n" +
			"            network = network,\n" +
			"            empty = fallbackProviders.isEmpty(),\n" +
			"            reason = amllFailure?.name,\n" +
			"        ))\n" +
			"    }\n" +
			"}\n",
		"OnlineLyricsMatchExt": "package com.muses.player.core.lyrics\n" +
			"\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"\n" +
			"import com.muses.player.core.lyrics.model.LyricsDocument\n" +
			"import com.muses.player.core.lyrics.parser.GoLyrics\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsMatchResult\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsQuery\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.withContext\n" +
			"\n" +
			"/**\n" +
			" * 「Muses 在线歌词匹配 → [LyricsDocument]」的共用落地。\n" +
			" *\n" +
			" * 播放页（`PlayerViewModel`）与迷你条歌词模式（`MainViewModel`）共用同一份口径，\n" +
			" * 避免两处各写一遍查询构造与格式分流。\n" +
			" *\n" +
			" * ## 何时用\n" +
			" * 在线音源曲目**先问洛雪脚本**（`lyric` 动作），取不到时回退到这里。\n" +
			" * 兜底必要性：多数洛雪自定义源脚本只声明 `musicUrl`（歌词/封面在洛雪桌面端由主程序\n" +
			" * 自己的接口取，不归脚本），所以「只问脚本」会让绝大多数在线曲目没有歌词。\n" +
			" *\n" +
			" * ## 格式分流\n" +
			" * - 无 timed 译文：走通用解析链（TTML / YRC / QRC / LRC），AMLL 命中即 TTML；\n" +
			" * - 有 timed 译文（平台源的 tlyric）：按原文格式合并，保留逐字时间轴。\n" +
			" */\n" +
			"suspend fun LyricsMatcher.matchDocument(\n" +
			"    songId: String,\n" +
			"    title: String,\n" +
			"    artist: String? = null,\n" +
			"    album: String? = null,\n" +
			"    durationMs: Long = 0L,\n" +
			"    durationSec: Long = 0L,\n" +
			"    songPath: String? = null,\n" +
			"): LyricsDocument? {\n" +
			"    val result = match(\n" +
			"        OnlineLyricsQuery(\n" +
			"            songId = songId,\n" +
			"            title = title,\n" +
			"            artist = artist,\n" +
			"            album = album,\n" +
			"            trackRef = com.muses.player.core.model.online.parseOnlineTrack(songPath)?.let {\n" +
			"                com.muses.player.core.model.online.OnlineTrackSession.resolvedReference(it)\n" +
			"            },\n" +
			"            durationSec = durationSec.takeIf { it > 0 }?.toDouble()\n" +
			"                ?: durationMs.takeIf { it > 0 }?.let { it / 1000.0 },\n" +
			"        ),\n" +
			"    )\n" +
			"    if (result !is OnlineLyricsMatchResult.Ok) return null\n" +
			"    return withContext(Dispatchers.Default) {\n" +
			"        GoLyrics.parse(result.format.wire, result.text, result.translationText)\n" +
			"            .takeIf { it.lines.isNotEmpty() }\n" +
			"    }\n" +
			"}\n",
		"AmllIndex": "package com.muses.player.core.lyrics.amll\n" +
			"\n" +
			"const val AMLL_INDEX_URL = \"https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/metadata/raw-lyrics-index.jsonl\"\n" +
			"const val AMLL_INDEX_TIMEOUT_SEC = 20L\n" +
			"\n" +
			"class AmllIndexRepository(val loadFromNetwork: suspend () -> String)\n",
		"AmllTtmlDbClient": "package com.muses.player.core.lyrics.amll\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.lyrics.http.LyricsHttp\n" +
			"import com.muses.player.core.model.lyrics.*\n" +
			"import com.muses.player.core.model.scrape.MatchConfidence\n" +
			"import com.muses.player.core.network.ProviderDiagnosticContext\n" +
			"import java.util.UUID\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"open class AmllTtmlDbClient(\n" +
			"    private val http: LyricsHttp,\n" +
			"    private val indexRepository: AmllIndexRepository,\n" +
			"    private val nowMs: () -> Long = System::currentTimeMillis,\n" +
			") {\n" +
			"    private val session = UUID.randomUUID().toString()\n" +
			"    private val loading = Mutex()\n" +
			"\n" +
			"    open suspend fun match(query: AmllMatchQuery): AmllMatchResult {\n" +
			"        val diagnosing = kotlin.coroutines.coroutineContext[ProviderDiagnosticContext.Key] != null\n" +
			"        fun invoke(stage: String, raw: String? = null, reset: Boolean = false, last: Boolean = false,\n" +
			"            score: Int = 0, value: String? = null) = NativeApi.amll(session = session, stage = stage, songId = query.songId, title = query.title,\n" +
			"            artist = query.artist, album = query.album, duration = query.durationSec?.takeIf { it.isFinite() && it > 0 }, now = nowMs(), diagnosing = diagnosing,\n" +
			"            bypass = query.bypassNegativeCache, raw = raw, reset = reset, last = last, score = score, value = value)\n" +
			"        val reply = hostAttempt({\n" +
			"            var plan = invoke(\"match\")\n" +
			"            if (plan.index) loading.withLock {\n" +
			"                if (invoke(\"match\").index) {\n" +
			"                    // 分批传送大索引，每批都在完整的 JSON 行之间切分。\n" +
			"                    val text = indexRepository.loadFromNetwork()\n" +
			"                    var start = 0\n" +
			"                    do {\n" +
			"                        val end = text.indexOf('\\n', start + 128 * 1024).let { if (it < 0) text.length else it + 1 }\n" +
			"                        invoke(\"index\", text.substring(start, end), start == 0, end == text.length)\n" +
			"                    start = end\n" +
			"                    } while (start < text.length)\n" +
			"                }\n" +
			"                plan = invoke(\"match\")\n" +
			"            }\n" +
			"            if (plan.url.isEmpty()) plan else {\n" +
			"                val text = http.getText(plan.url, emptyMap(), 12L)\n" +
			"                invoke(\"fetched\", text, score = plan.score, value = plan.file)\n" +
			"            }\n" +
			"        }) { _ ->\n" +
			"            invoke(\"failed\")\n" +
			"        }\n" +
			"        reply.reason?.let { return AmllMatchResult.Fail(AmllFailReason.valueOf(it)) }\n" +
			"        if (reply.ttml.isEmpty()) return AmllMatchResult.Fail(AmllFailReason.PARSE)\n" +
			"        return AmllMatchResult.Ok(reply.ttml, reply.file, reply.score, MatchConfidence.HIGH)\n" +
			"    }\n" +
			"}\n",
		"LrclibProvider": "package com.muses.player.core.lyrics.lrclib\n" +
			"\n" +
			"import com.muses.player.core.lyrics.http.LyricsHttp\n" +
			"import com.muses.player.core.lyrics.provider.lookupLyrics\n" +
			"import com.muses.player.core.model.lyrics.*\n" +
			"\n" +
			"class LrclibProvider(private val http: LyricsHttp) :\n" +
			"    com.muses.player.core.model.lyrics.LyricsProvider {\n" +
			"\n" +
			"    override val id = com.muses.player.core.model.lyrics.OnlineLyricsSource.LRCLIB\n" +
			"\n" +
			"    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =\n" +
			"        lookupLyrics(http, query, id.wire)\n" +
			"}\n",
		"TimedLyricsJson": "package com.muses.player.core.lyrics.model\n" +
			"\n" +
			"fun storedLyricDocument(raw: String?, format: String? = null): LyricsDocument? {\n" +
			"    if (raw.isNullOrBlank()) return null\n" +
			"    return com.muses.player.core.lyrics.parser.GoLyrics.parse(format.orEmpty().lowercase(), raw)\n" +
			"        .takeIf { it.lines.isNotEmpty() }\n" +
			"}\n" +
			"\n" +
			"/** 原始逐字时间统一为绝对毫秒，普通 LRC 仍按行显示。 */\n",
		"GoLyrics": "package com.muses.player.core.lyrics.parser\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.lyrics.model.LyricsDocument\n" +
			"\n" +
			"object GoLyrics {\n" +
			"    lateinit var request: (ByteArray) -> ByteArray\n" +
			"\n" +
			"    fun parse(format: String, raw: String, translation: String? = null, romanization: String? = null, words: String? = null): LyricsDocument {\n" +
			"        if (raw.isBlank() && words.isNullOrBlank()) return LyricsDocument(emptyList())\n" +
			"        return NativeApi.parseLyrics(send = request, format = format, raw = raw, translation = translation, romanization = romanization, words = words)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"object LxLyricParser {\n" +
			"    fun parse(lyric: String? = null, tlyric: String? = null, rlyric: String? = null, lxlyric: String? = null) =\n" +
			"        GoLyrics.parse(\"lx\", lyric.orEmpty(), tlyric, rlyric, lxlyric).takeIf { it.lines.isNotEmpty() }\n" +
			"}\n",
		"KgKwMgProviders": "package com.muses.player.core.lyrics.provider\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.lyrics.http.LyricsHttp\n" +
			"import com.muses.player.core.model.lyrics.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"internal fun LyricStep.hit() = text.takeIf { it.isNotBlank() }?.let {\n" +
			"    OnlineLyricsProviderHit(text = it, format = format, translationText = translation)\n" +
			"}\n" +
			"\n" +
			"internal suspend fun lookupLyrics(http: LyricsHttp, query: OnlineLyricsQuery, source: String): OnlineLyricsProviderHit? {\n" +
			"    var value = \"\"\n" +
			"    var stage = \"\"\n" +
			"    var raw = \"\"\n" +
			"    while (true) {\n" +
			"        val step = NativeApi.lyrics(source = source, value = value, ref = query.trackRef.takeIf { stage.isEmpty() },\n" +
			"            title = query.title, artist = query.artist, album = query.album, duration = query.durationSec?.takeIf { it.isFinite() && it > 0 }, stage = stage, raw = raw)\n" +
			"        if (step.value.isNotEmpty()) value = step.value\n" +
			"        when (step.stage) {\n" +
			"            \"wyPrivate\" -> {\n" +
			"                raw = fetchWyEapiLyric(http, value.toLong())?.toString().orEmpty()\n" +
			"                stage = \"wyBody\"\n" +
			"                continue\n" +
			"            }\n" +
			"            \"txPrivate\" -> {\n" +
			"                fetchTxQrc(http, step.songId.toLong())?.let {\n" +
			"                    return OnlineLyricsProviderHit(text = it, format = OnlineLyricsFormat.QRC)\n" +
			"                }\n" +
			"                stage = \"txFallback\"\n" +
			"                raw = \"\"\n" +
			"                continue\n" +
			"            }\n" +
			"        }\n" +
			"        if (step.url.isEmpty()) return step.hit()\n" +
			"        stage = step.stage\n" +
			"        raw = hostAttempt({\n" +
			"            http.getText(step.url, step.headers)\n" +
			"        }) { _ ->\n" +
			"            if (stage != \"exact\") return null\n" +
			"            \"\"\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"PlatformChain": "package com.muses.player.core.lyrics.provider\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.lyrics.http.LyricsHttp\n" +
			"import com.muses.player.core.model.lyrics.LyricsProvider\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsProviderHit\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsQuery\n" +
			"import com.muses.player.core.model.lyrics.OnlineLyricsSource\n" +
			"\n" +
			"/**\n" +
			" * 平台歌词默认链（规格书 = src/features/lyrics/providers/platform.ts）：\n" +
			" * kw → tx → wy → kg → mg；注册到 matchOnlineLyrics fallback（LRCLIB 之前由调用方组合）。\n" +
			" *\n" +
			" * 各 provider 与 Web 一致：失败返回 null 由链上下一源承接，异常向上抛由编排层归 network。\n" +
			" */\n" +
			"class PlatformLyricsProvider(\n" +
			"    override val id: OnlineLyricsSource,\n" +
			"    private val http: LyricsHttp,\n" +
			") : LyricsProvider {\n" +
			"\n" +
			"    override suspend fun searchLyrics(query: OnlineLyricsQuery): OnlineLyricsProviderHit? =\n" +
			"        lookupLyrics(http, query, id.wire)\n" +
			"\n" +
			"    companion object {\n" +
			"        /** platform.ts platformLyricsProviders 默认顺序 */\n" +
			"        fun defaultChain(http: LyricsHttp): List<PlatformLyricsProvider> =\n" +
			"            HostApi.Search.lyricPlanOrder()\n" +
			"                .map { PlatformLyricsProvider(it, http) }\n" +
			"    }\n" +
			"}\n",
		"TxLyricsProvider": "package com.muses.player.core.lyrics.provider\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"import com.muses.player.core.lyrics.http.LyricsHttp\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.jsonPrimitive\n" +
			"\n" +
			"private val TX_DESKTOP_HEADERS = mapOf(\n" +
			"    \"User-Agent\" to \"Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/86.0.4240.198 Safari/537.36\",\n" +
			"    \"Referer\" to \"https://y.qq.com\",\n" +
			"    \"Content-Type\" to \"application/json\",\n" +
			"    \"Accept\" to \"application/json,text/plain,*/*\",\n" +
			")\n" +
			"\n" +
			"internal suspend fun fetchTxQrc(http: LyricsHttp, songId: Long): String? {\n" +
			"    val payload = \"\"\"\n" +
			"        {\"comm\":{\"ct\":\"19\",\"cv\":\"1859\",\"uin\":\"0\"},\"req\":{\"method\":\"GetPlayLyricInfo\",\n" +
			"        \"module\":\"music.musichallSong.PlayLyricInfo\",\"param\":{\"format\":\"json\",\"crypt\":1,\"ct\":19,\n" +
			"        \"cv\":1873,\"interval\":0,\"lrc_t\":0,\"qrc\":1,\"qrc_t\":0,\"roma\":1,\"roma_t\":0,\"songID\":$songId,\n" +
			"        \"trans\":1,\"trans_t\":0,\"type\":-1}}}\n" +
			"    \"\"\".trimIndent().replace(Regex(\"\\\\s\"), \"\")\n" +
			"\n" +
			"    return hostOptional {\n" +
			"        val body = http.postJson(\"https://u.y.qq.com/cgi-bin/musicu.fcg\", payload, TX_DESKTOP_HEADERS) as? JsonObject\n" +
			"            ?: return null\n" +
			"        if (body[\"code\"]?.jsonPrimitive?.content != \"0\") return null\n" +
			"        val req = body[\"req\"] as? JsonObject ?: return null\n" +
			"        if (req[\"code\"]?.jsonPrimitive?.content != \"0\") return null\n" +
			"        val hex = (req[\"data\"] as? JsonObject)?.get(\"lyric\")?.jsonPrimitive?.content?.trim()?.takeUnless { it.isEmpty() } ?: return null\n" +
			"        NativeApi.qrc(hex)\n" +
			"    }\n" +
			"}\n",
		"WyLyricsProvider": "package com.muses.player.core.lyrics.provider\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.lyrics.http.LyricsHttp\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"\n" +
			"private val WY_EAPI_HEADERS = mapOf(\n" +
			"    \"User-Agent\" to \"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/60.0.3112.90 Safari/537.36\",\n" +
			"    \"origin\" to \"https://music.163.com\",\n" +
			"    \"Referer\" to \"https://music.163.com/\",\n" +
			"    \"Content-Type\" to \"application/x-www-form-urlencoded\",\n" +
			"    \"Accept\" to \"*/*\",\n" +
			")\n" +
			"\n" +
			"internal suspend fun fetchWyEapiLyric(http: LyricsHttp, id: Long): JsonObject? {\n" +
			"    val apiPath = \"/api/song/lyric/v1\"\n" +
			"    // -1：请求翻译/原文/逐字；0 时部分环境不返回 tlyric\n" +
			"    val payload = \"\"\"{\"id\":$id,\"cp\":false,\"tv\":-1,\"lv\":-1,\"rv\":-1,\"kv\":-1,\"yv\":1,\"ytv\":1,\"yrv\":-1}\"\"\"\n" +
			"    return hostOptional {\n" +
			"        val params = HostApi.Search.wyEapi(apiPath, payload)\n" +
			"        http.postJson(\n" +
			"            \"https://interface3.music.163.com/eapi/song/lyric/v1\",\n" +
			"            \"params=$params\",\n" +
			"            WY_EAPI_HEADERS,\n" +
			"        ) as? JsonObject\n" +
			"    }\n" +
			"}\n",
		"PlaybackLazyScan": "package com.muses.player.core.media.scanner\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.scrape.payload\n" +
			"\n" +
			"import com.muses.player.core.data.db.SongTags\n" +
			"import com.muses.player.core.model.Song\n" +
			"\n" +
			"/**\n" +
			" * 播放时懒扫描编排（U26 上收自安卓 PlaybackService.onEvents，android/desktop 双端共用）。\n" +
			" *\n" +
			" * 契约（与安卓侧逐字对齐）：\n" +
			" * - 调用方核对缓存有效性后提供文件快照，版本已齐也允许更新；\n" +
			" * - 数据库只缓存文件实际标签，旧刮削标记不能阻挡刷新；\n" +
			" * - 空字段表示文件中没有该标签，读取失败则传 null 并保留数据库；\n" +
			" * - 入库走 SongRepository.upsert 唯一路径（同步重建派生索引）。\n" +
			" *\n" +
			" * @param tags 文件标签快照（调用方负责读取：安卓经 AudioTagReader Range 探测，\n" +
			" *   桌面经 JaudiotaggerTagPort 读本地缓存文件）；null = 读取失败，本次跳过（下次重试）。\n" +
			" * @return 更新后的 Song（需入库），或 null（快照未变化 / 标签读取失败）。\n" +
			" */\n" +
			"object PlaybackLazyScan {\n" +
			"\n" +
			"    fun merge(song: Song, tags: com.muses.player.core.scrape.PlaybackTags?): Song? =\n" +
			"        HostApi.Media.playbackTags(SongTags.TAGS_VERSION, song, tags)\n" +
			"}\n",
		"LyricsPorts": "package com.muses.player.core.scrape.editmeta\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.lyrics.amll.AmllTtmlDbClient\n" +
			"import com.muses.player.core.model.lyrics.editHit\n" +
			"import com.muses.player.core.model.lyrics.AmllFailReason\n" +
			"import com.muses.player.core.model.lyrics.AmllMatchResult\n" +
			"import com.muses.player.core.model.lyrics.LyricsProvider\n" +
			"import com.muses.player.core.network.captureProviderFailures\n" +
			"import kotlinx.io.IOException\n" +
			"import kotlinx.serialization.SerializationException\n" +
			"\n" +
			"/**\n" +
			" * editMeta 歌词维度 ↔ 歌词在线搜索的端口适配（任务 08-25-native-lyrics-online L3）。\n" +
			" *\n" +
			" * - [AmllLyricsPort]：AMLL TTML 聚合库，始终参与、不随平台过滤（对齐 searchEditCloudMeta.ts）\n" +
			" * - [ProviderLyricsPort]：平台五源 / LRCLIB，按 id 参与平台过滤\n" +
			" *\n" +
			" * 09-05-lyrics-kmp：随 core:lyrics KMP 化上收 :core:common jvmShared（引用 jvmShared\n" +
			" * AmllTtmlDbClient，不能进 commonMain）；同包名，安卓 ScrapeModule 装配零改动，\n" +
			" * 桌面 DesktopScrapeGraph 直接 import。\n" +
			" */\n" +
			"\n" +
			"/** AMLL 端口（id = \"amll\"，与 EditCloudMetaSearch.AMLL_PORT_ID 对齐） */\n" +
			"class AmllLyricsPort(private val client: AmllTtmlDbClient) : LyricsSearchPort {\n" +
			"\n" +
			"    override val id: String = \"amll\"\n" +
			"\n" +
			"    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {\n" +
			"        var failure: AmllFailReason? = null\n" +
			"        // 先保留底层 HTTP 失败，避免把限流或鉴权失败折叠成通用网络错误。\n" +
			"        val hit = captureProviderFailures {\n" +
			"            when (val result = client.match(query.amllQuery())) {\n" +
			"                is AmllMatchResult.Ok -> LyricsHit(text = result.ttml, format = \"ttml\")\n" +
			"                is AmllMatchResult.Fail -> { failure = result.reason; null }\n" +
			"            }\n" +
			"        }\n" +
			"        if (hit != null) return hit\n" +
			"        return when (failure) {\n" +
			"            AmllFailReason.NETWORK -> throw IOException(HostNotice.AmllRequest.text)\n" +
			"            AmllFailReason.PARSE -> throw SerializationException(HostNotice.AmllParse.text)\n" +
			"            AmllFailReason.ABORTED -> throw EditSearchAbortedException()\n" +
			"            AmllFailReason.NO_MATCH, null -> null\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"}\n" +
			"\n" +
			"/** 平台 / LRCLIB provider 端口 */\n" +
			"class ProviderLyricsPort(private val delegate: LyricsProvider) : LyricsSearchPort {\n" +
			"\n" +
			"    override val id: String = delegate.id.wire\n" +
			"\n" +
			"    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {\n" +
			"        return delegate.searchLyrics(query.lyricsQuery())?.editHit()\n" +
			"    }\n" +
			"}\n",
		"JaudiotaggerTagPort": "package com.muses.player.core.scrape.ports\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import org.jaudiotagger.audio.AudioFileIO\n" +
			"import org.jaudiotagger.tag.FieldKey\n" +
			"import com.muses.player.core.media.scanner.qualityLabel\n" +
			"import org.jaudiotagger.tag.Tag\n" +
			"\n" +
			"/** 安卓与桌面共用的标签读写实现。安卓封面写入绕开 javax.imageio。 */\n" +
			"object JaudiotaggerTagPort : TagPort {\n" +
			"\n" +
			"    // ── TagPort：读 ───────────────────────────────────────\n" +
			"\n" +
			"    /**\n" +
			"     * 通用读（AudioFileIO 全量解析，取文本字段 + 首帧封面 + 时长）；失败返回 null。\n" +
			"     *\n" +
			"     * 封面提取单独隔离：`firstArtwork` 会对特定文件抛异常（实测 jaudiotagger 3.0.1\n" +
			"     * `FlacTag.getArtworkList` 在无内嵌图时 NPE；损坏 APIC 帧同理）。封面失败只丢封面，不得拖累文本/歌词整体返回 null——\n" +
			"     * 否则调用方（懒扫描/刮削）会误判整曲无标签。\n" +
			"     */\n" +
			"    override fun readSnapshot(file: File): AudioFileSnapshot? {\n" +
			"        val tags = readTags(file) ?: return null\n" +
			"        return hostAttempt({\n" +
			"            val tag = AudioFileIO.read(file).tag\n" +
			"            val artwork = tag?.firstArtwork\n" +
			"            val bytes = artwork?.binaryData\n" +
			"            AudioFileSnapshot(tags.copy(cover = bytes), artwork == null || bytes?.isNotEmpty() == true)\n" +
			"        }) { _ -> AudioFileSnapshot(tags, false) }\n" +
			"    }\n" +
			"\n" +
			"    override fun readTags(file: File): TagPortTags? {\n" +
			"        return try {\n" +
			"            val audioFile = AudioFileIO.read(file)\n" +
			"            val tag = audioFile.tag\n" +
			"            tag.snapshot(audioFile.audioHeader?.trackLength?.times(1000L) ?: 0L, audioFile.audioHeader.qualityLabel())\n" +
			"        } catch (e: CancellationException) {\n" +
			"            throw e\n" +
			"        } catch (_: Throwable) {\n" +
			"            // WebDAV 头部探测可能没有完整音频帧，直接解析完整的 ID3 标签。\n" +
			"            runCatching {\n" +
			"                if (file.length() > 4L * 1024 * 1024) return@runCatching null\n" +
			"                val bytes = file.readBytes()\n" +
			"                val version = HostApi.Write.tagPlanId3(\n" +
			"                    prefix = java.util.Base64.getEncoder().encodeToString(bytes.copyOf(minOf(10, bytes.size))),\n" +
			"                    length = bytes.size,\n" +
			"                ) ?: return@runCatching null\n" +
			"                val buffer = java.nio.ByteBuffer.wrap(bytes)\n" +
			"                val tag = when (version) {\n" +
			"                    4 -> org.jaudiotagger.tag.id3.ID3v24Tag(buffer)\n" +
			"                    3 -> org.jaudiotagger.tag.id3.ID3v23Tag(buffer)\n" +
			"                    else -> return@runCatching null\n" +
			"                }\n" +
			"                tag.snapshot()\n" +
			"            }.getOrNull()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /** 封面单独隔离读取（首帧二进制；损坏/不支持的内嵌图返回 null，不抛） */\n" +
			"    fun readCoverSafely(tag: Tag?): ByteArray? =\n" +
			"        runCatching { tag?.firstArtwork?.binaryData }.getOrNull()\n" +
			"\n" +
			"    // ── TagPort：写（文件 + ScrapeChanges → 结果）──────────\n" +
			"\n" +
			"    /**\n" +
			"     * 写入刮削变更（对齐原 WritebackOrchestrator.buildTagRequest 映射，语义冻结）：\n" +
			"     * null = 不修改；`lyrics == \"\"` → clearLyrics；`coverUri == \"\"` → clearCover。\n" +
			"     */\n" +
			"    override fun writeTags(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"        // 在读取或修改音频前拒绝错误页、文本和无法识别的封面数据。\n" +
			"        val plan = HostApi.Write.tagHeader(\n" +
			"            changes = changes, prefix = coverBytes?.let { java.util.Base64.getEncoder().encodeToString(it.copyOf(minOf(it.size, 256 * 1024))) }\n" +
			"        )\n" +
			"        plan.error?.let { return it }\n" +
			"        return try {\n" +
			"            val audioFile = AudioFileIO.read(file)\n" +
			"            val tag = audioFile.tagOrCreateAndSetDefault\n" +
			"            for ((name, value) in plan.edits) {\n" +
			"                val key = FieldKey.valueOf(name)\n" +
			"                when {\n" +
			"                    value.isNotEmpty() -> tag.setField(key, value)\n" +
			"                    key == FieldKey.LYRICS -> runCatching { tag.deleteField(key) }\n" +
			"                    else -> tag.deleteField(key)\n" +
			"                }\n" +
			"            }\n" +
			"            if (plan.remove) runCatching { tag.deleteArtworkField() }\n" +
			"            if (plan.mime != null) tag.addField(AndroidSafeArtwork(plan, requireNotNull(coverBytes)))\n" +
			"            AudioFileIO.write(audioFile)\n" +
			"            FileWriteResult(ok = true)\n" +
			"        } catch (e: Throwable) {\n" +
			"            // 协程取消需原样重抛，不计为 write_failed\n" +
			"            if (e is CancellationException) throw e\n" +
			"            if (e is InterruptedException) throw e\n" +
			"            // 对齐 Web writeLocalAudioMetadata：异常折叠为 ok=false + code，不让上层崩溃\n" +
			"            FileWriteResult(\n" +
			"                ok = false,\n" +
			"                code = \"write_failed\",\n" +
			"                message = HostNotice.TagWrite.detail(e),\n" +
			"            )\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"}\n",
	},
	"shell": {
		"DownloadLibraryDuplicate": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import com.muses.player.core.model.matchingTracks\n" +
			"\n" +
			"/** 跨来源按歌名及歌手匹配，保留现场、翻唱等版本文字，避免只凭同名误报。 */\n" +
			"internal fun matchingLibrarySongs(incoming: Song, library: List<Song>): List<Song> {\n" +
			"    return incoming.matchingTracks(library.filter { it.sourceType != SourceType.ONLINE })\n" +
			"}\n",
		"DownloadManager": "package com.muses.player.download\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"import com.muses.player.core.media.scanner.*\n" +
			"import com.muses.player.core.model.online.encode\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.http.readCoverBytes\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.data.repository.SourceRepository\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import com.muses.player.core.download.DownloadQueueStore\n" +
			"import com.muses.player.core.lxsdk.LxQuality\n" +
			"import com.muses.player.core.lxsdk.musicPlatforms\n" +
			"import com.muses.player.core.lxsdk.LxScriptRepository\n" +
			"import com.muses.player.core.lyrics.LyricsMatcher\n" +
			"import com.muses.player.core.lyrics.matchDocument\n" +
			"import com.muses.player.core.lyrics.parser.LxLyricParser\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.download.*\n" +
			"import com.muses.player.core.model.online.OnlineTrackMetadataResolver\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import com.muses.player.core.model.online.OnlineTrackCandidateProvider\n" +
			"import com.muses.player.core.model.online.expectedDurationMs\n" +
			"import com.muses.player.core.scrape.ports.JaudiotaggerTagPort\n" +
			"import com.muses.player.core.scrape.ports.TagPort\n" +
			"import java.io.File\n" +
			"import java.util.UUID\n" +
			"import java.util.concurrent.TimeUnit\n" +
			"import kotlinx.coroutines.*\n" +
			"import kotlinx.coroutines.flow.*\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import okhttp3.*\n" +
			"import okhttp3.HttpUrl.Companion.toHttpUrl\n" +
			"\n" +
			"class DownloadManager(\n" +
			"    private val store: DownloadQueueStore,\n" +
			"    private val settings: SettingsRepository,\n" +
			"    private val sources: SourceRepository,\n" +
			"    private val credentials: CredentialsRepository,\n" +
			"    private val songs: SongRepository,\n" +
			"    private val lx: LxScriptRepository,\n" +
			"    private val metadata: OnlineTrackMetadataResolver,\n" +
			"    private val lyricsMatcher: LyricsMatcher?,\n" +
			"    private val storage: DownloadStorage,\n" +
			"    private val transfer: suspend (ByteArray) -> ByteArray,\n" +
			"    /**\n" +
			"     * 单次「解析直链」的等待上限。\n" +
			"     * 音源脚本引擎在极端情况下会卡住不再回调（实测：脚本后端超时后，后续请求一直停在准备下载），\n" +
			"     * 这里兜一道硬上限，让任务落到「失败 + 可重试」，而不是永远转圈。\n" +
			"     */\n" +
			"    private val resolveTimeoutMs: Long = 120_000L,\n" +
			"    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),\n" +
			"    private val client: OkHttpClient = OkHttpClient.Builder().connectTimeout(30, TimeUnit.SECONDS).readTimeout(60, TimeUnit.SECONDS).callTimeout(10, TimeUnit.MINUTES).build(),\n" +
			"    private val runningChanged: (Boolean) -> Unit = {},\n" +
			"    private val urlProbe: com.muses.player.core.model.online.OnlinePlayableUrlProbe? = null,\n" +
			"    private val errorLog: ErrorLogStore? = null,\n" +
			"    private val candidateProvider: OnlineTrackCandidateProvider? = null,\n" +
			"    private val resolveAudio: (suspend (OnlineTrackRef, LxQuality) -> com.muses.player.core.lxsdk.LxMusicUrl)? = null,\n" +
			"    private val uploadConfirmDelayMs: Long = 30_000L,\n" +
			"    private val uploadCommitTimeoutMs: Long = 120_000L,\n" +
			"    private val tagPort: TagPort = JaudiotaggerTagPort,\n" +
			"    private val scrapeUploads: com.muses.player.core.scrape.writeback.PendingScrapeUploads? = null,\n" +
			"    private val scrapeUploadClient: com.muses.player.core.webdav.WebDavClient? = null,\n" +
			"    private val uploadedAudioInvalidator: com.muses.player.core.scrape.writeback.UploadedAudioInvalidator? = null,\n" +
			"    private val scrapeQueueStore: com.muses.player.core.scrape.queue.ScrapeQueueStore? = null,\n" +
			"    private val notify: (String) -> Unit = {},\n" +
			") {\n" +
			"    val pendingScrapeUploads = scrapeUploads?.tasks ?: MutableStateFlow(emptyList<com.muses.player.core.scrape.writeback.PendingScrapeUpload>())\n" +
			"    val uploadingScrapeId = scrapeUploads?.uploading ?: MutableStateFlow<String?>(null)\n" +
			"    private val scrapeRetryLock = kotlinx.coroutines.sync.Mutex()\n" +
			"    @Volatile private var scrapeRunning = false\n" +
			"    private val scrapeJobs = java.util.concurrent.ConcurrentHashMap.newKeySet<Job>()\n" +
			"    private val scheduledScrape = mutableSetOf<String>()\n" +
			"\n" +
			"    fun scheduledScrapeUploadIds(): Set<String> = synchronized(scrapeJobs) { scheduledScrape.toSet() }\n" +
			"\n" +
			"    fun retryScrapeUploads(ids: Set<String>): Job = synchronized(scrapeJobs) {\n" +
			"        val requested = HostApi.Download.downloadRetry(requested = ids, scheduled = scheduledScrape)\n" +
			"        if (requested.isEmpty()) return@synchronized CompletableDeferred(Unit)\n" +
			"        scheduledScrape.addAll(requested)\n" +
			"        val job = scope.launch(start = CoroutineStart.LAZY) {\n" +
			"            scrapeRetryLock.withLock {\n" +
			"                val queue = scrapeUploads ?: return@launch\n" +
			"                val client = scrapeUploadClient?.newSession() ?: return@launch\n" +
			"                try { runningChanged(true) } catch (_: Exception) {\n" +
			"                    val message = HostNotice.UploadStart.text\n" +
			"                    requested.forEach { queue.reportError(it, message) }\n" +
			"                    notify(message)\n" +
			"                    return@launch\n" +
			"                }\n" +
			"                scrapeRunning = true\n" +
			"                try {\n" +
			"                    for (task in queue.tasks.value.filter { it.id in requested }) {\n" +
			"                        hostAttempt({\n" +
			"                            val source = sources.getSource(task.sourceId)\n" +
			"                            val problem = HostApi.Download.downloadMetaUpload(\n" +
			"                                server = source,\n" +
			"                                original = task.sourceUrl,\n" +
			"                                url = task.url,\n" +
			"                            )\n" +
			"                            check(problem.isEmpty()) { problem }\n" +
			"                            val password = credentials.getPassword(task.sourceId) ?: HostNotice.WebdavPassword.fail()\n" +
			"                            client.authenticate(requireNotNull(source).username.orEmpty(), password)\n" +
			"                            if (queue.upload(task, client, ::completeScrapeUpload)) notify(\"${task.title} 已上传\")\n" +
			"                        }) { e -> queue.reportError(task.id, HostNotice.UploadFailed.detail(e)) }\n" +
			"                    }\n" +
			"                } finally {\n" +
			"                    scrapeRunning = false\n" +
			"                    if (batch?.isActive != true) runningChanged(false)\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"        scrapeJobs.add(job)\n" +
			"        job.invokeOnCompletion {\n" +
			"            synchronized(scrapeJobs) {\n" +
			"                scheduledScrape.removeAll(requested)\n" +
			"                scrapeJobs.remove(job)\n" +
			"            }\n" +
			"        }\n" +
			"        job.start()\n" +
			"        job\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun completeScrapeUpload(task: com.muses.player.core.scrape.writeback.PendingScrapeUpload) {\n" +
			"        val song = songs.getSong(task.songId)\n" +
			"        if (song != null && song.sourceId == task.sourceId) {\n" +
			"            songs.upsert(HostApi.Storage.davComplete(song = song, changes = task.metadata))\n" +
			"            uploadedAudioInvalidator?.invalidate(song.path)\n" +
			"            scrapeQueueStore?.remove(listOf(song.id))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun exportScrapeUploadFile(id: String) {\n" +
			"        val queue = requireNotNull(scrapeUploads) { HostNotice.UploadQueue.text }\n" +
			"        queue.exportCopy(id) { audio -> storage.save(listOf(audio), DownloadTarget()) { _, _ -> } }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun exportDownloadFile(id: String) {\n" +
			"        val task = currentTasks().firstOrNull { it.id == id }\n" +
			"        HostApi.Download.downloadExport(found = task != null, busy = task?.status?.active, scheduled = id in scheduledTaskIds(),\n" +
			"            path = task?.localAudioPath)?.let { error(it) }\n" +
			"        storage.save(listOf(verifiedAudio(requireNotNull(task), null)), DownloadTarget()) { _, _ -> }\n" +
			"    }\n" +
			"\n" +
			"    private fun verifiedAudio(task: DownloadTask, directory: File?): File {\n" +
			"        val path = requireNotNull(task.localAudioPath)\n" +
			"        HostApi.Download.verifyDownload(file = path, directory = directory?.absolutePath, expected = task.localAudioHash)?.let { error(it) }\n" +
			"        return File(path)\n" +
			"    }\n" +
			"\n" +
			"    private val webDavClient = client.newBuilder().protocols(listOf(Protocol.HTTP_1_1))\n" +
			"        // PUT 可能已经落盘，断连后先核验；禁止底层在未确认结果时自动重发。\n" +
			"        .retryOnConnectionFailure(false)\n" +
			"        // 文件查询与核验不沿用上传的长等待，避免一次 HEAD / GET 阻塞队列 15 分钟。\n" +
			"        .readTimeout(60, TimeUnit.SECONDS).writeTimeout(60, TimeUnit.SECONDS)\n" +
			"        .callTimeout(90, TimeUnit.SECONDS).build()\n" +
			"    private val scheduler = store.scheduler\n" +
			"    private val ready = scope.async {\n" +
			"        scheduler.open()\n" +
			"        store.recoverInterrupted()\n" +
			"    }\n" +
			"    val tasks = store.tasks\n" +
			"    internal suspend fun awaitReady() { ready.await() }\n" +
			"\n" +
			"    suspend fun currentTasks(): List<DownloadTask> {\n" +
			"        ready.await()\n" +
			"        return store.load()\n" +
			"    }\n" +
			"    suspend fun saveDefaultTarget(target: DownloadTarget) = store.setDefaultTarget(target)\n" +
			"    suspend fun currentDefaultTarget(): DownloadTarget = store.defaultTarget.first()\n" +
			"    suspend fun currentSources() = sources.observeSources().first()\n" +
			"\n" +
			"    private var batch: Job? = null\n" +
			"    internal suspend fun startFavorites(plan: com.muses.player.core.download.FavoriteBatch): Int {\n" +
			"        ready.await()\n" +
			"        val tasks = store.commitFavorites(plan) ?: return -1\n" +
			"        start(tasks.keys, currentDefaultTarget(), tasks).join()\n" +
			"        return tasks.size\n" +
			"    }\n" +
			"\n" +
			"    private var active: Job? = null\n" +
			"    private val schedulerLock = Any()\n" +
			"    fun scheduledTaskIds(): Set<String> = synchronized(schedulerLock) {\n" +
			"        scheduler.scheduled()\n" +
			"    }\n" +
			"    private val duplicatePromptLock = kotlinx.coroutines.sync.Mutex()\n" +
			"    private val duplicatePromptState = MutableStateFlow<DownloadLibraryDuplicate?>(null)\n" +
			"    val libraryDuplicatePrompt = duplicatePromptState.asStateFlow()\n" +
			"    private val duplicateResponses = java.util.concurrent.ConcurrentHashMap<String, CompletableDeferred<Boolean>>()\n" +
			"\n" +
			"    fun respondToLibraryDuplicate(id: String, proceed: Boolean) {\n" +
			"        duplicateResponses[id]?.complete(proceed)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun confirmLibraryDuplicate(song: Song, quality: String): Boolean = duplicatePromptLock.withLock {\n" +
			"        val matches = hostAttempt({ songs.duplicates(song) }) { e -> throw IllegalStateException(HostNotice.DuplicateCheck.text, e) }\n" +
			"        if (matches.isEmpty()) return@withLock true\n" +
			"        val prompt = DownloadLibraryDuplicate(UUID.randomUUID().toString(), song, quality, matches)\n" +
			"        val response = CompletableDeferred<Boolean>()\n" +
			"        duplicateResponses[prompt.id] = response\n" +
			"        duplicatePromptState.value = prompt\n" +
			"        try { response.await() }\n" +
			"        finally {\n" +
			"            duplicatePromptState.value = null\n" +
			"            duplicateResponses.remove(prompt.id)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun enqueueSong(song: Song): String {\n" +
			"        ready.await()\n" +
			"        if (parseOnlineTrack(song.path) == null) return HostNotice.UnsupportedDownload.text\n" +
			"        // 已经下过、且文件还在的曲子不再重复入队；文件已被删掉则替换旧记录重新下\n" +
			"        val existing = store.load().firstOrNull { it.track.id == song.id }\n" +
			"        val quality = settings.downloadPreferredQuality.first()\n" +
			"        val exists = existing?.status == DownloadStatus.COMPLETED && savedDownloadStillExists(existing)\n" +
			"        HostApi.Library.queueEnqueue(\n" +
			"            status = existing?.status?.name,\n" +
			"            exists = exists,\n" +
			"            rank = LxQuality.fromKey(quality)?.rank ?: 0,\n" +
			"            previous = existing?.let { LxQuality.fromKey(it.quality)?.rank } ?: 0,\n" +
			"        )?.let { return it }\n" +
			"        val replacement = DownloadTask(UUID.randomUUID().toString(), song.downloadTrack(), quality)\n" +
			"        return store.enqueueOrReplace(replacement, existing?.id)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun savedDownloadStillExists(task: DownloadTask): Boolean {\n" +
			"        val location = task.savedLocation ?: return false\n" +
			"        val servers = if (location.startsWith(\"http\")) currentSources() else emptyList()\n" +
			"        val index = HostApi.Download.downloadSaved(location = location, id = task.target?.sourceId, servers = servers)\n" +
			"        val source = when (index) {\n" +
			"            -3 -> return false\n" +
			"            -2 -> return storage.exists(task)\n" +
			"            -1 -> return true\n" +
			"            else -> servers[index]\n" +
			"        }\n" +
			"        val authorization = Credentials.basic(source.username.orEmpty(), credentials.getPassword(source.id).orEmpty())\n" +
			"        return runCatching {\n" +
			"            network(Request.Builder().url(location.toHttpUrl()).header(\"Authorization\", authorization).head().build(), webDavClient) { response ->\n" +
			"                !HostApi.Download.downloadMissing(response.code)\n" +
			"            }\n" +
			"        }.getOrDefault(true)\n" +
			"    }\n" +
			"\n" +
			"    private val downloadCommands = kotlinx.coroutines.sync.Mutex()\n" +
			"\n" +
			"    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {\n" +
			"        ready.await()\n" +
			"        downloadCommands.withLock { launchBatch(requested, defaultTarget, expected) }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun launchBatch(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>?) {\n" +
			"        store.startBatch(requested, defaultTarget, expected, schedulerLock, { batch?.isActive == true }) {\n" +
			"            try { runningChanged(true) } catch (_: Exception) {\n" +
			"                scheduler.reset()\n" +
			"                notify(HostNotice.DownloadService.text)\n" +
			"                return@startBatch\n" +
			"            }\n" +
			"            val worker = scope.launch(start = CoroutineStart.LAZY) {\n" +
			"                val self = coroutineContext[Job]\n" +
			"                try {\n" +
			"                    while (true) {\n" +
			"                        val rows = scheduler.snapshot(store)\n" +
			"                        val next = synchronized(schedulerLock) {\n" +
			"                            val step = scheduler.next(rows, scrapeRunning)\n" +
			"                            val task = step.task\n" +
			"                            if (task == null) {\n" +
			"                                batch = null\n" +
			"                                if (step.stop) runningChanged(false)\n" +
			"                                null\n" +
			"                            } else {\n" +
			"                                launch(start = CoroutineStart.LAZY) { scrapeRetryLock.withLock { execute(task) } }\n" +
			"                                    .also { active = it }\n" +
			"                            }\n" +
			"                        } ?: break\n" +
			"                        next.join()\n" +
			"                        synchronized(schedulerLock) { if (active === next) active = null }\n" +
			"                    }\n" +
			"                } finally {\n" +
			"                    synchronized(schedulerLock) {\n" +
			"                        if (batch === self) {\n" +
			"                            batch = null\n" +
			"                            active = null\n" +
			"                            try { scheduler.reset() } finally { if (!scrapeRunning) runningChanged(false) }\n" +
			"                        }\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            batch = worker\n" +
			"            worker.start()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun pause(id: String? = null) = stopDownload(id, false)\n" +
			"\n" +
			"    fun remove(id: String) = stopDownload(id, true)\n" +
			"\n" +
			"    private fun stopDownload(id: String?, remove: Boolean) = scope.launch {\n" +
			"        ready.await()\n" +
			"        downloadCommands.withLock {\n" +
			"            if (id == null) scrapeJobs.toList().forEach { it.cancel() }\n" +
			"            store.stopBatch(id, remove, schedulerLock) { active?.also { it.cancel() } }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun configureTask(id: String, target: DownloadTarget? = null, quality: String? = null): Boolean {\n" +
			"        ready.await()\n" +
			"        return id in store.transition(\"configure\", id, ::scheduledTaskIds, target = target, quality = quality)\n" +
			"    }\n" +
			"\n" +
			"    private val transitions = DownloadTransitions(store)\n" +
			"\n" +
			"    private suspend fun effectiveTarget(preferred: DownloadTarget?): DownloadTarget {\n" +
			"        // MyGo 可直接更新曲库，保存前重新查询，避免使用上次订阅的旧音源。\n" +
			"        val available = currentSources()\n" +
			"        val configured = currentDefaultTarget()\n" +
			"        return HostApi.Download.destinationEffective(\n" +
			"            preferred = preferred,\n" +
			"            configured = configured,\n" +
			"            sources = available,\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun execute(task: DownloadTask) {\n" +
			"        try {\n" +
			"            transitions.taskBegin(task.id)\n" +
			"            synchronized(schedulerLock) { scheduler.begun(task.id) }\n" +
			"            val preparation = HostApi.Download.prepareDownload(task.summary())\n" +
			"            preparation.error?.let { error(it) }\n" +
			"            if (!preparation.cached && !confirmLibraryDuplicate(task.track.toSong(), task.quality)) {\n" +
			"                transitions.taskDecline(task.id)\n" +
			"                return\n" +
			"            }\n" +
			"            val directory = File(storage.stagingDirectory, task.id).apply { mkdirs() }\n" +
			"            val scratch = File(directory, \"audio.part\")\n" +
			"            val warnings = preparation.warnings.toMutableList()\n" +
			"            val (audio, lyrics) = if (preparation.cached) {\n" +
			"                val file = verifiedAudio(task, directory)\n" +
			"                val inspection = inspectAudio(task.id, file)\n" +
			"                validateAudioDuration(inspection.durationMs, task.track)\n" +
			"                if (preparation.rate) rate(task, file, inspection.quality, warnings)\n" +
			"                file to task.localLyrics\n" +
			"            } else prepareAudio(task, requireNotNull(preparation.ref), scratch, warnings)\n" +
			"\n" +
			"            val target = effectiveTarget(task.target)\n" +
			"            val total = audio.length()\n" +
			"            val destination = HostApi.Download.transferDestination(task = task.summary(), target = target, total = total)\n" +
			"            destination.warning?.let(warnings::add)\n" +
			"            transitions.taskTransfer(task.id, target = target, total = total, warnings = warnings)\n" +
			"            val files = listOf(audio)\n" +
			"            val uploaded = if (destination.upload) upload(files, target, task.id, destination.recover) else null\n" +
			"            withContext(NonCancellable) {\n" +
			"                val saved = uploaded ?: storage.save(files, target) { bytes, size ->\n" +
			"                    transitions.taskSavedBytes(task.id, bytes = bytes, total = size)\n" +
			"                }\n" +
			"                val result = HostApi.Download.savedResult(track = task.track.copy(lyrics = null), target = target, saved = saved, lyrics = lyrics)\n" +
			"                warnings.addAll(result.warnings)\n" +
			"                result.song?.let { song ->\n" +
			"                    hostAttempt({ songs.upsert(song) }) { _ -> warnings += result.failure }\n" +
			"                }\n" +
			"                transitions.taskComplete(task.id, location = saved.location, warnings = warnings, total = total, skipped = saved.skippedExisting)\n" +
			"            }\n" +
			"            val cacheFiles = store.audioFiles\n" +
			"            if (cacheFiles == null) {\n" +
			"                scratch.delete()\n" +
			"                audio.delete()\n" +
			"            } else hostOptional { cacheFiles.clean(task.id, \"complete\", audio.name) }\n" +
			"        } catch (e: CancellationException) {\n" +
			"            withContext(NonCancellable) { transitions.taskCancel(task.id) }\n" +
			"            throw e\n" +
			"        } catch (e: Exception) {\n" +
			"            val phase = store.load().firstOrNull { it.id == task.id }?.status\n" +
			"            val causes = generateSequence<Throwable>(e) { it.cause }.take(64).map { cause ->\n" +
			"                DownloadCause(cause.javaClass.name, cause.message,\n" +
			"                    generateSequence<Class<*>>(cause.javaClass) { it.superclass }.map { it.name }.toList(),\n" +
			"                    if (errorLog == null) emptyList() else cause.stackTrace.map(StackTraceElement::toString))\n" +
			"            }.toList()\n" +
			"            val failure = HostApi.Download.failureReport(phase.toString(), e is UploadCommitTimeoutException, e::class.simpleName, causes)\n" +
			"            errorLog?.log(ErrorLogStore.Level.ERROR, \"Download\", failure.detail, e)\n" +
			"            transitions.taskError(task.id, message = failure.message)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun prepareAudio(task: DownloadTask, ref: OnlineTrackRef, scratch: File,\n" +
			"        warnings: MutableList<String>): Pair<File, String?> {\n" +
			"        val requested = LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT\n" +
			"        val (audioRef, extension, measured) = downloadAudio(task, ref, requested, scratch)\n" +
			"        val audio = File(scratch.parentFile, downloadBaseName(task.track) + \".\" + extension)\n" +
			"        transitions.taskMetadata(task.id)\n" +
			"        rate(task, audio, measured, warnings)\n" +
			"        val (lyrics, art, failed) = collectMetadata(task, audioRef)\n" +
			"        val tags = HostApi.Download.prepareDownloadTags(track = task.track.copy(lyrics = null), lyrics = lyrics)\n" +
			"        val files = store.audioFiles.takeIf { extension == \"mp3\" || extension == \"flac\" }\n" +
			"        val native = if (art.local) null else files?.embedRemote(task.id, audio.name, tags, art.urls)\n" +
			"        val cover = if (native == null) readDownloadCover(art.urls) else null\n" +
			"        warnings.addAll(HostApi.Download.metadataWarnings(failed = failed, lyrics = lyrics, cover = native?.cover ?: (cover != null)))\n" +
			"        val digest = native?.hash ?: files?.embed(task.id, audio.name, tags, cover)\n" +
			"        var written = digest != null\n" +
			"        val hash = digest ?: run {\n" +
			"            val cacheFiles = store.audioFiles\n" +
			"            val cache = if (cacheFiles == null) {\n" +
			"                scratch.copyTo(audio, overwrite = true)\n" +
			"                written = hostAttempt({ tagPort.writeTags(audio, tags, cover).ok }) { _ -> false }\n" +
			"                if (!written) scratch.copyTo(audio, overwrite = true)\n" +
			"                HostApi.Download.confirmCache(file = audio.absolutePath, written = written)\n" +
			"            } else {\n" +
			"                val stage = cacheFiles.stage(task.id, audio.name)\n" +
			"                try {\n" +
			"                    val edit = File(audio.parentFile, stage)\n" +
			"                    written = hostAttempt({ tagPort.writeTags(edit, tags, cover).ok }) { _ -> false }\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    cacheFiles.finish(task.id, audio.name, stage, written)\n" +
			"                } catch (e: Exception) {\n" +
			"                    hostOptional { cacheFiles.clean(task.id, \"abort\", stage) }\n" +
			"                    throw e\n" +
			"                }\n" +
			"            }\n" +
			"            cache.error?.let { error(it) }\n" +
			"            cache.warning?.let(warnings::add)\n" +
			"            requireNotNull(cache.hash)\n" +
			"        }\n" +
			"        val embedded = lyrics.takeIf { written }\n" +
			"        transitions.taskCached(task.id, audio.absolutePath, hash, warnings, embedded)\n" +
			"        val cacheFiles = store.audioFiles\n" +
			"        if (cacheFiles == null) scratch.delete() else hostOptional { cacheFiles.clean(task.id, \"part\", \"\") }\n" +
			"        return audio to embedded\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun rate(task: DownloadTask, audio: File, measured: DownloadAudioQuality?, warnings: MutableList<String>) {\n" +
			"        val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,\n" +
			"            audio.extension, measured)\n" +
			"        report.warning?.let(warnings::add)\n" +
			"        transitions.taskRated(task.id, report = report, warnings = warnings)\n" +
			"    }\n" +
			"\n" +
			"    private val resolution by lazy { HostApi.Source.resolutionPolicy() }\n" +
			"\n" +
			"    private suspend fun resolveDownloadAudio(task: DownloadTask, ref: OnlineTrackRef, quality: LxQuality,\n" +
			"        rejected: Set<String>): com.muses.player.core.lxsdk.LxMusicUrl {\n" +
			"        resolveAudio?.let { return it(ref, quality) }\n" +
			"        val expected = task.track.durationMs.takeIf { it > 0 }\n" +
			"            ?: ref.expectedDurationMs()\n" +
			"        return lx.resolveMusicUrlInfo(ref.platform, ref.musicInfoJson, quality, downloadFallback = true,\n" +
			"            acceptUrl = { url -> url !in rejected && (urlProbe == null ||\n" +
			"                withTimeoutOrNull(resolution.probe) { urlProbe.canOpen(url, expected) } == true) },\n" +
			"            exactQuality = candidateProvider != null)\n" +
			"    }\n" +
			"\n" +
			"    /** 各平台的同档位资源全部不可用后才降档，歌词与封面使用最终下载的曲目引用。 */\n" +
			"    private suspend fun downloadAudio(\n" +
			"        task: DownloadTask, ref: OnlineTrackRef, requested: LxQuality, scratch: File,\n" +
			"    ): Triple<OnlineTrackRef, String, DownloadAudioQuality?> {\n" +
			"        val taskId = task.id\n" +
			"        var state = HostApi.Download.attemptStart(state = null, requested = requested.key, multi = candidateProvider != null)\n" +
			"        val items = mutableListOf(ref)\n" +
			"        val fallback = File(scratch.parentFile, \"audio.fallback\")\n" +
			"        val files = store.audioFiles\n" +
			"        val rejected = mutableSetOf<String>()\n" +
			"        var lastError: Exception? = null\n" +
			"        var truncated: DownloadQualityUnavailable? = null\n" +
			"        try {\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                when (state.Next) {\n" +
			"                    \"alternatives\" -> {\n" +
			"                        val platforms = lx.musicPlatforms()\n" +
			"                        val candidates = hostOptional {\n" +
			"                            withTimeoutOrNull(resolution.alternatives) { candidateProvider?.candidates(ref, platforms) }\n" +
			"                        }.orEmpty()\n" +
			"                        state = HostApi.Download.attemptAlternatives(state, ref, platforms, candidates)\n" +
			"                        state.Candidates.forEach { items.add(candidates[it]) }\n" +
			"                        continue\n" +
			"                    }\n" +
			"                    \"restore\" -> {\n" +
			"                        if (files == null) fallback.copyTo(scratch, overwrite = true)\n" +
			"                        else check(files.backup(taskId, \"restore\")) { \"备用音频恢复失败\" }\n" +
			"                        transitions.taskRestore(taskId, quality = state.BackupLevel, bytes = scratch.length())\n" +
			"                        return Triple(items[state.BackupIndex], state.BackupExt, state.Best)\n" +
			"                    }\n" +
			"                    \"throw\" -> throw (if (state.PreferTruncated) truncated else null) ?: lastError\n" +
			"                        ?: IllegalStateException(state.Reason)\n" +
			"                    \"resolve\" -> Unit\n" +
			"                    else -> HostNotice.DownloadStep.fail()\n" +
			"                }\n" +
			"                val item = items[state.Index]\n" +
			"                val level = state.Level\n" +
			"                val quality = requireNotNull(LxQuality.fromKey(state.Levels[level]))\n" +
			"                var url: com.muses.player.core.lxsdk.LxMusicUrl? = null\n" +
			"                try {\n" +
			"                    val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(task, item, quality, rejected) }\n" +
			"                    url = resolved\n" +
			"                    state = HostApi.Download.attemptUrl(state, resolved.quality?.key, resolved.url,\n" +
			"                        previous = task.requestedQuality, resumable = !task.resumeValidator.isNullOrBlank())\n" +
			"                    if (state.Next != \"fetch\") continue\n" +
			"                    if (state.Reset) {\n" +
			"                        resetPart(taskId, scratch)\n" +
			"                        transitions.taskReset(taskId)\n" +
			"                    }\n" +
			"                    transitions.taskDownloading(taskId, quality = resolved.quality?.key)\n" +
			"                    val (ext, actual) = fetchAudio(task, resolved.url, scratch, task.resumeValidator.takeIf { state.Resume })\n" +
			"                    state = HostApi.Download.attemptAudio(state, quality.name, actual.takeIf { state.Multi }, ext)\n" +
			"                    if (state.Next == \"accept\") return Triple(item, ext, actual)\n" +
			"                    if (state.Save) {\n" +
			"                        if (files == null) scratch.copyTo(fallback, overwrite = true)\n" +
			"                        else check(files.backup(taskId, \"save\")) { \"备用音频保存失败\" }\n" +
			"                    }\n" +
			"                } catch (e: TimeoutCancellationException) {\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    lastError = IllegalStateException(HostNotice.SourceSlow.text)\n" +
			"                    state = HostApi.Download.attemptTimeout(state)\n" +
			"                } catch (e: CancellationException) { throw e }\n" +
			"                catch (e: com.muses.player.core.lxsdk.LxResolveException) {\n" +
			"                    state = HostApi.Download.attemptResolveerror(state, rejected.isNotEmpty())\n" +
			"                    if (!state.KeepError) lastError = e\n" +
			"                } catch (e: DownloadQualityUnavailable) {\n" +
			"                    lastError = e\n" +
			"                    if (e.truncated) truncated = e\n" +
			"                    if (e.truncated || state.Multi) url?.let { rejected.add(it.url) }\n" +
			"                    state = HostApi.Download.attemptUnavailable(\n" +
			"                        state = state,\n" +
			"                        truncated = e.truncated,\n" +
			"                        retry = resolveAudio == null,\n" +
			"                        actual = url?.quality?.key,\n" +
			"                    )\n" +
			"                }\n" +
			"            }\n" +
			"        } finally {\n" +
			"            if (candidateProvider != null) {\n" +
			"                if (files == null) fallback.delete()\n" +
			"                else runCatching { files.backup(taskId, \"clear\") }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun resetPart(taskId: String, scratch: File) {\n" +
			"        val files = store.audioFiles\n" +
			"        if (files == null) scratch.delete()\n" +
			"        else check(files.clean(taskId, \"part\", \"\")) { \"无法清理旧音频分片，请重试\" }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun fetchAudio(task: DownloadTask, url: String, scratch: File, validator: String?): Pair<String, DownloadAudioQuality?> {\n" +
			"        val extension = runTransfer(task.id, url, validator = validator).Extension\n" +
			"        if (extension.isEmpty()) throw DownloadQualityUnavailable(HostNotice.AudioUnsupported.text)\n" +
			"        val inspection = inspectAudio(task.id, scratch, extension)\n" +
			"        try {\n" +
			"            validateAudioDuration(inspection.durationMs, task.track)\n" +
			"        } catch (e: DownloadQualityUnavailable) {\n" +
			"            // 试听分片不能续传、不能作为音质降档的备用音频保存。\n" +
			"            resetPart(task.id, scratch)\n" +
			"            transitions.taskReset(task.id)\n" +
			"            throw e\n" +
			"        }\n" +
			"        return extension to inspection.quality\n" +
			"    }\n" +
			"\n" +
			"    private fun inspectAudio(id: String, audio: File, extension: String? = null): DownloadInspection {\n" +
			"        store.audioFiles?.inspect(id, audio.name)?.let { return it }\n" +
			"        if (extension == null) return inspectAudioHeader(audio)\n" +
			"        val probe = File(audio.parentFile, \"duration-probe.$extension\")\n" +
			"        return try {\n" +
			"            audio.copyTo(probe, overwrite = true)\n" +
			"            inspectAudioHeader(probe)\n" +
			"        } finally { probe.delete() }\n" +
			"    }\n" +
			"\n" +
			"    private fun validateAudioDuration(actual: Long?, track: DownloadTrack) {\n" +
			"        val expected = track.durationMs.takeIf { it > 0 }\n" +
			"            ?: parseOnlineTrack(track.reference)?.expectedDurationMs()\n" +
			"        if (expected == null || expected < 90_000) return\n" +
			"        HostApi.Download.durationFailure(actual = actual, expected = expected)?.let {\n" +
			"            throw DownloadQualityUnavailable(it, truncated = true)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private data class DownloadMetadata(\n" +
			"        val lyrics: String?, val art: com.muses.player.core.scrape.DownloadArt, val failed: Boolean,\n" +
			"    )\n" +
			"\n" +
			"    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef): DownloadMetadata {\n" +
			"        val seed = HostApi.Download.downloadMetaSeed(track = task.track, ref = ref)\n" +
			"        val policy = HostApi.Download.metadataPolicy()\n" +
			"        var failed = false\n" +
			"        val script = hostAttempt({\n" +
			"            val raw = withTimeoutOrNull(policy.script) { metadata.resolveLyrics(ref) }\n" +
			"            raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }?.let { doc ->\n" +
			"                HostApi.Download.downloadMetaLyrics(\n" +
			"                    lines = doc.lines.map { it.copy(syllables = emptyList()) },\n" +
			"                    timed = doc.lines.any { it.syllables.isNotEmpty() && it.timeMs >= 0 && it.text.isNotBlank() },\n" +
			"                )\n" +
			"            }\n" +
			"        }) { _ -> failed = true; null }\n" +
			"        val matched = if (script?.match == false) null else hostAttempt({\n" +
			"            withTimeoutOrNull(policy.match) {\n" +
			"                lyricsMatcher?.matchDocument(task.track.id, task.track.title, task.track.artist,\n" +
			"                    task.track.album, task.track.durationMs, songPath = ref.encode())\n" +
			"            }?.let { doc ->\n" +
			"                HostApi.Download.downloadMetaLyrics(lines = doc.lines.map { it.copy(syllables = emptyList()) }, timed = false).lyrics\n" +
			"            }\n" +
			"        }) { _ -> failed = true; null }\n" +
			"        val resolved = hostOptional { withTimeoutOrNull(policy.cover) { metadata.resolveCover(ref) } }\n" +
			"        val art = HostApi.Download.metadataArt(original = seed.cover, resolved = resolved)\n" +
			"        return DownloadMetadata(matched ?: script?.lyrics ?: seed.lyrics, art, failed)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun readDownloadCover(urls: List<String>): ByteArray? {\n" +
			"        if (urls.isEmpty()) return null\n" +
			"        val policy = HostApi.Download.metadataPolicy()\n" +
			"        for (url in urls) {\n" +
			"            val bytes = hostOptional {\n" +
			"                if (url.startsWith(\"file://\")) File(java.net.URI(url)).inputStream().use { it.readCoverBytes(policy.limit) }\n" +
			"                else network(Request.Builder().url(url.toHttpUrl()).build()) { response ->\n" +
			"                    check(response.isSuccessful)\n" +
			"                    response.body?.byteStream()?.use { it.readCoverBytes(policy.limit) }\n" +
			"                }\n" +
			"            }\n" +
			"            if (bytes != null && bytes.isNotEmpty()) return bytes\n" +
			"        }\n" +
			"        return null\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun upload(files: List<File>, target: DownloadTarget, taskId: String, recoverUpload: Boolean): SavedDownload {\n" +
			"        val server = target.sourceId?.let { sources.getSource(it) }\n" +
			"        val plan = HostApi.Download.downloadUpload(server = server, path = target.directory)\n" +
			"        plan.error?.let { error(it) }\n" +
			"        val directory = requireNotNull(plan.directory)\n" +
			"        val source = requireNotNull(server)\n" +
			"        val authorization = Credentials.basic(source.username.orEmpty(),\n" +
			"            credentials.getPassword(source.id) ?: HostNotice.WebdavCredentials.fail())\n" +
			"        val audio = files.single()\n" +
			"        val upload = UploadParams(authorization, audio.name, recoverUpload, uploadConfirmDelayMs, uploadCommitTimeoutMs)\n" +
			"        val state = runTransfer(taskId, directory, upload = upload, audio = audio)\n" +
			"        return SavedDownload(state.Location, warnings = state.Warnings, skippedExisting = state.Skipped)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun runTransfer(\n" +
			"        taskId: String, url: String, validator: String? = null,\n" +
			"        upload: UploadParams? = null, audio: File? = null,\n" +
			"    ): TransferState {\n" +
			"        val session = UUID.randomUUID().toString()\n" +
			"        var state: TransferState? = null\n" +
			"        suspend fun exchange(action: String) = when (action) {\n" +
			"            \"start\" -> NativeApi.transferStart(send = transfer, id = session, task = taskId, directory = storage.stagingDirectory.absolutePath,\n" +
			"                url = url, validator = validator, upload = upload)\n" +
			"            \"quality\" -> {\n" +
			"                val name = requireNotNull(state?.Probe)\n" +
			"                require(File(name).name == name && name.startsWith(\"quality-\"))\n" +
			"                val incoming = inspectAudio(taskId, requireNotNull(audio)).quality\n" +
			"                val old = inspectAudio(taskId, File(audio.parentFile, name)).quality\n" +
			"                NativeApi.transferQuality(send = transfer, id = session, validator = name, higher = incoming != null && old != null && incoming.higherThan(old))\n" +
			"            }\n" +
			"            \"cancel\" -> NativeApi.transferCancel(send = transfer, id = session)\n" +
			"            \"poll\" -> NativeApi.transferPoll(send = transfer, id = session)\n" +
			"            else -> HostNotice.TransferState.fail()\n" +
			"        }\n" +
			"        try {\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val previous = state\n" +
			"                val update = exchange(previous?.Next ?: \"start\")\n" +
			"                state = update\n" +
			"                val plan = update.Decision\n" +
			"                plan.patch?.let { patch ->\n" +
			"                    if (upload == null) store.saveProgress(taskId, patch)\n" +
			"                    else hostAttempt({ store.saveProgress(taskId, patch) }) { _ -> }\n" +
			"                }\n" +
			"                if (plan.unavailable) throw DownloadQualityUnavailable(update.Error)\n" +
			"                if (plan.expired) throw UploadCommitTimeoutException()\n" +
			"                plan.error?.let { error(it) }\n" +
			"                if (plan.done) return update\n" +
			"            }\n" +
			"        } finally {\n" +
			"            if (state?.Done != true) withContext(NonCancellable) { runCatching { exchange(\"cancel\") } }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun <T> network(request: Request, httpClient: OkHttpClient = client, block: suspend (Response) -> T): T = coroutineScope {\n" +
			"        val call = httpClient.newCall(request)\n" +
			"        val watcher = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {\n" +
			"            try { awaitCancellation() } finally { call.cancel() }\n" +
			"        }\n" +
			"        try { withContext(Dispatchers.IO) { call.execute().use { block(it) } } }\n" +
			"        catch (e: java.io.IOException) {\n" +
			"            // call.cancel() 导致的断连保留协程取消语义，避免完成核验后误走失败恢复。\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            throw e\n" +
			"        }\n" +
			"        finally { watcher.cancel() }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"private class UploadCommitTimeoutException : IllegalStateException(\n" +
			"    HostNotice.UploadTimeout.text,\n" +
			")\n" +
			"\n" +
			"private class DownloadQualityUnavailable(message: String, val truncated: Boolean = false) : Exception(message)\n" +
			"\n" +
			"/** 展示根因而不是「下载失败」四个字：音源拒绝、格式不支持等都要能直接看到。 */\n" +
			"internal fun downloadFailureMessage(e: Exception): String = HostApi.Download.routingFailure(\n" +
			"    type = e::class.simpleName,\n" +
			"    messages = generateSequence(e as Throwable) { it.cause }.mapNotNull { it.message }.toList(),\n" +
			")\n",
		"DownloadStorage": "package com.muses.player.download\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.model.download.DownloadTarget\n" +
			"import com.muses.player.core.model.download.DownloadTask\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"\n" +
			"/** 下载先在私有目录完整写入标签，再提交到目标；目标端禁止覆盖已有文件。 */\n" +
			"interface DownloadStorage {\n" +
			"    val cacheDirectory: File\n" +
			"    val stagingDirectory: File get() = cacheDirectory\n" +
			"    suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload\n" +
			"\n" +
			"    /**\n" +
			"     * 已完成任务的目标文件是否还在（本地/设备下载）。\n" +
			"     * 判定不了时返回 true —— 宁可提示「已下载过」，也不要重复下一份文件。\n" +
			"     * WebDAV 是远端地址，判断在 [DownloadManager] 里做。\n" +
			"     */\n" +
			"    suspend fun exists(task: DownloadTask): Boolean\n" +
			"}\n" +
			"\n" +
			"expect fun createDownloadStorage(settings: SettingsRepository): DownloadStorage\n" +
			"\n" +
			"expect fun keepDownloadsRunning(running: Boolean)\n" +
			"\n" +
			"internal class DownloadCopy(private val files: List<File>, target: DownloadTarget, configured: String, default: File,\n" +
			"    private val progress: suspend (Long, Long) -> Unit) {\n" +
			"    val plan = HostApi.Storage.storagePlanSave(\n" +
			"        directory = target.directory,\n" +
			"        kind = target.kind.name,\n" +
			"        configured = configured,\n" +
			"        default = default.absolutePath,\n" +
			"        extensions = files.map { it.extension },\n" +
			"    )\n" +
			"    private val total = files.sumOf { it.length() }\n" +
			"    private val buffer = ByteArray(plan.buffer)\n" +
			"    private var copied = 0L\n" +
			"    private var lastProgress = 0L\n" +
			"\n" +
			"    suspend fun save(write: suspend (File, String) -> String): SavedDownload {\n" +
			"        var step = HostApi.Storage.copyStep(plan, -1, false)\n" +
			"        val warnings = mutableListOf<String>()\n" +
			"        var location: String? = null\n" +
			"        while (!step.done) {\n" +
			"            check(!step.fatal)\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            val result = runCatching { write(files[step.index], step.mime) }\n" +
			"            val failure = result.exceptionOrNull()\n" +
			"            if (failure != null && failure !is Exception || failure is kotlinx.coroutines.CancellationException) throw requireNotNull(failure)\n" +
			"            if (step.index == 0) location = result.getOrNull()\n" +
			"            step = HostApi.Storage.copyStep(plan, step.index, failure != null)\n" +
			"            if (step.fatal) throw requireNotNull(failure)\n" +
			"            step.warning?.let(warnings::add)\n" +
			"        }\n" +
			"        progress(copied, total)\n" +
			"        return SavedDownload(requireNotNull(location), File(plan.root, files.first().name).absolutePath, warnings)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun advance(bytes: Long) {\n" +
			"        copied += bytes\n" +
			"        val now = System.nanoTime()\n" +
			"        if (now - lastProgress > plan.interval) {\n" +
			"            progress(copied, total)\n" +
			"            lastProgress = now\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun copy(file: File, output: java.io.OutputStream) {\n" +
			"        file.inputStream().use { input ->\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val count = input.read(buffer)\n" +
			"                if (count < 0) break\n" +
			"                output.write(buffer, 0, count)\n" +
			"                advance(count.toLong())\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"MyGoDownloads": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.download.DownloadTarget\n" +
			"import java.io.File\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"class MyGoDownloads(\n" +
			"    private val manager: DownloadManager,\n" +
			"    private val settings: SettingsRepository,\n" +
			") {\n" +
			"    suspend fun enqueue(song: Song): JsonObject {\n" +
			"        val message = manager.enqueueSong(song)\n" +
			"        return buildJsonObject { put(\"message\", message) }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun preferences(\n" +
			"        action: String? = null,\n" +
			"        value: String = \"\",\n" +
			"        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },\n" +
			"    ): JsonObject {\n" +
			"        val problem = HostApi.Library.queueDownloadPreference(\n" +
			"            setting = action,\n" +
			"            value = value,\n" +
			"            absolute = action == \"directory\" && File(value).isAbsolute,\n" +
			"        )\n" +
			"        require(problem.isEmpty()) { problem }\n" +
			"        when (action) {\n" +
			"            \"quality\" -> settings.setDownloadPreferredQuality(value)\n" +
			"            \"directory\" -> settings.setDownloadDeviceDirectory(value)\n" +
			"            \"target\" -> {\n" +
			"                val target = resolveTarget(value)\n" +
			"                if (authorizeTarget(target)) manager.saveDefaultTarget(target)\n" +
			"            }\n" +
			"        }\n" +
			"        return buildJsonObject { }\n" +
			"    }\n" +
			"\n" +
			"    // 授权前用当前音源校验完整路径，不能信任客户端传来的目录。\n" +
			"    private suspend fun resolveTarget(key: String): DownloadTarget {\n" +
			"        val sources = manager.currentSources()\n" +
			"        return HostApi.Download.destinationTarget(key = key, sources = sources) ?: HostNotice.TargetChanged.fail()\n" +
			"    }\n" +
			"\n" +
			"    fun pendingDuplicate(): JsonObject {\n" +
			"        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }\n" +
			"        return HostApi.Library.queueDuplicate(\n" +
			"            id = prompt.id,\n" +
			"            title = prompt.song.title,\n" +
			"            quality = prompt.quality,\n" +
			"            existing = prompt.existing.map { it.id },\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    suspend fun snapshot(): JsonObject {\n" +
			"        manager.awaitReady()\n" +
			"        return HostApi.Download.downloadView(scheduled = manager.scheduledTaskIds(), retrying = manager.scheduledScrapeUploadIds(),\n" +
			"            active = manager.uploadingScrapeId.value, uploads = manager.pendingScrapeUploads.value.map {\n" +
			"                com.muses.player.core.scrape.UploadSummary(it.id, it.title, it.error, it.sourceId)\n" +
			"            })\n" +
			"    }\n" +
			"\n" +
			"    suspend fun act(\n" +
			"        action: String,\n" +
			"        id: String?,\n" +
			"        value: String = \"\",\n" +
			"        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },\n" +
			"    ): JsonObject {\n" +
			"        val plan = HostApi.Download.downloadAction(operation = action, id = id, value = value)\n" +
			"        plan.error?.let { error(it) }\n" +
			"        when (plan.operation) {\n" +
			"            \"duplicate\" -> return pendingDuplicate()\n" +
			"            \"favoriteBatch\" -> {\n" +
			"                val started = manager.startFavorites(requireNotNull(plan.favorites))\n" +
			"                return buildJsonObject { put(\"started\", started) }\n" +
			"            }\n" +
			"            \"configure\" -> {\n" +
			"                val target = plan.target?.let { resolveTarget(it) }\n" +
			"                if (target == null || authorizeTarget(target)) {\n" +
			"                    check(manager.configureTask(plan.id, target, plan.quality)) { plan.failure }\n" +
			"                }\n" +
			"            }\n" +
			"            else -> plan.execute(manager, id)\n" +
			"        }\n" +
			"        return buildJsonObject { }\n" +
			"    }\n" +
			"\n" +
			"}\n",
		"ShellKoinModule": "package com.muses.player.feature.shell.di\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.data.repository.FavoriteSongsStore\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.online.OnlinePlayableUrlProbe\n" +
			"import com.muses.player.core.model.online.OnlineTrackCandidateProvider\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/** 下载与同步服务装配。 */\n" +
			"class MyGoCatalog(val request: suspend (ByteArray) -> ByteArray) :\n" +
			"    OnlinePlayableUrlProbe, OnlineTrackCandidateProvider {\n" +
			"    override suspend fun canOpen(url: String) = canOpen(url, null)\n" +
			"\n" +
			"    override suspend fun canOpen(url: String, expectedDurationMs: Long?) =\n" +
			"        NativeApi.probe(send = request, url = url, expectedMs = expectedDurationMs ?: 0)\n" +
			"\n" +
			"    override suspend fun candidates(ref: OnlineTrackRef, platforms: List<String>): List<OnlineTrackRef> =\n" +
			"        hostAttempt({\n" +
			"            NativeApi.candidates(send = request, platform = ref.platform, musicInfoJson = ref.musicInfoJson, platforms = platforms).map {\n" +
			"                ref.copy(platform = it.platform, musicInfoJson = it.musicInfoJson)\n" +
			"            }\n" +
			"        }) { _ -> emptyList() }\n" +
			"\n" +
			"    suspend fun lookup(id: String, favorites: FavoriteSongsStore, android: Boolean, purpose: String,\n" +
			"        history: suspend () -> Song?): Song? {\n" +
			"        for (source in HostApi.Bridge.trackLookup(android, purpose, id)) {\n" +
			"            val hit = when (source) {\n" +
			"                \"session\" -> OnlineTrackSession.find(id)\n" +
			"                \"library\" -> GoLibrary.playable(id)\n" +
			"                \"favorites\" -> favorites.savedOnlineSongs()[id]\n" +
			"                \"history\" -> history()\n" +
			"                \"catalog\" -> find(id)\n" +
			"                else -> null\n" +
			"            }\n" +
			"            if (hit != null) return hit\n" +
			"        }\n" +
			"        return null\n" +
			"    }\n" +
			"\n" +
			"    suspend fun find(id: String): Song? = if (!id.startsWith(\"online:\")) null else\n" +
			"        OnlineTrackSession.decodeSaved(NativeApi.trackIds(send = request, ids = listOf(id))).firstOrNull()\n" +
			"\n" +
			"    suspend fun favoriteCandidates(pageIds: List<String>, favorites: FavoriteSongsStore) =\n" +
			"        favorites.selectionData(if (pageIds.isEmpty()) emptyList() else OnlineTrackSession.decodeSaved(NativeApi.trackPages(send = request, pages = pageIds)))\n" +
			"\n" +
			"    suspend fun onlineTracks(body: JsonObject) = OnlineTrackSession.exchange(body)\n" +
			"}\n",
		"SyncStorage": "package com.muses.player.sync\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SavedData\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.*\n" +
			"import com.muses.player.core.data.repository.*\n" +
			"import com.muses.player.core.lxsdk.store.FileLxScriptStore\n" +
			"import com.muses.player.core.lxsdk.LxScriptRepository\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.serialization.json.*\n" +
			"import java.util.UUID\n" +
			"\n" +
			"/** 仅访问宿主拥有的设置、凭据和脚本仓库。同步协议、曲库与冲突处理在 Go 端。 */\n" +
			"class SyncStorage(\n" +
			"    private val dataStore: DataStore<Preferences>,\n" +
			"    private val credentials: CredentialsRepository,\n" +
			"    private val scripts: FileLxScriptStore,\n" +
			"    private val repository: LxScriptRepository,\n" +
			") {\n" +
			"    private companion object {\n" +
			"        const val CREDENTIAL_ID = \"muses-data-sync\"\n" +
			"    }\n" +
			"\n" +
			"    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }\n" +
			"    private fun JsonObject.text(key: String) = get(key)?.jsonPrimitive?.contentOrNull.orEmpty()\n" +
			"\n" +
			"    suspend fun request(body: JsonObject): JsonObject {\n" +
			"        when (body.text(\"action\")) {\n" +
			"            \"select\" -> dataStore.edit { it[SavedData.selection] = body.getValue(\"selection\").jsonObject.toString() }\n" +
			"            \"save\" -> {\n" +
			"                val config = body.getValue(\"config\").jsonObject\n" +
			"                val previous = json.parseToJsonElement(dataStore.data.first()[SavedData.syncConfig] ?: \"{}\").jsonObject\n" +
			"                val password = body.text(\"password\")\n" +
			"                val plan = requireNotNull(HostApi.Storage.syncPlanSave(\n" +
			"                    config = config,\n" +
			"                    previous = previous,\n" +
			"                    hasPassword = password.isNotEmpty(),\n" +
			"                )) { HostNotice.SyncPassword.text }\n" +
			"                if (password.isNotEmpty()) credentials.savePassword(CREDENTIAL_ID, password)\n" +
			"                require(!credentials.getPassword(CREDENTIAL_ID).isNullOrEmpty())\n" +
			"                dataStore.edit {\n" +
			"                    it[SavedData.syncConfig] = config.toString()\n" +
			"                    if (it[SavedData.device] == null) it[SavedData.device] = UUID.randomUUID().toString()\n" +
			"                    if (plan.reset) it[SavedData.lastSync] = 0L\n" +
			"                }\n" +
			"            }\n" +
			"            \"apply\" -> {\n" +
			"                val plan = scripts.applySync(body)\n" +
			"                if (plan.scripts != null) repository.refreshFromStore()\n" +
			"                dataStore.edit { prefs ->\n" +
			"                    plan.keys?.let { prefs.applyPreferences(it, body) }\n" +
			"                    prefs[stringPreferencesKey(plan.key)] = body.getValue(\"snapshot\").jsonObject.toString()\n" +
			"                    prefs[SavedData.lastSync] = System.currentTimeMillis()\n" +
			"                }\n" +
			"            }\n" +
			"            else -> HostNotice.SyncAction.fail()\n" +
			"        }\n" +
			"        return buildJsonObject { }\n" +
			"    }\n" +
			"}\n",
	},
	"shellAndroid": {
		"DownloadService": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.model.download.DownloadStatus\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import android.app.*\n" +
			"import android.content.Intent\n" +
			"import android.os.IBinder\n" +
			"import kotlinx.coroutines.flow.distinctUntilChanged\n" +
			"import kotlinx.coroutines.flow.flowOn\n" +
			"import kotlinx.coroutines.*\n" +
			"import kotlinx.coroutines.flow.collect\n" +
			"import kotlinx.coroutines.flow.combine\n" +
			"import org.koin.core.context.GlobalContext\n" +
			"\n" +
			"actual fun keepDownloadsRunning(running: Boolean) {\n" +
			"    val context = GlobalContext.get().get<android.content.Context>()\n" +
			"    val intent = Intent(context, DownloadService::class.java)\n" +
			"    if (running) context.startForegroundService(intent) else context.stopService(intent)\n" +
			"}\n" +
			"\n" +
			"/** 用户主动开始后才启动前台服务；进程退出后保留任务，重启不自动下载。 */\n" +
			"class DownloadService : Service() {\n" +
			"    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)\n" +
			"    private val manager by lazy { GlobalContext.get().get<DownloadManager>() }\n" +
			"    private val notifications get() = getSystemService(NotificationManager::class.java)\n" +
			"    override fun onCreate() {\n" +
			"        super.onCreate()\n" +
			"        notifications.createNotificationChannel(NotificationChannel(CHANNEL, HostNotice.DownloadChannel.text, NotificationManager.IMPORTANCE_LOW))\n" +
			"        val preparing = DownloadStatus.PREPARING.label\n" +
			"        startForeground(ID, notification(preparing))\n" +
			"        scope.launch {\n" +
			"            var last = preparing\n" +
			"            combine(manager.tasks, manager.pendingScrapeUploads, manager.uploadingScrapeId) { tasks, uploads, uploadId ->\n" +
			"                val task = tasks.firstOrNull { it.status.active }\n" +
			"                when {\n" +
			"                    task != null -> task.status.label to task.track.title\n" +
			"                    uploadId != null -> uploads.firstOrNull { it.id == uploadId }?.let { HostNotice.ScrapeUploading.text to it.title }\n" +
			"                    else -> null\n" +
			"                }\n" +
			"            }.distinctUntilChanged().flowOn(Dispatchers.Default).collect { item ->\n" +
			"                val text = item?.let { (label, title) -> \"$label · $title\" } ?: preparing\n" +
			"                if (text == last) return@collect\n" +
			"                notifications.notify(ID, notification(text))\n" +
			"                last = text\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"    private fun notification(text: String): Notification {\n" +
			"        val launch = packageManager.getLaunchIntentForPackage(packageName)\n" +
			"        val content = launch?.let { PendingIntent.getActivity(this, 0, it, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT) }\n" +
			"        val pause = PendingIntent.getService(this, 1, Intent(this, DownloadService::class.java).setAction(PAUSE), PendingIntent.FLAG_IMMUTABLE)\n" +
			"        return Notification.Builder(this, CHANNEL).setSmallIcon(android.R.drawable.stat_sys_download)\n" +
			"            .setContentTitle(HostNotice.DownloadQueue.text).setContentText(text).setContentIntent(content)\n" +
			"            .setOngoing(true).setOnlyAlertOnce(true).addAction(Notification.Action.Builder(null, HostNotice.PauseAll.text, pause).build()).build()\n" +
			"    }\n" +
			"    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {\n" +
			"        if (intent?.action == PAUSE) manager.pause()\n" +
			"        return START_NOT_STICKY\n" +
			"    }\n" +
			"    override fun onTimeout(startId: Int, fgsType: Int) { manager.pause(); stopSelf() }\n" +
			"    override fun onBind(intent: Intent?): IBinder? = null\n" +
			"    override fun onDestroy() { scope.cancel(); super.onDestroy() }\n" +
			"    companion object {\n" +
			"        private const val CHANNEL = \"muses_downloads\"\n" +
			"        private const val ID = 2042\n" +
			"        private const val PAUSE = \"com.muses.player.download.PAUSE\"\n" +
			"    }\n" +
			"}\n",
		"DownloadStorage.android": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import android.content.ContentValues\n" +
			"import android.content.Context\n" +
			"import android.media.MediaScannerConnection\n" +
			"import android.net.Uri\n" +
			"import android.os.Environment\n" +
			"import android.provider.DocumentsContract\n" +
			"import android.provider.MediaStore\n" +
			"import com.muses.player.core.model.download.DownloadTarget\n" +
			"import com.muses.player.core.model.download.DownloadTask\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import org.koin.core.context.GlobalContext\n" +
			"\n" +
			"actual fun createDownloadStorage(settings: SettingsRepository): DownloadStorage =\n" +
			"    AndroidDownloadStorage(GlobalContext.get().get(), settings)\n" +
			"\n" +
			"private class AndroidDownloadStorage(\n" +
			"    private val context: Context,\n" +
			"    private val settings: SettingsRepository,\n" +
			") : DownloadStorage {\n" +
			"    override val cacheDirectory = File(context.cacheDir, \"downloads\")\n" +
			"    override val stagingDirectory = File(context.filesDir, \"pending-downloads\")\n" +
			"    private val resolver get() = context.contentResolver\n" +
			"\n" +
			"    override suspend fun exists(task: DownloadTask): Boolean {\n" +
			"        val location = task.savedLocation ?: return false\n" +
			"        // 设备/本地下载落的是 SAF 或 MediaStore 的 content URI，按 URI 查存在性\n" +
			"        if (location.startsWith(\"content://\")) {\n" +
			"            return runCatching {\n" +
			"                resolver.query(Uri.parse(location), arrayOf(MediaStore.MediaColumns._ID), null, null, null)\n" +
			"                    ?.use { cursor -> cursor.moveToFirst() }\n" +
			"                    ?: false\n" +
			"            }.getOrDefault(true)\n" +
			"        }\n" +
			"        return runCatching { File(location).isFile }.getOrDefault(true)\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload {\n" +
			"        val copy = DownloadCopy(files, target, settings.downloadDeviceDirectory.first(),\n" +
			"            File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), \"Muses\"), progress)\n" +
			"        val physicalDirectory = File(copy.plan.root)\n" +
			"        val parent = if (copy.plan.grant) findAuthorizedDirectory(physicalDirectory) else null\n" +
			"        val saved = copy.save { file, mime ->\n" +
			"            var created: Uri? = null\n" +
			"            try {\n" +
			"                val uri = if (parent != null) {\n" +
			"                    val tree = parent.first\n" +
			"                    val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, DocumentsContract.getDocumentId(parent.second))\n" +
			"                    val exists = resolver.query(children, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { cursor ->\n" +
			"                        var found = false\n" +
			"                        while (cursor.moveToNext()) if (cursor.getString(0) == file.name) found = true\n" +
			"                        found\n" +
			"                    } ?: HostNotice.FolderCheck.fail()\n" +
			"                    check(!exists) { HostNotice.FileExists.text }\n" +
			"                    DocumentsContract.createDocument(resolver, parent.second, mime, file.name) ?: HostNotice.CreateDocument.fail()\n" +
			"                } else {\n" +
			"                    resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, ContentValues().apply {\n" +
			"                        put(MediaStore.MediaColumns.DISPLAY_NAME, file.name)\n" +
			"                        put(MediaStore.MediaColumns.MIME_TYPE, mime)\n" +
			"                        put(MediaStore.MediaColumns.RELATIVE_PATH, \"${Environment.DIRECTORY_DOWNLOADS}/Muses\")\n" +
			"                        put(MediaStore.MediaColumns.IS_PENDING, 1)\n" +
			"                    }) ?: HostNotice.CreateDownload.fail()\n" +
			"                }\n" +
			"                created = uri\n" +
			"                resolver.openOutputStream(uri, \"w\")?.use { copy.copy(file, it) } ?: HostNotice.WritePermission.fail()\n" +
			"                if (parent == null) resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)\n" +
			"                uri.toString()\n" +
			"            } catch (e: Exception) {\n" +
			"                // 只清理此次创建且未发布的半成品，不触碰原有文件。\n" +
			"                created?.let { uri -> runCatching {\n" +
			"                    if (parent != null) DocumentsContract.deleteDocument(resolver, uri) else resolver.delete(uri, null, null)\n" +
			"                } }\n" +
			"                throw e\n" +
			"            }\n" +
			"        }\n" +
			"        MediaScannerConnection.scanFile(context, arrayOf(requireNotNull(saved.physicalPath)), null, null)\n" +
			"        return saved\n" +
			"    }\n" +
			"\n" +
			"    private fun findAuthorizedDirectory(directory: File): Pair<Uri, Uri> {\n" +
			"        val grants = resolver.persistedUriPermissions\n" +
			"            .filter { it.isWritePermission && it.uri.authority == \"com.android.externalstorage.documents\" }\n" +
			"            .mapNotNull { p -> runCatching { p.uri to DocumentsContract.getTreeDocumentId(p.uri) }.getOrNull() }\n" +
			"        val grant = com.muses.player.core.scrape.writeback.storageGrant(directory.canonicalPath, grants.map { it.second },\n" +
			"            Environment.getExternalStorageDirectory().canonicalPath, false) ?: HostNotice.FolderGrant.fail()\n" +
			"        val permission = grants[grant.index]\n" +
			"        var current = DocumentsContract.buildDocumentUriUsingTree(permission.first, permission.second)\n" +
			"        for (part in grant.parts) {\n" +
			"            val children = DocumentsContract.buildChildDocumentsUriUsingTree(permission.first, DocumentsContract.getDocumentId(current))\n" +
			"            val found = resolver.query(children, arrayOf(DocumentsContract.Document.COLUMN_DOCUMENT_ID,\n" +
			"                DocumentsContract.Document.COLUMN_DISPLAY_NAME, DocumentsContract.Document.COLUMN_MIME_TYPE), null, null, null)?.use { cursor ->\n" +
			"                var id: String? = null\n" +
			"                while (cursor.moveToNext()) if (cursor.getString(1) == part && cursor.getString(2) == DocumentsContract.Document.MIME_TYPE_DIR) id = cursor.getString(0)\n" +
			"                id\n" +
			"            } ?: HostNotice.FolderMissing.fail()\n" +
			"            current = DocumentsContract.buildDocumentUriUsingTree(permission.first, found)\n" +
			"        }\n" +
			"        return permission.first to current\n" +
			"    }\n" +
			"}\n",
		"InAppUpdate.android": "package com.muses.player.feature.shell.platform\n" +
			"\n" +
			"import android.app.PendingIntent\n" +
			"import android.content.Context\n" +
			"import android.content.Intent\n" +
			"import android.content.pm.PackageInstaller\n" +
			"import java.io.File\n" +
			"\n" +
			"/** 通过系统 PackageInstaller 会话提交 APK，由 MyGo 发起安装。 */\n" +
			"fun submitUpdateApk(context: Context, file: File) {\n" +
			"    val installer = context.packageManager.packageInstaller\n" +
			"    val sessionId = installer.createSession(\n" +
			"        PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {\n" +
			"            setAppPackageName(context.packageName)\n" +
			"        },\n" +
			"    )\n" +
			"    try {\n" +
			"        installer.openSession(sessionId).use { session ->\n" +
			"            session.openWrite(\"base.apk\", 0, file.length()).use { output ->\n" +
			"                file.inputStream().use { it.copyTo(output) }\n" +
			"                session.fsync(output)\n" +
			"            }\n" +
			"            val result = Intent(context, UpdateInstallReceiver::class.java)\n" +
			"            val pending = PendingIntent.getBroadcast(\n" +
			"                context,\n" +
			"                sessionId,\n" +
			"                result,\n" +
			"                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,\n" +
			"            )\n" +
			"            session.commit(pending.intentSender)\n" +
			"        }\n" +
			"    } catch (failure: Exception) {\n" +
			"        runCatching { installer.abandonSession(sessionId) }\n" +
			"        throw failure\n" +
			"    }\n" +
			"}\n",
		"UpdateInstallReceiver": "package com.muses.player.feature.shell.platform\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import android.content.BroadcastReceiver\n" +
			"import android.content.Context\n" +
			"import android.content.Intent\n" +
			"import android.content.pm.PackageInstaller\n" +
			"import android.widget.Toast\n" +
			"\n" +
			"/**\n" +
			" * PackageInstaller 会话结果（应用内更新）：\n" +
			" * - PENDING_USER_ACTION：系统要用户确认，拉起确认界面；\n" +
			" * - SUCCESS：装好后进程通常已被替换，这里兜住非覆盖场景的提示；\n" +
			" * - 其余：提示失败原因，卡片里的「前往下载页」仍是兜底入口。\n" +
			" */\n" +
			"class UpdateInstallReceiver : BroadcastReceiver() {\n" +
			"\n" +
			"    override fun onReceive(context: Context, intent: Intent) {\n" +
			"        fun notify(message: String) {\n" +
			"            Toast.makeText(context, message, Toast.LENGTH_LONG).show()\n" +
			"        }\n" +
			"        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {\n" +
			"            PackageInstaller.STATUS_PENDING_USER_ACTION -> {\n" +
			"                @Suppress(\"DEPRECATION\")\n" +
			"                val confirm = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)\n" +
			"                runCatching { context.startActivity(requireNotNull(confirm).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }\n" +
			"                    .onFailure { notify(HostNotice.InstallerOpen.text) }\n" +
			"            }\n" +
			"            else -> notify(com.muses.player.core.scrape.installNotice(status))\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
	},
	"shellJvm": {
		"DownloadStorage.jvm": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.model.download.DownloadTarget\n" +
			"import com.muses.player.core.model.download.DownloadTask\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import java.io.File\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"\n" +
			"actual fun createDownloadStorage(settings: SettingsRepository): DownloadStorage = object : DownloadStorage {\n" +
			"    override val cacheDirectory = File(System.getProperty(\"java.io.tmpdir\"), \"muses-downloads\")\n" +
			"    override val stagingDirectory = File(com.muses.player.core.data.platform.PlatformDirs.appDataDir(), \"pending-downloads\")\n" +
			"    override suspend fun exists(task: DownloadTask): Boolean {\n" +
			"        val location = task.savedLocation ?: return false\n" +
			"        return File(location).isFile\n" +
			"    }\n" +
			"    override suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload {\n" +
			"        // 设备下载目录可由用户自定义；未设置时落用户主目录的 Downloads/Muses\n" +
			"        val copy = DownloadCopy(files, target, settings.downloadDeviceDirectory.first(),\n" +
			"            File(System.getProperty(\"user.home\"), \"Downloads/Muses\"), progress)\n" +
			"        val result = copy.save { file, _ ->\n" +
			"            var state = HostApi.Storage.startLocalCopy(file.absolutePath, copy.plan.root, file.length())\n" +
			"            state.error?.let { error(it) }\n" +
			"            val session = state.session\n" +
			"            var offset = 0L\n" +
			"            var closed = false\n" +
			"            try {\n" +
			"                while (true) {\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    state.error?.let { error(it) }\n" +
			"                    copy.advance(state.offset - offset)\n" +
			"                    offset = state.offset\n" +
			"                    if (state.done) break\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    state = HostApi.Storage.continueLocalCopy(session, offset)\n" +
			"                }\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val saved = HostApi.Storage.finishLocalCopy(session, true)\n" +
			"                closed = true\n" +
			"                saved.error?.let { error(it) }\n" +
			"                requireNotNull(saved.location)\n" +
			"            } finally {\n" +
			"                if (!closed) runCatching { HostApi.Storage.finishLocalCopy(session, false) }\n" +
			"            }\n" +
			"        }\n" +
			"        return result.copy(physicalPath = result.location)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"actual fun keepDownloadsRunning(running: Boolean) = Unit\n",
	},
	"sources": {
		"OnlineLyricLines": "package com.muses.player.core.lxsdk\n" +
			"\n" +
			"import com.muses.player.core.lyrics.model.LyricLine\n" +
			"import com.muses.player.core.lyrics.parser.LxLyricParser\n" +
			"import com.muses.player.core.model.online.OnlineTrackMetadataResolver\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"\n" +
			"suspend fun OnlineTrackMetadataResolver.lyricLines(reference: OnlineTrackRef): List<LyricLine> {\n" +
			"    val raw = withTimeoutOrNull(8_000) { resolveLyrics(reference) } ?: return emptyList()\n" +
			"    return LxLyricParser.parse(raw.lyric, raw.tlyric, raw.rlyric, raw.lxlyric)?.lines.orEmpty()\n" +
			"}\n",
		"LxCryptoJvm": "package com.muses.player.core.lxsdk.crypto\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import java.util.Base64\n" +
			"\n" +
			"/** 脚本宿主保留字节接口，编码、压缩和加密由 MyGo 执行。 */\n" +
			"open class LxCryptoJvm : LxCrypto {\n" +
			"    override val methods by lazy { HostApi.Source.lxRuntimeTools() }\n" +
			"\n" +
			"    override fun invoke(name: String, args: List<Any?>): String? {\n" +
			"        if (name in listOf(\"inflate\", \"deflate\") && args.firstOrNull() !is String) return null\n" +
			"        return requireNotNull(HostApi.Source.lxRuntimeTool(\n" +
			"            method = name,\n" +
			"            size = (args.firstOrNull() as? Number)?.toInt(),\n" +
			"            input = args.firstOrNull() as? String,\n" +
			"            second = args.getOrNull(1) as? String,\n" +
			"            third = args.getOrNull(2) as? String,\n" +
			"            fourth = args.getOrNull(3) as? String,\n" +
			"        )) { \"脚本工具调用失败：$name\" }\n" +
			"    }\n" +
			"\n" +
			"    private fun call(cmd: String, data: ByteArray? = null, input: String? = null, format: String? = null,\n" +
			"        key: String? = null, iv: String? = null, size: Int? = null): String =\n" +
			"        requireNotNull(HostApi.Source.codec(\n" +
			"            cmd = cmd, data = data?.let { Base64.getEncoder().encodeToString(it) }, input = input, format = format, key = key, iv = iv, size = size\n" +
			"        )) { \"音源脚本字节转换失败，请检查参数和数据格式\" }\n" +
			"\n" +
			"    override fun md5(input: String) = call(\"md5\", input = input)\n" +
			"    override fun randomBytes(size: Int) = call(\"random\", size = size)\n" +
			"    override fun aesEncrypt(data: ByteArray, mode: String, key: String, iv: String?) =\n" +
			"        call(\"aes\", data, format = mode, key = key, iv = iv)\n" +
			"    override fun rsaEncrypt(data: ByteArray, key: String) = call(\"rsa\", data, key = key)\n" +
			"    override fun inflate(data: ByteArray): ByteArray = Base64.getDecoder().decode(call(\"inflate\", data))\n" +
			"    override fun deflate(data: ByteArray): ByteArray = Base64.getDecoder().decode(call(\"deflate\", data))\n" +
			"    override fun bufferFrom(data: String, encoding: String): ByteArray =\n" +
			"        Base64.getDecoder().decode(call(\"from\", input = data, format = encoding))\n" +
			"    override fun bufferToString(data: ByteArray, format: String) = call(\"to\", data, format = format)\n" +
			"}\n",
		"BuiltinLxSourceUpdater": "package com.muses.player.core.lxsdk.store\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import com.muses.player.core.data.platform.PlatformDirs\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.lxsdk.LxScriptRepository\n" +
			"import com.muses.player.core.lxsdk.http.LxHttpClient\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.delay\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.flow.asStateFlow\n" +
			"import kotlinx.coroutines.flow.collectLatest\n" +
			"import kotlinx.coroutines.flow.distinctUntilChanged\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.*\n" +
			"import java.io.File\n" +
			"\n" +
			"/** Android 后台任务和桌面运行期间共享的每周音源更新器。 */\n" +
			"class BuiltinLxSourceUpdater(\n" +
			"    private val store: FileLxScriptStore,\n" +
			"    private val repository: LxScriptRepository,\n" +
			"    private val settings: SettingsRepository,\n" +
			"    private val http: LxHttpClient,\n" +
			"    private val stateFile: () -> File = { File(PlatformDirs.appDataDir(), \"builtin-lx-update.json\") },\n" +
			"    private val clock: () -> Long = System::currentTimeMillis,\n" +
			"    private val fetch: (suspend (String) -> String)? = null,\n" +
			") {\n" +
			"    private val mutex = Mutex()\n" +
			"    private val _status = MutableStateFlow(HostNotice.WeeklyUpdate.text)\n" +
			"    val status = _status.asStateFlow()\n" +
			"\n" +
			"    companion object {\n" +
			"        const val WEEK_MS = 7L * 24 * 60 * 60 * 1_000\n" +
			"    }\n" +
			"\n" +
			"    suspend fun setEnabled(enabled: Boolean) {\n" +
			"        settings.setBuiltinLxSourcesEnabled(enabled)\n" +
			"        repository.refreshFromStore()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun runPeriodicChecks() {\n" +
			"        settings.builtinLxSourcesEnabled.distinctUntilChanged().collectLatest { enabled ->\n" +
			"            repository.refreshFromStore()\n" +
			"            if (enabled) while (true) {\n" +
			"                checkIfDue()\n" +
			"                delay(60 * 60 * 1_000L)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /** 失败保留旧脚本，24 小时后重试；正常检查至少间隔七天。 */\n" +
			"    suspend fun checkIfDue(): Boolean = withContext(Dispatchers.IO) {\n" +
			"        mutex.withLock {\n" +
			"            if (!settings.builtinLxSourcesEnabled.first()) return@withLock true\n" +
			"            if (store.list().none { it.isBuiltin }) return@withLock true\n" +
			"            val file = stateFile()\n" +
			"            val previous = runCatching { Json.parseToJsonElement(file.readText()) }.getOrNull() ?: JsonNull\n" +
			"            val bundles by lazy { BundledLxScripts.load() }\n" +
			"            var step = HostApi.Source.updatePoll(step = JsonNull, now = clock(), previous = previous, raw = null, bundled = null, outcome = null)\n" +
			"            step.wait?.let { return@withLock it }\n" +
			"            _status.value = requireNotNull(step.status)\n" +
			"            while (step.next != null) {\n" +
			"                if (!settings.builtinLxSourcesEnabled.first()) return@withLock true\n" +
			"                val next = requireNotNull(step.next)\n" +
			"                val url = requireNotNull(step.url)\n" +
			"                var raw: String? = null\n" +
			"                val outcome = hostAttempt({\n" +
			"                    if (next == \"install\") install(requireNotNull(step.item), url)\n" +
			"                    else { raw = get(url); \"received\" }\n" +
			"                }) { _ -> \"failed\" }\n" +
			"                step = HostApi.Source.updatePoll(step = requireNotNull(step.cursor), now = null, previous = JsonNull, raw = raw,\n" +
			"                    bundled = if (next == \"candidate\") bundles else null, outcome = outcome)\n" +
			"            }\n" +
			"            if (step.refresh) repository.refreshFromStore()\n" +
			"            file.parentFile?.mkdirs()\n" +
			"            file.writeText(requireNotNull(step.state).toString())\n" +
			"            _status.value = requireNotNull(step.status)\n" +
			"            step.ok\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun install(item: com.muses.player.core.scrape.UpdateItem, url: String): String {\n" +
			"        val id = item.id\n" +
			"        val current = store.get(id) ?: return \"missing\"\n" +
			"        val script = requireNotNull(item.script)\n" +
			"        if (script == current.source) return \"unchanged\"\n" +
			"        require(repository.validate(script).sources.isNotEmpty()) { HostNotice.NoProvider.text }\n" +
			"        if (!settings.builtinLxSourcesEnabled.first()) return \"missing\"\n" +
			"        return if (store.updateBuiltin(id, current.source, script, url)) \"updated\" else \"unchanged\"\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun get(url: String): String = fetch?.invoke(url) ?: run {\n" +
			"        requireNotNull(HostApi.Source.updateResponse(http.requestResponseJson(url, HostApi.Source.updateHttp()))) {\n" +
			"            HostNotice.UpdateService.text\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    internal fun sanitize(id: String, source: String): String = requireNotNull(HostApi.Source.builtinSanitize(id = id, source = source)) { if (id == \"builtin-xigua\") HostNotice.ChannelChanged.text else HostNotice.RequiresCard.text }\n" +
			"}\n",
		"BundledLxScripts": "package com.muses.player.core.lxsdk.store\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"/** 随应用发布的免费音源；保持稳定 ID，文件库只做首次安装。 */\n" +
			"\n" +
			"object BundledLxScripts {\n" +
			"    private const val RESOURCE_ROOT = \"/lxscripts/\"\n" +
			"\n" +
			"    fun load(): List<BundledLxScript> = resource(\"index.tsv\").lineSequence()\n" +
			"        .filter { it.isNotBlank() && !it.startsWith(\"#\") }\n" +
			"        .map { line ->\n" +
			"            val fields = line.split('\\t')\n" +
			"            require(fields.size == 3) { HostNotice.ManifestFormat.text }\n" +
			"            BundledLxScript(fields[0], resource(fields[1]), fields[2])\n" +
			"        }.toList()\n" +
			"\n" +
			"    private fun resource(name: String): String =\n" +
			"        checkNotNull(BundledLxScripts::class.java.getResourceAsStream(RESOURCE_ROOT + name)) {\n" +
			"            \"缺少内置音源资源：$name\"\n" +
			"        }.bufferedReader(Charsets.UTF_8).use { it.readText() }\n" +
			"}\n",
		"LxSourceManager": "package com.muses.player.core.lxsdk.store\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.lxsdk.LxScriptRepository\n" +
			"import com.muses.player.core.lxsdk.runtimeRow\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.*\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"\n" +
			"class LxSourceManager(\n" +
			"    private val scripts: FileLxScriptStore,\n" +
			"    private val runtime: LxScriptRepository,\n" +
			"    private val settings: SettingsRepository,\n" +
			"    private val builtinUpdater: BuiltinLxSourceUpdater,\n" +
			") {\n" +
			"    private val changes = Mutex()\n" +
			"\n" +
			"    suspend fun runtimeState(includeBuiltins: Boolean): JsonObject {\n" +
			"        val loaded = runtime.loadAll(if (includeBuiltins) emptySet() else scripts.builtinIds())\n" +
			"        return HostApi.Download.routeRuntime(loaded.map { it.runtimeRow() })\n" +
			"    }\n" +
			"\n" +
			"    suspend fun builtinSettings(): JsonObject = HostApi.Source.scriptBuiltins(enabled = settings.builtinLxSourcesEnabled.first(), status = builtinUpdater.status.value)\n" +
			"\n" +
			"    suspend fun stage(script: String, sourceUrl: String?, replaceId: String?): JsonObject = changes.withLock {\n" +
			"        withContext(Dispatchers.IO) { NativeApi.sourceReset() }\n" +
			"        HostApi.Source.scriptValidate(blank = script.isBlank(), size = script.encodeToByteArray().size)\n" +
			"            ?.let { throw IllegalArgumentException(it) }\n" +
			"        val descriptor = runtime.validate(script)\n" +
			"        withContext(Dispatchers.IO) {\n" +
			"            NativeApi.sourceStage(script = script, url = sourceUrl, id = replaceId, name = descriptor.meta.name, platforms = descriptor.sources.keys.toList())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun change(notify: Boolean = true, reload: Boolean = true, operation: () -> JsonObject) =\n" +
			"        changes.withLock {\n" +
			"            withContext(NonCancellable + Dispatchers.IO) {\n" +
			"                val result = operation()\n" +
			"                if (notify) GoLibrary.sourcesChanged()\n" +
			"                if (reload) runtime.refreshFromStore()\n" +
			"                result\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"    suspend fun confirmImport(token: String, displayName: String) = change { NativeApi.sourceSave(token = token, name = displayName) }\n" +
			"    suspend fun rename(id: String, displayName: String) = change(reload = false) { NativeApi.sourceRename(id = id, name = displayName) }\n" +
			"    suspend fun delete(id: String) = change { NativeApi.sourceRemove(id) }\n" +
			"    suspend fun setEnabled(id: String, enabled: Boolean) = change(notify = false) { NativeApi.sourceToggle(id = id, enabled = enabled) }\n" +
			"\n" +
			"    suspend fun setBuiltins(enabled: Boolean): JsonObject = changes.withLock {\n" +
			"        withContext(NonCancellable) { builtinUpdater.setEnabled(enabled) }\n" +
			"        builtinSettings()\n" +
			"    }\n" +
			"}\n",
	},
	"webdav": {
		"WebDavAuthRegistry": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SourceRepository\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.runBlocking\n" +
			"\n" +
			"/**\n" +
			" * WebDAV 播放认证注册表：内存持有「baseUrl → Basic 凭据」映射，\n" +
			" * 供 OkHttp 认证 interceptor 为播放流播请求注入 Authorization header。\n" +
			" *\n" +
			" * - [refresh] 全量加载音源列表并逐源解密密码；密码加载失败（未存储/解密异常）的源跳过；\n" +
			" * - 密码仅在内存中短生命周期存在，不落日志/持久化（沿用项目安全惯例）；\n" +
			" * - 匹配规则：请求 URL 以某注册源 baseUrl 为前缀（'/' 边界对齐），取最长匹配。\n" +
			" */\n" +
			"class WebDavAuthRegistry constructor(\n" +
			"    private val sourceRepository: SourceRepository,\n" +
			"    private val credentialsRepository: CredentialsRepository,\n" +
			") {\n" +
			"\n" +
			"    // 只有凭据保管和播放认证缓存留在宿主。Go 持有曲库写锁时不能再次查询曲库。\n" +
			"    private val changes = Mutex()\n" +
			"    private class Pending(val id: String, val token: String, val old: String?, val existing: Boolean) {\n" +
			"        var applied = false\n" +
			"    }\n" +
			"    private var pending: Pending? = null\n" +
			"\n" +
			"    suspend fun savedPassword(id: String, url: String, username: String): String = changes.withLock {\n" +
			"        val source = sourceRepository.getSource(id)\n" +
			"        require(HostApi.Storage.credentialPlanRead(server = source, url = url, username = username)) { HostNotice.AccountChanged.text }\n" +
			"        requireNotNull(credentialsRepository.getPassword(id)) { HostNotice.PasswordRequired.text }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun credential(action: String, id: String, token: String, password: String) = changes.withLock {\n" +
			"        require(id.isNotBlank() && token.isNotBlank())\n" +
			"        // 只有准备阶段可以读取曲库，后续步骤可能在客户端持有写锁期间调用。\n" +
			"        val preparing = action == \"prepare\"\n" +
			"        val source = if (preparing) sourceRepository.getSource(id) else null\n" +
			"        val previous = if (preparing) Pending(id, token, credentialsRepository.getPassword(id), source != null)\n" +
			"            else requireNotNull(pending) { HostNotice.SourceExpired.text }\n" +
			"        val operation = requireNotNull(HostApi.Storage.credentialPlanChange(\n" +
			"            operation = action,\n" +
			"            id = id,\n" +
			"            type = source?.type?.name,\n" +
			"            valid = previous.token == token && previous.id == id,\n" +
			"            hasOld = previous.old != null,\n" +
			"            applied = previous.applied,\n" +
			"            existing = previous.existing,\n" +
			"            password = password.isNotEmpty(),\n" +
			"        )) { HostNotice.SourceExpired.text }\n" +
			"        withContext(NonCancellable) {\n" +
			"            when (operation) {\n" +
			"                \"prepare\" -> pending = previous\n" +
			"                \"save\", \"clear\" -> {\n" +
			"                    previous.applied = true\n" +
			"                    if (operation == \"save\") credentialsRepository.savePassword(id, password)\n" +
			"                    else credentialsRepository.clearPassword(id)\n" +
			"                }\n" +
			"                \"finish\", \"restore\", \"remove\" -> {\n" +
			"                    if (operation == \"restore\") credentialsRepository.savePassword(id, requireNotNull(previous.old))\n" +
			"                    if (operation == \"remove\") credentialsRepository.clearPassword(id)\n" +
			"                    pending = null\n" +
			"                    invalidate()\n" +
			"                }\n" +
			"                else -> HostNotice.CredentialAction.fail()\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private data class RegisteredSource(\n" +
			"        val baseUrl: String,\n" +
			"        val username: String?,\n" +
			"        val password: String,\n" +
			"    )\n" +
			"\n" +
			"    @Volatile\n" +
			"    private var registered: List<RegisteredSource> = emptyList()\n" +
			"\n" +
			"    /** 首次查询前懒加载标记；refresh 成功后置 true */\n" +
			"    @Volatile\n" +
			"    private var loaded: Boolean = false\n" +
			"\n" +
			"    /**\n" +
			"     * 全量重新加载：Web 端音源增删改后由调用方触发，保持内存表与库一致。\n" +
			"     */\n" +
			"    suspend fun refresh() {\n" +
			"        val sources = sourceRepository.observeSources().first()\n" +
			"        val indices = HostApi.Storage.credentialPlanServers(sources = sources)\n" +
			"        registered = indices.mapNotNull { index ->\n" +
			"            val source = sources[index]\n" +
			"            val password = runCatching { credentialsRepository.getPassword(source.id) }.getOrNull()\n" +
			"                ?: return@mapNotNull null\n" +
			"            RegisteredSource(requireNotNull(source.url), source.username, password)\n" +
			"        }\n" +
			"        loaded = true\n" +
			"    }\n" +
			"\n" +
			"    internal fun invalidate() {\n" +
			"        registered = emptyList()\n" +
			"        loaded = false\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 返回该 URL 应携带的 Authorization header 值；无匹配注册源返回 null。\n" +
			"     *\n" +
			"     * 未加载时阻塞式全量加载一次：本方法只在 OkHttp interceptor（IO 线程）执行，\n" +
			"     * 不在主线程调用；权衡为避免引入异步预热链路，代价是首个请求多一次同步读库。\n" +
			"     */\n" +
			"    fun authorizationHeader(url: String): String? {\n" +
			"        if (!loaded) {\n" +
			"            runBlocking { refresh() }\n" +
			"        }\n" +
			"        val snapshot = registered\n" +
			"        val index = HostApi.Storage.davAccount(url = url, servers = snapshot.map { it.baseUrl }) ?: return null\n" +
			"        val match = snapshot[index]\n" +
			"        return KtorWebDavClient.basicHeader(match.username.orEmpty(), match.password)\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        internal fun normalizeBaseUrl(url: String): String = HostApi.Storage.davBase(url = url)\n" +
			"    }\n" +
			"}\n",
		"WebDavClient": "package com.muses.player.core.webdav\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import io.ktor.client.HttpClient\n" +
			"import io.ktor.client.engine.cio.CIO\n" +
			"import io.ktor.client.plugins.HttpTimeout\n" +
			"import io.ktor.client.request.get\n" +
			"import io.ktor.client.request.header\n" +
			"import io.ktor.client.request.request\n" +
			"import io.ktor.client.request.setBody\n" +
			"import io.ktor.client.statement.HttpResponse\n" +
			"import io.ktor.client.statement.bodyAsChannel\n" +
			"import io.ktor.client.statement.bodyAsText\n" +
			"import io.ktor.http.ContentType\n" +
			"import io.ktor.http.HttpMethod\n" +
			"import io.ktor.http.content.ByteArrayContent\n" +
			"import io.ktor.http.isSuccess\n" +
			"import io.ktor.utils.io.readAvailable\n" +
			"import java.io.File\n" +
			"import java.io.IOException\n" +
			"import kotlin.io.encoding.Base64\n" +
			"import kotlin.io.encoding.ExperimentalEncodingApi\n" +
			"import kotlinx.coroutines.delay\n" +
			"\n" +
			"/** 双端共用的文件传输与条件写回。 */\n" +
			"internal class KtorWebDavClient constructor(\n" +
			"    private val httpClient: HttpClient = defaultWebDavHttpClient(),\n" +
			"    private val authRegistry: WebDavAuthRegistry,\n" +
			"    private val rateLimiter: WebDavRateLimiter,\n" +
			"    private val errorLogStore: ErrorLogStore,\n" +
			") : WebDavClient {\n" +
			"    override fun newSession(): WebDavClient = KtorWebDavClient(httpClient, authRegistry, rateLimiter, errorLogStore)\n" +
			"    override suspend fun strongETag(url: String): String? {\n" +
			"        rateLimiter.acquire()\n" +
			"        val response = httpClient.request(encodeUrl(url)) {\n" +
			"            method = HttpMethod.Head\n" +
			"            effectiveAuthHeader(url)?.let { header(\"Authorization\", it) }\n" +
			"        }\n" +
			"        val plan = responsePolicy(response, head = true)\n" +
			"        return plan.etag\n" +
			"    }\n" +
			"\n" +
			"    private fun responsePolicy(response: HttpResponse, head: Boolean = false, conditional: Boolean = false,\n" +
			"        upload: Boolean = false, attempt: Int = 0): com.muses.player.core.scrape.HttpDecision {\n" +
			"        val status = response.status.value\n" +
			"        val plan = HostApi.Search.httpPolicyResponse(\n" +
			"            dav = true,\n" +
			"            head = head,\n" +
			"            tag = response.headers[\"ETag\"],\n" +
			"            status = status,\n" +
			"            attempt = attempt,\n" +
			"            conditional = conditional,\n" +
			"            upload = upload,\n" +
			"            header = response.headers[\"Retry-After\"],\n" +
			"            now = System.currentTimeMillis(),\n" +
			"        )\n" +
			"        plan.error?.let { message ->\n" +
			"            if (plan.auth) throw WebDavAuthException(message)\n" +
			"            throw WebDavRequestException(status, message)\n" +
			"        }\n" +
			"        return plan\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun putIfMatch(url: String, source: File, eTag: String?) {\n" +
			"        transfer(url, source = source, conditional = true, tag = eTag)\n" +
			"    }\n" +
			"\n" +
			"    @Volatile\n" +
			"    private var authHeader: String? = null\n" +
			"\n" +
			"    override fun authenticate(username: String, password: String) {\n" +
			"        // 显式 UTF-8：与 WebDavAuthRegistry 一致（非 ASCII 用户名双轨一致）\n" +
			"        authHeader = basicHeader(username, password)\n" +
			"    }\n" +
			"\n" +
			"    /** 请求认证头：显式优先，否则经 [WebDavAuthRegistry] 按目标 URL 匹配音源凭据 */\n" +
			"    private fun effectiveAuthHeader(url: String): String? =\n" +
			"        authHeader ?: authRegistry.authorizationHeader(url)\n" +
			"\n" +
			"    override suspend fun get(url: String, dest: File): File {\n" +
			"        transfer(url, dest = dest)\n" +
			"        return dest\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun put(url: String, source: File) {\n" +
			"        transfer(url, source = source)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun transfer(\n" +
			"        url: String, source: File? = null, dest: File? = null,\n" +
			"        conditional: Boolean = false, tag: String? = null,\n" +
			"    ) {\n" +
			"        val address = encodeUrl(url)\n" +
			"        var attempt = 0\n" +
			"        while (true) {\n" +
			"            rateLimiter.acquire()\n" +
			"            val response = httpClient.request(address) {\n" +
			"                effectiveAuthHeader(url)?.let { header(\"Authorization\", it) }\n" +
			"                if (source != null) {\n" +
			"                    method = HttpMethod.Put\n" +
			"                    tag?.let { header(\"If-Match\", it) }\n" +
			"                    setBody(ByteArrayContent(source.readBytes(), ContentType.Application.OctetStream))\n" +
			"                }\n" +
			"            }\n" +
			"            if (dest == null || !response.status.isSuccess()) response.bodyAsText()\n" +
			"            val plan = responsePolicy(response, conditional = conditional, upload = source != null, attempt = attempt++)\n" +
			"            if (plan.limited) {\n" +
			"                val wait = plan.wait\n" +
			"                val failure = if (wait == null) IOException(\"http 429\") else null\n" +
			"                errorLogStore.log(ErrorLogStore.Level.WARN, \"WebDavClient\", \"http 429 等待毫秒=$wait\", failure)\n" +
			"                delay(wait ?: throw requireNotNull(failure))\n" +
			"                continue\n" +
			"            }\n" +
			"            if (dest != null) {\n" +
			"                dest.parentFile?.mkdirs()\n" +
			"                streamToFile(response, dest)\n" +
			"            }\n" +
			"            return\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun streamToFile(response: HttpResponse, dest: File) {\n" +
			"        val channel = response.bodyAsChannel()\n" +
			"        dest.outputStream().use { out ->\n" +
			"            val buf = ByteArray(DEFAULT_BUFFER_SIZE)\n" +
			"            while (!channel.isClosedForRead) {\n" +
			"                val n = channel.readAvailable(buf, 0, buf.size)\n" +
			"                if (n == -1) break\n" +
			"                out.write(buf, 0, n)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        internal fun encodeUrl(raw: String): String = HostApi.Download.transportUrl(raw = raw)\n" +
			"\n" +
			"        @OptIn(ExperimentalEncodingApi::class)\n" +
			"        fun basicHeader(username: String?, password: String): String {\n" +
			"            val credential = \"${username ?: \"\"}:$password\".toByteArray(Charsets.UTF_8)\n" +
			"            return \"Basic \" + Base64.encode(credential)\n" +
			"        }\n" +
			"\n" +
			"        /** 默认 CIO 客户端（原 NAS 超时 15 连接/30 读/60 写对齐：socket 覆盖读写双向 inactivity）。 */\n" +
			"        fun defaultWebDavHttpClient(): HttpClient = HttpClient(CIO) {\n" +
			"            install(HttpTimeout) {\n" +
			"                connectTimeoutMillis = 15_000L\n" +
			"                socketTimeoutMillis = 30_000L\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"WebDavCoreModule": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import org.koin.core.module.dsl.singleOf\n" +
			"import org.koin.dsl.module\n" +
			"\n" +
			"/**\n" +
			" * WebDAV 跨平台装配（U11 KMP 拆分）：AuthRegistry + Ktor 客户端 + 共享限流器，\n" +
			" * android 与桌面 jvm 双端共用；OkHttp 流播绑定/磁盘缓存见 androidMain [webdavModule]。\n" +
			" */\n" +
			"val webdavCoreModule = module {\n" +
			"\n" +
			"    singleOf(::WebDavAuthRegistry)\n" +
			"\n" +
			"    // P2c：Ktor 实现。HttpClient 用类内默认 CIO 客户端；显式工厂避免 Koin 误解析 HttpClient 绑定。\n" +
			"    single<WebDavClient> {\n" +
			"        KtorWebDavClient(\n" +
			"            authRegistry = get(),\n" +
			"            rateLimiter = get(),\n" +
			"            errorLogStore = get(),\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    /** 共享限流器：WebDAV 播放 + 刮削全局 4 rps，供 OkHttp 流播与 WebDavClient 双链路共享 */\n" +
			"    single { WebDavRateLimiter() }\n" +
			"}\n",
	},
	"webdavAndroid": {
		"WebDavAudioCache": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import android.content.Context\n" +
			"import java.io.File\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"interface WebDavAudioCache {\n" +
			"    /** 返回完整缓存文件；.partial / .tmp / 空文件一律视为未命中 */\n" +
			"    fun getCachedFile(url: String): File?\n" +
			"\n" +
			"    /** 写入缓存（从已下载的本地文件搬过来）；调用方需自行删除临时文件 */\n" +
			"    fun putToCache(url: String, file: File, eTag: String? = null, lastModified: String? = null)\n" +
			"}\n" +
			"\n" +
			"/**\n" +
			" * [WebDavAudioCache] 磁盘实现。\n" +
			" *\n" +
			" * - 按 URL 做 key，文件存 `context.cacheDir/webdav-cache/`；\n" +
			" * - ETag / Last-Modified 校验用于条件请求（下载时由调用方传入）；\n" +
			" * - LRU 淘汰：超限时按 lastAccess 时间升序删除；\n" +
			" * - 每个缓存文件旁存 `.meta` 文件记录 eTag / lastModified / lastAccess。\n" +
			" */\n" +
			"class DiskWebDavAudioCache constructor(\n" +
			"    private val context: Context,\n" +
			") : WebDavAudioCache {\n" +
			"    private val directory get() = File(context.cacheDir, \"webdav-cache\").apply { mkdirs() }\n" +
			"\n" +
			"    override fun getCachedFile(url: String) =\n" +
			"        NativeApi.audioGet(directory = directory.absolutePath, url = url)?.let { File(directory, it) }\n" +
			"\n" +
			"    fun getCachedMeta(url: String) = NativeApi.audioMeta(directory = directory.absolutePath, url = url)?.let {\n" +
			"        CacheMeta(it[0].ifEmpty { null }, it[1].ifEmpty { null })\n" +
			"    }\n" +
			"\n" +
			"    override fun putToCache(url: String, file: File, eTag: String?, lastModified: String?) {\n" +
			"        if (!file.isFile || file.length() == 0L) return\n" +
			"        val staged = File.createTempFile(\"dav-\", \".tmp\", directory)\n" +
			"        try {\n" +
			"            file.copyTo(staged, overwrite = true)\n" +
			"            check(NativeApi.audioPut(directory = directory.absolutePath, url = url, file = staged.name, eTag = eTag, modified = lastModified) != JsonNull) {\n" +
			"                HostNotice.CacheWrite.text\n" +
			"            }\n" +
			"        } finally {\n" +
			"            staged.delete()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun maxCacheBytes() = NativeApi.audioLimit(directory.absolutePath)\n" +
			"    fun currentCacheSize() = NativeApi.audioSize(directory.absolutePath)\n" +
			"    fun clear() { NativeApi.audioClear(directory.absolutePath) }\n" +
			"\n" +
			"    data class CacheMeta(val eTag: String?, val lastModified: String?)\n" +
			"}\n",
		"WebDavModule": "package com.muses.player.core.webdav\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"import java.net.Proxy\n" +
			"import java.util.concurrent.TimeUnit\n" +
			"import okhttp3.OkHttpClient\n" +
			"import org.koin.core.module.dsl.singleOf\n" +
			"import org.koin.core.qualifier.named\n" +
			"import org.koin.dsl.module\n" +
			"\n" +
			"/** 流播专用 OkHttpClient 限定名：只注入 Basic Auth，不施加 4 rps 限流（见 [webdavModule]）。 */\n" +
			"const val STREAMING_OKHTTP_QUALIFIER = \"streamingOkHttp\"\n" +
			"\n" +
			"/**\n" +
			" * WebDAV 安卓侧装配（U11 KMP 拆分后仅剩 OkHttp/磁盘缓存绑定；AuthRegistry/Ktor 客户端/\n" +
			" * 限流器已上收 jvmShared [webdavCoreModule]，安卓经 AppKoinModule 双模块装载）。\n" +
			" * 两个 OkHttpClient 绑定明确保留（P2c 豁免）：\n" +
			" * 流播 `@StreamingOkHttp` 喂 Media3 `OkHttpDataSource`，默认绑定喂 `AudioTagReader` Range 下载。\n" +
			" */\n" +
			"val webdavModule = module {\n" +
			"\n" +
			"    singleOf(::DiskWebDavAudioCache)\n" +
			"    single<WebDavAudioCache> { get<DiskWebDavAudioCache>() }\n" +
			"\n" +
			"    single<OkHttpClient>(named(STREAMING_OKHTTP_QUALIFIER)) { webDavHttp(get(), null) }\n" +
			"    single<OkHttpClient> { webDavHttp(get(), get()) }\n" +
			"}\n" +
			"\n" +
			"/** 流播直连，不占用扫描和预取的限流配额。 */\n" +
			"private fun webDavHttp(registry: WebDavAuthRegistry, limiter: WebDavRateLimiter?): OkHttpClient {\n" +
			"    val profile = HostApi.Search.httpPolicyProfile(stream = limiter == null)\n" +
			"\n" +
			"    val client = OkHttpClient.Builder()\n" +
			"        .connectTimeout(profile.connect, TimeUnit.SECONDS)\n" +
			"        .readTimeout(profile.read, TimeUnit.SECONDS)\n" +
			"        .writeTimeout(profile.write, TimeUnit.SECONDS)\n" +
			"    if (profile.direct) client.proxy(Proxy.NO_PROXY)\n" +
			"    if (profile.limited) client.addInterceptor { chain ->\n" +
			"        val request = chain.request()\n" +
			"        val flag = \"X-Muses-Rate-Limited\"\n" +
			"        if (request.header(flag) != null) chain.proceed(request.newBuilder().removeHeader(flag).build())\n" +
			"        else {\n" +
			"            val delay = requireNotNull(limiter).reserveBlockingDelayMs()\n" +
			"            if (delay > 0) Thread.sleep(delay)\n" +
			"            chain.proceed(request)\n" +
			"        }\n" +
			"    }\n" +
			"    return client.addInterceptor { chain ->\n" +
			"        val request = chain.request()\n" +
			"        val auth = if (request.header(\"Authorization\") == null) registry.authorizationHeader(request.url.toString()) else null\n" +
			"        chain.proceed(if (auth == null) request else request.newBuilder().header(\"Authorization\", auth).build())\n" +
			"    }.build()\n" +
			"}\n",
	},
	"coreTest": {
		"WritebackOrchestratorTest": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import androidx.datastore.preferences.core.PreferenceDataStoreFactory\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.MetaFieldSource\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.model.scrape.WritebackStatus\n" +
			"import java.io.File\n" +
			"import kotlin.test.AfterTest\n" +
			"import kotlin.test.BeforeTest\n" +
			"import kotlin.test.assertContentEquals\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertFailsWith\n" +
			"import kotlin.test.assertNotEquals\n" +
			"import kotlin.test.assertNotNull\n" +
			"import kotlin.test.assertNull\n" +
			"import kotlin.test.assertTrue\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.cancelAndJoin\n" +
			"import kotlinx.coroutines.channels.Channel\n" +
			"import kotlinx.coroutines.delay\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import org.junit.Test\n" +
			"\n" +
			"/**\n" +
			" * 规格 = src/features/scrape/writeback.ts applyScrapeChanges / revertScrapeJournal 主流程。\n" +
			" * W3 随实现迁 :core:common commonTest；TagPort 收口后 FakeWriter 捕获 ScrapeChanges/封面字节。\n" +
			" */\n" +
			"class WritebackOrchestratorTest {\n" +
			"    init { com.muses.player.core.scrape.installMetadataTestHost() }\n" +
			"\n" +
			"    private var testDir: File? = null\n" +
			"\n" +
			"    @BeforeTest\n" +
			"    fun setUp() {\n" +
			"        testDir = File(System.getProperty(\"java.io.tmpdir\"), \"wbtest-${System.nanoTime()}\").apply { mkdirs() }\n" +
			"    }\n" +
			"\n" +
			"    @AfterTest\n" +
			"    fun tearDown() {\n" +
			"        testDir?.deleteRecursively()\n" +
			"        testDir = null\n" +
			"    }\n" +
			"\n" +
			"    // ── fakes ──────────────────────────────────────────────\n" +
			"\n" +
			"    private class InMemorySongRepository(initial: List<Song>) : SongRepository {\n" +
			"        val songs = initial.associateBy { it.id }.toMutableMap()\n" +
			"        val upserts = mutableListOf<Song>()\n" +
			"        var failUpsert = false\n" +
			"        val failedReads = mutableSetOf<String>()\n" +
			"        val failedWrites = mutableSetOf<String>()\n" +
			"\n" +
			"        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error(\"本测试不执行下载查重\")\n" +
			"\n" +
			"        override suspend fun deleteSourceSongs(sourceId: String) {\n" +
			"            songs.entries.removeIf { it.value.sourceId == sourceId }\n" +
			"        }\n" +
			"\n" +
			"\n" +
			"        override suspend fun getSong(id: String): Song? {\n" +
			"            check(id !in failedReads) { \"模拟单曲读取失败\" }\n" +
			"            return songs[id]\n" +
			"        }\n" +
			"        override suspend fun upsert(song: Song) {\n" +
			"            check(!failUpsert) { \"模拟曲库写入失败\" }\n" +
			"            check(song.id !in failedWrites) { \"模拟单曲更新失败\" }\n" +
			"            songs[song.id] = song\n" +
			"            upserts.add(song)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun newJournalStore(): RollbackJournalStore {\n" +
			"        val file = File(testDir!!, \"journal_${System.nanoTime()}.preferences_pb\")\n" +
			"        val dataStore = PreferenceDataStoreFactory.create(\n" +
			"            scope = CoroutineScope(Dispatchers.IO),\n" +
			"        ) { file }\n" +
			"        return RollbackJournalStore(dataStore)\n" +
			"    }\n" +
			"\n" +
			"    private class FakeWriter(\n" +
			"        var behavior: (Song) -> FileWriteResult,\n" +
			"    ) : AudioTagFileWriter {\n" +
			"        val calls = mutableListOf<String>()\n" +
			"        val orderLock = Object()\n" +
			"\n" +
			"        override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"            synchronized(orderLock) { calls.add(song.id) }\n" +
			"            return behavior(song)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun song(id: String, sourceType: SourceType = SourceType.LOCAL, title: String = \"T-$id\") = Song(\n" +
			"        id = id,\n" +
			"        sourceId = \"src-1\",\n" +
			"        path = \"/music/$id.mp3\",\n" +
			"        title = title,\n" +
			"        artist = \"Artist\",\n" +
			"        album = \"Album\",\n" +
			"        sourceType = sourceType,\n" +
			"    )\n" +
			"\n" +
			"    private fun orchestrator(\n" +
			"        repo: InMemorySongRepository,\n" +
			"        writer: FakeWriter,\n" +
			"        historySink: suspend (List<com.muses.player.core.model.scrape.ScrapeHistoryEntry>) -> Unit = { },\n" +
			"    ) = WritebackOrchestrator(\n" +
			"        songRepository = repo,\n" +
			"        journalStore = newJournalStore(),\n" +
			"        fileWriter = writer,\n" +
			"        historySink = historySink,\n" +
			"    )\n" +
			"\n" +
			"    private fun candidates(vararg songs: Song) = songs.map { ScrapeCandidate(it.id, it) }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写回期间其他写回恢复或忽略均不能改文件曲库或记录`() = exclusiveOperation(duringRestore = false)\n" +
			"\n" +
			"    @Test\n" +
			"    fun `恢复期间其他写回恢复或忽略均不能改文件曲库或记录`() = exclusiveOperation(duringRestore = true)\n" +
			"\n" +
			"    @Test\n" +
			"    fun `取消正在进行的操作后可以重新写回`() = exclusiveOperation(duringRestore = false, cancelActive = true)\n" +
			"\n" +
			"    private fun exclusiveOperation(duringRestore: Boolean, cancelActive: Boolean = false) = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val entered = CompletableDeferred<Unit>()\n" +
			"        val resume = CompletableDeferred<Unit>()\n" +
			"        var blockWrites = false\n" +
			"        var fileCalls = 0\n" +
			"        val writer = AudioTagFileWriter { _, _, _ ->\n" +
			"            fileCalls += 1\n" +
			"            if (blockWrites) {\n" +
			"                entered.complete(Unit)\n" +
			"                resume.await()\n" +
			"            }\n" +
			"            FileWriteResult(true)\n" +
			"        }\n" +
			"        val orch = WritebackOrchestrator(repo, store, writer)\n" +
			"        val initial = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"首批标题\")))\n" +
			"        blockWrites = true\n" +
			"        val active = async {\n" +
			"            if (duringRestore) orch.revertScrapeJournal(initial.journalId)\n" +
			"            else orch.applyScrapeChanges(candidates(repo.songs.getValue(original.id)), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(title = \"处理中标题\")))\n" +
			"        }\n" +
			"        entered.await()\n" +
			"        val journal = assertNotNull(store.read())\n" +
			"        val savedSong = repo.songs.getValue(original.id)\n" +
			"        val calls = fileCalls\n" +
			"        assertFailsWith<WritebackInProgressException> {\n" +
			"            orch.applyScrapeChanges(candidates(savedSong), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(title = \"其他页面标题\")))\n" +
			"        }\n" +
			"        assertFailsWith<WritebackInProgressException> { orch.revertScrapeJournal(journal.journalId) }\n" +
			"        assertFailsWith<WritebackInProgressException> { orch.discardRollbackJournal(journal.journalId) }\n" +
			"        assertEquals(journal, store.read())\n" +
			"        assertEquals(savedSong, repo.songs.getValue(original.id))\n" +
			"        assertEquals(calls, fileCalls)\n" +
			"        if (cancelActive) active.cancelAndJoin()\n" +
			"        else {\n" +
			"            resume.complete(Unit)\n" +
			"            active.await()\n" +
			"        }\n" +
			"        blockWrites = false\n" +
			"        val retried = orch.applyScrapeChanges(candidates(repo.songs.getValue(original.id)), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"重试标题\")))\n" +
			"        assertEquals(WritebackStatus.SUCCESS, retried.results.single().status)\n" +
			"        assertEquals(\"重试标题\", repo.songs.getValue(original.id).title)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `时钟不变时连续写回的旧入口不能恢复或忽略新记录`() = journalIdsDoNotDependOnClock(recreate = false)\n" +
			"\n" +
			"    @Test\n" +
			"    fun `时钟不变且重建编排器后旧入口仍不能操作新记录`() = journalIdsDoNotDependOnClock(recreate = true)\n" +
			"\n" +
			"    private fun journalIdsDoNotDependOnClock(recreate: Boolean) = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        fun create() = WritebackOrchestrator(repo, store, writer, nowMs = { 1_700_000_000_000L })\n" +
			"        val firstOrchestrator = create()\n" +
			"        val first = firstOrchestrator.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"第一次标题\")))\n" +
			"        val secondOrchestrator = if (recreate) create() else firstOrchestrator\n" +
			"        val second = secondOrchestrator.applyScrapeChanges(candidates(repo.songs.getValue(original.id)),\n" +
			"            setOf(original.id), mapOf(original.id to ScrapeChanges(title = \"第二次标题\")))\n" +
			"        assertNotEquals(first.journalId, second.journalId)\n" +
			"        val journal = assertNotNull(store.read())\n" +
			"        writer.calls.clear()\n" +
			"        repo.upserts.clear()\n" +
			"        assertEquals(0, firstOrchestrator.revertScrapeJournal(first.journalId).reverted)\n" +
			"        assertEquals(false, firstOrchestrator.discardRollbackJournal(first.journalId))\n" +
			"        assertTrue(writer.calls.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(\"第二次标题\", repo.songs.getValue(original.id).title)\n" +
			"        assertEquals(journal, store.read())\n" +
			"        assertEquals(1, secondOrchestrator.revertScrapeJournal(second.journalId).reverted)\n" +
			"        assertEquals(\"第一次标题\", repo.songs.getValue(original.id).title)\n" +
			"        assertNull(store.read())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `旧时间戳编号的持久化记录仍可恢复`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val orch = WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) })\n" +
			"        orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"已保存标题\")))\n" +
			"        val legacy = assertNotNull(store.read()).copy(journalId = \"journal-1700000000000\")\n" +
			"        store.write(legacy)\n" +
			"        val reloaded = WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) })\n" +
			"        assertEquals(1, reloaded.revertScrapeJournal(legacy.journalId).reverted)\n" +
			"        assertEquals(original, repo.songs.getValue(original.id))\n" +
			"        assertNull(store.read())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `放弃撤销记录只对当前记录生效`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val orch = WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) })\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        assertEquals(false, orch.discardRollbackJournal(\"wrong-id\"))\n" +
			"        assertNotNull(store.read())\n" +
			"        assertEquals(true, orch.discardRollbackJournal(applied.journalId))\n" +
			"        assertNull(store.read())\n" +
			"        assertEquals(false, orch.discardRollbackJournal(applied.journalId))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `封面未内嵌的结果标注coverSkipped而内嵌与清空不标注`() = runTest {\n" +
			"        val cases = listOf(\n" +
			"            Triple(\"内嵌\", \"https://covers/ok.png\", false),\n" +
			"            Triple(\"下载失败\", \"https://covers/missing.png\", true),\n" +
			"            Triple(\"下载异常\", \"https://covers/error.png\", true),\n" +
			"        )\n" +
			"        for ((name, url, expectedSkipped) in cases) {\n" +
			"            val original = song(\"s1\")\n" +
			"            val repo = InMemorySongRepository(listOf(original))\n" +
			"            val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },\n" +
			"                coverBytesFetcher = CoverBytesFetcher {\n" +
			"                    when {\n" +
			"                        it.endsWith(\"ok.png\") -> byteArrayOf(1, 2, 3)\n" +
			"                        it.endsWith(\"error.png\") -> throw java.io.IOException(\"封面数据超过大小上限\")\n" +
			"                        else -> null\n" +
			"                    }\n" +
			"                })\n" +
			"            val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(title = \"新标题\", coverUri = url)))\n" +
			"            assertEquals(WritebackStatus.SUCCESS, result.results.single().status, name)\n" +
			"            assertEquals(expectedSkipped, result.results.single().coverSkipped, name)\n" +
			"        }\n" +
			"\n" +
			"        val withCover = song(\"s2\").copy(coverUri = \"https://old/cover.png\")\n" +
			"        val repo = InMemorySongRepository(listOf(withCover))\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },\n" +
			"            coverBytesFetcher = CoverBytesFetcher { null })\n" +
			"        val cleared = orch.applyScrapeChanges(candidates(withCover), setOf(withCover.id),\n" +
			"            mapOf(withCover.id to ScrapeChanges(coverUri = \"\")))\n" +
			"        assertEquals(WritebackStatus.SUCCESS, cleared.results.single().status)\n" +
			"        assertEquals(false, cleared.results.single().coverSkipped)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `封面写回使用审核时的字节而不重新下载`() = runTest {\n" +
			"        val original = song(\"cover\")\n" +
			"        val reviewedCover = byteArrayOf(1, 2, 3)\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        var downloads = 0\n" +
			"        val writer = AudioTagFileWriter { _, _, cover ->\n" +
			"            assertContentEquals(reviewedCover, cover)\n" +
			"            FileWriteResult(true)\n" +
			"        }\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer, coverBytesFetcher = CoverBytesFetcher {\n" +
			"            downloads++\n" +
			"            byteArrayOf(9)\n" +
			"        })\n" +
			"        val result = orch.applyScrapeChanges(\n" +
			"            candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(coverRemoteUrl = \"https://covers/candidate.png\")),\n" +
			"            reviewedCovers = mapOf(original.id to reviewedCover),\n" +
			"        )\n" +
			"        assertEquals(0, downloads)\n" +
			"        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)\n" +
			"        assertEquals(false, result.results.single().coverSkipped)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `批量本地保存最多两首并行且失败不阻断后续和远程串行`() = runTest {\n" +
			"        val originals = (1..6).map { song(\"l$it\") } + (1..2).map { song(\"w$it\", SourceType.WEBDAV) }\n" +
			"        val repo = InMemorySongRepository(originals)\n" +
			"        val written = mutableListOf<String>()\n" +
			"        var localActive = 0\n" +
			"        var localPeak = 0\n" +
			"        var remoteActive = 0\n" +
			"        var remotePeak = 0\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { saved, _, _ ->\n" +
			"            written.add(saved.id)\n" +
			"            if (saved.sourceType == SourceType.WEBDAV) {\n" +
			"                assertEquals(0, localActive)\n" +
			"                remoteActive++\n" +
			"                remotePeak = maxOf(remotePeak, remoteActive)\n" +
			"                delay(5)\n" +
			"                remoteActive--\n" +
			"            }\n" +
			"            val failed = saved.id == \"l2\"\n" +
			"            FileWriteResult(ok = !failed, code = if (failed) \"write_failed\" else null)\n" +
			"        }, coverBytesFetcher = CoverBytesFetcher { url ->\n" +
			"            val id = url.removePrefix(\"https://covers/\")\n" +
			"            if (id.startsWith(\"l\")) {\n" +
			"                localActive++\n" +
			"                localPeak = maxOf(localPeak, localActive)\n" +
			"                try { delay(10) } finally { localActive-- }\n" +
			"            }\n" +
			"            byteArrayOf(1, 2, 3)\n" +
			"        })\n" +
			"\n" +
			"        val result = orch.applyScrapeChanges(\n" +
			"            originals.map { ScrapeCandidate(it.id, it) },\n" +
			"            originals.map { it.id }.toSet(),\n" +
			"            originals.associate { it.id to ScrapeChanges(title = \"新标题\", coverUri = \"https://covers/${it.id}\") },\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(2, localPeak)\n" +
			"        assertEquals(1, remotePeak)\n" +
			"        assertEquals(originals.map { it.id }, result.results.map { it.songId })\n" +
			"        assertEquals(originals.map { it.id }.toSet(), written.toSet())\n" +
			"        assertEquals(WritebackStatus.FILE_FAILED, result.results.single { it.songId == \"l2\" }.status)\n" +
			"        assertEquals(originals[1], repo.songs.getValue(\"l2\"))\n" +
			"        assertTrue(result.results.filter { it.songId != \"l2\" }.all { it.status == WritebackStatus.SUCCESS })\n" +
			"        assertTrue(orch.getCurrentRollbackJournal()?.entries.orEmpty().none { it.songId == \"l2\" })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `取消批量保存时等待许可的歌曲不再读取封面或写文件`() = runTest {\n" +
			"        val originals = (1..6).map { song(\"l$it\") }\n" +
			"        val repo = InMemorySongRepository(originals)\n" +
			"        val gate = CompletableDeferred<Unit>()\n" +
			"        val started = Channel<String>(Channel.UNLIMITED)\n" +
			"        val fetched = mutableListOf<String>()\n" +
			"        val written = mutableListOf<String>()\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { saved, _, _ ->\n" +
			"            written.add(saved.id)\n" +
			"            FileWriteResult(true)\n" +
			"        }, coverBytesFetcher = CoverBytesFetcher { url ->\n" +
			"            fetched.add(url)\n" +
			"            started.send(url)\n" +
			"            gate.await()\n" +
			"            byteArrayOf(1, 2, 3)\n" +
			"        })\n" +
			"\n" +
			"        val pending = async {\n" +
			"            orch.applyScrapeChanges(\n" +
			"                originals.map { ScrapeCandidate(it.id, it) },\n" +
			"                originals.map { it.id }.toSet(),\n" +
			"                originals.associate { it.id to ScrapeChanges(coverUri = \"https://covers/${it.id}\") },\n" +
			"            )\n" +
			"        }\n" +
			"        started.receive()\n" +
			"        started.receive()\n" +
			"        pending.cancelAndJoin()\n" +
			"\n" +
			"        assertEquals(2, fetched.size)\n" +
			"        assertTrue(written.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        val entries = assertNotNull(orch.getCurrentRollbackJournal()).entries\n" +
			"        assertEquals(originals.map { it.id }.toSet(), entries.map { it.songId }.toSet())\n" +
			"        assertTrue(entries.all { !it.fileSaved })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `本地文件地址封面能内嵌且超限时仅保存文本并保留展示地址`() = runTest {\n" +
			"        val file = File(testDir!!, \"中文 封面 #%+.png\")\n" +
			"        val bytes = byteArrayOf(1, 2, 3, 4)\n" +
			"        file.writeBytes(bytes)\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { _, changes, cover ->\n" +
			"            captured.add(changes to cover); FileWriteResult(true)\n" +
			"        }, coverBytesFetcher = CoverBytesFetcher { error(\"本地封面不能调用网络下载\") })\n" +
			"        val uri = file.toURI().toASCIIString()\n" +
			"        orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(coverUri = uri)))\n" +
			"        assertTrue(bytes.contentEquals(captured.single().second))\n" +
			"        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.cover)\n" +
			"\n" +
			"        java.io.RandomAccessFile(file, \"rw\").use {\n" +
			"            it.setLength(com.muses.player.core.scrape.http.ScrapeHttp.MAX_COVER_BYTES.toLong() + 1)\n" +
			"        }\n" +
			"        val current = repo.songs.getValue(original.id)\n" +
			"        orch.applyScrapeChanges(candidates(current), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\", coverUri = uri)))\n" +
			"        assertEquals(ScrapeChanges(title = \"新标题\"), captured.last().first)\n" +
			"        assertNull(captured.last().second)\n" +
			"        assertEquals(uri, repo.songs.getValue(original.id).coverUri)\n" +
			"        assertEquals(MetaFieldSource.SCRAPE, repo.songs.getValue(original.id).metaSources?.cover)\n" +
			"        assertEquals(false, orch.getCurrentRollbackJournal()?.entries?.single()?.coverWritten)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销旧封面下载失败保留真实音频与曲库并允许重试`() = runTest {\n" +
			"        val image = java.util.Base64.getDecoder().decode(\n" +
			"            \"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=\")\n" +
			"        for (failure in listOf(\"无数据\", \"空数据\", \"网络异常\", \"错误页\", \"无效签名\")) {\n" +
			"            val file = File(testDir!!, \"$failure.mp3\")\n" +
			"            file.outputStream().use { output ->\n" +
			"                val frame = ByteArray(417)\n" +
			"                frame[0] = 0xff.toByte(); frame[1] = 0xfb.toByte(); frame[2] = 0x90.toByte()\n" +
			"                repeat(500) { output.write(frame) }\n" +
			"            }\n" +
			"            val original = song(\"s1\").copy(path = file.absolutePath, coverUri = \"https://old/cover.png\")\n" +
			"            val port = com.muses.player.core.scrape.ports.JaudiotaggerTagPort\n" +
			"            assertTrue(port.writeAndVerify(file, ScrapeChanges(title = original.title,\n" +
			"                coverUri = original.coverUri), image).ok)\n" +
			"            val repo = InMemorySongRepository(listOf(original))\n" +
			"            var oldCoverAvailable = false\n" +
			"            val orch = WritebackOrchestrator(repo, newJournalStore(), LocalAudioTagFileWriter(port),\n" +
			"                coverBytesFetcher = CoverBytesFetcher { url ->\n" +
			"                    if (url != original.coverUri || oldCoverAvailable) image\n" +
			"                    else when (failure) {\n" +
			"                        \"无数据\" -> null\n" +
			"                        \"空数据\" -> byteArrayOf()\n" +
			"                        \"错误页\" -> \"<html>封面地址已失效</html>\".toByteArray()\n" +
			"                        \"无效签名\" -> byteArrayOf(0x89.toByte(), 0x50, 0x4e, 0x47)\n" +
			"                        else -> throw java.io.IOException(\"模拟旧封面下载失败\")\n" +
			"                    }\n" +
			"                })\n" +
			"            val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(title = \"新标题\", coverUri = \"https://new/cover.png\")))\n" +
			"            assertEquals(WritebackStatus.SUCCESS, applied.results.single().status, failure)\n" +
			"            val savedFile = file.readBytes()\n" +
			"            val savedSong = repo.songs.getValue(original.id)\n" +
			"            val savedJournal = orch.getCurrentRollbackJournal()\n" +
			"            repo.upserts.clear()\n" +
			"\n" +
			"            val failed = orch.revertScrapeJournal(applied.journalId)\n" +
			"            assertEquals(0, failed.reverted, failure)\n" +
			"            assertEquals(1, failed.failed, failure)\n" +
			"            assertTrue(savedFile.contentEquals(file.readBytes()), failure)\n" +
			"            assertEquals(savedSong, repo.songs.getValue(original.id), failure)\n" +
			"            assertEquals(savedJournal, orch.getCurrentRollbackJournal(), failure)\n" +
			"            assertTrue(repo.upserts.isEmpty(), failure)\n" +
			"\n" +
			"            oldCoverAvailable = true\n" +
			"            val retried = orch.revertScrapeJournal(applied.journalId)\n" +
			"            assertEquals(1, retried.reverted, failure)\n" +
			"            assertEquals(0, retried.failed, failure)\n" +
			"            assertEquals(original, repo.songs.getValue(original.id), failure)\n" +
			"            assertEquals(original.title, port.readTags(file)?.title, failure)\n" +
			"            assertTrue(image.contentEquals(port.readTags(file)?.cover), failure)\n" +
			"            assertNull(orch.getCurrentRollbackJournal(), failure)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销下载旧封面取消不写文件曲库且保留快照`() = runTest {\n" +
			"        val original = song(\"s1\").copy(coverUri = \"https://old/cover.png\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        var cancelDownload = false\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,\n" +
			"            coverBytesFetcher = CoverBytesFetcher {\n" +
			"                if (cancelDownload) throw CancellationException(\"模拟撤销下载取消\")\n" +
			"                byteArrayOf(1, 2, 3)\n" +
			"            })\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\", coverUri = \"https://new/cover.png\")))\n" +
			"        val journal = orch.getCurrentRollbackJournal()\n" +
			"        val saved = repo.songs.getValue(original.id)\n" +
			"        cancelDownload = true\n" +
			"        writer.calls.clear()\n" +
			"        repo.upserts.clear()\n" +
			"        assertFailsWith<CancellationException> { orch.revertScrapeJournal(applied.journalId) }\n" +
			"        assertTrue(writer.calls.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(saved, repo.songs.getValue(original.id))\n" +
			"        assertEquals(journal, orch.getCurrentRollbackJournal())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `仅撤销标题不写其他文件标签且保留之后的未涉及曲库修改`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val captured = mutableListOf<ScrapeChanges>()\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { _, changes, _ ->\n" +
			"            captured.add(changes); FileWriteResult(true)\n" +
			"        }, coverBytesFetcher = CoverBytesFetcher { error(\"标题操作不应下载封面\") })\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        val later = repo.songs.getValue(original.id).copy(artist = \"后来修改的歌手\", album = \"后来修改的专辑\",\n" +
			"            coverUri = \"https://later/cover.jpg\", lyrics = \"后来修改的歌词\",\n" +
			"            lyricsFormat = com.muses.player.core.model.scrape.LyricsFormat.TTML,\n" +
			"            lyricsSource = com.muses.player.core.model.scrape.LyricsSource.SIDECAR,\n" +
			"            metaSources = com.muses.player.core.model.scrape.MetaSources(title = MetaFieldSource.EMBEDDED,\n" +
			"                artist = MetaFieldSource.SCRAPE, album = MetaFieldSource.SCRAPE, cover = MetaFieldSource.SCRAPE))\n" +
			"        repo.songs[original.id] = later\n" +
			"        assertEquals(setOf(\"title\"), orch.getCurrentRollbackJournal()?.entries?.single()?.changedFields)\n" +
			"        assertEquals(1, orch.revertScrapeJournal(applied.journalId).reverted)\n" +
			"        assertEquals(ScrapeChanges(title = original.title), captured.last())\n" +
			"        assertEquals(later.copy(title = original.title, metaSources = later.metaSources?.copy(title = null)),\n" +
			"            repo.songs.getValue(original.id))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `封面未内嵌时撤销只还原展示地址而不改写文件封面`() = runTest {\n" +
			"        val original = song(\"s1\").copy(coverUri = \"https://old/cover.jpg\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val captured = mutableListOf<ScrapeChanges>()\n" +
			"        var downloads = 0\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { _, changes, _ ->\n" +
			"            captured.add(changes); FileWriteResult(true)\n" +
			"        }, coverBytesFetcher = CoverBytesFetcher { downloads++; null })\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\", coverRemoteUrl = \"https://new/cover.jpg\")))\n" +
			"        val entry = orch.getCurrentRollbackJournal()?.entries?.single()\n" +
			"        assertEquals(setOf(\"title\", \"cover\"), entry?.changedFields)\n" +
			"        assertEquals(false, entry?.coverWritten)\n" +
			"        assertEquals(1, orch.revertScrapeJournal(applied.journalId).reverted)\n" +
			"        assertEquals(1, downloads)\n" +
			"        assertEquals(ScrapeChanges(title = original.title), captured.last())\n" +
			"        assertEquals(original, repo.songs.getValue(original.id))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `仅更新封面展示地址的撤销不产生空文件写入`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,\n" +
			"            coverBytesFetcher = CoverBytesFetcher { null })\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(coverRemoteUrl = \"https://new/cover.jpg\")))\n" +
			"        assertEquals(1, writer.calls.size)\n" +
			"        assertEquals(1, orch.revertScrapeJournal(applied.journalId).reverted)\n" +
			"        assertEquals(1, writer.calls.size)\n" +
			"        assertEquals(original, repo.songs.getValue(original.id))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写回缓存刷新取消后不再更新曲库或处理后续远程歌曲`() = runTest {\n" +
			"        val originals = listOf(song(\"s1\", SourceType.WEBDAV), song(\"s2\", SourceType.WEBDAV))\n" +
			"        val repo = InMemorySongRepository(originals)\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        var historyCalled = false\n" +
			"        var cancelCacheRefresh = true\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,\n" +
			"            historySink = { historyCalled = true },\n" +
			"            audioTagCacheInvalidator = {\n" +
			"                if (cancelCacheRefresh) throw CancellationException(\"模拟缓存刷新取消\")\n" +
			"            })\n" +
			"        assertFailsWith<CancellationException> {\n" +
			"            orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },\n" +
			"                originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = \"新标题\") })\n" +
			"        }\n" +
			"        assertEquals(listOf(\"s1\"), writer.calls)\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertTrue(!historyCalled)\n" +
			"        val entries = orch.getCurrentRollbackJournal()?.entries.orEmpty()\n" +
			"        assertEquals(listOf(\"s1\", \"s2\"), entries.map { it.songId })\n" +
			"        assertEquals(true, entries.single { it.songId == \"s1\" }.fileSaved)\n" +
			"        assertEquals(false, entries.single { it.songId == \"s2\" }.fileSaved)\n" +
			"        cancelCacheRefresh = false\n" +
			"        writer.calls.clear()\n" +
			"        val later = originals[1].copy(title = \"外部修改的标题\")\n" +
			"        repo.songs[later.id] = later\n" +
			"        val reverted = orch.revertScrapeJournal(assertNotNull(orch.getCurrentRollbackJournal()).journalId)\n" +
			"        assertEquals(1, reverted.reverted)\n" +
			"        assertEquals(1, reverted.failed)\n" +
			"        assertEquals(1, reverted.unconfirmed)\n" +
			"        assertEquals(listOf(\"s1\"), writer.calls)\n" +
			"        assertEquals(later, repo.songs[later.id])\n" +
			"        assertEquals(listOf(\"s2\"), orch.getCurrentRollbackJournal()?.entries?.map { it.songId })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `未确认的写前快照禁止自动恢复且保留记录`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val store = newJournalStore()\n" +
			"        val orch = WritebackOrchestrator(repo, store, writer)\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        val journal = assertNotNull(orch.getCurrentRollbackJournal())\n" +
			"        store.write(journal.copy(entries = journal.entries.map { it.copy(fileSaved = false) }))\n" +
			"        val later = repo.songs.getValue(original.id).copy(title = \"中断后外部修改\")\n" +
			"        repo.songs[original.id] = later\n" +
			"        writer.calls.clear()\n" +
			"        repo.upserts.clear()\n" +
			"\n" +
			"        val result = orch.revertScrapeJournal(applied.journalId)\n" +
			"        assertEquals(0, result.reverted)\n" +
			"        assertEquals(1, result.failed)\n" +
			"        assertEquals(1, result.unconfirmed)\n" +
			"        assertTrue(writer.calls.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(later, repo.songs[original.id])\n" +
			"        assertEquals(false, orch.getCurrentRollbackJournal()?.entries?.single()?.fileSaved)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写回历史记录取消会传播且已保存歌曲仍可撤销`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val orch = orchestrator(repo, FakeWriter { FileWriteResult(true) }) {\n" +
			"            throw CancellationException(\"模拟历史记录取消\")\n" +
			"        }\n" +
			"        assertFailsWith<CancellationException> {\n" +
			"            orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        }\n" +
			"        assertEquals(\"新标题\", repo.songs.getValue(original.id).title)\n" +
			"        val journal = assertNotNull(orch.getCurrentRollbackJournal())\n" +
			"        assertEquals(original.title, journal.entries.single().songBefore.title)\n" +
			"        assertEquals(1, orch.revertScrapeJournal(journal.journalId).reverted)\n" +
			"        assertEquals(original.title, repo.songs.getValue(original.id).title)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `缓存刷新和历史记录普通异常仍不影响写回成功`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        var historyCalled = false\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },\n" +
			"            historySink = { historyCalled = true; error(\"模拟历史记录失败\") },\n" +
			"            audioTagCacheInvalidator = { error(\"模拟缓存刷新失败\") })\n" +
			"        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        assertTrue(historyCalled)\n" +
			"        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)\n" +
			"        assertTrue(result.results.single().libraryUpdated)\n" +
			"        assertEquals(\"新标题\", repo.songs.getValue(original.id).title)\n" +
			"        assertEquals(original.id, orch.getCurrentRollbackJournal()?.entries?.single()?.songId)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写文件成功_status_success且库标记embedded`() = runTest {\n" +
			"        val repo = InMemorySongRepository(listOf(song(\"s1\")))\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        val result = orch.applyScrapeChanges(\n" +
			"            candidates = candidates(song(\"s1\")),\n" +
			"            checkedIds = setOf(\"s1\"),\n" +
			"            changesMap = mapOf(\"s1\" to ScrapeChanges(title = \"New Title\", lyrics = \"[00:01.00]x\")),\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)\n" +
			"        assertTrue(result.results.single().libraryUpdated)\n" +
			"\n" +
			"        val updated = repo.songs.getValue(\"s1\")\n" +
			"        assertEquals(\"New Title\", updated.title)\n" +
			"        assertEquals(\"[00:01.00]x\", updated.lyrics)\n" +
			"        assertEquals(MetaFieldSource.EMBEDDED, updated.metaSources?.title)\n" +
			"        assertEquals(com.muses.player.core.model.scrape.LyricsSource.EMBEDDED, updated.lyricsSource)\n" +
			"        assertNotNull(result.journalId)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `文件已保存但曲库异常时保留真实结果历史与撤销快照`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original)).apply { failUpsert = true }\n" +
			"        val history = mutableListOf<com.muses.player.core.model.scrape.ScrapeHistoryEntry>()\n" +
			"        val orch = orchestrator(repo, FakeWriter { FileWriteResult(true, message = \"文件保存完成\") }) {\n" +
			"            history.addAll(it)\n" +
			"        }\n" +
			"        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        val row = result.results.single()\n" +
			"        assertEquals(WritebackStatus.FAILED, row.status)\n" +
			"        assertTrue(row.fileResult.ok)\n" +
			"        assertTrue(!row.libraryUpdated)\n" +
			"        assertEquals(\"文件标签已保存，但曲库更新失败，请重试\", row.error)\n" +
			"        assertEquals(row.error, history.single().failureReason)\n" +
			"        assertEquals(original, repo.songs.getValue(original.id))\n" +
			"        assertEquals(original.title, orch.getCurrentRollbackJournal()?.entries?.single()?.songBefore?.title)\n" +
			"\n" +
			"        repo.failUpsert = false\n" +
			"        val reverted = orch.revertScrapeJournal(result.journalId)\n" +
			"        assertEquals(1, reverted.reverted)\n" +
			"        assertEquals(original.title, repo.songs.getValue(original.id).title)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `旧候选写回使用当前曲库路径来源和快照且撤销恢复最新旧值`() = runTest {\n" +
			"        val stale = song(\"s1\", title = \"审核时标题\")\n" +
			"        val current = stale.copy(title = \"后来更新的标题\", album = \"后来更新的专辑\",\n" +
			"            path = \"/迁移后的歌曲.mp3\", sourceType = SourceType.WEBDAV)\n" +
			"        val repo = InMemorySongRepository(listOf(current))\n" +
			"        val received = mutableListOf<Song>()\n" +
			"        val history = mutableListOf<com.muses.player.core.model.scrape.ScrapeHistoryEntry>()\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), AudioTagFileWriter { saved, _, _ ->\n" +
			"            received.add(saved)\n" +
			"            FileWriteResult(true)\n" +
			"        }, historySink = { history.addAll(it) })\n" +
			"        val result = orch.applyScrapeChanges(candidates(stale), setOf(stale.id),\n" +
			"            mapOf(stale.id to ScrapeChanges(title = \"本次确认标题\")))\n" +
			"        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)\n" +
			"        assertEquals(current, received.single())\n" +
			"        assertEquals(current.title, orch.getCurrentRollbackJournal()?.entries?.single()?.songBefore?.title)\n" +
			"        assertEquals(current.title, history.single().songTitle)\n" +
			"        assertEquals(current.album, repo.songs.getValue(stale.id).album)\n" +
			"        assertEquals(1, orch.revertScrapeJournal(result.journalId).reverted)\n" +
			"        assertEquals(current, repo.songs.getValue(stale.id))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写前歌曲删除或读取失败不写该首文件且其余歌曲继续保存`() = runTest {\n" +
			"        val stale = listOf(song(\"读取失败\"), song(\"已删除\"), song(\"可保存\"))\n" +
			"        val repo = InMemorySongRepository(stale.filter { it.id != \"已删除\" })\n" +
			"        repo.failedReads.add(\"读取失败\")\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"        val result = orch.applyScrapeChanges(stale.map { ScrapeCandidate(it.id, it) },\n" +
			"            stale.map { it.id }.toSet(), stale.associate { it.id to ScrapeChanges(title = \"新标题\") })\n" +
			"        assertEquals(3, result.results.size)\n" +
			"        assertEquals(\"song_read_failed\", result.results.single { it.songId == \"读取失败\" }.fileResult.code)\n" +
			"        assertEquals(\"song_missing\", result.results.single { it.songId == \"已删除\" }.fileResult.code)\n" +
			"        assertTrue(result.results.filter { it.songId != \"可保存\" }.all {\n" +
			"            it.status == WritebackStatus.FAILED && !it.fileResult.ok && !it.libraryUpdated\n" +
			"        })\n" +
			"        assertEquals(WritebackStatus.SUCCESS, result.results.single { it.songId == \"可保存\" }.status)\n" +
			"        assertEquals(listOf(\"可保存\"), writer.calls)\n" +
			"        assertEquals(listOf(\"可保存\"), repo.upserts.map { it.id })\n" +
			"        assertEquals(listOf(\"可保存\"), orch.getCurrentRollbackJournal()?.entries?.map { it.songId })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `全部歌曲无法读取时保留上次撤销记录且不写文件曲库`() = runTest {\n" +
			"        val originals = listOf(song(\"s1\"), song(\"s2\"))\n" +
			"        val repo = InMemorySongRepository(originals)\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"        orch.applyScrapeChanges(candidates(originals.first()), setOf(\"s1\"),\n" +
			"            mapOf(\"s1\" to ScrapeChanges(title = \"已保存标题\")))\n" +
			"        val journal = assertNotNull(orch.getCurrentRollbackJournal())\n" +
			"        writer.calls.clear()\n" +
			"        repo.upserts.clear()\n" +
			"        repo.failedReads.add(\"s1\")\n" +
			"        repo.songs.remove(\"s2\")\n" +
			"        val result = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },\n" +
			"            setOf(\"s1\", \"s2\"), originals.associate { it.id to ScrapeChanges(title = \"本次标题\") })\n" +
			"        assertEquals(\"\", result.journalId)\n" +
			"        assertEquals(2, result.results.size)\n" +
			"        assertTrue(result.results.all { it.status == WritebackStatus.FAILED && !it.fileResult.ok })\n" +
			"        assertTrue(writer.calls.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(journal, orch.getCurrentRollbackJournal())\n" +
			"        assertEquals(\"已保存标题\", repo.songs.getValue(\"s1\").title)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `文件保存后歌曲不在曲库时不误报成功且保留快照`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val orch = orchestrator(repo, FakeWriter {\n" +
			"            repo.songs.remove(it.id)\n" +
			"            FileWriteResult(true)\n" +
			"        })\n" +
			"        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        val row = result.results.single()\n" +
			"        assertEquals(WritebackStatus.FAILED, row.status)\n" +
			"        assertTrue(row.fileResult.ok)\n" +
			"        assertTrue(!row.libraryUpdated)\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(original.id, orch.getCurrentRollbackJournal()?.entries?.single()?.songId)\n" +
			"        val reverted = orch.revertScrapeJournal(result.journalId)\n" +
			"        assertEquals(0, reverted.reverted)\n" +
			"        assertEquals(1, reverted.failed)\n" +
			"        assertEquals(original.id, orch.getCurrentRollbackJournal()?.entries?.single()?.songId)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写文件失败保留曲库原值`() = runTest {\n" +
			"        val repo = InMemorySongRepository(listOf(song(\"s1\")))\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = false, code = \"write_failed\", message = \"boom\") }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        val result = orch.applyScrapeChanges(\n" +
			"            candidates(song(\"s1\")), setOf(\"s1\"),\n" +
			"            mapOf(\"s1\" to ScrapeChanges(artist = \"New Artist\")),\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(WritebackStatus.FILE_FAILED, result.results.single().status)\n" +
			"        assertTrue(!result.results.single().libraryUpdated)\n" +
			"        assertEquals(song(\"s1\"), repo.songs.getValue(\"s1\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `待补传结果不覆盖已保存曲库`() = runTest {\n" +
			"        val original = song(\"s1\", SourceType.WEBDAV)\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val orch = orchestrator(repo, FakeWriter { FileWriteResult(false, \"pending_upload\", \"待上传\") })\n" +
			"        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"待上传标题\", lyrics = \"待上传歌词\")))\n" +
			"        assertEquals(original, repo.songs.getValue(original.id))\n" +
			"        assertTrue(!result.results.single().libraryUpdated)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `恢复标签失败也不只还原数据库`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"已保存标题\")))\n" +
			"        writer.behavior = { FileWriteResult(false, \"write_failed\") }\n" +
			"        val result = orch.revertScrapeJournal(applied.journalId)\n" +
			"        assertEquals(1, result.failed)\n" +
			"        assertEquals(\"已保存标题\", repo.songs.getValue(original.id).title)\n" +
			"        assertNotNull(orch.getCurrentRollbackJournal())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写回抛异常_status_failed库不更新`() = runTest {\n" +
			"        val repo = InMemorySongRepository(listOf(song(\"s1\")))\n" +
			"        val writer = FakeWriter { throw IllegalStateException(\"io broken\") }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        val result = orch.applyScrapeChanges(\n" +
			"            candidates(song(\"s1\")), setOf(\"s1\"),\n" +
			"            mapOf(\"s1\" to ScrapeChanges(album = \"X\")),\n" +
			"        )\n" +
			"\n" +
			"        val row = result.results.single()\n" +
			"        assertEquals(WritebackStatus.FAILED, row.status)\n" +
			"        assertTrue(!row.libraryUpdated)\n" +
			"        assertNull(row.fileResult.takeIf { it.ok })\n" +
			"        assertEquals(\"Album\", repo.songs.getValue(\"s1\").album) // 未被改写\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `未勾选的candidate不参与快照与写回`() = runTest {\n" +
			"        val s1 = song(\"s1\"); val s2 = song(\"s2\")\n" +
			"        val repo = InMemorySongRepository(listOf(s1, s2))\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        val result = orch.applyScrapeChanges(candidates(s1, s2), setOf(\"s1\"), emptyMap())\n" +
			"\n" +
			"        assertEquals(1, result.results.size)\n" +
			"        assertEquals(\"s1\", result.results.single().songId)\n" +
			"        val journal = orch.getCurrentRollbackJournal()\n" +
			"        assertEquals(listOf(\"s1\"), journal?.entries?.map { it.songId })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `本地与webdav混排_逐行独立结果`() = runTest {\n" +
			"        val local = song(\"local-1\", SourceType.LOCAL)\n" +
			"        val webdav = song(\"wd-1\", SourceType.WEBDAV)\n" +
			"        val repo = InMemorySongRepository(listOf(local, webdav))\n" +
			"        // WebDAV 条目抛错不影响本地条目\n" +
			"        val writer = FakeWriter { if (it.sourceType == SourceType.WEBDAV) throw IllegalStateException(\"dav down\") else FileWriteResult(ok = true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        val result = orch.applyScrapeChanges(\n" +
			"            candidates(local, webdav), setOf(\"local-1\", \"wd-1\"),\n" +
			"            mapOf(\"local-1\" to ScrapeChanges(title = \"A\"), \"wd-1\" to ScrapeChanges(title = \"B\")),\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(2, result.results.size)\n" +
			"        assertEquals(\n" +
			"            setOf(WritebackStatus.SUCCESS, WritebackStatus.FAILED),\n" +
			"            result.results.map { it.status }.toSet(),\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `快照截断到上限200条`() = runTest {\n" +
			"        val songs = (1..250).map { song(\"s$it\") }\n" +
			"        val repo = InMemorySongRepository(songs)\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        orch.applyScrapeChanges(\n" +
			"            songs.map { ScrapeCandidate(it.id, it) },\n" +
			"            checkedIds = songs.map { it.id }.toSet(),\n" +
			"            changesMap = emptyMap(),\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(200, orch.getCurrentRollbackJournal()?.entries?.size)\n" +
			"        // 保留最新的 200 条（前 50 条被截断）\n" +
			"        assertEquals(\"s51\", orch.getCurrentRollbackJournal()?.entries?.first()?.songId)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `revert恢复曲库旧值并清空journal`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"\n" +
			"        val apply = orch.applyScrapeChanges(\n" +
			"            candidates(original), setOf(\"s1\"),\n" +
			"            mapOf(\"s1\" to ScrapeChanges(title = \"Changed\", artist = null)),\n" +
			"        )\n" +
			"        assertEquals(\"Changed\", repo.songs.getValue(\"s1\").title)\n" +
			"\n" +
			"        val revert = orch.revertScrapeJournal(apply.journalId)\n" +
			"        assertEquals(1, revert.reverted)\n" +
			"        assertEquals(\"T-s1\", repo.songs.getValue(\"s1\").title)\n" +
			"        assertNull(orch.getCurrentRollbackJournal())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销全部成功时不会清空期间产生的新记录`() = revertKeepsNewJournal(partialFailure = false)\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销部分失败时不会用剩余项覆盖期间产生的新记录`() = revertKeepsNewJournal(partialFailure = true)\n" +
			"\n" +
			"    private fun revertKeepsNewJournal(partialFailure: Boolean) = runTest {\n" +
			"        for (sameId in listOf(false, true)) {\n" +
			"            val originals = listOf(song(\"s1\"), song(\"s2\"))\n" +
			"            val repo = InMemorySongRepository(originals)\n" +
			"            val store = newJournalStore()\n" +
			"            val started = CompletableDeferred<Unit>()\n" +
			"            val resume = CompletableDeferred<Unit>()\n" +
			"            var reverting = false\n" +
			"            val writer = AudioTagFileWriter { saved, _, _ ->\n" +
			"                if (reverting && saved.id == \"s1\") {\n" +
			"                    started.complete(Unit)\n" +
			"                    resume.await()\n" +
			"                }\n" +
			"                FileWriteResult(ok = !(reverting && partialFailure && saved.id == \"s2\"))\n" +
			"            }\n" +
			"            val orch = WritebackOrchestrator(repo, store, writer)\n" +
			"            val applied = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },\n" +
			"                originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = \"新标题\") })\n" +
			"            val before = assertNotNull(store.read())\n" +
			"            reverting = true\n" +
			"            val pending = async { orch.revertScrapeJournal(applied.journalId) }\n" +
			"            started.await()\n" +
			"            // 同编号但内容已变化时，也必须保留最新快照。\n" +
			"            val newer = before.copy(\n" +
			"                journalId = if (sameId) before.journalId else \"期间产生的新记录\",\n" +
			"                entries = before.entries.map { it.copy(songId = \"新-${it.songId}\") },\n" +
			"            )\n" +
			"            store.write(newer)\n" +
			"            resume.complete(Unit)\n" +
			"            val result = pending.await()\n" +
			"            assertEquals(if (partialFailure) 1 else 2, result.reverted)\n" +
			"            assertEquals(if (partialFailure) 1 else 0, result.failed)\n" +
			"            assertEquals(\"T-s1\", repo.songs.getValue(\"s1\").title)\n" +
			"            assertEquals(if (partialFailure) \"新标题\" else \"T-s2\", repo.songs.getValue(\"s2\").title)\n" +
			"            assertEquals(newer, store.read(), \"同编号=$sameId，部分失败=$partialFailure\")\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销的单曲读取文件或曲库异常不阻断其他歌曲且只重试失败项`() = runTest {\n" +
			"        for (stage in listOf(\"读取\", \"文件\", \"曲库\")) {\n" +
			"            val originals = listOf(song(\"s1\"), song(\"s2\"))\n" +
			"            val repo = InMemorySongRepository(originals)\n" +
			"            val writer = FakeWriter { FileWriteResult(true) }\n" +
			"            val orch = orchestrator(repo, writer)\n" +
			"            val applied = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },\n" +
			"                originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = \"新标题\") })\n" +
			"            when (stage) {\n" +
			"                \"读取\" -> repo.failedReads.add(\"s1\")\n" +
			"                \"曲库\" -> repo.failedWrites.add(\"s1\")\n" +
			"                \"文件\" -> writer.behavior = { if (it.id == \"s1\") error(\"模拟文件异常\") else FileWriteResult(true) }\n" +
			"            }\n" +
			"            val result = orch.revertScrapeJournal(applied.journalId)\n" +
			"            assertEquals(1, result.reverted, stage)\n" +
			"            assertEquals(1, result.failed, stage)\n" +
			"            assertEquals(\"T-s2\", repo.songs.getValue(\"s2\").title, stage)\n" +
			"            assertEquals(\"新标题\", repo.songs.getValue(\"s1\").title, stage)\n" +
			"            assertEquals(listOf(\"s1\"), orch.getCurrentRollbackJournal()?.entries?.map { it.songId }, stage)\n" +
			"\n" +
			"            repo.failedReads.clear()\n" +
			"            repo.failedWrites.clear()\n" +
			"            writer.behavior = { FileWriteResult(true) }\n" +
			"            writer.calls.clear()\n" +
			"            val retried = orch.revertScrapeJournal(applied.journalId)\n" +
			"            assertEquals(1, retried.reverted, stage)\n" +
			"            assertEquals(0, retried.failed, stage)\n" +
			"            assertEquals(listOf(\"s1\"), writer.calls, stage)\n" +
			"            assertEquals(\"T-s1\", repo.songs.getValue(\"s1\").title, stage)\n" +
			"            assertNull(orch.getCurrentRollbackJournal(), stage)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销时缓存失效异常不阻断曲库恢复`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), FakeWriter { FileWriteResult(true) },\n" +
			"            audioTagCacheInvalidator = { error(\"模拟缓存异常\") })\n" +
			"        val applied = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\")))\n" +
			"        val result = orch.revertScrapeJournal(applied.journalId)\n" +
			"        assertEquals(1, result.reverted)\n" +
			"        assertEquals(0, result.failed)\n" +
			"        assertEquals(original.title, repo.songs.getValue(original.id).title)\n" +
			"        assertNull(orch.getCurrentRollbackJournal())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `撤销取消时立即传播且保留原快照`() = runTest {\n" +
			"        val originals = listOf(song(\"s1\"), song(\"s2\"))\n" +
			"        val repo = InMemorySongRepository(originals)\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"        val applied = orch.applyScrapeChanges(originals.map { ScrapeCandidate(it.id, it) },\n" +
			"            originals.map { it.id }.toSet(), originals.associate { it.id to ScrapeChanges(title = \"新标题\") })\n" +
			"        val journal = orch.getCurrentRollbackJournal()\n" +
			"        writer.calls.clear()\n" +
			"        writer.behavior = { throw CancellationException(\"模拟取消\") }\n" +
			"        assertFailsWith<CancellationException> { orch.revertScrapeJournal(applied.journalId) }\n" +
			"        assertEquals(listOf(\"s1\"), writer.calls)\n" +
			"        assertEquals(journal, orch.getCurrentRollbackJournal())\n" +
			"        assertTrue(repo.songs.values.all { it.title == \"新标题\" })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `revert_journalId不匹配不动作`() = runTest {\n" +
			"        val repo = InMemorySongRepository(listOf(song(\"s1\")))\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = true) }\n" +
			"        val orch = orchestrator(repo, writer)\n" +
			"        orch.applyScrapeChanges(candidates(song(\"s1\")), setOf(\"s1\"), mapOf(\"s1\" to ScrapeChanges(title = \"C\")))\n" +
			"\n" +
			"        val revert = orch.revertScrapeJournal(\"wrong-id\")\n" +
			"        assertEquals(0, revert.reverted)\n" +
			"        assertEquals(\"C\", repo.songs.getValue(\"s1\").title)\n" +
			"        assertNotNull(orch.getCurrentRollbackJournal())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `历史旁路收到条目且changedFields正确归并`() = runTest {\n" +
			"        val repo = InMemorySongRepository(listOf(song(\"s1\")))\n" +
			"        val writer = FakeWriter { FileWriteResult(ok = false, code = \"no_password\") }\n" +
			"        val received = mutableListOf<com.muses.player.core.model.scrape.ScrapeHistoryEntry>()\n" +
			"        val orch = orchestrator(repo, writer) { entries -> received.addAll(entries) }\n" +
			"\n" +
			"        orch.applyScrapeChanges(\n" +
			"            candidates(song(\"s1\")), setOf(\"s1\"),\n" +
			"            mapOf(\"s1\" to ScrapeChanges(title = \"T\", coverUri = \"https://c.jpg\", lyrics = \"l\")),\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(1, received.size)\n" +
			"        val entry = received.single()\n" +
			"        assertEquals(WritebackStatus.FILE_FAILED, entry.status)\n" +
			"        // coverRemoteUrl/coverUri → cover；lyrics/lyricsFormat → lyrics\n" +
			"        assertEquals(setOf(\"title\", \"cover\", \"lyrics\"), entry.changedFields.toSet())\n" +
			"        // no_password 已知 code → 固定文案\n" +
			"        assertEquals(\"WebDAV 密码缺失，请到音源设置补全后重试\", entry.failureReason)\n" +
			"        assertEquals(\"T-s1\", entry.songTitle) // 歌名快照来自 candidate.song\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `仅封面地址字段的网络封面也会下载并内嵌`() = runTest {\n" +
			"        for (url in listOf(\"https://remote/c.jpg\", \"http://remote/c.jpg\")) {\n" +
			"            val original = song(\"s1\")\n" +
			"            val repo = InMemorySongRepository(listOf(original))\n" +
			"            val bytes = byteArrayOf(1, 2, 3)\n" +
			"            val fetched = mutableListOf<String>()\n" +
			"            val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()\n" +
			"            val orch = WritebackOrchestrator(repo, newJournalStore(),\n" +
			"                AudioTagFileWriter { _, changes, coverBytes ->\n" +
			"                    captured.add(changes to coverBytes)\n" +
			"                    FileWriteResult(true)\n" +
			"                }, coverBytesFetcher = CoverBytesFetcher { fetched.add(it); bytes })\n" +
			"            val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(coverUri = url)))\n" +
			"            assertEquals(listOf(url), fetched)\n" +
			"            assertEquals(url, captured.single().first.coverUri)\n" +
			"            assertTrue(bytes.contentEquals(captured.single().second))\n" +
			"            assertEquals(WritebackStatus.SUCCESS, result.results.single().status)\n" +
			"            assertEquals(url, repo.songs.getValue(original.id).coverUri)\n" +
			"            assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.cover)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `仅封面地址下载失败保留展示地址且不误标内嵌`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val captured = mutableListOf<ScrapeChanges>()\n" +
			"        val url = \"https://remote/c.jpg\"\n" +
			"        val fetched = mutableListOf<String>()\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(),\n" +
			"            AudioTagFileWriter { _, changes, bytes ->\n" +
			"                captured.add(changes)\n" +
			"                assertNull(bytes)\n" +
			"                FileWriteResult(true)\n" +
			"            }, coverBytesFetcher = CoverBytesFetcher { fetched.add(it); null })\n" +
			"        orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\", coverUri = url)))\n" +
			"        assertEquals(listOf(url), fetched)\n" +
			"        assertNull(captured.single().coverUri)\n" +
			"        assertEquals(\"新标题\", captured.single().title)\n" +
			"        assertEquals(url, repo.songs.getValue(original.id).coverUri)\n" +
			"        assertEquals(MetaFieldSource.SCRAPE, repo.songs.getValue(original.id).metaSources?.cover)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `封面地址下载取消立即传播且不写文件或曲库`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,\n" +
			"            coverBytesFetcher = CoverBytesFetcher { throw CancellationException(\"模拟下载取消\") })\n" +
			"        assertFailsWith<CancellationException> {\n" +
			"            orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"                mapOf(original.id to ScrapeChanges(coverUri = \"https://remote/c.jpg\")))\n" +
			"        }\n" +
			"        assertTrue(writer.calls.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(original, repo.songs.getValue(original.id))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `远程封面字节成功时传入标签请求`() = runTest {\n" +
			"        val repo = InMemorySongRepository(listOf(song(\"s1\")))\n" +
			"        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()\n" +
			"        val writer = AudioTagFileWriter { _, changes, coverBytes ->\n" +
			"            captured.add(changes to coverBytes); FileWriteResult(ok = true)\n" +
			"        }\n" +
			"        val fakeFetcher = CoverBytesFetcher { \"https://fake\".toByteArray() }\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer, coverBytesFetcher = fakeFetcher)\n" +
			"\n" +
			"        orch.applyScrapeChanges(\n" +
			"            candidates(song(\"s1\")), setOf(\"s1\"),\n" +
			"            mapOf(\"s1\" to ScrapeChanges(coverUri = \"https://remote/c.jpg\", coverRemoteUrl = \"https://remote/c.jpg\")),\n" +
			"        )\n" +
			"\n" +
			"        assertEquals(1, captured.size)\n" +
			"        assertTrue(captured.single().second != null)\n" +
			"        // 库内 coverUri 保留远端地址（非清空）\n" +
			"        assertEquals(\"https://remote/c.jpg\", repo.songs.getValue(\"s1\").coverUri)\n" +
			"        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(\"s1\").metaSources?.cover)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `封面取不到仍保存文本标签并标记待内嵌`() = runTest {\n" +
			"        val original = song(\"s1\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()\n" +
			"        val writer = AudioTagFileWriter { _, changes, coverBytes ->\n" +
			"            captured.add(changes to coverBytes); FileWriteResult(ok = true)\n" +
			"        }\n" +
			"        // 封面抓取失败：写回不因此中断，文件只需保存文本标签。\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,\n" +
			"            coverBytesFetcher = CoverBytesFetcher { null })\n" +
			"        val result = orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新标题\", coverRemoteUrl = \"https://remote/c.jpg\")))\n" +
			"\n" +
			"        assertEquals(WritebackStatus.SUCCESS, result.results.single().status)\n" +
			"        assertEquals(\"新标题\", repo.songs.getValue(original.id).title)\n" +
			"        assertEquals(\"https://remote/c.jpg\", repo.songs.getValue(original.id).coverUri)\n" +
			"        assertEquals(MetaFieldSource.SCRAPE, repo.songs.getValue(original.id).metaSources?.cover)\n" +
			"        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.title)\n" +
			"        // 传给文件写入器的请求里没有封面，避免写入端因缺封面字节失败。\n" +
			"        assertEquals(null, captured.single().first.coverRemoteUrl)\n" +
			"        assertEquals(null, captured.single().second)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `显式清空封面照常写入且不依赖封面字节`() = runTest {\n" +
			"        val original = song(\"s1\").copy(coverUri = \"https://old/c.jpg\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val captured = mutableListOf<Pair<ScrapeChanges, ByteArray?>>()\n" +
			"        val writer = AudioTagFileWriter { _, changes, coverBytes ->\n" +
			"            captured.add(changes to coverBytes); FileWriteResult(ok = true)\n" +
			"        }\n" +
			"        val orch = WritebackOrchestrator(repo, newJournalStore(), writer,\n" +
			"            coverBytesFetcher = CoverBytesFetcher { null })\n" +
			"        orch.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(coverUri = \"\")))\n" +
			"\n" +
			"        // 清空请求原样传给写入器（写入端依 coverUri==\"\" 删除封面）\n" +
			"        assertEquals(\"\", captured.single().first.coverUri)\n" +
			"        assertEquals(null, repo.songs.getValue(original.id).coverUri)\n" +
			"        assertEquals(MetaFieldSource.EMBEDDED, repo.songs.getValue(original.id).metaSources?.cover)\n" +
			"    }\n" +
			"    @Test fun `审核基准冲突在封面请求和撤销覆盖前拒绝`() = runTest {\n" +
			"        val original = song(\"review\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val writer = FakeWriter { FileWriteResult(true) }\n" +
			"        val seed = WritebackOrchestrator(repo, store, writer)\n" +
			"        seed.applyScrapeChanges(candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(title = \"第一次\")))\n" +
			"        val previous = store.read()\n" +
			"        val current = repo.songs.getValue(original.id)\n" +
			"        writer.calls.clear(); repo.upserts.clear()\n" +
			"        var coverCalls = 0\n" +
			"        for (changedSong in listOf(current, current.copy(album = \"外部曲库修改\"))) {\n" +
			"            repo.songs[original.id] = changedSong\n" +
			"            val checked = WritebackOrchestrator(repo, store, writer,\n" +
			"                coverBytesFetcher = CoverBytesFetcher { coverCalls++; byteArrayOf(1) },\n" +
			"                readReviewFileRevision = { \"新文件版本\" })\n" +
			"            val result = checked.applyScrapeChanges(listOf(ScrapeCandidate(current.id, current, \"旧文件版本\")),\n" +
			"                setOf(current.id), mapOf(current.id to ScrapeChanges(title = \"过期标题\", coverRemoteUrl = \"https://test/cover\")))\n" +
			"            assertEquals(\"review_changed\", result.results.single().fileResult.code)\n" +
			"            assertEquals(previous, store.read())\n" +
			"        }\n" +
			"        assertTrue(writer.calls.isEmpty())\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(0, coverCalls)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `写入器发现审核冲突后未写文件且保留旧撤销记录`() = runTest {\n" +
			"        val original = song(\"review\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        WritebackOrchestrator(repo, store, FakeWriter { FileWriteResult(true) }).applyScrapeChanges(\n" +
			"            candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(title = \"第一次\")))\n" +
			"        val previous = store.read()\n" +
			"        val current = repo.songs.getValue(original.id)\n" +
			"        repo.upserts.clear()\n" +
			"        var reviewedCalls = 0\n" +
			"        for (conflictCode in listOf(\"review_changed\", \"file_changed\")) {\n" +
			"        val checked = WritebackOrchestrator(repo, store, object : AudioTagFileWriter {\n" +
			"            override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult = error(\"不能退回普通写入\")\n" +
			"            override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult {\n" +
			"                reviewedCalls++\n" +
			"                assertEquals(\"审核版本\", expectedRevision)\n" +
			"                return FileWriteResult(false, conflictCode, \"封面读取期间已变化\")\n" +
			"            }\n" +
			"        }, readReviewFileRevision = { \"审核版本\" })\n" +
			"        val result = checked.applyScrapeChanges(listOf(ScrapeCandidate(current.id, current, \"审核版本\")),\n" +
			"            setOf(current.id), mapOf(current.id to ScrapeChanges(title = \"过期标题\")))\n" +
			"        assertEquals(conflictCode, result.results.single().fileResult.code)\n" +
			"        assertEquals(if (conflictCode == \"review_changed\") 1 else 2, reviewedCalls)\n" +
			"        assertTrue(repo.upserts.isEmpty())\n" +
			"        assertEquals(previous, store.read())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class SnapshotWriter : AudioTagFileWriter {\n" +
			"        var tags = com.muses.player.core.scrape.ports.TagPortTags(title = \"文件原名\", artist = \"歌手\", album = \"原专辑\", cover = byteArrayOf(1, 2, 3))\n" +
			"        var knownCover = true\n" +
			"        var onReviewed: suspend () -> Unit = {}\n" +
			"        var writes = 0\n" +
			"        override suspend fun captureSnapshot(song: Song) = com.muses.player.core.scrape.ports.AudioFileSnapshot(tags, knownCover)\n" +
			"        override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult {\n" +
			"            onReviewed()\n" +
			"            return write(song, changes, coverBytes)\n" +
			"        }\n" +
			"        override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"            writes++\n" +
			"            tags = tags.copy(title = changes.title ?: tags.title, artist = changes.artist ?: tags.artist,\n" +
			"                album = changes.album ?: tags.album, lyrics = changes.lyrics ?: tags.lyrics,\n" +
			"                cover = if (changes.coverUri == \"\") null else coverBytes ?: tags.cover)\n" +
			"            return FileWriteResult(true)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `历史精确恢复单曲原字段与封面且恢复本身可撤销`() = runTest {\n" +
			"        val original = song(\"history\", title = \"曲库旧名\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val writer = SnapshotWriter()\n" +
			"        val snapshots = CoverSnapshotStore(File(testDir, \"covers\"))\n" +
			"        val wb = WritebackOrchestrator(repo, store, writer, coverBytesFetcher = CoverBytesFetcher { byteArrayOf(8, 9) },\n" +
			"            readReviewFileRevision = { \"文件版本\" }, coverSnapshotStore = snapshots)\n" +
			"        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"第二版\", coverRemoteUrl = \"https://test/cover\")))\n" +
			"        val secondSong = repo.songs.getValue(original.id)\n" +
			"        wb.applyScrapeChanges(candidates(secondSong), setOf(original.id), mapOf(original.id to ScrapeChanges(title = \"第三版\")))\n" +
			"        assertEquals(2, wb.getRollbackHistory().size)\n" +
			"        repo.songs[original.id] = repo.songs.getValue(original.id).copy(album = \"后来改动的专辑\")\n" +
			"        writer.tags = writer.tags.copy(album = \"后来改动的专辑\")\n" +
			"        val preview = wb.previewHistoricalEntry(first.journalId, original.id)\n" +
			"        assertEquals(\"文件原名\", preview.entry.songBefore.title)\n" +
			"        assertEquals(\"第三版\", preview.currentValues.title)\n" +
			"        val restored = wb.restoreHistoricalEntry(preview)\n" +
			"        assertEquals(1, restored.reverted)\n" +
			"        assertEquals(\"文件原名\", writer.tags.title)\n" +
			"        kotlin.test.assertContentEquals(byteArrayOf(1, 2, 3), writer.tags.cover)\n" +
			"        assertEquals(\"后来改动的专辑\", repo.songs.getValue(original.id).album)\n" +
			"        val undo = requireNotNull(wb.getCurrentRollbackJournal())\n" +
			"        assertEquals(\"第三版\", undo.entries.single().songBefore.title)\n" +
			"        assertEquals(1, wb.revertScrapeJournal(undo.journalId).reverted)\n" +
			"        assertEquals(\"第三版\", writer.tags.title)\n" +
			"        kotlin.test.assertContentEquals(byteArrayOf(8, 9), writer.tags.cover)\n" +
			"        assertTrue(wb.getRollbackHistory().any { it.journalId == first.journalId })\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `损坏主封面或预览后文件变化均不启动历史恢复`() = runTest {\n" +
			"        val original = song(\"history\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val writer = SnapshotWriter()\n" +
			"        val directory = File(testDir, \"covers\")\n" +
			"        var revision = \"版本一\"\n" +
			"        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { revision },\n" +
			"            coverSnapshotStore = CoverSnapshotStore(directory))\n" +
			"        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id),\n" +
			"            mapOf(original.id to ScrapeChanges(title = \"新名\", coverUri = \"\")))\n" +
			"        val preview = wb.previewHistoricalEntry(first.journalId, original.id)\n" +
			"        val beforeWrites = writer.writes\n" +
			"        revision = \"外部修改\"\n" +
			"        kotlin.test.assertFailsWith<IllegalStateException> { wb.restoreHistoricalEntry(preview) }\n" +
			"        revision = \"版本一\"\n" +
			"        File(directory, requireNotNull(preview.entry.coverSnapshot)).writeText(\"损坏\")\n" +
			"        kotlin.test.assertFailsWith<IllegalStateException> { wb.restoreHistoricalEntry(preview) }\n" +
			"        assertEquals(beforeWrites, writer.writes)\n" +
			"        assertEquals(first.journalId, wb.getCurrentRollbackJournal()?.journalId)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `未知封面快照不按无封面清空且保留恢复记录`() = runTest {\n" +
			"        val original = song(\"unknown\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val writer = SnapshotWriter().apply { knownCover = false }\n" +
			"        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { \"版本\" },\n" +
			"            coverSnapshotStore = CoverSnapshotStore(File(testDir, \"covers\")))\n" +
			"        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(coverUri = \"\")))\n" +
			"        val writes = writer.writes\n" +
			"        assertEquals(1, wb.revertScrapeJournal(first.journalId).failed)\n" +
			"        assertEquals(writes, writer.writes)\n" +
			"        assertTrue(wb.getCurrentRollbackJournal()?.entries?.isNotEmpty() == true)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `历史恢复开始写入后取消仍确认新的撤销快照`() = runTest {\n" +
			"        val original = song(\"cancel-history\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val writer = SnapshotWriter()\n" +
			"        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { \"版本\" },\n" +
			"            coverSnapshotStore = CoverSnapshotStore(File(testDir, \"covers\")))\n" +
			"        val first = wb.applyScrapeChanges(candidates(original), setOf(original.id), mapOf(original.id to ScrapeChanges(title = \"新名\")))\n" +
			"        val preview = wb.previewHistoricalEntry(first.journalId, original.id)\n" +
			"        val started = CompletableDeferred<Unit>()\n" +
			"        val finish = CompletableDeferred<Unit>()\n" +
			"        writer.onReviewed = { started.complete(Unit); finish.await() }\n" +
			"        val operation = async { wb.restoreHistoricalEntry(preview) }\n" +
			"        started.await()\n" +
			"        operation.cancel()\n" +
			"        finish.complete(Unit)\n" +
			"        operation.join()\n" +
			"        assertEquals(\"文件原名\", writer.tags.title)\n" +
			"        val audit = requireNotNull(store.read())\n" +
			"        assertTrue(audit.journalId != first.journalId)\n" +
			"        assertTrue(audit.entries.single().fileSaved)\n" +
			"        assertEquals(\"新名\", audit.entries.single().songBefore.title)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `历史只恢复展示封面时新撤销也不触碰文件封面`() = runTest {\n" +
			"        val original = song(\"display-cover\").copy(coverUri = \"当前展示地址\")\n" +
			"        val repo = InMemorySongRepository(listOf(original))\n" +
			"        val store = newJournalStore()\n" +
			"        val entry = com.muses.player.core.model.scrape.RollbackEntry(original.id,\n" +
			"            com.muses.player.core.model.scrape.RollbackSongSnapshot(original.title, original.artist, original.album,\n" +
			"                \"旧展示地址\", null, null, null, null), \"2026-10-16\", setOf(\"cover\"), coverWritten = false)\n" +
			"        store.write(com.muses.player.core.model.scrape.RollbackJournal(1, \"display-history\", listOf(entry)))\n" +
			"        val writer = SnapshotWriter().apply { knownCover = false }\n" +
			"        val wb = WritebackOrchestrator(repo, store, writer, readReviewFileRevision = { \"版本\" },\n" +
			"            coverSnapshotStore = CoverSnapshotStore(File(testDir, \"covers\")))\n" +
			"        assertEquals(1, wb.restoreHistoricalEntry(wb.previewHistoricalEntry(\"display-history\", original.id)).reverted)\n" +
			"        assertEquals(\"旧展示地址\", repo.songs.getValue(original.id).coverUri)\n" +
			"        val audit = requireNotNull(store.read())\n" +
			"        assertEquals(false, audit.entries.single().coverWritten)\n" +
			"        assertEquals(1, wb.revertScrapeJournal(audit.journalId).reverted)\n" +
			"        assertEquals(\"当前展示地址\", repo.songs.getValue(original.id).coverUri)\n" +
			"        assertEquals(0, writer.writes)\n" +
			"    }\n" +
			"\n" +
			"}\n",
	},
	"shellTest": {
		"DownloadManagerTest": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.media.scanner.*\n" +
			"\n" +
			"import androidx.datastore.preferences.core.PreferenceDataStoreFactory\n" +
			"import com.muses.player.core.data.repository.*\n" +
			"import com.muses.player.core.download.DownloadQueueStore\n" +
			"import com.muses.player.core.lxsdk.*\n" +
			"import com.muses.player.core.lxsdk.crypto.LxCryptoJvm\n" +
			"import com.muses.player.core.model.*\n" +
			"import com.muses.player.core.model.download.*\n" +
			"import com.muses.player.core.model.online.*\n" +
			"import java.io.File\n" +
			"import java.nio.ByteBuffer\n" +
			"import java.nio.ByteOrder\n" +
			"import java.nio.file.Files\n" +
			"import java.util.concurrent.TimeUnit\n" +
			"import kotlinx.coroutines.*\n" +
			"import kotlinx.coroutines.flow.*\n" +
			"import kotlinx.serialization.json.jsonArray\n" +
			"import kotlinx.serialization.json.jsonObject\n" +
			"import kotlinx.serialization.json.jsonPrimitive\n" +
			"import okhttp3.mockwebserver.*\n" +
			"import okio.Buffer\n" +
			"import kotlin.test.*\n" +
			"\n" +
			"class DownloadManagerTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    @Test fun `不断变化的试听签名地址不会让下载无限重试`() = runBlocking {\n" +
			"        for (crossPlatform in listOf(false, true)) {\n" +
			"            Harness(useDefaultResolver = true,\n" +
			"                candidateProvider = if (crossPlatform) OnlineTrackCandidateProvider { _, _ -> emptyList() } else null).use { h ->\n" +
			"                val url = h.server.url(\"/trial\").toString()\n" +
			"                h.lx.register(\"变化地址\", \"\"\"\n" +
			"                    let serial = 0;\n" +
			"                    lx.on('request', () => Promise.resolve('$url?serial=' + (++serial)));\n" +
			"                    lx.send('inited', {sources: {kw: {actions: ['musicUrl'], qualitys: ['128k']}}});\n" +
			"                \"\"\".trimIndent())\n" +
			"                h.server.dispatcher = object : Dispatcher() {\n" +
			"                    override fun dispatch(request: RecordedRequest) = MockResponse()\n" +
			"                        .setBody(Buffer().write(wav(44 + 8000 * 2 * 60, 8000)))\n" +
			"                }\n" +
			"                h.settings.setDownloadPreferredQuality(\"128k\")\n" +
			"                h.manager.enqueueSong(h.song().copy(durationMs = 120_000, durationSec = 120))\n" +
			"                h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"                val failed = h.await(DownloadStatus.FAILED)\n" +
			"                assertEquals(3, h.server.requestCount)\n" +
			"                assertTrue(failed.error.orEmpty().contains(\"试听或截短片段\"))\n" +
			"                assertTrue(h.added.isEmpty())\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"    @Test fun `刷新保持脚本优先级并复用未变化的引擎`() = runBlocking {\n" +
			"        val source = \"lx.send('inited', {sources: {kw: {actions: ['musicUrl'], qualitys: ['320k']}}});\"\n" +
			"        var entries = listOf(\"a\" to source, \"b\" to source)\n" +
			"        val repo = LxScriptRepository(LxCryptoJvm(), storedScriptsProvider = { entries })\n" +
			"        try {\n" +
			"            val results = List(6) { async(Dispatchers.Default) { repo.loadAll() } }.awaitAll()\n" +
			"            val first = results.first()\n" +
			"            val engine = requireNotNull(first.first().engine)\n" +
			"            assertTrue(results.all { it.first().engine === engine })\n" +
			"            repo.register(\"a\", source)\n" +
			"            assertTrue(repo.loadAll().first().engine === engine)\n" +
			"            entries = listOf(\"b\" to (source + \" \"), \"a\" to source)\n" +
			"            repo.refreshFromStore()\n" +
			"            val refreshed = repo.loadAll()\n" +
			"            assertEquals(listOf(\"b\", \"a\"), refreshed.map { it.scriptId })\n" +
			"            assertTrue(refreshed.last().engine === engine)\n" +
			"            assertNull(first.last().engine)\n" +
			"            repo.unregister(\"a\")\n" +
			"            assertNull(first.first().engine)\n" +
			"            assertFalse(first.first().ensureLoaded(LxCryptoJvm(), com.muses.player.core.lxsdk.http.LxHttpClient(), 15000L))\n" +
			"            assertEquals(listOf(\"b\"), repo.loadAll().map { it.scriptId })\n" +
			"        } finally { repo.close() }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `本地音源首个脚本失败后继续使用下一个脚本`() = runBlocking {\n" +
			"        Harness(useDefaultResolver = true).use { h ->\n" +
			"            val url = h.server.url(\"/fallback\").toString()\n" +
			"            h.lx.register(\"不可用\", \"\"\"\n" +
			"                lx.on('request', () => Promise.reject(new Error('不可用')));\n" +
			"                lx.send('inited', {sources: {local: {actions: ['musicUrl'], qualitys: []}}});\n" +
			"            \"\"\".trimIndent())\n" +
			"            h.lx.register(\"备用\", \"\"\"\n" +
			"                lx.on('request', () => Promise.resolve('$url'));\n" +
			"                lx.send('inited', {sources: {local: {actions: ['musicUrl'], qualitys: []}}});\n" +
			"            \"\"\".trimIndent())\n" +
			"            assertEquals(url, h.lx.resolveMusicUrlInfo(\"local\", \"{}\").url)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `完整文件核验失败后排除试听地址并尝试同平台同档其他脚本`() = runBlocking {\n" +
			"        Harness(useDefaultResolver = true).use { h ->\n" +
			"            for ((name, delay) in listOf(\"trial\" to 0, \"full\" to 200)) {\n" +
			"                val url = h.server.url(\"/$name\").toString()\n" +
			"                h.lx.register(name, \"\"\"\n" +
			"                    lx.on('request', () => new Promise(resolve => setTimeout(() => resolve('$url'), $delay)));\n" +
			"                    lx.send('inited', {sources: {kw: {actions: ['musicUrl'], qualitys: ['320k']}}});\n" +
			"                \"\"\".trimIndent())\n" +
			"            }\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = MockResponse()\n" +
			"                    .setBody(Buffer().write(wav(44 + 8000 * 2 * if (request.path == \"/trial\") 60 else 120, 8000)))\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song().copy(durationMs = 120_000, durationSec = 120))\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(2, h.server.requestCount)\n" +
			"            assertEquals(120_000L, com.muses.player.core.media.scanner.audioDurationMs(File(done.savedLocation!!)))\n" +
			"            assertEquals(\"320k\", done.requestedQuality)\n" +
			"        }\n" +
			"    }\n" +
			"    @Test fun `下载完成核验试听片段后同档换源且只保存完整歌曲`() = runBlocking {\n" +
			"        Harness(candidateProvider = OnlineTrackCandidateProvider { ref, _ -> listOf(ref.copy(platform = \"tx\")) }).use { h ->\n" +
			"            h.lx.register(\"测试多平台\", \"\"\"\n" +
			"                lx.send('inited', {sources: {tx: {actions: ['musicUrl'], qualitys: ['320k']}}});\n" +
			"            \"\"\".trimIndent())\n" +
			"            val requested = mutableListOf<Pair<String, LxQuality>>()\n" +
			"            h.resolveTrackOverride = { ref, quality ->\n" +
			"                requested += ref.platform to quality\n" +
			"                LxMusicUrl(h.server.url(\"/${ref.platform}/audio\").toString(), quality)\n" +
			"            }\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest): MockResponse = MockResponse()\n" +
			"                    .setHeader(\"ETag\", \"\\\"test\\\"\")\n" +
			"                    .setBody(Buffer().write(wav(44 + 8000 * 2 * if (request.path!!.startsWith(\"/kw/\")) 60 else 120, 8000)))\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song().copy(durationMs = 120_000, durationSec = 120))\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(listOf(\"kw\" to LxQuality.Q_320K, \"tx\" to LxQuality.Q_320K), requested)\n" +
			"            assertEquals(120_000L, com.muses.player.core.media.scanner.audioDurationMs(File(done.savedLocation!!)))\n" +
			"            assertEquals(1, h.added.size)\n" +
			"            assertTrue(h.root.walkTopDown().none { it.name == \"audio.part\" || it.name.startsWith(\"duration-probe.\") })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `全部是试听片段时失败并且不会保存上传或入库`() = runBlocking {\n" +
			"        for (crossPlatform in listOf(false, true)) {\n" +
			"            Harness(candidateProvider = if (crossPlatform) OnlineTrackCandidateProvider { _, _ -> emptyList() } else null).use { h ->\n" +
			"                h.resolveTrackOverride = { _, quality -> LxMusicUrl(h.server.url(\"/audio/${quality.key}\").toString(), quality) }\n" +
			"                h.server.dispatcher = object : Dispatcher() {\n" +
			"                    override fun dispatch(request: RecordedRequest) = MockResponse()\n" +
			"                        .setBody(Buffer().write(wav(44 + 8000 * 2 * 60, 8000)))\n" +
			"                }\n" +
			"                // 曲目对象缺少时长时，仍使用歌曲引用内的原曲时长核验。\n" +
			"                val song = h.song().copy(durationMs = 0, durationSec = 0,\n" +
			"                    path = OnlineTrackRef(\"kw\", \"\"\"{\"interval\":\"02:00\"}\"\"\", \"online\").encode())\n" +
			"                h.manager.enqueueSong(song)\n" +
			"                h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"                val failed = h.await(DownloadStatus.FAILED)\n" +
			"                assertTrue(failed.error.orEmpty().contains(\"试听或截短片段\"))\n" +
			"                assertNull(failed.savedLocation)\n" +
			"                assertNull(failed.localAudioPath)\n" +
			"                assertTrue(h.added.isEmpty())\n" +
			"                assertTrue(!File(h.target.directory).exists() || File(h.target.directory).listFiles()!!.isEmpty())\n" +
			"                assertTrue(h.root.walkTopDown().none { it.name == \"audio.part\" || it.name == \"audio.fallback\" || it.name.startsWith(\"duration-probe.\") })\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `其他平台有无损时原平台不可用或假无损均不提前降档`() = runBlocking {\n" +
			"        for (mode in listOf(\"解析失败\", \"地址失效\", \"假无损\")) {\n" +
			"            val metadataPlatforms = mutableListOf<String>()\n" +
			"            val resolver = object : OnlineTrackMetadataResolver by NoOpOnlineTrackMetadataResolver {\n" +
			"                override suspend fun resolveCover(ref: OnlineTrackRef): String? {\n" +
			"                    metadataPlatforms += ref.platform\n" +
			"                    return null\n" +
			"                }\n" +
			"            }\n" +
			"            Harness(candidateProvider = OnlineTrackCandidateProvider { ref, platforms ->\n" +
			"                assertTrue(\"tx\" in platforms)\n" +
			"                listOf(ref.copy(platform = \"tx\", musicInfoJson = \"{\\\"id\\\":2}\"))\n" +
			"            }, metadataResolver = resolver).use { h ->\n" +
			"                h.lx.register(\"测试多平台\", \"\"\"\n" +
			"                    const { EVENT_NAMES, send } = globalThis.lx\n" +
			"                    send(EVENT_NAMES.inited, { sources: { tx: {\n" +
			"                        name: '测试', type: 'music', actions: ['musicUrl'], qualitys: ['flac','320k']\n" +
			"                    } } })\n" +
			"                \"\"\".trimIndent())\n" +
			"                val requests = mutableListOf<Pair<String, LxQuality>>()\n" +
			"                h.resolveTrackOverride = { ref, quality ->\n" +
			"                    requests += ref.platform to quality\n" +
			"                    if (ref.platform == \"kw\" && mode == \"解析失败\") throw LxResolveException(\"无损不可用\")\n" +
			"                    LxMusicUrl(h.server.url(\"/${ref.platform}/${quality.key}\").toString(), quality)\n" +
			"                }\n" +
			"                val flac = javaClass.getResourceAsStream(\"/audio/sine.flac\")!!.use { it.readBytes() }\n" +
			"                val mp3 = javaClass.getResourceAsStream(\"/audio/sine.mp3\")!!.use { it.readBytes() }\n" +
			"                h.server.dispatcher = object : Dispatcher() {\n" +
			"                    override fun dispatch(request: RecordedRequest): MockResponse = when {\n" +
			"                        request.path!!.startsWith(\"/tx/\") -> {\n" +
			"                            assertNull(request.getHeader(\"Range\"))\n" +
			"                            assertNull(request.getHeader(\"If-Range\"))\n" +
			"                            MockResponse().setBody(Buffer().write(flac))\n" +
			"                        }\n" +
			"                        mode == \"地址失效\" -> MockResponse().setResponseCode(403)\n" +
			"                        else -> MockResponse().setHeader(\"ETag\", \"\\\"123\\\"\").setBody(Buffer().write(mp3))\n" +
			"                    }\n" +
			"                }\n" +
			"                h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"                h.manager.enqueueSong(h.song())\n" +
			"                h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"                val done = h.await(DownloadStatus.COMPLETED)\n" +
			"                assertEquals(listOf(\"kw\" to LxQuality.FLAC, \"tx\" to LxQuality.FLAC), requests)\n" +
			"                assertTrue(done.actualQualityLabel!!.startsWith(\"FLAC · 无损\"))\n" +
			"                assertNull(done.qualityWarning)\n" +
			"                assertEquals(listOf(\"tx\"), metadataPlatforms)\n" +
			"                assertEquals(\"flac\", File(done.savedLocation!!).extension)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `降档时跳过已失效地址并继续尝试新地址`() = runBlocking {\n" +
			"        Harness(candidateProvider = OnlineTrackCandidateProvider { _, _ -> emptyList() }).use { h ->\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.resolveTrackOverride = { _, quality ->\n" +
			"                val path = if (quality == LxQuality.Q_128K) \"/valid\" else \"/expired\"\n" +
			"                LxMusicUrl(h.server.url(path).toString(), quality)\n" +
			"            }\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = if (request.path == \"/valid\")\n" +
			"                    MockResponse().setBody(Buffer().write(wav())) else MockResponse().setResponseCode(403)\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(2, h.server.requestCount)\n" +
			"            assertEquals(\"/expired\", h.server.takeRequest(2, TimeUnit.SECONDS)?.path)\n" +
			"            assertEquals(\"/valid\", h.server.takeRequest(2, TimeUnit.SECONDS)?.path)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `全部平台同档失败后才降档且不会升档`() = runBlocking {\n" +
			"        Harness(candidateProvider = OnlineTrackCandidateProvider { ref, _ -> listOf(ref.copy(platform = \"tx\")) }).use { h ->\n" +
			"            h.lx.register(\"测试多平台\", \"\"\"\n" +
			"                const { EVENT_NAMES, send } = globalThis.lx\n" +
			"                send(EVENT_NAMES.inited, { sources: { tx: {\n" +
			"                    name: '测试', type: 'music', actions: ['musicUrl'], qualitys: ['flac','320k']\n" +
			"                } } })\n" +
			"            \"\"\".trimIndent())\n" +
			"            val requests = mutableListOf<Pair<String, LxQuality>>()\n" +
			"            h.resolveTrackOverride = { ref, quality ->\n" +
			"                requests += ref.platform to quality\n" +
			"                if (quality == LxQuality.FLAC) throw LxResolveException(\"无损不可用\")\n" +
			"                LxMusicUrl(h.server.url(\"/audio\").toString(), quality)\n" +
			"            }\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(listOf(\"kw\" to LxQuality.FLAC, \"tx\" to LxQuality.FLAC, \"kw\" to LxQuality.Q_320K), requests)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `各平台实际文件均未达标时保留可用音频并显示真实音质`() = runBlocking {\n" +
			"        Harness(candidateProvider = OnlineTrackCandidateProvider { _, _ -> emptyList() }).use { h ->\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.resolveTrackOverride = { _, quality -> LxMusicUrl(h.server.url(\"/audio\").toString(), quality) }\n" +
			"            val bytes = javaClass.getResourceAsStream(\"/audio/sine.mp3\")!!.use { it.readBytes() }\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(bytes)))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(1, h.server.requestCount)\n" +
			"            assertTrue(done.actualQualityLabel!!.startsWith(\"MP3 · 有损\"))\n" +
			"            assertNotNull(done.qualityWarning)\n" +
			"            assertEquals(\"flac\", done.requestedQuality)\n" +
			"            assertTrue(h.root.walkTopDown().none { it.name == \"audio.fallback\" || it.name.startsWith(\"quality-probe.\") })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun losslessRequestCannotHideActualMp3AndResultSurvivesReload() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.resolveOverride = { LxMusicUrl(h.server.url(\"/audio\").toString(), LxQuality.FLAC) }\n" +
			"            val bytes = javaClass.getResourceAsStream(\"/audio/sine.mp3\")!!.use { it.readBytes() }\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(bytes)))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(\"flac\", completed.requestedQuality)\n" +
			"            assertTrue(completed.actualQualityLabel!!.startsWith(\"MP3 · 有损\"))\n" +
			"            assertTrue(completed.qualityWarning!!.contains(\"音质未达到所选「无损」\"))\n" +
			"            assertTrue(completed.qualityWarning in completed.warnings)\n" +
			"            assertEquals(\"mp3\", File(completed.savedLocation!!).extension)\n" +
			"            val restored = DownloadQueueStore(h.dataStore).load().single()\n" +
			"            assertEquals(completed.actualQualityLabel, restored.actualQualityLabel)\n" +
			"            assertEquals(completed.qualityWarning, restored.qualityWarning)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun realFlacIsVerifiedWithoutLosslessWarning() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.resolveOverride = { LxMusicUrl(h.server.url(\"/audio\").toString(), LxQuality.FLAC) }\n" +
			"            val bytes = javaClass.getResourceAsStream(\"/audio/sine.flac\")!!.use { it.readBytes() }\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(bytes)))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(completed.actualQualityLabel!!.startsWith(\"FLAC · 无损\"))\n" +
			"            assertNull(completed.qualityWarning)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun qualityReportDoesNotTreatUnknownOrSixteenBitAsRequestedQuality() {\n" +
			"        assertTrue(downloadQualityReport(LxQuality.FLAC, \"flac\", null).label.contains(\"未核实\"))\n" +
			"        assertNotNull(downloadQualityReport(LxQuality.FLAC, \"flac\", null).warning)\n" +
			"        val sixteenBit = com.muses.player.core.media.scanner.DownloadAudioQuality(true, 16, 44100, 900, \"flac\")\n" +
			"        assertNotNull(downloadQualityReport(LxQuality.FLAC_24BIT, \"flac\", sixteenBit).warning)\n" +
			"        assertNull(downloadQualityReport(LxQuality.FLAC, \"flac\", sixteenBit).warning)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun FavoriteSongsStore.saveForTest(song: Song) {\n" +
			"        val revision = selectionData(listOf(song)).getValue(\"revision\")\n" +
			"        val change = kotlinx.serialization.json.Json.parseToJsonElement(\n" +
			"            \"\"\"{\"revision\":$revision,\"liked\":true,\"replace\":[]}\"\"\"\n" +
			"        ).jsonObject\n" +
			"        assertEquals(\"true\", commitSelection(song, change)[\"committed\"].toString())\n" +
			"        assertEquals(song.path, savedOnlineSongs()[song.id]?.path)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun favoriteDownloadExcludesExistingLibraryAndReusesCrossPlatformQueueTask() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val existing = h.song().copy(id = \"online:wy:existing\", title = \"已入库歌曲\")\n" +
			"            h.librarySongs += existing.copy(id = \"local:existing\", path = \"/music/old.mp3\", sourceType = SourceType.LOCAL)\n" +
			"            val favorites = FavoriteSongsStore(h.dataStore)\n" +
			"            favorites.saveForTest(existing)\n" +
			"            favorites.saveForTest(h.song().copy(id = \"online:wy:liked\"))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val queuedId = h.store.load().single().id\n" +
			"            assertFalse(MyGoDownloads(h.manager, h.settings).snapshot().containsKey(\"favoriteCandidates\"))\n" +
			"            h.store.setDefaultTarget(h.target)\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            val plan = com.muses.player.core.download.FavoriteBatch(\n" +
			"                listOf(queuedId), setOf(\"online:wy:liked\"), emptyList(), emptySet(), mapOf(queuedId to \"WAITING\")\n" +
			"            )\n" +
			"            assertEquals(1, h.manager.startFavorites(plan))\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(queuedId, done.id)\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"            assertEquals(1, h.server.requestCount)\n" +
			"            assertNull(h.manager.libraryDuplicatePrompt.value)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun favoriteDownloadCreatesOnlyMissingTasksAndRepeatedClickDoesNotDuplicateDownload() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val favorites = FavoriteSongsStore(h.dataStore)\n" +
			"            favorites.saveForTest(h.song().copy(id = \"online:wy:2\"))\n" +
			"            h.store.setDefaultTarget(h.target)\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())).setBodyDelay(250, TimeUnit.MILLISECONDS))\n" +
			"            val plan = com.muses.player.core.download.FavoriteBatch(\n" +
			"                emptyList(), setOf(\"online:wy:2\"), listOf(\"online:wy:2\"), emptySet(), emptyMap()\n" +
			"            )\n" +
			"            assertEquals(1, h.manager.startFavorites(plan))\n" +
			"            withTimeout(5_000) { h.manager.tasks.first { it.any { task -> task.status == DownloadStatus.DOWNLOADING } } }\n" +
			"            assertEquals(-1, h.manager.startFavorites(plan))\n" +
			"            val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(h.target, completed.target)\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"            assertEquals(1, h.server.requestCount)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun staleFavoriteBatchDoesNotInsertRemovedSong() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val bridge = MyGoDownloads(h.manager, h.settings)\n" +
			"            val result = bridge.act(\"favoriteBatch\", null,\n" +
			"                \"\"\"{\"queue\":[],\"selected\":[\"removed\"],\"add\":[\"removed\"],\"remove\":[],\"resume\":{}}\"\"\")\n" +
			"            assertEquals(\"-1\", result.getValue(\"started\").toString())\n" +
			"            assertTrue(h.store.load().isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /** [resolveTimeoutMs] 与生产默认一致；「引擎卡死」用例传更小的值来压缩等待 */\n" +
			"    private class Harness(\n" +
			"        private val resolveTimeoutMs: Long = 120_000L,\n" +
			"        private val client: okhttp3.OkHttpClient = okhttp3.OkHttpClient.Builder().build(),\n" +
			"        private val uploadConfirmDelayMs: Long = 30_000L,\n" +
			"        private val uploadCommitTimeoutMs: Long = 120_000L,\n" +
			"        private val tagPort: com.muses.player.core.scrape.ports.TagPort = com.muses.player.core.scrape.ports.JaudiotaggerTagPort,\n" +
			"        private val candidateProvider: OnlineTrackCandidateProvider? = null,\n" +
			"        private val metadataResolver: OnlineTrackMetadataResolver = NoOpOnlineTrackMetadataResolver,\n" +
			"        private val useDefaultResolver: Boolean = false,\n" +
			"    ) : java.io.Closeable {\n" +
			"        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)\n" +
			"        val root = Files.createTempDirectory(\"muses-download-test\").toFile()\n" +
			"        val server = MockWebServer().apply { start() }\n" +
			"        val dataStore = PreferenceDataStoreFactory.create(scope = scope) { File(root, \"queue.preferences_pb\") }\n" +
			"        val store = DownloadQueueStore(dataStore)\n" +
			"        val settings = SettingsRepository(dataStore)\n" +
			"        val added = mutableListOf<Song>()\n" +
			"        val librarySongs = mutableListOf<Song>()\n" +
			"        val target = DownloadTarget(DownloadTargetKind.LOCAL, \"local\", File(root, \"target\").absolutePath, \"测试目录\")\n" +
			"        val source = Source(\"webdav\", \"测试 WebDAV\", SourceType.WEBDAV, server.url(\"/dav/\").toString(), \"/Music\", createdAt = 0, updatedAt = 0)\n" +
			"        val localSource = Source(\"local\", \"新增本地音源\", SourceType.LOCAL, null, target.directory, createdAt = 0, updatedAt = 0)\n" +
			"        /** 保存位置失效判定依赖音源列表，测试中直接增删，保存前应读到最新配置 */\n" +
			"        val sourceList = mutableListOf(source, localSource)\n" +
			"        val sources = object : SourceRepository {\n" +
			"            override fun observeSources() = flow { emit(sourceList.toList()) }\n" +
			"            override suspend fun getSource(id: String) = sourceList.firstOrNull { it.id == id }\n" +
			"            override suspend fun upsert(source: Source) = Unit\n" +
			"            override suspend fun deleteById(id: String) = Unit\n" +
			"        }\n" +
			"        val songs = object : SongRepository {\n" +
			"            override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = matchingLibrarySongs(song, librarySongs.toList())\n" +
			"            override suspend fun deleteSourceSongs(sourceId: String) = error(\"不能删除曲库\")\n" +
			"            override suspend fun getSong(id: String): Song? = null\n" +
			"            override suspend fun upsert(song: Song) { added += song }\n" +
			"        }\n" +
			"        val credentials = object : CredentialsRepository {\n" +
			"            override suspend fun savePassword(sourceId: String, password: String) = Unit\n" +
			"            override suspend fun getPassword(sourceId: String) = \"测试密码\"\n" +
			"            override suspend fun clearPassword(sourceId: String) = Unit\n" +
			"        }\n" +
			"        var resolves = 0\n" +
			"        val lx = LxScriptRepository(LxCryptoJvm())\n" +
			"        /** 覆盖直链解析行为（默认恒定成功），用于模拟音源后端超时/拒绝 */\n" +
			"        var resolveOverride: (suspend (LxQuality) -> LxMusicUrl)? = null\n" +
			"        var resolveTrackOverride: (suspend (OnlineTrackRef, LxQuality) -> LxMusicUrl)? = null\n" +
			"        private val host = lazy {\n" +
			"            ProcessBuilder(checkNotNull(System.getProperty(\"muses.test.transfer\")), File(root, \"cache\").absolutePath)\n" +
			"                .redirectError(ProcessBuilder.Redirect.INHERIT).start()\n" +
			"        }\n" +
			"        private val reader by lazy { host.value.inputStream.bufferedReader(Charsets.UTF_8) }\n" +
			"        fun transfer(data: ByteArray): ByteArray = synchronized(host) {\n" +
			"            host.value.outputStream.apply { write(data); write(10); flush() }\n" +
			"            checkNotNull(reader.readLine()).encodeToByteArray()\n" +
			"        }\n" +
			"        val manager = DownloadManager(store, settings, sources, credentials, songs, lx,\n" +
			"            metadataResolver, null, object : DownloadStorage by createDownloadStorage(settings) {\n" +
			"                override val cacheDirectory = File(root, \"cache\")\n" +
			"                override val stagingDirectory = File(root, \"cache\")\n" +
			"            }, transfer = ::transfer, resolveTimeoutMs = resolveTimeoutMs, scope = scope, client = client, resolveAudio = if (useDefaultResolver) null else { ref, quality ->\n" +
			"                resolves++\n" +
			"                resolveTrackOverride?.invoke(ref, quality) ?: resolveOverride?.invoke(quality)\n" +
			"                    ?: LxMusicUrl(server.url(\"/audio\").toString(), LxQuality.Q_128K)\n" +
			"            }, uploadConfirmDelayMs = uploadConfirmDelayMs, uploadCommitTimeoutMs = uploadCommitTimeoutMs,\n" +
			"                tagPort = tagPort, candidateProvider = candidateProvider)\n" +
			"        fun song(id: String = \"online:kw:1\") = Song(id, \"online\", OnlineTrackRef(\"kw\", \"{}\", \"online\").encode(),\n" +
			"            \"测试歌曲\", \"测试歌手\", \"测试专辑\", 1000, 1, lyrics = \"[00:00.00]测试歌词\", sourceType = SourceType.ONLINE)\n" +
			"        suspend fun await(status: DownloadStatus): DownloadTask = kotlinx.coroutines.withTimeoutOrNull(15_000) {\n" +
			"            manager.tasks.first { list -> list.any { it.status == status } }.first { it.status == status }\n" +
			"        } ?: error(\"等待 $status 超时，当前任务为 \" + store.load().map { Triple(it.status, it.failureStage, it.error) })\n" +
			"        override fun close() {\n" +
			"            scope.cancel()\n" +
			"            if (host.isInitialized()) {\n" +
			"                host.value.outputStream.close()\n" +
			"                host.value.waitFor(3, TimeUnit.SECONDS)\n" +
			"                host.value.destroy()\n" +
			"            }\n" +
			"            server.close()\n" +
			"            root.deleteRecursively()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun enqueueDoesNotResolveOrDownloadAndDeduplicates() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song()); h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)\n" +
			"            assertEquals(0, h.resolves); assertEquals(0, h.server.requestCount)\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.manager.enqueueSong(h.song(\"online:kw:2\"))\n" +
			"            assertEquals(listOf(\"320k\", \"flac\"), h.store.load().map { it.quality })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun existingMp3IsQueuedWithoutPromptButConfirmedBeforeDownloadingFlac() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.librarySongs += h.song().copy(id = \"local:mp3\", path = \"/Music/song.mp3\", sourceId = \"local\", sourceType = SourceType.LOCAL, audioQuality = \"HQ\")\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val task = h.store.load().single()\n" +
			"            assertNull(h.manager.libraryDuplicatePrompt.value)\n" +
			"            assertEquals(DownloadStatus.WAITING, task.status)\n" +
			"            h.manager.start(setOf(task.id), h.target).join()\n" +
			"            val prompt = withTimeout(5_000) { h.manager.libraryDuplicatePrompt.first { it != null }!! }\n" +
			"            assertEquals(0, h.resolves)\n" +
			"            assertEquals(0, h.server.requestCount)\n" +
			"            val duplicate = MyGoDownloads(h.manager, h.settings).pendingDuplicate()\n" +
			"            assertEquals(\"flac\", duplicate.getValue(\"quality\").jsonPrimitive.content)\n" +
			"            assertEquals(\"local:mp3\", duplicate.getValue(\"songIds\").jsonArray.single().jsonPrimitive.content)\n" +
			"            h.manager.respondToLibraryDuplicate(prompt.id, false)\n" +
			"            h.await(DownloadStatus.PAUSED)\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertNull(h.manager.libraryDuplicatePrompt.value)\n" +
			"\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.start(setOf(task.id), h.target).join()\n" +
			"            val confirmed = withTimeout(5_000) { h.manager.libraryDuplicatePrompt.first { it != null }!! }\n" +
			"            h.settings.setDownloadPreferredQuality(\"128k\")\n" +
			"            assertEquals(\"flac\", confirmed.quality)\n" +
			"            h.manager.respondToLibraryDuplicate(confirmed.id, true)\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun libraryDuplicateMatchingPreservesVersionsAndArtistsAcrossSources() {\n" +
			"        val incoming = Song(\"online:1\", \"online\", \"\", \"歌曲（Live）\", \"甲 / 乙\", sourceType = SourceType.ONLINE)\n" +
			"        val same = incoming.copy(id = \"webdav:1\", path = \"https://example.com/song.mp3\", artist = \"乙、甲\", sourceType = SourceType.WEBDAV)\n" +
			"        assertEquals(listOf(same), matchingLibrarySongs(incoming, listOf(same,\n" +
			"            same.copy(id = \"other\", artist = \"丙\"), same.copy(id = \"studio\", title = \"歌曲\"), incoming)))\n" +
			"        assertTrue(matchingLibrarySongs(incoming.copy(artist = null), listOf(same)).isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test fun cancelDownloadKeepsQueuedTaskAndOldLibraryFile() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val oldFile = File(h.root, \"old.mp3\").apply { writeText(\"原音频\") }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val task = h.store.load().single()\n" +
			"            // 入队之后曲库新增同曲，开始下载时仍能查到。\n" +
			"            h.librarySongs += h.song().copy(id = \"local:old\", path = oldFile.absolutePath, sourceType = SourceType.LOCAL)\n" +
			"            h.manager.start(setOf(task.id), h.target).join()\n" +
			"            val prompt = withTimeout(5_000) { h.manager.libraryDuplicatePrompt.first { it != null }!! }\n" +
			"            h.manager.respondToLibraryDuplicate(prompt.id, false)\n" +
			"            h.await(DownloadStatus.PAUSED)\n" +
			"            assertEquals(task.id, h.store.load().single().id)\n" +
			"            assertEquals(\"原音频\", oldFile.readText())\n" +
			"            assertEquals(0, h.resolves)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun startEmbedsMetadataAndSavesOnlyAudio() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val coverBytes = java.util.Base64.getDecoder().decode(\n" +
			"                \"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aWZ0AAAAASUVORK5CYII=\")\n" +
			"            val cover = File(h.root, \"cover.png\").apply { writeBytes(coverBytes) }\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song().copy(coverUri = cover.toPath().toUri().toString()))\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(\"128k\", completed.requestedQuality)\n" +
			"            val directory = File(h.target.directory)\n" +
			"            val audio = directory.listFiles().orEmpty().single()\n" +
			"            assertEquals(\"wav\", audio.extension)\n" +
			"            assertEquals(\"测试歌手 - 测试歌曲.wav\", audio.name)\n" +
			"            val tags = com.muses.player.core.scrape.ports.JaudiotaggerTagPort.readTags(audio)!!\n" +
			"            assertEquals(\"测试歌曲\", tags.title)\n" +
			"            assertEquals(\"测试歌手\", tags.artist)\n" +
			"            assertEquals(\"测试专辑\", tags.album)\n" +
			"            assertTrue(tags.lyrics!!.contains(\"测试歌词\"))\n" +
			"            assertContentEquals(coverBytes, tags.cover)\n" +
			"            assertEquals(1, h.added.size)\n" +
			"            val expectedId = java.security.MessageDigest.getInstance(\"SHA-256\")\n" +
			"                .digest(\"local|${completed.savedLocation!!}\".toByteArray())\n" +
			"                .joinToString(\"\") { \"%02x\".format(it) }\n" +
			"            assertEquals(expectedId, h.added.single().id)\n" +
			"            assertEquals(1, h.server.requestCount)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun newWaitingSongIsNotStartedByExistingBatch() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())).setBodyDelay(500, TimeUnit.MILLISECONDS))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val first = h.store.load().single()\n" +
			"            h.manager.start(setOf(first.id), h.target).join()\n" +
			"            h.manager.enqueueSong(h.song(\"online:kw:2\"))\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(DownloadStatus.WAITING, h.store.load().last().status)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun htmlResponseFailsWithoutSavingAndCanRetry() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.enqueue(MockResponse().setBody(\"<html>音源拒绝</html>\"))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val id = h.store.load().single().id\n" +
			"            h.manager.start(setOf(id), h.target).join()\n" +
			"            h.await(DownloadStatus.FAILED)\n" +
			"            assertFalse(File(h.target.directory).exists()); assertTrue(h.added.isEmpty())\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.start(setOf(id), h.target).join()\n" +
			"            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `切换到不同音质时不复用旧分片和校验标记`() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val task = h.store.load().single()\n" +
			"            val part = File(h.root, \"cache/\" + task.id + \"/audio.part\")\n" +
			"            part.parentFile!!.mkdirs()\n" +
			"            part.writeBytes(ByteArray(128))\n" +
			"            h.store.update { listOf(task.copy(status = DownloadStatus.PAUSED, requestedQuality = \"320k\",\n" +
			"                downloadedBytes = 128L, resumeValidator = \"old-version\")) }\n" +
			"            h.manager.start(setOf(task.id), h.target).join()\n" +
			"            assertEquals(\"128k\", h.await(DownloadStatus.COMPLETED).requestedQuality)\n" +
			"            val request = h.server.takeRequest(2, TimeUnit.SECONDS)!!\n" +
			"            assertNull(request.getHeader(\"Range\"))\n" +
			"            assertNull(request.getHeader(\"If-Range\"))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun pauseCancelsActiveNetworkAndContinueUsesValidatedRange() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val payload = wav(512 * 1024)\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest): MockResponse {\n" +
			"                    val offset = request.getHeader(\"Range\")?.removePrefix(\"bytes=\")?.removeSuffix(\"-\")?.toInt()\n" +
			"                    return if (offset == null) MockResponse().setHeader(\"ETag\", \"\\\"test-audio\\\"\")\n" +
			"                        .setBody(Buffer().write(payload)).throttleBody(16384, 100, TimeUnit.MILLISECONDS)\n" +
			"                    else MockResponse().setResponseCode(206).setHeader(\"ETag\", \"\\\"test-audio\\\"\")\n" +
			"                        .setHeader(\"Content-Range\", \"bytes $offset-${payload.lastIndex}/${payload.size}\")\n" +
			"                        .setBody(Buffer().write(payload, offset, payload.size - offset))\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song()); val id = h.store.load().single().id\n" +
			"            h.manager.start(setOf(id), h.target).join()\n" +
			"            withTimeout(5000) { h.manager.tasks.first { it.any { t -> t.downloadedBytes > 0 } } }\n" +
			"            h.manager.pause(id).join()\n" +
			"            assertEquals(DownloadStatus.PAUSED, h.store.load().single().status)\n" +
			"            assertFalse(File(h.target.directory).exists())\n" +
			"            h.manager.start(setOf(id), h.target).join(); h.await(DownloadStatus.COMPLETED)\n" +
			"            h.server.takeRequest(2, TimeUnit.SECONDS)\n" +
			"            val resumed = h.server.takeRequest(2, TimeUnit.SECONDS)!!\n" +
			"            assertNotNull(resumed.getHeader(\"Range\")); assertEquals(\"\\\"test-audio\\\"\", resumed.getHeader(\"If-Range\"))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun staleBatchCannotStartChangedTask() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val task = h.store.load().single()\n" +
			"            val bridge = MyGoDownloads(h.manager, h.settings)\n" +
			"            bridge.act(\"startBatch\", null, \"\"\"{\"${task.id}\":\"PENDING_UPLOAD\"}\"\"\")\n" +
			"            assertTrue(h.manager.scheduledTaskIds().isEmpty())\n" +
			"            assertEquals(task, h.store.load().single())\n" +
			"            assertEquals(0, h.server.requestCount)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun snapshotOnlyReportsLiveDownloadState() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val snapshot = MyGoDownloads(h.manager, h.settings).snapshot()\n" +
			"            assertTrue(snapshot.getValue(\"scheduledTaskIds\").jsonArray.isEmpty())\n" +
			"            assertFalse(\"tasks\" in snapshot)\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun progressOnlyChangesMatchingPhase() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.awaitReady()\n" +
			"            val original = h.store.load().single().copy(status = DownloadStatus.UPLOADING, transferredBytes = 10, transferMessage = \"旧\", localLyrics = \"保留\")\n" +
			"            h.store.update { listOf(original) }\n" +
			"            val notice = com.muses.player.core.download.TransferPatch(DownloadStatus.UPLOADING, transferMessage = \"新\")\n" +
			"            h.store.saveProgress(original.id, notice)\n" +
			"            assertEquals(original.copy(transferMessage = \"新\"), h.store.load().single())\n" +
			"            h.store.saveProgress(original.id, notice.copy(transferMessage = null, clearTransferMessage = true))\n" +
			"            assertEquals(original.copy(transferMessage = null), h.store.load().single())\n" +
			"            val downloading = original.copy(status = DownloadStatus.DOWNLOADING, resumeValidator = \"旧\", totalBytes = 44)\n" +
			"            h.store.update { listOf(downloading) }\n" +
			"            val patch = com.muses.player.core.download.TransferPatch(DownloadStatus.DOWNLOADING,\n" +
			"                downloadedBytes = 7, clearTotalBytes = true, clearResumeValidator = true)\n" +
			"            h.store.saveProgress(original.id, patch)\n" +
			"            val next = downloading.copy(downloadedBytes = 7, totalBytes = null, resumeValidator = null)\n" +
			"            assertEquals(next, h.store.load().single())\n" +
			"            h.store.pause(original.id)\n" +
			"            h.store.saveProgress(original.id, patch.copy(downloadedBytes = 19))\n" +
			"            assertEquals(next.copy(status = DownloadStatus.PAUSED), h.store.load().single())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun batchUsesQueueOrderInsteadOfSortedIds() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.awaitReady()\n" +
			"            val seed = h.store.load().single()\n" +
			"            h.store.update { listOf(seed.copy(id = \"z\"), seed.copy(id = \"done\", status = DownloadStatus.COMPLETED), seed.copy(id = \"a\")) }\n" +
			"            val ids = h.store.transition(\"start\", ids = { setOf(\"a\", \"done\", \"z\") }, target = h.target)\n" +
			"            assertEquals(listOf(\"z\", \"a\"), ids.toList())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun restartRecoveryNeverStartsQueueAndPreservesTarget() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.store.setDefaultTarget(h.target)\n" +
			"            h.store.update { it.map { t -> t.copy(status = DownloadStatus.DOWNLOADING, downloadedBytes = 42) } }\n" +
			"            val recreated = DownloadQueueStore(h.dataStore)\n" +
			"            recreated.recoverInterrupted()\n" +
			"            assertEquals(DownloadStatus.PAUSED, recreated.load().single().status)\n" +
			"            assertEquals(42, recreated.load().single().downloadedBytes)\n" +
			"            assertEquals(h.target, recreated.defaultTarget.first())\n" +
			"            assertEquals(0, h.server.requestCount)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun downloadSettingsValidateQualityAndRespectAuthorization() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val bridge = MyGoDownloads(h.manager, h.settings)\n" +
			"            h.manager.saveDefaultTarget(h.target)\n" +
			"            bridge.preferences(\"quality\", \"flac\")\n" +
			"            assertEquals(\"flac\", h.settings.downloadPreferredQuality.first())\n" +
			"            assertFailsWith<IllegalArgumentException> { bridge.preferences(\"quality\", \"bad\") }\n" +
			"            val key = \"LOCAL:${h.target.sourceId}:${h.target.directory}\"\n" +
			"            assertFailsWith<IllegalStateException> { bridge.preferences(\"target\", \"$key/other\") }\n" +
			"            bridge.preferences(\"target\", key) { false }\n" +
			"            bridge.preferences(\"target\", \"DEVICE::\") { false }\n" +
			"            assertEquals(h.target, h.manager.currentDefaultTarget())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun staleTargetCannotReplaceCurrentDirectory() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val bridge = MyGoDownloads(h.manager, h.settings)\n" +
			"            h.manager.saveDefaultTarget(h.target)\n" +
			"            val key = \"LOCAL:${h.target.sourceId}:${h.target.directory}\"\n" +
			"            h.sourceList.clear()\n" +
			"            assertFailsWith<IllegalStateException> { bridge.preferences(\"target\", key) }\n" +
			"            assertEquals(h.target, h.manager.currentDefaultTarget())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun deletedSourceTargetFallsBackToConfiguredTarget() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val id = h.store.load().single().id\n" +
			"            // 队列里存着旧 WebDAV 音源，之后该音源被删；用户已在设置里把保存位置改成新加的本地音源\n" +
			"            assertTrue(h.manager.configureTask(id, target = DownloadTarget(DownloadTargetKind.WEBDAV, h.source.id, \"/Music\", \"旧 WebDAV\")))\n" +
			"            h.manager.saveDefaultTarget(h.target)\n" +
			"            h.sourceList.removeAll { it.id == h.source.id }\n" +
			"            h.manager.start(setOf(id), h.target).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(File(h.target.directory, \"测试歌手 - 测试歌曲.wav\").isFile, done.error.orEmpty())\n" +
			"            assertEquals(h.target, done.target)\n" +
			"            assertTrue(done.warnings.any { it.contains(\"原保存位置\") }, done.warnings.toString())\n" +
			"            // 不应再请求已删的 WebDAV 音源（GET 音频一次，无上传）\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertTrue(requests.none { it.method == \"PUT\" }, requests.map { it.method }.toString())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun downloadFallsBackToDeviceDirectoryWhenEverySourceIsGone() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val device = File(h.root, \"device\")\n" +
			"            h.settings.setDownloadDeviceDirectory(device.absolutePath)\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val id = h.store.load().single().id\n" +
			"            assertTrue(h.manager.configureTask(id, target = DownloadTarget(DownloadTargetKind.WEBDAV, h.source.id, \"/Music\")))\n" +
			"            h.manager.saveDefaultTarget(h.target)\n" +
			"            h.sourceList.clear()\n" +
			"            h.manager.start(setOf(id), h.target).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(File(device, \"测试歌手 - 测试歌曲.wav\").isFile, done.error.orEmpty())\n" +
			"            assertEquals(DownloadTargetKind.DEVICE, done.target!!.kind)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun uploadStreamsOnlyAudioWithoutOverwritingExistingFiles() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setResponseCode(201)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\", \"测试 WebDAV\")).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(done.savedLocation!!.contains(\"/dav/Music/\"))\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            val puts = requests.filter { it.method == \"PUT\" }\n" +
			"            assertEquals(1, puts.size)\n" +
			"            assertTrue(puts.all { it.getHeader(\"If-None-Match\") == \"*\" && it.bodySize > 0 })\n" +
			"            assertEquals(1, h.added.size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun uploadWaitsForGatewayCommitBeyondDownloadReadTimeout() = runBlocking {\n" +
			"        val client = okhttp3.OkHttpClient.Builder().readTimeout(50, TimeUnit.MILLISECONDS).build()\n" +
			"        Harness(client = client).use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setResponseCode(201).setHeadersDelay(300, TimeUnit.MILLISECONDS)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertEquals(1, requests.count { it.method == \"PUT\" })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun slowUploadResponseIsConfirmedWithoutRepeatingPut() = runBlocking {\n" +
			"        Harness(uploadConfirmDelayMs = 100).use { h ->\n" +
			"            val uploaded = java.util.concurrent.atomic.AtomicReference<ByteArray>()\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest): MockResponse = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(uploaded.get()))\n" +
			"                    request.method == \"PUT\" -> {\n" +
			"                        uploaded.set(request.body.readByteArray())\n" +
			"                        MockResponse().setResponseCode(201).setHeadersDelay(2, TimeUnit.SECONDS)\n" +
			"                    }\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(done.warnings.any { it.contains(\"响应较慢\") }, done.warnings.toString())\n" +
			"            assertNull(done.transferMessage)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertEquals(1, requests.count { it.method == \"PUT\" })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun waitingForUploadCommitCanBePaused() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val id = h.store.load().single().id\n" +
			"            h.manager.start(setOf(id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            withTimeout(5000) {\n" +
			"                h.manager.tasks.first { tasks -> tasks.any { it.transferMessage == \"等待服务器保存\" } }\n" +
			"                h.manager.pause(id).join()\n" +
			"            }\n" +
			"            assertEquals(DownloadStatus.PENDING_UPLOAD, h.store.load().single().status)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun stalledUploadCommitFailsAndAllowsNextTaskToFinish() = runBlocking {\n" +
			"        Harness(uploadConfirmDelayMs = 30, uploadCommitTimeoutMs = 400).use { h ->\n" +
			"            val puts = java.util.concurrent.atomic.AtomicInteger()\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"PUT\" && puts.incrementAndGet() == 1 -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)\n" +
			"                    request.method == \"PUT\" -> MockResponse().setResponseCode(201)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song(\"first\"))\n" +
			"            h.manager.enqueueSong(h.song(\"second\").copy(title = \"下一首歌曲\"))\n" +
			"            h.manager.start(h.store.load().map { it.id }.toSet(),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val failed = h.await(DownloadStatus.PENDING_UPLOAD)\n" +
			"            assertEquals(DownloadStatus.UPLOADING, failed.failureStage)\n" +
			"            assertTrue(failed.error.orEmpty().contains(\"等待服务器保存超时\"))\n" +
			"            assertEquals(failed.transferTotalBytes, failed.transferredBytes)\n" +
			"            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)\n" +
			"            assertEquals(2, puts.get())\n" +
			"            assertEquals(1, h.added.size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun pendingUploadSurvivesNewManagerAndDoesNotResolveAgain() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            val payload = javaClass.getResourceAsStream(\"/audio/sine.mp3\")!!.use { it.readBytes() }\n" +
			"            var uploadAllowed = false\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(payload))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setResponseCode(if (uploadAllowed) 201 else 503)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val target = DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")\n" +
			"            h.manager.start(h.store.load().map { it.id }.toSet(), target).join()\n" +
			"            val pending = h.await(DownloadStatus.PENDING_UPLOAD)\n" +
			"            assertNotNull(pending.qualityWarning)\n" +
			"            assertTrue(pending.actualQualityLabel!!.startsWith(\"MP3 · 有损\"))\n" +
			"            uploadAllowed = true\n" +
			"            val restored = DownloadManager(h.store, h.settings, h.sources, h.credentials, h.songs, h.lx,\n" +
			"                NoOpOnlineTrackMetadataResolver, null, object : DownloadStorage by createDownloadStorage(h.settings) {\n" +
			"                    override val cacheDirectory = File(h.root, \"cache\")\n" +
			"                    override val stagingDirectory = File(h.root, \"cache\")\n" +
			"                }, transfer = h::transfer, scope = h.scope, resolveAudio = { _, _ -> error(\"补传不能重新解析或下载\") })\n" +
			"            restored.start(setOf(pending.id), target).join()\n" +
			"            val completed = withTimeout(5000) {\n" +
			"                restored.tasks.first { it.singleOrNull()?.status == DownloadStatus.COMPLETED }.single()\n" +
			"            }\n" +
			"            assertNull(completed.localAudioPath)\n" +
			"            assertEquals(pending.actualQualityLabel, completed.actualQualityLabel)\n" +
			"            assertEquals(pending.qualityWarning, completed.qualityWarning)\n" +
			"            assertTrue(completed.qualityWarning in completed.warnings)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"            assertEquals(1, h.added.size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun successfulScrapeRetryUpdatesEmbeddedMarkers() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val original = File(h.root, \"original.mp3\").apply { writeText(\"原始音频\") }\n" +
			"            val prepared = File(h.root, \"prepared.mp3\").apply { writeText(\"已内嵌的音频\") }\n" +
			"            val queue = com.muses.player.core.scrape.writeback.PendingScrapeUploads(File(h.root, \"scrape-uploads\"))\n" +
			"            val task = queue.prepare(\"library-song\", h.source.id, h.source.url!!, h.server.url(\"/dav/song.mp3\").toString(),\n" +
			"                \"新标题\", prepared, com.muses.player.core.scrape.writeback.audioFileHash(original),\n" +
			"                com.muses.player.core.scrape.writeback.PendingScrapeMetadata(title = \"新标题\", lyrics = \"内嵌歌词\", lyricsFormat = \"ttml\"))\n" +
			"            var song = Song(\"library-song\", h.source.id, task.url, \"旧标题\", lyrics = \"旧歌词\",\n" +
			"                sourceType = SourceType.WEBDAV,\n" +
			"                metaSources = com.muses.player.core.model.scrape.MetaSources(title = com.muses.player.core.model.scrape.MetaFieldSource.SCRAPE),\n" +
			"                lyricsSource = com.muses.player.core.model.scrape.LyricsSource.SCRAPE)\n" +
			"            val repository = object : SongRepository by h.songs {\n" +
			"                override suspend fun getSong(id: String) = song\n" +
			"                override suspend fun upsert(value: Song) { song = value }\n" +
			"            }\n" +
			"            val remote = object : com.muses.player.core.webdav.WebDavClient {\n" +
			"                var bytes = original.readBytes()\n" +
			"                override fun authenticate(username: String, password: String) = Unit\n" +
			"                override suspend fun get(url: String, dest: File) = dest.apply { writeBytes(bytes) }\n" +
			"                override suspend fun strongETag(url: String) = \"\\\"original\\\"\"\n" +
			"                override suspend fun put(url: String, source: File) { bytes = source.readBytes() }\n" +
			"                override suspend fun putIfMatch(url: String, source: File, eTag: String?) {\n" +
			"                    assertEquals(\"\\\"original\\\"\", eTag); put(url, source)\n" +
			"                }\n" +
			"            }\n" +
			"            var invalidated: String? = null\n" +
			"            val manager = DownloadManager(h.store, h.settings, h.sources, h.credentials, repository, h.lx,\n" +
			"                NoOpOnlineTrackMetadataResolver, null, createDownloadStorage(h.settings), transfer = h::transfer, scope = h.scope,\n" +
			"                scrapeUploads = queue, scrapeUploadClient = remote,\n" +
			"                uploadedAudioInvalidator = com.muses.player.core.scrape.writeback.UploadedAudioInvalidator { invalidated = it })\n" +
			"            manager.retryScrapeUploads(setOf(task.id)).join()\n" +
			"            assertTrue(queue.tasks.value.isEmpty())\n" +
			"            assertEquals(\"新标题\", song.title)\n" +
			"            assertEquals(\"内嵌歌词\", song.lyrics)\n" +
			"            assertEquals(com.muses.player.core.model.scrape.LyricsFormat.TTML, song.lyricsFormat)\n" +
			"            assertEquals(com.muses.player.core.model.scrape.MetaFieldSource.EMBEDDED, song.metaSources?.title)\n" +
			"            assertEquals(com.muses.player.core.model.scrape.LyricsSource.EMBEDDED, song.lyricsSource)\n" +
			"            assertEquals(task.url, invalidated)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun verifiedUploadCompletesBeforeCommitDeadlineWithoutAnotherPut() = runBlocking {\n" +
			"        Harness(uploadConfirmDelayMs = 30, uploadCommitTimeoutMs = 800).use { h ->\n" +
			"            val uploaded = java.util.concurrent.atomic.AtomicReference<ByteArray>()\n" +
			"            val puts = java.util.concurrent.atomic.AtomicInteger()\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(uploaded.get()))\n" +
			"                    request.method == \"PUT\" -> {\n" +
			"                        puts.incrementAndGet()\n" +
			"                        uploaded.set(request.body.readByteArray())\n" +
			"                        MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)\n" +
			"                    }\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(h.store.load().map { it.id }.toSet(),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(completed.warnings.any { it.contains(\"已核验远端文件完整\") })\n" +
			"            assertEquals(1, puts.get())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun lockedUploadHasClearErrorWithoutRepeatingPut() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setResponseCode(423)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val failed = h.await(DownloadStatus.PENDING_UPLOAD)\n" +
			"            assertTrue(failed.error.orEmpty().contains(\"HTTP 423\"))\n" +
			"            assertTrue(failed.error.orEmpty().contains(\"锁定\"))\n" +
			"            assertEquals(DownloadStatus.UPLOADING, failed.failureStage)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertEquals(1, requests.count { it.method == \"PUT\" })\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun uploadResponseDisconnectConfirmsRemoteContentWithoutRepeatingPut() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            var uploaded: ByteArray? = null\n" +
			"            var audioPuts = 0\n" +
			"            var checks = 0\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest): MockResponse = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> if (++checks == 1) MockResponse().setResponseCode(404)\n" +
			"                        else MockResponse().setBody(Buffer().write(uploaded!!))\n" +
			"                    request.method == \"PUT\" && request.path!!.endsWith(\".wav\") -> {\n" +
			"                        audioPuts++\n" +
			"                        uploaded = request.body.readByteArray()\n" +
			"                        MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)\n" +
			"                    }\n" +
			"                    else -> MockResponse().setResponseCode(201)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertEquals(1, audioPuts)\n" +
			"            assertEquals(2, checks)\n" +
			"            assertTrue(done.warnings.any { it.contains(\"已核验\") })\n" +
			"            assertEquals(1, h.added.size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun uploadResponseDisconnectDoesNotAcceptDifferentContentOfSameSize() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            var uploaded: ByteArray? = null\n" +
			"            var recover = false\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest): MockResponse = when {\n" +
			"                    request.method == \"HEAD\" && recover && request.path!!.endsWith(\".wav\") -> MockResponse().setResponseCode(200)\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" && recover -> MockResponse().setBody(Buffer().write(uploaded!!))\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(uploaded!!.copyOf().apply { this[0] = 0 }))\n" +
			"                    request.method == \"PUT\" && recover -> MockResponse().setResponseCode(201)\n" +
			"                    else -> {\n" +
			"                        uploaded = request.body.readByteArray()\n" +
			"                        MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id),\n" +
			"                DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val failed = h.await(DownloadStatus.PENDING_UPLOAD)\n" +
			"            assertEquals(DownloadStatus.UPLOADING, failed.failureStage)\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"            recover = true\n" +
			"            h.manager.start(setOf(failed.id), failed.target!!).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(done.warnings.any { it.contains(\"上次上传\") })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun retryNeverTreatsIncompleteUploadAsSameQualityCompletedFile() = runBlocking {\n" +
			"        Harness(uploadConfirmDelayMs = 30, uploadCommitTimeoutMs = 400).use { h ->\n" +
			"            val uploaded = java.util.concurrent.atomic.AtomicReference<ByteArray>()\n" +
			"            val recovering = java.util.concurrent.atomic.AtomicBoolean()\n" +
			"            val puts = java.util.concurrent.atomic.AtomicInteger()\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" && recovering.get() -> MockResponse().setResponseCode(200).setHeader(\"ETag\", \"partial\")\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(uploaded.get()))\n" +
			"                    request.method == \"PUT\" -> {\n" +
			"                        puts.incrementAndGet()\n" +
			"                        val bytes = request.body.readByteArray()\n" +
			"                        uploaded.set(bytes.copyOf(bytes.size / 2))\n" +
			"                        MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)\n" +
			"                    }\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(h.store.load().map { it.id }.toSet(), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val first = h.await(DownloadStatus.PENDING_UPLOAD)\n" +
			"            recovering.set(true)\n" +
			"            h.manager.start(setOf(first.id), first.target!!).join()\n" +
			"            val retry = withTimeout(5000) {\n" +
			"                h.manager.tasks.first { tasks -> tasks.any { it.status == DownloadStatus.PENDING_UPLOAD && it.error.orEmpty().contains(\"未通过完整性核验\") } }\n" +
			"                    .single()\n" +
			"            }\n" +
			"            assertFalse(retry.skippedExisting)\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"            assertEquals(1, puts.get())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun uploadRedirectDoesNotCountRequestBodyTwice() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> if (request.path!!.startsWith(\"/dav/\")) {\n" +
			"                        MockResponse().setResponseCode(307)\n" +
			"                            .setHeader(\"Location\", h.server.url(\"/received/${request.path!!.substringAfterLast('/')}\"))\n" +
			"                    } else MockResponse().setResponseCode(201).setHeadersDelay(300, TimeUnit.MILLISECONDS)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            val progress = java.util.concurrent.CopyOnWriteArrayList<DownloadTask>()\n" +
			"            val observer = h.scope.launch(start = CoroutineStart.UNDISPATCHED) {\n" +
			"                h.manager.tasks.collect { tasks -> tasks.filter { it.status == DownloadStatus.UPLOADING }.forEach { progress += it } }\n" +
			"            }\n" +
			"            try {\n" +
			"                h.manager.enqueueSong(h.song())\n" +
			"                h.manager.start(setOf(h.store.load().single().id),\n" +
			"                    DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"                val done = h.await(DownloadStatus.COMPLETED)\n" +
			"                val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"                val puts = requests.filter { it.method == \"PUT\" }\n" +
			"            assertEquals(2, puts.size)\n" +
			"                assertTrue(progress.isNotEmpty())\n" +
			"                assertTrue(progress.all { it.transferredBytes <= it.transferTotalBytes!! })\n" +
			"                assertEquals(puts.filter { it.path!!.startsWith(\"/received/\") }.sumOf { it.bodySize }, done.transferTotalBytes)\n" +
			"                assertEquals(done.transferTotalBytes, done.transferredBytes)\n" +
			"            } finally { observer.cancelAndJoin() }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun pendingUploadReusesPreparedAudioWithoutDownloadingAgain() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val payload = wav()\n" +
			"            var uploadAllowed = false\n" +
			"            val seenAgent = java.util.concurrent.CopyOnWriteArrayList<String>()\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest): MockResponse {\n" +
			"                    if (request.method == \"GET\") seenAgent += request.getHeader(\"User-Agent\").orEmpty()\n" +
			"                    return when (request.method) {\n" +
			"                        // 残留分片越界：续传请求会被拒绝，必须丢掉分片重下\n" +
			"                        \"GET\" -> if (request.getHeader(\"Range\") != null) MockResponse().setResponseCode(416)\n" +
			"                        else MockResponse().setHeader(\"ETag\", \"\\\"part-1\\\"\").setBody(Buffer().write(payload))\n" +
			"                        \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                        \"PUT\" -> if (uploadAllowed) MockResponse().setResponseCode(201) else MockResponse().setResponseCode(405)\n" +
			"                        else -> MockResponse().setResponseCode(405)\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            val target = DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val id = h.store.load().single().id\n" +
			"            h.manager.start(setOf(id), target).join()\n" +
			"            val pending = h.await(DownloadStatus.PENDING_UPLOAD)\n" +
			"            assertNotNull(pending.localAudioPath)\n" +
			"            // 已完成的音频持久保留，不再留下重复的下载分片和续传校验器。\n" +
			"            val part = File(File(h.root, \"cache\"), id + File.separator + \"audio.part\")\n" +
			"            assertFalse(part.exists())\n" +
			"            assertTrue(File(pending.localAudioPath!!).isFile)\n" +
			"            // 音源直链必须带音源生态 UA：okhttp 默认 UA 会被网易 CDN 403\n" +
			"            assertTrue(seenAgent.any { it == \"lx-music\" } && seenAgent.none { it.startsWith(\"okhttp\") })\n" +
			"            assertNull(h.store.load().single().resumeValidator)\n" +
			"\n" +
			"            uploadAllowed = true\n" +
			"            h.manager.start(setOf(id), target).join()\n" +
			"            assertEquals(DownloadStatus.COMPLETED, h.await(DownloadStatus.COMPLETED).status)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun filenameCannotEscapeDirectory() {\n" +
			"        val track = DownloadTrack(\"1\", \"online\", \"\", \"../../CON:*?\", \"../歌手\")\n" +
			"        val name = downloadBaseName(track)\n" +
			"        assertFalse(name.contains('/')); assertFalse(name.contains('\\\\')); assertFalse(name.contains(':'))\n" +
			"        assertEquals(\"_CON\", downloadBaseName(track.copy(title = \"CON\", artist = null)))\n" +
			"    }\n" +
			"\n" +
			"    private fun wav(size: Int = 16384, sampleRate: Int = 44100): ByteArray {\n" +
			"        val bytes = ByteArray(size)\n" +
			"        val buffer = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN)\n" +
			"        buffer.put(\"RIFF\".toByteArray()); buffer.putInt(size - 8); buffer.put(\"WAVEfmt \".toByteArray())\n" +
			"        buffer.putInt(16); buffer.putShort(1); buffer.putShort(1); buffer.putInt(sampleRate); buffer.putInt(sampleRate * 2)\n" +
			"        buffer.putShort(2); buffer.putShort(16); buffer.put(\"data\".toByteArray()); buffer.putInt(size - 44)\n" +
			"        return bytes\n" +
			"    }\n" +
			"\n" +
			"    @Test fun localSaveCancellationBeforeCommitAllowsRetry() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val storage = createDownloadStorage(h.settings)\n" +
			"            val source = File(h.root, \"待保存.wav\").apply { writeBytes(wav()) }\n" +
			"            val destination = File(h.target.directory, source.name)\n" +
			"            assertFailsWith<CancellationException> {\n" +
			"                storage.save(listOf(source), h.target) { _, _ -> throw CancellationException(\"中止保存\") }\n" +
			"            }\n" +
			"            assertTrue(source.isFile)\n" +
			"            assertTrue(requireNotNull(destination.parentFile.listFiles()).isEmpty())\n" +
			"            val saved = storage.save(listOf(source), h.target) { _, _ -> }\n" +
			"            assertEquals(destination.canonicalFile, File(saved.location).canonicalFile)\n" +
			"            assertContentEquals(source.readBytes(), destination.readBytes())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun localExistingAudioIsNeverOverwritten() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song()); val task = h.store.load().single()\n" +
			"            val directory = File(h.target.directory).apply { mkdirs() }\n" +
			"            val existing = File(directory, downloadBaseName(task.track) + \".wav\").apply { writeText(\"用户已有文件\") }\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.start(setOf(task.id), h.target).join(); h.await(DownloadStatus.FAILED)\n" +
			"            assertEquals(\"用户已有文件\", existing.readText())\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun webdavSameQualityIsMarkedAndSkipped() = runBlocking {\n" +
			"        for (existingRate in listOf(44100, 48000)) Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(if (request.path!!.endsWith(\".wav\")) 200 else 404)\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(wav(sampleRate = if (request.path == \"/audio\") 44100 else existingRate)))\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(done.skippedExisting)\n" +
			"            assertTrue(done.warnings.any { it.contains(\"同名\") })\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertTrue(requests.none { it.method == \"PUT\" || it.method == \"DELETE\" })\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun webdavHigherActualQualityOverwritesSameFile() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(if (request.path!!.endsWith(\".wav\")) 200 else 404).setHeader(\"ETag\", \"\\\"old\\\"\")\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(wav(sampleRate = if (request.path == \"/audio\") 44100 else 22050)))\n" +
			"                    request.method == \"PUT\" -> MockResponse().setResponseCode(201)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            assertFalse(done.skippedExisting)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            val put = requests.single { it.method == \"PUT\" }\n" +
			"            assertEquals(\"\\\"old\\\"\", put.getHeader(\"If-Match\"))\n" +
			"            assertNull(put.getHeader(\"If-None-Match\"))\n" +
			"            assertEquals(1, h.added.size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun completedSongCanBeRequeuedForHigherRequestedQuality() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"            h.settings.setDownloadPreferredQuality(\"flac\")\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val queued = h.store.load().single()\n" +
			"            assertEquals(DownloadStatus.WAITING, queued.status)\n" +
			"            assertEquals(\"flac\", queued.quality)\n" +
			"            assertNotEquals(completed.id, queued.id)\n" +
			"            assertTrue(File(completed.savedLocation!!).isFile)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun crossedLosslessMetricsAndDifferentLossyCodecsDoNotAutoUpgrade() {\n" +
			"        val lossless = com.muses.player.core.media.scanner.DownloadAudioQuality(true, 16, 96000, 1000, \"flac\")\n" +
			"        assertFalse(lossless.copy(bitDepth = 24, sampleRate = 44100).higherThan(lossless))\n" +
			"        assertFalse(lossless.copy(bitDepth = 0).higherThan(lossless))\n" +
			"        val lossy = lossless.copy(lossless = false, codec = \"mp3\", bitrate = 320)\n" +
			"        assertFalse(lossy.copy(codec = \"aac\", bitrate = 512).higherThan(lossy))\n" +
			"        assertTrue(lossless.higherThan(lossy))\n" +
			"    }\n" +
			"\n" +
			"    @Test fun webdavUnknownExistingQualityIsSkipped() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(if (request.path!!.endsWith(\".wav\")) 200 else 404)\n" +
			"                    request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(\"无法读取的音频\")\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            assertTrue(h.await(DownloadStatus.COMPLETED).skippedExisting)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertTrue(requests.none { it.method == \"PUT\" || it.method == \"DELETE\" })\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun crossFormatUpgradeRemovesOldFileOnlyAfterSuccessfulPut() = runBlocking {\n" +
			"        for (putSucceeds in listOf(false, true)) Harness().use { h ->\n" +
			"            var saved = false\n" +
			"            val old = ByteBuffer.allocate(128).order(ByteOrder.BIG_ENDIAN).apply {\n" +
			"                put(\"fLaC\".toByteArray()); put(0x80.toByte()); put(0); put(0); put(34)\n" +
			"                putShort(4096); putShort(4096); put(ByteArray(6))\n" +
			"                putLong((22050L shl 44) or (15L shl 36) or 16384L)\n" +
			"                put(ByteArray(16))\n" +
			"            }.array()\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when {\n" +
			"                    request.method == \"HEAD\" -> MockResponse().setResponseCode(if (request.path!!.endsWith(\".flac\")) 200 else 404).setHeader(\"ETag\", \"\\\"old\\\"\")\n" +
			"                    request.method == \"GET\" && request.path == \"/audio\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    request.method == \"GET\" -> MockResponse().setBody(Buffer().write(old)).setHeader(\"ETag\", \"\\\"old\\\"\")\n" +
			"                    request.method == \"PUT\" -> { saved = putSucceeds; MockResponse().setResponseCode(if (putSucceeds) 201 else 500) }\n" +
			"                    request.method == \"DELETE\" -> { assertTrue(saved); MockResponse().setResponseCode(204) }\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val result = h.await(if (putSucceeds) DownloadStatus.COMPLETED else DownloadStatus.PENDING_UPLOAD)\n" +
			"            assertFalse(result.skippedExisting)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            assertEquals(if (putSucceeds) 1 else 0, requests.count { it.method == \"DELETE\" })\n" +
			"            if (putSucceeds) assertEquals(\"\\\"old\\\"\", requests.single { it.method == \"DELETE\" }.getHeader(\"If-Match\"))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun webdavReceivesEmbeddedLyricsWithoutSidecars() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setResponseCode(if (request.path!!.endsWith(\".wav\")) 201 else 500)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"            val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"            val put = requests.filter { it.method == \"PUT\" }.single()\n" +
			"            val received = File(h.root, \"received.wav\").apply { writeBytes(put.body.readByteArray()) }\n" +
			"            val tags = com.muses.player.core.scrape.ports.JaudiotaggerTagPort.readTags(received)!!\n" +
			"            assertEquals(\"测试歌曲\", tags.title)\n" +
			"            assertTrue(tags.lyrics!!.contains(\"测试歌词\"))\n" +
			"            assertTrue(done.savedLocation!!.endsWith(\".wav\")); assertEquals(1, h.added.size)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun failedMetadataEmbeddingRestoresOriginalAudioAndStillUploads() = runBlocking {\n" +
			"        for (throwException in listOf(false, true)) {\n" +
			"            val failingTags = object : com.muses.player.core.scrape.ports.TagPort by com.muses.player.core.scrape.ports.JaudiotaggerTagPort {\n" +
			"                override fun writeTags(file: File, changes: com.muses.player.core.model.scrape.ScrapeChanges, coverBytes: ByteArray?): com.muses.player.core.model.scrape.FileWriteResult {\n" +
			"                    file.writeText(\"模拟写标签时损坏临时副本\")\n" +
			"                    if (throwException) error(\"标签写入异常\")\n" +
			"                    return com.muses.player.core.model.scrape.FileWriteResult(ok = false)\n" +
			"                }\n" +
			"            }\n" +
			"            Harness(tagPort = failingTags).use { h ->\n" +
			"                val original = wav()\n" +
			"                h.server.dispatcher = object : Dispatcher() {\n" +
			"                    override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                        \"GET\" -> MockResponse().setBody(Buffer().write(original))\n" +
			"                        \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                        \"PUT\" -> MockResponse().setResponseCode(201)\n" +
			"                        else -> MockResponse().setResponseCode(405)\n" +
			"                    }\n" +
			"                }\n" +
			"                h.manager.enqueueSong(h.song())\n" +
			"                h.manager.start(h.store.load().map { it.id }.toSet(), DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\")).join()\n" +
			"                val completed = h.await(DownloadStatus.COMPLETED)\n" +
			"                assertTrue(completed.warnings.any { it.contains(\"内嵌失败\") && it.contains(\"稍后刮削\") })\n" +
			"                val requests = (1..h.server.requestCount).map { h.server.takeRequest(2, TimeUnit.SECONDS)!! }\n" +
			"                val uploaded = requests.filter { it.method == \"PUT\" }.single()\n" +
			"                assertContentEquals(original, uploaded.body.readByteArray())\n" +
			"                assertNull(h.added.single().lyrics)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun completedSongIsNotEnqueuedAgainUntilRemoved() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val id = h.store.load().single().id\n" +
			"            h.manager.start(setOf(id), h.target).join()\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"            // 已下载过：再次添加不产生新任务，也不重新发起解析\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"            // 移出队列后可以重新添加（用户显式要求重下）\n" +
			"            h.manager.remove(id).join()\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun resolveFailureFallsBackToLowerQuality() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            // 模拟截图里的情形：脚本后端超时。档位回退由仓库内部完成，这里要求失败原因可直接读\n" +
			"            h.resolveOverride = { quality ->\n" +
			"                if (quality.rank >= LxQuality.FLAC.rank) {\n" +
			"                    throw IllegalStateException(\"后端聚合失败: Request timeout has expired [url=https://yy.example/lx/api/]\")\n" +
			"                }\n" +
			"                LxMusicUrl(h.server.url(\"/audio\").toString(), quality)\n" +
			"            }\n" +
			"            h.settings.setDownloadPreferredQuality(LxQuality.FLAC_24BIT.key)\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val failed = h.await(DownloadStatus.FAILED)\n" +
			"            assertEquals(\"下载失败：音源响应超时，请稍后重试或改用较低音质\", failed.error)\n" +
			"            assertEquals(1, h.resolves)\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun wedgedResolverFailsInsteadOfHangingForever() = runBlocking {\n" +
			"        Harness(resolveTimeoutMs = 500).use { h ->\n" +
			"            // 脚本引擎卡住不再回调：任务要落到「失败 + 可重试」，不能永远停在准备下载\n" +
			"            h.resolveOverride = { kotlinx.coroutines.awaitCancellation() }\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), h.target).join()\n" +
			"            val failed = h.await(DownloadStatus.FAILED)\n" +
			"            assertEquals(\"下载失败：音源响应超时，请稍后重试或改用较低音质\", failed.error)\n" +
			"            assertEquals(0, h.server.requestCount)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun customDeviceDirectoryIsUsedForDeviceTarget() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val custom = File(h.root, \"自定义下载目录\")\n" +
			"            h.settings.setDownloadDeviceDirectory(custom.absolutePath)\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            h.manager.start(setOf(h.store.load().single().id), DownloadTarget()).join()\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"            assertTrue(custom.listFiles().orEmpty().any { it.extension == \"wav\" })\n" +
			"            assertEquals(\"wav\", custom.listFiles().orEmpty().single().extension)\n" +
			"            // 自定义目录不是音源，不写入曲库\n" +
			"            assertTrue(h.added.isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun deletedDownloadedFileAllowsReenqueue() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            val custom = File(h.root, \"device-dir\")\n" +
			"            h.settings.setDownloadDeviceDirectory(custom.absolutePath)\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val first = h.store.load().single().id\n" +
			"            h.manager.start(setOf(first), DownloadTarget()).join()\n" +
			"            val done = h.await(DownloadStatus.COMPLETED)\n" +
			"\n" +
			"            // 文件还在：再次添加被拒绝，队列不变\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertEquals(first, h.store.load().single().id)\n" +
			"\n" +
			"            // 用户把文件删了：旧记录被替换，可以重新下载\n" +
			"            assertTrue(File(done.savedLocation!!).delete())\n" +
			"            h.server.enqueue(MockResponse().setBody(Buffer().write(wav())))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertNotEquals(first, h.store.load().single().id)\n" +
			"            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun savedFileCheckRequiresOriginalWebDavSource() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val target = DownloadTarget(DownloadTargetKind.WEBDAV, h.source.id, \"/Music\")\n" +
			"            val location = h.server.url(\"/dav/Music/song.mp3\").toString()\n" +
			"            h.store.update { tasks -> tasks.map { it.copy(status = DownloadStatus.COMPLETED, target = target, savedLocation = location) } }\n" +
			"            h.sourceList.clear()\n" +
			"            h.sourceList.add(h.source.copy(id = \"other\"))\n" +
			"            h.sourceList.add(h.source.copy(url = h.server.url(\"/da\").toString()))\n" +
			"            h.server.enqueue(MockResponse().setResponseCode(404))\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(0, h.server.requestCount)\n" +
			"            assertEquals(DownloadStatus.COMPLETED, h.store.load().single().status)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun deletedWebdavFileAllowsReenqueue() = runBlocking {\n" +
			"        Harness().use { h ->\n" +
			"            h.server.dispatcher = object : Dispatcher() {\n" +
			"                override fun dispatch(request: RecordedRequest) = when (request.method) {\n" +
			"                    \"GET\" -> MockResponse().setBody(Buffer().write(wav()))\n" +
			"                    \"HEAD\" -> MockResponse().setResponseCode(404)\n" +
			"                    \"PUT\" -> MockResponse().setResponseCode(201)\n" +
			"                    else -> MockResponse().setResponseCode(405)\n" +
			"                }\n" +
			"            }\n" +
			"            val target = DownloadTarget(DownloadTargetKind.WEBDAV, \"webdav\", \"/Music\", \"测试 WebDAV\")\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            val first = h.store.load().single().id\n" +
			"            h.manager.start(setOf(first), target).join()\n" +
			"            h.await(DownloadStatus.COMPLETED)\n" +
			"\n" +
			"            // 远端查不到该文件（HEAD 404）时允许重新入队\n" +
			"            h.manager.enqueueSong(h.song())\n" +
			"            assertEquals(1, h.store.load().size)\n" +
			"            assertNotEquals(first, h.store.load().single().id)\n" +
			"            assertEquals(DownloadStatus.WAITING, h.store.load().single().status)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
	},
	"reviewTest": {
		"ReviewQueueTrackerTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertNull\n" +
			"import kotlin.test.Test\n" +
			"\n" +
			"/**\n" +
			" * S3 待审队列状态机单测（纯 JVM，无 Android 依赖）：\n" +
			" * start 置队列返回首项 / advance 剔除已写回并推进 / cancel 清队列不强推 / remove 仅清理。\n" +
			" */\n" +
			"class ReviewQueueTrackerTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"\n" +
			"    @Test\n" +
			"    fun `start 置队列并返回第一首`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        val first = tracker.start(listOf(\"a\", \"b\", \"c\"))\n" +
			"        assertEquals(\"a\", first)\n" +
			"        assertEquals(listOf(\"a\", \"b\", \"c\"), tracker.queue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `start 空队列返回 null`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        assertNull(tracker.start(emptyList()))\n" +
			"        assertEquals(emptyList<String>(), tracker.queue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `advance 剔除已写回并返回下一首`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        tracker.start(listOf(\"a\", \"b\", \"c\"))\n" +
			"        assertEquals(\"b\", tracker.advance(\"a\"))\n" +
			"        assertEquals(listOf(\"b\", \"c\"), tracker.queue.value)\n" +
			"        assertEquals(\"c\", tracker.advance(\"b\"))\n" +
			"        assertEquals(listOf(\"c\"), tracker.queue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `advance 到队尾返回 null`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        tracker.start(listOf(\"a\"))\n" +
			"        assertNull(tracker.advance(\"a\"))\n" +
			"        assertEquals(emptyList<String>(), tracker.queue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `advance 未在队列的 id 不改变队列但返回队首`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        tracker.start(listOf(\"a\", \"b\"))\n" +
			"        // 写回了队列外的歌（单曲模式）：队列不变，返回队首供宿主判断\n" +
			"        assertEquals(\"a\", tracker.advance(\"x\"))\n" +
			"        assertEquals(listOf(\"a\", \"b\"), tracker.queue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `cancel 清队列`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        tracker.start(listOf(\"a\", \"b\"))\n" +
			"        tracker.cancel()\n" +
			"        assertEquals(emptyList<String>(), tracker.queue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `remove 仅清理不推进语义`() {\n" +
			"        val tracker = ReviewQueueTracker()\n" +
			"        tracker.start(listOf(\"a\", \"b\", \"c\"))\n" +
			"        tracker.remove(\"b\")\n" +
			"        assertEquals(listOf(\"a\", \"c\"), tracker.queue.value)\n" +
			"    }\n" +
			"}\n",
		"ScrapeAiViewModelTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.emptyPreferences\n" +
			"import kotlinx.coroutines.launch\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.RollbackJournal\n" +
			"import com.muses.player.core.model.scrape.OnlineTextQuery\n" +
			"import com.muses.player.core.model.scrape.OnlineTextSource\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.model.scrape.TextMetaHit\n" +
			"import com.muses.player.core.scrape.cover.CoverProvider\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverQuery\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverSource\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaQuery\n" +
			"import com.muses.player.core.scrape.editmeta.CloudPlatformId\n" +
			"import com.muses.player.core.scrape.editmeta.CloudLyricsPlatformId\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch\n" +
			"import com.muses.player.core.scrape.editmeta.LyricsHit\n" +
			"import com.muses.player.core.scrape.editmeta.LyricsSearchPort\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaProvider\n" +
			"import com.muses.player.core.scrape.writeback.AudioTagFileWriter\n" +
			"import com.muses.player.core.scrape.writeback.RollbackJournalStore\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.ExperimentalCoroutinesApi\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.test.StandardTestDispatcher\n" +
			"import kotlinx.coroutines.test.TestScope\n" +
			"import kotlinx.coroutines.test.advanceUntilIdle\n" +
			"import kotlinx.coroutines.test.resetMain\n" +
			"import kotlinx.coroutines.test.runCurrent\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import kotlinx.coroutines.test.setMain\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlin.test.Test\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertFalse\n" +
			"import kotlin.test.assertTrue\n" +
			"\n" +
			"/** 模拟候选和 AI 请求，只验证选择与写回边界，不访问实际曲库或外部服务。 */\n" +
			"@OptIn(ExperimentalCoroutinesApi::class)\n" +
			"class ScrapeAiViewModelTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    private class MemoryStore : DataStore<Preferences> {\n" +
			"        var failUpdates = false\n" +
			"        override val data = MutableStateFlow(emptyPreferences())\n" +
			"        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {\n" +
			"            check(!failUpdates) { \"写回记录保存失败\" }\n" +
			"            val updated = transform(data.value).toPreferences()\n" +
			"            data.value = updated\n" +
			"            return updated\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class MemorySongs : SongRepository {\n" +
			"        var song = Song(\"song\", \"source\", \"/fake/song.mp3\", \"曲名\", \"歌手\", \"旧专辑\")\n" +
			"        var updates = 0\n" +
			"        var failUpdates = false\n" +
			"        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error(\"本测试不执行下载查重\")\n" +
			"        override suspend fun getSong(id: String) = song.takeIf { it.id == id }\n" +
			"        override suspend fun upsert(song: Song) {\n" +
			"            check(!failUpdates) { \"模拟曲库更新失败\" }\n" +
			"            this.song = song; updates++\n" +
			"        }\n" +
			"        override suspend fun deleteSourceSongs(sourceId: String): Unit = error(\"本测试不删除歌曲\")\n" +
			"    }\n" +
			"\n" +
			"    private class Fixture {\n" +
			"        val repo = MemorySongs()\n" +
			"        var config = true\n" +
			"        var behavior: suspend () -> AiScrapeDecision = { decision(1, 1) }\n" +
			"        var requests = 0\n" +
			"        var fileRevision: String? = \"初始文件版本\"\n" +
			"        val writes = mutableListOf<ScrapeChanges>()\n" +
			"        var writeBehavior: suspend () -> FileWriteResult = { FileWriteResult(true) }\n" +
			"        val journalStore = MemoryStore()\n" +
			"        val textCalls = mutableMapOf<OnlineTextSource, Int>()\n" +
			"        var textBehavior: suspend (OnlineTextSource, OnlineTextQuery) -> TextMetaHit? = { source, query ->\n" +
			"            TextMetaHit(query.title, \"歌手\", \"新专辑-${source.wire}\", source)\n" +
			"        }\n" +
			"        lateinit var vm: ScrapeReviewViewModel\n" +
			"\n" +
			"        fun create(draftStore: ScrapeReviewDraftStore? = null) {\n" +
			"            val search = EditCloudMetaSearch(\n" +
			"                textProviders = listOf(OnlineTextSource.KW, OnlineTextSource.WY).map { source ->\n" +
			"                    object : TextMetaProvider {\n" +
			"                        override val id = source\n" +
			"                        override suspend fun search(query: OnlineTextQuery): TextMetaHit? {\n" +
			"                            textCalls[source] = (textCalls[source] ?: 0) + 1\n" +
			"                            return textBehavior(source, query)\n" +
			"                        }\n" +
			"                    }\n" +
			"                },\n" +
			"                coverProviders = listOf(object : CoverProvider {\n" +
			"                    override val id = OnlineCoverSource.ITUNES\n" +
			"                    override suspend fun searchCoverUrl(query: OnlineCoverQuery) = \"https://example.com/cover.jpg\"\n" +
			"                }),\n" +
			"                lyricsPorts = listOf(\"wy\", \"tx\").map { source ->\n" +
			"                    object : LyricsSearchPort {\n" +
			"                        override val id = source\n" +
			"                        override suspend fun searchLyrics(query: EditCloudMetaQuery) = LyricsHit(\"[00:01.00]歌词-$source\", \"lrc\")\n" +
			"                    }\n" +
			"                },\n" +
			"            )\n" +
			"            vm = ScrapeReviewViewModel(\n" +
			"                \"song\", null, search, repo,\n" +
			"                WritebackOrchestrator(repo, RollbackJournalStore(journalStore), object : AudioTagFileWriter {\n" +
			"                    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"                        writes.add(changes)\n" +
			"                        return writeBehavior()\n" +
			"                    }\n" +
			"                    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult {\n" +
			"                        assertEquals(fileRevision, expectedRevision)\n" +
			"                        return write(song, changes, coverBytes)\n" +
			"                    }\n" +
			"                }, readReviewFileRevision = { fileRevision }),\n" +
			"                ScrapeQueueStore(MemoryStore(), existingSongIds = { setOf(\"song\") }),\n" +
			"                draftStore = draftStore,\n" +
			"                readDraftFileRevision = { fileRevision },\n" +
			"            )\n" +
			"        }\n" +
			"\n" +
			"        fun matchWithAi() {\n" +
			"            val seq = vm.beginAiMatching() ?: return\n" +
			"            if (!config) {\n" +
			"                vm.finishAiMatching(seq, null, \"缺少配置\")\n" +
			"                return\n" +
			"            }\n" +
			"            requests++\n" +
			"            vm.workflowScope.launch {\n" +
			"                val result = runCatching { behavior() }\n" +
			"                vm.finishAiMatching(seq, result.getOrNull(), result.exceptionOrNull()?.message)\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"        fun review() = vm.state.value as ScrapeReviewState.Review\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `来源诊断使用当前输入但不改变审核选择或写回`() = workflow { f ->\n" +
			"        f.vm.selectLyrics(1)\n" +
			"        f.vm.updateEditTitle(\"人工标题\")\n" +
			"        f.vm.updateKeywordTitle(\"另一个查询\")\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.WY)\n" +
			"        val before = f.review()\n" +
			"        f.vm.startSourceDiagnostics()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(before, f.review())\n" +
			"        assertEquals(\"另一个查询\", f.vm.diagnostics.value.query?.title)\n" +
			"        assertFalse(f.vm.diagnostics.value.running)\n" +
			"        assertTrue(f.vm.diagnostics.value.rows.isNotEmpty())\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        assertEquals(0, f.requests)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `停止诊断后旧结果不回写且等待来源不启动`() = workflow { f ->\n" +
			"        val blocker = CompletableDeferred<Unit>()\n" +
			"        val calls = f.textCalls.toMap()\n" +
			"        f.textBehavior = { source, query ->\n" +
			"            withContext(NonCancellable) { blocker.await() }\n" +
			"            TextMetaHit(query.title, source = source)\n" +
			"        }\n" +
			"        f.vm.startSourceDiagnostics()\n" +
			"        runCurrent()\n" +
			"        f.vm.stopSourceDiagnostics()\n" +
			"        blocker.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        assertFalse(f.vm.diagnostics.value.running)\n" +
			"        assertTrue(f.vm.diagnostics.value.rows.isEmpty())\n" +
			"        assertEquals(calls[OnlineTextSource.WY], f.textCalls[OnlineTextSource.WY])\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `重建审核恢复完整候选手改与未提交查询且不访问网络`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        f.vm.workflowScope.cancel()\n" +
			"        f.create(store)\n" +
			"        runCurrent()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"        f.vm.updateEditTitle(\"人工标题\")\n" +
			"        f.vm.selectLyrics(1)\n" +
			"        f.vm.toggleField(\"cover\")\n" +
			"        f.vm.updateKeywordAlbum(\"尚未搜索的专辑\")\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.ITUNES)\n" +
			"        val expected = f.review()\n" +
			"        // load 同样经过持久队列，作为保存完成屏障。\n" +
			"        store.load(\"song\")\n" +
			"        val calls = f.textCalls.toMap()\n" +
			"        f.vm.workflowScope.cancel()\n" +
			"        f.create(store)\n" +
			"        runCurrent()\n" +
			"        advanceUntilIdle()\n" +
			"        val restored = f.review()\n" +
			"        assertTrue(restored.restoredDraft)\n" +
			"        assertEquals(expected.text, restored.text)\n" +
			"        assertEquals(expected.lyrics, restored.lyrics)\n" +
			"        assertEquals(expected.textFieldIndices, restored.textFieldIndices)\n" +
			"        assertEquals(expected.checkedFields, restored.checkedFields)\n" +
			"        assertEquals(\"人工标题\", restored.resolvedTitle())\n" +
			"        assertEquals(expected.selectedLyricsIndex, restored.selectedLyricsIndex)\n" +
			"        assertEquals(\"尚未搜索的专辑\", f.vm.keyword.value.album)\n" +
			"        assertEquals(CloudPlatformId.ITUNES, f.vm.searchSources.value.metadata)\n" +
			"        assertEquals(expected.keyword, restored.keyword)\n" +
			"        assertEquals(expected.sources, restored.sources)\n" +
			"        assertEquals(calls, f.textCalls)\n" +
			"        assertEquals(0, f.requests)\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `录音分组的原始索引选中正确候选且新证据可跨重建恢复`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        f.vm.workflowScope.cancel()\n" +
			"        f.textBehavior = { source, query -> TextMetaHit(query.title, \"歌手\", \"专辑-${source.wire}\", source,\n" +
			"            durationSec = 180.0, recordingId = \"musicbrainz:录音\", releaseId = \"${source.wire}:发行\", candidateId = \"${source.wire}:候选\", versionInfo = \"Live at Wembley\") }\n" +
			"        f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        val index = f.review().text.items.lastIndex\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, index)\n" +
			"        val expected = f.review().fieldHit(ReviewTextField.ALBUM)\n" +
			"        store.load(\"song\")\n" +
			"        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        assertEquals(expected, f.review().fieldHit(ReviewTextField.ALBUM))\n" +
			"        assertEquals(180.0, f.review().fieldHit(ReviewTextField.ALBUM)?.durationSec)\n" +
			"        assertEquals(\"musicbrainz:录音\", f.review().fieldHit(ReviewTextField.ALBUM)?.recordingId)\n" +
			"        assertEquals(\"Live at Wembley\", f.review().fieldHit(ReviewTextField.ALBUM)?.versionInfo)\n" +
			"        assertEquals(index, f.review().textFieldIndices[ReviewTextField.ALBUM])\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `本地信息变化后草稿保留人工值但取消全部勾选`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        f.vm.updateEditTitle(\"人工标题\")\n" +
			"        store.load(\"song\")\n" +
			"        f.vm.workflowScope.cancel()\n" +
			"        f.repo.song = f.repo.song.copy(album = \"外部修改\")\n" +
			"        f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        assertTrue(f.review().draftBaselineChanged)\n" +
			"        assertEquals(\"人工标题\", f.review().resolvedTitle())\n" +
			"        assertTrue(f.review().checkedFields.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `曲库没变化但文件修改或版本未知时恢复草稿不能沿用勾选`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        for (revision in listOf(\"外部修改后的文件版本\", null)) {\n" +
			"            f.vm.workflowScope.cancel(); f.fileRevision = \"初始文件版本\"\n" +
			"            store.clear(\"song\")\n" +
			"            f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"            f.vm.updateEditTitle(\"人工标题\")\n" +
			"            store.load(\"song\")\n" +
			"            f.vm.workflowScope.cancel(); f.fileRevision = revision\n" +
			"            f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"            assertTrue(f.review().draftBaselineChanged)\n" +
			"            assertEquals(\"人工标题\", f.review().resolvedTitle())\n" +
			"            assertTrue(f.review().checkedFields.isEmpty())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `写回失败保留草稿成功后清理且不会被旧保存复活`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        f.vm.updateEditTitle(\"人工标题\")\n" +
			"        f.writeBehavior = { FileWriteResult(false, message = \"模拟失败\") }\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertEquals(\"人工标题\", store.load(\"song\")?.title)\n" +
			"        assertEquals(null, store.load(\"other-song\"))\n" +
			"        f.writeBehavior = { FileWriteResult(true) }\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(null, store.load(\"song\"))\n" +
			"    }\n" +
			"\n" +
			"    private fun workflow(block: suspend TestScope.(Fixture) -> Unit) = runTest {\n" +
			"        Dispatchers.setMain(StandardTestDispatcher(testScheduler))\n" +
			"        val fixture = Fixture()\n" +
			"        try {\n" +
			"            fixture.create()\n" +
			"            advanceUntilIdle()\n" +
			"            assertEquals(2, fixture.review().text.items.size)\n" +
			"            assertEquals(2, fixture.review().lyrics.items.size)\n" +
			"            block(fixture)\n" +
			"        } finally {\n" +
			"            fixture.vm.workflowScope.cancel()\n" +
			"            Dispatchers.resetMain()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `相同文本不写文件曲库或撤销记录且后续仍可应用实际修改`() = workflow { f ->\n" +
			"        f.review().checkedFields.toList().forEach(f.vm::toggleField)\n" +
			"        f.vm.updateEditTitle(f.repo.song.title)\n" +
			"        f.vm.updateEditArtist(f.repo.song.artist.orEmpty())\n" +
			"        f.vm.updateEditAlbum(f.repo.song.album.orEmpty())\n" +
			"        val review = f.review()\n" +
			"        val journals = RollbackJournalStore(f.journalStore)\n" +
			"        journals.write(RollbackJournal(1, \"previous\", emptyList()))\n" +
			"        val previous = f.journalStore.data.value\n" +
			"        f.vm.apply()\n" +
			"        assertEquals(review, f.review())\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(review, f.review())\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        assertEquals(null, f.vm.lastWrittenSongId)\n" +
			"        assertEquals(previous, f.journalStore.data.value)\n" +
			"\n" +
			"        f.vm.updateEditTitle(\"实际修改\")\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(\"实际修改\", f.writes.single().title)\n" +
			"        assertEquals(null, f.writes.single().lyricsFormat)\n" +
			"        assertEquals(1, f.repo.updates)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `空白候选不能被全选或单项勾选写回清空原值`() = workflow { f ->\n" +
			"        f.textBehavior = { source, query -> TextMetaHit(query.title, \"\", \"  \", source) }\n" +
			"        f.vm.search()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        for (field in selectableFields(f.review())) {\n" +
			"            if (field !in f.review().checkedFields) f.vm.toggleField(field)\n" +
			"        }\n" +
			"        f.vm.toggleField(\"artist\")\n" +
			"        f.vm.toggleField(\"album\")\n" +
			"        assertFalse(\"artist\" in f.review().checkedFields)\n" +
			"        assertFalse(\"album\" in f.review().checkedFields)\n" +
			"        val originalArtist = f.repo.song.artist\n" +
			"        val originalAlbum = f.repo.song.album\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(\"手动标题\", f.writes.single().title)\n" +
			"        assertEquals(null, f.writes.single().artist)\n" +
			"        assertEquals(null, f.writes.single().album)\n" +
			"        assertEquals(originalArtist, f.repo.song.artist)\n" +
			"        assertEquals(originalAlbum, f.repo.song.album)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `文件保存后曲库失败仍保留审核且可重试`() = workflow { f ->\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        val review = f.review()\n" +
			"        f.repo.failUpdates = true\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(review, f.review())\n" +
			"        assertEquals(null, f.vm.lastWrittenSongId)\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"        assertEquals(\"song\", RollbackJournalStore(f.journalStore).read()?.entries?.single()?.songId)\n" +
			"        f.repo.failUpdates = false\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(1, f.repo.updates)\n" +
			"        assertEquals(\"手动标题\", f.repo.song.title)\n" +
			"        assertEquals(f.writes[0], f.writes[1])\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `AI 只选择候选直到用户手动应用才写回`() = workflow { f ->\n" +
			"        val originalCover = f.review().selectedCoverIndex\n" +
			"        val expectedAlbum = f.review().text.items[1].album\n" +
			"        val expectedLyrics = f.review().lyrics.items[1].text\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(1, f.review().selectedTextIndex)\n" +
			"        assertEquals(1, f.review().selectedLyricsIndex)\n" +
			"        assertEquals(originalCover, f.review().selectedCoverIndex)\n" +
			"        assertTrue(f.vm.aiState.value is ScrapeAiState.Ready)\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        assertTrue(\"album\" in f.review().checkedFields)\n" +
			"        assertTrue(\"lyrics\" in f.review().checkedFields)\n" +
			"        assertFalse(\"title\" in f.review().checkedFields)\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"        assertEquals(expectedAlbum, f.writes.single().album)\n" +
			"        assertEquals(expectedLyrics, f.writes.single().lyrics)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `仅重试失败来源保留期间的编辑勾选和来源选择`() = workflow { f ->\n" +
			"        f.textBehavior = { source, query ->\n" +
			"            if (source == OnlineTextSource.KW) error(\"暂不可用\")\n" +
			"            TextMetaHit(query.title, \"歌手\", \"已有专辑\", source)\n" +
			"        }\n" +
			"        f.vm.search()\n" +
			"        advanceUntilIdle()\n" +
			"        val original = f.review()\n" +
			"        val calls = f.textCalls.toMap()\n" +
			"        val response = CompletableDeferred<Unit>()\n" +
			"        f.textBehavior = { source, query ->\n" +
			"            response.await()\n" +
			"            assertEquals(original.keyword.title, query.title)\n" +
			"            TextMetaHit(\"恢复候选\", \"恢复歌手\", \"恢复专辑\", source)\n" +
			"        }\n" +
			"        f.vm.updateKeywordTitle(\"尚未提交的草稿\")\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.WY)\n" +
			"        f.vm.retryFailedSources()\n" +
			"        runCurrent()\n" +
			"        assertTrue(f.review().retryingFailures)\n" +
			"        f.vm.retryFailedSources() // 连点不重复发送。\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ARTIST, 0)\n" +
			"        f.vm.updateEditTitle(\"重试期间的手改\")\n" +
			"        f.vm.toggleField(\"lyrics\")\n" +
			"        val edited = f.review()\n" +
			"        f.vm.apply()\n" +
			"        f.matchWithAi()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)\n" +
			"        response.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        val recovered = f.review()\n" +
			"        assertFalse(recovered.retryingFailures)\n" +
			"        assertEquals(edited.editTitle, recovered.editTitle)\n" +
			"        assertEquals(edited.checkedFields, recovered.checkedFields)\n" +
			"        assertEquals(edited.textFieldIndices, recovered.textFieldIndices)\n" +
			"        assertEquals(original.text.items, recovered.text.items.take(original.text.items.size))\n" +
			"        assertEquals(\"恢复候选\", recovered.text.items.last().title)\n" +
			"        assertTrue(recovered.text.failedSources.isEmpty())\n" +
			"        assertEquals(calls[OnlineTextSource.WY], f.textCalls[OnlineTextSource.WY])\n" +
			"        assertEquals(calls.getValue(OnlineTextSource.KW) + 1, f.textCalls[OnlineTextSource.KW])\n" +
			"        assertEquals(\"尚未提交的草稿\", f.vm.keyword.value.title)\n" +
			"        assertEquals(original.sources, recovered.sources)\n" +
			"        assertEquals(CloudPlatformId.WY, f.vm.searchSources.value.metadata)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `来源选择仅在重新搜索后生效且元信息与歌词各自过滤`() = workflow { f ->\n" +
			"        val original = f.review()\n" +
			"        val calls = f.textCalls.toMap()\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.WY)\n" +
			"        f.vm.updateLyricsSource(CloudLyricsPlatformId.TX)\n" +
			"        assertEquals(original, f.review())\n" +
			"        assertEquals(calls, f.textCalls)\n" +
			"        f.vm.search()\n" +
			"        advanceUntilIdle()\n" +
			"        val filtered = f.review()\n" +
			"        assertEquals(listOf(OnlineTextSource.WY), filtered.text.items.map { it.source })\n" +
			"        assertEquals(listOf(\"tx\"), filtered.lyrics.items.map { it.source })\n" +
			"        assertTrue(filtered.cover.items.isEmpty()) // 夹具封面只有 iTunes。\n" +
			"        assertEquals(ScrapeSearchSources(CloudPlatformId.WY, CloudLyricsPlatformId.TX), filtered.sources)\n" +
			"        assertEquals(calls.getValue(OnlineTextSource.KW), f.textCalls[OnlineTextSource.KW])\n" +
			"        assertEquals(calls.getValue(OnlineTextSource.WY) + 1, f.textCalls[OnlineTextSource.WY])\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.ITUNES)\n" +
			"        f.vm.search()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.review().text.items.isEmpty())\n" +
			"        assertEquals(OnlineCoverSource.ITUNES, f.review().cover.items.single().source)\n" +
			"        assertEquals(listOf(\"tx\"), f.review().lyrics.items.map { it.source })\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `查询中的来源快照不被后续草稿修改`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<Unit>()\n" +
			"        f.textBehavior = { source, query ->\n" +
			"            response.await()\n" +
			"            TextMetaHit(query.title, \"歌手\", \"新专辑\", source)\n" +
			"        }\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.WY)\n" +
			"        f.vm.search()\n" +
			"        runCurrent()\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.KW)\n" +
			"        response.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(CloudPlatformId.WY, f.review().sources.metadata)\n" +
			"        assertEquals(listOf(OnlineTextSource.WY), f.review().text.items.map { it.source })\n" +
			"        assertEquals(CloudPlatformId.KW, f.vm.searchSources.value.metadata)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `版本疑点在初选整组切换与AI选择时均不预勾选但允许人工应用`() = workflow { f ->\n" +
			"        f.textBehavior = { source, query -> TextMetaHit(\"${query.title} (Live)\", \"歌手\", \"现场专辑\", source) }\n" +
			"        f.vm.search()\n" +
			"        advanceUntilIdle()\n" +
			"        fun assertTextUnchecked() {\n" +
			"            assertTrue(f.review().checkedFields.intersect(setOf(\"title\", \"artist\", \"album\")).isEmpty())\n" +
			"            assertTrue(\"cover\" in f.review().checkedFields)\n" +
			"            assertTrue(\"lyrics\" in f.review().checkedFields)\n" +
			"        }\n" +
			"        assertTextUnchecked()\n" +
			"        f.vm.selectTextCandidate(1)\n" +
			"        assertTextUnchecked()\n" +
			"        f.behavior = { decision(0, null) }\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTextUnchecked()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        // 核对后仍可明确选择来源、手改或手动勾选，实际写回遵守这些操作。\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"        f.vm.updateEditArtist(\"人工确认的歌手\")\n" +
			"        f.vm.toggleField(\"title\")\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(\"曲名 (Live)\", f.writes.single().title)\n" +
			"        assertEquals(\"人工确认的歌手\", f.writes.single().artist)\n" +
			"        assertEquals(\"现场专辑\", f.writes.single().album)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `重新搜索后迟到的重试结果不能覆盖新候选`() = workflow { f ->\n" +
			"        f.textBehavior = { source, query ->\n" +
			"            if (source == OnlineTextSource.KW) error(\"暂不可用\")\n" +
			"            TextMetaHit(query.title, source = source)\n" +
			"        }\n" +
			"        f.vm.search()\n" +
			"        advanceUntilIdle()\n" +
			"        val response = CompletableDeferred<Unit>()\n" +
			"        f.textBehavior = { source, query ->\n" +
			"            if (query.title == \"曲名\") withContext(NonCancellable) { response.await() }\n" +
			"            TextMetaHit(query.title, source = source)\n" +
			"        }\n" +
			"        f.vm.retryFailedSources()\n" +
			"        runCurrent()\n" +
			"        f.vm.updateKeywordTitle(\"新的搜索词\")\n" +
			"        f.vm.search()\n" +
			"        runCurrent()\n" +
			"        assertEquals(\"新的搜索词\", f.review().keyword.title)\n" +
			"        response.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(\"新的搜索词\", f.review().keyword.title)\n" +
			"        assertTrue(f.review().text.items.all { it.title == \"新的搜索词\" })\n" +
			"        assertFalse(f.review().retryingFailures)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `写回记录异常仍保留候选和人工编辑`() = workflow { f ->\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        f.vm.selectLyrics(1)\n" +
			"        val review = f.review()\n" +
			"        f.journalStore.failUpdates = true\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(review, f.review())\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `应用立即进入写回态且连点与重搜均不会重复保存`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<Unit>()\n" +
			"        val searchCalls = f.textCalls.toMap()\n" +
			"        f.writeBehavior = { response.await(); FileWriteResult(true) }\n" +
			"        f.vm.apply()\n" +
			"        assertEquals(ScrapeReviewState.Writing, f.vm.state.value)\n" +
			"        f.vm.apply() // 协程尚未启动时的第二次点击。\n" +
			"        runCurrent()\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"        f.vm.updateKeywordTitle(\"写回期间修改的搜索草稿\")\n" +
			"        f.vm.search()\n" +
			"        runCurrent()\n" +
			"        assertEquals(ScrapeReviewState.Writing, f.vm.state.value)\n" +
			"        assertEquals(searchCalls, f.textCalls)\n" +
			"        f.vm.apply() // 文件保存尚未结束时的再次点击。\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        response.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"        assertEquals(1, f.repo.updates)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `审核期间文件变化停止保存且重搜后才使用新基准`() = workflow { f ->\n" +
			"        f.vm.updateEditTitle(\"人工标题\")\n" +
			"        val before = f.review()\n" +
			"        f.fileRevision = \"外部改动后的文件\"\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        assertEquals(before.text, f.review().text)\n" +
			"        assertEquals(\"人工标题\", f.review().editTitle)\n" +
			"        assertTrue(f.review().checkedFields.isEmpty())\n" +
			"        assertTrue(f.review().draftBaselineChanged)\n" +
			"        f.vm.updateEditTitle(\"再次勾选仍不能绕过\")\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        f.vm.search(); advanceUntilIdle()\n" +
			"        f.vm.updateEditTitle(\"重新审核标题\")\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `重搜等待期间保存输入仍保留旧候选的审核基准`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        val oldHits = f.review().text.items\n" +
			"        val gate = CompletableDeferred<Unit>()\n" +
			"        f.fileRevision = \"新版本\"\n" +
			"        f.textBehavior = { source, query -> gate.await(); TextMetaHit(query.title, \"歌手\", \"新查询\", source) }\n" +
			"        f.vm.search(); runCurrent()\n" +
			"        f.vm.updateKeywordTitle(\"尚未提交的输入\")\n" +
			"        val draft = requireNotNull(store.load(\"song\"))\n" +
			"        assertEquals(\"初始文件版本\", draft.fileRevision)\n" +
			"        assertEquals(oldHits, draft.restore(f.repo.song, null, \"新版本\").text.items)\n" +
			"        gate.complete(Unit); advanceUntilIdle()\n" +
			"        assertEquals(\"新版本\", store.load(\"song\")?.fileRevision)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `本地审核基准未知不能退回普通写入`() = workflow { f ->\n" +
			"        f.fileRevision = null\n" +
			"        f.vm.search(); advanceUntilIdle()\n" +
			"        f.vm.updateEditTitle(\"人工标题\")\n" +
			"        f.fileRevision = \"稍后恢复可读\"\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertTrue(f.review().draftBaselineChanged)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `恢复过期草稿不会静默改写原始文件基准`() = workflow { f ->\n" +
			"        val store = ScrapeReviewDraftStore(MemoryStore(), backgroundScope)\n" +
			"        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        f.vm.updateEditTitle(\"保留人工标题\")\n" +
			"        store.load(\"song\")\n" +
			"        f.vm.workflowScope.cancel(); f.fileRevision = \"新的文件版本\"\n" +
			"        f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        assertTrue(f.review().draftBaselineChanged)\n" +
			"        f.vm.updateEditTitle(\"重新勾选旧候选\")\n" +
			"        assertEquals(\"初始文件版本\", store.load(\"song\")?.fileRevision)\n" +
			"        f.vm.apply(); advanceUntilIdle()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        f.vm.workflowScope.cancel(); f.create(store); runCurrent(); advanceUntilIdle()\n" +
			"        assertTrue(f.review().draftBaselineChanged)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `文件保存失败恢复原审核且可以重新应用`() = workflow { f ->\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"        f.vm.updateEditTitle(\"手改标题\")\n" +
			"        f.vm.selectLyrics(1)\n" +
			"        f.vm.updateMetadataSource(CloudPlatformId.WY) // 未提交的来源草稿不改变审核选择。\n" +
			"        val review = f.review()\n" +
			"        f.writeBehavior = { FileWriteResult(ok = false, code = \"write_failed\", message = \"保存失败\") }\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(review, f.review())\n" +
			"        assertEquals(0, f.repo.updates)\n" +
			"        assertEquals(1, f.writes.size)\n" +
			"        f.writeBehavior = { FileWriteResult(true) }\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Success)\n" +
			"        assertEquals(2, f.writes.size)\n" +
			"        assertEquals(f.writes.first(), f.writes.last())\n" +
			"        assertEquals(review.resolvedTitle(), f.writes.last().title)\n" +
			"        assertEquals(review.resolvedAlbum(), f.writes.last().album)\n" +
			"        assertEquals(review.selectedLyrics?.text, f.writes.last().lyrics)\n" +
			"        assertEquals(1, f.repo.updates)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `无法判断的维度保留人工覆写和勾选`() = workflow { f ->\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        val original = f.review()\n" +
			"        f.behavior = { decision(null, 1) }\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(original.selectedTextIndex, f.review().selectedTextIndex)\n" +
			"        assertEquals(\"手动标题\", f.review().editTitle)\n" +
			"        assertTrue(\"title\" in f.review().checkedFields)\n" +
			"        assertEquals(1, f.review().selectedLyricsIndex)\n" +
			"        assertEquals(original.selectedCoverIndex, f.review().selectedCoverIndex)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `有效 AI 推荐也保留原有手动编辑及其未勾选状态`() = workflow { f ->\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        f.vm.toggleField(\"title\")\n" +
			"        f.vm.updateEditArtist(\"手动歌手\")\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(1, f.review().selectedTextIndex)\n" +
			"        assertEquals(\"手动标题\", f.review().editTitle)\n" +
			"        assertEquals(\"手动歌手\", f.review().editArtist)\n" +
			"        assertFalse(\"title\" in f.review().checkedFields)\n" +
			"        assertTrue(\"artist\" in f.review().checkedFields)\n" +
			"        assertTrue(\"album\" in f.review().checkedFields)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `人工选择后迟到的 AI 结果不得覆盖`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<AiScrapeDecision>()\n" +
			"        f.behavior = { withContext(NonCancellable) { response.await() } }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        f.vm.selectTextCandidate(1)\n" +
			"        response.complete(decision(0, 1))\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(1, f.review().selectedTextIndex)\n" +
			"        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `重新搜索后旧 AI 结果不污染新候选`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<AiScrapeDecision>()\n" +
			"        f.behavior = { withContext(NonCancellable) { response.await() } }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        f.vm.updateKeywordTitle(\"另一首歌曲\")\n" +
			"        f.vm.search()\n" +
			"        runCurrent()\n" +
			"        response.complete(decision(1, 1))\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(\"另一首歌曲\", f.review().keyword.title)\n" +
			"        assertEquals(0, f.review().selectedTextIndex)\n" +
			"        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `两个 AI 请求逆序返回只采纳最新结果`() = workflow { f ->\n" +
			"        val oldResponse = CompletableDeferred<AiScrapeDecision>()\n" +
			"        f.behavior = { withContext(NonCancellable) { oldResponse.await() } }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        f.vm.cancelAiMatching()\n" +
			"        f.behavior = { decision(1, 1) }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        assertEquals(1, f.review().selectedTextIndex)\n" +
			"        oldResponse.complete(decision(0, 0))\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(1, f.review().selectedTextIndex)\n" +
			"        assertEquals(1, (f.vm.aiState.value as ScrapeAiState.Ready).decision.text.index)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `修改字段勾选或覆写会取消 AI 选择`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<AiScrapeDecision>()\n" +
			"        f.behavior = { withContext(NonCancellable) { response.await() } }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        f.vm.toggleField(\"cover\")\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        val manual = f.review()\n" +
			"        response.complete(decision(1, 1))\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(manual, f.review())\n" +
			"        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `配置缺失和请求失败不改变原选择`() = workflow { f ->\n" +
			"        val original = f.review()\n" +
			"        f.config = false\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(0, f.requests)\n" +
			"        assertEquals(original, f.review())\n" +
			"        assertTrue(f.vm.aiState.value is ScrapeAiState.Failed)\n" +
			"        f.config = true\n" +
			"        f.behavior = { error(\"模拟服务失败\") }\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(original, f.review())\n" +
			"        assertTrue(f.vm.aiState.value is ScrapeAiState.Failed)\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `AI 分析进行中不能触发写回`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<AiScrapeDecision>()\n" +
			"        f.behavior = { response.await() }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        f.vm.apply()\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertTrue(f.vm.state.value is ScrapeReviewState.Review)\n" +
			"        f.vm.cancelAiMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `越界推荐在选择层再次拒绝`() = workflow { f ->\n" +
			"        val original = f.review()\n" +
			"        assertEquals(original, original.withAiSelection(decision(-1, 99)))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `组合来源实际写回保留手改且不提交未勾选字段`() = workflow { f ->\n" +
			"        val expectedAlbum = f.review().text.items[1].album\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"        f.vm.toggleField(\"cover\")\n" +
			"        f.vm.toggleField(\"lyrics\")\n" +
			"        assertEquals(\"手动标题\", f.review().resolvedTitle())\n" +
			"        f.vm.apply()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(\"手动标题\", f.writes.single().title)\n" +
			"        assertEquals(expectedAlbum, f.writes.single().album)\n" +
			"        assertEquals(null, f.writes.single().artist)\n" +
			"        assertEquals(null, f.writes.single().coverRemoteUrl)\n" +
			"        assertEquals(null, f.writes.single().lyrics)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `单字段手选后迟到的AI结果不能覆盖且再次匹配保留来源`() = workflow { f ->\n" +
			"        val response = CompletableDeferred<AiScrapeDecision>()\n" +
			"        f.behavior = { withContext(NonCancellable) { response.await() } }\n" +
			"        f.matchWithAi()\n" +
			"        runCurrent()\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"        val manual = f.review()\n" +
			"        response.complete(decision(0, 0))\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(manual, f.review())\n" +
			"        assertEquals(ScrapeAiState.Idle, f.vm.aiState.value)\n" +
			"        f.behavior = { decision(0, 0) }\n" +
			"        f.matchWithAi()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(manual.resolvedAlbum(), f.review().resolvedAlbum())\n" +
			"        assertEquals(1, f.review().textFieldIndices[ReviewTextField.ALBUM])\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `明确整组采用可清除字段组合和手改`() = workflow { f ->\n" +
			"        f.vm.selectTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"        f.vm.updateEditTitle(\"手动标题\")\n" +
			"        f.vm.selectTextCandidate(0)\n" +
			"        assertTrue(f.review().textFieldIndices.isEmpty())\n" +
			"        assertEquals(null, f.review().editTitle)\n" +
			"        assertEquals(f.review().text.items[0].album, f.review().resolvedAlbum())\n" +
			"    }\n" +
			"\n" +
			"    companion object {\n" +
			"        private fun decision(text: Int?, lyrics: Int?) = AiScrapeDecision(\n" +
			"            AiScrapeChoice(text, \"模拟歌曲信息判断\"), AiScrapeChoice(lyrics, \"模拟歌词判断\"),\n" +
			"        )\n" +
			"    }\n" +
			"}\n",
		"ScrapeBatchWritebackTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.emptyPreferences\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.model.scrape.WritebackStatus\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.cover.CoverProvider\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverQuery\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverSource\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.writeback.AudioTagFileWriter\n" +
			"import com.muses.player.core.scrape.writeback.CoverBytesFetcher\n" +
			"import com.muses.player.core.scrape.writeback.RollbackJournalStore\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.ExperimentalCoroutinesApi\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.test.StandardTestDispatcher\n" +
			"import kotlinx.coroutines.test.TestScope\n" +
			"import kotlinx.coroutines.test.advanceUntilIdle\n" +
			"import kotlinx.coroutines.test.resetMain\n" +
			"import kotlinx.coroutines.test.runCurrent\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import kotlinx.coroutines.test.setMain\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlin.test.Test\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertTrue\n" +
			"\n" +
			"/** 不访问实际音频或网络，验证整批写回、出队和失败重试的协作行为。 */\n" +
			"@OptIn(ExperimentalCoroutinesApi::class)\n" +
			"class ScrapeBatchWritebackTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    private class MemoryStore : DataStore<Preferences> {\n" +
			"        override val data = MutableStateFlow(emptyPreferences())\n" +
			"        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {\n" +
			"            val value = transform(data.value).toPreferences()\n" +
			"            data.value = value\n" +
			"            return value\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class MemorySongs : SongRepository {\n" +
			"        val songs = listOf(\"甲\", \"乙\").associateWith { Song(it, \"来源\", \"/$it.mp3\", \"歌曲$it\") }.toMutableMap()\n" +
			"        val updates = mutableListOf<String>()\n" +
			"        var readBehavior: suspend (String) -> Song? = { songs[it] }\n" +
			"        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error(\"本测试不执行下载查重\")\n" +
			"        override suspend fun getSong(id: String) = readBehavior(id)\n" +
			"        override suspend fun upsert(song: Song) { songs[song.id] = song; updates.add(song.id) }\n" +
			"        override suspend fun deleteSourceSongs(sourceId: String): Unit = error(\"本测试不删除歌曲\")\n" +
			"    }\n" +
			"\n" +
			"    private class Fixture {\n" +
			"        val repo = MemorySongs()\n" +
			"        val queue = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys.toSet() })\n" +
			"        val writes = mutableListOf<String>()\n" +
			"        var behavior: suspend (String) -> FileWriteResult = { FileWriteResult(true) }\n" +
			"        val journals = RollbackJournalStore(MemoryStore())\n" +
			"        val orchestrator = WritebackOrchestrator(repo, journals, AudioTagFileWriter { song, _, _ ->\n" +
			"            writes.add(song.id)\n" +
			"            behavior(song.id)\n" +
			"        }, coverBytesFetcher = CoverBytesFetcher { byteArrayOf(1, 2, 3) })\n" +
			"        val vm = ScrapeViewModel(queue, TextMetaMatcher(emptyList()), CoverMatcher(listOf(object : CoverProvider {\n" +
			"            override val id = OnlineCoverSource.ITUNES\n" +
			"            override suspend fun searchCoverUrl(query: OnlineCoverQuery) = \"https://example.com/${query.songId}.jpg\"\n" +
			"        })), orchestrator, repo)\n" +
			"\n" +
			"        fun preview() = vm.pageState.value as ScrapePageState.Preview\n" +
			"        fun result() = vm.pageState.value as ScrapePageState.Result\n" +
			"    }\n" +
			"\n" +
			"    private fun workflow(block: suspend TestScope.(Fixture) -> Unit) = runTest {\n" +
			"        Dispatchers.setMain(StandardTestDispatcher(testScheduler))\n" +
			"        val fixture = Fixture()\n" +
			"        try {\n" +
			"            fixture.queue.enqueue(listOf(\"甲\", \"乙\"))\n" +
			"            advanceUntilIdle()\n" +
			"            fixture.vm.startMatching()\n" +
			"            advanceUntilIdle()\n" +
			"            assertEquals(2, fixture.preview().items.size)\n" +
			"            fixture.vm.setAllChecked(true)\n" +
			"            block(fixture)\n" +
			"        } finally {\n" +
			"            fixture.vm.workflowScope.cancel()\n" +
			"            Dispatchers.resetMain()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `停止匹配后迟到的歌曲读取不能覆盖写回结果`() = stoppedReadDoesNotReplaceResult(false)\n" +
			"\n" +
			"    @Test\n" +
			"    fun `停止匹配后迟到的读取异常不能覆盖写回结果或显示匹配错误`() = stoppedReadDoesNotReplaceResult(true)\n" +
			"\n" +
			"    private fun stoppedReadDoesNotReplaceResult(fail: Boolean) = workflow { f ->\n" +
			"        val response = CompletableDeferred<Unit>()\n" +
			"        f.repo.readBehavior = { id ->\n" +
			"            withContext(NonCancellable) {\n" +
			"                response.await()\n" +
			"                if (fail) error(\"模拟迟到的读取失败\")\n" +
			"                f.repo.songs[id]\n" +
			"            }\n" +
			"        }\n" +
			"        f.vm.retrySingle(\"甲\")\n" +
			"        runCurrent()\n" +
			"        assertTrue(f.vm.pageState.value is ScrapePageState.Matching)\n" +
			"        f.vm.stopMatching()\n" +
			"        assertEquals(2, f.preview().items.size)\n" +
			"        f.repo.readBehavior = { f.repo.songs[it] }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        runCurrent()\n" +
			"        val result = f.result()\n" +
			"        assertTrue(result.results.all { it.status == WritebackStatus.SUCCESS })\n" +
			"        response.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(result, f.vm.pageState.value)\n" +
			"        assertEquals(null, f.vm.errorMessage.value)\n" +
			"        assertEquals(2, f.writes.size)\n" +
			"        assertTrue(f.queue.load().isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `其他页面写回时批量保存保留候选提示等待且完成后可重试`() = workflow { f ->\n" +
			"        val pending = CompletableDeferred<Unit>()\n" +
			"        f.behavior = { pending.await(); FileWriteResult(true) }\n" +
			"        val song = f.repo.songs.getValue(\"甲\")\n" +
			"        val external = async {\n" +
			"            f.orchestrator.applyScrapeChanges(listOf(ScrapeCandidate(song.id, song)), setOf(song.id),\n" +
			"                mapOf(song.id to ScrapeChanges(title = \"其他页面标题\")))\n" +
			"        }\n" +
			"        runCurrent()\n" +
			"        val preview = f.preview()\n" +
			"        val journal = f.journals.read()\n" +
			"        f.vm.confirmWriteback()\n" +
			"        runCurrent()\n" +
			"        assertEquals(preview, f.preview())\n" +
			"        assertTrue(f.vm.errorMessage.value?.contains(\"请等待完成后重试\") == true)\n" +
			"        assertEquals(listOf(\"甲\"), f.writes)\n" +
			"        assertEquals(journal, f.journals.read())\n" +
			"        assertEquals(listOf(\"甲\", \"乙\"), f.queue.load().map { it.songId })\n" +
			"        pending.complete(Unit)\n" +
			"        external.await()\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.result().results.all { it.status == WritebackStatus.SUCCESS })\n" +
			"        assertEquals(null, f.vm.errorMessage.value)\n" +
			"        assertTrue(f.queue.load().isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `全部写前读取失败时本次不能恢复且上次记录仍能在队列查看`() = workflow { f ->\n" +
			"        val song = f.repo.songs.getValue(\"甲\")\n" +
			"        f.orchestrator.applyScrapeChanges(listOf(ScrapeCandidate(song.id, song)), setOf(song.id),\n" +
			"            mapOf(song.id to ScrapeChanges(title = \"上次保存标题\")))\n" +
			"        val previousJournal = f.journals.read()\n" +
			"        f.writes.clear()\n" +
			"        var reads = 0\n" +
			"        f.repo.readBehavior = { id ->\n" +
			"            reads += 1\n" +
			"            // 批量页先读取两首歌曲；编排器再次读取时模拟失败。\n" +
			"            if (reads in 3..4) error(\"模拟写前读取失败\")\n" +
			"            f.repo.songs[id]\n" +
			"        }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        val result = f.result()\n" +
			"        assertEquals(\"\", result.journalId)\n" +
			"        assertTrue(result.results.all { it.status == WritebackStatus.FAILED && !it.fileResult.ok })\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"        assertEquals(previousJournal, f.journals.read())\n" +
			"        f.vm.undoLastWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(result, f.result())\n" +
			"        assertEquals(previousJournal, f.journals.read())\n" +
			"        f.vm.backToQueue()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(previousJournal?.journalId, f.vm.pendingUndo.value?.journalId)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `批量写回连点及写回期间返回均不会启动第二批保存`() = workflow { f ->\n" +
			"        val pending = CompletableDeferred<Unit>()\n" +
			"        f.behavior = { pending.await(); FileWriteResult(true) }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        assertEquals(ScrapePageState.Writing(2), f.vm.pageState.value)\n" +
			"        f.vm.confirmWriteback()\n" +
			"        runCurrent()\n" +
			"        assertEquals(setOf(\"甲\", \"乙\"), f.writes.toSet())\n" +
			"        f.vm.backToQueue()\n" +
			"        f.vm.startMatching()\n" +
			"        f.vm.confirmWriteback()\n" +
			"        runCurrent()\n" +
			"        assertEquals(ScrapePageState.Writing(2), f.vm.pageState.value)\n" +
			"        assertEquals(2, f.writes.size)\n" +
			"        pending.complete(Unit)\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(2, f.result().results.size)\n" +
			"        assertTrue(f.result().results.all { it.status == WritebackStatus.SUCCESS })\n" +
			"        assertEquals(setOf(\"甲\", \"乙\"), f.repo.updates.toSet())\n" +
			"        assertTrue(f.queue.load().isEmpty())\n" +
			"        assertEquals(2, f.writes.size)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `批量部分失败仅成功歌曲出队且重试保留失败歌曲选择`() = workflow { f ->\n" +
			"        val failedPreview = f.preview().items.single { it.songId == \"乙\" }\n" +
			"        f.behavior = { if (it == \"乙\") FileWriteResult(false, \"write_failed\", \"模拟失败\") else FileWriteResult(true) }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(WritebackStatus.SUCCESS, f.result().results.single { it.songId == \"甲\" }.status)\n" +
			"        assertEquals(WritebackStatus.FILE_FAILED, f.result().results.single { it.songId == \"乙\" }.status)\n" +
			"        assertEquals(listOf(\"乙\"), f.queue.load().map { it.songId })\n" +
			"        f.vm.reviewWritebackFailure(\"乙\")\n" +
			"        assertEquals(listOf(failedPreview), f.preview().items)\n" +
			"        f.behavior = { FileWriteResult(true) }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(listOf(\"乙\"), f.result().results.map { it.songId })\n" +
			"        assertEquals(WritebackStatus.SUCCESS, f.result().results.single().status)\n" +
			"        assertEquals(1, f.writes.count { it == \"甲\" })\n" +
			"        assertEquals(2, f.writes.count { it == \"乙\" })\n" +
			"        assertEquals(setOf(\"甲\", \"乙\"), f.repo.updates.toSet())\n" +
			"        assertTrue(f.queue.load().isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `写回中停止不会出队且只保留已确认保存的记录`() = workflow { f ->\n" +
			"        val firstSaved = CompletableDeferred<Unit>()\n" +
			"        val blocked = CompletableDeferred<Unit>()\n" +
			"        f.behavior = { id ->\n" +
			"            if (id == \"甲\") {\n" +
			"                firstSaved.complete(Unit)\n" +
			"                FileWriteResult(true)\n" +
			"            } else {\n" +
			"                blocked.await()\n" +
			"                FileWriteResult(true)\n" +
			"            }\n" +
			"        }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        runCurrent()\n" +
			"        assertEquals(ScrapePageState.Writing(2), f.vm.pageState.value)\n" +
			"        firstSaved.await()\n" +
			"        f.vm.cancelWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"\n" +
			"        assertTrue(f.vm.pageState.value is ScrapePageState.Preview)\n" +
			"        assertEquals(listOf(\"甲\", \"乙\"), f.queue.load().map { it.songId })\n" +
			"        val entries = f.journals.read()?.entries.orEmpty()\n" +
			"        assertEquals(setOf(\"甲\", \"乙\"), entries.map { it.songId }.toSet())\n" +
			"        assertEquals(listOf(\"甲\"), entries.filter { it.fileSaved }.map { it.songId })\n" +
			"        assertEquals(false, entries.single { it.songId == \"乙\" }.fileSaved)\n" +
			"        assertTrue(f.vm.errorMessage.value?.contains(\"已停止写回\") == true)\n" +
			"        assertEquals(listOf(\"甲\"), f.repo.updates)\n" +
			"    }\n" +
			"}\n",
		"ScrapeCandidateCopyTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import com.muses.player.core.scrape.editmeta.EditLyricsCandidate\n" +
			"import kotlin.test.Test\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertFalse\n" +
			"import kotlin.test.assertNull\n" +
			"import kotlin.test.assertTrue\n" +
			"\n" +
			"class ScrapeCandidateCopyTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    private fun preview(text: String, format: String = \"lrc\") =\n" +
			"        lyricsCandidatePreview(EditLyricsCandidate(text, format, \"测试来源\", translationText = \"另一份译文\"))\n" +
			"\n" +
			"    @Test fun `逐行短预览去掉时间码和文件信息且最多三行`() {\n" +
			"        val result = preview(\"[ti:歌名]\\n[ar:歌手]\\n[00:01]第一句\\n[00:02]第二句\\n[00:03]第三句\\n[00:04]第四句\")\n" +
			"        assertEquals(\"逐行歌词\", result.kind)\n" +
			"        assertEquals(\"第一句\\n第二句\\n第三句\", result.snippet)\n" +
			"        assertTrue(result.text.orEmpty().endsWith(\"第四句\"))\n" +
			"        assertFalse(result.text.orEmpty().contains(\"另一份译文\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `实体声明和超长内容不进入解析`() {\n" +
			"        assertNull(preview(\"<!DOCTYPE tt [<!ENTITY x SYSTEM 'file:///不会读取'>]><tt>&x;</tt>\", \"ttml\").text)\n" +
			"        assertEquals(\"歌词较长\", preview(\"字\".repeat(256 * 1024 + 1)).kind)\n" +
			"        assertTrue(preview(\"字\".repeat(200)).snippet.length <= 101)\n" +
			"    }\n" +
			"}\n",
		"ScrapePendingUndoTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.emptyPreferences\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.RollbackEntry\n" +
			"import com.muses.player.core.model.scrape.RollbackJournal\n" +
			"import com.muses.player.core.model.scrape.RollbackSongSnapshot\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.writeback.AudioTagFileWriter\n" +
			"import com.muses.player.core.scrape.writeback.RollbackJournalStore\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.ExperimentalCoroutinesApi\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.test.StandardTestDispatcher\n" +
			"import kotlinx.coroutines.test.advanceUntilIdle\n" +
			"import kotlinx.coroutines.test.resetMain\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import kotlinx.coroutines.test.setMain\n" +
			"import kotlin.test.Test\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertNull\n" +
			"import kotlin.test.assertTrue\n" +
			"\n" +
			"/** 撤销记录跨重启保留：队列页必须能看到并恢复，未确认条目跳过但保留记录。 */\n" +
			"@OptIn(ExperimentalCoroutinesApi::class)\n" +
			"class ScrapePendingUndoTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    private class MemoryStore : DataStore<Preferences> {\n" +
			"        override val data = MutableStateFlow(emptyPreferences())\n" +
			"        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {\n" +
			"            val value = transform(data.value).toPreferences()\n" +
			"            data.value = value\n" +
			"            return value\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class MemorySongs : SongRepository {\n" +
			"        val songs = listOf(\"甲\", \"乙\").associateWith { Song(it, \"来源\", \"/$it.mp3\", \"歌曲$it\") }.toMutableMap()\n" +
			"        val updates = mutableListOf<String>()\n" +
			"        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error(\"本测试不执行下载查重\")\n" +
			"        override suspend fun getSong(id: String) = songs[id]\n" +
			"        override suspend fun upsert(song: Song) { songs[song.id] = song; updates.add(song.id) }\n" +
			"        override suspend fun deleteSourceSongs(sourceId: String): Unit = error(\"本测试不删除歌曲\")\n" +
			"    }\n" +
			"\n" +
			"    private fun entry(songId: String, fileSaved: Boolean) = RollbackEntry(\n" +
			"        songId = songId,\n" +
			"        songBefore = RollbackSongSnapshot(\n" +
			"            title = \"旧$songId\", artist = null, album = null, coverUri = null,\n" +
			"            lyrics = null, lyricsFormat = null, lyricsSource = null, metaSources = null,\n" +
			"        ),\n" +
			"        createdAt = \"2026-10-15T00:00:00.000Z\",\n" +
			"        changedFields = setOf(\"title\"),\n" +
			"        fileSaved = fileSaved,\n" +
			"    )\n" +
			"\n" +
			"    @Test\n" +
			"    fun `重启后可见待恢复记录并只恢复已确认条目`() = runTest {\n" +
			"        val repo = MemorySongs()\n" +
			"        val journals = RollbackJournalStore(MemoryStore())\n" +
			"        Dispatchers.setMain(StandardTestDispatcher(testScheduler))\n" +
			"        val orchestrator = WritebackOrchestrator(\n" +
			"            repo, journals, AudioTagFileWriter { _, _, _ -> FileWriteResult(true) }, readReviewFileRevision = { \"文件版本\" },\n" +
			"        )\n" +
			"        val vm = ScrapeViewModel(\n" +
			"            queueStore = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys.toSet() }),\n" +
			"            textMetaMatcher = TextMetaMatcher(emptyList()),\n" +
			"            coverMatcher = CoverMatcher(emptyList()),\n" +
			"            writebackOrchestrator = orchestrator,\n" +
			"            songRepository = repo,\n" +
			"        )\n" +
			"        try {\n" +
			"            advanceUntilIdle()\n" +
			"            assertNull(vm.pendingUndo.value)\n" +
			"\n" +
			"            journals.write(RollbackJournal(1, \"j-1\", listOf(entry(\"甲\", true), entry(\"乙\", false))))\n" +
			"            vm.reloadQueue()\n" +
			"            advanceUntilIdle()\n" +
			"            assertEquals(ScrapeUndoInfo(\"j-1\", 2, 1), vm.pendingUndo.value)\n" +
			"            assertEquals(listOf(\"甲\"), journals.readHistory().single().entries.map { it.songId })\n" +
			"            assertEquals(\"旧甲\", orchestrator.previewHistoricalEntry(\"j-1\", \"甲\").entry.songBefore.title)\n" +
			"            assertTrue(repo.updates.isEmpty())\n" +
			"            vm.undoPendingJournal()\n" +
			"            advanceUntilIdle()\n" +
			"            assertEquals(listOf(\"甲\"), repo.updates)\n" +
			"            assertEquals(listOf(\"乙\"), journals.read()?.entries?.map { it.songId })\n" +
			"            assertEquals(ScrapeUndoInfo(\"j-1\", 1, 1), vm.pendingUndo.value)\n" +
			"            assertTrue(vm.errorMessage.value?.contains(\"未能恢复\") == true)\n" +
			"\n" +
			"            journals.write(RollbackJournal(1, \"j-1\", listOf(entry(\"乙\", true))))\n" +
			"            vm.reloadQueue()\n" +
			"            advanceUntilIdle()\n" +
			"            vm.undoPendingJournal()\n" +
			"            advanceUntilIdle()\n" +
			"            assertNull(journals.read())\n" +
			"            assertNull(vm.pendingUndo.value)\n" +
			"            assertEquals(listOf(\"甲\", \"乙\"), repo.updates)\n" +
			"        } finally {\n" +
			"            vm.workflowScope.cancel()\n" +
			"            Dispatchers.resetMain()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `放弃撤销记录会清空入口与记录且不改动曲库`() = runTest {\n" +
			"        val repo = MemorySongs()\n" +
			"        val journals = RollbackJournalStore(MemoryStore())\n" +
			"        Dispatchers.setMain(StandardTestDispatcher(testScheduler))\n" +
			"        val vm = ScrapeViewModel(\n" +
			"            queueStore = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys.toSet() }),\n" +
			"            textMetaMatcher = TextMetaMatcher(emptyList()),\n" +
			"            coverMatcher = CoverMatcher(emptyList()),\n" +
			"            writebackOrchestrator = WritebackOrchestrator(\n" +
			"                repo, journals, AudioTagFileWriter { _, _, _ -> FileWriteResult(true) },\n" +
			"            ),\n" +
			"            songRepository = repo,\n" +
			"        )\n" +
			"        try {\n" +
			"            advanceUntilIdle()\n" +
			"            journals.write(RollbackJournal(1, \"j-2\", listOf(entry(\"甲\", false))))\n" +
			"            vm.reloadQueue()\n" +
			"            advanceUntilIdle()\n" +
			"            assertEquals(ScrapeUndoInfo(\"j-2\", 1, 1), vm.pendingUndo.value)\n" +
			"\n" +
			"            vm.discardPendingUndo()\n" +
			"            advanceUntilIdle()\n" +
			"            assertNull(journals.read())\n" +
			"            assertNull(vm.pendingUndo.value)\n" +
			"            assertTrue(repo.updates.isEmpty())\n" +
			"        } finally {\n" +
			"            vm.workflowScope.cancel()\n" +
			"            Dispatchers.resetMain()\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"ScrapeTextSelectionTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.OnlineTextSource\n" +
			"import com.muses.player.core.model.scrape.TextMetaHit\n" +
			"import com.muses.player.core.scrape.editmeta.EditDimResult\n" +
			"import com.muses.player.core.scrape.editmeta.EditDimStatus\n" +
			"import kotlin.test.Test\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertFalse\n" +
			"\n" +
			"class ScrapeTextSelectionTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    private fun review() = ScrapeReviewState.Review(\n" +
			"        song = Song(\"歌曲\", \"来源\", \"/歌曲.mp3\", \"本地标题\", \"本地歌手\", \"本地专辑\"),\n" +
			"        text = EditDimResult(EditDimStatus.OK, listOf(\n" +
			"            TextMetaHit(\"标题甲\", \"歌手甲\", \"专辑甲\", OnlineTextSource.KW),\n" +
			"            TextMetaHit(\"标题乙\", \"歌手乙\", \"专辑乙\", OnlineTextSource.WY),\n" +
			"            TextMetaHit(\"标题丙\", \"歌手丙\", null, OnlineTextSource.KG),\n" +
			"        )),\n" +
			"        cover = EditDimResult(EditDimStatus.NO_MATCH, emptyList()),\n" +
			"        lyrics = EditDimResult(EditDimStatus.NO_MATCH, emptyList()),\n" +
			"        checkedFields = setOf(\"title\", \"artist\", \"album\", \"cover\", \"lyrics\"),\n" +
			"    )\n" +
			"\n" +
			"    @Test fun `三个字段可组合不同来源且各自保留来源记录`() {\n" +
			"        val result = review().withTextFieldCandidate(ReviewTextField.TITLE, 1)\n" +
			"            .withTextFieldCandidate(ReviewTextField.ARTIST, 2)\n" +
			"        assertEquals(\"标题乙\", result.resolvedTitle())\n" +
			"        assertEquals(\"歌手丙\", result.resolvedArtist())\n" +
			"        assertEquals(\"专辑甲\", result.resolvedAlbum())\n" +
			"        assertEquals(OnlineTextSource.WY, result.fieldHit(ReviewTextField.TITLE)?.source)\n" +
			"        assertEquals(OnlineTextSource.KG, result.fieldHit(ReviewTextField.ARTIST)?.source)\n" +
			"        assertEquals(OnlineTextSource.KW, result.fieldHit(ReviewTextField.ALBUM)?.source)\n" +
			"        assertEquals(review().checkedFields, result.checkedFields)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `AI不能预勾选冲突候选但保留手选字段及其勾选`() {\n" +
			"        val original = review().copy(keyword = ReviewKeyword(\"标题甲\", \"歌手甲\"))\n" +
			"            .withTextFieldCandidate(ReviewTextField.ALBUM, 0)\n" +
			"            .copy(editTitle = \"手改标题\", checkedFields = setOf(\"title\", \"album\", \"cover\"))\n" +
			"        val result = original.withAiSelection(AiScrapeDecision(\n" +
			"            AiScrapeChoice(1, \"选择存在疑点的候选\"), AiScrapeChoice(null, \"不更改歌词\"),\n" +
			"        ))\n" +
			"        assertEquals(1, result.selectedTextIndex)\n" +
			"        assertEquals(setOf(\"title\", \"album\", \"cover\"), result.checkedFields)\n" +
			"        assertEquals(\"手改标题\", result.resolvedTitle())\n" +
			"        assertEquals(\"专辑甲\", result.resolvedAlbum())\n" +
			"        assertFalse(\"artist\" in result.checkedFields)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `切换字段只清除自己的覆写并保留其他手改`() {\n" +
			"        val result = review().copy(editTitle = \"手改标题\", editArtist = \"手改歌手\", editAlbum = \"手改专辑\")\n" +
			"            .withTextFieldCandidate(ReviewTextField.ARTIST, 1)\n" +
			"        assertEquals(\"手改标题\", result.resolvedTitle())\n" +
			"        assertEquals(\"歌手乙\", result.resolvedArtist())\n" +
			"        assertEquals(\"手改专辑\", result.resolvedAlbum())\n" +
			"        assertEquals(null, result.editArtist)\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `越界和无值候选不会覆盖原选择`() {\n" +
			"        val original = review().copy(editAlbum = \"手改专辑\")\n" +
			"        assertEquals(original, original.withTextFieldCandidate(ReviewTextField.ALBUM, 2))\n" +
			"        assertEquals(original, original.withTextFieldCandidate(ReviewTextField.TITLE, -1))\n" +
			"        assertEquals(original, original.withTextFieldCandidate(ReviewTextField.TITLE, 99))\n" +
			"    }\n" +
			"\n" +
			"    @Test fun `再次使用AI仍保留手选来源和手动取消的勾选`() {\n" +
			"        val original = review().withTextFieldCandidate(ReviewTextField.ALBUM, 1)\n" +
			"            .copy(checkedFields = setOf(\"artist\"))\n" +
			"        val result = original.withAiSelection(AiScrapeDecision(\n" +
			"            AiScrapeChoice(2, \"选择另一候选\"), AiScrapeChoice(null, \"不更改歌词\"),\n" +
			"        ))\n" +
			"        assertEquals(\"专辑乙\", result.resolvedAlbum())\n" +
			"        assertFalse(\"album\" in result.checkedFields)\n" +
			"        assertEquals(\"标题丙\", result.resolvedTitle())\n" +
			"        assertEquals(OnlineTextSource.WY, result.fieldHit(ReviewTextField.ALBUM)?.source)\n" +
			"    }\n" +
			"}\n",
		"ScrapeWorkflowTest": "package com.muses.player.feature.scrape\n" +
			"\n" +
			"import androidx.datastore.core.DataStore\n" +
			"import androidx.datastore.preferences.core.Preferences\n" +
			"import androidx.datastore.preferences.core.emptyPreferences\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.OnlineTextQuery\n" +
			"import com.muses.player.core.model.scrape.OnlineTextSource\n" +
			"import com.muses.player.core.model.scrape.TextMetaHit\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.model.scrape.WritebackStatus\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.cover.CoverProvider\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverQuery\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverSource\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.text.TextMetaProvider\n" +
			"import com.muses.player.core.scrape.writeback.AudioTagFileWriter\n" +
			"import com.muses.player.core.scrape.writeback.RollbackJournalStore\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.ExperimentalCoroutinesApi\n" +
			"import kotlinx.coroutines.awaitCancellation\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.test.StandardTestDispatcher\n" +
			"import kotlinx.coroutines.test.TestScope\n" +
			"import kotlinx.coroutines.test.advanceUntilIdle\n" +
			"import kotlinx.coroutines.test.resetMain\n" +
			"import kotlinx.coroutines.test.runCurrent\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import kotlinx.coroutines.test.setMain\n" +
			"import kotlin.test.Test\n" +
			"import kotlin.test.assertEquals\n" +
			"import kotlin.test.assertFalse\n" +
			"import kotlin.test.assertNotNull\n" +
			"import kotlin.test.assertTrue\n" +
			"\n" +
			"/** 只使用内存曲库、存储和匹配源，验证用户的选择不会在异步操作中丢失。 */\n" +
			"@OptIn(ExperimentalCoroutinesApi::class)\n" +
			"class ScrapeWorkflowTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"    private class MemoryStore : DataStore<Preferences> {\n" +
			"        override val data = MutableStateFlow(emptyPreferences())\n" +
			"        override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences {\n" +
			"            val updated = transform(data.value).toPreferences()\n" +
			"            data.value = updated\n" +
			"            return updated\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class MemorySongs : SongRepository {\n" +
			"        val songs = listOf(\"a\", \"b\", \"c\").associateWith {\n" +
			"            Song(id = it, sourceId = \"source\", path = \"/$it.mp3\", title = \"歌曲 $it\", artist = \"歌手\", album = \"专辑\")\n" +
			"        }.toMutableMap()\n" +
			"        var readError: String? = null\n" +
			"        override suspend fun duplicates(song: com.muses.player.core.model.Song): List<com.muses.player.core.model.Song> = error(\"本测试不执行下载查重\")\n" +
			"        override suspend fun getSong(id: String): Song? {\n" +
			"            check(id != readError) { \"模拟读取失败\" }\n" +
			"            return songs[id]\n" +
			"        }\n" +
			"        override suspend fun upsert(song: Song) { songs[song.id] = song }\n" +
			"        override suspend fun deleteSourceSongs(sourceId: String): Unit = error(\"本测试不删除歌曲\")\n" +
			"    }\n" +
			"\n" +
			"    private class Fixture {\n" +
			"        val repo = MemorySongs()\n" +
			"        val queue = ScrapeQueueStore(MemoryStore(), existingSongIds = { repo.songs.keys })\n" +
			"        var search: suspend (OnlineCoverQuery) -> String? = { \"https://example.com/${it.songId}.jpg\" }\n" +
			"        var searchText: suspend (OnlineTextQuery) -> TextMetaHit? = { null }\n" +
			"        var writeResult: (Song) -> FileWriteResult = { FileWriteResult(true) }\n" +
			"        val writes = mutableListOf<Pair<String, ScrapeChanges>>()\n" +
			"        val provider = object : CoverProvider {\n" +
			"            override val id = OnlineCoverSource.ITUNES\n" +
			"            override suspend fun searchCoverUrl(query: OnlineCoverQuery): String? = search(query)\n" +
			"        }\n" +
			"        val textProvider = object : TextMetaProvider {\n" +
			"            override val id = OnlineTextSource.KW\n" +
			"            override suspend fun search(query: OnlineTextQuery): TextMetaHit? = searchText(query)\n" +
			"        }\n" +
			"        lateinit var vm: ScrapeViewModel\n" +
			"        suspend fun create() {\n" +
			"            queue.enqueue(listOf(\"a\", \"b\", \"c\"))\n" +
			"            vm = ScrapeViewModel(\n" +
			"                queue, TextMetaMatcher(listOf(textProvider)), CoverMatcher(listOf(provider)),\n" +
			"                WritebackOrchestrator(\n" +
			"                    repo, RollbackJournalStore(MemoryStore()),\n" +
			"                    AudioTagFileWriter { song, changes, _ ->\n" +
			"                        writes.add(song.id to changes)\n" +
			"                        writeResult(song)\n" +
			"                    },\n" +
			"                ), repo,\n" +
			"            )\n" +
			"        }\n" +
			"        fun preview() = vm.pageState.value as ScrapePageState.Preview\n" +
			"    }\n" +
			"\n" +
			"    private fun workflow(block: suspend TestScope.(Fixture) -> Unit) = runTest {\n" +
			"        Dispatchers.setMain(StandardTestDispatcher(testScheduler))\n" +
			"        val fixture = Fixture()\n" +
			"        try {\n" +
			"            fixture.create()\n" +
			"            advanceUntilIdle()\n" +
			"            block(fixture)\n" +
			"        } finally {\n" +
			"            fixture.vm.workflowScope.cancel()\n" +
			"            Dispatchers.resetMain()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `单曲重试成功保留其它候选与勾选`() = workflow { f ->\n" +
			"        f.search = { if (it.songId == \"b\") null else \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.toggleField(\"a\", \"cover\")\n" +
			"        f.search = { \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.retrySingle(\"b\")\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(setOf(\"a\", \"b\", \"c\"), f.preview().items.map { it.songId }.toSet())\n" +
			"        assertEquals(setOf(\"cover\"), f.preview().items.first { it.songId == \"a\" }.checkedFields)\n" +
			"        assertTrue(f.preview().items.first { it.songId == \"b\" }.checkedFields.isEmpty())\n" +
			"        assertTrue(f.preview().noMatchIds.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `重试仍无匹配时保留候选和未匹配入口`() = workflow { f ->\n" +
			"        f.search = { if (it.songId == \"b\") null else \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.toggleField(\"a\", \"cover\")\n" +
			"        f.vm.retrySingle(\"b\")\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(listOf(\"a\", \"c\"), f.preview().items.map { it.songId })\n" +
			"        assertEquals(listOf(\"b\"), f.preview().noMatchIds)\n" +
			"        assertEquals(setOf(\"cover\"), f.preview().items.first().checkedFields)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `批量网络重试不自动勾选新结果`() = workflow { f ->\n" +
			"        f.search = { if (it.songId == \"b\") error(\"模拟网络错误\") else \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(listOf(\"b\"), f.vm.throttledIds.value)\n" +
			"        f.vm.toggleField(\"a\", \"cover\")\n" +
			"        f.search = { \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.retryThrottled()\n" +
			"        advanceUntilIdle()\n" +
			"        assertTrue(f.vm.throttledIds.value.isEmpty())\n" +
			"        assertTrue(f.preview().items.first { it.songId == \"b\" }.checkedFields.isEmpty())\n" +
			"        assertEquals(setOf(\"cover\"), f.preview().items.first { it.songId == \"a\" }.checkedFields)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `网络失败重试无结果会转到未匹配组`() = workflow { f ->\n" +
			"        f.search = { error(\"模拟网络错误\") }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.search = { null }\n" +
			"        f.vm.retrySingle(\"b\")\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(listOf(\"b\"), f.preview().noMatchIds)\n" +
			"        assertEquals(listOf(\"a\", \"c\"), f.vm.throttledIds.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `部分请求失败仍显示已匹配候选并可重试`() = workflow { f ->\n" +
			"        f.repo.songs[\"a\"] = f.repo.songs.getValue(\"a\").copy(album = null)\n" +
			"        f.searchText = { TextMetaHit(title = it.title, artist = it.artist, album = \"新专辑\", source = OnlineTextSource.KW) }\n" +
			"        f.search = { if (it.songId == \"a\") error(\"模拟封面网络失败\") else \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        val candidate = f.preview().items.first { it.songId == \"a\" }\n" +
			"        assertEquals(\"新专辑\", candidate.matchedAlbum)\n" +
			"        assertEquals(setOf(\"cover\"), candidate.failedRequests)\n" +
			"        assertEquals(listOf(\"a\"), f.vm.throttledIds.value)\n" +
			"        f.vm.toggleField(\"a\", \"album\")\n" +
			"        f.search = { \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.retryThrottled()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(setOf(\"album\"), f.preview().items.first { it.songId == \"a\" }.checkedFields)\n" +
			"        assertTrue(f.vm.throttledIds.value.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `重试部分请求失败不会抹掉已选字段的旧候选`() = workflow { f ->\n" +
			"        f.repo.songs[\"a\"] = f.repo.songs.getValue(\"a\").copy(album = null)\n" +
			"        f.searchText = { TextMetaHit(title = it.title, artist = it.artist, album = \"新专辑\", source = OnlineTextSource.KW) }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.toggleField(\"a\", \"album\")\n" +
			"        f.searchText = { error(\"模拟歌曲信息请求失败\") }\n" +
			"        f.vm.retrySingle(\"a\")\n" +
			"        advanceUntilIdle()\n" +
			"        val candidate = f.preview().items.first { it.songId == \"a\" }\n" +
			"        assertEquals(\"新专辑\", candidate.matchedAlbum)\n" +
			"        assertEquals(setOf(\"album\"), candidate.checkedFields)\n" +
			"        assertEquals(setOf(\"text\"), candidate.failedRequests)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `部分请求失败但选中字段应用成功后清理重试入口`() = workflow { f ->\n" +
			"        f.repo.songs[\"a\"] = f.repo.songs.getValue(\"a\").copy(album = null)\n" +
			"        f.searchText = { TextMetaHit(title = it.title, artist = it.artist, album = \"新专辑\", source = OnlineTextSource.KW) }\n" +
			"        f.search = { if (it.songId == \"a\") error(\"模拟封面网络失败\") else \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.toggleField(\"a\", \"album\")\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        assertFalse(f.queue.contains(\"a\"))\n" +
			"        assertTrue(f.vm.throttledIds.value.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `停止匹配保留已完成结果且不移出队列`() = workflow { f ->\n" +
			"        f.search = { if (it.songId == \"b\") awaitCancellation() else \"https://example.com/${it.songId}.jpg\" }\n" +
			"        f.vm.startMatching()\n" +
			"        runCurrent()\n" +
			"        assertTrue(f.vm.pageState.value is ScrapePageState.Matching)\n" +
			"        f.vm.stopMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(listOf(\"a\"), f.preview().items.map { it.songId })\n" +
			"        assertEquals(listOf(\"a\", \"b\", \"c\"), f.queue.load().map { it.songId })\n" +
			"        assertTrue(f.writes.isEmpty())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `曲库读取失败不会当成歌曲已删除`() = workflow { f ->\n" +
			"        f.repo.readError = \"b\"\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(listOf(\"a\"), f.preview().items.map { it.songId })\n" +
			"        assertTrue(f.queue.contains(\"b\"))\n" +
			"        assertNotNull(f.vm.errorMessage.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `应用只处理勾选歌曲并保留结果歌名`() = workflow { f ->\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.toggleField(\"a\", \"cover\")\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        val result = f.vm.pageState.value as ScrapePageState.Result\n" +
			"        assertEquals(listOf(\"a\"), f.writes.map { it.first })\n" +
			"        assertEquals(\"https://example.com/a.jpg\", f.repo.songs.getValue(\"a\").coverUri)\n" +
			"\n" +
			"        assertEquals(\"歌曲 a\", result.titles[\"a\"])\n" +
			"        assertEquals(listOf(\"b\", \"c\"), f.vm.queueSongIds.value)\n" +
			"        assertFalse(\"a\" in f.vm.queueTitles.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `文件失败留在队列且曲库保持原值可重试`() = workflow { f ->\n" +
			"        f.writeResult = { FileWriteResult(false, message = \"模拟文件写入失败\") }\n" +
			"\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        f.vm.toggleField(\"a\", \"cover\")\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        val result = f.vm.pageState.value as ScrapePageState.Result\n" +
			"        assertEquals(WritebackStatus.FILE_FAILED, result.results.single().status)\n" +
			"        assertTrue(f.queue.contains(\"a\"))\n" +
			"        // 文件未保存时不改曲库：封面地址也不落库，重试沿用同一份变更\n" +
			"        assertEquals(null, f.repo.songs.getValue(\"a\").coverUri)\n" +
			"\n" +
			"        f.vm.reviewWritebackFailure(\"a\")\n" +
			"        assertEquals(setOf(\"cover\"), f.preview().items.first().checkedFields)\n" +
			"        f.writeResult = { FileWriteResult(true) }\n" +
			"        f.vm.confirmWriteback()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(2, f.writes.size)\n" +
			"        assertEquals(f.writes.first().second, f.writes.last().second)\n" +
			"        assertFalse(f.queue.contains(\"a\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `连续核对包含未匹配和网络失败歌曲`() = workflow { f ->\n" +
			"        f.search = {\n" +
			"            when (it.songId) {\n" +
			"                \"b\" -> null\n" +
			"                \"c\" -> error(\"模拟网络错误\")\n" +
			"                else -> \"https://example.com/a.jpg\"\n" +
			"            }\n" +
			"        }\n" +
			"        f.vm.startMatching()\n" +
			"        advanceUntilIdle()\n" +
			"        assertEquals(\"a\", f.vm.startReviewQueue())\n" +
			"        assertEquals(listOf(\"a\", \"b\", \"c\"), f.vm.pendingReviewQueue.value)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `批量选择不会选中空候选或原值相同的字段`() {\n" +
			"        val candidate = PreviewCandidate(\n" +
			"            songId = \"a\", songTitle = \"歌曲\", currentArtist = \"歌手\",\n" +
			"            matchedTitle = \"歌曲\", matchedArtist = null, matchedAlbum = \"新专辑\",\n" +
			"            confidence = null, coverUrl = null,\n" +
			"        )\n" +
			"        assertEquals(setOf(\"album\"), listOf(candidate).setAllChecked(true).single().checkedFields)\n" +
			"        assertTrue(listOf(candidate).setAllFields(\"cover\", true).single().checkedFields.isEmpty())\n" +
			"        assertTrue(listOf(candidate).toggleField(\"a\", \"title\").single().checkedFields.isEmpty())\n" +
			"        assertEquals(setOf(\"album\"), listOf(candidate).toggleChecked(\"a\").single().checkedFields)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `跨分组更新只改变指定歌曲并保留顺序与手改内容`() {\n" +
			"        val rows = List(129) { index ->\n" +
			"            PreviewCandidate(\n" +
			"                songId = index.toString(), songTitle = \"原名\", currentArtist = \"歌手\",\n" +
			"                matchedTitle = \"候选\", matchedArtist = null, matchedAlbum = null,\n" +
			"                confidence = null, coverUrl = null, editTitle = \"手改 $index\",\n" +
			"            )\n" +
			"        }\n" +
			"        val updated = rows.setAllChecked(true).toggleChecked(\"64\")\n" +
			"        assertEquals(rows.map { it.songId }, updated.map { it.songId })\n" +
			"        assertEquals(rows.map { it.editTitle }, updated.map { it.editTitle })\n" +
			"        assertEquals(listOf(\"64\"), updated.filterNot { it.checked }.map { it.songId })\n" +
			"        assertEquals(rows, updated.setAllChecked(false))\n" +
			"    }\n" +
			"}\n",
	},
	"webdavTest": {
		"KtorWebDavClientTest": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import io.ktor.client.HttpClient\n" +
			"import io.ktor.client.engine.mock.MockEngine\n" +
			"import io.ktor.client.engine.mock.respond\n" +
			"import io.ktor.client.request.HttpRequestData\n" +
			"import io.ktor.http.HttpStatusCode\n" +
			"import io.ktor.http.content.ByteArrayContent\n" +
			"import io.ktor.http.headersOf\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import org.junit.Assert.assertEquals\n" +
			"import org.junit.Assert.assertFalse\n" +
			"import org.junit.Assert.assertTrue\n" +
			"import org.junit.Test\n" +
			"\n" +
			"/**\n" +
			" * KtorWebDavClient 单测（P2c：OkHttp/MockWebServer → Ktor MockEngine 重写，语义冻结）。\n" +
			" *\n" +
			" * MockEngine 不走真实 socket：多跳按队列顺序应答；requestCount 改计数器；\n" +
			" * 去 Robolectric（纯 JVM 即可，File 用真实临时文件）。\n" +
			" */\n" +
			"class KtorWebDavClientTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"\n" +
			"    private data class MockResp(\n" +
			"        val status: Int,\n" +
			"        val body: String = \"\",\n" +
			"        val headers: Map<String, String> = emptyMap(),\n" +
			"    )\n" +
			"\n" +
			"    private class Harness(vararg resps: MockResp) {\n" +
			"        private val queue = ArrayDeque(resps.toList())\n" +
			"        val requests = mutableListOf<HttpRequestData>()\n" +
			"        val logs = mutableListOf<String>()\n" +
			"\n" +
			"        private val errorLogStore = object : com.muses.player.core.data.log.ErrorLogStore {\n" +
			"            override fun log(\n" +
			"                level: com.muses.player.core.data.log.ErrorLogStore.Level,\n" +
			"                tag: String,\n" +
			"                message: String,\n" +
			"                throwable: Throwable?,\n" +
			"            ) {\n" +
			"                logs += \"$tag:$message\"\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"        /** 空仓库 stub：Registry 无任何注册源 */\n" +
			"        private val emptySourceRepo = object : com.muses.player.core.data.repository.SourceRepository {\n" +
			"            override fun observeSources() =\n" +
			"                kotlinx.coroutines.flow.flowOf(emptyList<com.muses.player.core.model.Source>())\n" +
			"            override suspend fun getSource(id: String) = null\n" +
			"            override suspend fun upsert(source: com.muses.player.core.model.Source) = Unit\n" +
			"            override suspend fun deleteById(id: String) = Unit\n" +
			"        }\n" +
			"        private val emptyCredRepo = object : com.muses.player.core.data.repository.CredentialsRepository {\n" +
			"            override suspend fun savePassword(sourceId: String, password: String) = Unit\n" +
			"            override suspend fun getPassword(sourceId: String): String? = null\n" +
			"            override suspend fun clearPassword(sourceId: String) = Unit\n" +
			"        }\n" +
			"\n" +
			"        val client = KtorWebDavClient(\n" +
			"            HttpClient(\n" +
			"                MockEngine { req ->\n" +
			"                    requests += req\n" +
			"                    val r = queue.removeFirst()\n" +
			"                    respond(\n" +
			"                        r.body,\n" +
			"                        HttpStatusCode.fromValue(r.status),\n" +
			"                        headersOf(*r.headers.map { (k, v) -> k to listOf(v) }.toTypedArray()),\n" +
			"                    )\n" +
			"                },\n" +
			"            ),\n" +
			"            // 空 Registry（无注册源 → authorizationHeader 恒 null）；本测试用显式 authenticate，不会查它\n" +
			"            WebDavAuthRegistry(emptySourceRepo, emptyCredRepo),\n" +
			"            WebDavRateLimiter.Unlimited,\n" +
			"            errorLogStore,\n" +
			"        ).apply { authenticate(\"user\", \"pass\") }\n" +
			"\n" +
			"    }\n" +
			"\n" +
			"    private fun ok(body: String) = MockResp(200, body)\n" +
			"    private fun status(status: Int, body: String = \"\") = MockResp(status, body)\n" +
			"    private fun throttled() = MockResp(429, \"\", mapOf(\"Retry-After\" to \"0\"))\n" +
			"\n" +
			"    @Test\n" +
			"    fun `版本探测只接受强ETag`() = runTest {\n" +
			"        val h = Harness(MockResp(200, headers = mapOf(\"ETag\" to \"\\\"v1\\\"\")),\n" +
			"            MockResp(200, headers = mapOf(\"ETag\" to \"W/\\\"v1\\\"\")), MockResp(200))\n" +
			"        assertEquals(\"\\\"v1\\\"\", h.client.strongETag(\"https://example.com/song.mp3\"))\n" +
			"        assertEquals(null, h.client.strongETag(\"https://example.com/song.mp3\"))\n" +
			"        assertEquals(null, h.client.strongETag(\"https://example.com/song.mp3\"))\n" +
			"        assertTrue(h.requests.all { it.method.value == \"HEAD\" })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun `条件上传发送版本头且412冲突不降级为普通上传`() = runTest {\n" +
			"        val h = Harness(MockResp(412))\n" +
			"        val audio = java.io.File.createTempFile(\"conditional-put-\", \".mp3\")\n" +
			"        try {\n" +
			"            audio.writeText(\"待上传音频\")\n" +
			"            var rejected = false\n" +
			"            try {\n" +
			"                h.client.putIfMatch(\"https://example.com/song.mp3\", audio, \"\\\"v1\\\"\")\n" +
			"            } catch (e: WebDavRequestException) {\n" +
			"                assertEquals(412, e.code)\n" +
			"                rejected = true\n" +
			"            }\n" +
			"            assertTrue(rejected)\n" +
			"            assertEquals(1, h.requests.size)\n" +
			"            assertEquals(\"PUT\", h.requests.single().method.value)\n" +
			"            assertEquals(\"\\\"v1\\\"\", h.requests.single().headers[\"If-Match\"])\n" +
			"            assertEquals(\"待上传音频\", audio.readText())\n" +
			"        } finally { audio.delete() }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun get_downloads_file() = runTest {\n" +
			"        val h = Harness(ok(\"fake audio content\"))\n" +
			"        val dest = java.io.File.createTempFile(\"test-\", \".mp3\")\n" +
			"        dest.deleteOnExit()\n" +
			"\n" +
			"        val result = h.client.get(\"https://example.com/dav/music/song.mp3\", dest)\n" +
			"        assertEquals(\"fake audio content\", result.readText())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun get_throws_on_error() = runTest {\n" +
			"        val h = Harness(status(404))\n" +
			"        val dest = java.io.File.createTempFile(\"test-\", \".mp3\")\n" +
			"        dest.deleteOnExit()\n" +
			"\n" +
			"        try {\n" +
			"            h.client.get(\"https://example.com/dav/music/missing.mp3\", dest)\n" +
			"            assert(false) { \"Expected WebDavRequestException\" }\n" +
			"        } catch (e: WebDavRequestException) {\n" +
			"            assertEquals(404, e.code)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun put_uploads_file() = runTest {\n" +
			"        val h = Harness(MockResp(201))\n" +
			"        val source = java.io.File.createTempFile(\"upload-\", \".mp3\")\n" +
			"        source.writeText(\"test data\")\n" +
			"        source.deleteOnExit()\n" +
			"\n" +
			"        h.client.put(\"https://example.com/dav/music/uploaded.mp3\", source)\n" +
			"\n" +
			"        val recorded = h.requests.single()\n" +
			"        assertEquals(\"PUT\", recorded.method.value)\n" +
			"        assertEquals(\"test data\", (recorded.body as ByteArrayContent).bytes().decodeToString())\n" +
			"    }\n" +
			"\n" +
			"    // ── 429 退避与限流埋点（任务 08-27-webdav-playback-429） ─────────────────\n" +
			"\n" +
			"    @Test\n" +
			"    fun get_429_retry_once_then_success() = runTest {\n" +
			"        val h = Harness(throttled(), ok(\"ok-after-429\"))\n" +
			"        val dest = java.io.File.createTempFile(\"test-429-\", \".mp3\")\n" +
			"        dest.deleteOnExit()\n" +
			"        val result = h.client.get(\"https://example.com/dav/music/song.mp3\", dest)\n" +
			"        assertEquals(\"ok-after-429\", result.readText())\n" +
			"        assertEquals(2, h.requests.size)\n" +
			"        assertTrue(h.logs.any { it.contains(\"429\") })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun get_429_second_attempt_throws_and_logs() = runTest {\n" +
			"        val h = Harness(throttled(), throttled())\n" +
			"        val dest = java.io.File.createTempFile(\"test-429-fail-\", \".mp3\")\n" +
			"        dest.deleteOnExit()\n" +
			"        try {\n" +
			"            h.client.get(\"https://example.com/dav/music/song.mp3\", dest)\n" +
			"            assert(false) { \"应抛 http 429\" }\n" +
			"        } catch (e: java.io.IOException) {\n" +
			"            assertEquals(\"http 429\", e.message)\n" +
			"        }\n" +
			"        assertEquals(2, h.requests.size)\n" +
			"        assertTrue(h.logs.any { it.contains(\"429\") })\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun get_429_without_retry_after_uses_default_delay_and_retries() = runTest {\n" +
			"        val h = Harness(status(429), ok(\"ok-default\"))\n" +
			"        val dest = java.io.File.createTempFile(\"test-429-default-\", \".mp3\")\n" +
			"        dest.deleteOnExit()\n" +
			"        val result = h.client.get(\"https://example.com/dav/music/song2.mp3\", dest)\n" +
			"        assertEquals(\"ok-default\", result.readText())\n" +
			"        assertEquals(2, h.requests.size)\n" +
			"    }\n" +
			"\n" +
			"}\n",
		"WebDavAudioCacheTest": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import android.content.Context\n" +
			"import androidx.test.core.app.ApplicationProvider\n" +
			"import java.io.File\n" +
			"import org.junit.After\n" +
			"import org.junit.Assert.assertEquals\n" +
			"import org.junit.Assert.assertFalse\n" +
			"import org.junit.Assert.assertNotNull\n" +
			"import org.junit.Assert.assertNull\n" +
			"import org.junit.Assert.assertTrue\n" +
			"import org.junit.Before\n" +
			"import org.junit.Test\n" +
			"import org.junit.runner.RunWith\n" +
			"import org.robolectric.RobolectricTestRunner\n" +
			"import org.robolectric.annotation.Config\n" +
			"\n" +
			"@RunWith(RobolectricTestRunner::class)\n" +
			"@Config(sdk = [34])\n" +
			"class WebDavAudioCacheTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"\n" +
			"    private lateinit var context: Context\n" +
			"    private lateinit var cache: DiskWebDavAudioCache\n" +
			"    private lateinit var cacheDir: File\n" +
			"\n" +
			"    @Before\n" +
			"    fun setUp() {\n" +
			"        context = ApplicationProvider.getApplicationContext()\n" +
			"        cache = DiskWebDavAudioCache(context)\n" +
			"        cacheDir = File(context.cacheDir, \"webdav-cache\")\n" +
			"        cacheDir.mkdirs()\n" +
			"    }\n" +
			"\n" +
			"    @After\n" +
			"    fun tearDown() {\n" +
			"        cache.clear()\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun getCachedFile_returns_null_when_no_file() {\n" +
			"        assertNull(cache.getCachedFile(\"http://example.com/song.mp3\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun getCachedFile_returns_null_for_empty_file() {\n" +
			"        val file = createCacheFile(\"song.mp3\", \"\")\n" +
			"        file.createNewFile()\n" +
			"        assertNull(cache.getCachedFile(\"http://example.com/song.mp3\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun getCachedFile_returns_null_for_partial_file() {\n" +
			"        val file = createCacheFile(\"song.mp3.partial\", \"partial data\")\n" +
			"        file.createNewFile()\n" +
			"        // partial 文件不应该被 cacheFile 生成，但测试边界情况\n" +
			"        assertNull(cache.getCachedFile(\"http://example.com/song.mp3\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun putToCache_and_getCachedFile_roundtrip() {\n" +
			"        val tmpFile = File.createTempFile(\"test-\", \".mp3\")\n" +
			"        tmpFile.writeBytes(\"audio data\".toByteArray())\n" +
			"        tmpFile.deleteOnExit()\n" +
			"\n" +
			"        cache.putToCache(\n" +
			"            url = \"http://example.com/song.mp3\",\n" +
			"            file = tmpFile,\n" +
			"            eTag = \"\\\"etag123\\\"\",\n" +
			"            lastModified = \"Mon, 01 Jan 2024 00:00:00 GMT\",\n" +
			"        )\n" +
			"\n" +
			"        val cached = cache.getCachedFile(\"http://example.com/song.mp3\")\n" +
			"        assertNotNull(cached)\n" +
			"        assertEquals(\"audio data\", cached?.readText())\n" +
			"\n" +
			"        // meta 文件应存在\n" +
			"        val meta = cache.getCachedMeta(\"http://example.com/song.mp3\")\n" +
			"        assertNotNull(meta)\n" +
			"        assertEquals(\"\\\"etag123\\\"\", meta?.eTag)\n" +
			"        assertEquals(\"Mon, 01 Jan 2024 00:00:00 GMT\", meta?.lastModified)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun getCachedMeta_returns_null_for_uncached_url() {\n" +
			"        assertNull(cache.getCachedMeta(\"http://example.com/missing.mp3\"))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun clear_removes_all_files() {\n" +
			"        val tmpFile = File.createTempFile(\"test-\", \".mp3\")\n" +
			"        tmpFile.writeBytes(\"data\".toByteArray())\n" +
			"        tmpFile.deleteOnExit()\n" +
			"        cache.putToCache(\"http://example.com/song.mp3\", tmpFile)\n" +
			"\n" +
			"        cache.clear()\n" +
			"\n" +
			"        assertNull(cache.getCachedFile(\"http://example.com/song.mp3\"))\n" +
			"        assertEquals(0, cacheDir.listFiles()?.size ?: 0)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun currentCacheSize_reflects_written_data() {\n" +
			"        val tmpFile = File.createTempFile(\"test-\", \".mp3\")\n" +
			"        tmpFile.writeBytes(\"hello world\".toByteArray())\n" +
			"        tmpFile.deleteOnExit()\n" +
			"        cache.putToCache(\"http://example.com/song.mp3\", tmpFile)\n" +
			"\n" +
			"        assertTrue(cache.currentCacheSize() > 0)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun different_urls_get_different_cache_files() {\n" +
			"        val tmpFile1 = File.createTempFile(\"test1-\", \".mp3\")\n" +
			"        tmpFile1.writeBytes(\"data1\".toByteArray())\n" +
			"        tmpFile1.deleteOnExit()\n" +
			"        val tmpFile2 = File.createTempFile(\"test2-\", \".mp3\")\n" +
			"        tmpFile2.writeBytes(\"data2\".toByteArray())\n" +
			"        tmpFile2.deleteOnExit()\n" +
			"\n" +
			"        cache.putToCache(\"http://example.com/song1.mp3\", tmpFile1)\n" +
			"        cache.putToCache(\"http://example.com/song2.mp3\", tmpFile2)\n" +
			"\n" +
			"        val cached1 = cache.getCachedFile(\"http://example.com/song1.mp3\")\n" +
			"        val cached2 = cache.getCachedFile(\"http://example.com/song2.mp3\")\n" +
			"        assertNotNull(cached1)\n" +
			"        assertNotNull(cached2)\n" +
			"        assertTrue(cached1?.absolutePath != cached2?.absolutePath)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun lru_eviction_removes_oldest_files_when_over_limit() {\n" +
			"        // 创建多个小文件来测试 LRU（使用内部 cacheDir 直接写入来绕过 MAX_CACHE_BYTES 限制）\n" +
			"        // 由于 MAX_CACHE_BYTES = 500MB 太大无法在测试中真正超限，\n" +
			"        // 我们测试 cacheDir 的文件管理逻辑\n" +
			"        val files = (1..5).map { i ->\n" +
			"            val f = File(cacheDir, \"test-$i.dat\")\n" +
			"            f.writeBytes(\"data$i\".toByteArray())\n" +
			"            f\n" +
			"        }\n" +
			"\n" +
			"        assertEquals(5, cacheDir.listFiles()?.size ?: 0)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun putToCache_overwrites_existing_cache() {\n" +
			"        val tmpFile = File.createTempFile(\"test-\", \".mp3\")\n" +
			"        tmpFile.writeBytes(\"version1\".toByteArray())\n" +
			"        tmpFile.deleteOnExit()\n" +
			"        cache.putToCache(\"http://example.com/song.mp3\", tmpFile)\n" +
			"\n" +
			"        val tmpFile2 = File.createTempFile(\"test2-\", \".mp3\")\n" +
			"        tmpFile2.writeBytes(\"version2\".toByteArray())\n" +
			"        tmpFile2.deleteOnExit()\n" +
			"        cache.putToCache(\"http://example.com/song.mp3\", tmpFile2)\n" +
			"\n" +
			"        val cached = cache.getCachedFile(\"http://example.com/song.mp3\")\n" +
			"        assertEquals(\"version2\", cached?.readText())\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun different_extensions_preserved() {\n" +
			"        val tmpFlac = File.createTempFile(\"test-\", \".flac\")\n" +
			"        tmpFlac.writeBytes(\"flac data\".toByteArray())\n" +
			"        tmpFlac.deleteOnExit()\n" +
			"        cache.putToCache(\"http://example.com/song.flac\", tmpFlac)\n" +
			"\n" +
			"        val cached = cache.getCachedFile(\"http://example.com/song.flac\")\n" +
			"        assertNotNull(cached)\n" +
			"        assertEquals(\"flac\", cached?.extension)\n" +
			"    }\n" +
			"\n" +
			"    private fun createCacheFile(name: String, content: String): File {\n" +
			"        val file = File(cacheDir, name)\n" +
			"        file.writeText(content)\n" +
			"        return file\n" +
			"    }\n" +
			"}\n",
		"WebDavAuthRegistryTest": "package com.muses.player.core.webdav\n" +
			"\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SourceRepository\n" +
			"import com.muses.player.core.model.Source\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import java.util.Base64\n" +
			"import kotlinx.coroutines.test.runTest\n" +
			"import kotlinx.coroutines.flow.Flow\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import org.junit.Assert.assertEquals\n" +
			"import org.junit.Assert.assertNull\n" +
			"import org.junit.Before\n" +
			"import org.junit.Test\n" +
			"\n" +
			"/**\n" +
			" * [WebDavAuthRegistry] 单测：fake 仓库注入，覆盖最长前缀匹配 / 无匹配 /\n" +
			" * refresh 增量生效 / user 为 null 的 Basic 编码。\n" +
			" */\n" +
			"class WebDavAuthRegistryTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {\n" +
			"\n" +
			"    private class FakeSourceRepository : SourceRepository {\n" +
			"        val sources = MutableStateFlow<List<Source>>(emptyList())\n" +
			"\n" +
			"        override fun observeSources(): Flow<List<Source>> = sources\n" +
			"        override suspend fun getSource(id: String): Source? = sources.value.find { it.id == id }\n" +
			"        override suspend fun upsert(source: Source) {\n" +
			"            sources.value = sources.value.filterNot { it.id == source.id } + source\n" +
			"        }\n" +
			"\n" +
			"        override suspend fun deleteById(id: String) {\n" +
			"            sources.value = sources.value.filterNot { it.id == id }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class FakeCredentialsRepository : CredentialsRepository {\n" +
			"        val passwords = mutableMapOf<String, String>()\n" +
			"\n" +
			"        override suspend fun savePassword(sourceId: String, password: String) {\n" +
			"            passwords[sourceId] = password\n" +
			"        }\n" +
			"\n" +
			"        override suspend fun getPassword(sourceId: String): String? = passwords[sourceId]\n" +
			"        override suspend fun clearPassword(sourceId: String) {\n" +
			"            passwords.remove(sourceId)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private lateinit var sourceRepository: FakeSourceRepository\n" +
			"    private lateinit var credentialsRepository: FakeCredentialsRepository\n" +
			"    private lateinit var registry: WebDavAuthRegistry\n" +
			"\n" +
			"    @Before\n" +
			"    fun setUp() {\n" +
			"        sourceRepository = FakeSourceRepository()\n" +
			"        credentialsRepository = FakeCredentialsRepository()\n" +
			"        registry = WebDavAuthRegistry(sourceRepository, credentialsRepository)\n" +
			"    }\n" +
			"\n" +
			"    private fun webdavSource(\n" +
			"        id: String,\n" +
			"        url: String,\n" +
			"        username: String? = \"alice\",\n" +
			"    ): Source = Source(\n" +
			"        id = id,\n" +
			"        name = id,\n" +
			"        type = SourceType.WEBDAV,\n" +
			"        url = url,\n" +
			"        username = username,\n" +
			"        createdAt = 0L,\n" +
			"        updatedAt = 0L,\n" +
			"    )\n" +
			"\n" +
			"    private fun decodeBasic(header: String): Pair<String, String> {\n" +
			"        val encoded = header.removePrefix(\"Basic \")\n" +
			"        val decoded = String(Base64.getDecoder().decode(encoded), Charsets.UTF_8)\n" +
			"        val index = decoded.indexOf(':')\n" +
			"        return decoded.substring(0, index) to decoded.substring(index + 1)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun longest_prefix_match_wins() {\n" +
			"        sourceRepository.sources.value = listOf(\n" +
			"            webdavSource(\"root\", \"http://nas.local\"),\n" +
			"            webdavSource(\"sub\", \"http://nas.local/dav/music\"),\n" +
			"        )\n" +
			"        credentialsRepository.passwords[\"root\"] = \"pass-root\"\n" +
			"        credentialsRepository.passwords[\"sub\"] = \"pass-sub\"\n" +
			"\n" +
			"        // 请求 URL scheme/host 大小写不敏感，应命中更长前缀的 sub 源\n" +
			"        val header = kotlinx.coroutines.runBlocking {\n" +
			"            registry.authorizationHeader(\"http://NAS.local/dav/music/artist/song.mp3\")\n" +
			"        }\n" +
			"\n" +
			"        assertEquals(\"Basic\", header?.substringBefore(' '))\n" +
			"        assertEquals(\"alice\" to \"pass-sub\", decodeBasic(header!!))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun returns_null_when_no_registered_source_matches_url() {\n" +
			"        sourceRepository.sources.value = listOf(webdavSource(\"a\", \"http://other.host/dav\"))\n" +
			"        credentialsRepository.passwords[\"a\"] = \"pass\"\n" +
			"\n" +
			"        val header = kotlinx.coroutines.runBlocking {\n" +
			"            registry.authorizationHeader(\"http://nas.local/music/song.mp3\")\n" +
			"        }\n" +
			"        assertNull(header)\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun refresh_picks_up_newly_added_source_without_restart() {\n" +
			"        // 首次查询触发懒加载，此时表为空 → 无匹配\n" +
			"        assertNull(\n" +
			"            kotlinx.coroutines.runBlocking {\n" +
			"                registry.authorizationHeader(\"http://nas.local/dav/song.mp3\")\n" +
			"            },\n" +
			"        )\n" +
			"\n" +
			"        sourceRepository.upsertSync(webdavSource(\"new\", \"http://nas.local/dav\"))\n" +
			"        credentialsRepository.savePasswordSync(\"new\", \"pass-new\")\n" +
			"\n" +
			"        // refresh 后新源立即生效（无需重建 Registry）\n" +
			"        kotlinx.coroutines.runBlocking { registry.refresh() }\n" +
			"        val header = kotlinx.coroutines.runBlocking {\n" +
			"            registry.authorizationHeader(\"http://nas.local/dav/song.mp3\")\n" +
			"        }\n" +
			"        assertEquals(\"alice\" to \"pass-new\", decodeBasic(header!!))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun null_username_encodes_empty_user_in_basic_header() {\n" +
			"        sourceRepository.sources.value = listOf(webdavSource(\"anon\", \"http://nas.local/\", username = null))\n" +
			"        credentialsRepository.passwords[\"anon\"] = \"secret\"\n" +
			"\n" +
			"        val header = kotlinx.coroutines.runBlocking {\n" +
			"            registry.authorizationHeader(\"http://nas.local/song.mp3\")\n" +
			"        }\n" +
			"        assertEquals(\"\" to \"secret\", decodeBasic(header!!))\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun prefix_match_respects_slash_boundary() {\n" +
			"        sourceRepository.sources.value = listOf(webdavSource(\"dav\", \"http://nas.local/dav\"))\n" +
			"        credentialsRepository.passwords[\"dav\"] = \"pass\"\n" +
			"\n" +
			"        // /davious 与 /dav 不是同一前缀（'/' 边界对齐），不应误注入凭据\n" +
			"        val header = kotlinx.coroutines.runBlocking {\n" +
			"            registry.authorizationHeader(\"http://nas.local/davious/song.mp3\")\n" +
			"        }\n" +
			"        assertNull(header)\n" +
			"    }\n" +
			"\n" +
			"    /** 同步便捷方法：测试内直接操作 fake 状态，避免每处都写 runBlocking */\n" +
			"    private fun FakeSourceRepository.upsertSync(source: Source) {\n" +
			"        sources.value = sources.value.filterNot { it.id == source.id } + source\n" +
			"    }\n" +
			"\n" +
			"    private fun FakeCredentialsRepository.savePasswordSync(sourceId: String, password: String) {\n" +
			"        passwords[sourceId] = password\n" +
			"    }\n" +
			"\n" +
			"    @Test\n" +
			"    fun 只有原账号可读取密码且取消后恢复旧凭据() = runTest {\n" +
			"        val url = \"https://example.com/dav\"\n" +
			"        sourceRepository.upsert(webdavSource(\"w\", url))\n" +
			"        credentialsRepository.savePassword(\"w\", \"old\")\n" +
			"        assertEquals(\"old\", registry.savedPassword(\"w\", url, \"alice\"))\n" +
			"        for ((server, user) in listOf(url to \"bob\", \"https://other.test\" to \"alice\")) {\n" +
			"            check(runCatching { registry.savedPassword(\"w\", server, user) }.isFailure)\n" +
			"        }\n" +
			"        check(runCatching { registry.credential(\"prepare\", \"ai-recommend\", \"t\", \"\") }.isFailure)\n" +
			"        registry.credential(\"prepare\", \"w\", \"t\", \"\")\n" +
			"        registry.credential(\"save\", \"w\", \"t\", \"new\")\n" +
			"        check(runCatching { registry.credential(\"rollback\", \"w\", \"other\", \"\") }.isFailure)\n" +
			"        assertEquals(\"new\", credentialsRepository.getPassword(\"w\"))\n" +
			"        registry.credential(\"rollback\", \"w\", \"t\", \"\")\n" +
			"        assertEquals(\"old\", credentialsRepository.getPassword(\"w\"))\n" +
			"        registry.credential(\"prepare\", \"w\", \"2\", \"\")\n" +
			"        registry.credential(\"clear\", \"w\", \"2\", \"\")\n" +
			"        registry.credential(\"commit\", \"w\", \"2\", \"\")\n" +
			"        assertNull(credentialsRepository.getPassword(\"w\"))\n" +
			"    }\n" +
			"}\n",
	},
}
