package com.muses.player.core.model
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import kotlinx.serialization.json.*

/** 从音频头判断文件音质，不从文件名推断码率或位深。 */
fun classifyAudioQuality(lossless: Boolean, bitDepth: Int, sampleRate: Int, bitrateKbps: Long): String? =
    hostResult(HostApi.audioClassify(lossless, bitDepth, sampleRate, bitrateKbps))

/** 尚未读取音频头时只展示已知文件格式，不能据此标为高音质。 */
val Song.libraryQualityLabel: String?
    get() = libraryQualityLabel(audioQuality, path)

fun libraryQualityLabel(audioQuality: String?, path: String): String? =
    audioQuality ?: hostResult<String?>(HostApi.audioLabel(path))
