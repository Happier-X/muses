package com.muses.player.core.data.tag

import android.content.Context
import android.net.Uri
import okhttp3.OkHttpClient
import okhttp3.Request
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPortTags
import java.io.File
import java.io.FileOutputStream
import com.muses.player.core.media.scanner.PlaybackLazyScan.FileTags

/**
 * 音频标签读取器
 *
 * 支持从本地文件和 WebDAV 读取音频标签（标题、歌手、专辑、封面、歌词等）。
 * 对于 WebDAV 文件，使用 Range 请求只下载头部数据，减少网络开销。
 */
class AudioTagReader constructor(
    private val context: Context,
    private val okHttpClient: OkHttpClient,
) {
    private val cacheDir: File by lazy {
        File(context.cacheDir, "audio_tags").also { it.mkdirs() }
    }

    private val tagCache = mutableMapOf<String, TagPortTags>()
    private val tagRevisions = mutableMapOf<String, String>()

    /**
     * 读取音频标签
     *
     * @param source 音频文件路径或 URL
     * @return 解析出的标签信息，失败返回 null
     */
    private fun readTags(source: String): TagPortTags? {
        return try {
            val file = resolveFile(source)
            val revision = "${file.lastModified()}:${file.length()}"
            if (tagRevisions[source] == revision) tagCache[source]?.let { return it }
            val tags = JaudiotaggerTagPort.readTags(file) ?: return null
            tagCache[source] = tags
            tagRevisions[source] = revision
            tags
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            null
        }
    }

    /**
     * 解析文件路径，支持 WebDAV / content:// / file:// / 绝对路径四态。
     * - http(s) → Range 下载到缓存（WebDAV）
     * - content:// → ContentResolver 拷贝到缓存（本地懒补充，Song.path 为 content URI）
     * - file:// → Uri 解析取 path
     * - 其它 → 视为文件绝对路径直接 File
     */
    private fun resolveFile(source: String): File {
        return when {
            source.startsWith("http://") || source.startsWith("https://") -> downloadFile(source)
            source.startsWith("content://") -> copyContentUriToCache(source)
            source.startsWith("file://") -> {
                val path = Uri.parse(source).path ?: source.removePrefix("file://")
                File(path)
            }
            else -> File(source)
        }
    }

    /**
     * 将 content:// URI 经 ContentResolver 拷贝到本地缓存文件，供 jaudiotagger 解析。
     * 缓存命中复用（播放切歌不再重复拷贝）；失败抛异常由外层转 null（懒扫描静默重试）。
     */
    private fun copyContentUriToCache(uriString: String): File {
        val hash = uriString.hashCode().toString(16)
        val rawSuffix = uriString.substringAfterLast('/').substringAfterLast(':').take(30)
        val safeSuffix = rawSuffix.replace(Regex("[^A-Za-z0-9._-]"), "_").ifEmpty { "audio" }
        val uri = Uri.parse(uriString)
        val extension = runCatching {
            context.contentResolver.query(uri, arrayOf(android.provider.MediaStore.Audio.Media.DISPLAY_NAME),
                null, null, null)?.use { cursor ->
                if (cursor.moveToFirst()) cursor.getString(0)?.substringAfterLast('.', "") else null
            }
        }.getOrNull()?.takeIf { it.matches(Regex("[A-Za-z0-9]{1,8}")) } ?: "tmp"
        // jaudiotagger 按扩展名选择解析器；.tmp 会导致 FLAC/M4A 等格式无法读取。
        val target = File(cacheDir, "content_${hash}_${safeSuffix}.$extension")
        val revision = runCatching {
            context.contentResolver.query(uri, arrayOf(android.provider.MediaStore.Audio.Media.DATE_MODIFIED,
                android.provider.MediaStore.Audio.Media.SIZE, android.provider.MediaStore.Audio.Media.DATA), null, null, null)?.use {
                if (it.moveToFirst()) {
                    val physical = it.getString(2)?.let(::File)
                    if (physical?.isFile == true) "${physical.lastModified()}:${physical.length()}"
                    else "${it.getLong(0)}:${it.getLong(1)}"
                } else null
            }
        }.getOrNull()
        val revisionFile = File(cacheDir, "${target.name}.revision")
        if (revision != null && target.exists() && target.length() > 0 &&
            revisionFile.exists() && revisionFile.readText() == revision) return target
        context.contentResolver.openInputStream(uri)?.use { input ->
            FileOutputStream(target).use { output ->
                input.copyTo(output)
            }
        } ?: throw java.io.FileNotFoundException("无法打开 content URI: $uriString")
        revisionFile.writeText(revision.orEmpty())
        return target
    }

    /**
     * 下载 WebDAV 文件（支持 Range 请求，带认证）
     *
     * 策略：先 Range 头部 HEAD_SIZE 字节；
     * 若文件是 ID3v2，则按标签头声明的标签大小补齐（内嵌大封面可让标签达到数百 KB，
     * 固定上限会截断标签导致 jaudiotagger 整段解析失败——0321 - space x 封面 531KB 案例）；
     * 补齐仍失败或非 ID3 文件保持头部，交给解析器容错。
     * 不支持 Range 或认证失败时回退全量下载。
     */
    private fun downloadFile(url: String): File {
        val cacheFile = getCacheFile(url)
        val revisionFile = File(cacheFile.parentFile, "${cacheFile.name}.revision")
        // 每次播放只探测文件版本；服务器不提供版本时重新读取标签头部。
        val revision = okHttpClient.newCall(Request.Builder().url(url).head().build()).execute().use {
            if (!it.isSuccessful) null else it.header("ETag")?.takeIf(String::isNotBlank)
                ?: it.header("Last-Modified")?.takeIf(String::isNotBlank)?.let { modified ->
                    "$modified:${it.header("Content-Length").orEmpty()}"
                }
        }
        if (revision == null || !revisionFile.exists() || revisionFile.readText() != revision) {
            tagCache.remove(url)
            tagRevisions.remove(url)
            cacheFile.delete()
        }

        // 缓存文件存在且有效，直接返回；ID3v2 缓存若短于标签声明大小（旧版 256KB 截断）删除重下
        if (cacheFile.exists() && cacheFile.length() > 0) {
            val declared = readId3v2TagSize(cacheFile)
            if (declared <= 0 || cacheFile.length() >= ID3V2_HEADER_SIZE + declared) {
                return cacheFile
            }
            cacheFile.delete()
        }

        // 尝试 Range 请求下载头部（带认证）
        val rangeOk = try {
            downloadRange(url, cacheFile, 0, HEAD_SIZE)
            true
        } catch (_: Exception) {
            false
        }
        if (!rangeOk) {
            // Range 失败：全量下载
            cacheFile.delete()
            downloadFullFile(url, cacheFile)
            revisionFile.writeText(revision.orEmpty())
            return cacheFile
        }

        // 按 ID3v2 头声明的标签大小补齐（synchsafe），上限 MAX_HEAD 防恶意声明
        val declared = readId3v2TagSize(cacheFile)
        if (declared > 0) {
            val needed = ID3V2_HEADER_SIZE + declared
            if (cacheFile.length() < needed && needed <= MAX_HEAD) {
                cacheFile.delete()
                downloadRange(url, cacheFile, 0, needed - 1)
            }
        }
        revisionFile.writeText(revision.orEmpty())
        return cacheFile
    }

    /** 读取 ID3v2 标签头声明的标签总大小（synchsafe 32-bit）；非 ID3 文件返回 0 */
    private fun readId3v2TagSize(file: File): Long {
        return try {
            java.io.RandomAccessFile(file, "r").use { raf ->
                val head = ByteArray(ID3V2_HEADER_SIZE.toInt())
                if (raf.read(head) < ID3V2_HEADER_SIZE) return 0L
                if (head[0] != 'I'.code.toByte() || head[1] != 'D'.code.toByte() || head[2] != '3'.code.toByte()) {
                    return 0L
                }
                ((head[6].toLong() and 0x7F) shl 21) or
                    ((head[7].toLong() and 0x7F) shl 14) or
                    ((head[8].toLong() and 0x7F) shl 7) or
                    (head[9].toLong() and 0x7F)
            }
        } catch (_: Exception) {
            0L
        }
    }

    /**
     * Range 请求下载部分文件（认证由 OkHttpClient 拦截器自动注入）
     */
    private fun downloadRange(url: String, target: File, start: Long, end: Long) {
        val request = Request.Builder()
            .url(url)
            .header("Range", "bytes=$start-$end")
            .build()

        val response = okHttpClient.newCall(request).execute()
        response.use { resp ->
            if (resp.isSuccessful) {
                resp.body.byteStream().use { input ->
                    FileOutputStream(target).use { output ->
                        input.copyTo(output)
                    }
                }
            } else {
                throw Exception("Range 请求失败: ${resp.code}")
            }
        }
    }

    /**
     * 下载完整文件（认证由 OkHttpClient 拦截器自动注入）
     */
    private fun downloadFullFile(url: String, target: File) {
        val request = Request.Builder().url(url).build()

        val response = okHttpClient.newCall(request).execute()
        response.use { resp ->
            if (!resp.isSuccessful) {
                throw Exception("下载失败: ${resp.code}")
            }

            resp.body.byteStream().use { input ->
                FileOutputStream(target).use { output ->
                    input.copyTo(output)
                }
            }
        }
    }

    /**
     * 获取缓存文件
     */
    private fun getCacheFile(url: String): File {
        val hash = url.hashCode().toString(16)
        val safeName = url.substringAfterLast("/").take(50)
        return File(cacheDir, "audio_${hash}_${safeName}")
    }

    /**
     * 失效指定音频源的缓存（刮削写文件成功后调用）。
     * 清除内存 tagCache 与磁盘头部缓存，确保后续 readTags 重新下载/解析新文件内容。
     */
    fun invalidate(source: String) {
        tagCache.remove(source)
        tagRevisions.remove(source)
        try {
            when {
                source.startsWith("http://") || source.startsWith("https://") -> {
                    val file = getCacheFile(source)
                    file.takeIf { it.exists() }?.delete()
                    File(file.parentFile, "${file.name}.revision").delete()
                }
                source.startsWith("content://") -> {
                    val hash = source.hashCode().toString(16)
                    cacheDir.listFiles()?.forEach { file ->
                        if (file.name.startsWith("content_${hash}_")) {
                            file.delete()
                        }
                    }
                }
                // file:// 与绝对路径无下载缓存，仅清内存即可
            }
        } catch (_: Exception) {
            // 缓存清理失败不影响主流程
        }
    }

    /**
     * 读取标签并返回可用于更新 SongEntity 的数据
     *
     * @param path 音频文件路径或 URL
     * @param songId 歌曲 ID，用于生成封面文件名
     * @return FileTags，包含可更新的字段
     */
    fun readTagForUpdate(path: String, songId: String): FileTags? {
        val tags = readTags(path) ?: return null
        val title = tags.title?.takeIf { it.isNotBlank() } ?: if (path.startsWith("content://")) {
            runCatching {
                context.contentResolver.query(Uri.parse(path), arrayOf(android.provider.MediaStore.Audio.Media.DISPLAY_NAME),
                    null, null, null)?.use { if (it.moveToFirst()) it.getString(0)?.substringBeforeLast('.') else null }
            }.getOrNull()
        } else null
        
        // 提取封面到本地文件
        val coverPath = tags.cover?.let { coverBytes ->
            try {
                val coverFile = File(cacheDir, "cover_${songId}.jpg")
                FileOutputStream(coverFile).use { it.write(coverBytes) }
                coverFile.absolutePath
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                null
            }
        }
        
        return FileTags(
            title = title,
            artist = tags.artist,
            album = tags.album,
            lyrics = tags.lyrics,
            coverUri = coverPath,
            durationMs = tags.durationMs,
            audioQuality = tags.audioQuality,
        )
    }

    companion object {
        // ID3v2 头固定 10 字节（含 synchsafe 大小声明）
        private const val ID3V2_HEADER_SIZE = 10L
        // 首次探测头部大小（64KB，ID3v2 文本帧基本都在此范围内）
        private const val HEAD_SIZE = 64 * 1024L
        // 按标签声明补齐的上限（4MB）：内嵌大封面可达数百 KB~数 MB；超限防恶意声明拖垮
        private const val MAX_HEAD = 4 * 1024 * 1024L
    }
}
