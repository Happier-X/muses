package com.muses.player.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.put

import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.media.scanner.DownloadAudioQuality

/** 音源脚本的档位只是请求参数，完成提示必须以实际音频头为准。 */
internal fun downloadQualityReport(
    selected: LxQuality,
    format: String,
    actual: DownloadAudioQuality?,
): DownloadQualityReport = hostResult(HostApi.audioReport(selected.key, format, payload(actual)))
