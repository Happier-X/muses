package com.muses.player.download

import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.decodeWebDavSourcePaths

/** 可选保存位置：设备下载目录 + 每个本地或 WebDAV 音源。 */
internal fun downloadTargetOptions(sources: List<Source>): List<DownloadTarget> =
    listOf(DownloadTarget()) + sources.flatMap { source ->
        when (source.type) {
            SourceType.LOCAL -> source.path?.takeIf { it.isNotBlank() }
                ?.let { listOf(DownloadTarget(DownloadTargetKind.LOCAL, source.id, it, source.name)) }
                .orEmpty()
            SourceType.WEBDAV -> {
                val directories = decodeWebDavSourcePaths(source.path).ifEmpty { listOf("/") }
                directories.map { directory ->
                    val label = if (directories.size == 1) source.name else "${source.name} · $directory"
                    DownloadTarget(DownloadTargetKind.WEBDAV, source.id, directory, label)
                }
            }
            else -> emptyList()
        }
    }

/** 按当前音源配置重新计算展示名称。 */
internal fun DownloadTarget.displayLabel(sources: List<Source>): String =
    downloadTargetOptions(sources)
        .firstOrNull { it.kind == kind && it.sourceId == sourceId && it.directory == directory }
        ?.label
        ?: label

internal fun qualityLabel(key: String): String = LxQuality.fromKey(key)?.label ?: key

internal fun formatBytes(bytes: Long): String =
    if (bytes < 1024 * 1024) "${bytes / 1024} KB" else "%.1f MB".format(bytes / (1024.0 * 1024))

internal fun statusLabel(status: DownloadStatus): String = when (status) {
    DownloadStatus.PENDING_UPLOAD -> "本地已保存，待上传"
    DownloadStatus.WAITING -> "待下载"
    DownloadStatus.PREPARING -> "准备下载"
    DownloadStatus.DOWNLOADING -> "下载中"
    DownloadStatus.METADATA -> "保存歌曲信息"
    DownloadStatus.SAVING -> "保存中"
    DownloadStatus.UPLOADING -> "上传中"
    DownloadStatus.PAUSED -> "已暂停"
    DownloadStatus.FAILED -> "下载失败"
    DownloadStatus.COMPLETED -> "已完成"
}
