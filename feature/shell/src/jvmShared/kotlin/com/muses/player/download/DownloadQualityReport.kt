package com.muses.player.download

import com.muses.player.core.scrape.payload
import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.put

import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.media.scanner.DownloadAudioQuality

@kotlinx.serialization.Serializable
internal data class DownloadQualityReport(val label: String, val warning: String?)

/** 音源脚本的档位只是请求参数，完成提示必须以实际音频头为准。 */
internal fun downloadQualityReport(
    selected: LxQuality,
    format: String,
    actual: DownloadAudioQuality?,
): DownloadQualityReport = workflow("audio") {
    put("cmd", "report")
    put("selected", selected.name)
    put("label", selected.label)
    put("key", selected.key)
    put("format", format)
    put("actual", payload(actual))
}
