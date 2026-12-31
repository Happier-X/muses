package contract

// 顺序小于零的按钮在系统播放控件之前，正数在其后。
var NotificationCommands = []struct {
	Key, Action, Off, On string
	Order                int
}{
	{"favorite", "com.muses.player.TOGGLE_LIKE", "like", "liked", -1},
	{"lyrics", "com.muses.player.TOGGLE_DESKTOP_LYRICS", "lyrics", "lyrics_on", 1},
}

// 车机和标准蓝牙元数据必须在同一轮更新，空值表示清除旧曲目的字段。
var SessionFields = []struct{ Name, Key string }{
	{"lyricsRaw", "android.media.metadata.LYRICS"},
	{"ucarTitle", "ucar.media.metadata.UCAR_TITLE"},
	{"ucarArtist", "ucar.media.metadata.UCAR_ARTIST"},
	{"ucarLine", "ucar.media.metadata.LYRICS_LINE"},
}
var LegacySessionPath = []string{"impl", "sessionLegacyStub", "sessionCompat"}

// 同一批事件只触发一次持久化，重复的曲目转场不重复计数。
var PlaybackEvents = []struct {
	Effect string
	Events []string
}{
	{"reset", []string{"MEDIA_ITEM_TRANSITION"}},
	{"save", []string{"PLAY_WHEN_READY_CHANGED", "POSITION_DISCONTINUITY", "TIMELINE_CHANGED", "reset"}},
	{"queue", []string{"TIMELINE_CHANGED", "SHUFFLE_MODE_ENABLED_CHANGED"}},
	{"config", []string{"SHUFFLE_MODE_ENABLED_CHANGED", "REPEAT_MODE_CHANGED"}},
	{"duration", []string{"TIMELINE_CHANGED", "MEDIA_ITEM_TRANSITION"}},
}

// 两种应用变体共用相同的播放器参数。音频焦点由设置流接管，启动阶段不抢占。
var PlaybackBuilders = []struct{ Target, Method, Value string }{
	{"attributes", "Usage", "C.USAGE_MEDIA"}, {"attributes", "ContentType", "C.AUDIO_CONTENT_TYPE_MUSIC"},
	{"cache", "Cache", "cache"}, {"cache", "UpstreamDataSourceFactory", "network"}, {"cache", "Flags", "CacheDataSource.FLAG_IGNORE_CACHE_ON_ERROR"},
	{"player", "AudioAttributes", "attributes, false"}, {"player", "HandleAudioBecomingNoisy", "true"},
	{"player", "MediaSourceFactory", "source"}, {"player", "WakeMode", "C.WAKE_MODE_NETWORK"},
	{"player", "LoadControl", "loadControl"},
}
var OverlayPreferences = []struct{ Key, Field, Default string }{
	{"desktopLyricsEnabled", "enabled", "false"}, {"lyricTranslationEnabled", "translation", "true"},
	{"coverContentColorEnabled", "coverAccentEnabled", "true"},
	{"desktopLyricsLocked", "locked", "false"}, {"desktopLyricsFontSize", "size", "22L"},
	{"desktopLyricsColor", "color", "0L"},
}
var OverlayCommands = []struct{ Command, Key, Value string }{
	{"Close", "DesktopLyricsEnabled", "false"}, {"Lock", "DesktopLyricsLocked", "true"},
	{"Color", "DesktopLyricsColor", "it"}, {"FontSize", "DesktopLyricsFontSize", "it.toLong()"},
}
var NotificationText = []struct{ Field, Source string }{{"Title", "title"}, {"Text", "artist"}}

const SnapshotDelayMs = 500
const ListeningCheckpointMs = 20000

// 播放器指令按平台方法和属性分开生成，业务层只发出效果名。
var PlayerEffects = []struct{ Operation, Method, Arg string }{
	{"play", "play", ""}, {"pause", "pause", ""}, {"clear", "clearMediaItems", ""}, {"restart", "seekTo", "0L"},
	{"select", "seekTo", "effect.index, 0L"}, {"seek", "seekTo", "plan.position"}, {"remove", "removeMediaItem", "effect.index"},
	{"prepare", "prepare", ""}, {"ready", "=playWhenReady", "true"}, {"one", "=repeatMode", "Player.REPEAT_MODE_ONE"},
	{"all", "=repeatMode", "Player.REPEAT_MODE_ALL"}, {"shuffle", "=shuffleModeEnabled", "requireNotNull(plan.shuffle)"},
	{"stop", "stop", ""},
}
var PlayerReadings = []struct{ Name, Expr string }{
	{"isPlaying", "controller?.isPlaying == true"}, {"isBuffering", "controller?.playbackState == Player.STATE_BUFFERING"},
	{"shuffleEnabled", "controller?.shuffleModeEnabled == true"},
	{"repeatMode", "if (controller?.repeatMode == Player.REPEAT_MODE_ONE) RepeatMode.ONE else RepeatMode.ALL"},
	{"playbackError", "PlaybackNative.error"},
}

var TagFields = []string{"title", "artist", "album", "lyrics"}
var AudioHeaderFields = []struct{ Key, Getter, Default string }{
	{"lossless", "isLossless", "false"}, {"bitDepth", "bitsPerSample", "0"}, {"sampleRate", "sampleRateAsNumber", "0"},
	{"bitrate", "bitRateAsNumber", "0L"}, {"codec", "encodingType", "\"\""},
}

var NotificationResults = []struct{ Command, Status string }{
	{"permission", "ERROR_PERMISSION_DENIED"}, {"lyrics", "SUCCESS"}, {"fixed", "SUCCESS"}, {"commit", "SUCCESS"},
}

const (
	TouchForward = 1 << iota
	TouchBegin
	TouchCancel
	TouchMove
	TouchSave
	TouchEnd
)

var TouchActions = []struct {
	Name string
	Flag int
}{{"forward", TouchForward}, {"begin", TouchBegin}, {"cancel", TouchCancel}, {"move", TouchMove}, {"save", TouchSave}, {"end", TouchEnd}}
