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
	{"duration", []string{"TIMELINE_CHANGED", "MEDIA_ITEM_TRANSITION"}},
}
