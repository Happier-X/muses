package com.muses.player.core.media.scanner
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.put

import java.io.File
import org.jaudiotagger.audio.AudioFileIO

/** 下载替换只比较实际音频头；未知、不同有损编码或指标交叉升降均不自动替换。 */
@kotlinx.serialization.Serializable
data class DownloadAudioQuality(
    val lossless: Boolean,
    val bitDepth: Int,
    val sampleRate: Int,
    val bitrate: Long,
    val codec: String,
) {
    fun higherThan(other: DownloadAudioQuality): Boolean = hostResult(HostApi.audioHigher(actual = payload(this@DownloadAudioQuality), other = payload(other)))

    companion object {
        /** 完整文件核验，不受远程头部范围和 M4A 尾部元数据位置限制。 */
        fun durationMs(file: File): Long? = try {
            AudioFileIO.read(file).audioHeader.trackLength.toLong().takeIf { it > 0 }?.times(1000)
        } catch (e: Throwable) {
            if (e is kotlinx.coroutines.CancellationException || e is InterruptedException) throw e
            null
        }

        fun read(file: File): DownloadAudioQuality? = try {
            val header = AudioFileIO.read(file).audioHeader
            hostResult<DownloadAudioQuality?>(HostApi.audioMeasure(
                lossless = header.isLossless,
                bitDepth = runCatching { header.bitsPerSample }.getOrDefault(0),
                sampleRate = runCatching { header.sampleRateAsNumber }.getOrDefault(0),
                bitrate = runCatching { header.bitRateAsNumber }.getOrDefault(0L),
                codec = runCatching { header.encodingType }.getOrDefault("")
            ))
        } catch (e: Throwable) {
            if (e is kotlinx.coroutines.CancellationException || e is InterruptedException) throw e
            null
        }
    }
}
