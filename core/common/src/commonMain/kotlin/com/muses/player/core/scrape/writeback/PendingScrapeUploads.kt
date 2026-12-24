package com.muses.player.core.scrape.writeback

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
