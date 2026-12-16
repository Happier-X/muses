package com.muses.player.core.media.playback

import android.content.Context
import android.content.Intent
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioOutputProvider

/** 由应用变体提供 PCM 输出，媒体会话和播放控制继续由共享服务管理。 */
@UnstableApi
interface PlaybackAudioOutput {
    fun createAudioOutput(context: Context): AudioOutputProvider
    fun playbackLaunchIntent(context: Context): Intent
}
