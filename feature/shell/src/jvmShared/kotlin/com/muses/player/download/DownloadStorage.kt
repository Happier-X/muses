package com.muses.player.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.currentCoroutineContext

data class SavedDownload(val location: String, val physicalPath: String? = null, val warnings: List<String> = emptyList(), val skippedExisting: Boolean = false)

/** 下载先在私有目录完整写入标签，再提交到目标；目标端禁止覆盖已有文件。 */
interface DownloadStorage {
    val cacheDirectory: File
    val stagingDirectory: File get() = cacheDirectory
    suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload

    /**
     * 已完成任务的目标文件是否还在（本地/设备下载）。
     * 判定不了时返回 true —— 宁可提示「已下载过」，也不要重复下一份文件。
     * WebDAV 是远端地址，判断在 [DownloadManager] 里做。
     */
    suspend fun exists(task: DownloadTask): Boolean
}

expect fun createDownloadStorage(settings: SettingsRepository): DownloadStorage

expect fun keepDownloadsRunning(running: Boolean)

@kotlinx.serialization.Serializable
internal data class StoragePlan(val root: String, val grant: Boolean, val types: List<String>,
    val warnings: List<String>, val interval: Long, val buffer: Int)

internal class DownloadCopy(files: List<File>, target: DownloadTarget, configured: String, default: File,
    private val progress: suspend (Long, Long) -> Unit) {
    val plan = hostResult<StoragePlan>(HostApi.storagePlanSave(
        directory = target.directory,
        kind = target.kind.name,
        configured = configured,
        default = default.absolutePath,
        extensions = payload(files.map { it.extension }),
    ))
    private val total = files.sumOf { it.length() }
    private val buffer = ByteArray(plan.buffer)
    private var copied = 0L
    private var lastProgress = 0L

    suspend fun copy(file: File, output: java.io.OutputStream) {
        file.inputStream().use { input ->
            while (true) {
                currentCoroutineContext().ensureActive()
                val count = input.read(buffer)
                if (count < 0) break
                output.write(buffer, 0, count)
                copied += count
                val now = System.nanoTime()
                if (now - lastProgress > plan.interval) {
                    progress(copied, total)
                    lastProgress = now
                }
            }
        }
    }

    suspend fun finish() = progress(copied, total)
}
