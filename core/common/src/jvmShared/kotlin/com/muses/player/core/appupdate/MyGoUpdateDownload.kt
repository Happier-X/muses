package com.muses.player.core.appupdate

import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal object MyGoUpdateDownload {
    private data class Progress(val tag: String = "", val phase: String = "", val bytes: Long = 0, val total: Long = 0)

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile var release: ReleaseInfo? = null
    @Volatile private var progress = Progress()
    private var job: Job? = null

    @Synchronized
    fun request(action: String, tag: String, directory: File): JsonObject {
        when (action) {
            "status" -> Unit
            "cancel" -> if (tag == progress.tag) job?.cancel() else Unit
            "download" -> if (job == null) {
                val info = requireNotNull(release?.takeIf { it.tag == tag }) { "请重新检查更新" }
                val url = "https://github.com/Happier-X/muses/releases/download/${info.tag}/${info.name}"
                progress = Progress(tag, "downloading", total = info.sizeBytes)
                val task = scope.launch(start = CoroutineStart.LAZY) {
                    val result = downloadReleaseFile(url, File(directory, info.name), info.sizeBytes) { bytes, total ->
                        progress = Progress(tag, "downloading", bytes, total)
                    }
                    progress = progress.copy(phase = if (result.isSuccess) "ready" else "failed")
                }
                job = task
                task.invokeOnCompletion { cause ->
                    synchronized(this) {
                        if (cause is CancellationException) progress = Progress(tag, "cancelled")
                        else if (cause != null) progress = Progress(tag, "failed")
                        job = null
                    }
                }
                task.start()
            } else Unit
            else -> error("不支持的更新操作")
        }
        val snapshot = progress
        return buildJsonObject {
            put("tag", snapshot.tag)
            put("phase", snapshot.phase)
            put("bytes", snapshot.bytes)
            put("total", snapshot.total)
        }
    }
}
