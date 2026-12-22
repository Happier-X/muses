package com.muses.player.core.appupdate

import java.io.File
import java.io.FileOutputStream
import java.net.URI
import java.nio.file.Files
import java.nio.file.StandardCopyOption.REPLACE_EXISTING
import java.security.MessageDigest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ensureActive
import kotlin.coroutines.coroutineContext

private val updateDigest = Regex("sha256:[a-fA-F0-9]{64}")
internal fun ReleaseInfo.hasUpdateDigest(): Boolean = digest?.matches(updateDigest) == true

internal suspend fun verifyUpdateFile(file: File, release: ReleaseInfo): Boolean {
    if (!file.isFile || file.length() <= 0 || (release.sizeBytes > 0 && file.length() != release.sizeBytes) || !release.hasUpdateDigest()) return false
    val sha = MessageDigest.getInstance("SHA-256")
    file.inputStream().use { input ->
        val bytes = ByteArray(64 * 1024)
        while (true) {
            coroutineContext.ensureActive()
            val read = input.read(bytes)
            if (read < 0) break
            sha.update(bytes, 0, read)
        }
    }
    return sha.digest().joinToString("") { "%02x".format(it) }.equals(release.digest?.substringAfter(':'), ignoreCase = true)
}

internal suspend fun downloadVerifiedUpdate(
    release: ReleaseInfo,
    dest: File,
    onProgress: (bytes: Long, total: Long, speed: Long) -> Unit,
) {
    require(release.hasUpdateDigest()) { "正式发布缺少安装包校验信息" }
    if (verifyUpdateFile(dest, release)) {
        onProgress(dest.length(), dest.length(), 0)
        return
    }
    dest.parentFile?.mkdirs()
    // 按官方摘要隔离断点。同名资产重新上传时不会复用旧内容。
    val part = updatePart(dest, release)
    if (verifyUpdateFile(part, release)) {
        Files.move(part.toPath(), dest.toPath(), REPLACE_EXISTING)
        onProgress(dest.length(), dest.length(), 0)
        return
    }
    if (release.sizeBytes > 0 && part.length() >= release.sizeBytes) part.delete()
    var lastFailure: Exception? = null
    for (url in rankedUpdateSources(release.url)) {
        coroutineContext.ensureActive()
        val source = URI(url).host
        try {
            updateLog("下载源 $source")
            transferUpdate(url, part, release.sizeBytes, onProgress)
            if (!verifyUpdateFile(part, release)) {
                check(part.delete()) { "无法清理校验失败的更新包" }
                // 官方源可能接上了镜像留下的损坏片段，再从零尝试一次。
                if (url == release.url) {
                    transferUpdate(url, part, release.sizeBytes, onProgress)
                    if (verifyUpdateFile(part, release)) {
                        Files.move(part.toPath(), dest.toPath(), REPLACE_EXISTING)
                        updateLog("官方源重新下载并通过校验 ${release.tag}")
                        return
                    }
                    part.delete()
                }
                error("安装包校验失败")
            }
            Files.move(part.toPath(), dest.toPath(), REPLACE_EXISTING)
            updateLog("安装包校验通过 ${release.tag}")
            return
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            lastFailure = e
            updateLog("下载源 $source 失败（${e.javaClass.simpleName}），尝试后续来源")
        }
    }
    throw IllegalStateException("所有更新下载源均失败", lastFailure)
}

internal fun updatePart(dest: File, release: ReleaseInfo): File =
    File(dest.parentFile, "${dest.name}.${release.digest?.substringAfter(':')?.take(16)}.part")

internal suspend fun transferUpdate(url: String, part: File, expected: Long, progress: (Long, Long, Long) -> Unit) {
    val offset = part.length()
    val connection = updateConnection(url, UPDATE_CONNECT_TIMEOUT_MS, UPDATE_READ_TIMEOUT_MS)
    try {
        if (offset > 0) connection.setRequestProperty("Range", "bytes=$offset-")
        val code = connection.responseCode
        val append = code == 206 && offset > 0
        check(code == 200 || append) { "下载响应 HTTP $code" }
        val start = if (append) offset else 0L
        if (append) {
            val range = Regex("bytes ([0-9]+)-([0-9]+)/([0-9]+)").matchEntire(connection.getHeaderField("Content-Range").orEmpty())
            check(range != null && range.groupValues[1].toLong() == offset &&
                (expected <= 0 || range.groupValues[3].toLong() == expected)) { "无效的续传范围" }
        }
        val total = if (expected > 0) expected else connection.contentLengthLong.takeIf { it >= 0 }?.plus(start) ?: -1
        var bytes = start
        val began = System.nanoTime()
        connection.inputStream.use { input ->
            FileOutputStream(part, append).use { output ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    coroutineContext.ensureActive()
                    val count = input.read(buffer)
                    if (count < 0) break
                    bytes += count
                    check(total <= 0 || bytes <= total) { "下载大小超出发布信息" }
                    output.write(buffer, 0, count)
                    val elapsed = (System.nanoTime() - began) / 1_000_000
                    progress(bytes, total, if (elapsed >= 250) (bytes - start) * 1000 / elapsed else 0)
                }
            }
        }
        check(bytes > 0 && (total <= 0 || bytes == total)) { "下载未完成" }
    } finally { connection.disconnect() }
}
