package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderPlayerPort() string {
	var w strings.Builder
	w.WriteString(`
@UnstableApi
abstract class PlayerPort {
    protected var controller: MediaController? = null
    private val format = Json { explicitNulls = false }
    private val queue = MutableStateFlow<List<String>>(emptyList())
    val queueSongIds = queue.asStateFlow()
    protected fun syncQueue(player: Player) {
        queue.value = player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)
            .map { player.getMediaItemAt(it).mediaId }
    }
`)
	for _, p := range contract.PlayerReadings {
		fmt.Fprintf(&w, "    val %s get() = %s\n", p.Name, p.Expr)
	}
	for _, p := range []struct{ k, t, v string }{{"currentSongId", "String?", "null"}, {"currentMeta", "DisplayMetadata?", "null"}, {"duration", "Long", "0L"}} {
		fmt.Fprintf(&w, "    var %s: %s = %s\n        protected set\n", p.k, p.t, p.v)
	}
	w.WriteString(`    fun clearPlaybackError() { PlaybackNative.error = null }
    fun resetRecovery() = PlaybackNative.reset()
    fun setShuffleEnabled(enabled: Boolean) { controller?.shuffleModeEnabled = enabled }
    fun currentPosition() = controller?.currentPosition ?: 0L

    fun snapshot(notice: String, revision: Long): String {
        val row = currentMeta
        val song = currentSongId?.let { PlayerTrack(it, row?.title, row?.artist, row?.album) }
        return format.encodeToString(PlayerState.serializer(), PlayerState(currentSongId, song, notice, revision,
            queue.value, shuffleEnabled, repeatMode.wire, isPlaying, isBuffering, currentPosition(), duration, playbackError))
    }

    fun planAction(method: String, args: JsonObject): PlayerAction {
        val player = controller
        val command = method.removePrefix("/player/")
        val indexed = command == "queue-play" || command == "queue-remove" || command == "retry"
        val needsOrder = indexed || command == "previous" || command == "next"
        val needsQueue = indexed || command == "queue-add" || command == "queue-clear"
        val order = if (needsOrder && player != null) player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled) else emptyList()
        return HostApi.Media.playerAction(method = method, current = currentSongId, duration = duration,
            queue = if (needsQueue) queue.value else emptyList(), args = args, playing = player?.isPlaying, idle = player?.playbackState == Player.STATE_IDLE,
            position = player?.currentMediaItemIndex, order = order)
    }

    fun applyAction(plan: PlayerAction) {
        val player = controller ?: return
        for (effect in plan.effects) when (effect.op) {
            "reset" -> { resetRecovery(); clearPlaybackError() }
            "clearError" -> clearPlaybackError()
`)
	for _, e := range contract.PlayerEffects {
		call := e.Method + "(" + e.Arg + ")"
		if name, ok := strings.CutPrefix(e.Method, "="); ok {
			call = name + " = " + e.Arg
		}
		fmt.Fprintf(&w, "            %q -> player.%s\n", e.Operation, call)
	}
	w.WriteString(`            else -> error("无法执行播放操作")
        }
    }
    protected abstract fun syncMetadata(player: Player, raw: MediaMetadata = player.mediaMetadata)
    protected val playerListener = object : Player.Listener {
`)
	for _, e := range []struct{ event, params, extra string }{{"MediaItemTransition", "mediaItem: MediaItem?, reason: Int", ""}, {"MediaMetadataChanged", "mediaMetadata: MediaMetadata", ", mediaMetadata"}} {
		fmt.Fprintf(&w, "        override fun on%s(%s) { controller?.let { syncMetadata(it%s) } }\n", e.event, e.params, e.extra)
	}
	return w.String() + `        override fun onEvents(player: Player, events: Player.Events) {
            val plan = MediaEvents(events, false)
            if (plan.queue) syncQueue(player)
            if (plan.duration) duration = player.duration.coerceAtLeast(0L)
        }
    }
}
`
}
