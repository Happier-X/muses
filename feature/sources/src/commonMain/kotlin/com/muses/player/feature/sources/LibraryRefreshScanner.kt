package com.muses.player.feature.sources

import com.muses.player.core.data.repository.ScanMergeResult
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.media.scanner.ScanProgress
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlin.uuid.ExperimentalUuidApi
import kotlin.uuid.Uuid

/** 音源页扫描和曲库刷新共用串行入口，避免扫描器进度与入库互相覆盖。 */
class LibraryRefreshScanner(
    private val sources: SourceRepository,
    private val songs: SongRepository,
    private val port: LibraryScanPort,
) {
    private val mutex = Mutex()
    private val activeLocalSource = MutableStateFlow<String?>(null)

    suspend fun localProgress(id: String): ScanProgress =
        if (activeLocalSource.value == id) port.progressFor(SourceType.LOCAL).first().takeUnless { it.finished } ?: ScanProgress()
        else ScanProgress()

    suspend fun listSources(): List<Source> = sources.observeSources().first()

    suspend fun editLocalFolder(id: String, name: String, path: String?): String = mutex.withLock {
        val source = localSource(id)
        val title = name.trim()
        require(title.isNotEmpty() && title.length <= 80) { "音源名称应为 1 至 80 个字符" }
        val directory = path?.let(::normalizeLocalPath)
        if (directory != null) {
            requireIndependentFolder(directory, listSources().filter { it.type == SourceType.LOCAL && it.id != id })
        }
        sources.upsert(source.copy(name = title, path = directory ?: source.path, updatedAt = platformNowMs()))
        if (directory != null && directory != source.path) "已更新音源目录，请扫描以刷新曲库" else "已更新音源名称"
    }

    suspend fun scanLocalFolder(id: String): String = scanLocalFolderResult(id).first

    suspend fun scanLocalFolderResult(id: String): Pair<String, ScanMergeResult> = mutex.withLock {
        val source = localSource(id)
        activeLocalSource.value = id
        try {
            val result = songs.replaceSourceSongs(source.id, port.scan(source, readTags = false))
            localReport(source, result) to result
        } finally {
            activeLocalSource.value = null
        }
    }

    private suspend fun localSource(id: String): Source = requireNotNull(sources.getSource(id)?.takeIf { it.type == SourceType.LOCAL }) {
        "找不到本地音源，请刷新列表"
    }

    suspend fun scan(source: Source, readTags: Boolean): ScanMergeResult = mutex.withLock {
        songs.replaceSourceSongs(source.id, port.scan(source, readTags))
    }

    @OptIn(ExperimentalUuidApi::class)
    suspend fun importLocalFolder(path: String): String = mutex.withLock {
        val directory = normalizeLocalPath(path)
        check(port.supports(SourceType.LOCAL)) { "此设备暂不支持本地扫描" }
        val targets = sources.observeSources().first().filter { it.type == SourceType.LOCAL }
        val existing = targets.firstOrNull { it.path?.trimEnd('/') == directory }
        if (existing == null) requireIndependentFolder(directory, targets)
        val source = existing ?: run {
            val now = platformNowMs()
            Source(Uuid.random().toString(), directory.substringAfterLast('/'), SourceType.LOCAL,
                path = directory, createdAt = now, updatedAt = now)
        }
        val tracks = port.scan(source, readTags = existing == null)
        if (existing == null) sources.upsert(source)
        val result = songs.replaceSourceSongs(source.id, tracks)
        localReport(source, result)
    }

    private fun normalizeLocalPath(path: String): String = path.trimEnd('/').also { directory ->
        require(directory.startsWith('/') && directory.length > 1) { "音乐目录无效" }
    }

    private fun requireIndependentFolder(directory: String, targets: List<Source>) {
        require(targets.none { source ->
            val other = source.path?.trimEnd('/')?.takeIf { it.isNotEmpty() } ?: return@none false
            directory == other || directory.startsWith("$other/") || other.startsWith("$directory/")
        }) { "该目录与已添加的音乐文件夹重叠，请重新选择" }
    }

    private fun localReport(source: Source, result: ScanMergeResult): String = when {
        result.skipped -> "${source.name} · 扫描结果异常，已保留原有歌曲"
        result.scanned == 0 -> "${source.name} · 未发现支持的音频文件"
        else -> "${source.name} · 找到 ${result.scanned} 首，新增 ${result.added} 首"
    }

    suspend fun refresh(): String = refreshSources { it.type != SourceType.ONLINE }

    suspend fun refreshLocal(): String = refreshSources { it.type == SourceType.LOCAL }

    private suspend fun refreshSources(include: (Source) -> Boolean): String = mutex.withLock {
        var added = 0
        val warnings = mutableListOf<String>()
        val targets = sources.observeSources().first().filter(include)
        for (source in targets) {
            if (!port.supports(source.type)) {
                warnings += "${source.name}：暂不支持扫描"
                continue
            }
            try {
                // 下拉只发现文件，避免重复解析整库标签；新歌沿用播放时补充标签的链路。
                val result = songs.replaceSourceSongs(source.id, port.scan(source, readTags = false))
                added += result.added
                if (result.skipped) warnings += "${source.name}：扫描结果异常，已保留原有歌曲"
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                warnings += "${source.name}：扫描失败（${e.message ?: "请检查音源"}）"
            }
        }
        val result = if (targets.isEmpty()) "暂无可扫描的音源" else "刷新完成，新增 $added 首歌曲"
        if (warnings.isEmpty()) result else "$result；${warnings.joinToString("；")}"
    }
}
