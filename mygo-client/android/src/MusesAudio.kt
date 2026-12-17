package dev.mygo

import android.content.Context
import android.content.Intent
import android.media.AudioDeviceInfo
import androidx.media3.common.C
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioOutput
import androidx.media3.exoplayer.audio.AudioOutputProvider
import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatConfig
import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatSupport
import androidx.media3.exoplayer.audio.AudioOutputProvider.OutputConfig
import androidx.media3.exoplayer.audio.AudioTrackAudioOutputProvider
import androidx.media3.exoplayer.audio.ForwardingAudioOutputProvider
import com.muses.player.MusesApplication
import com.muses.player.core.media.playback.PlaybackAudioOutput
import java.nio.ByteBuffer

@UnstableApi
class MusesMyGoApplication : MusesApplication(), PlaybackAudioOutput {
    override fun myGoLaunchIntent(): Intent = Intent(this, MyGoActivity::class.java)

    override fun createAudioOutput(context: Context): AudioOutputProvider {
        HostImpl.startHeadless(this)
        return MyGoAudioOutputProvider(context)
    }

    override fun playbackLaunchIntent(context: Context): Intent = Intent(context, MyGoActivity::class.java)
}

@UnstableApi
private class MyGoAudioOutputProvider(context: Context) : ForwardingAudioOutputProvider(
    AudioTrackAudioOutputProvider.Builder(context).build(),
) {
    override fun getFormatSupport(formatConfig: FormatConfig): FormatSupport {
        if (formatConfig.format.sampleMimeType != MimeTypes.AUDIO_RAW) return FormatSupport.UNSUPPORTED
        return super.getFormatSupport(pcmConfig(formatConfig))
    }

    override fun getOutputConfig(formatConfig: FormatConfig): OutputConfig =
        super.getOutputConfig(pcmConfig(formatConfig))

    override fun getAudioOutput(config: OutputConfig): AudioOutput {
        if (config.encoding != C.ENCODING_PCM_16BIT) {
            throw AudioOutputProvider.InitializationException()
        }
        return MyGoAudioOutput(config)
    }

    private fun pcmConfig(config: FormatConfig): FormatConfig =
        config.buildUpon()
            .setEnableOffload(false)
            .setEnableTunneling(false)
            .setEnableHighResolutionPcmOutput(false)
            .setEnablePlaybackParameters(false)
            .build()
}

@UnstableApi
private class MyGoAudioOutput(private val config: OutputConfig) : AudioOutput {
    private val channels = config.channelMask.countOneBits()
    private val listeners = mutableSetOf<AudioOutput.Listener>()
    private var handle = open()
    private var volume = 1f
    private var playing = false
    private var reportedAdvance = false
    private val scratch by lazy { ByteBuffer.allocateDirect(16_384) }

    private fun open(): Long = MusesPcm.open(config.sampleRate, channels).also { id ->
        if (id == 0L) throw AudioOutputProvider.InitializationException()
    }

    override fun play() {
        playing = true
        MusesPcm.control(handle, MusesPcm.PLAY)
    }

    override fun pause() {
        playing = false
        MusesPcm.control(handle, MusesPcm.PAUSE)
    }

    override fun write(buffer: ByteBuffer, encodedAccessUnitCount: Int, presentationTimeUs: Long): Boolean {
        if (!buffer.hasRemaining()) return true
        val offset = buffer.position()
        val written = if (buffer.isDirect) {
            MusesPcm.write(handle, buffer, offset, buffer.remaining())
        } else {
            val frameBytes = channels * 2
            val count = minOf(scratch.capacity(), buffer.remaining()).let { it - it % frameBytes }
            val view = buffer.duplicate()
            view.limit(offset + count)
            scratch.clear()
            scratch.put(view)
            MusesPcm.write(handle, scratch, 0, count)
        }
        if (written < 0) throw AudioOutput.WriteException(-1, false)
        buffer.position(offset + written)
        return !buffer.hasRemaining()
    }

    override fun flush() {
        MusesPcm.control(handle, MusesPcm.RELEASE)
        handle = open()
        reportedAdvance = false
        MusesPcm.volume(handle, volume)
        if (playing) MusesPcm.control(handle, MusesPcm.PLAY)
    }

    override fun stop() = MusesPcm.control(handle, MusesPcm.DRAIN)

    override fun release() {
        MusesPcm.control(handle, MusesPcm.RELEASE)
        handle = 0
        listeners.toList().forEach { it.onReleased() }
        listeners.clear()
    }

    override fun setVolume(volume: Float) {
        this.volume = volume
        MusesPcm.volume(handle, volume)
    }

    override fun getPositionUs(): Long {
        val position = MusesPcm.positionUs(handle)
        if (position > 0 && !reportedAdvance) {
            reportedAdvance = true
            listeners.toList().forEach { it.onPositionAdvancing(System.currentTimeMillis() - position / 1000) }
        }
        return position
    }

    override fun isOffloadedPlayback() = false
    override fun getAudioSessionId() = C.AUDIO_SESSION_ID_UNSET
    override fun getSampleRate() = config.sampleRate
    override fun getBufferSizeInFrames(): Long = config.sampleRate * 6L / 5
    override fun getPlaybackParameters(): PlaybackParameters = PlaybackParameters.DEFAULT
    override fun isStalled() = false
    override fun addListener(listener: AudioOutput.Listener) { listeners.add(listener) }
    override fun removeListener(listener: AudioOutput.Listener) { listeners.remove(listener) }
    override fun setPlaybackParameters(playbackParams: PlaybackParameters) = Unit
    override fun setOffloadDelayPadding(delayInFrames: Int, paddingInFrames: Int) = Unit
    override fun setOffloadEndOfStream() = Unit
    override fun attachAuxEffect(effectId: Int) = Unit
    override fun setAuxEffectSendLevel(level: Float) = Unit
    override fun setPreferredDevice(preferredDevice: AudioDeviceInfo?) = Unit
}

internal object MusesPcm {
    const val PLAY = 0
    const val PAUSE = 1
    const val DRAIN = 2
    const val RELEASE = 3

    @JvmStatic external fun open(rate: Int, channels: Int): Long
    @JvmStatic external fun write(handle: Long, buffer: ByteBuffer, offset: Int, size: Int): Int
    @JvmStatic external fun positionUs(handle: Long): Long
    @JvmStatic external fun control(handle: Long, action: Int)
    @JvmStatic external fun volume(handle: Long, value: Float)
}
