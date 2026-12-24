package com.muses.player.core.model
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

/** 从音频头判断文件音质，不从文件名推断码率或位深。 */
val Song.libraryQualityLabel: String?
    get() = libraryQualityLabel(audioQuality, path)

fun libraryQualityLabel(audioQuality: String?, path: String): String? =
    audioQuality ?: HostApi.Media.audioLabel(path)
