package contract

// Name 非空的条目允许从播放设置页更新。其他设置只通过各自的业务接口保存。
type Setting struct {
	Name, Key, Property, Setter, Argument, AndroidOnly string
	Default                                            any
	Min, Max                                           int
}

var Settings = []Setting{
	{Name: "quality", Key: "online_preferred_quality", Property: "onlinePreferredQuality", Default: "320k"},
	{Name: "miniLyrics", Key: "mini_player_lyrics_enabled", Default: false},
	{Name: "translation", Key: "lyric_translation_enabled", Property: "lyricTranslationEnabled", Setter: "setLyricTranslationEnabled", Argument: "enabled", Default: true},
	{Name: "romanization", Key: "lyric_romanization_enabled", Property: "lyricRomanizationEnabled", Setter: "setLyricRomanizationEnabled", Argument: "enabled", Default: true},
	{Name: "coverContentColor", Key: "cover_content_color_enabled", Property: "coverContentColorEnabled", Setter: "setCoverContentColorEnabled", Argument: "enabled", Default: true},
	{Name: "notificationLyrics", Key: "notification_lyrics_enabled", Property: "notificationLyricsEnabled", AndroidOnly: "通知栏歌词", Default: false},
	{Name: "audioFocus", Key: "audio_focus_enabled", Property: "audioFocusEnabled", AndroidOnly: "音频焦点", Default: false},
	{Name: "desktopLyrics", Key: "desktop_lyrics_enabled", Property: "desktopLyricsEnabled", Setter: "setDesktopLyricsEnabled", Argument: "enabled", Default: false},
	{Name: "desktopLocked", Key: "desktop_lyrics_locked", Property: "desktopLyricsLocked", Setter: "setDesktopLyricsLocked", Argument: "locked", Default: false},
	{Name: "desktopFontSize", Key: "desktop_lyrics_font_size", Property: "desktopLyricsFontSize", Setter: "setDesktopLyricsFontSize", Argument: "size", Default: 22, Min: 14, Max: 40},
	{Name: "desktopColor", Key: "desktop_lyrics_color", Property: "desktopLyricsColor", Setter: "setDesktopLyricsColor", Argument: "color", Default: 0},
	{Key: "auto_scrape_enabled", Property: "autoScrapeEnabled", Default: false},
	{Key: "last_scan_timestamp", Property: "lastScanTimestamp", Setter: "updateLastScanTimestamp", Argument: "timestampMillis", Default: 0},
	{Key: "builtin_lx_sources_enabled", Property: "builtinLxSourcesEnabled", Setter: "setBuiltinLxSourcesEnabled", Argument: "enabled", Default: true},
	{Key: "ai_service_name", Property: "aiServiceName", Default: ""},
	{Key: "ai_model", Property: "aiModel", Default: ""},
	{Key: "ai_base_url", Property: "aiBaseUrl", Default: ""},
	{Key: "ai_daily_recommend", Default: ""},
	{Key: "download_quality", Property: "downloadPreferredQuality", Setter: "setDownloadPreferredQuality", Argument: "qualityKey", Default: "320k"},
	{Key: "download_device_directory", Property: "downloadDeviceDirectory", Setter: "setDownloadDeviceDirectory", Argument: "path", Default: ""},
}
