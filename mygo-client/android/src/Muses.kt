package dev.mygo

import com.muses.player.core.scrape.HostNotice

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
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.PlaybackStateRepository
import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.timedLyricsJson
import com.muses.player.core.media.playback.Listening
import com.muses.player.core.media.playback.OverlayNative
import com.muses.player.core.media.playback.PlayerConnection
import com.muses.player.core.media.scanner.LocalLibraryScanner
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.clientDispatch
import com.muses.player.core.scrape.PlayerAction
import com.muses.player.core.scrape.PlayerTrack
import com.muses.player.core.scrape.PlayerState
import com.muses.player.core.webdav.WebDavAuthRegistry
import com.muses.player.download.DownloadManager
import com.muses.player.download.HostCommand
import com.muses.player.download.MyGoDownloads
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.feature.shell.di.MyGoCatalog
import com.muses.player.feature.shell.platform.submitUpdateApk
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
import kotlinx.serialization.json.*
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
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

internal val pendingPlaybackSettings = AtomicBoolean(false)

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

private class MusesPlugin : PlatformBridge() {
    private var startupPermissionsHost: WeakReference<MyGoActivity>? = null
    private val recommendations by lazy { RecommendationStorage(settings, syncCredentials) }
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
            HostNotice.OverlaySettings.fail()
        }
        check(Settings.canDrawOverlays(host)) { HostNotice.OverlayPermission.text }
    }

    private suspend fun findTrack(id: String): Song = GoLibrary.playable(id)
        ?: OnlineTrackSession.find(id) ?: search.find(id) ?: favorites.savedOnlineSongs()[id]
        ?: Listening.online(listOf(id)).firstOrNull()?.onlineSong() ?: HostNotice.TrackExpired.fail()

    private suspend fun playbackSongs(args: JSONObject, plan: PlayerAction): List<Song> {
        val ordered = plan.ordered
        val online = args.optJSONArray("online")?.let { raw ->
            OnlineTrackSession.decodeSaved(Json.parseToJsonElement(raw.toString())).associateBy { it.id }
        }.orEmpty()
        val local = GoLibrary.queue(ordered.filterNot { it in online }).associateBy { it.id }
        val saved = if (plan.saved) favorites.savedOnlineSongs() else null
        return ordered.mapNotNull { online[it] ?: local[it] ?: saved?.get(it) }
    }

    private val playerJson = Json { explicitNulls = false }

    override suspend fun dispatch(host: MyGoActivity, cmd: HostCommand): JSONObject {
        suspend fun authorize(target: com.muses.player.core.model.download.DownloadTarget) =
            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)
        suspend fun io(task: suspend () -> JsonObject) = withContext(Dispatchers.IO) { task() }
        val result = cmd.operation.clientDispatch(
            fallback = { io { cmd.shared(onlineSources, downloadQueue, recommendations, true, ::authorize) } },
            onReview = { singleReview.request(cmd.body) }, onScrape = { scrape.request(cmd.body) },
            onPickDirectory = {
                val path = pickWritableDownloadDirectory(host)
                io { downloadQueue.preferences(path?.let { "directory" }, path.orEmpty(), ::authorize) }
            },
            onPlaybackSettings = { key, value ->
                observeActivity(host)
                if (key != null) {
                    if (key == "desktopLyrics" && value == JsonPrimitive(true)) requireDesktopLyricsPermission(host)
                    playbackPreferences.update(key, value, android = true)
                }
                buildJsonObject {}
            },
            onSync = { io { dataSync.request(cmd.body) } },
            onFavorite = { id -> io {
                val song = findTrack(id)
                if ("liked" in cmd.body) favorites.commitSelection(song, cmd.body) else favorites.selectionData(listOf(song))
            } },
            onEnqueue = { id -> io {
                val song = OnlineTrackSession.find(id) ?: search.find(id) ?: favorites.savedOnlineSongs()[id]
                    ?: Listening.online(listOf(id)).firstOrNull()?.onlineSong() ?: HostNotice.TrackRefresh.fail()
                downloadQueue.enqueue(song)
            } },
            onCredential = { action, id, token, password -> io {
                webDav.credential(action, id, token, password)
                buildJsonObject {}
            } },
            onCandidates = { ids -> io { search.favoriteCandidates(ids, favorites) } },
            onOnlineTracks = { io { search.onlineTracks(cmd.body) } },
        )
        return JSONObject(result.toString())
    }

    override suspend fun updateInfo(host: MyGoActivity) = JSONObject().put("version", BuildConfig.VERSION_NAME)
        .put("package", host.packageName).put("filesDir", host.filesDir.absolutePath)

    override suspend fun installUpdate(host: MyGoActivity, name: String): String {
        require(name.matches(Regex("muses-v[0-9]+[.][0-9]+[.][0-9]+(-mi)?[.]apk"))) { HostNotice.PackageName.text }
        val root = File(host.filesDir, "updates").canonicalFile
        val file = File(root, name).canonicalFile
        require(file.parentFile == root && file.isFile) { HostNotice.PackageMissing.text }
        return if (host.packageManager.canRequestPackageInstalls()) {
            withContext(Dispatchers.IO) { submitUpdateApk(host, file) }
            HostNotice.InstallSubmitted.text
        } else {
            host.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${host.packageName}")))
            HostNotice.InstallPermission.text
        }
    }

    override suspend fun syncSecret(host: MyGoActivity) = syncCredentials.getPassword("muses-data-sync").orEmpty()

    override suspend fun pickScript(host: MyGoActivity): String? {
        val uri = host.awaitResult(ActivityResultContracts.OpenDocument(), arrayOf("*/*"))
        return if (uri == null) null else withContext(Dispatchers.IO) {
            val input = requireNotNull(host.contentResolver.openInputStream(uri)) { HostNotice.ScriptRead.text }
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
    }

    override suspend fun webdavSecret(host: MyGoActivity, id: String, url: String, username: String) =
        webDav.savedPassword(id, url, username)

    override suspend fun localPermission(host: MyGoActivity) =
        JSONObject().put("allowed", host.requestLocalMusicPermission()).put("cache", host.cacheDir.absolutePath)

    override suspend fun enqueueUntagged(host: MyGoActivity) = scrape.enqueueUntaggedAfterScan(settings)

    override suspend fun scanLocal(host: MyGoActivity, args: JSONObject): Int {
        if (args.getBoolean("fresh")) host.requireMusicPermission(args.getString("path"))
        return withContext(Dispatchers.IO) { libraryScanner.request(args) }
    }

    override suspend fun pickDirectory(host: MyGoActivity) = host.pickLocalMusicDirectory().orEmpty()
    override suspend fun checkDirectory(host: MyGoActivity, path: String) { host.requireMusicPermission(path) }

    override suspend fun lyrics(host: MyGoActivity, songId: String): JSONObject {
        val (result, lines) = withContext(Dispatchers.IO) {
            val path = OnlineTrackSession.find(songId)?.path ?: GoLibrary.getSong(songId)?.path
            val parsed = path?.let { parseOnlineTrack(it) }?.let { onlineMetadata.lyricLines(it) }.orEmpty()
            JSONObject().put("lines", JSONArray(timedLyricsJson(parsed).toString())) to parsed
        }
        if (lines.isNotEmpty() && player.currentSongId == songId) {
            val meta = player.currentMeta
            DesktopLyricsState.publish(DesktopLyricsSnapshot(songId, meta?.title.orEmpty(), meta?.artist,
                LyricsDocument(lines)))
        }
        return result
    }

    override suspend fun cover(host: MyGoActivity, songId: String) =
        player.currentMeta?.coverUri.takeIf { player.currentSongId == songId }.orEmpty()

    override suspend fun thumbnail(host: MyGoActivity, uri: String, data: String): String {
        val png = OverlayNative.decodeSystemThumbnail(uri.encodeToByteArray(), Base64.decode(data, Base64.DEFAULT))
        return png?.let { Base64.encodeToString(it, Base64.NO_WRAP) }.orEmpty()
    }

    override suspend fun libraryPath(host: MyGoActivity) = host.getDatabasePath("muses.db").absolutePath

    override suspend fun libraryReady(host: MyGoActivity) {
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
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        if (method == "/navigation/playback-settings") {
            return reply.success(JSONObject().put("open", pendingPlaybackSettings.getAndSet(false)))
        }
        fun inactive(notice: HostNotice) = reply.failure(PluginFailure("Inactive", notice.text))
        val host = PluginHost.activity as? MyGoActivity ?: return inactive(HostNotice.Inactive)
        if (method == "/player/state" && !host.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
            return inactive(HostNotice.Background)
        host.lifecycleScope.launch {
            try {
                reply.success(route(host, method, args))
            } catch (e: CancellationException) {
                interrupted(method, args)?.let(::inactive)
                throw e
            } catch (e: Exception) {
                reply.failure(PluginFailure("Muses", HostNotice.Request.detail(e)))
            }
        }
    }

    override suspend fun playback(method: String, args: JSONObject): JSONObject {
        player.connect()
        var sourceNotice = ""
        if (method != "/player/state") {
            val plan = player.planAction(method, JsonObject(Json.parseToJsonElement(args.toString()).jsonObject - "online"))
            plan.error?.let { error(it) }
            when (plan.cmd) {
                "source-remove" -> withContext(NonCancellable) {
                    val id = requireNotNull(plan.source)
                    val removed = if (plan.online) {
                        onlineSources.delete(id)
                        GoLibrary.removeSourceSongs(id)
                    } else plan.removed.toSet()
                    player.removeFromQueue(removed)
                    val snapshot = runCatching { playbackState.removeSongs(removed) }.isSuccess
                    val history = runCatching { Listening.removeSongs(removed) }.isSuccess
                    sourceNotice = HostApi.Media.playerNotice(method = "notice", snapshot = snapshot, history = history)
                }
                "play" -> {
                    val id = requireNotNull(plan.songId)
                    val queue = withContext(Dispatchers.IO) { playbackSongs(args, plan) }
                    require(queue.any { it.id == id }) { HostNotice.SongRemoved.text }
                    player.play(id, playbackPreferences.applyQuality(queue))
                    check(player.currentSongId == id) { HostNotice.Connecting.text }
                    plan.shuffle?.let(player::setShuffleEnabled)
                }
                "queue-add" -> {
                    val id = requireNotNull(plan.songId)
                    val track = withContext(Dispatchers.IO) { findTrack(id) }
                    player.addToQueue(playbackPreferences.applyQuality(listOf(track)))
                    check(withTimeoutOrNull(2_000) { player.queueSongIds.first { id in it } } != null) { HostNotice.EnqueueFailed.text }
                }
                else -> player.applyAction(plan)
            }
        }
        val id = player.currentSongId
        val meta = player.currentMeta
        val state = PlayerState(id, id?.let { PlayerTrack(it, meta?.title, meta?.artist, meta?.album) },
            sourceNotice, MusesCatalog.historyRevision(), player.queueSongIds.value, player.shuffleEnabled,
            player.repeatMode.wire, player.isPlaying, player.isBuffering, player.currentPosition(),
            player.duration, player.playbackError)
        return JSONObject(playerJson.encodeToString(PlayerState.serializer(), state))
    }
}

private suspend fun pickWritableDownloadDirectory(host: MyGoActivity, requiredPath: String? = null): String? {
    val uri = host.awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null
    val path = requireNotNull(resolveLocalFolderPath(uri)) { HostNotice.StorageSelection.text }
    if (requiredPath != null) {
        require(directoryAllowed(requiredPath, listOf(File(path).canonicalPath))) { HostNotice.MusicFolder.text }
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

private fun directoryAllowed(target: String, roots: List<String>) =
    HostApi.Media.playerDirectory(method = "directory", target = target, roots = roots)
