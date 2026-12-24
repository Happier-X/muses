package contract

// 保存键只在宿主解析。带模型的字段由同一份类型生成读写器，原始字段维持既有磁盘格式。
var Storage = []struct {
	Name, Key string
	Default   any
}{
	{"favorites", "favorite_songs_v1", []FavoriteSelection{}},
	{"downloads", "download_queue_v1", []DownloadTask{}},
	{"target", "download_target_v1", DownloadTarget{}},
	{"queue", "scrape_queue", nil}, {"history", "scrape_history", nil},
	{"journal", "scrape_rollback_journal", nil}, {"archive", "scrape_rollback_history", nil},
	{"snapshot", "playback_snapshot", nil}, {"config", "playback_config", nil},
	{"lyricsBase", "scrape_lrcapi_base_url", nil}, {"syncConfig", "webdav_sync_config", nil},
	{"device", "webdav_sync_device_id", nil}, {"lastSync", "webdav_sync_last_success", int64(0)},
	{"selection", "webdav_sync_selection", nil},
	{"endpoint", "ai_base_url", nil}, {"model", "ai_model", nil}, {"serviceName", "ai_service_name", nil}, {"recommendations", "ai_daily_recommend", nil},
	{"quality", "download_quality", nil},
}

var PlaybackFields = []struct{ Key, Type, Reader, Default string }{
	{"snapshot", "PlaybackSnapshot", "sessionRead", ""}, {"config", "PlayerConfig", "sessionConfig", " ?: PlayerConfig()"},
}
var PlaybackSaves = []struct{ Name, Field string }{{"Snapshot", "snapshot"}, {"Config", "config"}, {"Session", ""}}
var QueueEdits = []struct{ Name, Field, Operation string }{{"enqueue", "added", "add"}, {"remove", "removed", "remove"}}
var StringTransactions = []struct {
	Name, Compare string
	Fields        []string
}{
	{"setAiEndpoint", "", []string{"endpoint:baseUrl", "model:model", "serviceName:serviceName?"}},
	{"replaceRecommendationPool", "recommendations", []string{"recommendations:snapshot"}},
}
