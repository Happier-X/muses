package com.muses.player.core.model.download
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import kotlinx.serialization.json.*

import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import kotlinx.serialization.Serializable

@Serializable
data class DownloadTrack(
    val id: String, val sourceId: String, val reference: String, val title: String,
    val artist: String? = null, val album: String? = null, val durationMs: Long = 0,
    val coverUri: String? = null, val lyrics: String? = null,
) {
    fun toSong() = Song(id, sourceId, reference, title, artist, album, durationMs,
        durationMs / 1000, coverUri, lyrics, sourceType = SourceType.ONLINE)
    companion object {
        fun from(song: Song) = DownloadTrack(song.id, song.sourceId, song.path, song.title,
            song.artist, song.album, song.durationMs, song.coverUri, song.lyrics)
    }
}

@Serializable
enum class DownloadTargetKind { DEVICE, LOCAL, WEBDAV }

@Serializable
data class DownloadTarget(
    val kind: DownloadTargetKind = DownloadTargetKind.DEVICE,
    val sourceId: String? = null,
    val directory: String = "",
    val label: String = "设备下载目录",
)

@Serializable
enum class DownloadStatus {
    WAITING, PREPARING, DOWNLOADING, METADATA, SAVING, UPLOADING, PENDING_UPLOAD, PAUSED, FAILED, COMPLETED;
    val active: Boolean get() = this in listOf(PREPARING, DOWNLOADING, METADATA, SAVING, UPLOADING)
}

@Serializable
data class DownloadTask(
    val id: String,
    val track: DownloadTrack,
    val quality: String = "320k",
    val target: DownloadTarget? = null,
    val status: DownloadStatus = DownloadStatus.WAITING,
    val downloadedBytes: Long = 0,
    val totalBytes: Long? = null,
    val transferredBytes: Long = 0,
    val transferTotalBytes: Long? = null,
    val requestedQuality: String? = null,
    /** 从下载文件音频头核验的结果，不使用脚本请求档位代替。 */
    val actualQualityLabel: String? = null,
    val qualityWarning: String? = null,
    val error: String? = null,
    val warnings: List<String> = emptyList(),
    val savedLocation: String? = null,
    val resumeValidator: String? = null,
    val failureStage: DownloadStatus? = null,
    val skippedExisting: Boolean = false,
    val transferMessage: String? = null,
    val localAudioPath: String? = null,
    val localAudioHash: String? = null,
    val localLyrics: String? = null,
)

fun downloadBaseName(track: DownloadTrack): String = hostResult(HostApi.destinationName(title = track.title, artist = track.artist))
