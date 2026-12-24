package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 系统按钮、连接时声明的能力和回调由同一操作表驱动。
func mediaCallback() string {
	var b strings.Builder
	b.WriteString(`
@androidx.media3.common.util.UnstableApi
internal abstract class MediaCallback(private val jobs: kotlinx.coroutines.CoroutineScope) : MediaSession.Callback {
    private val serial = kotlinx.coroutines.sync.Mutex()
    protected abstract suspend fun toggle(session: MediaSession, lyrics: Boolean, id: String?): Int
    protected abstract fun failure(error: Exception)

    override fun onConnectAsync(session: MediaSession, controller: MediaSession.ControllerInfo):
            com.google.common.util.concurrent.ListenableFuture<MediaSession.ConnectionResult> {
        val commands = MediaSession.ConnectionResult.DEFAULT_SESSION_COMMANDS.buildUpon()
        NotificationBindings.actions.values.forEach { commands.add(it) }
        val accepted = MediaSession.ConnectionResult.AcceptedResultBuilder(session, controller)
            .setAvailableSessionCommands(commands.build()).build()
        return com.google.common.util.concurrent.Futures.immediateFuture(accepted)
    }

    override fun onCustomCommand(session: MediaSession, controller: MediaSession.ControllerInfo,
        customCommand: SessionCommand, args: android.os.Bundle): com.google.common.util.concurrent.ListenableFuture<SessionResult> {
        val lyrics = when (customCommand.customAction) {
`)
	for _, c := range contract.NotificationCommands {
		fmt.Fprintf(&b, "            %q -> %t\n", c.Action, c.Key == "lyrics")
	}
	b.WriteString(`            else -> return com.google.common.util.concurrent.Futures.immediateFuture(SessionResult(SessionResult.RESULT_ERROR_NOT_SUPPORTED))
        }
        val id = session.player.currentMediaItem?.mediaId
        val future = com.google.common.util.concurrent.SettableFuture.create<SessionResult>()
        jobs.launch {
            val status = try {
                serial.withLock { toggle(session, lyrics, id) }
            } catch (cancel: kotlinx.coroutines.CancellationException) {
                throw cancel
            } catch (error: Exception) {
                failure(error)
                SessionResult.RESULT_ERROR_UNKNOWN
            }
            future.set(SessionResult(status))
        }.invokeOnCompletion { if (it != null) future.cancel(false) }
        return future
    }

    protected suspend fun MediaToggle.applyEffects(lyrics: suspend (Boolean) -> Unit, commit: suspend () -> Boolean): Int =
        when (cmd) {
`)
	for _, r := range contract.NotificationResults {
		expr := "SessionResult.RESULT_" + r.Status
		switch r.Command {
		case "lyrics":
			expr += ".also { lyrics(value) }"
		case "commit":
			expr = "if (commit()) " + expr + " else SessionResult.RESULT_ERROR_INVALID_STATE"
		}
		fmt.Fprintf(&b, "            %q -> %s\n", r.Command, expr)
	}
	return b.String() + "            else -> SessionResult.RESULT_ERROR_INVALID_STATE\n        }\n}\n"
}
