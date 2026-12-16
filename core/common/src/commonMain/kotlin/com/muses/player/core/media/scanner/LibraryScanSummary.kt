package com.muses.player.core.media.scanner

import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.CancellationException

suspend fun scanLibrarySources(
    sources: List<Source>,
    scanLocal: suspend (String) -> String,
    scanWebDav: suspend (String) -> String,
): String {
    val results = sources.filter { it.type != SourceType.ONLINE }.map { source ->
        try {
            if (source.type == SourceType.LOCAL) scanLocal(source.id) else scanWebDav(source.id)
        } catch (failure: CancellationException) {
            throw failure
        } catch (failure: Exception) {
            "${source.name} · 扫描失败：${failure.message ?: "请检查音源"}"
        }
    }
    return results.joinToString("\n").ifEmpty { "暂无可扫描的音源" }
}
