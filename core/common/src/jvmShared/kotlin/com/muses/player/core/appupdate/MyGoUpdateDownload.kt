package com.muses.player.core.appupdate

import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal object MyGoUpdateDownload {
    private data class Progress(val tag: String = "", val phase: String = "", val bytes: Long = 0, val total: Long = 0, val speed: Long = 0)

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile var release: ReleaseInfo? = null
    @Volatile private var progress = Progress()
    @Volatile private var readyRelease: ReleaseInfo? = null
    private var job: Job? = null
    private var installing = false
    private var automatic = false

    @Synchronized
    fun cancelAutomatic() {
        if (automatic) job?.cancel()
        automatic = false
    }

    suspend fun automaticInstaller(directory: File): JsonObject {
        val info = synchronized(this) {
            readyRelease?.takeIf { automatic && !installing && job == null && progress.phase == "ready" && it == release }
        } ?: return buildJsonObject {}
        val file = File(directory, info.name)
        val valid = withContext(Dispatchers.IO) { verifyUpdateFile(file, info) }
        return buildJsonObject {
            if (valid) {
                put("path", file.absolutePath)
                put("digest", info.digest)
            }
        }
    }

    @Synchronized
    fun request(action: String, tag: String, directory: File): JsonObject {
        when (action) {
            "status" -> Unit
            "cancel" -> if (tag == progress.tag) job?.cancel() else Unit
            "download", "redownload", "auto-download" -> if (job == null) {
                check(!installing) { "正在处理安装，请稍后重试" }
                val info = requireNotNull(release?.takeIf { it.tag == tag }) { "请重新检查更新" }
                val dest = File(directory, info.name)
                automatic = action == "auto-download"
                if (action == "redownload") {
                    dest.delete()
                    updatePart(dest, info).delete()
                }
                progress = Progress(tag, "downloading", total = info.sizeBytes)
                readyRelease = null
                val task = scope.launch(start = CoroutineStart.LAZY) {
                    downloadVerifiedUpdate(info, dest) { bytes, total, speed ->
                        progress = Progress(tag, "downloading", bytes, total, speed)
                    }
                    readyRelease = info
                    progress = progress.copy(phase = "ready", speed = 0)
                }
                job = task
                task.invokeOnCompletion { cause ->
                    synchronized(this) {
                        if (job === task) {
                            if (cause is CancellationException) progress = Progress(tag, "cancelled")
                            else if (cause != null) {
                                updateLog("更新包下载失败：${cause.message}")
                                progress = Progress(tag, "failed")
                            }
                            job = null
                        }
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
            put("speed", snapshot.speed)
        }
    }

    suspend fun install(tag: String, directory: File, launch: suspend (File) -> String): JsonObject {
        val info = synchronized(this) {
            check(!installing && job == null) { "正在处理更新，请稍后重试" }
            check(progress.phase == "ready") { "请先下载更新包" }
            val ready = requireNotNull(readyRelease?.takeIf { it.tag == tag }) { "请先下载此版本的更新包" }
            installing = true
            ready
        }
        try {
            val file = File(directory, info.name)
            val verified = withContext(Dispatchers.IO) { verifyUpdateFile(file, info) }
            if (!verified) {
                file.delete()
                progress = Progress(tag, "failed")
                error("安装包校验失败，请重新下载")
            }
            val message = launch(file)
            synchronized(this) { automatic = false }
            updateLog("安装执行器：$message")
            return buildJsonObject {
                put("tag", tag)
                put("phase", "ready")
                put("message", message)
            }
        } finally {
            synchronized(this) { installing = false }
        }
    }
}
