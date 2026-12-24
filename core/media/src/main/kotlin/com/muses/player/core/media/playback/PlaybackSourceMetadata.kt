package com.muses.player.core.media.playback

import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.HostApi

import android.os.Bundle
import android.net.Uri
import androidx.media3.common.MediaMetadata
import com.muses.player.core.model.Song
import kotlinx.serialization.json.*
import androidx.media3.common.MediaItem
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackRef

/** 请求元数据随媒体会话传递，且不会被通知歌词的展示元数据替换清掉。 */
internal object PlaybackSourceMetadata {
    private const val SOURCE_TYPE = "muses.playback.sourceType"

    fun requestMetadata(sourceType: SourceType): MediaItem.RequestMetadata =
        MediaItem.RequestMetadata.Builder()
            .setExtras(Bundle().apply { putString(SOURCE_TYPE, sourceType.name) })
            .build()

    fun sourceType(item: MediaItem?): SourceType? {
        val name = item?.requestMetadata?.extras?.getString(SOURCE_TYPE)
        SourceType.entries.firstOrNull { it.name == name }?.let { return it }
        // 兼容没有音源元数据的旧队列；普通 HTTP 地址不能据此认定为 WebDAV。
        val uri = item?.localConfiguration?.uri?.toString() ?: return null
        return if (parseOnlineTrack(uri) != null) SourceType.ONLINE else null
    }
}

internal fun Song.mediaItem(uri: Uri = Uri.parse(path)): MediaItem {
    val metadata = MediaMetadata.Builder().setTitle(title).setArtist(artist)
    if (sourceType == SourceType.ONLINE) {
        coverUri?.takeIf { it.startsWith("http", ignoreCase = true) }?.let { metadata.setArtworkUri(Uri.parse(it)) }
    }
    return MediaItem.Builder().setMediaId(id).setUri(uri)
        .setRequestMetadata(PlaybackSourceMetadata.requestMetadata(sourceType))
        .setMediaMetadata(metadata.build()).build()
}

internal fun queueStart(songs: List<Song>, id: String?, position: Long? = null): Pair<Int, Long> {
    val result = Json.parseToJsonElement(HostApi.startQueue(JsonArray(songs.map { JsonPrimitive(it.id) }), id, position != null, position)).jsonObject
    return result.getValue("index").jsonPrimitive.int to result.getValue("position").jsonPrimitive.long
}

internal fun queueChanges(cmd: String, items: List<String>, known: Collection<String>): List<Int> =
    Json.decodeFromString(HostApi.queueChanges(cmd, JsonArray(items.map(::JsonPrimitive)), JsonArray(known.map(::JsonPrimitive))))
