package contract

// 安卓专有调用不经过桌面服务。描述参数、返回字段和线程要求，凭据始终留在宿主。
type PlatformCall struct {
	Path, Name, Params, Output string
	IO                         bool
}

var AndroidCalls = []PlatformCall{
	{"/platform/update-info", "updateInfo", "", "object", false},
	{"/platform/install-update", "installUpdate", "name", "message", false},
	{"/settings/sync-secret", "syncSecret", "", "password", true},
	{"/sources/lx-pick", "pickScript", "", "bytes?", false},
	{"/sources/webdav-secret", "webdavSecret", "id url username", "password?", true},
	{"/library/local-permission", "localPermission", "", "object", false},
	{"/library/enqueue-untagged", "enqueueUntagged", "", "", false},
	{"/sources/scan-local", "scanLocal", "args:object", "count:int", false},
	{"/sources/pick-local-directory", "pickDirectory", "", "path", false},
	{"/sources/check-local-directory", "checkDirectory", "path", "", false},
	{"/lyrics", "lyrics", "songId", "object", false},
	{"/cover/current", "cover", "songId", "uri", false},
	{"/cover/system", "thumbnail", "uri data:optional", "raw", true},
	{"/library/path", "libraryPath", "", "path", false},
	{"/library/ready", "libraryReady", "", "", false},
}

// 仅在真正执行命令时懒加载依赖，避免应用启动时提前打开数据库。
var AndroidServices = []struct{ Field, Class string }{
	{"scrape", "com.muses.player.feature.scrape.MyGoScrape"}, {"singleReview", "com.muses.player.feature.scrape.MyGoSingleReview"},
	{"playbackState", "com.muses.player.core.data.repository.PlaybackStateRepository"},
	{"player", "com.muses.player.core.media.playback.PlayerConnection"},
	{"playbackPreferences", "com.muses.player.core.lxsdk.PlaybackPreferences"},
	{"onlineMetadata", "com.muses.player.core.model.online.OnlineTrackMetadataResolver"},
	{"search", "com.muses.player.feature.shell.di.MyGoCatalog"},
	{"favorites", "com.muses.player.core.data.repository.FavoriteSongsStore"},
	{"downloads", "com.muses.player.download.DownloadManager"},
	{"settings", "com.muses.player.core.data.repository.SettingsRepository"},
	{"dataSync", "com.muses.player.sync.SyncStorage"},
	{"syncCredentials", "com.muses.player.core.data.repository.CredentialsRepository"},
	{"libraryScanner", "com.muses.player.core.media.scanner.LocalLibraryScanner"},
	{"webDav", "com.muses.player.core.webdav.WebDavAuthRegistry"},
	{"onlineSources", "com.muses.player.core.lxsdk.store.LxSourceManager"},
}

var InterruptedCalls = []struct{ Path, Setting, Notice string }{
	{"/sources/scan-local", "", "ScanInterrupted"},
	{"/settings/playback", "desktopLyrics", "OverlayInterrupted"},
}

const ScriptByteLimit = 2 << 20
const PluginID = "muses"
const StatePath = "/player/state"
const SettingsPath = "/navigation/playback-settings"

var LyricsOptions = []struct{ Key, Property string }{
	{"desktopLyrics", "desktopLyricsEnabled"}, {"desktopLocked", "desktopLyricsLocked"},
}
var PermissionGroups = []struct {
	Name, Permissions string
	Required          bool
}{
	{"StartupPermissions", "startup", false}, {"LocalMusicPermission", "listOf(library)", true},
}
