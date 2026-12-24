package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderOutput() string {
	var w strings.Builder
	w.WriteString(`package dev.mygo

import android.media.AudioDeviceInfo
import androidx.media3.common.*
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioOutput
import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatConfig
import androidx.media3.exoplayer.audio.AudioOutputProvider.OutputConfig

@UnstableApi
internal fun pcmConfig(config: FormatConfig): FormatConfig = config.buildUpon()
`)
	for _, feature := range contract.DisabledOutputFeatures {
		fmt.Fprintf(&w, "    .setEnable%s(false)\n", feature)
	}
	w.WriteString(`    .build()

@UnstableApi
internal abstract class PcmOutput(private val config: OutputConfig) : AudioOutput {
    protected abstract val handle: Long
    protected abstract fun flushed()
    protected abstract fun released()
`)
	for _, op := range contract.OutputActions {
		fmt.Fprintf(&w, "    override fun %s() { MusesPcm.control(handle, MusesPcm.%s)", op.Method, op.Name)
		switch op.ID {
		case contract.PCMFlush:
			w.WriteString("; flushed()")
		case contract.PCMRelease:
			w.WriteString("; released()")
		}
		w.WriteString(" }\n")
	}
	for _, method := range contract.UnsupportedControls {
		fmt.Fprintf(&w, "    override fun %s(%s) = Unit\n", method.Name, method.Args)
	}
	fmt.Fprintf(&w, `    override fun getBufferSizeInFrames() = config.sampleRate * %dL / %d
    override fun getSampleRate() = config.sampleRate
    override fun setVolume(volume: Float) = MusesPcm.volume(handle, volume)
    override fun isOffloadedPlayback() = false
    override fun getAudioSessionId() = C.AUDIO_SESSION_ID_UNSET
    override fun getPlaybackParameters(): PlaybackParameters = PlaybackParameters.DEFAULT
    override fun isStalled() = false
    protected val stagingSize = %d
    protected val frameBytes = config.channelMask.countOneBits() * %d
}
`, contract.PCMBufferDivisor+1, contract.PCMBufferDivisor, contract.PCMStaging, contract.PCMBytes)
	return w.String()
}
