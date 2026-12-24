package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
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
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

fun audioFileHash(file: File): String = workflow<JsonObject>("pendingAudio") {
    put("cmd", "digest")
    put("file", file.absolutePath)
}["hash"]?.jsonPrimitive?.content ?: error("本地音频完整性核验失败")

@Serializable
data class PendingScrapeUpload(
    val id: String,
    val songId: String,
    val sourceId: String,
    val sourceUrl: String,
    val url: String,
    val title: String,
    val fileName: String,
    val originalHash: String,
    val preparedHash: String,
    val error: String? = null,
    val metadata: PendingScrapeMetadata = PendingScrapeMetadata(),
)

@Serializable
data class PendingScrapeMetadata(
    val title: String? = null,
    val artist: String? = null,
    val album: String? = null,
    val coverUri: String? = null,
    val lyrics: String? = null,
    val lyricsFormat: String? = null,
)

fun interface UploadedAudioInvalidator { fun invalidate(path: String) }

/** 音频和任务记录均持久保存；只清理已经核验上传成功的应用私有副本。 */
class PendingScrapeUploads(private val directory: File) {
    companion object {
        val shared: PendingScrapeUploads by lazy {
            PendingScrapeUploads(File(PlatformDirs.appDataDir(), "pending-scrape-uploads"))
        }
    }
    private val mutex = Mutex()
    private val uploadMutex = Mutex()
    private val json = Json { ignoreUnknownKeys = true }
    private val manifest = File(directory, "tasks.json")
    private val state = MutableStateFlow(if (manifest.isFile)
        json.decodeFromString<List<PendingScrapeUpload>>(manifest.readText()) else emptyList())
    val tasks = state.asStateFlow()
    private val uploadingState = MutableStateFlow<String?>(null)
    val uploading = uploadingState.asStateFlow()

    fun file(task: PendingScrapeUpload): File = File(directory, "${task.id}/${task.fileName}")
    fun forSong(songId: String) = state.value.firstOrNull { it.songId == songId }

    @Serializable
    private data class Outcome(val tasks: List<PendingScrapeUpload>? = null, val copy: String? = null, val problem: String? = null)

    private fun command(cmd: String, id: String, input: JsonObjectBuilder.() -> Unit = {}): Outcome {
        val outcome = workflow<Outcome>("pendingAudio") {
            put("cmd", cmd)
            put("directory", directory.absolutePath)
            put("id", id)
            input()
        }
        outcome.problem?.let { error(it) }
        outcome.tasks?.let { state.value = it }
        return outcome
    }

    suspend fun exportCopy(id: String, save: suspend (File) -> Unit) = withContext(Dispatchers.IO) {
        val copy = mutex.withLock {
            File(requireNotNull(command("export", id) { put("active", uploadingState.value) }.copy))
        }
        try { save(copy) } finally { copy.delete(); copy.parentFile?.delete() }
    }

    suspend fun prepare(songId: String, sourceId: String, sourceUrl: String, url: String,
        title: String, audio: File, originalHash: String,
        metadata: PendingScrapeMetadata = PendingScrapeMetadata()): PendingScrapeUpload = withContext(Dispatchers.IO) {
        mutex.withLock {
            val id = UUID.randomUUID().toString()
            val task = PendingScrapeUpload(id, songId, sourceId, sourceUrl, url, title, "", originalHash, "", metadata = metadata)
            command("prepare", id) {
                put("task", payload(task))
                put("file", audio.absolutePath)
                put("extension", audio.extension)
            }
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
                check(audio.isFile && audioFileHash(audio) == task.preparedHash) { "本地音频完整性核验失败" }
                val eTag = withTimeout(90_000) { client.strongETag(task.url) }
                withTimeout(90_000) { client.get(task.url, probe) }
                fun decision(verify: Boolean) = workflow<String>("dav") {
                    put("cmd", "upload")
                    put("hash", audioFileHash(probe))
                    put("original", task.originalHash)
                    put("prepared", task.preparedHash)
                    put("tag", eTag)
                    put("verify", verify)
                }
                when (val next = decision(false)) {
                    "done" -> Unit
                    "write" -> {
                        withTimeout(120_000) { client.putIfMatch(task.url, audio, requireNotNull(eTag)) }
                        withTimeout(90_000) { client.get(task.url, probe) }
                        val result = decision(true)
                        check(result == "done") { result }
                    }
                    else -> error(next)
                }
                withContext(NonCancellable) {
                    onUploaded(task)
                    mutex.withLock { command("done", task.id) }
                    audio.delete()
                }
                true
            } catch (e: TimeoutCancellationException) {
                reportError(task.id, "网盘保存确认超时，本地文件已保留，请稍后补传")
                false
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                reportError(task.id, e.message ?: "上传未完成，请稍后补传")
                false
            } finally {
                probe.delete()
                uploadingState.value = null
            }
        }
    }

    suspend fun reportError(id: String, message: String) = withContext(Dispatchers.IO) {
        mutex.withLock { command("error", id) { put("message", message) } }
        Unit
    }
}
