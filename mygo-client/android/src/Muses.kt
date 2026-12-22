package dev.mygo

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.util.Base64
import androidx.activity.result.contract.ActivityResultContracts
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import com.muses.player.BuildConfig
import com.muses.player.OPEN_SETTINGS_ACTION
import com.muses.player.core.ai.OnlineRecommendationSession
import com.muses.player.core.appupdate.installMyGoUpdate
import com.muses.player.core.appupdate.myGoAppUpdate
import com.muses.player.core.appupdate.myGoAutoUpdatePreference
import com.muses.player.core.appupdate.myGoUpdateDownload
import com.muses.player.core.data.dao.AlbumDao
import com.muses.player.core.data.dao.ArtistDao
import com.muses.player.core.data.dao.SongDao
import com.muses.player.core.data.db.SongEntity
import com.muses.player.core.data.db.MusesDatabase
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.log.dumpWithVersion
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.data.repository.PlayStatsRepository
import com.muses.player.core.data.repository.PlaybackStateRepository
import com.muses.player.core.data.repository.removeLibrarySource
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.clientStatistics
import com.muses.player.core.data.repository.awaitRepositoryRevision
import com.muses.player.core.data.repository.RecentPlaysRepository
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.storedLyricLines
import com.muses.player.core.lyrics.model.timedLyricsJsonText
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.media.scanner.toJson
import com.muses.player.core.media.scanner.scanLibrarySources
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.libraryQualityLabel
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.core.playback.PlaybackPort
import com.muses.player.core.playback.PlaybackStates
import com.muses.player.core.search.OnlineSearchSession
import com.muses.player.core.search.OnlineChartSession
import com.muses.player.core.webdav.WebDavSourceManager
import com.muses.player.core.search.OnlinePlaylistSession
import com.muses.player.feature.player.backdrop.decodeCoverPixels
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.feature.shell.platform.submitUpdateApk
import com.muses.player.feature.sources.LibraryRefreshScanner
import com.muses.player.feature.sources.resolveLocalFolderPath
import com.muses.player.download.DownloadManager
import com.muses.player.download.MyGoDownloads
import com.muses.player.sync.MyGoWebDavSync
import com.muses.player.sync.WebDavSyncManager
import java.io.ByteArrayOutputStream
import java.io.File
import java.lang.ref.WeakReference
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.json.JSONArray
import org.json.JSONObject
import org.koin.core.component.KoinComponent
import org.koin.core.component.inject

// 不将外部 Intent 的调试参数传给 MyGo 宿主。
class MusesLauncher : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val launch = Intent(this, MyGoActivity::class.java)
        if (intent?.action == OPEN_SETTINGS_ACTION) launch.action = OPEN_SETTINGS_ACTION
        startActivity(launch)
        finish()
    }
}

private val pendingPlaybackSettings = AtomicBoolean(false)

internal fun registerPlugins() {
    PluginHost.register("muses", MusesPlugin())
    PluginHost.onIntent = { intent ->
        PluginHost.activity?.window?.isNavigationBarContrastEnforced = false
        if (intent.action == OPEN_SETTINGS_ACTION) {
            pendingPlaybackSettings.set(true)
            intent.action = null
            PluginHost.emit("muses", "openPlaybackSettings")
        }
    }
}

private class MusesPlugin : MyGoPlugin, KoinComponent {
    private var startupPermissionsHost: WeakReference<MyGoActivity>? = null
    private val dao: SongDao by inject()
    private val database: MusesDatabase by inject()
    private val playbackState: PlaybackStateRepository by inject()
    private val localSourceChanges = Mutex()
    private val albumDao: AlbumDao by inject()
    private val artistDao: ArtistDao by inject()
    private val player: PlaybackPort by inject()
    private val playbackPreferences: PlaybackPreferences by inject()
    private val onlineMetadata: OnlineTrackMetadataResolver by inject()
    private val recommendations: OnlineRecommendationSession by inject()
    private val search: OnlineSearchSession by inject()
    private val charts: OnlineChartSession by inject()
    private val playlists: OnlinePlaylistSession by inject()
    private val history: RecentPlaysRepository by inject()
    private val playStats: PlayStatsRepository by inject()
    private val favorites: FavoriteSongsStore by inject()
    private val downloads: DownloadManager by inject()
    private val settings: SettingsRepository by inject()
    private val errorLog: ErrorLogStore by inject()
    private val syncManager: WebDavSyncManager by inject()
    private val dataSync by lazy { MyGoWebDavSync(syncManager) }
    private val downloadQueue by lazy { MyGoDownloads(downloads, favorites, settings) }
    private val scrape by lazy {
        val koin = getKoin()
        MyGoScrape(koin.get(), koin.get(), koin.get(), koin.get(), koin.get())
    }
    private val singleReview by lazy {
        val koin = getKoin()
        MyGoSingleReview(koin.get(), koin.get(), koin.get(), koin.get(), koin.get(), koin.get(), koin.get(), koin.get(), koin.get(),
            scrape::refreshAfterSingleWriteback)
    }
    private val songRepository: SongRepository by inject()
    private val libraryScanner: LibraryRefreshScanner by inject()
    private val webDav: WebDavSourceManager by inject()
    private val onlineSources: LxSourceManager by inject()
    private var songs = emptyList<Song>()
    private var historyCovers = emptyMap<String, String>()
    private var statisticsCovers = emptyMap<String, String>()
    private var activityObserver: Job? = null
    private var observedHost: WeakReference<MyGoActivity>? = null

    private fun observeActivity(host: MyGoActivity) {
        if (observedHost?.get() === host && activityObserver?.isActive == true) return
        activityObserver?.cancel()
        observedHost = WeakReference(host)
        activityObserver = host.lifecycleScope.launch {
            host.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                player.connect()
                if (!Settings.canDrawOverlays(host) && settings.desktopLyricsEnabled.first()) {
                    settings.setDesktopLyricsEnabled(false)
                }
                combine(settings.desktopLyricsEnabled, settings.desktopLyricsLocked) { enabled, locked ->
                    enabled to locked
                }.distinctUntilChanged().collect { (enabled, locked) ->
                    PluginHost.emit("muses", "desktopLyricsChanged",
                        JSONObject().put("desktopLyrics", enabled).put("desktopLocked", locked))
                }
            }
        }
    }

    private suspend fun requireDesktopLyricsPermission(host: MyGoActivity) {
        if (Settings.canDrawOverlays(host)) return
        val intent = Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, Uri.parse("package:${host.packageName}"))
        try {
            host.awaitResult(ActivityResultContracts.StartActivityForResult(), intent)
        } catch (_: ActivityNotFoundException) {
            error("无法打开悬浮窗授权页，请在系统设置中授权")
        }
        check(Settings.canDrawOverlays(host)) { "请允许显示在其他应用上层后开启桌面歌词" }
    }

    private suspend fun favorite(args: JSONObject): JSONObject {
        val id = args.getString("songId")
        val song = dao.getById(id)?.takeUnless { it.missing }?.toDomain()
            ?: OnlineTrackSession.find(id)
            ?: search.find(id)
            ?: favorites.snapshot().savedOnlineSong(id)
            ?: history.load().firstOrNull { it.songId == id }?.onlineSong()
            ?: error("曲目不存在")
        if (args.has("liked")) favorites.setLiked(song, args.getBoolean("liked"))
        val state = favorites.snapshot()
        return JSONObject().put("liked", state.isLiked(song)).put("fixed", state.isInLibrary(song))
    }

    private suspend fun historyQueue(): List<Song> {
        val entries = history.load().sortedByDescending { it.playedAt }
        val ids = entries.map { it.songId }
        val librarySongs = songRepository.getSongs(ids)
        val onlineSongs = OnlineTrackSession.findAll(ids)
        return entries.mapNotNull { librarySongs[it.songId] ?: onlineSongs[it.songId] ?: it.onlineSong() }
    }

    private suspend fun librarySongs(args: JSONObject): List<SongEntity> {
        val related = when {
            args.has("albumId") -> albumDao.getAlbumWithSongs(args.getString("albumId"))?.songs.orEmpty()
            args.has("artistId") -> artistDao.getArtistWithSongs(args.getString("artistId"))?.songs.orEmpty()
            else -> return dao.getAll()
        }
        return related.filterNot { it.missing }
            .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { song: SongEntity -> song.title }.thenBy { it.id })
    }

    private fun isScoped(args: JSONObject): Boolean = args.has("albumId") || args.has("artistId")

    private suspend fun collections(method: String): JSONObject {
        val rows = JSONArray()
        if (method == "/library/albums") {
            val covers = albumDao.coverSongs().associate { it.collectionId to it.songId }
            for (album in albumDao.observeAll().first()) {
                rows.put(JSONObject().put("id", album.id).put("title", album.title)
                    .put("artist", album.artist).put("year", album.year).put("songCount", album.songCount)
                    .put("coverSongId", covers[album.id]))
            }
            return JSONObject().put("albums", rows)
        }
        val covers = artistDao.coverSongs().associate { it.collectionId to it.songId }
        for (artist in artistDao.observeAll().first()) {
            rows.put(JSONObject().put("id", artist.id).put("name", artist.name).put("songCount", artist.songCount)
                .put("coverSongId", covers[artist.id]))
        }
        return JSONObject().put("artists", rows)
    }

    private suspend fun cover(uri: String?): String {
        val image = uri?.let { decodeCoverPixels(it) } ?: return ""
        val bitmap = Bitmap.createBitmap(image.pixels, image.width, image.height, Bitmap.Config.ARGB_8888)
        try {
            val bytes = ByteArrayOutputStream()
            check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, bytes))
            return Base64.encodeToString(bytes.toByteArray(), Base64.NO_WRAP)
        } finally {
            bitmap.recycle()
        }
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        if (method == "/navigation/playback-settings") {
            reply.success(JSONObject().put("open", pendingPlaybackSettings.getAndSet(false)))
            return
        }
        val host = PluginHost.activity as? MyGoActivity
            ?: return reply.failure(PluginFailure("Inactive", "界面未就绪"))
        host.lifecycleScope.launch {
            try {
                if (method == "/settings/error-log") {
                    val text = errorLog.dumpWithVersion(BuildConfig.VERSION_NAME)
                    reply.success(JSONObject().put("text", text.orEmpty()))
                    return@launch
                }
                if (method == "/settings/app-update") {
                    val channel = if (host.packageName == "com.miui.player") "-mi" else ""
                    val action = args.optString("action")
                    val directory = File(host.filesDir, "updates")
                    val result = if (args.has("autoUpdate")) {
                        myGoAutoUpdatePreference(settings, args.getBoolean("autoUpdate"))
                    } else if (action == "install") {
                        installMyGoUpdate(args.optString("tag"), directory) { file ->
                            if (host.packageManager.canRequestPackageInstalls()) {
                                withContext(Dispatchers.IO) { submitUpdateApk(host, file, myGo = true) }
                                "已提交系统安装器，按提示确认即可"
                            } else {
                                host.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${host.packageName}")))
                                "请先允许 Muses 安装未知应用，返回后重试"
                            }
                        }
                    } else if (action.isNotEmpty()) {
                        myGoUpdateDownload(action, args.optString("tag"), directory)
                    } else myGoAppUpdate(BuildConfig.VERSION_NAME, args.optBoolean("check"), settings, args.optBoolean("startup"), directory) { tag ->
                        "muses-$tag$channel.apk"
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/settings/webdav-sync") {
                    val result = withContext(Dispatchers.IO) { dataSync.request(Json.parseToJsonElement(args.toString()).jsonObject) }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/scrape-review") {
                    val result = singleReview.request(Json.parseToJsonElement(args.toString()).jsonObject)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/scrape") {
                    val result = scrape.request(Json.parseToJsonElement(args.toString()).jsonObject)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/download-enqueue") {
                    val id = args.getString("songId")
                    val result = withContext(Dispatchers.IO) {
                        val song = OnlineTrackSession.find(id) ?: search.find(id)
                            ?: favorites.snapshot().savedOnlineSong(id)
                            ?: history.load().firstOrNull { it.songId == id }?.onlineSong()
                            ?: error("曲目不存在，请刷新后重试")
                        downloadQueue.enqueue(song)
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/settings/downloads") {
                    var action: String? = args.optString("action").takeIf { it.isNotBlank() }
                    var value = args.optString("value")
                    if (action == "pickDirectory") {
                        val path = pickWritableDownloadDirectory(host)
                        action = if (path == null) null else "directory"
                        value = path.orEmpty()
                    }
                    val result = withContext(Dispatchers.IO) {
                        downloadQueue.preferences(action, value) { target ->
                            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)
                        }
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/downloads") {
                    val action = args.optString("action")
                    val id = args.optString("id").takeIf { it.isNotBlank() }
                    val result = withContext(Dispatchers.IO) {
                        if (action.isBlank()) downloadQueue.snapshot()
                        else downloadQueue.act(action, id, args.optString("value")) { target ->
                            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)
                        }
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/settings/playback") {
                    observeActivity(host)
                    val result = if (args.has("key")) {
                        val key = args.getString("key")
                        val value = when (val raw = args.opt("value")) {
                            is Boolean -> JsonPrimitive(raw)
                            is Number -> JsonPrimitive(raw)
                            is String -> JsonPrimitive(raw)
                            else -> null
                        }
                        if (key == "desktopLyrics" && args.opt("value") == true) requireDesktopLyricsPermission(host)
                        playbackPreferences.update(key, value, android = true)
                    } else playbackPreferences.snapshot(android = true)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/sources/lx-pick") {
                    val uri = host.awaitResult(ActivityResultContracts.OpenDocument(), arrayOf("*/*"))
                    val script = if (uri == null) "" else withContext(Dispatchers.IO) {
                        val input = requireNotNull(host.contentResolver.openInputStream(uri)) { "无法读取脚本文件" }
                        LxSourceManager.readScript(input)
                    }
                    reply.success(JSONObject().put("script", script))
                    return@launch
                }
                if (method.startsWith("/sources/lx-")) {
                    val result = withContext(Dispatchers.IO) {
                        when (method) {
                            "/sources/lx-list" -> onlineSources.list()
                            "/sources/lx-edit-details" -> onlineSources.editDetails(args.getString("id"))
                            "/sources/lx-qualities" -> onlineSources.qualities()
                            "/sources/lx-validate" -> onlineSources.validate(args.getString("script"))
                            "/sources/lx-validate-url" -> onlineSources.validateUrl(args.getString("url"), args.optString("id").takeIf { it.isNotEmpty() })
                            "/sources/lx-rename" -> onlineSources.rename(args.getString("id"), args.getString("name"))
                            "/sources/lx-check-update" -> onlineSources.validateUpdate(args.getString("id"))
                            "/sources/lx-delete" -> onlineSources.delete(args.getString("id"))
                            "/sources/lx-import" -> onlineSources.confirmImport(args.getString("token"), args.optString("name"))
                            "/sources/lx-enabled" -> onlineSources.setEnabled(args.getString("id"), args.getBoolean("enabled"))
                            "/sources/lx-builtins" -> if (args.has("enabled")) onlineSources.setBuiltins(args.getBoolean("enabled"))
                                else onlineSources.builtinSettings()
                            else -> error("未知的在线音源操作")
                        }
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method.startsWith("/sources/webdav-")) {
                    val result = withContext(Dispatchers.IO) {
                        val id = args.optString("id")
                        val connection = WebDavSourceManager.Connection(
                            id, args.optString("url"), args.optString("username"), args.optString("password"),
                        )
                        when (method) {
                            "/sources/webdav-settings" -> webDav.settings(id)
                            "/sources/webdav-browse" -> webDav.browse(connection, args.optString("path"))
                            "/sources/webdav-save" -> {
                                val paths = args.getJSONArray("paths")
                                webDav.save(connection, args.optString("name"), List(paths.length()) { paths.getString(it) })
                            }
                            "/sources/webdav-scan" -> webDav.scan(id).also {
                                scrape.enqueueUntaggedAfterScan(settings, dao)
                            }
                            else -> error("未知的 WebDAV 操作")
                        }
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/scan-all") {
                    val sources = libraryScanner.listSources()
                    val canScanLocal = sources.none { it.type == SourceType.LOCAL } || host.requestLocalMusicPermission()
                    val message = scanLibrarySources(sources, scanLocal = { id ->
                        check(canScanLocal) { "需要音乐和音频访问权限" }
                        localSourceChanges.withLock { libraryScanner.scanLocalFolder(id) }
                    }, scanWebDav = { id ->
                        withContext(Dispatchers.IO) { webDav.scan(id).getValue("message").jsonPrimitive.content }
                    })
                    reply.success(JSONObject().put("message", message))
                    return@launch
                }
                if (method == "/library/import-local" || method == "/library/scan-local" || method == "/sources/scan-local") {
                    val outcome = localSourceChanges.withLock {
                        scanLocalMusic(host, libraryScanner, pickFolder = method == "/library/import-local",
                            sourceId = if (method == "/sources/scan-local") args.getString("id") else null)
                    }
                    val body = JSONObject().put("message", outcome.message)
                    outcome.result?.let { result ->
                        if (method == "/sources/scan-local") scrape.enqueueUntaggedAfterScan(settings, dao)
                        body.put("scanned", result.scanned)
                        body.put("added", result.added)
                        body.put("missing", result.missing)
                        body.put("skipped", result.skipped)
                    }
                    reply.success(body)
                    return@launch
                }
                if (method == "/sources/list") {
                    val rows = JSONArray()
                    for (source in libraryScanner.listSources()) {
                        rows.put(JSONObject().put("id", source.id).put("name", source.name)
                            .put("type", source.type.name).apply {
                                if (source.type == SourceType.LOCAL) put("path", source.path)
                            })
                    }
                    reply.success(JSONObject().put("sources", rows))
                    return@launch
                }
                if (method == "/sources/scan-progress") {
                    val id = args.getString("id")
                    val progress = when (args.getString("type")) {
                        "LOCAL" -> libraryScanner.localProgress(id)
                        "WEBDAV" -> webDav.progress(id)
                        else -> error("无效的音源类型")
                    }
                    reply.success(JSONObject(progress.toJson().toString()))
                    return@launch
                }
                if (method == "/sources/pick-local-directory") {
                    reply.success(JSONObject().put("path", host.pickLocalMusicDirectory().orEmpty()))
                    return@launch
                }
                if (method == "/sources/edit-local" || method == "/sources/rename-local") {
                    val path = args.optString("path").takeIf { method == "/sources/edit-local" && it.isNotEmpty() }
                    if (path != null) {
                        require(host.contentResolver.persistedUriPermissions.any {
                            it.isReadPermission && resolveLocalFolderPath(it.uri)?.trimEnd('/') == path.trimEnd('/')
                        }) { "请重新选择音乐文件夹并授予访问权限" }
                    }
                    val message = localSourceChanges.withLock {
                        libraryScanner.editLocalFolder(args.getString("id"), args.getString("name"), path)
                    }
                    reply.success(JSONObject().put("message", message))
                    return@launch
                }
                if (method == "/lyrics") {
                    val id = args.getString("songId")
                    val (result, lines) = withContext(Dispatchers.IO) {
                        val song = dao.getById(id)
                        val raw = song?.lyrics
                        val format = song?.lyricsFormat
                        val stored = storedLyricLines(raw, format)
                        val parsed = if (stored.isEmpty() && id.startsWith("online:")) {
                            val path = OnlineTrackSession.find(id)?.path ?: song?.path
                            path?.let { OnlineTrackRef.parse(it) }?.let { onlineMetadata.lyricLines(it) }.orEmpty()
                        } else stored
                        JSONObject().put("text", raw).put("format", format)
                            .put("lines", JSONArray(timedLyricsJsonText(parsed))) to parsed
                    }
                    if (lines.isNotEmpty() && player.currentSongId.value == id) {
                        val meta = player.currentMeta.value
                        DesktopLyricsState.publish(DesktopLyricsSnapshot(id, meta?.title.orEmpty(), meta?.artist,
                            LyricsDocument(lines)))
                    }
                    reply.success(result)
                    return@launch
                }
                if (method == "/cover") {
                    val id = args.getString("songId")
                    val artwork = player.artworkUri.value.takeIf { player.currentSongId.value == id }
                    val recentArtwork = historyCovers[id]
                    val statisticsArtwork = statisticsCovers[id]
                    val result = withContext(Dispatchers.IO) {
                        if (id.startsWith("download:")) {
                            cover(downloadQueue.taskArtwork(id.removePrefix("download:")))
                        } else {
                            val song = dao.getById(id)
                            cover(recommendations.artwork(id) ?: charts.artwork(id) ?: playlists.artwork(id)
                                ?: song?.coverUri ?: artwork ?: search.find(id)?.coverUri ?: recentArtwork
                                ?: favorites.state.value.savedOnlineSong(id)?.coverUri ?: statisticsArtwork)
                        }
                    }
                    reply.success(result)
                    return@launch
                }
                if (method == "/player/state" &&
                    !host.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                    return@launch reply.failure(PluginFailure("Inactive", "等待返回前台"))
                }
                if (method == "/library/albums" || method == "/library/artists") {
                    withContext(Dispatchers.IO) { reply.success(collections(method)) }
                    return@launch
                }
                if (method == "/library/history") {
                    val after = args.optString("after").takeIf { it.isNotEmpty() }
                    val revision = history.updated.awaitRepositoryRevision(after)
                    if (revision == null) {
                        reply.success(JSONObject().put("revision", after))
                        return@launch
                    }
                    val (covers, rows) = withContext(Dispatchers.IO) {
                        val entries = history.load().sortedByDescending { it.playedAt }
                        val covers = entries.mapNotNull { entry -> entry.coverUri?.let { entry.songId to it } }.toMap()
                        val rows = JSONArray()
                        for (entry in entries) {
                            val song = JSONObject().put("id", entry.songId).put("title", entry.title)
                                .put("hasCover", !entry.coverUri.isNullOrBlank())
                            rows.put(JSONObject().put("song", song).put("subtitle", entry.subtitle)
                                .put("playedAt", entry.playedAt))
                        }
                        covers to rows
                    }
                    historyCovers = covers
                    reply.success(JSONObject().put("revision", revision).put("entries", rows))
                    return@launch
                }
                if (method == "/library/statistics") {
                    val result = playStats.clientStatistics(args.optString("after").takeIf { it.isNotEmpty() }) { top ->
                        statisticsCovers = top.mapNotNull { row -> row.coverUri?.let { row.songId to it } }.toMap()
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/platforms") {
                    reply.success(JSONObject(search.platforms().toString()))
                    return@launch
                }
                if (method == "/explore/charts" || method == "/explore/chart-songs") {
                    val result = withContext(Dispatchers.IO) {
                        val refresh = args.optBoolean("refresh")
                        if (method == "/explore/charts") charts.catalog(refresh)
                        else charts.songs(args.getString("chartId"), refresh)
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/playlists") {
                    val result = withContext(Dispatchers.IO) { playlists.recommended(args.optBoolean("refresh")) }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method.startsWith("/explore/recommendations")) {
                    val result = withContext(Dispatchers.IO) {
                        when (method) {
                            "/explore/recommendations-preview" -> recommendations.preview(favorites.snapshot())
                            "/explore/recommendations" -> recommendations.list()
                            "/explore/recommendations-refill" -> recommendations.refill()
                            "/explore/recommendations-dismiss" -> recommendations.dismiss(args.getString("songId"))
                            "/explore/recommendations-models" -> recommendations.models(args.optString("baseUrl"), args.optString("apiKey"))
                            "/explore/recommendations-editor" -> recommendations.configuration(includeKey = true)
                            "/explore/recommendations-settings" -> if (args.has("baseUrl")) {
                                recommendations.saveConfiguration(args.getString("baseUrl"), args.optString("model"),
                                    args.optString("apiKey"), args.optString("serviceName").takeIf { args.has("serviceName") },
                                    args.optBoolean("testConnection"))
                            } else recommendations.configuration()
                            else -> error("未知的推荐操作")
                        }
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/search-groups") {
                    val result = withContext(Dispatchers.IO) { search.searchGroups(args.getString("keyword")) }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/search-favorites") {
                    val ids = args.getJSONArray("pageIds")
                    val result = search.favoriteIds(List(ids.length()) { ids.getString(it) }, favorites)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/search") {
                    val result = withContext(Dispatchers.IO) {
                        search.search(args.getString("keyword"), args.optString("platform"), args.optInt("page", 1),
                            args.optString("appendTo").takeIf { it.isNotBlank() })
                    }
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/search-library") {
                    val result = search.searchLibrary(args.getString("keyword"), dao, albumDao, artistDao)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/explore/search-lyrics") {
                    val result = search.searchLibraryLyrics(args.getString("keyword"), dao)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/queue-tracks") {
                    val ids = args.getJSONArray("songIds")
                    val result = search.queueTracks(List(ids.length()) { ids.getString(it) }, dao)
                    reply.success(JSONObject(result.toString()))
                    return@launch
                }
                if (method == "/library/favorite") {
                    val result = withContext(Dispatchers.IO) { favorite(args) }
                    reply.success(result)
                    return@launch
                }
                if (method == "/library/favorites") {
                    val result = withContext(Dispatchers.IO) {
                        val rows = JSONArray()
                        for (song in favorites.snapshot().playableSongs) {
                            rows.put(JSONObject().put("id", song.id).put("title", song.title)
                                .put("artist", song.artist).put("album", song.album)
                                .put("durationMs", song.durationMs).put("hasCover", !song.coverUri.isNullOrBlank())
                                .put("qualityLabel", if (song.sourceType == SourceType.ONLINE) null else song.libraryQualityLabel))
                        }
                        JSONObject().put("songs", rows)
                    }
                    reply.success(result)
                    return@launch
                }
                if (method == "/library/songs") {
                    if (!isScoped(args) && startupPermissionsHost?.get() !== host) {
                        startupPermissionsHost = WeakReference(host)
                        observeActivity(host)
                        host.lifecycleScope.launch {
                            host.lifecycle.currentStateFlow.first { it.isAtLeast(Lifecycle.State.RESUMED) }
                            host.requestStartupPermissions()
                        }
                        host.lifecycleScope.launch {
                            runCatching { songRepository.rebuildDerivedIndexes() }
                        }
                        host.lifecycleScope.launch {
                            getKoin().get<BuiltinLxSourceUpdater>().runPeriodicChecks()
                        }
                    }
                    val (queue, result) = withContext(Dispatchers.IO) {
                        val list = librarySongs(args).map { it.toDomain() }
                        val rows = JSONArray()
                        for (song in list) {
                            rows.put(JSONObject().put("id", song.id).put("title", song.title)
                                .put("artist", song.artist).put("album", song.album)
                                .put("durationMs", song.durationMs).put("hasCover", !song.coverUri.isNullOrBlank())
                                .put("qualityLabel", song.libraryQualityLabel))
                        }
                        list to JSONObject().put("songs", rows)
                    }
                    if (!isScoped(args)) songs = queue
                    withContext(Dispatchers.Default) { reply.success(result) }
                    return@launch
                }
                player.connect()
                var sourceNotice = ""
                when (method) {
                    "/player/source-remove" -> withContext(NonCancellable) {
                        val id = args.getString("id")
                        val removed = when (args.getString("type")) {
                            "LOCAL" -> localSourceChanges.withLock { database.removeLibrarySource(id, SourceType.LOCAL) }
                            "WEBDAV" -> webDav.remove(id) { database.removeLibrarySource(id, SourceType.WEBDAV) }
                            "ONLINE" -> {
                                onlineSources.delete(id)
                                val ids = dao.getBySource(id).map { it.id }.toSet()
                                songRepository.deleteSourceSongs(id)
                                ids
                            }
                            else -> error("请选择本地、WebDAV 或在线音源")
                        }
                        songs = songs.filterNot { it.id in removed }
                        player.removeFromQueue(removed)
                        val snapshotCleaned = runCatching { playbackState.removeSongs(removed) }.isSuccess
                        val historyCleaned = runCatching { history.removeSongs(removed) }.isSuccess
                        sourceNotice = if (snapshotCleaned && historyCleaned) "删除成功" else "删除成功，部分播放记录未能清理"
                    }
                    "/player/play" -> {
                        val id = args.getString("songId")
                        val queue = when {
                            args.optString("scope") == "history" -> withContext(Dispatchers.IO) { historyQueue() }
                            args.optString("scope") == "favorites" -> withContext(Dispatchers.IO) {
                                favorites.snapshot().playableSongs
                            }
                            args.optString("scope") == "search" -> search.queue(args.getString("pageId"), id)
                            args.optString("scope") in setOf("lyrics", "library-search") ->
                                search.libraryQueue(args.getString("pageId"), id, dao)
                            args.has("songIds") -> withContext(Dispatchers.IO) {
                                val ids = args.getJSONArray("songIds")
                                dao.getPlayableInOrder(List(ids.length()) { ids.getString(it) }).map { it.toDomain() }
                            }
                            isScoped(args) -> withContext(Dispatchers.IO) { librarySongs(args).map { it.toDomain() } }
                            else -> songs
                        }
                        require(queue.any { it.id == id }) { "歌曲已不在曲库中" }
                        val preferred = playbackPreferences.applyQuality(queue)
                        player.play(id, preferred)
                        check(player.currentSongId.value == id) { "正在连接播放服务，请重试" }
                        if (args.has("shuffle")) player.setShuffleEnabled(args.getBoolean("shuffle"))
                    }
                    "/player/toggle" -> player.playPause()
                    "/player/retry", "/player/clear-error" -> {
                        val id = player.currentSongId.value
                        if (id.orEmpty() == args.getString("songId")) {
                            player.clearPlaybackError()
                            if (method == "/player/retry" && id != null) {
                                val queue = player.queueSongIds.value
                                if (queue.isNotEmpty()) {
                                    player.resetRecovery()
                                    player.playAtIndex(queue.indexOf(id).coerceAtLeast(0))
                                }
                            }
                        }
                    }
                    "/player/queue-add" -> {
                        val id = args.getString("songId")
                        if (id !in player.queueSongIds.value) {
                            val track = withContext(Dispatchers.IO) {
                                dao.getById(id)?.takeUnless { it.missing }?.toDomain()
                                    ?: OnlineTrackSession.find(id)
                                    ?: search.find(id)
                                    ?: favorites.snapshot().savedOnlineSong(id)
                                    ?: history.load().firstOrNull { it.songId == id }?.onlineSong()
                            } ?: error("曲目已失效，请刷新列表")
                            player.addToQueue(playbackPreferences.applyQuality(listOf(track)))
                            val queued = withTimeoutOrNull(2_000) { player.queueSongIds.first { id in it } }
                            check(queued != null) { "添加到播放队列失败，请重试" }
                        }
                    }
                    "/player/queue-play", "/player/queue-remove" -> {
                        val index = args.getInt("index")
                        require(player.queueSongIds.value.getOrNull(index) == args.getString("songId")) {
                            "播放队列已变化，请重新选择"
                        }
                        if (method == "/player/queue-play") player.playAtIndex(index)
                        else player.removeQueueItemAt(index)
                    }
                    "/player/queue-clear" -> {
                        val snapshot = args.getJSONArray("expected")
                        require(player.queueSongIds.value == List(snapshot.length()) { snapshot.getString(it) }) {
                            "播放队列已变化，请重新确认"
                        }
                        player.clearQueueItems()
                    }
                    "/player/shuffle" -> player.setShuffleEnabled(args.getBoolean("enabled"))
                    "/player/repeat" -> {
                        val requested = args.getString("mode")
                        val mode = requireNotNull(RepeatMode.entries.firstOrNull { it.wire == requested }) { "无效的循环模式" }
                        player.setRepeatMode(mode)
                    }
                    "/player/seek" -> {
                        require(player.currentSongId.value == args.getString("songId")) { "歌曲已切换，请重新调整进度" }
                        val duration = player.duration.value
                        require(duration > 0) { "当前歌曲尚未就绪" }
                        player.seekTo(args.getLong("positionMs").coerceIn(0, duration))
                    }
                    "/player/previous" -> player.skipToPrevious()
                    "/player/next" -> player.skipToNext()
                    "/player/state" -> Unit
                    else -> error("未知操作")
                }
                val id = player.currentSongId.value
                val config = player.playerConfig.value
                val meta = player.currentMeta.value
                val track = id?.let {
                    JSONObject().put("id", it).put("title", meta?.title).put("artist", meta?.artist)
                        .put("album", meta?.album)
                }
                reply.success(JSONObject().put("songId", id).put("song", track)
                    .put("sourceNotice", sourceNotice)
                    .put("historyRevision", history.updated.value)
                    .put("queue", JSONArray(player.queueSongIds.value))
                    .put("shuffleEnabled", config.shuffleEnabled)
                    .put("repeatMode", config.repeatMode.wire)
                    .put("isPlaying", player.isPlaying.value)
                    .put("isBuffering", player.playbackState.value == PlaybackStates.STATE_BUFFERING)
                    .put("positionMs", player.currentPosition()).put("durationMs", player.duration.value)
                    .put("playbackError", player.playbackError.value))
            } catch (e: CancellationException) {
                if (method == "/library/import-local" || method == "/library/scan-local" || method == "/sources/scan-local") {
                    reply.failure(PluginFailure("Inactive", "音乐扫描已中断，请重试"))
                }
                if (method == "/settings/playback" && args.optString("key") == "desktopLyrics") {
                    reply.failure(PluginFailure("Inactive", "悬浮歌词设置已中断，请重试"))
                }
                throw e
            } catch (e: Exception) {
                reply.failure(PluginFailure("Muses", e.message ?: "请求失败"))
            }
        }
    }
}

private suspend fun pickWritableDownloadDirectory(host: MyGoActivity, requiredPath: String? = null): String? {
    val uri = host.awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null
    val path = requireNotNull(resolveLocalFolderPath(uri)) { "请选择设备存储或存储卡中的目录" }
    if (requiredPath != null) {
        val root = File(path).canonicalPath.trimEnd('/')
        require(requiredPath == root || requiredPath.startsWith("$root/")) { "请选择目标音乐文件夹或其上级目录" }
    }
    host.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
    return path
}

private suspend fun authorizeDownloadTarget(host: MyGoActivity, directory: String): Boolean {
    val target = File(directory).canonicalPath
    val alreadyWritable = host.contentResolver.persistedUriPermissions.any { permission ->
        if (!permission.isWritePermission) return@any false
        val path = resolveLocalFolderPath(permission.uri) ?: return@any false
        val root = File(path).canonicalPath.trimEnd('/')
        target == root || target.startsWith("$root/")
    }
    return alreadyWritable || withContext(Dispatchers.Main) { pickWritableDownloadDirectory(host, target) != null }
}
