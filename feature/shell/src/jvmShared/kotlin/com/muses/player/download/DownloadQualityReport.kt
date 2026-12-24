package com.muses.player.download
import com.muses.player.core.scrape.HostApi


import com.muses.player.core.lxsdk.LxQuality
import com.muses.player.core.media.scanner.DownloadAudioQuality

/** 音源脚本的档位只是请求参数，完成提示必须以实际音频头为准。 */
internal fun downloadQualityReport(
    selected: LxQuality,
    format: String,
    actual: DownloadAudioQuality?,
): DownloadQualityReport = HostApi.Media.audioReport(key = selected.key, format = format, actual = actual)
