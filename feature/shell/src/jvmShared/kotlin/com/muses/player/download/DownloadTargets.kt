package com.muses.player.download

import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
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
