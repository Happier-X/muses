package dev.mygo
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.http.read
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import android.util.Base64
import androidx.activity.result.contract.ActivityResultContracts
import com.muses.player.BuildConfig
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.lxsdk.lyricLines
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.timedLyricsJson
import com.muses.player.core.media.playback.Listening
import com.muses.player.core.media.playback.OverlayNative
import com.muses.player.core.model.Song
import com.muses.player.core.model.download.DownloadTargetKind
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.PlayerAction
import com.muses.player.download.HostCommand
import com.muses.player.download.MyGoDownloads
import com.muses.player.feature.shell.platform.submitUpdateApk
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.*
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import org.json.JSONArray
import org.json.JSONObject

internal class MusesPlugin : PlatformBridge() {
    private val recommendations by lazy { RecommendationStorage(settings, syncCredentials) }
    private val downloadQueue by lazy { MyGoDownloads(downloads, settings) }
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

    private suspend fun recentTrack(id: String) = Listening.online(listOf(id)).firstOrNull()?.onlineSong()

    private suspend fun findTrack(id: String): Song =
        search.lookup(id, favorites, true, "selection") { recentTrack(id) } ?: HostNotice.TrackExpired.fail()

    private suspend fun playbackSongs(args: JSONObject, plan: PlayerAction): List<Song> {
        val ordered = plan.ordered
        val online = args.optJSONArray("online")?.let { raw ->
            OnlineTrackSession.decodeSaved(Json.parseToJsonElement(raw.toString())).associateBy { it.id }
        }.orEmpty()
        val local = GoLibrary.queue(ordered.filterNot { it in online })
        val saved = if (plan.saved) favorites.savedOnlineSongs() else emptyMap()
        val pool = online.values + local + saved.values
        return HostApi.Media.trackOrder(ordered, online.keys.toList(), local.map { it.id }, saved.keys.toList()).map(pool::get)
    }

    override suspend fun dispatch(host: MyGoActivity, cmd: HostCommand): JSONObject {
        suspend fun authorize(target: com.muses.player.core.model.download.DownloadTarget) =
            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)
        suspend fun io(task: suspend () -> JsonObject) = withContext(Dispatchers.IO) { task() }
        val result = cmd.dispatch(onlineSources, { downloadQueue }, recommendations, true,
            { search }, { favorites }, ::recentTrack, { dataSync }, ::authorize,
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
            onCredential = { action, id, token, password ->
                webDav.credential(action, id, token, password)
                buildJsonObject {}
            },
        )
        return JSONObject(result.toString())
    }

    override suspend fun updateInfo(host: MyGoActivity) = JSONObject().put("version", BuildConfig.VERSION_NAME)
        .put("package", host.packageName).put("filesDir", host.filesDir.absolutePath)

    override suspend fun installUpdate(host: MyGoActivity, name: String): String {
        require(HostApi.Storage.updateName(name)) { HostNotice.PackageName.text }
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
            val plan = com.muses.player.core.scrape.http.ReadPlan(8192, scriptLimit + 1, true)
            val bytes = input.use { stream -> plan.read { data, count -> stream.read(data, 0, count) } }
            Base64.encodeToString(bytes, Base64.NO_WRAP)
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

    override suspend fun playback(method: String, args: JSONObject): JSONObject {
        player.connect()
        var sourceNotice = ""
        if (method != playerStatePath) {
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
        return JSONObject(player.snapshot(sourceNotice, MusesCatalog.historyRevision()))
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
