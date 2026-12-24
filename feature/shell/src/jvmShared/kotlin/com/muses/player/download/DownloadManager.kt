package com.muses.player.download

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.hostOptional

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

    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {
        ready.await()
        val ids = store.transition("start", ids = { requested }, expected = expected, target = defaultTarget)
        if (ids.isEmpty()) return@launch
        synchronized(schedulerLock) {
            val schedule = HostApi.Download.scheduleAdd(pending = pendingStarts, requested = ids, running = batch?.isActive == true)
            pendingStarts = schedule.pending
            if (!schedule.launch) return@synchronized
            try { runningChanged(true) } catch (_: Exception) {
                pendingStarts = emptyList()
                notify(HostNotice.DownloadService.text)
                return@synchronized
            }
            batch = scope.launch {
                while (true) {
                    val rows = store.load()
                    val next = synchronized(schedulerLock) {
                        val step = HostApi.Download.scheduleNext(pending = pendingStarts, ids = rows.map { it.id }, statuses = rows.map { it.status }, uploading = scrapeRunning)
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
            val step = HostApi.Download.schedulePause(pending = pendingStarts, active = activeId, id = id)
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
        return HostApi.Download.destinationEffective(
            preferred = preferred,
            configured = configured,
            sources = available,
        )
    }

    private suspend fun execute(task: DownloadTask) {
        try {
            step(task.id, HostApi.Download::taskBegin)
            val preparation = HostApi.Download.prepareDownload(task.summary())
            preparation.error?.let { error(it) }
            if (!preparation.cached && !confirmLibraryDuplicate(task.track.toSong(), task.quality)) {
                step(task.id, HostApi.Download::taskDecline)
                return
            }
            val directory = File(storage.stagingDirectory, task.id).apply { mkdirs() }
            val scratch = File(directory, "audio.part")
            val warnings = preparation.warnings.toMutableList()
            val (audio, lyrics) = if (preparation.cached) {
                val file = verifiedAudio(task, directory)
                validateAudioDuration(file, task.track)
                if (preparation.rate) rate(task, file, warnings)
                file to task.localLyrics
            } else prepareAudio(task, requireNotNull(preparation.ref), scratch, warnings)

            val target = effectiveTarget(task.target)
            val total = audio.length()
            val destination = HostApi.Download.transferDestination(task = task.summary(), target = target, total = total)
            destination.warning?.let(warnings::add)
            step(task.id) { HostApi.Download.taskTransfer(task = it, target = target, total = total, warnings = warnings) }
            val files = listOf(audio)
            val uploaded = if (destination.upload) upload(files, target, task.id, destination.recover) else null
            withContext(NonCancellable) {
                val saved = uploaded ?: storage.save(files, target) { bytes, size ->
                    step(task.id) { HostApi.Download.taskSavedBytes(task = it, bytes = bytes, total = size) }
                }
                val result = HostApi.Download.savedResult(track = task.track.copy(lyrics = null), target = target, saved = saved, lyrics = lyrics)
                warnings.addAll(result.warnings)
                result.song?.let { song ->
                    hostAttempt({ songs.upsert(song) }) { _ -> warnings += result.failure }
                }
                step(task.id) { HostApi.Download.taskComplete(task = it, location = saved.location, warnings = warnings, total = total, skipped = saved.skippedExisting) }
            }
            scratch.delete()
            audio.delete()
        } catch (e: CancellationException) {
            withContext(NonCancellable) { step(task.id, HostApi.Download::taskCancel) }
            throw e
        } catch (e: Exception) {
            val phase = store.load().firstOrNull { it.id == task.id }?.status
            val kind = when (e) {
                is UploadCommitTimeoutException -> "commit"
                is java.net.SocketTimeoutException -> "timeout"
                is java.net.UnknownHostException -> "host"
                is javax.net.ssl.SSLException -> "tls"
                is java.io.IOException -> "io"
                else -> "other"
            }
            val causes = generateSequence(e as Throwable) { it.cause }.map {
                DownloadCause(it.javaClass.name, it.message,
                    it !is javax.net.ssl.SSLException && it !is java.net.SocketTimeoutException,
                    if (errorLog == null) emptyList() else it.stackTrace.map(StackTraceElement::toString))
            }.toList()
            val failure = HostApi.Download.failureReport(phase = phase.toString(), kind = kind, type = e::class.simpleName, causes = causes)
            errorLog?.log(ErrorLogStore.Level.ERROR, "Download", failure.detail, e)
            step(task.id) { HostApi.Download.taskError(task = it, message = failure.message) }
        }
    }

    private suspend fun prepareAudio(task: DownloadTask, ref: OnlineTrackRef, scratch: File,
        warnings: MutableList<String>): Pair<File, String?> {
        val requested = LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT
        val (audioRef, extension) = downloadAudio(task.id, ref, requested, scratch)
        val audio = File(scratch.parentFile, downloadBaseName(task.track) + "." + extension)
        scratch.copyTo(audio, overwrite = true)
        step(task.id, HostApi.Download::taskMetadata)
        rate(task, audio, warnings)
        val (lyrics, cover) = collectMetadata(task, audioRef, warnings)
        val tags = HostApi.Download.prepareDownloadTags(track = task.track.copy(lyrics = null), lyrics = lyrics)
        val written = hostAttempt({ tagPort.writeTags(audio, tags, cover).ok }) { _ -> false }
        if (!written) scratch.copyTo(audio, overwrite = true)
        val cache = HostApi.Download.confirmCache(file = audio.absolutePath, written = written)
        cache.error?.let { error(it) }
        cache.warning?.let(warnings::add)
        val embedded = lyrics.takeIf { written }
        store.update { rows -> rows.map { row ->
            if (row.id != task.id) row else row.transition(
                HostApi.Download.taskCached(task = row.summary(), path = audio.absolutePath, hash = requireNotNull(cache.hash), warnings = warnings)
            ).copy(localLyrics = embedded)
        } }
        scratch.delete()
        return audio to embedded
    }

    private suspend fun rate(task: DownloadTask, audio: File, warnings: MutableList<String>) {
        val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,
            audio.extension, readAudioQuality(audio))
        report.warning?.let(warnings::add)
        step(task.id) { HostApi.Download.taskRated(task = it, report = report, warnings = warnings) }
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
        val items = hostAttempt({
            withTimeoutOrNull(15_000) { provider.candidates(ref, platforms) }.orEmpty()
        }) { _ -> return emptyList() }
        return HostApi.Download.routingAlternatives(
            original = ref,
            platforms = platforms,
            items = items,
        ).map(items::get)
    }

    private suspend fun downloadAudio(
        taskId: String, ref: OnlineTrackRef, requested: LxQuality, scratch: File,
    ): Pair<OnlineTrackRef, String> {
        var state = HostApi.Download.attemptStart(state = null, requested = requested.key, multi = candidateProvider != null)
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
                        state = HostApi.Download.attemptAlternatives(state = state, count = items.size - 1)
                        continue
                    }
                    "restore" -> {
                        fallback.copyTo(scratch, overwrite = true)
                        step(taskId) { HostApi.Download.taskRestore(task = it, quality = savedLevel, bytes = scratch.length()) }
                        return requireNotNull(saved)
                    }
                    "throw" -> throw (if (candidateProvider != null) truncated else null) ?: lastError
                        ?: IllegalStateException(state.Reason)
                    "resolve" -> Unit
                    else -> HostNotice.DownloadStep.fail()
                }
                val item = items[state.Index]
                val level = state.Level
                val quality = requireNotNull(LxQuality.fromKey(state.Levels[level]))
                var url: com.muses.player.core.lxsdk.LxMusicUrl? = null
                try {
                    val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(taskId, item, quality, rejected) }
                    url = resolved
                    state = HostApi.Download.attemptUrl(
                        state = state,
                        actual = resolved.quality?.key,
                        duplicate = resolved.url in fetched,
                    )
                    if (state.Next != "fetch") continue
                    if (state.Reset) {
                        scratch.delete()
                        step(taskId, HostApi.Download::taskReset)
                    }
                    step(taskId) { HostApi.Download.taskDownloading(task = it, quality = resolved.quality?.key) }
                    val ext = fetchAudio(taskId, resolved, scratch)
                    fetched.add(resolved.url)
                    val actual = if (candidateProvider == null) null else {
                        val probe = File(scratch.parentFile, "quality-probe.$ext")
                        try {
                            scratch.copyTo(probe, overwrite = true)
                            readAudioQuality(probe)
                        } finally { probe.delete() }
                    }
                    state = HostApi.Download.attemptAudio(state = state, selected = quality.name, actual = actual)
                    if (state.Next == "accept") return item to ext
                    if (state.Save) {
                        scratch.copyTo(fallback, overwrite = true)
                        saved = item to ext
                        savedLevel = resolved.quality?.key
                    }
                } catch (e: TimeoutCancellationException) {
                    currentCoroutineContext().ensureActive()
                    lastError = IllegalStateException(HostNotice.SourceSlow.text)
                    state = HostApi.Download.attemptTimeout(state)
                } catch (e: CancellationException) { throw e }
                catch (e: com.muses.player.core.lxsdk.LxResolveException) {
                    if (candidateProvider != null || rejected.isEmpty()) lastError = e
                    state = HostApi.Download.attemptResolveerror(state = state, rejected = rejected.isNotEmpty())
                } catch (e: DownloadQualityUnavailable) {
                    lastError = e
                    if (e.truncated) {
                        truncated = e
                        url?.let { rejected.add(it.url) }
                    }
                    state = HostApi.Download.attemptUnavailable(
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
        val validator = HostApi.Download.resumeToken(quality = resolved.quality?.key, requested = current?.requestedQuality, validator = current?.resumeValidator)
        val extension = runTransfer(taskId, resolved.url, validator = validator).Extension
        if (extension.isEmpty()) throw DownloadQualityUnavailable(HostNotice.AudioUnsupported.text)
        if (current != null) {
            val probe = File(scratch.parentFile, "duration-probe.$extension")
            try {
                scratch.copyTo(probe, overwrite = true)
                validateAudioDuration(probe, current.track)
            } catch (e: DownloadQualityUnavailable) {
                // 试听分片不能续传、不能作为音质降档的备用音频保存。
                scratch.delete()
                step(taskId, HostApi.Download::taskReset)
                throw e
            } finally { probe.delete() }
        }
        return extension
    }

    private fun validateAudioDuration(audio: File, track: DownloadTrack) {
        val expected = track.durationMs.takeIf { it > 0 }
            ?: parseOnlineTrack(track.reference)?.expectedDurationMs()
        if (expected == null || expected < 90_000) return
        HostApi.Download.durationFailure(actual = audioDurationMs(audio), expected = expected)?.let {
            throw DownloadQualityUnavailable(it, truncated = true)
        }
    }

    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef, warnings: MutableList<String>): Pair<String?, ByteArray?> {
        val seed = HostApi.Download.downloadMetaSeed(track = task.track, ref = ref)
        var lyrics = seed.lyrics
        val policy = HostApi.Download.metadataPolicy()
        var failed = false
        hostAttempt({
            val raw = withTimeoutOrNull(policy.script) { metadata.resolveLyrics(ref) }
            val script = raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }
            val doc = if (script?.lines?.any { it.syllables.isNotEmpty() } == true) script else
                withTimeoutOrNull(policy.match) { lyricsMatcher?.matchDocument(task.track.id, task.track.title,
                    task.track.artist, task.track.album, task.track.durationMs, songPath = ref.encode()) } ?: script
            if (doc != null) lyrics = HostApi.Download.downloadMetaLyrics(
                lines = doc.lines.map { it.copy(syllables = emptyList()) },
            )
        }) { _ -> failed = true }
        val resolved = hostOptional { withTimeoutOrNull(policy.cover) { metadata.resolveCover(ref) } }
        val art = HostApi.Download.metadataArt(original = seed.cover, resolved = resolved)
        val cover = hostOptional {
            art.url?.let { url ->
                if (art.local) File(java.net.URI(url)).inputStream().use { it.readBounded(policy.limit) }
                else network(Request.Builder().url(url.toHttpUrl()).build()) { response ->
                    check(response.isSuccessful)
                    response.body?.byteStream()?.use { it.readBounded(policy.limit) }
                }
            }
        }
        warnings.addAll(HostApi.Download.metadataWarnings(failed = failed, lyrics = lyrics, cover = cover != null))
        return lyrics to cover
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
                val incoming = readAudioQuality(requireNotNull(audio))
                val old = readAudioQuality(File(audio.parentFile, name))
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
                val plan = HostApi.Download.transferDecision(row = update, upload = upload != null, previous = previous?.Message)
                if (plan.progress && upload == null) step(taskId) {
                    HostApi.Download.taskProgress(task = it, bytes = update.Bytes, total = update.Total, validator = update.Validator)
                }
                if (upload != null && (plan.progress || plan.notice)) {
                    hostAttempt({
                        step(taskId) {
                            val row = if (plan.progress) HostApi.Download.taskSavedBytes(task = it, bytes = update.Bytes, total = null) else it
                            if (plan.notice) HostApi.Download.taskNotice(task = row, message = update.Message) else row
                        }
                    }) { _ -> }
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
