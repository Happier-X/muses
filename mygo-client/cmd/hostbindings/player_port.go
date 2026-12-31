package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderPlayerPort() string {
	var w strings.Builder
	w.WriteString(`
internal class QueueUpdates {
    // 同一进程重建控制器时不能复用上一份队列的版本。
    private companion object {
        val revisions = java.util.concurrent.atomic.AtomicLong()
    }
    var revision = revisions.incrementAndGet()
        private set
    private val queue = MutableStateFlow<List<String>>(emptyList())
    val ids = queue.asStateFlow()
    fun replace(next: List<String>) {
        if (next != queue.value) {
            revision = revisions.incrementAndGet()
            queue.value = next
        }
    }
    fun since(known: Long) = if (known == revision) emptyList() else queue.value
}

@UnstableApi
abstract class PlayerPort {
    protected var controller: MediaController? = null
    private val format = Json { explicitNulls = false }
    private val queue = QueueUpdates()
    val queueSongIds = queue.ids
    protected fun syncQueue(player: Player) {
        queue.replace(player.currentTimeline.mapPlaybackQueue(player.shuffleModeEnabled) {
            player.getMediaItemAt(it).mediaId
        })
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

    fun snapshot(notice: String, revision: Long, knownQueueRevision: Long): String {
        val row = currentMeta
        val song = currentSongId?.let { PlayerTrack(it, row?.title, row?.artist, row?.album) }
        return format.encodeToString(PlayerState.serializer(), PlayerState(currentSongId, song, notice, revision,
            queue.since(knownQueueRevision), queue.revision,
            shuffleEnabled, repeatMode.wire, isPlaying, isBuffering, currentPosition(), duration, playbackError))
    }

    fun planAction(method: String, args: JsonObject): PlayerAction {
        val player = controller
        val command = method.removePrefix("/player/")
        val indexed = command == "queue-play" || command == "queue-remove" || command == "retry"
        val needsQueue = indexed || command == "queue-add" || command == "queue-clear"
        val order = when {
            player == null -> emptyList()
            indexed -> player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)
            command == "previous" || command == "next" -> player.currentTimeline.skipOrder(
                player.currentMediaItemIndex, player.shuffleModeEnabled)
            else -> emptyList()
        }
        return HostApi.Media.playerAction(method = method, current = currentSongId, duration = duration,
            queue = if (needsQueue) queueSongIds.value else emptyList(), args = args, playing = player?.isPlaying, idle = player?.playbackState == Player.STATE_IDLE,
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
