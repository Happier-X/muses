package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import android.content.Context
import android.provider.Settings
import android.widget.Toast
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.MediaSession
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

/** 通知按钮只读取权威歌曲信息，避免把通知歌词当作歌曲标题收藏。 */
@UnstableApi
internal class MediaNotificationActions(
    private val context: Context,
    private val scope: CoroutineScope,
    private val favorites: FavoriteSongsStore,
    private val songs: SongRepository,
    private val settings: SettingsRepository,
) : MediaCallback(scope) {
    private val currentSong = MutableStateFlow<Song?>(null)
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
            combine(ids, OnlineTrackSession.changes) { id, _ -> id to id?.let { OnlineTrackSession.find(it) } }
                .distinctUntilChanged()
                .collectLatest { (id, online) ->
                    currentSong.value = null
                    currentSong.value = id?.let { songs.getSong(it) ?: online }
                }
        }
        scope.launch {
            val library = GoLibrary.changes
            combine(currentSong, favorites.changes, library, settings.desktopLyricsEnabled) { song, _, _, lyrics ->
                val state = song?.let { favoriteDecision(it) }
                val buttons = HostApi.Media.mediaButtons(state = state ?: JsonNull, enabled = lyrics)
                buttons.map(NotificationBindings::button)
            }.collect { session.setMediaButtonPreferences(it) }
        }
    }

    override suspend fun toggle(session: MediaSession, lyrics: Boolean, id: String?): Int {
        fun current() = session.player.currentMediaItem?.mediaId == id
        val enabled = lyrics && settings.desktopLyricsEnabled.first()
        val song = if (lyrics || id == null) null else songs.getSong(id) ?: OnlineTrackSession.find(id)
        val state = song?.takeIf { current() }?.let { favoriteDecision(it) }
        val plan = HostApi.Media.mediaToggle(lyrics, enabled, lyrics && Settings.canDrawOverlays(context), current(), state ?: JsonNull)
        plan.message?.let(::showMessage)
        return plan.applyEffects({ settings.setDesktopLyricsEnabled(it) }) {
            favorites.commitSelection(requireNotNull(song), requireNotNull(state)).getValue("committed").jsonPrimitive.boolean
        }
    }

    override fun failure(error: Exception) {
        android.util.Log.w("MediaNotificationActions", HostNotice.NotificationAction.text, error)
        showMessage(HostNotice.Retry.text)
    }

    private fun showMessage(message: String) = Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
}
