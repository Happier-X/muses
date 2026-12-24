@file:Suppress("UnsafeOptInUsageError")

package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.HostNotice
import android.content.ComponentName
import android.content.Context
import android.net.Uri
import kotlinx.serialization.json.*
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.Player
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import com.google.common.util.concurrent.ListenableFuture
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.webdav.WebDavAudioCache

typealias PlaybackMeta = com.muses.player.core.scrape.DisplayMetadata

/** 连接系统播放服务，向 MyGo 提供 Media3 状态。 */
class PlayerConnection(
    private val context: Context,
    private val webDavCache: WebDavAudioCache,
    /** 播放失败/解析失败日志（R2 埋点，与 PlaybackService 同源） */
    private val errorLogStore: ErrorLogStore,
) : PlayerPort() {
    private var controllerFuture: ListenableFuture<MediaController>? = null
    private val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())

    fun connect() {
        if (android.os.Looper.myLooper() != mainHandler.looper) {
            mainHandler.post { connect() }
            return
        }
        controller?.takeIf { it.isConnected }?.let { syncState(it); return }
        if (controllerFuture?.isDone == false) return
        val previous = controllerFuture
        controllerFuture = null
        controller?.removeListener(playerListener)
        controller = null
        previous?.let { MediaController.releaseFuture(it) }
        val sessionToken = SessionToken(
            context,
            ComponentName(context, PlaybackService::class.java),
        )
        val future = MediaController.Builder(context, sessionToken).buildAsync()
        controllerFuture = future
        // MediaController 所有方法必须在主线程调用：Future 回调也需投递主线程，
        // 否则 syncState 里的 isPlaying 等直接抛 IllegalStateException（MuMu 实测崩溃）
        future.addListener(
            { connectOnMainThread(future) },
            java.util.concurrent.Executor { mainHandler.post(it) },
        )
    }

    private fun connectOnMainThread(future: ListenableFuture<MediaController>) {
        if (controllerFuture !== future) return // 丢弃旧连接的迟到回调。
        val connected = runCatching { future.get() }.getOrNull()
        if (connected == null || !connected.isConnected) {
            controllerFuture = null
            MediaController.releaseFuture(future)
            errorLogStore.log(ErrorLogStore.Level.WARN, "Playback", HostNotice.PlaybackConnection.text)
            return
        }
        controller = connected.also { player ->
            player.addListener(playerListener)
            syncState(player)
        }
    }

    /** 从歌曲列表中选择 songId 开始播放（WebDAV 直接 HTTP 流播，标签由 ExoPlayer 解析回退显示） */
    fun play(songId: String, songs: List<com.muses.player.core.model.Song>) {
        // 用户主动切歌：重置恢复链与错误状态（controller.ts 语义）
        resetRecovery()
        clearPlaybackError()
        submitQueue(songs, songId)
    }

    fun addToQueue(songs: List<com.muses.player.core.model.Song>) = submitQueue(songs, null)

    private fun submitQueue(songs: List<com.muses.player.core.model.Song>, id: String?) {
        val player = controller ?: return
        val queued = if (id == null) List(player.mediaItemCount) { player.getMediaItemAt(it).mediaId } else emptyList()
        val plan = HostApi.Library.playSelection(items = songs.map { it.id }, types = songs.map { it.sourceType }, id = id, known = queued)
        // Media3 回调可能同步触发查库，在线曲目必须先登记。
        if (plan.online) OnlineTrackSession.remember(songs)
        when (plan.action) {
            "append" -> return player.addMediaItems(plan.additions.map { toMediaItem(songs[it]) })
            "initialize" -> player.setMediaItems(plan.additions.map { toMediaItem(songs[it]) }, 0, C.TIME_UNSET)
            "replace" -> {
                val current = songs[plan.index]
                player.setMediaItems(songs.map(::toMediaItem), plan.index, C.TIME_UNSET)
                currentSongId = id
                currentMeta = PlaybackMeta(current.title, current.artist, current.album, current.coverUri)
                duration = current.durationMs
            }
            else -> return
        }
        player.prepare()
        player.playWhenReady = true
    }

    /** Song → MediaItem（[applyPlayback] 与 [addToQueue] 共用同一份元数据口径） */
    private fun toMediaItem(song: com.muses.player.core.model.Song): MediaItem {
        val local = if (song.sourceType == SourceType.WEBDAV) webDavCache.getCachedFile(song.path) else null
        return if (local == null) song.mediaItem() else song.mediaItem(Uri.fromFile(local))
    }

    fun removeFromQueue(songIds: Set<String>) {
        if (songIds.isEmpty()) return
        val player = controller ?: return
        // 需要在主线程操作 ExoPlayer（Media3 主线程铁律），此处由主线程调用方保证或 post
        if (android.os.Looper.myLooper() != android.os.Looper.getMainLooper()) {
            mainHandler.post { removeFromQueue(songIds) }
            return
        }
        // 倒序删除避免索引错位
        val queued = List(player.mediaItemCount) { player.getMediaItemAt(it).mediaId }
        queueChanges("remove", queued, songIds).forEach(player::removeMediaItem)
        if (player.mediaItemCount == 0) {
            player.stop()
            player.clearMediaItems()
        }
    }

    override fun syncMetadata(player: Player, raw: androidx.media3.common.MediaMetadata) {
        var meta = raw
        if (meta.artworkData != null && meta.artworkUri == null) {
            meta.artworkData?.takeIf { it.isNotEmpty() }?.let { bytes ->
                val cacheKey = player.currentMediaItem?.mediaId ?: meta.title?.toString() ?: "cover"
                PlaybackNative.cacheCover(cacheKey.encodeToByteArray(), bytes, false).decodeToString().takeIf { it.isNotEmpty() }?.let { uri ->
                    meta = meta.buildUpon().setArtworkUri(Uri.parse(uri)).build()
                }
            }
        }
        currentSongId = player.currentMediaItem?.mediaId
        currentMeta = HostApi.Library.displayMetadata(title = meta.title?.toString(), artist = meta.artist?.toString(),
            album = meta.albumTitle?.toString(), cover = meta.artworkUri?.toString())
    }

    private fun syncState(player: MediaController) {
        syncMetadata(player)
        syncQueue(player)
        duration = if (player.duration > 0) player.duration else 0L
    }
}
