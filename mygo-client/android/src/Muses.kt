package dev.mygo

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import com.muses.player.core.data.dao.SongDao
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.model.Song
import com.muses.player.core.playback.PlaybackPort
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import org.koin.core.component.KoinComponent
import org.koin.core.component.inject

// 不将外部 Intent 的调试参数传给 MyGo 宿主。
class MusesLauncher : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        startActivity(Intent(this, MyGoActivity::class.java))
        finish()
    }
}

internal fun registerPlugins() {
    PluginHost.register("muses", MusesPlugin())
}

private class MusesPlugin : MyGoPlugin, KoinComponent {
    private val dao: SongDao by inject()
    private val player: PlaybackPort by inject()
    private var songs = emptyList<Song>()

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val host = PluginHost.activity as? MyGoActivity
            ?: return reply.failure(PluginFailure("Inactive", "界面未就绪"))
        host.lifecycleScope.launch {
            try {
                if (method == "/player/state" &&
                    !host.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                    return@launch reply.failure(PluginFailure("Inactive", "等待返回前台"))
                }
                player.connect()
                if (method == "/library/songs") {
                    val (queue, result) = withContext(Dispatchers.IO) {
                        val list = dao.getAll().map { it.toDomain() }
                        val rows = JSONArray()
                        for (song in list) {
                            rows.put(JSONObject().put("id", song.id).put("title", song.title)
                                .put("artist", song.artist).put("album", song.album)
                                .put("durationMs", song.durationMs))
                        }
                        list to JSONObject().put("songs", rows)
                    }
                    songs = queue
                    withContext(Dispatchers.Default) { reply.success(result) }
                    return@launch
                }
                when (method) {
                    "/player/play" -> {
                        val id = args.getString("songId")
                        require(songs.any { it.id == id }) { "歌曲已移除，请刷新" }
                        player.play(id, songs)
                        check(player.currentSongId.value == id) { "正在连接播放服务，请重试" }
                    }
                    "/player/toggle" -> player.playPause()
                    "/player/previous" -> player.skipToPrevious()
                    "/player/next" -> player.skipToNext()
                    "/player/state" -> Unit
                    else -> error("未知操作")
                }
                val id = player.currentSongId.value
                val meta = player.currentMeta.value
                val track = id?.let {
                    JSONObject().put("id", it).put("title", meta?.title).put("artist", meta?.artist)
                }
                reply.success(JSONObject().put("songId", id).put("song", track)
                    .put("isPlaying", player.isPlaying.value)
                    .put("positionMs", player.currentPosition()).put("durationMs", player.duration.value)
                    .put("playbackError", player.playbackError.value))
            } catch (e: Exception) {
                reply.failure(PluginFailure("Muses", e.message ?: "请求失败"))
            }
        }
    }
}
