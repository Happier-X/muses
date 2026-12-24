package com.muses.player.download

import com.muses.player.core.scrape.NativeApi

import com.muses.player.core.media.scanner.*

import com.muses.player.core.model.online.encode
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload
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
import com.muses.player.core.model.online.isTruncatedOnlineAudio
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPort
import java.io.File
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
        val requested = HostApi.downloadRetry(ids, scheduledScrape)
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
                            val problem = HostApi.downloadMetaUpload(
                                server = source,
                                original = task.sourceUrl,
                                url = task.url,
                            )
                        check(problem.isEmpty()) { problem }
                        val password = credentials.getPassword(task.sourceId) ?: error("WebDAV 密码未配置")
                            client.authenticate(requireNotNull(source).username.orEmpty(), password)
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
            songs.upsert(HostApi.davComplete(song = song, changes = task.metadata))
            uploadedAudioInvalidator?.invalidate(song.path)
            scrapeQueueStore?.remove(listOf(song.id))
        }
    }

    suspend fun exportScrapeUploadFile(id: String) {
        val queue = requireNotNull(scrapeUploads) { "待补传队列不可用" }
        queue.exportCopy(id) { audio -> storage.save(listOf(audio), DownloadTarget()) { _, _ -> } }
    }

    suspend fun exportDownloadFile(id: String) {
        val task = currentTasks().firstOrNull { it.id == id }
        HostApi.downloadExport(task != null, task?.status?.active, id in scheduledTaskIds(),
            task?.localAudioPath)?.let { error(it) }
        storage.save(listOf(verifiedAudio(requireNotNull(task), null)), DownloadTarget()) { _, _ -> }
    }

    private fun verifiedAudio(task: DownloadTask, directory: File?): File {
        val audio = File(requireNotNull(task.localAudioPath))
        val valid = audio.isFile && (directory == null ||
            (audio.length() > 0 && audio.canonicalFile.parentFile == directory.canonicalFile))
        val hash = if (valid) com.muses.player.core.scrape.writeback.audioFileHash(audio) else null
        HostApi.downloadIntegrity(valid, hash, task.localAudioHash, directory == null)
            ?.let { error(it) }
        return audio
    }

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
    private var pendingStarts = emptyList<String>()
    private val schedulerLock = Any()
    fun scheduledTaskIds(): Set<String> = synchronized(schedulerLock) {
        pendingStarts.toSet() + listOfNotNull(activeId)
    }
    private val duplicatePromptLock = kotlinx.coroutines.sync.Mutex()
    private val duplicatePromptState = MutableStateFlow<DownloadLibraryDuplicate?>(null)
    val libraryDuplicatePrompt = duplicatePromptState.asStateFlow()
    private val duplicateResponses = java.util.concurrent.ConcurrentHashMap<String, CompletableDeferred<Boolean>>()

    fun respondToLibraryDuplicate(id: String, proceed: Boolean) {
        duplicateResponses[id]?.complete(proceed)
    }

    private suspend fun confirmLibraryDuplicate(song: Song, quality: String): Boolean = duplicatePromptLock.withLock {
        val matches = try { songs.duplicates(song) }
        catch (e: CancellationException) { throw e }
        catch (e: Exception) { throw IllegalStateException("曲库查重失败，下载未开始，请重试", e) }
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
        if (parseOnlineTrack(song.path) == null) return "仅支持下载 LX 音源歌曲"
        // 已经下过、且文件还在的曲子不再重复入队；文件已被删掉则替换旧记录重新下
        val existing = store.load().firstOrNull { it.track.id == song.id }
        val quality = settings.downloadPreferredQuality.first()
        val exists = existing?.status == DownloadStatus.COMPLETED && savedDownloadStillExists(existing)
        HostApi.queueEnqueue(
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
        val index = HostApi.downloadSaved(location, task.target?.sourceId, servers)
        val source = when (index) {
            -3 -> return false
            -2 -> return storage.exists(task)
            -1 -> return true
            else -> servers[index]
        }
        val authorization = Credentials.basic(source.username.orEmpty(), credentials.getPassword(source.id).orEmpty())
        return runCatching {
            network(Request.Builder().url(location.toHttpUrl()).header("Authorization", authorization).head().build(), webDavClient) { response ->
                !HostApi.downloadMissing(response.code)
            }
        }.getOrDefault(true)
    }

    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {
        ready.await()
        val ids = store.transition("start", ids = { requested }, expected = expected, target = defaultTarget)
        if (ids.isEmpty()) return@launch
        synchronized(schedulerLock) {
            val schedule = HostApi.scheduleAdd(pendingStarts, ids, batch?.isActive == true)
            pendingStarts = schedule.pending
            if (!schedule.launch) return@synchronized
            try { runningChanged(true) } catch (_: Exception) {
                pendingStarts = emptyList()
                notify("无法启动后台下载服务，请保持应用在前台后重试")
                return@synchronized
            }
            batch = scope.launch {
                while (true) {
                    val rows = store.load()
                    val next = synchronized(schedulerLock) {
                        val step = HostApi.scheduleNext(pendingStarts, rows.map { it.id }, rows.map { it.status }, scrapeRunning)
                        pendingStarts = step.pending
                        val task = rows.getOrNull(step.index)
                        if (task == null) {
                            batch = null
                            if (step.stop) runningChanged(false)
                            null
                        } else {
                            activeId = task.id
                            launch(start = CoroutineStart.LAZY) { scrapeRetryLock.withLock { execute(task) } }
                                .also { active = it }
                        }
                    } ?: break
                    next.join()
                    synchronized(schedulerLock) { if (active === next) { activeId = null; active = null } }
                }
            }
        }
    }

    fun pause(id: String? = null) = scope.launch {
        ready.await()
        if (id == null) scrapeJobs.toList().forEach { it.cancel() }
        val stopping = synchronized(schedulerLock) {
            val step = HostApi.schedulePause(pendingStarts, activeId, id)
            pendingStarts = step.pending
            if (step.cancel) active?.also { it.cancel() } else null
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

    private suspend fun step(id: String, transition: (DownloadTask) -> DownloadTask) = store.update { rows ->
        rows.map { task ->
            if (task.id != id) task else {
                val next = transition(task.summary())
                task.transition(next)
            }
        }
    }

    private suspend fun effectiveTarget(preferred: DownloadTarget?): DownloadTarget {
        // MyGo 可直接更新曲库，保存前重新查询，避免使用上次订阅的旧音源。
        val available = currentSources()
        val configured = currentDefaultTarget()
        return HostApi.destinationEffective(
            preferred = preferred,
            configured = configured,
            sources = available,
        )
    }

    private suspend fun execute(task: DownloadTask) {
        try {
            step(task.id, HostApi::taskBegin)
            if (task.localAudioPath == null && !confirmLibraryDuplicate(task.track.toSong(), task.quality)) {
                step(task.id, HostApi::taskDecline)
                return
            }
            val directory = File(storage.stagingDirectory, task.id).apply { mkdirs() }
            val scratch = File(directory, "audio.part")
            val warnings = task.warnings.toMutableList()
            val audio: File
            val embeddedLyrics: String?
            if (task.localAudioPath != null) {
                audio = verifiedAudio(task, directory)
                validateAudioDuration(audio, task.track)
                embeddedLyrics = task.localLyrics
                // 旧版本留下的待补传音频也要核验，不能继续只显示所选档位。
                if (task.actualQualityLabel == null) {
                    rate(task, audio, warnings)
                }
            } else {
                val ref = parseOnlineTrack(task.track.reference) ?: error("在线歌曲信息无效，请重新加入队列")
                val requested = LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT
                val (audioRef, extension) = downloadAudio(task.id, ref, requested, scratch)
                val base = downloadBaseName(task.track)
                audio = File(directory, "$base.$extension")
                scratch.copyTo(audio, overwrite = true)
                step(task.id, HostApi::taskMetadata)
                warnings.clear()
                rate(task, audio, warnings)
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
                val hash = com.muses.player.core.scrape.writeback.audioFileHash(audio)
                store.update { rows -> rows.map { row ->
                    if (row.id != task.id) row else row.transition(
                        HostApi.taskCached(row.summary(), audio.absolutePath, hash, warnings)
                    ).copy(localLyrics = embeddedLyrics)
                } }
                scratch.delete()
            }
            val files = listOf(audio)
            val previousTarget = task.target
            val target = effectiveTarget(previousTarget)
            HostApi.downloadMetaTarget(
                previous = previousTarget,
                target = target,
                changed = previousTarget != target,
            )?.let {
                warnings += it
                }
            val total = files.sumOf { it.length() }
            step(task.id) { HostApi.taskTransfer(it, target, total, warnings) }
            val recoverUpload = HostApi.taskFlowRecover(
                task = task.summary(),
                target = target,
                total = total,
            )
            val uploaded = if (target.kind == DownloadTargetKind.WEBDAV) upload(files, target, task.id, recoverUpload) else null
            // 提交阶段不可取消：否则暂停会留下已落盘的音频，却把任务标成失败。
            withContext(NonCancellable) {
                val saved = uploaded ?: storage.save(files, target) { bytes, size ->
                    step(task.id) { HostApi.taskSavedBytes(it, bytes, size) }
                }
                warnings.addAll(saved.warnings)
                if (!saved.skippedExisting) syncLibrary(target, saved, task, embeddedLyrics, warnings)
                step(task.id) { HostApi.taskComplete(it, saved.location, warnings, total, saved.skippedExisting) }
            }
            scratch.delete()
            files.forEach { it.delete() }
        } catch (e: CancellationException) {
            withContext(NonCancellable) { step(task.id, HostApi::taskCancel) }
            throw e
        } catch (e: Exception) {
            val stage = store.load().firstOrNull { it.id == task.id }?.status
            val message = when (e) {
                is UploadCommitTimeoutException -> e.message.orEmpty()
                is java.io.IOException -> HostApi.taskMessage(stage?.name, when (e) {
                    is java.net.SocketTimeoutException -> "timeout"
                    is java.net.UnknownHostException -> "host"
                    is javax.net.ssl.SSLException -> "tls"
                    else -> "io"
                })
                else -> downloadFailureMessage(e)
            }
            errorLog?.log(ErrorLogStore.Level.ERROR, "Download", HostApi.downloadDiagnostic(
                stage.toString(), message, buildJsonArray {
                    generateSequence(e as Throwable) { it.cause }.forEach { cause -> addJsonObject {
                        put("type", cause.javaClass.name)
                        if (cause is javax.net.ssl.SSLException || cause is java.net.SocketTimeoutException)
                            put("detail", cause.message)
                        put("frames", payload(cause.stackTrace.map { it.toString() }))
                    } }
                }
            ))
            step(task.id) { HostApi.taskError(it, message) }
        }
    }

    private suspend fun rate(task: DownloadTask, audio: File, warnings: MutableList<String>) {
        val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,
            audio.extension, readAudioQuality(audio))
        report.warning?.let(warnings::add)
        step(task.id) { HostApi.taskRated(it, report, warnings) }
    }

    private fun DownloadTask.summary() = copy(track = track.copy(lyrics = null), localLyrics = null)

    private fun DownloadTask.transition(result: DownloadTask): DownloadTask {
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
        return HostApi.routingAlternatives(
            original = ref,
            platforms = platforms,
            items = items,
        ).map(items::get)
    }

    private suspend fun downloadAudio(
        taskId: String, ref: OnlineTrackRef, requested: LxQuality, scratch: File,
    ): Pair<OnlineTrackRef, String> {
        var state = HostApi.attemptStart(null, requested.key, candidateProvider != null)
        val items = mutableListOf(ref)
        val fallback = File(scratch.parentFile, "audio.fallback")
        var saved: Pair<OnlineTrackRef, String>? = null
        var savedLevel: String? = null
        val fetched = mutableSetOf<String>()
        val rejected = mutableSetOf<String>()
        var lastError: Exception? = null
        var truncated: DownloadQualityUnavailable? = null
        try {
            while (true) {
                currentCoroutineContext().ensureActive()
                when (state.Next) {
                    "alternatives" -> {
                        items.addAll(alternatives(ref))
                        state = HostApi.attemptAlternatives(state = state, count = items.size - 1)
                        continue
                    }
                    "restore" -> {
                        fallback.copyTo(scratch, overwrite = true)
                        step(taskId) { HostApi.taskRestore(it, savedLevel, scratch.length()) }
                        return requireNotNull(saved)
                    }
                    "throw" -> throw (if (candidateProvider != null) truncated else null) ?: lastError
                        ?: IllegalStateException(state.Reason)
                    "resolve" -> Unit
                    else -> error("未知的下载步骤")
                }
                val item = items[state.Index]
                val level = state.Level
                val quality = requireNotNull(LxQuality.fromKey(state.Levels[level]))
                var url: com.muses.player.core.lxsdk.LxMusicUrl? = null
                try {
                    val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(taskId, item, quality, rejected) }
                    url = resolved
                    state = HostApi.attemptUrl(
                        state = state,
                        actual = resolved.quality?.key,
                        duplicate = resolved.url in fetched,
                    )
                    if (state.Next != "fetch") continue
                    if (state.Reset) {
                        scratch.delete()
                        step(taskId, HostApi::taskReset)
                    }
                    step(taskId) { HostApi.taskDownloading(it, resolved.quality?.key) }
                    val ext = fetchAudio(taskId, resolved, scratch)
                    fetched.add(resolved.url)
                    val actual = if (candidateProvider == null) null else {
                        val probe = File(scratch.parentFile, "quality-probe.$ext")
                        try {
                            scratch.copyTo(probe, overwrite = true)
                            readAudioQuality(probe)
                        } finally { probe.delete() }
                    }
                    state = HostApi.attemptAudio(state = state, selected = quality.name, actual = actual)
                    if (state.Next == "accept") return item to ext
                    if (state.Save) {
                        scratch.copyTo(fallback, overwrite = true)
                        saved = item to ext
                        savedLevel = resolved.quality?.key
                    }
                } catch (e: TimeoutCancellationException) {
                    currentCoroutineContext().ensureActive()
                    lastError = IllegalStateException("音源无响应（等待超时），请稍后重试或更换音源脚本")
                    state = HostApi.attemptTimeout(state)
                } catch (e: CancellationException) { throw e }
                catch (e: com.muses.player.core.lxsdk.LxResolveException) {
                    if (candidateProvider != null || rejected.isEmpty()) lastError = e
                    state = HostApi.attemptResolveerror(state = state, rejected = rejected.isNotEmpty())
                } catch (e: DownloadQualityUnavailable) {
                    lastError = e
                    if (e.truncated) {
                        truncated = e
                        url?.let { rejected.add(it.url) }
                    }
                    state = HostApi.attemptUnavailable(
                        state = state,
                        truncated = e.truncated,
                        retry = resolveAudio == null,
                        actual = url?.quality?.key,
                    )
                }
            }
        } finally { if (candidateProvider != null) fallback.delete() }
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
                step(taskId, HostApi::taskReset)
                throw e
            } finally { probe.delete() }
        }
        return extension
    }

    private fun validateAudioDuration(audio: File, track: DownloadTrack) {
        val expected = track.durationMs.takeIf { it > 0 }
            ?: parseOnlineTrack(track.reference)?.expectedDurationMs()
        if (expected == null || expected < 90_000) return
        val actual = audioDurationMs(audio)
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
        val song = HostApi.downloadMetaLibrary(
            target = target,
            track = task.track.copy(lyrics = null),
            physical = saved.physicalPath,
            location = saved.location,
            lyrics = lyrics,
        ) ?: return
        try {
            songs.upsert(song)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            warnings += "文件已保存，曲库同步失败，请重新扫描音源"
        }
    }

    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef, warnings: MutableList<String>): Pair<String?, ByteArray?> {
        val seed = HostApi.downloadMetaSeed(track = task.track, ref = ref)
        var lyrics = seed.lyrics
        val policy = HostApi.metadataPolicy()
        var failed = false
        try {
            val raw = withTimeoutOrNull(policy.script) { metadata.resolveLyrics(ref) }
            val script = raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }
            val doc = if (script?.lines?.any { it.syllables.isNotEmpty() } == true) script else
                withTimeoutOrNull(policy.match) { lyricsMatcher?.matchDocument(task.track.id, task.track.title,
                    task.track.artist, task.track.album, task.track.durationMs, songPath = ref.encode()) } ?: script
            if (doc != null) lyrics = HostApi.downloadMetaLyrics(
                lines = doc.lines.map { it.copy(syllables = emptyList()) },
            )
        } catch (e: CancellationException) { throw e } catch (_: Exception) { failed = true }
        val resolved = try { withTimeoutOrNull(policy.cover) { metadata.resolveCover(ref) } }
        catch (e: CancellationException) { throw e } catch (_: Exception) { null }
        val art = HostApi.metadataArt(seed.cover, resolved)
        val cover = try {
            art.url?.let { url ->
                if (art.local) File(java.net.URI(url)).inputStream().use { it.readBounded(policy.limit) }
                else network(Request.Builder().url(url.toHttpUrl()).build()) { response ->
                    check(response.isSuccessful)
                    response.body?.byteStream()?.use { it.readBounded(policy.limit) }
                }
            }
        } catch (e: CancellationException) { throw e } catch (_: Exception) { null }
        warnings.addAll(HostApi.metadataWarnings(failed, lyrics, cover != null))
        return lyrics to cover
    }

    private suspend fun upload(files: List<File>, target: DownloadTarget, taskId: String, recoverUpload: Boolean): SavedDownload {
        val server = target.sourceId?.let { sources.getSource(it) }
        val plan = HostApi.downloadUpload(server, target.directory)
        plan.error?.let { error(it) }
        val directory = requireNotNull(plan.directory)
        val source = requireNotNull(server)
        val authorization = Credentials.basic(source.username.orEmpty(),
            credentials.getPassword(source.id) ?: error("WebDAV 密码不存在，请重新配置该音源"))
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
            "start" -> NativeApi.transferStart(transfer, session, taskId, storage.stagingDirectory.absolutePath,
                url, validator, upload)
            "quality" -> {
                val name = requireNotNull(state?.Probe)
                require(File(name).name == name && name.startsWith("quality-"))
                val incoming = readAudioQuality(requireNotNull(audio))
                val old = readAudioQuality(File(audio.parentFile, name))
                NativeApi.transferQuality(transfer, session, name, incoming != null && old != null && incoming.higherThan(old))
            }
            "cancel" -> NativeApi.transferCancel(transfer, session)
            "poll" -> NativeApi.transferPoll(transfer, session)
            else -> error("无效的传输状态")
        }
        try {
            while (true) {
                currentCoroutineContext().ensureActive()
                val previous = state
                val update = exchange(previous?.Next ?: "start")
                state = update
                if (upload == null) {
                    if (update.Ready) step(taskId) { HostApi.taskProgress(it, update.Bytes, update.Total, update.Validator) }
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
            step(taskId) { HostApi.taskSavedBytes(it, bytes, null) }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
        }
    }

    private suspend fun reportTransferMessage(taskId: String, message: String?) {
        try { step(taskId) { HostApi.taskNotice(it, message) } }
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

private class UploadCommitTimeoutException : IllegalStateException(
    "等待服务器保存超时，尚未确认远端文件完整。下载缓存已保留，请稍后重试；重试会先核验已上传文件",
)

private class DownloadQualityUnavailable(message: String, val truncated: Boolean = false) : Exception(message)

/** 展示根因而不是「下载失败」四个字：音源拒绝、格式不支持等都要能直接看到。 */
internal fun downloadFailureMessage(e: Exception): String = HostApi.routingFailure(
    type = e::class.simpleName,
    messages = generateSequence(e as Throwable) { it.cause }.mapNotNull { it.message }.toList(),
)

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
