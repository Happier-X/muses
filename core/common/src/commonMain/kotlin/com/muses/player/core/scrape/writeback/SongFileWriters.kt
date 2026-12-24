package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.scrape.hostOptional
import com.muses.player.core.scrape.HostApi


import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.ports.TagPort
import com.muses.player.core.webdav.WebDavClient
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** 默认实现：Ktor 二进制 GET（ScrapeHttp.getBytes，P2c 起经 CIO） */
class HttpCoverBytesFetcher(private val http: ScrapeHttp = ScrapeHttp()) : CoverBytesFetcher {
    override suspend fun fetch(remoteUrl: String): ByteArray? = hostOptional {
        http.getBytes(remoteUrl)
    }
}

// ── WebDAV URL 构造（翻译 src/features/sources/webdav.ts）───────

/**
 * 本地写路径：直接对 song.path 指向的物理文件经 [TagPort] 写入。
 * 文件不存在/格式不支持均由 TagPort 实现折叠为 write_failed 结果（对齐 file-failed 分类）。
 *
 * 保存方式优先「同目录临时文件 + 原子替换」，因为写标签失败时原文件零风险；
 * 但安卓外部存储（/storage/emulated/0 下的 SAF 授权目录）不允许应用 rename 不是自己创建的文件，
 * 原子替换会返回 EPERM，所以必须回退为对原文件原地覆盖写入。
 */
class LocalAudioTagFileWriter(
    private val tagPort: TagPort,
    /** 原子替换实现；默认同目录 rename，单测可注入失败以覆盖外部存储回退路径 */
    private val atomicReplace: (File, File) -> Unit = { staged, original ->
        java.nio.file.Files.move(staged.toPath(), original.toPath(),
            java.nio.file.StandardCopyOption.ATOMIC_MOVE, java.nio.file.StandardCopyOption.REPLACE_EXISTING)
    },
) : AudioTagFileWriter {
    override suspend fun captureSnapshot(song: Song) = withContext(Dispatchers.IO) {
        hostOptional {
            val file = if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)) else File(song.path)
            tagPort.readSnapshot(file)
        }
    }

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =
        writeLocal(song, changes, coverBytes, null)

    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult =
        writeLocal(song, changes, coverBytes, expectedRevision)

    private suspend fun writeLocal(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String?): FileWriteResult =
        withContext(Dispatchers.IO) {
            val path = if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)).path else song.path
            val original = File(path).canonicalFile
            currentCoroutineContext().ensureActive()
            val plan = HostApi.Write.tagStage(file = original.path, expected = expectedRevision)
            plan.failure?.let { return@withContext it }
            val staged = File(requireNotNull(plan.path))
            try {
                currentCoroutineContext().ensureActive()
                val result = tagPort.writeAndVerify(staged, changes, coverBytes)
                if (!result.ok) return@withContext result
                fun guard(fallback: Boolean) = HostApi.Write.tagReplacement(file = original.path, staged = staged.path, expected = plan.revision, fallback = fallback)
                guard(false)?.let { return@withContext it }
                currentCoroutineContext().ensureActive()
                hostAttempt({ atomicReplace(staged, original) }) { _ -> guard(true)?.let { return@withContext it } }
                tagPort.verifyTags(original, changes, coverBytes)
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { HostApi.Write.tagFailure(kind = "local", message = e.message) }
            finally { staged.delete() }
        }
}

suspend fun matchesReviewedAudioCopy(file: File, expectedRevision: String): Boolean {
    currentCoroutineContext().ensureActive()
    return HostApi.Storage.fileRevisionCopy(file = file.canonicalPath, expected = expectedRevision) == true
}

suspend fun readLocalAudioRevision(song: Song): String? = withContext(Dispatchers.IO) {
    if (song.sourceType != SourceType.LOCAL || song.path.startsWith("content:", true)) return@withContext null
    hostOptional {
        val file = if (song.path.startsWith("file:", true)) File(java.net.URI(song.path)) else File(song.path)
        if (!file.isFile) return@withContext null
        HostApi.Storage.fileRevision(file.canonicalPath)
    }
}

/** 乐观检查只覆盖当前保存过程，不能代替跨进程的条件替换或审核时的版本快照。 */
class WebDavAudioTagFileWriter(
    private val sourceRepository: SourceRepository,
    private val credentialsRepository: CredentialsRepository,
    /** 提供可用的 WebDAV 客户端（单例复用；串行写回下 authenticate 切换安全） */
    private val webDavClientFactory: suspend () -> WebDavClient,
    /** 标签写入端口（jaudiotagger 双端实现） */
    private val tagPort: TagPort,
    /** 下载临时目录（cache 目录，由装配方提供） */
    private val tempDir: File,
    private val pendingUploads: PendingScrapeUploads = PendingScrapeUploads.shared,
) : AudioTagFileWriter {

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
        pendingUploads.forSong(song.id)?.let {
            HostNotice.PendingUpload.fail()
        }
        val source = sourceRepository.getSource(song.sourceId)
        val plan = HostApi.Write.tagWebDav(server = source, path = song.path)
        plan.failure?.let { return it }
        val url = requireNotNull(plan.url)
        val remote = requireNotNull(source)
        val password = credentialsRepository.getPassword(remote.id)
            ?: return HostApi.Write.tagFailure(kind = "password", message = null)
        val client = webDavClientFactory().newSession()
        client.authenticate(remote.username.orEmpty(), password)
        val temp = try {
            tempDir.mkdirs()
            File.createTempFile("muses-scrape-", requireNotNull(plan.extension), tempDir)
        } catch (e: Exception) { return HostApi.Write.tagFailure(kind = "temp", message = e.message) }
        try {
            hostAttempt({ client.get(url, temp) }) { e -> return HostApi.Write.tagFailure(kind = "download", message = e.message) }
            val original = withContext(Dispatchers.IO) { audioFileHash(temp) }
            val result = withContext(Dispatchers.IO) { tagPort.writeAndVerify(temp, changes, coverBytes) }
            if (!result.ok) return result
            val upload = HostApi.Write.tagUpload(title = song.title, changes = changes, format = changes.lyricsFormat?.wire)
            val task = pendingUploads.prepare(song.id, remote.id, requireNotNull(remote.url), url,
                upload.title, temp, original, upload.metadata)
            return if (pendingUploads.upload(task, client)) FileWriteResult(ok = true)
                else HostApi.Write.tagFailure(kind = "pending", message = null)
        } finally { temp.delete() }
    }
}

class SourceTagWriter(private val local: AudioTagFileWriter, private val remote: AudioTagFileWriter) :
    AudioTagFileWriter by local {
    override suspend fun captureSnapshot(song: Song) =
        if (song.sourceType == SourceType.LOCAL) local.captureSnapshot(song) else null

    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =
        when (song.sourceType) {
            SourceType.LOCAL -> local.write(song, changes, coverBytes)
            SourceType.WEBDAV -> remote.write(song, changes, coverBytes)
            SourceType.ONLINE -> FileWriteResult(false, "online_unsupported", HostNotice.OnlineReadOnly.text)
        }
}
