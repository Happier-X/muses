package dev.mygo

import com.muses.player.core.scrape.workflowRaw
import kotlinx.serialization.json.*

import com.muses.player.download.HostCommand
import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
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
import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.data.dao.SongDao
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.data.repository.PlaybackStateRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.media.playback.Listening
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.timedLyricsJson
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.core.media.playback.PlayerConnection
import com.muses.player.feature.shell.di.MyGoCatalog
import com.muses.player.core.webdav.WebDavAuthRegistry
import com.muses.player.core.media.playback.OverlayNative
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.feature.shell.platform.submitUpdateApk
import com.muses.player.core.media.scanner.LocalLibraryScanner
import com.muses.player.download.DownloadManager
import com.muses.player.download.MyGoDownloads
import com.muses.player.sync.SyncStorage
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
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import com.muses.player.core.model.playback.SavedOnlineSong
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
    private val playbackState: PlaybackStateRepository by inject()
    private val player: PlayerConnection by inject()
    private val playbackPreferences: PlaybackPreferences by inject()
    private val onlineMetadata: OnlineTrackMetadataResolver by inject()
    private val recommendations by lazy { RecommendationStorage(settings, syncCredentials) }
    private val search: MyGoCatalog by inject()
    private val favorites: FavoriteSongsStore by inject()
    private val downloads: DownloadManager by inject()
    private val settings: SettingsRepository by inject()
    private val dataSync: SyncStorage by inject()
    private val syncCredentials: com.muses.player.core.data.repository.CredentialsRepository by inject()
    private val downloadQueue by lazy { MyGoDownloads(downloads, settings) }
    private val scrape by lazy {
        val koin = getKoin()
        MyGoScrape(koin.get(), koin.get(), koin.get(), koin.get(), koin.get())
    }
    private val singleReview by lazy {
        val koin = getKoin()
        MyGoSingleReview(koin.get(), koin.get(), koin.get(), koin.get(), koin.get(), koin.get(),
            scrape::refreshAfterSingleWriteback)
    }
    private val songRepository: SongRepository by inject()
    private val libraryScanner: LocalLibraryScanner by inject()
    private val webDav: WebDavAuthRegistry by inject()
    private val onlineSources: LxSourceManager by inject()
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

    private suspend fun findTrack(id: String): Song = dao.getById(id)?.takeUnless { it.missing }?.toDomain()
        ?: OnlineTrackSession.find(id) ?: search.find(id) ?: favorites.savedOnlineSongs()[id]
        ?: Listening.online(listOf(id)).firstOrNull()?.onlineSong() ?: error("曲目已失效，请刷新列表")

    private suspend fun favorite(args: JSONObject): JSONObject {
        val song = findTrack(args.getString("songId"))
        val result = if (args.has("liked")) favorites.commitSelection(song, Json.parseToJsonElement(args.toString()).jsonObject)
            else favorites.selectionData(listOf(song))
        return JSONObject(result.toString())
    }

    private suspend fun playbackSongs(args: JSONObject, useSaved: Boolean): List<Song> {
        val ids = args.getJSONArray("songIds")
        val ordered = List(ids.length()) { ids.getString(it) }
        val online = args.optJSONArray("online")?.let { raw ->
            Json.decodeFromString<List<SavedOnlineSong>>(raw.toString()).mapNotNull { it.toSong() }.associateBy { it.id }
        }.orEmpty()
        val local = dao.getPlayableInOrder(ordered.filterNot { it in online }).associate { it.id to it.toDomain() }
        val saved = if (useSaved) favorites.savedOnlineSongs() else null
        return ordered.mapNotNull { online[it] ?: local[it] ?: saved?.get(it) }
    }

    private val sharedRoutes = setOf(
        "/settings/sync-storage", "/library/scrape-review", "/library/scrape", "/library/download-enqueue",
        "/settings/downloads", "/library/downloads", "/settings/playback", "/sources/webdav-credential",
        "/sources/lx-runtime", "/sources/lx-stage", "/sources/lx-rename", "/sources/lx-delete", "/sources/lx-import",
        "/sources/lx-enabled", "/sources/lx-builtins", "/explore/recommendations-store", "/explore/recommendations-editor",
        "/explore/recommendations-settings", "/explore/favorite-candidates", "/player/online-tracks", "/library/favorite-selection",
    )

    private suspend fun dispatch(host: MyGoActivity, cmd: HostCommand, args: JSONObject): JSONObject {
        suspend fun authorize(target: com.muses.player.core.model.download.DownloadTarget) =
            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)
        val result = when (cmd.name) {
            "review" -> singleReview.request(cmd.body)
            "scrape" -> scrape.request(cmd.body)
            "pickDirectory" -> {
                val path = pickWritableDownloadDirectory(host)
                withContext(Dispatchers.IO) {
                    downloadQueue.preferences(path?.let { "directory" }, path.orEmpty(), ::authorize)
                }
            }
            "playbackSettings" -> {
                observeActivity(host)
                cmd.text("key")?.let { key ->
                    if (key == "desktopLyrics" && args.opt("value") == true) requireDesktopLyricsPermission(host)
                    playbackPreferences.update(key, cmd.body["value"] as? JsonPrimitive, android = true)
                }
                return JSONObject()
            }
            "favorite" -> return withContext(Dispatchers.IO) { favorite(args) }
            else -> withContext(Dispatchers.IO) {
                when (cmd.name) {
                    "sync" -> dataSync.request(cmd.body)
                    "enqueue" -> {
                        val id = cmd.required("songId")
                        val song = OnlineTrackSession.find(id) ?: search.find(id) ?: favorites.savedOnlineSongs()[id]
                            ?: Listening.online(listOf(id)).firstOrNull()?.onlineSong() ?: error("曲目不存在，请刷新后重试")
                        downloadQueue.enqueue(song)
                    }
                    "downloadSettings", "downloads", "downloadSnapshot" -> cmd.downloads(downloadQueue, ::authorize)
                    "credential" -> {
                        webDav.credential(cmd.required("action"), cmd.required("id"), cmd.required("token"), cmd.text("password").orEmpty())
                        kotlinx.serialization.json.buildJsonObject { }
                    }
                    "storeRecommendations", "editor", "recommendations", "readRecommendations" ->
                        cmd.recommendations(recommendations, trusted = true)
                    "candidates" -> search.favoriteCandidates(cmd.pageIds(), favorites)
                    "onlineTracks" -> search.onlineTracks(cmd.body)
                    else -> cmd.sources(onlineSources)
                }
            }
        }
        return JSONObject(result.toString())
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
                if (method == "/platform/update-info") {
                    reply.success(JSONObject().put("version", BuildConfig.VERSION_NAME)
                        .put("package", host.packageName).put("filesDir", host.filesDir.absolutePath))
                    return@launch
                }
                if (method == "/platform/install-update") {
                    val name = args.getString("name")
                    require(name.matches(Regex("muses-v[0-9]+[.][0-9]+[.][0-9]+(-mi)?[.]apk"))) { "无效的安装包文件名" }
                    val root = File(host.filesDir, "updates").canonicalFile
                    val file = File(root, name).canonicalFile
                    require(file.parentFile == root && file.isFile) { "找不到更新安装包" }
                    val message = if (host.packageManager.canRequestPackageInstalls()) {
                        withContext(Dispatchers.IO) { submitUpdateApk(host, file) }
                        "已提交系统安装器，按提示确认即可"
                    } else {
                        host.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${host.packageName}")))
                        "请先允许 Muses 安装未知应用，返回后重试"
                    }
                    reply.success(JSONObject().put("message", message))
                    return@launch
                }
                if (method == "/settings/sync-secret") {
                    val value = withContext(Dispatchers.IO) { syncCredentials.getPassword("muses-data-sync") }
                    reply.success(JSONObject().put("password", value.orEmpty()))
                    return@launch
                }
                if (method in sharedRoutes) {
                    val command = withContext(Dispatchers.IO) {
                        HostCommand(method, Json.parseToJsonElement(args.toString()).jsonObject)
                    }
                    reply.success(dispatch(host, command, args))
                    return@launch
                }
                if (method == "/sources/lx-pick") {
                    val uri = host.awaitResult(ActivityResultContracts.OpenDocument(), arrayOf("*/*"))
                    val script = if (uri == null) null else withContext(Dispatchers.IO) {
                        val input = requireNotNull(host.contentResolver.openInputStream(uri)) { "无法读取脚本文件" }
                        input.use {
                            val limit = 2 * 1024 * 1024
                            val bytes = ByteArray(limit + 1)
                            var size = 0
                            while (size < bytes.size) {
                                val count = it.read(bytes, size, bytes.size - size)
                                if (count <= 0) break
                                size += count
                            }
                            Base64.encodeToString(bytes, 0, size, Base64.NO_WRAP)
                        }
                    }
                    reply.success(JSONObject().put("bytes", script))
                    return@launch
                }
                if (method == "/sources/webdav-secret") {
                    val value = withContext(Dispatchers.IO) {
                        webDav.savedPassword(args.getString("id"), args.getString("url"), args.getString("username"))
                    }
                    reply.success(JSONObject().put("password", value))
                    return@launch
                }
                if (method == "/library/local-permission") {
                    reply.success(JSONObject().put("allowed", host.requestLocalMusicPermission())
                        .put("cache", host.cacheDir.absolutePath))
                    return@launch
                }
                if (method == "/library/enqueue-untagged") {
                    scrape.enqueueUntaggedAfterScan(settings, dao)
                    reply.success(JSONObject())
                    return@launch
                }
                if (method == "/sources/scan-local") {
                    if (args.getBoolean("fresh")) host.requireMusicPermission(args.getString("path"))
                    val count = withContext(Dispatchers.IO) { libraryScanner.request(args) }
                    reply.success(JSONObject().put("count", count))
                    return@launch
                }
                if (method == "/sources/pick-local-directory") {
                    reply.success(JSONObject().put("path", host.pickLocalMusicDirectory().orEmpty()))
                    return@launch
                }
                if (method == "/sources/check-local-directory") {
                    host.requireMusicPermission(args.getString("path"))
                    reply.success(JSONObject())
                    return@launch
                }
                if (method == "/lyrics") {
                    val id = args.getString("songId")
                    val (result, lines) = withContext(Dispatchers.IO) {
                        val path = OnlineTrackSession.find(id)?.path ?: dao.getById(id)?.path
                        val parsed = path?.let { OnlineTrackRef.parse(it) }?.let { onlineMetadata.lyricLines(it) }.orEmpty()
                        JSONObject().put("lines", JSONArray(timedLyricsJson(parsed).toString())) to parsed
                    }
                    if (lines.isNotEmpty() && player.currentSongId == id) {
                        val meta = player.currentMeta
                        DesktopLyricsState.publish(DesktopLyricsSnapshot(id, meta?.title.orEmpty(), meta?.artist,
                            LyricsDocument(lines)))
                    }
                    reply.success(result)
                    return@launch
                }
                if (method == "/cover/current") {
                    val id = args.getString("songId")
                    val artwork = player.currentMeta?.coverUri.takeIf { player.currentSongId == id }
                    reply.success(JSONObject().put("uri", artwork.orEmpty()))
                    return@launch
                }
                if (method == "/cover/system") {
                    reply.success(withContext(Dispatchers.IO) {
                        val raw = Base64.decode(args.optString("data"), Base64.DEFAULT)
                        val png = OverlayNative.decodeSystemThumbnail(args.getString("uri").encodeToByteArray(), raw)
                        png?.let { Base64.encodeToString(it, Base64.NO_WRAP) }.orEmpty()
                    })
                    return@launch
                }
                if (method == "/player/state" &&
                    !host.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                    return@launch reply.failure(PluginFailure("Inactive", "等待返回前台"))
                }
                if (method == "/library/path") {
                    reply.success(JSONObject().put("path", host.getDatabasePath("muses.db").absolutePath))
                    return@launch
                }
                if (method == "/library/ready") {
                    if (startupPermissionsHost?.get() !== host) {
                        startupPermissionsHost = WeakReference(host)
                        observeActivity(host)
                        host.lifecycleScope.launch {
                            host.lifecycle.currentStateFlow.first { it.isAtLeast(Lifecycle.State.RESUMED) }
                            host.requestStartupPermissions()
                        }
                        host.lifecycleScope.launch {
                            getKoin().get<BuiltinLxSourceUpdater>().runPeriodicChecks()
                        }
                    }
                    reply.success(JSONObject())
                    return@launch
                }
                player.connect()
                var sourceNotice = ""
                if (method != "/player/state") {
                    val plan = playerCommand<JsonObject>() {
                        put("method", method)
                        put("current", player.currentSongId)
                        put("duration", player.duration)
                        put("queue", Json.encodeToJsonElement(player.queueSongIds.value))
                        put("modes", Json.encodeToJsonElement(RepeatMode.entries.map { it.wire }))
                        put("args", Json.parseToJsonElement(args.toString()).jsonObject.let { JsonObject(it - "online") })
                    }
                    plan["error"]?.let { error(it.jsonPrimitive.content) }
                    when (plan.getValue("cmd").jsonPrimitive.content) {
                        "source-remove" -> withContext(NonCancellable) {
                            val id = args.getString("id")
                            val removed = if ("online" in plan) {
                                onlineSources.delete(id)
                                dao.getBySource(id).map { it.id }.toSet().also { songRepository.deleteSourceSongs(id) }
                            } else plan.getValue("removed").jsonArray.map { it.jsonPrimitive.content }.toSet()
                            player.removeFromQueue(removed)
                            val snapshot = runCatching { playbackState.removeSongs(removed) }.isSuccess
                            val history = runCatching { Listening.removeSongs(removed) }.isSuccess
                            sourceNotice = playerCommand<String>() {
                                put("method", "notice")
                                put("snapshot", snapshot)
                                put("history", history)
                            }
                        }
                        "play" -> {
                            val id = args.getString("songId")
                            val queue = withContext(Dispatchers.IO) { playbackSongs(args, plan.getValue("saved").jsonPrimitive.boolean) }
                            require(queue.any { it.id == id }) { "歌曲已不在曲库中" }
                            player.play(id, playbackPreferences.applyQuality(queue))
                            check(player.currentSongId == id) { "正在连接播放服务，请重试" }
                            if (args.has("shuffle")) player.setShuffleEnabled(args.getBoolean("shuffle"))
                        }
                        "toggle" -> player.playPause()
                        "clear-error" -> {
                            player.clearPlaybackError()
                            plan["index"]?.let { player.playAtIndex(it.jsonPrimitive.int) }
                        }
                        "queue-add" -> {
                            val id = args.getString("songId")
                            val track = withContext(Dispatchers.IO) { findTrack(id) }
                            player.addToQueue(playbackPreferences.applyQuality(listOf(track)))
                            check(withTimeoutOrNull(2_000) { player.queueSongIds.first { id in it } } != null) { "添加到播放队列失败，请重试" }
                        }
                        "queue-play" -> player.playAtIndex(plan.getValue("index").jsonPrimitive.int)
                        "queue-remove" -> player.removeQueueItemAt(plan.getValue("index").jsonPrimitive.int)
                        "queue-clear" -> player.clearQueueItems()
                        "shuffle" -> player.setShuffleEnabled(args.getBoolean("enabled"))
                        "repeat" -> player.setRepeatMode(RepeatMode.entries[plan.getValue("mode").jsonPrimitive.int])
                        "seek" -> player.seekTo(plan.getValue("position").jsonPrimitive.long)
                        "previous" -> player.skipToPrevious()
                        "next" -> player.skipToNext()
                    }
                }
                val id = player.currentSongId
                val meta = player.currentMeta
                val track = id?.let {
                    JSONObject().put("id", it).put("title", meta?.title).put("artist", meta?.artist)
                        .put("album", meta?.album)
                }
                reply.success(JSONObject().put("songId", id).put("song", track)
                    .put("sourceNotice", sourceNotice)
                    .put("historyRevision", MusesCatalog.historyRevision())
                    .put("queue", JSONArray(player.queueSongIds.value))
                    .put("shuffleEnabled", player.shuffleEnabled)
                    .put("repeatMode", player.repeatMode.wire)
                    .put("isPlaying", player.isPlaying)
                    .put("isBuffering", player.isBuffering)
                    .put("positionMs", player.currentPosition()).put("durationMs", player.duration)
                    .put("playbackError", player.playbackError))
            } catch (e: CancellationException) {
                if (method == "/sources/scan-local") {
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
        require(directoryAllowed(requiredPath, listOf(File(path).canonicalPath))) { "请选择目标音乐文件夹或其上级目录" }
    }
    host.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
    return path
}

private suspend fun authorizeDownloadTarget(host: MyGoActivity, directory: String): Boolean {
    val target = File(directory).canonicalPath
    val roots = host.contentResolver.persistedUriPermissions.filter { it.isWritePermission }
        .mapNotNull { resolveLocalFolderPath(it.uri)?.let { path -> File(path).canonicalPath } }
    return directoryAllowed(target, roots) || withContext(Dispatchers.Main) { pickWritableDownloadDirectory(host, target) != null }
}

private inline fun <reified T> playerCommand(noinline body: JsonObjectBuilder.() -> Unit): T =
    Json.decodeFromString(workflowRaw("playerCommand", body))

private fun directoryAllowed(target: String, roots: List<String>) = playerCommand<Boolean>() {
    put("method", "directory")
    put("target", target)
    put("roots", Json.encodeToJsonElement(roots))
}

internal object MusesCatalog {
    init { System.loadLibrary("mygoapp") }
    external fun initialize(directory: ByteArray)
    external fun historyRevision(): Long
    external fun request(data: ByteArray): ByteArray
}
