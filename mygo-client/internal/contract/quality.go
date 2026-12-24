package contract

// 下标定义音源尝试顺序，同档位的平台依次尝试后才能降档。
type Quality struct {
	Name, Key, Label string
	High             bool
}

const DefaultQuality = "320k"

var Qualities = []Quality{
	{"Q_128K", "128k", "128k", false},
	{"Q_192K", "192k", "192k", false},
	{"Q_320K", DefaultQuality, "320k", false},
	{"FLAC", "flac", "无损", true},
	{"FLAC_24BIT", "flac24bit", "24bit", true},
	{"HIRES", "hires", "Hi-Res", true},
	{"ATMOS", "atmos", "全景声", true},
	{"ATMOS_PLUS", "atmos_plus", "全景声+", true},
	{"MASTER", "master", "母带", true},
}

func QualityKeys() []string {
	keys := make([]string, len(Qualities))
	for i, v := range Qualities {
		keys[i] = v.Key
	}
	return keys
}
func QualityLabel(key string) string {
	for _, v := range Qualities {
		if v.Key == key {
			return v.Label
		}
	}
	return key
}
