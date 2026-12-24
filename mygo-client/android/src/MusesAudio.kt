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

}

@UnstableApi
private class MyGoAudioOutput(config: OutputConfig) : PcmOutput(config) {
    private val channels = config.channelMask.countOneBits()
    private val listeners = mutableSetOf<AudioOutput.Listener>()
    private var reportedAdvance = false
    private val scratch by lazy { ByteBuffer.allocateDirect(stagingSize) }

    override val handle = MusesPcm.open(config.sampleRate, channels).also { id ->
        if (id == 0L) throw AudioOutputProvider.InitializationException()
    }

    override fun write(buffer: ByteBuffer, encodedAccessUnitCount: Int, presentationTimeUs: Long): Boolean {
        if (!buffer.hasRemaining()) return true
        val offset = buffer.position()
        val written = if (buffer.isDirect) {
            MusesPcm.write(handle, buffer, offset, buffer.remaining())
        } else {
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

    override fun flushed() { reportedAdvance = false }

    override fun released() {
        listeners.toList().forEach { it.onReleased() }
        listeners.clear()
    }

    override fun getPositionUs(): Long {
        val position = MusesPcm.positionUs(handle)
        if (position > 0 && !reportedAdvance) {
            reportedAdvance = true
            listeners.toList().forEach { it.onPositionAdvancing(System.currentTimeMillis() - position / 1000) }
        }
        return position
    }

    override fun addListener(listener: AudioOutput.Listener) { listeners.add(listener) }
    override fun removeListener(listener: AudioOutput.Listener) { listeners.remove(listener) }
}
