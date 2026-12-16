package com.muses.player.core.media.scanner

import com.muses.player.core.data.db.SongTags
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.decodeWebDavSourcePaths
import com.muses.player.core.webdav.WebDavClient
import com.muses.player.core.webdav.WebDavItem
import java.net.URI
import java.net.URLDecoder
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/**
 * WebDAV 库扫描器（纯发现 + 文件名建库；U25 上收自 :core:media，android/desktop 双端共用）。
 *
 * - 发现阶段：从 `source.url + source.path` 起 BFS 递归 PROPFIND（复用 [WebDavClient.list]），
 *   按扩展名过滤支持的音频格式；进度 total=0、currentFile=正在列的目录（UI 映射「正在查找文件」）；
 * - 建库阶段：零下载，标题=文件名去扩展名、tagsVersion=0（未读标签），快速建库；
 * - 标签读取已移至播放时懒扫描（PlayerConnection：整文件入缓存后 TagReader + sidecar .lrc，
 *   避免扫描期批量网络请求触发网关限流，且用户只对真正会听的歌付出标签成本）；
 * - 只产出 List<Song>，入库（replaceSourceSongs）由调用方完成。
 */
class WebDavLibraryScanner constructor(
    private val webDavClient: WebDavClient,
    private val credentialsRepository: CredentialsRepository,
    private val errorLogStore: ErrorLogStore,
) {

    private val progressInternal = MutableStateFlow(ScanProgress())
    private val scanLock = Mutex()

    /** 扫描进度流；扫描开始时重置 */
    val scanProgress: StateFlow<ScanProgress> = progressInternal.asStateFlow()

    /** 扫描 WebDAV 音源，返回入库用 Song 列表。密码缺失抛 [IllegalStateException]（文案见伴生常量）。 */
    suspend fun scan(source: Source): List<Song> = scanLock.withLock { scanSource(source) }

    private suspend fun scanSource(source: Source): List<Song> = withContext(Dispatchers.IO) {
        progressInternal.value = ScanProgress()
        try {
            // 密码缺失抛 IllegalStateException（文案见伴生常量）；置于 try 内保证失败时进度置终态
            val password = credentialsRepository.getPassword(source.id)
                ?: throw IllegalStateException(PASSWORD_MISSING_MESSAGE)
            val session = webDavClient.newSession()
            source.username?.let { session.authenticate(it, password) }

            // ── 发现阶段：BFS 递归列目录 ──────────────────────
            val baseUrl = requireNotNull(source.url) { "音源缺少服务器地址" }
            val roots = decodeWebDavSourcePaths(source.path)
            if (roots.isEmpty()) throw IllegalStateException("音源没有配置目录")
            val files = roots.flatMap { path ->
                discoverAudioFiles(session, joinUrl(baseUrl, path))
            }.distinctBy(WebDavItem::url)

            // ── 建库阶段：零下载文件名歌 ──────────────────────
            val songs = files.map { filenameSong(source.id, it) }

            progressInternal.value = ScanProgress(current = files.size, total = files.size, finished = true)
            songs
        } catch (e: Exception) {
            // 发现/认证等整体失败：留痕后进度置终态，异常由调用方展示失败态文案
            if (e !is kotlinx.coroutines.CancellationException) {
                errorLogStore.log(
                    ErrorLogStore.Level.ERROR,
                    "WebDavScan",
                    "扫描失败（${source.name}）：${e.message ?: e::class.java.simpleName}",
                    e,
                )
            }
            progressInternal.value = ScanProgress(finished = true)
            throw e
        }
    }

    /** BFS 队列递归列目录，收集音频文件条目 */
    private suspend fun discoverAudioFiles(session: WebDavClient, rootUrl: String): List<WebDavItem> {
        val files = ArrayList<WebDavItem>()
        val root = rootUrl.trimEnd('/')
        val origin = requireNotNull(originOf(root)) { "WebDAV 服务器地址无效" }
        val queue = ArrayDeque<String>().apply { add(root) }
        val visited = mutableSetOf(root)
        // 节流：深目录树逐目录发进度会高频重组，200ms 发一次足够展示"正在查找文件"
        var lastEmitMs = 0L
        while (queue.isNotEmpty()) {
            val directory = queue.removeFirst()
            val nowMs = System.currentTimeMillis()
            if (lastEmitMs == 0L || nowMs - lastEmitMs >= 200 || queue.isEmpty()) {
                progressInternal.value = ScanProgress(currentFile = directory)
                lastEmitMs = nowMs
            }
            for (item in session.list(directory)) {
                val target = item.url.trimEnd('/')
                if (originOf(target) != origin) continue
                val path = target.substringAfter("://").substringAfter('/', "")
                val decoded = runCatching { URLDecoder.decode(path.replace("+", "%2B"), "UTF-8") }.getOrDefault(path)
                if (decoded.split('/').any { it == "." || it == ".." }) continue
                if (item.isDirectory) {
                    if (visited.add(target)) queue.add(target)
                } else if (isSupportedAudio(item.name)) {
                    files.add(item)
                }
            }
        }
        return files
    }

    /** 文件名建歌：标题=displayName 去扩展名，零标签零下载；tagsVersion=0 表示「尚未读过标签」（播放时懒扫描补齐） */
    private fun filenameSong(sourceId: String, item: WebDavItem): Song = Song(
        id = stableSongId(sourceId, item.url),
        sourceId = sourceId,
        path = item.url,
        title = item.name.substringBeforeLast('.'),
        sourceType = SourceType.WEBDAV,
        tagsVersion = FILENAME_TAGS_VERSION,
    )

    /** 同目录同名 .lrc 的完整 URL（供播放懒扫描使用；移植自旧工程 WebDavPlugin.buildSidecarLyricsUrl） */
    fun buildSidecarLyricsUrl(audioUrl: String): String? = runCatching {
        // U25 上收：android.net.Uri → 纯字符串（只改 path 末段扩展名，去 query/fragment；
        // java.net.URI 多参数构造器会对已编码 %XX 先解码再编码，与安卓 Uri.buildUpon().path() 原样语义不一致）
        val noQuery = audioUrl.substringBefore('#').substringBefore('?')
        val slash = noQuery.lastIndexOf('/')
        if (slash < 0) return null
        val last = noQuery.substring(slash + 1)
        if (last.isEmpty()) return null
        noQuery.substring(0, slash + 1) + last.substringBeforeLast('.', last) + ".lrc"
    }.getOrNull()

    private fun joinUrl(baseUrl: String, path: String?): String {
        val base = baseUrl.trim().trimEnd('/')
        val subPath = path?.trim()?.trim('/')?.takeIf { it.isNotEmpty() } ?: return base
        return "$base/$subPath"
    }

    private fun originOf(url: String): String? {
        val schemeEnd = url.indexOf("://")
        if (schemeEnd < 0) return null
        val pathStart = url.indexOf('/', schemeEnd + 3)
        val origin = runCatching { URI(if (pathStart < 0) url else url.substring(0, pathStart)) }.getOrNull()
            ?: return null
        val scheme = origin.scheme?.lowercase() ?: return null
        val host = origin.host?.lowercase() ?: return null
        if (origin.userInfo != null || scheme !in listOf("http", "https")) return null
        val port = if (origin.port >= 0) origin.port else if (scheme == "https") 443 else 80
        return "$scheme://$host:$port"
    }

    companion object {
        const val TAGS_VERSION = SongTags.TAGS_VERSION

        /** 文件名建库的 tagsVersion 占位（< TAGS_VERSION 即待懒扫描） */
        const val FILENAME_TAGS_VERSION = 0

        /** 密码缺失报错文案（对齐 Web src/features/library/scanner.ts） */
        const val PASSWORD_MISSING_MESSAGE = "WebDAV 密码不存在，请重新添加该音源。"

        /** 稳定歌曲 ID：sourceId + 文件路径哈希（U25 上收：原 LocalLibraryScanner.stableSongId，经 CoverCacheWriter.sha256） */
        fun stableSongId(sourceId: String, filePath: String): String =
            sha256("$sourceId|$filePath")

        /** 音频扩展名过滤（U25 上收：原 LocalLibraryScanner.isSupportedAudio，集合冻结） */
        fun isSupportedAudio(pathOrName: String): Boolean {
            val extension = pathOrName.substringAfterLast('.', "").lowercase()
            return extension in SUPPORTED_AUDIO_EXTENSIONS
        }

        private val SUPPORTED_AUDIO_EXTENSIONS = setOf(
            "aac", "aiff", "alac", "ape", "flac", "m4a", "m4b", "mp3", "ogg", "opus", "wav", "wma",
        )

        private fun sha256(value: String): String =
            MessageDigest.getInstance("SHA-256")
                .digest(value.toByteArray(Charsets.UTF_8))
                .joinToString("") { "%02x".format(it) }
    }
}
