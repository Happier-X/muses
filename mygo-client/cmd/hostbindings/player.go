package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderPlayer() string {
	var w strings.Builder
	builder := func(name string) {
		for _, p := range contract.PlaybackBuilders {
			if p.Target == name {
				fmt.Fprintf(&w, "\n        .set%s(%s)", p.Method, p.Value)
			}
		}
		if name == "cache" {
			w.WriteString("\n")
		} else {
			w.WriteString("\n        .build()\n")
		}
	}
	w.WriteString(`package com.muses.player.core.media.playback

import android.content.Context
import androidx.media3.common.*
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.cache.CacheDataSource
import androidx.media3.datasource.cache.SimpleCache
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.DefaultAudioSink
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.extractor.DefaultExtractorsFactory
import androidx.media3.extractor.mp3.Mp3Extractor
import androidx.media3.session.*
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.scrape.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.*
import com.google.common.collect.ImmutableList
import com.muses.player.core.data.repository.SettingsRepository
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.distinctUntilChanged

@UnstableApi
internal object PlayerBindings {
    val attributes = AudioAttributes.Builder()`)
	builder("attributes")
	fmt.Fprintf(&w, "    const val checkpoint = %dL\n    const val snapshotDelay = %dL\n", contract.ListeningCheckpointMs, contract.SnapshotDelayMs)
	w.WriteString(`    fun create(context: Context, cache: SimpleCache, network: DataSource.Factory, output: PlaybackAudioOutput): ExoPlayer {
        val upstream = CacheDataSource.Factory()`)
	builder("cache")
	w.WriteString(`        val extractors = DefaultExtractorsFactory().setMp3ExtractorFlags(Mp3Extractor.FLAG_ENABLE_CONSTANT_BITRATE_SEEKING)
        val source = DefaultMediaSourceFactory(DefaultDataSource.Factory(context, upstream), extractors)
        // 只缩短本地文件的预读窗口，播放启动、卡顿恢复和流媒体沿用 Media3 默认值。
        val loadControl = DefaultLoadControl.Builder()
            .setBufferDurationsMsForLocalPlayback(
                DefaultLoadControl.DEFAULT_MIN_BUFFER_FOR_LOCAL_PLAYBACK_MS,
                10_000,
                DefaultLoadControl.DEFAULT_BUFFER_FOR_PLAYBACK_FOR_LOCAL_PLAYBACK_MS,
                DefaultLoadControl.DEFAULT_BUFFER_FOR_PLAYBACK_AFTER_REBUFFER_FOR_LOCAL_PLAYBACK_MS,
            ).build()
        val provider = output.createAudioOutput(context)
        val renderers = object : DefaultRenderersFactory(context) {
            override fun buildAudioSink(context: Context, enableFloatOutput: Boolean, enableAudioOutputPlaybackParams: Boolean) =
                DefaultAudioSink.Builder(context).setAudioOutputProvider(provider).build()
        }
        return ExoPlayer.Builder(context, renderers)`)
	builder("player")
	w.WriteString(`    }

    fun notifications(context: Context, decorate: (android.app.Notification) -> Unit): MediaNotification.Provider {
        val base = object : DefaultMediaNotificationProvider(context) {
            override fun getMediaButtons(session: MediaSession, playerCommands: Player.Commands,
                mediaButtonPreferences: ImmutableList<CommandButton>, showPauseButton: Boolean): ImmutableList<CommandButton> =
                ImmutableList.copyOf(super.getMediaButtons(session, playerCommands, mediaButtonPreferences, showPauseButton)
                    .sortedBy(NotificationBindings::order))
`)
	for _, v := range contract.NotificationText {
		fmt.Fprintf(&w, "            override fun getNotificationContent%s(mediaMetadata: MediaMetadata): CharSequence = mediaMetadata.%s ?: \"\"\n", v.Field, v.Source)
	}
	w.WriteString(`        }
        base.setSmallIcon(android.R.drawable.ic_media_play)
        return object : MediaNotification.Provider by base {
            override fun createNotification(session: MediaSession, customLayout: ImmutableList<CommandButton>,
                actionFactory: MediaNotification.ActionFactory, callback: MediaNotification.Provider.Callback): MediaNotification =
                base.createNotification(session, customLayout, actionFactory, callback).also { decorate(it.notification) }
        }
    }
}

@UnstableApi
internal class LyricControls(context: Context, player: Player, scope: CoroutineScope, settings: SettingsRepository) {
    val overlay = DesktopLyricsOverlay(context,
        onPrevious = { player.seekToPreviousMediaItem() },
        onPlayPause = { if (player.isPlaying) player.pause() else player.play() },
        onNext = { player.seekToNextMediaItem() },
`)
	for _, a := range contract.OverlayCommands {
		fmt.Fprintf(&w, "        on%s = { scope.launch { settings.set%s(%s) } },\n", a.Command, a.Key, a.Value)
	}
	w.WriteString("    )\n")
	for _, p := range contract.OverlayPreferences {
		if p.Field == "enabled" {
			fmt.Fprintf(&w, "    private val active = MutableStateFlow(%s)\n", p.Default)
			w.WriteString("    val enabled get() = active.value\n    suspend fun awaitEnabled() = active.first { it }\n")
			continue
		}
		fmt.Fprintf(&w, "    var %s = %s\n        private set\n", p.Field, p.Default)
	}
	w.WriteString("    init {\n")
	for _, p := range contract.OverlayPreferences {
		update := ""
		target := p.Field
		switch p.Field {
		case "size", "color":
			update = "overlay.setStyle(size.toInt(), color)"
		case "enabled":
			target = "active.value"
			update = "if (!enabled) overlay.hide()"
		case "locked":
			update = "overlay.setLocked(locked)"
		}
		fmt.Fprintf(&w, "        scope.launch { settings.%s.distinctUntilChanged().collect {\n            %s = it\n", p.Key, target)
		if update != "" {
			fmt.Fprintf(&w, "            %s\n", update)
		}
		w.WriteString("        } }\n")
	}
	return w.String() + "    }\n}\n" + renderPlayerPort()
}
