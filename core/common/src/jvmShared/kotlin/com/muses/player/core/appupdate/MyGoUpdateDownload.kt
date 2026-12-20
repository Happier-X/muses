package com.muses.player.core.appupdate

import java.io.File
import java.security.MessageDigest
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
    private data class Progress(val tag: String = "", val phase: String = "", val bytes: Long = 0, val total: Long = 0)

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile var release: ReleaseInfo? = null
    @Volatile private var progress = Progress()
    @Volatile private var readyRelease: ReleaseInfo? = null
    private var job: Job? = null
    private var installing = false

    @Synchronized
    fun request(action: String, tag: String, directory: File): JsonObject {
        when (action) {
            "status" -> Unit
            "cancel" -> if (tag == progress.tag) job?.cancel() else Unit
            "download", "redownload" -> if (job == null) {
                check(!installing) { "正在处理安装，请稍后重试" }
                val info = requireNotNull(release?.takeIf { it.tag == tag }) { "请重新检查更新" }
                val url = "https://github.com/Happier-X/muses/releases/download/${info.tag}/${info.name}"
                val dest = File(directory, info.name)
                val reuseExisting = action != "redownload" && (progress.tag != tag || progress.phase != "failed")
                if (action == "redownload") {
                    dest.delete()
                    File(directory, "${info.name}.part").delete()
                }
                progress = Progress(tag, "downloading", total = info.sizeBytes)
                readyRelease = null
                val task = scope.launch(start = CoroutineStart.LAZY) {
                    val result = downloadReleaseFile(url, dest, info.sizeBytes, reuseExisting) { bytes, total ->
                        progress = Progress(tag, "downloading", bytes, total)
                    }
                    if (result.isSuccess) readyRelease = info
                    progress = progress.copy(phase = if (result.isSuccess) "ready" else "failed")
                }
                job = task
                task.invokeOnCompletion { cause ->
                    synchronized(this) {
                        if (job === task) {
                            if (cause is CancellationException) progress = Progress(tag, "cancelled")
                            else if (cause != null) progress = Progress(tag, "failed")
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
            val pattern = Regex("sha256:[a-fA-F0-9]{64}")
            val expected = requireNotNull(info.digest?.takeIf(pattern::matches)
                ?: release?.takeIf { it.tag == tag && it.name == info.name }?.digest?.takeIf(pattern::matches)) {
                "缺少安装包校验信息，请重新检查更新，或打开发布页安装"
            }
            val file = File(directory, info.name)
            val verified = withContext(Dispatchers.IO) {
                if (!file.isFile) return@withContext false
                val sha = MessageDigest.getInstance("SHA-256")
                file.inputStream().buffered().use { input ->
                    val buffer = ByteArray(64 * 1024)
                    var count = input.read(buffer)
                    while (count >= 0) {
                        sha.update(buffer, 0, count)
                        count = input.read(buffer)
                    }
                }
                sha.digest().joinToString("") { "%02x".format(it) }.equals(expected.substringAfter(':'), ignoreCase = true)
            }
            if (!verified) {
                file.delete()
                progress = Progress(tag, "failed")
                error("安装包校验失败，请重新下载")
            }
            val message = launch(file)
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
