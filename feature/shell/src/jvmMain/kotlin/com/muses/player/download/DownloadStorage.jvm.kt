package com.muses.player.download

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import java.nio.file.Files
import com.muses.player.core.scrape.HostApi
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.first

actual fun createDownloadStorage(settings: SettingsRepository): DownloadStorage = object : DownloadStorage {
    override val cacheDirectory = File(System.getProperty("java.io.tmpdir"), "muses-downloads")
    override val stagingDirectory = File(com.muses.player.core.data.platform.PlatformDirs.appDataDir(), "pending-downloads")
    override suspend fun exists(task: DownloadTask): Boolean {
        val location = task.savedLocation ?: return false
        return File(location).isFile
    }
    override suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload {
        // 设备下载目录可由用户自定义；未设置时落用户主目录的 Downloads/Muses
        val copy = DownloadCopy(files, target, settings.downloadDeviceDirectory.first(),
            File(System.getProperty("user.home"), "Downloads/Muses"), progress)
        val directory = File(copy.plan.root)
        require(directory.isAbsolute) { HostNotice.InvalidDirectory.text }
        directory.mkdirs()
        check(directory.isDirectory) { HostNotice.DirectoryUnavailable.text }
        val root = directory.canonicalFile
        val result = copy.save { file, _ ->
            val destination = File(root, file.name).canonicalFile
            require(destination.parentFile == root) { HostNotice.Filename.text }
            val staging = Files.createTempFile(root.toPath(), ".muses-", ".part")
            try {
                val length = file.length()
                var offset = 0L
                while (true) {
                    currentCoroutineContext().ensureActive()
                    val block = HostApi.Storage.stageCopy(file.absolutePath, root.path, staging.fileName.toString(), offset, length)
                    block.error?.let { error(it) }
                    copy.advance(block.offset - offset)
                    offset = block.offset
                    if (block.done) break
                }
                currentCoroutineContext().ensureActive()
                Files.move(staging, destination.toPath()).toString()
            } finally { staging.toFile().delete() }
        }
        return result.copy(physicalPath = result.location)
    }
}

actual fun keepDownloadsRunning(running: Boolean) = Unit
