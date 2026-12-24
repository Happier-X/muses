package com.muses.player.core.media.playback

import kotlinx.serialization.json.*
import android.content.Context
import android.os.Bundle
import android.provider.Settings
import android.widget.Toast
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.CommandButton
import androidx.media3.session.MediaSession
import androidx.media3.session.SessionCommand
import androidx.media3.session.SessionResult
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.media.R
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** 通知按钮只读取权威歌曲信息，避免把通知歌词当作歌曲标题收藏。 */
@UnstableApi
internal class MediaNotificationActions(
    private val context: Context,
    private val scope: CoroutineScope,
    private val favorites: FavoriteSongsStore,
    private val songs: SongRepository,
    private val settings: SettingsRepository,
    private val database: com.muses.player.core.data.db.MusesDatabase,
) : MediaSession.Callback {
    private val toggleMutex = Mutex()
    private val currentSong = MutableStateFlow<Song?>(null)
    private val likeCommand = SessionCommand(ACTION_LIKE, Bundle.EMPTY)
    private val lyricsCommand = SessionCommand(ACTION_LYRICS, Bundle.EMPTY)

    override fun onConnectAsync(session: MediaSession, controller: MediaSession.ControllerInfo): ListenableFuture<MediaSession.ConnectionResult> =
        Futures.immediateFuture(
            MediaSession.ConnectionResult.AcceptedResultBuilder(session, controller)
                .setAvailableSessionCommands(MediaSession.ConnectionResult.DEFAULT_SESSION_COMMANDS.buildUpon()
                    .add(likeCommand).add(lyricsCommand).build())
                .build(),
        )

    private suspend fun favoriteDecision(song: Song) = withContext(Dispatchers.IO) {
        val path = context.getDatabasePath("muses.db").absolutePath.encodeToByteArray()
        val snapshot = favorites.selectionData(listOf(song)).toString().encodeToByteArray()
        val reply = PlaybackNative.notificationFavorite(path, snapshot)
        if (reply.isEmpty()) null else Json.parseToJsonElement(reply.decodeToString()).jsonObject
    }

    fun bind(session: MediaSession) {
        val ids = MutableStateFlow(session.player.currentMediaItem?.mediaId)
        session.player.addListener(object : Player.Listener {
            override fun onEvents(player: Player, events: Player.Events) {
                ids.value = player.currentMediaItem?.mediaId
            }
        })
        scope.launch {
            combine(ids, OnlineTrackSession.snapshot) { id, online -> id to online[id] }
                .distinctUntilChanged()
                .collectLatest { (id, online) ->
                    currentSong.value = null
                    currentSong.value = id?.let { songs.getSong(it) ?: online }
                }
        }
        scope.launch {
            val library = database.invalidationTracker.createFlow("songs")
            combine(currentSong, favorites.changes, library, settings.desktopLyricsEnabled) { song, _, _, lyrics ->
                val state = song?.let { favoriteDecision(it) }
                val buttons = mediaPlan<JsonArray>("buttons") {
                    put("state", state ?: JsonNull)
                    put("enabled", lyrics)
                }
                buttons.mapIndexed { index, item ->
                    val row = item.jsonObject
                    val selected = row.getValue("selected").jsonPrimitive.boolean
                    val icon = if (index == 0) {
                        if (selected) R.drawable.ic_notification_liked else R.drawable.ic_notification_like
                    } else if (selected) R.drawable.ic_notification_lyrics_on else R.drawable.ic_notification_lyrics
                    CommandButton.Builder(CommandButton.ICON_UNDEFINED)
                        .setCustomIconResId(icon)
                        .setDisplayName(row.getValue("label").jsonPrimitive.content)
                        .setEnabled(row.getValue("enabled").jsonPrimitive.boolean)
                        .setSessionCommand(if (index == 0) likeCommand else lyricsCommand)
                        .setSlots(CommandButton.SLOT_OVERFLOW).build()
                }
            }.collect { session.setMediaButtonPreferences(it) }
        }
    }

    override fun onCustomCommand(
        session: MediaSession,
        controller: MediaSession.ControllerInfo,
        customCommand: SessionCommand,
        args: Bundle,
    ): ListenableFuture<SessionResult> {
        if (customCommand.customAction != ACTION_LIKE && customCommand.customAction != ACTION_LYRICS) {
            return Futures.immediateFuture(SessionResult(SessionResult.RESULT_ERROR_NOT_SUPPORTED))
        }
        val songId = session.player.currentMediaItem?.mediaId
        val result = SettableFuture.create<SessionResult>()
        scope.launch {
            try {
                val code = toggleMutex.withLock {
                    val lyrics = customCommand.customAction == ACTION_LYRICS
                    val enabled = lyrics && settings.desktopLyricsEnabled.first()
                    val song = if (lyrics) null else songId?.let { songs.getSong(it) ?: OnlineTrackSession.find(it) }
                    val state = song?.takeIf { session.player.currentMediaItem?.mediaId == songId }?.let { favoriteDecision(it) }
                    val plan = mediaPlan<JsonObject>("toggle") {
                        put("lyrics", lyrics)
                        put("enabled", enabled)
                        put("permission", lyrics && Settings.canDrawOverlays(context))
                        put("same", session.player.currentMediaItem?.mediaId == songId)
                        put("state", state ?: JsonNull)
                    }
                    plan["message"]?.let { showMessage(it.jsonPrimitive.content) }
                    when (plan.getValue("cmd").jsonPrimitive.content) {
                        "permission" -> SessionResult.RESULT_ERROR_PERMISSION_DENIED
                        "lyrics" -> {
                            settings.setDesktopLyricsEnabled(plan.getValue("value").jsonPrimitive.boolean)
                            SessionResult.RESULT_SUCCESS
                        }
                        "fixed" -> SessionResult.RESULT_SUCCESS
                        "commit" -> {
                            val saved = favorites.commitSelection(requireNotNull(song), requireNotNull(state))
                            if (saved.getValue("committed").jsonPrimitive.boolean) SessionResult.RESULT_SUCCESS
                            else SessionResult.RESULT_ERROR_INVALID_STATE
                        }
                        else -> SessionResult.RESULT_ERROR_INVALID_STATE
                    }
                }
                result.set(SessionResult(code))
            } catch (e: CancellationException) {
                result.cancel(false)
                throw e
            } catch (e: Exception) {
                android.util.Log.w("MediaNotificationActions", "通知操作失败", e)
                showMessage("操作失败，请重试")
                result.set(SessionResult(SessionResult.RESULT_ERROR_UNKNOWN))
            }
        }
        return result
    }

    private fun showMessage(message: String) = Toast.makeText(context, message, Toast.LENGTH_SHORT).show()

    companion object {
        const val ACTION_LIKE = "com.muses.player.TOGGLE_LIKE"
        const val ACTION_LYRICS = "com.muses.player.TOGGLE_DESKTOP_LYRICS"
    }
}
