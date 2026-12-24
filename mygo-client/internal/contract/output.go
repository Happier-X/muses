package contract

// 安卓输出接口只接受解码后的 16 位 PCM。控制码同时供 JNI 和 Media3 适配器使用。
const (
	PCMPlay = iota
	PCMPause
	PCMDrain
	PCMRelease
	PCMFlush
)
const PCMBytes = 2
const PCMBufferDivisor = 5
const PCMStaging = 16384

var OutputActions = []struct {
	Name   string
	ID     int
	Method string
}{
	{"PLAY", PCMPlay, "play"}, {"PAUSE", PCMPause, "pause"}, {"DRAIN", PCMDrain, "stop"},
	{"RELEASE", PCMRelease, "release"}, {"FLUSH", PCMFlush, "flush"},
}
var DisabledOutputFeatures = []string{"Offload", "Tunneling", "HighResolutionPcmOutput", "PlaybackParameters"}
var UnsupportedControls = []struct{ Name, Args string }{
	{"setPlaybackParameters", "playbackParams: PlaybackParameters"},
	{"setOffloadDelayPadding", "delayInFrames: Int, paddingInFrames: Int"},
	{"setOffloadEndOfStream", ""},
	{"attachAuxEffect", "effectId: Int"},
	{"setAuxEffectSendLevel", "level: Float"},
	{"setPreferredDevice", "preferredDevice: AudioDeviceInfo?"},
}
