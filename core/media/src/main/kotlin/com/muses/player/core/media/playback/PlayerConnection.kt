@file:Suppress("UnsafeOptInUsageError")

package com.muses.player.core.media.playback

import android.content.ComponentName
import android.content.Context
import android.net.Uri
import kotlinx.serialization.json.*
import com.muses.player.core.scrape.workflowRaw
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.Player
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import com.google.common.util.concurrent.ListenableFuture
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.media.scanner.CoverCacheWriter
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.webdav.WebDavAudioCache
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

data class PlaybackMeta(val title: String?, val artist: String?, val album: String?, val coverUri: String?)

/** 连接系统播放服务，向 MyGo 提供 Media3 状态。 */
class PlayerConnection(
    private val context: Context,
    private val webDavCache: WebDavAudioCache,
    /** 播放失败/解析失败日志（R2 埋点，与 PlaybackService 同源） */
    private val errorLogStore: ErrorLogStore,
) {
    val playbackError: String? get() = PlaybackNative.error
    fun clearPlaybackError() { PlaybackNative.error = null }
    fun resetRecovery() = PlaybackNative.reset()

    private var controllerFuture: ListenableFuture<MediaController>? = null
    private var controller: MediaController? = null
    private val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())

    var currentSongId: String? = null
        private set
    var currentMeta: PlaybackMeta? = null
        private set
    var duration = 0L
        private set
    val isPlaying get() = controller?.isPlaying == true
    val isBuffering get() = controller?.playbackState == Player.STATE_BUFFERING
    val shuffleEnabled get() = controller?.shuffleModeEnabled == true
    val repeatMode get() = if (controller?.repeatMode == Player.REPEAT_MODE_ONE) RepeatMode.ONE else RepeatMode.ALL

    private val _queueSongIds = MutableStateFlow<List<String>>(emptyList())
    val queueSongIds: StateFlow<List<String>> = _queueSongIds.asStateFlow()

    private val playerListener = object : Player.Listener {
        override fun onMediaItemTransition(mediaItem: MediaItem?, reason: Int) {
            controller?.let { syncMetadata(it) }
        }

        override fun onMediaMetadataChanged(mediaMetadata: androidx.media3.common.MediaMetadata) {
            controller?.let { syncMetadata(it, mediaMetadata) }
        }

        override fun onEvents(player: Player, events: Player.Events) {
            if (events.contains(Player.EVENT_TIMELINE_CHANGED) ||
                events.contains(Player.EVENT_SHUFFLE_MODE_ENABLED_CHANGED)
            ) {
                syncQueue(player)
            }
            // 同步 duration：ExoPlayer 对 WebDAV/Range 流播在缓冲足够后才会给出时长
            // （通知栏有总时长 = 服务端已算出；app 进程必须实时同步，否则沉浸页恒 --:--）
            if (events.contains(Player.EVENT_TIMELINE_CHANGED) ||
                events.contains(Player.EVENT_MEDIA_ITEM_TRANSITION)
            ) {
                duration = if (player.duration > 0) player.duration else 0L
            }
        }

    }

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
            errorLogStore.log(ErrorLogStore.Level.WARN, "Playback", "播放连接未建立，返回前台时将重新连接")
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
        applyPlayback(songId, songs)
    }

    private fun applyPlayback(songId: String, songs: List<com.muses.player.core.model.Song>) {
        val player = controller ?: return
        // 在线曲目不入库：登记会话级临时表，供 songLookup 回退（enqueue/队列恢复按 id 查库的场景）。
        // **必须在 setMediaItems 之前同步登记**：登记表基于 StateFlow，写入即时可见；
        // 若放在异步 scope 里，播放页可能先观察到当前曲、后收到登记，从而漏掉封面/歌词。
        if (songs.any { it.sourceType == SourceType.ONLINE }) {
            OnlineTrackSession.remember(songs)
        }
        val mediaItems = songs.map(::toMediaItem)
        val index = queueStart(songs, songId).first
        if (index < 0) return

        player.setMediaItems(mediaItems, index, C.TIME_UNSET)
        // 使用控制器本地的待播队列同步展示，无需等待服务进程完成音源解析。
        currentSongId = songId
        currentMeta = PlaybackMeta(
            songs[index].title, songs[index].artist, songs[index].album, songs[index].coverUri,
        )
        duration = songs[index].durationMs
        player.prepare()
        player.playWhenReady = true
    }

    /**
     * 追加到队列末尾，不打断当前播放（曲库「添加到播放队列」）。
     * 队列原本为空时退化为从追加的第一首开始播。
     */
    fun addToQueue(songs: List<com.muses.player.core.model.Song>) {
        if (songs.isEmpty()) return
        val player = controller ?: return
        if (songs.any { it.sourceType == SourceType.ONLINE }) OnlineTrackSession.remember(songs)
        val queued = (0 until player.mediaItemCount).map { player.getMediaItemAt(it).mediaId }.toSet()
        val additions = queueChanges("append", songs.map { it.id }, queued).map(songs::get)
        if (additions.isEmpty()) return
        val items = additions.map(::toMediaItem)
        if (player.mediaItemCount == 0) {
            player.setMediaItems(items, 0, C.TIME_UNSET)
            player.prepare()
            player.playWhenReady = true
        } else {
            player.addMediaItems(items)
        }
    }

    /** Song → MediaItem（[applyPlayback] 与 [addToQueue] 共用同一份元数据口径） */
    private fun toMediaItem(song: com.muses.player.core.model.Song): MediaItem {
        val local = if (song.sourceType == SourceType.WEBDAV) webDavCache.getCachedFile(song.path) else null
        return if (local == null) song.mediaItem() else song.mediaItem(Uri.fromFile(local))
    }

    fun playPause() {
        val player = controller ?: return
        if (player.isPlaying) player.pause() else player.play()
    }

    fun seekTo(positionMs: Long) {
        controller?.seekTo(positionMs)
    }

    /** 选中并播放队列中第 index 项 */
    fun playAtIndex(index: Int) {
        val player = controller ?: return
        val mediaIndex = player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)
            .getOrNull(index) ?: return
        resetRecovery()
        clearPlaybackError()
        player.seekTo(mediaIndex, 0)
        if (player.playbackState == Player.STATE_IDLE) player.prepare()
        player.playWhenReady = true
    }

    /** 移除队列中第 index 项 */
    fun removeQueueItemAt(index: Int) {
        val player = controller ?: return
        val mediaIndex = player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)
            .getOrNull(index) ?: return
        player.removeMediaItem(mediaIndex)
    }

    /** 清空队列 */
    fun clearQueueItems() {
        resetRecovery()
        clearPlaybackError()
        controller?.clearMediaItems()
    }

    /** 从队列中移除指定 songIds 的条目（删源时清理播放队列与底部栏残留；U20 收编端口面） */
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

    fun skipToNext() = skip(1)
    fun skipToPrevious() = skip(-1)

    private fun skip(delta: Int) {
        val player = controller ?: return
        resetRecovery()
        clearPlaybackError()
        if (player.mediaItemCount <= 1) return player.seekTo(0)
        val order = player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)
        val target = workflowRaw("sessionPlan") {
            put("cmd", "skip")
            put("index", player.currentMediaItemIndex)
            put("delta", delta)
            putJsonArray("order") { order.forEach { add(it) } }
        }.toInt()
        if (target != C.INDEX_UNSET) player.seekTo(target, 0)
    }

    fun setRepeatMode(mode: RepeatMode) {
        controller?.repeatMode = when (mode) {
            RepeatMode.ONE -> Player.REPEAT_MODE_ONE
            RepeatMode.ALL -> Player.REPEAT_MODE_ALL
        }
    }

    fun setShuffleEnabled(enabled: Boolean) {
        controller?.shuffleModeEnabled = enabled
    }

    private fun syncQueue(player: Player) {
        _queueSongIds.value = player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)
            .map { player.getMediaItemAt(it).mediaId }
    }

    private fun syncMetadata(player: Player, raw: androidx.media3.common.MediaMetadata = player.mediaMetadata) {
        var meta = raw
        if (meta.artworkData != null && meta.artworkUri == null) {
            meta.artworkData?.takeIf { it.isNotEmpty() }?.let { bytes ->
                val cacheKey = player.currentMediaItem?.mediaId ?: meta.title?.toString() ?: "cover"
                CoverCacheWriter.write(context, cacheKey, bytes)?.let { uri ->
                    meta = meta.buildUpon().setArtworkUri(Uri.parse(uri)).build()
                }
            }
        }
        currentSongId = player.currentMediaItem?.mediaId
        currentMeta = PlaybackMeta(
            title = meta.title?.toString()?.trim()?.takeIf { it.isNotEmpty() },
            artist = meta.artist?.toString()?.trim()?.takeIf { it.isNotEmpty() },
            album = meta.albumTitle?.toString()?.trim()?.takeIf { it.isNotEmpty() },
            coverUri = meta.artworkUri?.toString(),
        )
    }

    private fun syncState(player: MediaController) {
        syncMetadata(player)
        syncQueue(player)
        duration = if (player.duration > 0) player.duration else 0L
    }

    /**
     * 位置更新轮询（UI 层调用，约 500ms 一次）。
     * ExoPlayer 的 Player.Listener 不实时推送 position，
     * UI 需主动读取以驱动进度条。
     */
    fun currentPosition(): Long = controller?.currentPosition ?: 0L
}
