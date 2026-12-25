package main

// 宿主控制器由 Go 按模块生成，测试仍覆盖同一公开接口。
var hostSources = map[string]map[string]string{
	"core": {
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
	},
	"review": {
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
	},
	"scripts": {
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
			"    var engine: LxScriptEngine? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 加载失败时的错误信息（供 UI 展示「脚本不可用」） */\n" +
			"    var loadError: String? = null\n" +
			"        private set\n" +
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
			"        if (engine != null) return@withLock true\n" +
			"        hostAttempt({\n" +
			"            val e = LxScriptEngine(\n" +
			"                scriptSource = source,\n" +
			"                crypto = crypto,\n" +
			"                httpClient = httpClient,\n" +
			"                requestTimeoutMs = requestTimeoutMs,\n" +
			"            )\n" +
			"            e.load()\n" +
			"            engine = e\n" +
			"            loadError = null\n" +
			"            true\n" +
			"        }) { e ->\n" +
			"            loadError = HostNotice.ScriptLoad.detail(e)\n" +
			"            false\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        runCatching { engine?.close() }\n" +
			"        engine = null\n" +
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
			"            same = scripts.map { incoming[it.scriptId] == it.source },\n" +
			"        )\n" +
			"        val next = plan.keep.map(scripts::get) + plan.add.map { index ->\n" +
			"            val (id, source) = entries[index]\n" +
			"            LoadedLxScript(id, source)\n" +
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
			"        coroutineScope {\n" +
			"            snapshot.map { async { it.ensureLoaded(crypto, httpClient, requestTimeoutMs) } }.awaitAll()\n" +
			"        }\n" +
			"        return snapshot\n" +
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
			"        return HostApi.Source.lxRuntimeProviders(declarations = all.map { it.sources[platform] }, method = null).map { index ->\n" +
			"            val script = all[index]\n" +
			"            (script.meta.name ?: script.scriptId) to script.sources.getValue(platform)\n" +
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
			"            suspend fun resolve(script: LoadedLxScript) =\n" +
			"                requireNotNull(script.engine).getMusicUrl(platform, level, musicInfoJson).takeIf { acceptUrl(it.url) }\n" +
			"\n" +
			"            if (level == null) {\n" +
			"                for (candidate in attempts) resolve(candidate)?.let { return it }\n" +
			"            } else {\n" +
			"                race(attempts, failures) { resolve(it)?.copy(quality = level) }?.let { return it }\n" +
			"            }\n" +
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
	},
	"shell": {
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
			"    private val ready = scope.async { store.recoverInterrupted() }\n" +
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
			"    private var activeId: String? = null\n" +
			"    private var pendingStarts = emptyList<String>()\n" +
			"    private val schedulerLock = Any()\n" +
			"    fun scheduledTaskIds(): Set<String> = synchronized(schedulerLock) {\n" +
			"        pendingStarts.toSet() + listOfNotNull(activeId)\n" +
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
			"    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {\n" +
			"        ready.await()\n" +
			"        val ids = store.transition(\"start\", ids = { requested }, expected = expected, target = defaultTarget)\n" +
			"        if (ids.isEmpty()) return@launch\n" +
			"        synchronized(schedulerLock) {\n" +
			"            val schedule = HostApi.Download.scheduleAdd(pending = pendingStarts, requested = ids, running = batch?.isActive == true)\n" +
			"            pendingStarts = schedule.pending\n" +
			"            if (!schedule.launch) return@synchronized\n" +
			"            try { runningChanged(true) } catch (_: Exception) {\n" +
			"                pendingStarts = emptyList()\n" +
			"                notify(HostNotice.DownloadService.text)\n" +
			"                return@synchronized\n" +
			"            }\n" +
			"            batch = scope.launch {\n" +
			"                while (true) {\n" +
			"                    val rows = store.load()\n" +
			"                    val next = synchronized(schedulerLock) {\n" +
			"                        val step = HostApi.Download.scheduleNext(pending = pendingStarts, ids = rows.map { it.id }, statuses = rows.map { it.status }, uploading = scrapeRunning)\n" +
			"                        pendingStarts = step.pending\n" +
			"                        val task = rows.getOrNull(step.index)\n" +
			"                        if (task == null) {\n" +
			"                            batch = null\n" +
			"                            if (step.stop) runningChanged(false)\n" +
			"                            null\n" +
			"                        } else {\n" +
			"                            activeId = task.id\n" +
			"                            launch(start = CoroutineStart.LAZY) { scrapeRetryLock.withLock { execute(task) } }\n" +
			"                                .also { active = it }\n" +
			"                        }\n" +
			"                    } ?: break\n" +
			"                    next.join()\n" +
			"                    synchronized(schedulerLock) { if (active === next) { activeId = null; active = null } }\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun pause(id: String? = null) = scope.launch {\n" +
			"        ready.await()\n" +
			"        if (id == null) scrapeJobs.toList().forEach { it.cancel() }\n" +
			"        val stopping = synchronized(schedulerLock) {\n" +
			"            val step = HostApi.Download.schedulePause(pending = pendingStarts, active = activeId, id = id)\n" +
			"            pendingStarts = step.pending\n" +
			"            if (step.cancel) active?.also { it.cancel() } else null\n" +
			"        }\n" +
			"        stopping?.join()\n" +
			"        store.pause(id)\n" +
			"    }\n" +
			"\n" +
			"    fun remove(id: String) = scope.launch {\n" +
			"        pause(id).join()\n" +
			"        store.update { it.filterNot { task -> task.id == id } }\n" +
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
			"                validateAudioDuration(file, task.track)\n" +
			"                if (preparation.rate) rate(task, file, warnings)\n" +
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
			"            scratch.delete()\n" +
			"            audio.delete()\n" +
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
			"        val (audioRef, extension) = downloadAudio(task.id, ref, requested, scratch)\n" +
			"        val audio = File(scratch.parentFile, downloadBaseName(task.track) + \".\" + extension)\n" +
			"        scratch.copyTo(audio, overwrite = true)\n" +
			"        transitions.taskMetadata(task.id)\n" +
			"        rate(task, audio, warnings)\n" +
			"        val (lyrics, cover) = collectMetadata(task, audioRef, warnings)\n" +
			"        val tags = HostApi.Download.prepareDownloadTags(track = task.track.copy(lyrics = null), lyrics = lyrics)\n" +
			"        val written = hostAttempt({ tagPort.writeTags(audio, tags, cover).ok }) { _ -> false }\n" +
			"        if (!written) scratch.copyTo(audio, overwrite = true)\n" +
			"        val cache = HostApi.Download.confirmCache(file = audio.absolutePath, written = written)\n" +
			"        cache.error?.let { error(it) }\n" +
			"        cache.warning?.let(warnings::add)\n" +
			"        val embedded = lyrics.takeIf { written }\n" +
			"        transitions.taskCached(task.id, audio.absolutePath, requireNotNull(cache.hash), warnings, embedded)\n" +
			"        scratch.delete()\n" +
			"        return audio to embedded\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun rate(task: DownloadTask, audio: File, warnings: MutableList<String>) {\n" +
			"        val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,\n" +
			"            audio.extension, readAudioQuality(audio))\n" +
			"        report.warning?.let(warnings::add)\n" +
			"        transitions.taskRated(task.id, report = report, warnings = warnings)\n" +
			"    }\n" +
			"\n" +
			"    private val resolution by lazy { HostApi.Source.resolutionPolicy() }\n" +
			"\n" +
			"    private suspend fun resolveDownloadAudio(taskId: String, ref: OnlineTrackRef, quality: LxQuality,\n" +
			"        rejected: Set<String>): com.muses.player.core.lxsdk.LxMusicUrl {\n" +
			"        resolveAudio?.let { return it(ref, quality) }\n" +
			"        val expected = store.load().firstOrNull { it.id == taskId }?.track?.durationMs?.takeIf { it > 0 }\n" +
			"            ?: ref.expectedDurationMs()\n" +
			"        return lx.resolveMusicUrlInfo(ref.platform, ref.musicInfoJson, quality, downloadFallback = true,\n" +
			"            acceptUrl = { url -> url !in rejected && (urlProbe == null ||\n" +
			"                withTimeoutOrNull(resolution.probe) { urlProbe.canOpen(url, expected) } == true) },\n" +
			"            exactQuality = candidateProvider != null)\n" +
			"    }\n" +
			"\n" +
			"    /** 各平台的同档位资源全部不可用后才降档，歌词与封面使用最终下载的曲目引用。 */\n" +
			"    private suspend fun alternatives(ref: OnlineTrackRef): List<OnlineTrackRef> {\n" +
			"        val provider = candidateProvider ?: return emptyList()\n" +
			"        val platforms = lx.musicPlatforms()\n" +
			"        val items = hostOptional { withTimeoutOrNull(resolution.alternatives) { provider.candidates(ref, platforms) } }\n" +
			"            ?: return emptyList()\n" +
			"        return HostApi.Download.routingAlternatives(ref, platforms, items).map(items::get)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun downloadAudio(\n" +
			"        taskId: String, ref: OnlineTrackRef, requested: LxQuality, scratch: File,\n" +
			"    ): Pair<OnlineTrackRef, String> {\n" +
			"        var state = HostApi.Download.attemptStart(state = null, requested = requested.key, multi = candidateProvider != null)\n" +
			"        val items = mutableListOf(ref)\n" +
			"        val fallback = File(scratch.parentFile, \"audio.fallback\")\n" +
			"        val rejected = mutableSetOf<String>()\n" +
			"        var lastError: Exception? = null\n" +
			"        var truncated: DownloadQualityUnavailable? = null\n" +
			"        try {\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                when (state.Next) {\n" +
			"                    \"alternatives\" -> {\n" +
			"                        items.addAll(alternatives(ref))\n" +
			"                        state = HostApi.Download.attemptAlternatives(state = state, count = items.size - 1)\n" +
			"                        continue\n" +
			"                    }\n" +
			"                    \"restore\" -> {\n" +
			"                        fallback.copyTo(scratch, overwrite = true)\n" +
			"                        transitions.taskRestore(taskId, quality = state.BackupLevel, bytes = scratch.length())\n" +
			"                        return items[state.BackupIndex] to state.BackupExt\n" +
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
			"                    val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(taskId, item, quality, rejected) }\n" +
			"                    url = resolved\n" +
			"                    state = HostApi.Download.attemptUrl(state, resolved.quality?.key, resolved.url)\n" +
			"                    if (state.Next != \"fetch\") continue\n" +
			"                    if (state.Reset) {\n" +
			"                        scratch.delete()\n" +
			"                        transitions.taskReset(taskId)\n" +
			"                    }\n" +
			"                    transitions.taskDownloading(taskId, quality = resolved.quality?.key)\n" +
			"                    val ext = fetchAudio(taskId, resolved, scratch)\n" +
			"                    val actual = if (!state.Multi) null else {\n" +
			"                        val probe = File(scratch.parentFile, \"quality-probe.$ext\")\n" +
			"                        try {\n" +
			"                            scratch.copyTo(probe, overwrite = true)\n" +
			"                            readAudioQuality(probe)\n" +
			"                        } finally { probe.delete() }\n" +
			"                    }\n" +
			"                    state = HostApi.Download.attemptAudio(state, quality.name, actual, ext)\n" +
			"                    if (state.Next == \"accept\") return item to ext\n" +
			"                    if (state.Save) scratch.copyTo(fallback, overwrite = true)\n" +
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
			"                    if (e.truncated) {\n" +
			"                        truncated = e\n" +
			"                        url?.let { rejected.add(it.url) }\n" +
			"                    }\n" +
			"                    state = HostApi.Download.attemptUnavailable(\n" +
			"                        state = state,\n" +
			"                        truncated = e.truncated,\n" +
			"                        retry = resolveAudio == null,\n" +
			"                        actual = url?.quality?.key,\n" +
			"                    )\n" +
			"                }\n" +
			"            }\n" +
			"        } finally { if (candidateProvider != null) fallback.delete() }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun fetchAudio(taskId: String, resolved: com.muses.player.core.lxsdk.LxMusicUrl, scratch: File): String {\n" +
			"        val current = store.load().firstOrNull { it.id == taskId }\n" +
			"        val validator = HostApi.Download.resumeToken(quality = resolved.quality?.key, requested = current?.requestedQuality, validator = current?.resumeValidator)\n" +
			"        val extension = runTransfer(taskId, resolved.url, validator = validator).Extension\n" +
			"        if (extension.isEmpty()) throw DownloadQualityUnavailable(HostNotice.AudioUnsupported.text)\n" +
			"        if (current != null) {\n" +
			"            val probe = File(scratch.parentFile, \"duration-probe.$extension\")\n" +
			"            try {\n" +
			"                scratch.copyTo(probe, overwrite = true)\n" +
			"                validateAudioDuration(probe, current.track)\n" +
			"            } catch (e: DownloadQualityUnavailable) {\n" +
			"                // 试听分片不能续传、不能作为音质降档的备用音频保存。\n" +
			"                scratch.delete()\n" +
			"                transitions.taskReset(taskId)\n" +
			"                throw e\n" +
			"            } finally { probe.delete() }\n" +
			"        }\n" +
			"        return extension\n" +
			"    }\n" +
			"\n" +
			"    private fun validateAudioDuration(audio: File, track: DownloadTrack) {\n" +
			"        val expected = track.durationMs.takeIf { it > 0 }\n" +
			"            ?: parseOnlineTrack(track.reference)?.expectedDurationMs()\n" +
			"        if (expected == null || expected < 90_000) return\n" +
			"        HostApi.Download.durationFailure(actual = audioDurationMs(audio), expected = expected)?.let {\n" +
			"            throw DownloadQualityUnavailable(it, truncated = true)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef, warnings: MutableList<String>): Pair<String?, ByteArray?> {\n" +
			"        val seed = HostApi.Download.downloadMetaSeed(track = task.track, ref = ref)\n" +
			"        var lyrics = seed.lyrics\n" +
			"        val policy = HostApi.Download.metadataPolicy()\n" +
			"        var failed = false\n" +
			"        hostAttempt({\n" +
			"            val raw = withTimeoutOrNull(policy.script) { metadata.resolveLyrics(ref) }\n" +
			"            val script = raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }\n" +
			"            val doc = if (script?.lines?.any { it.syllables.isNotEmpty() } == true) script else\n" +
			"                withTimeoutOrNull(policy.match) { lyricsMatcher?.matchDocument(task.track.id, task.track.title,\n" +
			"                    task.track.artist, task.track.album, task.track.durationMs, songPath = ref.encode()) } ?: script\n" +
			"            if (doc != null) lyrics = HostApi.Download.downloadMetaLyrics(\n" +
			"                lines = doc.lines.map { it.copy(syllables = emptyList()) },\n" +
			"            )\n" +
			"        }) { _ -> failed = true }\n" +
			"        val resolved = hostOptional { withTimeoutOrNull(policy.cover) { metadata.resolveCover(ref) } }\n" +
			"        val art = HostApi.Download.metadataArt(original = seed.cover, resolved = resolved)\n" +
			"        val cover = hostOptional {\n" +
			"            art.url?.let { url ->\n" +
			"                if (art.local) File(java.net.URI(url)).inputStream().use { it.readCoverBytes(policy.limit) }\n" +
			"                else network(Request.Builder().url(url.toHttpUrl()).build()) { response ->\n" +
			"                    check(response.isSuccessful)\n" +
			"                    response.body?.byteStream()?.use { it.readCoverBytes(policy.limit) }\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"        warnings.addAll(HostApi.Download.metadataWarnings(failed = failed, lyrics = lyrics, cover = cover != null))\n" +
			"        return lyrics to cover\n" +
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
			"                val incoming = readAudioQuality(requireNotNull(audio))\n" +
			"                val old = readAudioQuality(File(audio.parentFile, name))\n" +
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
			"                val plan = HostApi.Download.transferDecision(row = update, upload = upload != null, previous = previous?.Message)\n" +
			"                if (upload == null && plan.progress) transitions.taskProgress(taskId, update.Bytes, update.Total, update.Validator)\n" +
			"                if (upload != null && (plan.progress || plan.notice)) hostAttempt({\n" +
			"                    transitions.taskUpload(taskId, update.Bytes.takeIf { plan.progress }, update.Message.takeIf { plan.notice })\n" +
			"                }) { _ -> }\n" +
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
	},
	"services": {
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
	},
	"sources": {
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
	"engine": {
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
	},
}
