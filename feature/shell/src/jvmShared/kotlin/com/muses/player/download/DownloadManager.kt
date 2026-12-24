package com.muses.player.download

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.media.scanner.DownloadAudioQuality
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.lxsdk.musicPlatforms
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lyrics.LyricsMatcher
import com.muses.player.core.lyrics.matchDocument
import com.muses.player.core.lyrics.parser.LxLyricParser
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.download.*
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.expectedDurationMs
import com.muses.player.core.model.online.isTruncatedOnlineAudio
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPort
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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
        val requested = ids - scheduledScrape
        if (requested.isEmpty()) return@synchronized CompletableDeferred(Unit)
        scheduledScrape.addAll(requested)
        val job = scope.launch(start = CoroutineStart.LAZY) {
            scrapeRetryLock.withLock {
                val queue = scrapeUploads ?: return@launch
                val client = scrapeUploadClient?.newSession() ?: return@launch
                try { runningChanged(true) } catch (_: Exception) {
                    val message = "无法启动后台上传，请保持应用在前台后重试"
                    requested.forEach { queue.reportError(it, message) }
                    notify(message)
                    return@launch
                }
                scrapeRunning = true
                try {
                    for (task in queue.tasks.value.filter { it.id in requested }) {
                        try {
                            val source = sources.getSource(task.sourceId)
                            check(source?.type == SourceType.WEBDAV && source.url == task.sourceUrl &&
                            workflow<Boolean>("dav") {
                                put("cmd", "sameServer")
                                put("server", task.sourceUrl)
                                put("url", task.url)
                            }) {
                                "WebDAV 音源已变更，请核对原上传目标；本地文件已保留"
                            }
                            val password = credentials.getPassword(task.sourceId) ?: error("WebDAV 密码未配置")
                            client.authenticate(source.username.orEmpty(), password)
                            if (queue.upload(task, client, ::completeScrapeUpload)) notify("${task.title} 已上传")
                        } catch (e: CancellationException) { throw e }
                        catch (e: Exception) { queue.reportError(task.id, e.message ?: "上传失败，本地文件已保留") }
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
            songs.upsert(workflow("dav") {
                put("cmd", "complete")
                put("song", payload(song))
                put("changes", payload(task.metadata))
            })
            uploadedAudioInvalidator?.invalidate(song.path)
            scrapeQueueStore?.remove(listOf(song.id))
        }
    }

    suspend fun exportScrapeUploadFile(id: String) {
        val queue = requireNotNull(scrapeUploads) { "待补传队列不可用" }
        queue.exportCopy(id) { audio -> storage.save(listOf(audio), DownloadTarget()) { _, _ -> } }
    }

    suspend fun exportDownloadFile(id: String) {
        val task = currentTasks().firstOrNull { it.id == id } ?: error("下载任务不存在")
        check(!task.status.active && task.id !in scheduledTaskIds()) { "请先暂停任务" }
        val audio = task.localAudioPath?.let(::File) ?: error("没有待上传音频")
        check(audio.isFile && com.muses.player.core.scrape.writeback.audioFileHash(audio) == task.localAudioHash) { "本地音频完整性核验失败" }
        storage.save(listOf(audio), DownloadTarget()) { _, _ -> }
    }
    // WebDAV 使用 HTTP/1.1，提高部分 Android / 代理组合上传时的连接兼容性。
    private val webDavClient = client.newBuilder().protocols(listOf(Protocol.HTTP_1_1))
        // PUT 可能已经落盘，断连后先核验；禁止底层在未确认结果时自动重发。
        .retryOnConnectionFailure(false)
        // 文件查询与核验不沿用上传的长等待，避免一次 HEAD / GET 阻塞队列 15 分钟。
        .readTimeout(60, TimeUnit.SECONDS).writeTimeout(60, TimeUnit.SECONDS)
        .callTimeout(90, TimeUnit.SECONDS).build()
    private val ready = scope.async { store.recoverInterrupted() }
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
    private var activeId: String? = null
    private val pendingStarts = mutableSetOf<String>()
    private val schedulerLock = Any()
    fun scheduledTaskIds(): Set<String> = synchronized(schedulerLock) {
        pendingStarts + listOfNotNull(activeId)
    }
    private val duplicatePromptLock = kotlinx.coroutines.sync.Mutex()
    private val duplicatePromptState = MutableStateFlow<DownloadLibraryDuplicate?>(null)
    val libraryDuplicatePrompt = duplicatePromptState.asStateFlow()
    private val duplicateResponses = java.util.concurrent.ConcurrentHashMap<String, CompletableDeferred<Boolean>>()

    fun respondToLibraryDuplicate(id: String, proceed: Boolean) {
        duplicateResponses[id]?.complete(proceed)
    }

    private suspend fun confirmLibraryDuplicate(song: Song, quality: String): Boolean = duplicatePromptLock.withLock {
        val library = try { songs.observeSongs().first() }
        catch (e: CancellationException) { throw e }
        catch (e: Exception) { throw IllegalStateException("曲库查重失败，下载未开始，请重试", e) }
        val matches = matchingLibrarySongs(song, library)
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
        if (OnlineTrackRef.parse(song.path) == null) return "仅支持下载 LX 音源歌曲"
        // 已经下过、且文件还在的曲子不再重复入队；文件已被删掉则替换旧记录重新下
        val existing = store.load().firstOrNull { it.track.id == song.id }
        val quality = settings.downloadPreferredQuality.first()
        val exists = existing?.status == DownloadStatus.COMPLETED && savedDownloadStillExists(existing)
        workflow<String?>("queue") {
            put("cmd", "enqueue")
            put("status", existing?.status?.name)
            put("exists", exists)
            put("rank", LxQuality.fromKey(quality)?.rank ?: 0)
            put("previous", existing?.let { LxQuality.fromKey(it.quality)?.rank } ?: 0)
        }?.let { return it }
        val replacement = DownloadTask(UUID.randomUUID().toString(), DownloadTrack.from(song), quality)
        if (existing == null) return if (store.enqueue(replacement)) "已添加到下载队列" else "歌曲已在下载队列中"
        var replaced = false
        store.update { list -> list.map { task ->
            if (task.id == existing.id && task.status == DownloadStatus.COMPLETED) {
                replaced = true
                replacement
            } else task
        } }
        return if (replaced) "已添加到下载队列" else "下载队列已变更，请重试"
    }

    /** 已完成任务的产物是否还在；WebDAV 用一次 HEAD 问远端。 */
    private suspend fun savedDownloadStillExists(task: DownloadTask): Boolean {
        val location = task.savedLocation ?: return false
        if (!location.startsWith("http://") && !location.startsWith("https://")) return storage.exists(task)
        val targetId = task.target?.sourceId
        val source = currentSources().firstOrNull { source ->
            val base = source.url?.trimEnd('/') ?: return@firstOrNull false
            source.type == SourceType.WEBDAV && (targetId == null || targetId == source.id) &&
                base.isNotEmpty() && location.startsWith("$base/")
        } ?: return true
        val authorization = Credentials.basic(source.username.orEmpty(), credentials.getPassword(source.id).orEmpty())
        return runCatching {
            network(Request.Builder().url(location.toHttpUrl()).header("Authorization", authorization).head().build(), webDavClient) { response ->
                response.code != 404 && response.code != 410
            }
        }.getOrDefault(true)
    }

    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {
        ready.await()
        val ids = store.transition("start", ids = { requested }, expected = expected, target = defaultTarget)
        if (ids.isEmpty()) return@launch
        synchronized(schedulerLock) {
            pendingStarts.addAll(ids)
            if (batch?.isActive != true) {
                try { runningChanged(true) } catch (_: Exception) {
                    pendingStarts.clear()
                    notify("无法启动后台下载服务，请保持应用在前台后重试")
                    return@synchronized
                }
                batch = scope.launch {
                    while (true) {
                        val snapshot = store.load()
                        val next = synchronized(schedulerLock) {
                            val id = pendingStarts.firstOrNull()
                            if (id == null) { batch = null; if (!scrapeRunning) runningChanged(false); null }
                            else {
                                pendingStarts.remove(id)
                                val task = snapshot.firstOrNull { it.id == id && !it.status.active && it.status != DownloadStatus.COMPLETED }
                                val job = launch(start = CoroutineStart.LAZY) { if (task != null) scrapeRetryLock.withLock { execute(task) } }
                                activeId = id
                                active = job
                                job
                            }
                        } ?: break
                        next.start()
                        next.join()
                        synchronized(schedulerLock) { if (active === next) { activeId = null; active = null } }
                    }
                }
            }
        }
    }

    fun pause(id: String? = null) = scope.launch {
        ready.await()
        if (id == null) scrapeJobs.toList().forEach { it.cancel() }
        val stopping = synchronized(schedulerLock) {
            if (id == null) pendingStarts.clear() else pendingStarts.remove(id)
            if (id == null || activeId == id) active?.also { it.cancel() } else null
        }
        stopping?.join()
        store.pause(id)
    }

    fun remove(id: String) = scope.launch {
        pause(id).join()
        store.update { it.filterNot { task -> task.id == id } }
    }

    suspend fun configureTask(id: String, target: DownloadTarget? = null, quality: String? = null): Boolean {
        ready.await()
        return id in store.transition("configure", id, ::scheduledTaskIds, target = target, quality = quality)
    }

    private suspend fun change(id: String, transform: (DownloadTask) -> DownloadTask) = store.update {
        it.map { task -> if (task.id == id) transform(task) else task }
    }

    /**
     * 任务保存位置在该音源被删除（或改成别的类型）后就失效了，
     * 典型场景：队列里存的是旧 WebDAV 音源，用户已把默认保存位置改成新加的本地音源。
     *
     * 真正保存前统一解析：优先任务自己的保存位置，失效则回退当前默认保存位置，再失效则回退设备下载目录，
     * 避免用户重选保存位置后任务仍然报「WebDAV 音源已不存在」。
     */
    private suspend fun effectiveTarget(preferred: DownloadTarget?): DownloadTarget {
        // MyGo 可直接更新曲库，保存前重新查询，避免使用上次订阅的旧音源。
        val available = currentSources()
        val configured = currentDefaultTarget()
        return workflow("destination") {
            put("cmd", "effective")
            put("preferred", payload(preferred))
            put("configured", payload(configured))
            put("sources", payload(available))
        }
    }

    private suspend fun execute(task: DownloadTask) {
        try {
            change(task.id) { it.transition("begin") }
            if (task.localAudioPath == null && !confirmLibraryDuplicate(task.track.toSong(), task.quality)) {
                change(task.id) { it.copy(status = DownloadStatus.PAUSED, error = "已取消下载：曲库中已存在这首歌") }
                return
            }
            val directory = File(storage.stagingDirectory, task.id).apply { mkdirs() }
            val scratch = File(directory, "audio.part")
            val warnings = task.warnings.toMutableList()
            val audio: File
            val embeddedLyrics: String?
            if (task.localAudioPath != null) {
                audio = File(task.localAudioPath)
                check(audio.isFile && audio.length() > 0 && audio.canonicalFile.parentFile == directory.canonicalFile) {
                    "已保存的本地音频不存在，请检查本地文件"
                }
                check(task.localAudioHash != null && com.muses.player.core.scrape.writeback.audioFileHash(audio) == task.localAudioHash) {
                    "本地音频完整性核验失败，已停止上传"
                }
                validateAudioDuration(audio, task.track)
                embeddedLyrics = task.localLyrics
                // 旧版本留下的待补传音频也要核验，不能继续只显示所选档位。
                if (task.actualQualityLabel == null) {
                    val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,
                        audio.extension, DownloadAudioQuality.read(audio))
                    report.warning?.let { warnings += it }
                    change(task.id) { it.copy(actualQualityLabel = report.label,
                        qualityWarning = report.warning, warnings = warnings.toList()) }
                }
            } else {
                val ref = OnlineTrackRef.parse(task.track.reference) ?: error("在线歌曲信息无效，请重新加入队列")
                val requested = LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT
                val (audioRef, extension) = downloadAudio(task.id, ref, requested, scratch)
                val base = downloadBaseName(task.track)
                audio = File(directory, "$base.$extension")
                scratch.copyTo(audio, overwrite = true)
                change(task.id) { it.copy(status = DownloadStatus.METADATA) }
                warnings.clear()
                val qualityReport = downloadQualityReport(requested, extension, DownloadAudioQuality.read(audio))
                qualityReport.warning?.let { warnings += it }
                change(task.id) { it.copy(actualQualityLabel = qualityReport.label,
                    qualityWarning = qualityReport.warning, warnings = warnings.toList()) }
                val (lyrics, cover) = collectMetadata(task, audioRef, warnings)
                val tagsWritten = try {
                    tagPort.writeTags(audio, ScrapeChanges(title = task.track.title,
                        artist = task.track.artist, album = task.track.album, lyrics = lyrics), cover).ok
                } catch (e: CancellationException) { throw e }
                catch (_: Exception) { false }
                if (!tagsWritten) {
                    // 写标签可能已经部分改动文件，失败时恢复完整原始音频再保存。
                    scratch.copyTo(audio, overwrite = true)
                    warnings += "歌曲信息内嵌失败，已跳过，可稍后刮削"
                }
                embeddedLyrics = if (tagsWritten) lyrics else null
                // 音频处理完成后先持久记录，补传不再解析音源、下载或重新写标签。
                java.io.RandomAccessFile(audio, "rw").use { it.fd.sync() }
                change(task.id) { it.copy(localAudioPath = audio.absolutePath,
                    localAudioHash = com.muses.player.core.scrape.writeback.audioFileHash(audio),
                    localLyrics = embeddedLyrics, warnings = warnings.toList(), resumeValidator = null) }
                scratch.delete()
            }
            val files = listOf(audio)
            val previousTarget = task.target
            val target = effectiveTarget(previousTarget)
            if (previousTarget != null && target != previousTarget) {
                // 保存位置失效后静默换目标会让用户找不到文件，必须留痕
                warnings += "原保存位置「${previousTarget.label}」已不存在，本次保存到「${target.label}」"
                change(task.id) { it.copy(target = target) }
            }
            val total = files.sumOf { it.length() }
            change(task.id) { it.transition("transfer") {
                put("target", payload(target))
                put("total", total)
                put("warnings", payload(warnings.toList()))
            } }
            val recoverUpload = workflow<Boolean>("taskFlow") {
                put("cmd", "recover")
                put("task", payload(task.copy(track = task.track.copy(lyrics = null), localLyrics = null)))
                put("target", payload(target))
                put("total", total)
            }
            val uploaded = if (target.kind == DownloadTargetKind.WEBDAV) upload(files, target, task.id, recoverUpload) else null
            // 提交阶段不可取消：否则暂停会留下已落盘的音频，却把任务标成失败。
            withContext(NonCancellable) {
                val saved = uploaded ?: storage.save(files, target) { bytes, size ->
                    change(task.id) { it.copy(transferredBytes = bytes, transferTotalBytes = size) }
                }
                warnings.addAll(saved.warnings)
                if (!saved.skippedExisting) syncLibrary(target, saved, task, embeddedLyrics, warnings)
                change(task.id) { it.transition("complete") {
                    put("location", saved.location)
                    put("warnings", payload(warnings.toList()))
                    put("total", total)
                    put("skipped", saved.skippedExisting)
                } }
            }
            scratch.delete()
            files.forEach { it.delete() }
        } catch (e: CancellationException) {
            withContext(NonCancellable) { change(task.id) { it.transition("cancel") } }
            throw e
        } catch (e: Exception) {
            val stage = store.load().firstOrNull { it.id == task.id }?.status
            val message = when (e) {
                is UploadCommitTimeoutException -> e.message.orEmpty()
                is java.io.IOException -> workflow<String>("taskFlow") {
                    put("cmd", "message")
                    put("stageName", stage?.name)
                    put("kind", when (e) {
                        is java.net.SocketTimeoutException -> "timeout"
                        is java.net.UnknownHostException -> "host"
                        is javax.net.ssl.SSLException -> "tls"
                        else -> "io"
                    })
                }
                else -> downloadFailureMessage(e)
            }
            val diagnostic = generateSequence(e as Throwable) { it.cause }.joinToString("\n") { cause ->
                val detail = if (cause is javax.net.ssl.SSLException || cause is java.net.SocketTimeoutException)
                    cause.message.orEmpty().replace(Regex("https?://\\S+"), "[地址已隐藏]") else ""
                cause.javaClass.name + (if (detail.isNotBlank()) ": $detail\n" else "\n") +
                    cause.stackTrace.joinToString("\n") { "    at $it" }
            }
            errorLog?.log(ErrorLogStore.Level.ERROR, "Download", "阶段=$stage；$message\n$diagnostic")
            change(task.id) { it.transition("error") { put("message", message) } }
        }
    }

    private fun DownloadTask.transition(cmd: String, body: JsonObjectBuilder.() -> Unit = {}): DownloadTask {
        val result = workflow<DownloadTask>("taskFlow") {
            put("cmd", cmd)
            put("task", payload(this@transition.copy(track = track.copy(lyrics = null), localLyrics = null)))
            body()
        }
        return result.copy(track = track, localLyrics = if (result.status == DownloadStatus.COMPLETED) null else localLyrics)
    }

    private suspend fun resolveDownloadAudio(taskId: String, ref: OnlineTrackRef, quality: LxQuality,
        rejected: Set<String>): com.muses.player.core.lxsdk.LxMusicUrl {
        resolveAudio?.let { return it(ref, quality) }
        val expected = store.load().firstOrNull { it.id == taskId }?.track?.durationMs?.takeIf { it > 0 }
            ?: ref.expectedDurationMs()
        return lx.resolveMusicUrlInfo(ref.platform, ref.musicInfoJson, quality, downloadFallback = true,
            acceptUrl = { url -> url !in rejected && (urlProbe == null ||
                withTimeoutOrNull(4_000) { urlProbe.canOpen(url, expected) } == true) },
            exactQuality = candidateProvider != null)
    }

    /** 各平台的同档位资源全部不可用后才降档，歌词与封面使用最终下载的曲目引用。 */
    private suspend fun alternatives(ref: OnlineTrackRef): List<OnlineTrackRef> {
        val provider = candidateProvider ?: return emptyList()
        val platforms = lx.musicPlatforms()
        val items = try {
            withTimeoutOrNull(15_000) { provider.candidates(ref, platforms) }.orEmpty()
        } catch (e: CancellationException) { throw e }
        catch (_: Exception) { return emptyList() }
        return workflow<List<Int>>("routing") {
            put("cmd", "alternatives")
            put("original", payload(ref))
            put("platforms", payload(platforms))
            put("items", payload(items))
        }.map(items::get)
    }

    private suspend fun downloadAudio(
        taskId: String, ref: OnlineTrackRef, requested: LxQuality, scratch: File,
    ): Pair<OnlineTrackRef, String> {
        val multi = candidateProvider != null
        val levels = workflow<List<String>>("routing") {
            put("cmd", "levels")
            put("keys", payload(LxQuality.ordered().map { it.key }))
            put("requested", requested.key)
        }.map { requireNotNull(LxQuality.fromKey(it)) }
        var others: List<OnlineTrackRef>? = null
        var lastError: Exception? = null
        var truncated: DownloadQualityUnavailable? = null
        val fallback = File(scratch.parentFile, "audio.fallback")
        var saved: Pair<OnlineTrackRef, String>? = null
        var savedLevel: String? = null
        var best: DownloadAudioQuality? = null
        val fetched = mutableSetOf<String>()
        val rejected = mutableSetOf<String>()
        var started = false
        var below = Int.MAX_VALUE
        suspend fun restore(): Pair<OnlineTrackRef, String> {
            fallback.copyTo(scratch, overwrite = true)
            change(taskId) { it.copy(requestedQuality = savedLevel, downloadedBytes = scratch.length(),
                totalBytes = scratch.length(), resumeValidator = null) }
            return requireNotNull(saved)
        }
        try {
            for (quality in levels) {
                if (quality.rank >= below) continue
                var index = 0
                while (true) {
                    val item = if (index == 0) ref else {
                        if (!multi) break
                        if (others == null) others = alternatives(ref)
                        others.getOrNull(index - 1) ?: break
                    }
                    index++
                    var retries = 0
                    while (true) {
                        var url: com.muses.player.core.lxsdk.LxMusicUrl? = null
                        try {
                            val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(taskId, item, quality, rejected) }
                            url = resolved
                            if (multi && ((resolved.quality != null && resolved.quality != quality) || resolved.url in fetched)) break
                            if (multi && (started || item != ref || quality != requested)) {
                                scratch.delete()
                                change(taskId) { it.copy(downloadedBytes = 0, totalBytes = null, resumeValidator = null) }
                            }
                            started = true
                            change(taskId) { it.copy(requestedQuality = resolved.quality?.key, status = DownloadStatus.DOWNLOADING) }
                            val ext = fetchAudio(taskId, resolved, scratch)
                            if (!multi) return item to ext
                            fetched += resolved.url
                            val probe = File(scratch.parentFile, "quality-probe.$ext")
                            val actual = try {
                                scratch.copyTo(probe, overwrite = true)
                                DownloadAudioQuality.read(probe)
                            } finally { probe.delete() }
                            val decision = workflow<String>("routing") {
                                put("cmd", "result")
                                put("selected", quality.name)
                                put("key", quality.key)
                                put("actual", payload(actual))
                                put("fallback", payload(best))
                                put("saved", saved != null)
                            }
                            when (decision) {
                                "save" -> {
                                    scratch.copyTo(fallback, overwrite = true)
                                    saved = item to ext
                                    savedLevel = resolved.quality?.key
                                    best = actual
                                }
                                "restore" -> return restore()
                                "accept" -> return item to ext
                            }
                        } catch (e: TimeoutCancellationException) {
                            currentCoroutineContext().ensureActive()
                            val timeout = IllegalStateException("音源无响应（等待超时），请稍后重试或更换音源脚本")
                            if (!multi) throw timeout
                            lastError = timeout
                        } catch (e: CancellationException) { throw e }
                        catch (e: com.muses.player.core.lxsdk.LxResolveException) {
                            if (!multi && rejected.isEmpty()) throw e
                            if (multi) lastError = e
                        } catch (e: DownloadQualityUnavailable) {
                            lastError = e
                            if (e.truncated) {
                                truncated = e
                                url?.let { rejected += it.url }
                            }
                            if (workflow<String>("routing") {
                                put("cmd", "retry")
                                put("preview", e.truncated)
                                put("canRetry", resolveAudio == null)
                                put("attempt", retries++)
                            } == "repeat") continue
                            if (!multi) below = (url?.quality ?: quality).rank
                        }
                        break
                    }
                }
            }
            if (saved != null) return restore()
            throw (if (multi) truncated else null) ?: lastError ?:
                IllegalStateException(if (multi) "各平台均没有可用的下载档位" else "音源没有可用的下载档位")
        } finally { if (multi) fallback.delete() }
    }

    private suspend fun fetchAudio(taskId: String, resolved: com.muses.player.core.lxsdk.LxMusicUrl, scratch: File): String {
        val current = store.load().firstOrNull { it.id == taskId }
        val validator = current?.resumeValidator?.takeIf { current.requestedQuality == resolved.quality?.key }
        val extension = runTransfer(taskId, resolved.url, validator = validator).Extension
        if (extension.isEmpty()) throw DownloadQualityUnavailable("返回内容不是支持的音频格式")
        if (current != null) {
            val probe = File(scratch.parentFile, "duration-probe.$extension")
            try {
                scratch.copyTo(probe, overwrite = true)
                validateAudioDuration(probe, current.track)
            } catch (e: DownloadQualityUnavailable) {
                // 试听分片不能续传、不能作为音质降档的备用音频保存。
                scratch.delete()
                change(taskId) { it.copy(downloadedBytes = 0, totalBytes = null, resumeValidator = null) }
                throw e
            } finally { probe.delete() }
        }
        return extension
    }

    private fun validateAudioDuration(audio: File, track: DownloadTrack) {
        val expected = track.durationMs.takeIf { it > 0 }
            ?: OnlineTrackRef.parse(track.reference)?.expectedDurationMs()
        if (expected == null || expected < 90_000) return
        val actual = DownloadAudioQuality.durationMs(audio)
        if (isTruncatedOnlineAudio(actual, expected)) {
            throw DownloadQualityUnavailable("音源返回试听或截短片段（${actual!! / 1000} 秒，原曲 ${expected / 1000} 秒），未保存，请更换音源后重试", truncated = true)
        }
    }

    /**
     * 存进本地/WebDAV 音源后立即入库，用户不必等下一次扫描。
     * 封面留给扫描器或播放时懒扫描补齐——这里写不了曲库用的封面缓存，硬塞缓存路径会被系统清理后留下坏图。
     */
    private suspend fun syncLibrary(
        target: DownloadTarget,
        saved: SavedDownload,
        task: DownloadTask,
        lyrics: String?,
        warnings: MutableList<String>,
    ) {
        val sourceId = target.sourceId
        if (target.kind == DownloadTargetKind.DEVICE || sourceId == null) return
        val stable = java.security.MessageDigest.getInstance("SHA-256")
            .digest("$sourceId|${saved.physicalPath ?: saved.location}".toByteArray())
            .joinToString("") { "%02x".format(it) }
        try {
            songs.upsert(
                Song(
                    stable, sourceId, saved.location, task.track.title, task.track.artist,
                    task.track.album, task.track.durationMs, task.track.durationMs / 1000, lyrics = lyrics,
                    sourceType = if (target.kind == DownloadTargetKind.WEBDAV) SourceType.WEBDAV else SourceType.LOCAL,
                ),
            )
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            warnings += "文件已保存，曲库同步失败，请重新扫描音源"
        }
    }

    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef, warnings: MutableList<String>): Pair<String?, ByteArray?> {
        val original = OnlineTrackRef.parse(task.track.reference)
        val sameTrack = original?.platform == ref.platform && original.musicInfoJson == ref.musicInfoJson
        var lyrics = task.track.lyrics.takeIf { sameTrack }
        var coverUrl = task.track.coverUri.takeIf { sameTrack }
        try {
            val raw = withTimeoutOrNull(12_000) { metadata.resolveLyrics(ref) }
            val script = raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }
            val doc = if (script?.lines?.any { it.syllables.isNotEmpty() } == true) script else
                withTimeoutOrNull(20_000) { lyricsMatcher?.matchDocument(task.track.id, task.track.title,
                    task.track.artist, task.track.album, task.track.durationMs, songPath = ref.encode()) } ?: script
            if (doc != null) lyrics = doc.lines.filter { it.timeMs >= 0 }.joinToString("\n") { line ->
                val time = "[%02d:%02d.%02d]".format(line.timeMs / 60000, line.timeMs / 1000 % 60, line.timeMs / 10 % 100)
                time + line.text + (line.translation?.takeIf { it.isNotBlank() }?.let { "\n$time$it" } ?: "")
            }
        } catch (e: CancellationException) { throw e } catch (_: Exception) { warnings += "歌词获取失败" }
        if (lyrics.isNullOrBlank()) warnings += "未找到歌词"
        try { coverUrl = withTimeoutOrNull(8000) { metadata.resolveCover(ref) }?.takeIf { it.isNotBlank() } ?: coverUrl }
        catch (e: CancellationException) { throw e } catch (_: Exception) { }
        var cover: ByteArray? = null
        try {
            if (!coverUrl.isNullOrBlank()) {
                cover = if (coverUrl!!.startsWith("file://")) File(java.net.URI(coverUrl)).inputStream().use { it.readBounded(8 * 1024 * 1024) }
                else network(Request.Builder().url(coverUrl!!.toHttpUrl()).build()) { response ->
                    check(response.isSuccessful)
                    response.body?.byteStream()?.use { it.readBounded(8 * 1024 * 1024) }
                }
            }
        } catch (e: CancellationException) { throw e } catch (_: Exception) { }
        if (cover == null) warnings += "未获取到封面"
        return lyrics to cover
    }

    private suspend fun upload(files: List<File>, target: DownloadTarget, taskId: String, recoverUpload: Boolean): SavedDownload {
        val source = target.sourceId?.let { sources.getSource(it) } ?: error("保存位置的 WebDAV 音源已被删除，请重新选择保存位置")
        check(source.type == SourceType.WEBDAV) { "保存目标不是 WebDAV 音源" }
        val directory = workflow<String?>("dav") {
            put("cmd", "target")
            put("directory", true)
            put("server", source.url)
            put("path", target.directory)
        } ?: error("保存目录无效")
        val authorization = Credentials.basic(source.username.orEmpty(),
            credentials.getPassword(source.id) ?: error("WebDAV 密码不存在，请重新配置该音源"))
        val audio = files.single()
        val upload = buildJsonObject {
            put("authorization", authorization)
            put("name", audio.name)
            put("recover", recoverUpload)
            put("confirmMS", uploadConfirmDelayMs)
            put("commitMS", uploadCommitTimeoutMs)
        }
        val state = runTransfer(taskId, directory, upload = upload, audio = audio)
        return SavedDownload(state.Location, warnings = state.Warnings, skippedExisting = state.Skipped)
    }

    private suspend fun runTransfer(
        taskId: String, url: String, validator: String? = null,
        upload: JsonObject? = null, audio: File? = null,
    ): TransferState {
        val session = UUID.randomUUID().toString()
        var state: TransferState? = null
        suspend fun exchange(action: String): TransferState {
            val input = buildJsonObject {
                put("op", "transferAudio")
                put("id", session)
                put("action", action)
                if (action == "start") {
                    put("task", taskId)
                    put("directory", storage.stagingDirectory.absolutePath)
                    put("url", url)
                    validator?.let { put("validator", it) }
                    upload?.let { put("upload", it) }
                }
                if (action == "quality") {
                    val name = requireNotNull(state?.Probe)
                    require(File(name).name == name && name.startsWith("quality-"))
                    val incoming = DownloadAudioQuality.read(requireNotNull(audio))
                    val old = DownloadAudioQuality.read(File(audio.parentFile, name))
                    put("validator", name)
                    put("higher", incoming != null && old != null && incoming.higherThan(old))
                }
            }
            return Json.decodeFromString(transfer(input.toString().encodeToByteArray()).decodeToString())
        }
        try {
            while (true) {
                currentCoroutineContext().ensureActive()
                val previous = state
                val update = exchange(previous?.Next ?: "start")
                state = update
                if (upload == null) {
                    if (update.Ready) change(taskId) {
                        it.copy(totalBytes = update.Total, downloadedBytes = update.Bytes,
                            resumeValidator = update.Validator.ifEmpty { null })
                    }
                    if (update.Unavailable) throw DownloadQualityUnavailable(update.Error)
                } else {
                    if (update.Ready) reportTransferred(taskId, update.Bytes)
                    if (update.Message != previous?.Message.orEmpty()) reportTransferMessage(taskId, update.Message.ifEmpty { null })
                    if (update.Expired) throw UploadCommitTimeoutException()
                }
                check(update.Error.isEmpty()) { update.Error }
                if (update.Done) return update
                check(update.Next == "quality" || update.Next == "poll") { "无效的传输状态" }
            }
        } finally {
            if (state?.Done != true) withContext(NonCancellable) { runCatching { exchange("cancel") } }
        }
    }

    private suspend fun reportTransferred(taskId: String, bytes: Long) {
        try {
            change(taskId) { it.copy(transferredBytes = bytes) }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
        }
    }

    private suspend fun reportTransferMessage(taskId: String, message: String?) {
        try { change(taskId) { it.copy(transferMessage = message) } }
        catch (e: CancellationException) { throw e }
        catch (_: Exception) { }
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

@kotlinx.serialization.Serializable
private data class TransferState(
    val Next: String = "poll",
    val Location: String = "", val Message: String = "", val Probe: String? = null,
    val Expired: Boolean = false, val Skipped: Boolean = false, val Warnings: List<String> = emptyList(),
    val Ready: Boolean, val Done: Boolean, val Unavailable: Boolean, val Bytes: Long,
    val Total: Long?, val Validator: String, val Error: String, val Extension: String,
)

private class UploadCommitTimeoutException : IllegalStateException(
    "等待服务器保存超时，尚未确认远端文件完整。下载缓存已保留，请稍后重试；重试会先核验已上传文件",
)

private class DownloadQualityUnavailable(message: String, val truncated: Boolean = false) : Exception(message)

/** 展示根因而不是「下载失败」四个字：音源拒绝、格式不支持等都要能直接看到。 */
internal fun downloadFailureMessage(e: Exception): String = workflow("routing") {
    put("cmd", "failure")
    put("type", e::class.simpleName)
    put("messages", payload(generateSequence(e as Throwable) { it.cause }.mapNotNull { it.message }.toList()))
}

private fun java.io.InputStream.readBounded(limit: Int): ByteArray? {
    val output = java.io.ByteArrayOutputStream()
    val buffer = ByteArray(8192)
    while (true) {
        val size = read(buffer)
        if (size < 0) break
        if (output.size() + size > limit) return null
        output.write(buffer, 0, size)
    }
    return output.toByteArray()
}
