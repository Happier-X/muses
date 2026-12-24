package com.muses.player.core.scrape.ports

import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import java.io.File

data class AudioFileSnapshot(val tags: TagPortTags, val coverKnown: Boolean)

/** 标签字段快照，供播放时补全标签和刮削写回共用 */
data class TagPortTags(
    val title: String? = null,
    val artist: String? = null,
    val album: String? = null,
    val lyrics: String? = null,
    val cover: ByteArray? = null,
    val durationMs: Long = 0L,
    val audioQuality: String? = null,
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is TagPortTags) return false
        return title == other.title &&
            artist == other.artist &&
            album == other.album &&
            lyrics == other.lyrics &&
            cover.contentEquals(other.cover) &&
            durationMs == other.durationMs && audioQuality == other.audioQuality
    }

    override fun hashCode(): Int {
        var result = title?.hashCode() ?: 0
        result = 31 * result + (artist?.hashCode() ?: 0)
        result = 31 * result + (album?.hashCode() ?: 0)
        result = 31 * result + (lyrics?.hashCode() ?: 0)
        result = 31 * result + (cover?.contentHashCode() ?: 0)
        result = 31 * result + durationMs.hashCode()
        result = 31 * result + (audioQuality?.hashCode() ?: 0)
        return result
    }
}
