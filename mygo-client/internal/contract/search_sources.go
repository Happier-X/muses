package contract

// 目录顺序同时决定搜索先后和宿主构造器。桌面端优先使用不消耗 GD 配额的来源。
type Provider struct {
	Key, Client, Factory, Dimension string
}

var Providers = []Provider{
	{"KW", "", "", "text"}, {"TX", "", "", "text"}, {"WY", "", "", "text"}, {"KG", "", "", "text"}, {"MG", "", "", "text"},
	{"GD", "gd", "GdTextProvider", "text"}, {"ITUNES", "", "", "text"}, {"MUSICBRAINZ", "mb", "MusicBrainzTextProvider", "text"},
	{"ITUNES", "", "", "cover"}, {"KW", "", "", "cover"}, {"TX", "", "", "cover"}, {"WY", "", "", "cover"}, {"KG", "", "", "cover"}, {"MG", "", "", "cover"},
	{"GD", "gd", "GdCoverProvider", "cover"}, {"MUSICBRAINZ", "mb", "MusicBrainzCoverProvider", "cover"}, {"LRCAPI", "http, settings::readBaseUrl", "LrcApiCoverProvider", "cover"},
	{"AMLL", "amll", "AmllLyricsPort", "lyrics"}, {"PLATFORMS", "lyrics", "PlatformLyricsProvider", "lyrics"},
	{"LRCLIB", "lrc", "ProviderLyricsPort", "lyrics"}, {"GD", "gd", "GdLyricsPort", "lyrics"}, {"LRCAPI", "http, settings::readBaseUrl", "LrcApiLyricsPort", "lyrics"},
}

func SearchSources(dimension string, desktop bool) []string {
	keys := []string{}
	for _, p := range Providers {
		if p.Dimension == dimension {
			keys = append(keys, p.Key)
		}
	}
	if desktop && dimension == "text" {
		for i := 1; i < len(keys); i++ {
			if keys[i] == "ITUNES" && keys[i-1] == "GD" {
				keys[i-1], keys[i] = keys[i], keys[i-1]
			}
		}
	}
	return keys
}
