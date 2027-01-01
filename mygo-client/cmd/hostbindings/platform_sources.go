package main

import (
	"os"
	"path/filepath"
)

// 平台适配层随 MyGo 宿主生成，Android 构建只消费生成结果。
var platformSources = map[bool]map[string]string{
	true: {
		"BuiltinLxUpdateWorker.kt": `package com.muses.player

import android.content.Context
import androidx.work.*
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import org.koin.core.component.KoinComponent
import org.koin.core.component.inject
import java.util.concurrent.TimeUnit

/** 有网络时每周检查内置音源；关闭开关时更新器直接跳过。 */
class BuiltinLxUpdateWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params), KoinComponent {
    private val updater: BuiltinLxSourceUpdater by inject()
    override suspend fun doWork(): Result = if (updater.checkIfDue()) Result.success() else Result.retry()

    companion object {
        fun schedule(context: Context) {
            val request = PeriodicWorkRequestBuilder<BuiltinLxUpdateWorker>(7, TimeUnit.DAYS)
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setInitialDelay(7, TimeUnit.DAYS)
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.HOURS)
                .build()
            WorkManager.getInstance(context).enqueueUniquePeriodicWork("builtin-lx-weekly-update", ExistingPeriodicWorkPolicy.KEEP, request)
        }
    }
}
`,
		"MusesApplication.kt": `package com.muses.player

import android.app.Application
import androidx.work.Configuration
import com.muses.player.core.data.log.CrashHandler
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.di.appModules
import org.jaudiotagger.tag.TagOptionSingleton
import org.koin.android.ext.koin.androidContext
import org.koin.core.context.startKoin

const val OPEN_SETTINGS_ACTION = "com.muses.player.OPEN_SETTINGS"

/**
` +
			" * 应用入口（P2a Hilt→Koin：改 `startKoin`，字段注入改懒委托；\n" +
			` * Worker 工厂接线删除，WorkManager 回默认配置——仍经 Configuration.Provider
 * 手动初始化，manifest 保持移除默认 Initializer 不变）。
 */
open class MusesApplication : Application(), Configuration.Provider {

    override fun onCreate() {
        super.onCreate()
        dev.mygo.MusesCatalog.initialize(org.json.JSONObject()
            .put("files", filesDir.absolutePath)
            .put("database", getDatabasePath("muses.db").absolutePath)
            .toString().encodeToByteArray())
        com.muses.player.core.media.playback.Listening.request = { dev.mygo.MusesCatalog.request(it) }
        com.muses.player.core.lyrics.parser.GoLyrics.request = { dev.mygo.MusesCatalog.request(it) }
        com.muses.player.core.scrape.GoMetadata.request = { dev.mygo.MusesCatalog.request(it) }
        // 平台目录初始化：必须在任何可能访问平台目录的功能之前。
        // 修正既有缺陷——PlatformDirs.android.kt 的文档声称「DatabaseModule 装配处调用」，
        // 但全仓从未有调用点（Android 侧此前无消费者）。lxsdk 的音源脚本目录是首个消费者，
        // 未初始化会崩：IllegalArgumentException: initPlatformDirs 未初始化就调用 appDataDir。
        PlatformDirs.initPlatformDirs(filesDir, cacheDir)
        startKoin {
            androidContext(this@MusesApplication)
            modules(appModules)
        }
        // 强制 jaudiotagger 走 Android 分支，避免 StandardArtwork 触发 javax.imageio.ImageIO（Android 不存在）
        try {
            TagOptionSingleton.getInstance().setAndroid(true)
        } catch (_: Throwable) {
            // 兜底：初始化失败不阻断启动，TagWriter 侧已有 SafeArtwork 兜底
        }
        // crash handler 必须最先安装，install 内部已 try-catch，不会把正常启动变成崩溃
        CrashHandler.install(this)
        BuiltinLxUpdateWorker.schedule(this)
    }

    override val workManagerConfiguration: Configuration
        get() = Configuration.Builder().build()
}
`,
		"LocalMusic.kt": `package dev.mygo
import com.muses.player.core.scrape.HostNotice
import android.content.Intent
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import android.net.Uri
import android.os.Environment
import android.provider.DocumentsContract
import java.util.UUID
import kotlinx.coroutines.CompletableDeferred

internal suspend fun MyGoActivity.pickLocalMusicDirectory(): String? {
    val uri = awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null
    val path = requireNotNull(resolveLocalFolderPath(uri)) { HostNotice.SelectStorage.text }
    contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
    return path
}

internal suspend fun <I, O> MyGoActivity.awaitResult(contract: ActivityResultContract<I, O>, input: I): O {
    val result = CompletableDeferred<O>()
    val launcher = activityResultRegistry.register("muses-picker-${UUID.randomUUID()}", contract) {
        result.complete(it)
    }
    try {
        launcher.launch(input)
        return result.await()
    } finally {
        launcher.unregister()
    }
}

/** DocumentsContract 文档 id 转物理路径（externalstorage provider 标准格式）。 */
internal fun resolveLocalFolderPath(treeUri: Uri): String? =
    runCatching {
        com.muses.player.core.scrape.HostApi.Storage.localFolder(
            treeUri.authority,
            DocumentsContract.getTreeDocumentId(treeUri),
            Environment.getExternalStorageDirectory().absolutePath,
        )
    }.getOrNull()

internal fun MyGoActivity.requireMusicPermission(path: String) {
    require(contentResolver.persistedUriPermissions.any {
        it.isReadPermission && resolveLocalFolderPath(it.uri)?.trimEnd('/') == path.trimEnd('/')
    }) { HostNotice.MusicPermission.text }
}
`,
		"Muses.kt": `package dev.mygo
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

    private suspend fun playbackSongs(tracks: JSONObject?, plan: PlayerAction): List<Song> {
        val ordered = plan.ordered
        val online = tracks?.let { Json.decodeFromString<Map<String, Song>>(it.toString()) }.orEmpty()
        val saved = if (plan.saved) favorites.savedOnlineSongs(ordered.toSet()) else emptyMap()
        return GoLibrary.playback(ordered, online, saved, playbackPreferences.preferredQuality())
    }

    override suspend fun dispatch(host: MyGoActivity, cmd: HostCommand): JsonObject {
        suspend fun authorize(target: com.muses.player.core.model.download.DownloadTarget) =
            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)
        suspend fun io(task: suspend () -> JsonObject) = withContext(Dispatchers.IO) { task() }
        return cmd.dispatch(onlineSources, { downloadQueue }, recommendations, true,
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
            val tracks = args.remove("online") as? JSONObject
            val plan = player.planAction(method, Json.parseToJsonElement(args.toString()).jsonObject)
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
                    val queue = withContext(Dispatchers.IO) { playbackSongs(tracks, plan) }
                    require(queue.any { it.id == id }) { HostNotice.SongRemoved.text }
                    player.play(id, queue)
                    check(player.currentSongId == id) { HostNotice.Connecting.text }
                    plan.shuffle?.let(player::setShuffleEnabled)
                }
                "queue-add" -> {
                    val id = requireNotNull(plan.songId)
                    val track = withContext(Dispatchers.IO) { findTrack(id) }
                    player.addToQueue(listOf(playbackPreferences.applyQuality(track)))
                    check(withTimeoutOrNull(2_000) { player.queueSongIds.first { id in it } } != null) { HostNotice.EnqueueFailed.text }
                }
                else -> player.applyAction(plan)
            }
        }
        return JSONObject(player.snapshot(sourceNotice, MusesCatalog.historyRevision(), args.optLong("queueRevision")))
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
`,
		"MusesAudio.kt": `package dev.mygo

import android.content.Context
import android.content.Intent
import android.media.AudioDeviceInfo
import androidx.media3.common.C
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioOutput
import androidx.media3.exoplayer.audio.AudioOutputProvider
import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatConfig
import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatSupport
import androidx.media3.exoplayer.audio.AudioOutputProvider.OutputConfig
import androidx.media3.exoplayer.audio.AudioTrackAudioOutputProvider
import androidx.media3.exoplayer.audio.ForwardingAudioOutputProvider
import com.muses.player.MusesApplication
import com.muses.player.core.media.playback.PlaybackAudioOutput
import java.nio.ByteBuffer

@UnstableApi
class MusesMyGoApplication : MusesApplication(), PlaybackAudioOutput {
    override fun createAudioOutput(context: Context): AudioOutputProvider {
        HostImpl.startHeadless(this)
        return MyGoAudioOutputProvider(context)
    }

    override fun playbackLaunchIntent(context: Context): Intent = Intent(context, MyGoActivity::class.java)
}

@UnstableApi
private class MyGoAudioOutputProvider(context: Context) : ForwardingAudioOutputProvider(
    AudioTrackAudioOutputProvider.Builder(context).build(),
) {
    override fun getFormatSupport(formatConfig: FormatConfig): FormatSupport {
        if (formatConfig.format.sampleMimeType != MimeTypes.AUDIO_RAW) return FormatSupport.UNSUPPORTED
        return super.getFormatSupport(pcmConfig(formatConfig))
    }

    override fun getOutputConfig(formatConfig: FormatConfig): OutputConfig =
        super.getOutputConfig(pcmConfig(formatConfig))

    override fun getAudioOutput(config: OutputConfig): AudioOutput {
        if (config.encoding != C.ENCODING_PCM_16BIT) {
            throw AudioOutputProvider.InitializationException()
        }
        return MyGoAudioOutput(config)
    }

}

@UnstableApi
private class MyGoAudioOutput(config: OutputConfig) : PcmOutput(config) {
    private val channels = config.channelMask.countOneBits()
    private val listeners = mutableSetOf<AudioOutput.Listener>()
    private var reportedAdvance = false
    private val scratch by lazy { ByteBuffer.allocateDirect(stagingSize) }

    override val handle = MusesPcm.open(config.sampleRate, channels).also { id ->
        if (id == 0L) throw AudioOutputProvider.InitializationException()
    }

    override fun write(buffer: ByteBuffer, encodedAccessUnitCount: Int, presentationTimeUs: Long): Boolean {
        if (!buffer.hasRemaining()) return true
        val offset = buffer.position()
        val written = if (buffer.isDirect) {
            MusesPcm.write(handle, buffer, offset, buffer.remaining())
        } else {
            val count = minOf(scratch.capacity(), buffer.remaining()).let { it - it % frameBytes }
            val view = buffer.duplicate()
            view.limit(offset + count)
            scratch.clear()
            scratch.put(view)
            MusesPcm.write(handle, scratch, 0, count)
        }
        if (written < 0) throw AudioOutput.WriteException(-1, false)
        buffer.position(offset + written)
        return !buffer.hasRemaining()
    }

    override fun flushed() { reportedAdvance = false }

    override fun released() {
        listeners.toList().forEach { it.onReleased() }
        listeners.clear()
    }

    override fun getPositionUs(): Long {
        val position = MusesPcm.positionUs(handle)
        if (position > 0 && !reportedAdvance) {
            reportedAdvance = true
            listeners.toList().forEach { it.onPositionAdvancing(System.currentTimeMillis() - position / 1000) }
        }
        return position
    }

    override fun addListener(listener: AudioOutput.Listener) { listeners.add(listener) }
    override fun removeListener(listener: AudioOutput.Listener) { listeners.remove(listener) }
}
`,
	},
	false: {
		"DesktopLyricsOverlay.kt": `package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostNotice
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.PixelFormat
import android.hardware.input.InputManager
import android.os.*
import android.provider.Settings
import android.view.*
import android.view.accessibility.AccessibilityManager
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.encodeForPlayback
import kotlinx.coroutines.*
import com.muses.player.core.scrape.*

@androidx.annotation.Keep
open class SystemThumbnailDecoder {
    // 供 Go 调用。仅在需要系统内容权限、原生降采样或特殊格式解码时进入。
    fun decodeSystemThumbnail(uri: ByteArray, raw: ByteArray): ByteArray? = runCatching {
        fun decode(options: android.graphics.BitmapFactory.Options): Bitmap? {
            if (raw.isNotEmpty()) return android.graphics.BitmapFactory.decodeByteArray(raw, 0, raw.size, options)
            val context = org.koin.core.context.GlobalContext.get().get<Context>()
            val source = android.net.Uri.parse(uri.decodeToString())
            require(source.scheme == "content")
            return context.contentResolver.openInputStream(source)?.use {
                android.graphics.BitmapFactory.decodeStream(it, null, options)
            }
        }
        val opts = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
        decode(opts)
        opts.inSampleSize = OverlayNative.sample(opts.outWidth, opts.outHeight)
        require(opts.inSampleSize > 0)
        opts.inJustDecodeBounds = false
        val image = decode(opts) ?: return@runCatching null
        try {
            val bytes = java.io.ByteArrayOutputStream()
            check(image.compress(Bitmap.CompressFormat.PNG, 100, bytes))
            bytes.toByteArray()
        } finally {
            image.recycle()
        }
    }.getOrNull()
}

/** 由播放服务持有，不获取焦点；关闭或服务停止时立即移除窗口。 */
class DesktopLyricsOverlay(private val context: Context, private val onClose: () -> Unit,
    private val onLock: () -> Unit, private val onPrevious: () -> Unit,
    private val onPlayPause: () -> Unit, private val onNext: () -> Unit,
    private val onColor: (Long) -> Unit, private val onFontSize: (Int) -> Unit) {
    private val manager = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager
    private val preferences = context.getSharedPreferences("desktop_lyrics_window", Context.MODE_PRIVATE)
    private val handler = Handler(Looper.getMainLooper())
    private val renderer = CoroutineScope(Dispatchers.Default.limitedParallelism(1))
    private var preparation: Job? = null
    private var view: Surface? = null
    private var params: WindowManager.LayoutParams? = null
    private var anchorY = 0
    private var locked = false
    private var controls = OverlayControls(false, false, 0, 22)
    private var accent = 0
    private var color = 0L
    private var page: DesktopLyricsSnapshot? = null
    private var service: DesktopLyricsSnapshot? = null
    private var session = 0L
    private var revision = 0L
    private var generation = 0L
    private fun changeControls(action: String, size: Int = controls.size) {
        controls = HostApi.Media.overlayControls(actionName = action, visible = controls.visible, editing = controls.editing, size = size)
    }
    private val hideControls = Runnable { changeControls("hide"); refresh() }

    fun setAccentColor(argb: Int?) { accent = argb ?: 0; refresh() }
    fun setStyle(size: Int, color: Long) {
        changeControls("resize", size)
        this.color = color
        refresh()
    }
    fun setLocked(value: Boolean) {
        if (locked == value) return
        locked = value
        handler.removeCallbacks(hideControls)
        params?.let { applyLock(it); view?.let { v -> manager.updateViewLayout(v, it) } }
        hideControls.run()
    }

    private fun applyLock(layout: WindowManager.LayoutParams) {
        layout.flags = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
            if (locked) WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE else 0
        layout.alpha = if (!locked) 1f else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S)
            context.getSystemService(InputManager::class.java).maximumObscuringOpacityForTouch else 0.8f
    }

    private fun scheduleHide() {
        handler.removeCallbacks(hideControls)
        if (controls.timeout == 0) return
        val timeout = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q)
            context.getSystemService(AccessibilityManager::class.java).getRecommendedTimeoutMillis(controls.timeout,
                AccessibilityManager.FLAG_CONTENT_CONTROLS or AccessibilityManager.FLAG_CONTENT_TEXT or AccessibilityManager.FLAG_CONTENT_ICONS)
        else controls.timeout
        handler.postDelayed(hideControls, timeout.toLong())
    }

    suspend fun update(id: String, shared: DesktopLyricsSnapshot?, fallback: DesktopLyricsSnapshot,
        position: Long, translation: Boolean, playing: Boolean, current: () -> Boolean) {
        if (!Settings.canDrawOverlays(context)) { hide(); return }
        val now = SystemClock.uptimeMillis()
        if (page != shared || service != fallback || session == 0L) {
            val token = generation
            var pending = 0L
            try {
                withContext(Dispatchers.Default) {
                    pending = OverlayNative.open(fallback.encodeForPlayback(id), shared?.encodeForPlayback(id) ?: byteArrayOf(), notification = false)
                }
                if (token != generation || !current()) return
                check(pending != 0L) { HostNotice.OverlayRead.text }
                if (session != 0L) OverlayNative.release(session)
                session = pending
                pending = 0L
                page = shared
                service = fallback
            } finally {
                if (pending != 0L) OverlayNative.release(pending)
            }
        }
        refresh(position, now, playing, translation)
    }

    private fun refresh(position: Long = 0L, now: Long = -1L, playing: Boolean = false, translation: Boolean = false) {
        val handle = session
        if (handle == 0L) return
        val m = context.resources.displayMetrics
        val next = OverlayNative.update(handle, position, now, playing, translation, params?.width ?: 0,
            m.widthPixels, m.density, m.scaledDensity, controls.size, color, accent, controls.visible, controls.editing)
        if (next < 0L) view?.invalidate()
        if (next <= 0L) return
        revision = next
        preparation?.cancel()
        preparation = renderer.launch {
            var frameId = 0L
            try {
                val bytes = OverlayNative.prepare(handle, next)
                if (bytes.isEmpty()) return@launch
                val frame = workflowJson.decodeFromString(OverlayLayout.serializer(), bytes.decodeToString())
                frameId = frame.ID
                withContext(Dispatchers.Main.immediate) {
                    if (session == handle && revision == next && Settings.canDrawOverlays(context)) {
                        install(frame)
                        frameId = 0
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                android.util.Log.w("Muses", HostNotice.OverlayUpdate.text, e)
                withContext(Dispatchers.Main.immediate) { hide() }
            } finally {
                if (frameId != 0L) OverlayNative.release(frameId)
            }
        }
    }

    private fun install(frame: OverlayLayout) {
        val metrics = context.resources.displayMetrics
        val width = frame.Width
        val height = frame.Height
        val current = view ?: Surface()
        val layout = params ?: WindowManager.LayoutParams(width, height,
            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT).apply {
            gravity = Gravity.TOP or Gravity.LEFT
            x = preferences.getInt("x", (12 * metrics.density).toInt())
            anchorY = preferences.getInt("y", (metrics.heightPixels * 0.18f).toInt())
        }
        layout.width = width
        layout.height = height
        place(layout, layout.x, anchorY, width, height)
        applyLock(layout)
        if (view == null) manager.addView(current, layout) else manager.updateViewLayout(current, layout)
        view = current
        params = layout
        current.bind(frame)
    }

    private fun place(layout: WindowManager.LayoutParams, x: Int, y: Int, w: Int, h: Int) {
        val screen = context.resources.displayMetrics
        val position = PlaybackNative.overlayPosition(x, y, w, h, screen.widthPixels, screen.heightPixels)
        layout.x = (position ushr 32).toInt()
        layout.y = position.toInt()
    }

    private fun action(name: String, value: Long) {
        when (name) {
            "toggle", "style" -> { changeControls(name); refresh() }
            "close" -> { hide(); onClose() }
            "lock" -> { setLocked(true); onLock() }
            "prev" -> onPrevious()
            "play" -> onPlayPause()
            "next" -> onNext()
            "color" -> onColor(value)
            "size" -> onFontSize(value.toInt())
        }
        scheduleHide()
    }

    // Android 只承载透明位图、系统无障碍点击区域和窗口拖动。
    private inner class Surface : OverlayView(this@DesktopLyricsOverlay.context) {
        var frameId = 0L
        private var animated = false
        private lateinit var bitmap: Bitmap
        init { setWillNotDraw(false) }

        fun bind(frame: OverlayLayout) {
            if (frameId != 0L) OverlayNative.release(frameId)
            frameId = frame.ID
            animated = frame.Animated
            val w = frame.Width
            val h = frame.Height
            if (!::bitmap.isInitialized || bitmap.width != w || bitmap.height != h) {
                bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
            }
            bindControls(frame, this@DesktopLyricsOverlay::action)
            invalidate()
        }

        override fun onDraw(canvas: Canvas) {
            if (frameId == 0L) return
            OverlayNative.paint(frameId, bitmap, SystemClock.uptimeMillis())
            canvas.drawBitmap(bitmap, 0f, 0f, null)
            if (animated) postInvalidateDelayed(30L)
        }

        override fun dispatchTouchEvent(event: MotionEvent): Boolean {
            val layout = params ?: return false
            val touch = handle(event, layout)
            if (touch.begin) this@DesktopLyricsOverlay.handler.removeCallbacks(hideControls)
            if (touch.move) {
                layout.x = touch.x
                layout.y = touch.y
                anchorY = layout.y
                manager.updateViewLayout(this, layout)
            }
            if (touch.save) preferences.edit().putInt("x", layout.x).putInt("y", anchorY).apply()
            if (touch.end) scheduleHide()
            return true
        }
    }

    fun hide() {
        preparation?.cancel()
        handler.removeCallbacks(hideControls)
        view?.let {
            runCatching { manager.removeViewImmediate(it) }
            it.releaseInput()
            if (it.frameId != 0L) OverlayNative.release(it.frameId)
        }
        view = null
        params = null
        generation++
        if (session != 0L) OverlayNative.release(session)
        session = 0L
        page = null
        service = null
        controls = controls.copy(visible = false, editing = false, timeout = 0)
    }
}
`,
		"Listening.kt": `package com.muses.player.core.media.playback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.NativeApi

import android.os.SystemClock
import android.util.Log
import com.muses.player.core.model.playback.RecentPlayEntry
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*
import java.util.TimeZone

/** 只传递 Media3 事件和本地时区，播放记录的读写、计时、去重与合并由 Go 处理。 */
object Listening {
    lateinit var request: (ByteArray) -> ByteArray
    private val events = Dispatchers.IO.limitedParallelism(1)

    suspend fun online(ids: Collection<String>): List<RecentPlayEntry> =
        if (ids.isEmpty()) emptyList() else withContext(Dispatchers.IO) {
            NativeApi.listenOnline(send = request, ids = ids.toList()).orEmpty()
        }

    suspend fun removeSongs(ids: Collection<String>) = withContext(events) {
        check(NativeApi.listenRemove(send = request, ids = ids.toList()))
    }

    suspend fun event(action: String, playing: Boolean = false, requested: Boolean = false, entry: RecentPlayEntry? = null) {
        val elapsed = SystemClock.elapsedRealtime()
        withContext(events) {
            val offset = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000
            if (!NativeApi.listenEvent(send = request, action = action, playing = playing, requested = requested, elapsedMs = elapsed, offsetMinutes = offset, entry = entry)) Log.w("Muses", HostNotice.ListeningWrite.text)
        }
    }
}
`,
		"MediaNotificationActions.kt": `package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import android.content.Context
import android.provider.Settings
import android.widget.Toast
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.MediaSession
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

/** 通知按钮只读取权威歌曲信息，避免把通知歌词当作歌曲标题收藏。 */
@UnstableApi
internal class MediaNotificationActions(
    private val context: Context,
    private val scope: CoroutineScope,
    private val favorites: FavoriteSongsStore,
    private val songs: SongRepository,
    private val settings: SettingsRepository,
) : MediaCallback(scope) {
    private val currentSong = MutableStateFlow<Song?>(null)
    private suspend fun favoriteDecision(song: Song) = withContext(Dispatchers.IO) {
        val path = context.getDatabasePath("muses.db").absolutePath.encodeToByteArray()
        val snapshot = favorites.selectionData(listOf(song)).toString().encodeToByteArray()
        val reply = PlaybackNative.notificationFavorite(path, snapshot)
        if (reply.isEmpty()) null else Json.parseToJsonElement(reply.decodeToString()).jsonObject
    }

    fun bind(session: MediaSession) {
        val ids = MutableStateFlow(session.player.currentMediaItem?.mediaId)
        session.player.addListener(object : Player.Listener {
            override fun onEvents(player: Player, events: Player.Events) {
                ids.value = player.currentMediaItem?.mediaId
            }
        })
        scope.launch {
            combine(ids, OnlineTrackSession.changes) { id, _ -> id to id?.let { OnlineTrackSession.find(it) } }
                .distinctUntilChanged()
                .collectLatest { (id, online) ->
                    currentSong.value = null
                    currentSong.value = id?.let { songs.getSong(it) ?: online }
                }
        }
        scope.launch {
            val library = GoLibrary.changes
            combine(currentSong, favorites.changes, library, settings.desktopLyricsEnabled) { song, _, _, lyrics ->
                val state = song?.let { favoriteDecision(it) }
                val buttons = HostApi.Media.mediaButtons(state = state ?: JsonNull, enabled = lyrics)
                buttons.map(NotificationBindings::button)
            }.collect { session.setMediaButtonPreferences(it) }
        }
    }

    override suspend fun toggle(session: MediaSession, lyrics: Boolean, id: String?): Int {
        fun current() = session.player.currentMediaItem?.mediaId == id
        val enabled = lyrics && settings.desktopLyricsEnabled.first()
        val song = if (lyrics || id == null) null else songs.getSong(id) ?: OnlineTrackSession.find(id)
        val state = song?.takeIf { current() }?.let { favoriteDecision(it) }
        val plan = HostApi.Media.mediaToggle(lyrics, enabled, lyrics && Settings.canDrawOverlays(context), current(), state ?: JsonNull)
        plan.message?.let(::showMessage)
        return plan.applyEffects({ settings.setDesktopLyricsEnabled(it) }) {
            favorites.commitSelection(requireNotNull(song), requireNotNull(state)).getValue("committed").jsonPrimitive.boolean
        }
    }

    override fun failure(error: Exception) {
        android.util.Log.w("MediaNotificationActions", HostNotice.NotificationAction.text, error)
        showMessage(HostNotice.Retry.text)
    }

    private fun showMessage(message: String) = Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
}
`,
		"OnlineResolvingDataSourceFactory.kt": `package com.muses.player.core.media.playback

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.model.online.parseOnlineTrack

import android.net.Uri
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.ResolvingDataSource
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.core.model.online.OnlinePlaybackHttp
import java.io.IOException
import java.io.InterruptedIOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull

/**
` +
			" * 在线曲目直链解析数据源：MediaItem 保留 `muslx://` 引用，\n" +
			` * 在 **DataSource 真正打开时才**换取 HTTP 直链。
 *
 * ## 为什么必须这样做（而不是入队前批量解析）
 * 初版实现在入队前对**整队**逐首解析，实测 20 首队列需串行等待约 30 秒才开始播放
 * （每首含一次脚本调用 + 一次网络请求），用户点播放后长期无反应 = 功能不可用。
 * 且在线直链**带时效签名**，预解析的地址在真正播到时可能已失效。
 *
 * 交给 Media3 的 [ResolvingDataSource] 后：
 * - 点播放立即出声（只为当前曲解析一次）；
 * - 切歌/重试/拖动时按需解析，每次 open 都是新鲜直链，天然规避过期；
` +
			" * - 队列语义与本地曲目完全一致（MediaItem 仍持有稳定 `muslx://` 标识）。\n" +
			` *
` +
			" * 线程：`resolveDataSpec` 在 Media3 的加载线程调用（非主线程），\n" +
			` * 故可用 [runBlocking] 桥接 suspend 解析器；带超时兜底避免加载线程被脚本挂死。
 */
class OnlineResolvingDataSourceFactory(
    private val upstreamFactory: DataSource.Factory,
    private val resolver: OnlineTrackResolver,
    /** 单次解析超时；超时视为打开失败，交 Media3 播放错误链处理 */
    private val resolveTimeoutMs: Long = 60_000L,
    /** 解析失败/超时的上报（供 R2 埋点） */
    private val onResolveError: (trackUri: String, error: Throwable?) -> Unit = { _, _ -> },
) : DataSource.Factory {

    override fun createDataSource(): DataSource =
        ResolvingDataSource(upstreamFactory.createDataSource()) { dataSpec ->
            val trackUri = dataSpec.uri.toString()
            val ref = parseOnlineTrack(trackUri) ?: return@ResolvingDataSource dataSpec
            val resolved = try {
                runBlocking { withTimeoutOrNull(resolveTimeoutMs) { resolver.resolve(ref) } }
            } catch (e: InterruptedException) {
                // Media3 取消加载会中断线程；保留中断语义，不作为音源故障上报。
                Thread.currentThread().interrupt()
                throw InterruptedIOException(HostNotice.StreamInterrupted.text).apply { initCause(e) }
            } catch (e: CancellationException) {
                throw InterruptedIOException(HostNotice.StreamCancelled.text).apply { initCause(e) }
            } catch (e: Exception) {
                onResolveError(trackUri, e)
                throw IOException("在线音源直链解析失败：${HostNotice.Unknown.detail(e)}", e)
            }
            if (resolved == null) {
                val timeout = IOException("在线音源直链解析超时（${resolveTimeoutMs} ms）")
                onResolveError(trackUri, timeout)
                throw timeout
            }
            dataSpec.withUri(Uri.parse(resolved.url))
                .withRequestHeaders(OnlinePlaybackHttp.requestHeaders(dataSpec.httpRequestHeaders))
        }
}
`,
		"OnlineSessionLyricsLoader.kt": `package com.muses.player.core.media.playback

import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.lyrics.hasPreciseDesktopLyrics
import com.muses.player.core.lyrics.model.LyricsDocument
import com.muses.player.core.lyrics.model.storedLyricDocument
import com.muses.player.core.lyrics.parser.LxLyricParser
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackLyrics
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** 播放服务独立加载在线歌词；页面已解析的文档优先，脚本缓存晚到时有限重试。 */
internal class OnlineSessionLyricsLoader(
    private val resolveLyrics: suspend (OnlineTrackRef) -> OnlineTrackLyrics?,
    private val matchLyrics: suspend (Song) -> LyricsDocument?,
    private val sharedLyrics: (String) -> LyricsDocument? = { id ->
        DesktopLyricsState.snapshot.value.takeIf { it.songId == id }?.document
    },
) {
    suspend fun load(song: Song, publish: suspend (LyricsDocument) -> Unit) {
        val ref = parseOnlineTrack(song.path) ?: return
        var selected = withContext(Dispatchers.Default) {
            storedLyricDocument(song.lyrics, song.lyricsFormat?.wire)
        }
        selected?.let { publish(it) }
        if (selected?.hasPreciseDesktopLyrics() == true) return
        fun precision(doc: LyricsDocument?) = doc?.let { if (it.hasPreciseDesktopLyrics()) "precise" else "line" }
        val delays = HostApi.Search.lyricPlanDelays()
        for ((attempt, wait) in delays.withIndex()) {
            if (wait > 0) delay(wait)
            val shared = sharedLyrics(song.id)?.takeIf { it.lines.isNotEmpty() }
            fun step(phase: String, script: LyricsDocument? = null, match: LyricsDocument? = null) =
                HostApi.Search.lyricStep(attempt = attempt, selected = precision(selected), shared = precision(shared),
                    script = precision(script), matched = precision(match), phase = phase)
            val first = step("shared")
            if (first.publish == "shared") {
                selected = requireNotNull(shared)
                publish(shared)
            }
            if (first.done) return
            val raw = optional(first.timeout) { resolveLyrics(ref) }
            val script = withContext(Dispatchers.Default) {
                raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }
            }?.takeIf { it.lines.isNotEmpty() }
            val next = step("script", script)
            if (next.publish == "script") publish(requireNotNull(script))
            val match = if (next.match) optional(next.timeout) { matchLyrics(song) } else null
            val result = step("finish", script, match)
            selected = when (result.publish) {
                "selected" -> selected
                "matched" -> match
                else -> script
            }
            selected?.let { publish(it) }
            if (result.done) return
        }
    }

    private suspend fun <T> optional(timeout: Long, fetch: suspend () -> T?) = try {
        withTimeoutOrNull(timeout) { fetch() }
    } catch (e: CancellationException) { throw e }
    catch (_: Exception) { null }

}
`,
		"PlaybackAudioOutput.kt": `package com.muses.player.core.media.playback

import android.content.Context
import android.content.Intent
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioOutputProvider

/** 由应用变体提供 PCM 输出，媒体会话和播放控制继续由共享服务管理。 */
@UnstableApi
interface PlaybackAudioOutput {
    fun createAudioOutput(context: Context): AudioOutputProvider
    fun playbackLaunchIntent(context: Context): Intent
}
`,
		"PlaybackQueueOrder.kt": `@file:Suppress("UnsafeOptInUsageError")

package com.muses.player.core.media.playback

import androidx.media3.common.C
import androidx.media3.common.Player
import androidx.media3.common.Timeline

/** 按实际播放顺序返回媒体索引；关闭循环遍历，保证每个队列项只出现一次。 */
internal fun Timeline.playbackQueueIndices(shuffleEnabled: Boolean): List<Int> = mapPlaybackQueue(shuffleEnabled) { it }

// 只把实际顺序中的相邻位置交给 Go 选择方向，首尾按原有循环规则连接。
internal fun Timeline.skipOrder(current: Int, shuffle: Boolean): List<Int> {
    if (windowCount <= 1) return emptyList()
    if (current !in 0 until windowCount) return playbackQueueIndices(shuffle)
    val previous = getPreviousWindowIndex(current, Player.REPEAT_MODE_ALL, shuffle)
    val next = getNextWindowIndex(current, Player.REPEAT_MODE_ALL, shuffle)
    if (previous == C.INDEX_UNSET || next == C.INDEX_UNSET) return playbackQueueIndices(shuffle)
    return listOf(previous, current, next)
}

internal inline fun <T> Timeline.mapPlaybackQueue(shuffleEnabled: Boolean, item: (Int) -> T): List<T> = buildList(windowCount) {
    var index = getFirstWindowIndex(shuffleEnabled)
    while (index != C.INDEX_UNSET && size < windowCount) {
        add(item(index))
        index = getNextWindowIndex(index, Player.REPEAT_MODE_OFF, shuffleEnabled)
    }
}
`,
		"PlaybackService.kt": `package com.muses.player.core.media.playback
import com.muses.player.core.model.playback.PlayerConfig
import com.muses.player.core.model.playback.RepeatMode
import com.muses.player.core.data.repository.restoreOnlineSongs
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.MediaTitle
import com.muses.player.core.scrape.RecoveryInput
import com.muses.player.core.scrape.RecoveryDecision
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import android.app.Notification
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.cache.CacheDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import androidx.media3.datasource.cache.SimpleCache
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.repository.PlaybackStateRepository
import com.muses.player.core.model.playback.toRecentPlayEntry
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.tag.AudioTagReader
import com.muses.player.core.lyrics.hasPreciseDesktopLyrics
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.encodeForNotification
import com.muses.player.core.lyrics.DesktopLyricsState
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import com.muses.player.core.lyrics.matchDocument
import com.muses.player.core.lyrics.model.LyricsDocument
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import com.muses.player.core.webdav.STREAMING_OKHTTP_QUALIFIER
import okhttp3.OkHttpClient
import org.koin.android.ext.android.inject
import org.koin.android.ext.android.getKoin
import org.koin.core.qualifier.named

/**
 * 播放服务：Media3 MediaSessionService。
 * 持有 ExoPlayer，自动处理通知/媒体按钮/音频焦点/蓝牙断连暂停。
 *
` +
			" * P2a Hilt→Koin：`@AndroidEntryPoint` + `@Inject` 字段改 Koin 懒委托（Service 是 Context，直接 `inject()`）。\n" +
			` */
@UnstableApi
class PlaybackService : MediaSessionService() {

    private var mediaSession: MediaSession? = null

    /** 流播专用客户端：只带 WebDAV 认证 interceptor，不施加 4 rps 限流（见 [STREAMING_OKHTTP_QUALIFIER]） */
    private val okHttpClient: OkHttpClient by inject(named(STREAMING_OKHTTP_QUALIFIER))

    /** Media3 流播磁盘缓存：探测性重复 Range 请求命中本地不再发网络（防网关限流） */
    private val playbackCache: SimpleCache by inject()

    private val playbackStateRepository: PlaybackStateRepository by inject()
    private val errorLogStore: ErrorLogStore by inject()
    private val audioTagReader: AudioTagReader by inject()
    private val songRepository: SongRepository by inject()
    private val settingsRepository: com.muses.player.core.data.repository.SettingsRepository by inject()

    private var saveJob: kotlinx.coroutines.Job? = null
    private var desktopLyricsOverlay: DesktopLyricsOverlay? = null

    // ── 通知歌词模式 ──
    /** 原始元数据（切歌时快照；开启歌词模式后不从 player.currentMediaItem 读，防脏读） */
    private var original: MediaTitle? = null
    /** 当前曲歌词行缓存（解析一次，position 轮询只做二分查找） */
    private var notificationSession = 0L
    /** 当前曲歌词 LRC 全文原样（随 [SessionLyricsBridge] 注入平台会话 LYRICS key） */
    private var lyricsRaw: String? = null
    private var onlineNotificationLyricsJob: kotlinx.coroutines.Job? = null
    private var onlineNotificationDocument: com.muses.player.core.lyrics.model.LyricsDocument? = null
    /** 歌词模式已写入当前曲的替换 metadata（值相等即本轮跳过 replaceMediaItem） */
    private var appliedLyricMetadata: androidx.media3.common.MediaMetadata? = null
    private var appliedLyricIndex = -1
    /** 流媒体标签晚到后可能重新覆盖会话，限制重新写入频率。 */
    private var lastLyricReassertAt = 0L
    /** 仅真正切歌才清理歌词状态，歌词替换本身也可能触发转场事件。 */
    private var transitionSongId: String? = null
    private val hasMedia = MutableStateFlow(false)
    private val playingNow = MutableStateFlow(false)

    // ExoPlayer 强制主线程访问（player-accessed-on-wrong-thread 崩溃防护），
    // 服务生命周期本就在主线程；曲库/DataStore 挂起调用内部自行切 IO
    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    override fun onCreate() {
        super.onCreate()

        val okHttpFactory = OkHttpDataSource.Factory(okHttpClient)
        // 在线音源：muslx:// → HTTP 直链的换取放在**缓存内层**。
        // 这样缓存键是稳定的 muslx:// 标识（而非每次都变的签名 URL），重播可命中缓存；
        // 解析发生在真正 open 时，点播放立即出声、切歌按需解析，天然规避直链过期。
        val onlineResolver = runCatching {
            org.koin.core.context.GlobalContext.get().getOrNull<com.muses.player.core.model.online.OnlineTrackResolver>()
        }.getOrNull()
        val networkFactory: DataSource.Factory = if (onlineResolver == null) {
            okHttpFactory
        } else {
            OnlineResolvingDataSourceFactory(
                upstreamFactory = okHttpFactory,
                resolver = onlineResolver,
                onResolveError = { uri, e ->
                    errorLogStore.log(
                        ErrorLogStore.Level.WARN, "Playback",
                        "在线直链解析失败（DataSource 打开期）uri=${uri.take(60)}：${e?.message}",
                        e,
                    )
                },
            )
        }
        // CacheDataSource 边播边缓存：首次播放仍立即出声，但 ExoPlayer 对未知时长 mp3/flac 的
        // 探测性重复打开会命中本地缓存不再发网络请求，避免触发网关（Cloudflare）限流；
        // 出错时回落上游不阻断播放。file:// 由 DefaultDataSource 外层分派，不经缓存。
        val player = PlayerBindings.create(this, playbackCache, networkFactory, application as PlaybackAudioOutput)
        serviceScope.launch {
            settingsRepository.audioFocusEnabled.distinctUntilChanged().collect { enabled ->
                player.setAudioAttributes(PlayerBindings.attributes, enabled)
            }
        }
        // 注：media3 1.11 无 Player.setPreloadItems（相邻预加载 API 在 1.13+），默认不会预加载整队列；
        // 真正触发 429 的是流播 Range 被 4 rps 限流饿死，已通过流播专用 client（named streamingOkHttp）剥离限流解决。
        // 若实测恢复队列（465 首）一次性 prepare 仍发全列请求，再改为「只 prepare 当前曲 + 下一首」分批加载。

        // 通知卡片点击回应用：Media3 通知的 contentIntent 取自 sessionActivity，
        // 缺省 null 即点击无反应（小米等：别家点卡片回应用，我方无反应即此缺口）。
        // 本版 setSessionActivity 不接受 null，取不到启动意图时保持缺省（行为不变，不崩溃）。
        val notificationActions = MediaNotificationActions(this, serviceScope, getKoin().get(), songRepository, settingsRepository)
        val sessionBuilder = MediaSession.Builder(this, player).setCallback(notificationActions)
        buildSessionActivity()?.let { sessionBuilder.setSessionActivity(it) }
        mediaSession = sessionBuilder.build()
        notificationActions.bind(checkNotNull(mediaSession))

        // 09-07 定案：媒体通知口径 = 上面标题、下面艺术家，专辑不进通知（与迷你条窄屏形态一致）；
        // media3 1.11 默认行为相同，此处显式锁定防止后续升级改默认值。MediaMetadata.albumTitle
        // 保留不删——蓝牙/车载（AVRCP）仍需要专辑名。
        // 口径 provider：标题/艺术家显式锁定（与迷你条窄屏形态一致，防升级改默认值）
        setMediaNotificationProvider(PlayerBindings.notifications(this, ::decorateFocusNotification))

        player.addListener(persistenceListener)
        hasMedia.value = player.currentMediaItem != null
        playingNow.value = player.isPlaying
        // 09-07 通知歌词模式：监听开关 + 歌词 + 播放位置，动态替换 MediaMetadata
        startNotificationLyricsMonitoring(player)
        startDesktopLyricsMonitoring(player)
        // ExoPlayer 只能在主线程访问：恢复流程在后台查库，player 操作投递主线程
        val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())
        serviceScope.launch {
            val initial = playerConfig(player)
            val config = playbackStateRepository.readConfig()
            applyRestoredConfig(player, config, initial)
            restoreFromSnapshot(player) { block -> mainHandler.post { block() } }
        }
        // 听歌统计：播放中按节拍结算已播时长（暂停即结算、恢复才起新段），统计页据此近似实时刷新；
        // 一个节拍内的未落盘量在服务销毁时由 flush 兜底
        serviceScope.launch {
            while (true) {
                if (!playingNow.value) playingNow.first { it }
                kotlinx.coroutines.delay(PlayerBindings.checkpoint)
                if (playingNow.value) Listening.event("checkpoint")
            }
        }
    }

    /**
     * 冷启动恢复（规格书 = queue.ts loadQueueData + session.ts loadPlaybackSession）：
     * 应用配置 → 按快照重建队列（已被曲库删除的歌曲自然过滤）→ seekTo 上次进度。
     * 只恢复不自动播放（playWhenReady 保持 false）。
     */
    private var lastConfig: PlayerConfig? = null
    private fun playerConfig(player: Player) = PlayerConfig(
        repeatMode = if (player.repeatMode == Player.REPEAT_MODE_ONE) RepeatMode.ONE else RepeatMode.ALL,
        shuffleEnabled = player.shuffleModeEnabled,
    )

    private fun applyRestoredConfig(player: Player, config: PlayerConfig, initial: PlayerConfig) {
        // 读取期间用户已经切换的模式优先。两项都恢复后才允许写回。
        val current = playerConfig(player)
        val restore = PlaybackNative.restoreConfig(initial.repeatMode == RepeatMode.ONE, initial.shuffleEnabled,
            current.repeatMode == RepeatMode.ONE, current.shuffleEnabled)
        if (restore and 1 != 0) {
            player.repeatMode = if (config.repeatMode == RepeatMode.ONE) Player.REPEAT_MODE_ONE else Player.REPEAT_MODE_ALL
        }
        if (restore and 2 != 0) player.shuffleModeEnabled = config.shuffleEnabled
        lastConfig = config
        saveConfigIfChanged(player)
    }

    private fun saveConfigIfChanged(player: Player) {
        val previous = lastConfig ?: return
        val config = playerConfig(player)
        if (config == previous) return
        lastConfig = config
        serviceScope.launch { playbackStateRepository.writeConfig(config) }
    }

    // ── 通知歌词模式 ──

    /** 桌面歌词独立于通知开关，优先复用播放页，页面被回收时由服务兜底。 */
    private fun onlineLyricsLoader(): OnlineSessionLyricsLoader {
        val resolver = getKoin().getOrNull<com.muses.player.core.model.online.OnlineTrackMetadataResolver>()
        val matcher = getKoin().getOrNull<com.muses.player.core.lyrics.LyricsMatcher>()
        return OnlineSessionLyricsLoader(
            resolveLyrics = { resolver?.resolveLyrics(it) },
            matchLyrics = {
                matcher?.matchDocument(songId = it.id, title = it.title, artist = it.artist,
                    album = it.album, durationMs = it.durationMs, durationSec = it.durationSec, songPath = it.path)
            },
        )
    }

    private fun loadOnlineLyrics(song: Song, tag: String, current: () -> Boolean,
        accept: suspend (LyricsDocument) -> Unit) = serviceScope.launch {
        try {
            onlineLyricsLoader().load(song) { selected ->
                currentCoroutineContext().ensureActive()
                if (current()) accept(selected)
            }
        } catch (e: CancellationException) { throw e }
        catch (e: Exception) {
            errorLogStore.log(ErrorLogStore.Level.WARN, tag, "在线歌词加载失败：${e.message}", e)
        }
    }

    private fun startDesktopLyricsMonitoring(player: Player) {
        val controls = LyricControls(this, player, serviceScope, settingsRepository)
        val overlay = controls.overlay
        desktopLyricsOverlay = overlay
        serviceScope.launch {
            var coverUri: String? = null
            var allowArtworkFallback = true
            var lastCoverRead = 0L
            var colorKey: Pair<String?, String?>? = null
            var colorJob: kotlinx.coroutines.Job? = null
            var lastId: String? = null
            var fallback = DesktopLyricsSnapshot()
            var checkedDocument: LyricsDocument? = null
            var precise = false
            var lastRead = 0L
            var lyricsJob: kotlinx.coroutines.Job? = null
            while (true) {
                // 先释放上一首的窗口和任务，空队列等到 Media3 报告新曲目再恢复。
                if (lastId == null && !hasMedia.value) hasMedia.first { it }
                kotlinx.coroutines.delay(100)
                val id = player.currentMediaItem?.mediaId
                if (!controls.enabled || id == null || !android.provider.Settings.canDrawOverlays(this@PlaybackService)) {
                    overlay.hide()
                    lyricsJob?.cancel()
                    lyricsJob = null
                    if (lastId != null) {
                        fallback = DesktopLyricsSnapshot()
                        checkedDocument = null
                        precise = false
                        coverUri = null
                        lastId = null
                    }
                    colorJob?.cancel()
                    colorJob = null
                    colorKey = null
                    if (!controls.enabled) controls.awaitEnabled()
                    continue
                }
                try {
                    val now = android.os.SystemClock.elapsedRealtime()
                    val shared = DesktopLyricsState.snapshot.value
                    val document = shared.document.takeIf { shared.songId == id }
                    if (checkedDocument !== document) {
                        precise = document?.hasPreciseDesktopLyrics() == true
                        checkedDocument = document
                    }
                    val poll = PlaybackNative.lyricPoll(now, lastRead, lastCoverRead, id != lastId, precise, controls.coverAccentEnabled)
                    if (poll and 1 != 0) {
                        lyricsJob?.cancel()
                        lyricsJob = null
                        overlay.hide()
                        coverUri = null
                        allowArtworkFallback = true
                        fallback = DesktopLyricsSnapshot(id,
                            player.mediaMetadata.title?.toString().orEmpty(), player.mediaMetadata.artist?.toString())
                        lastId = id
                    }
                    val song = if (poll and 6 != 0) {
                        val local = if (poll and 4 != 0) songRepository.getSong(id) else GoLibrary.playbackInfo(id)
                        if (!controls.enabled || player.currentMediaItem?.mediaId != id) continue
                        local ?: OnlineTrackSession.find(id)
                    } else null
                    if (poll and 2 != 0) {
                        lastCoverRead = now
                        coverUri = song?.coverUri
                        allowArtworkFallback = song?.metaSources?.cover == null
                    }
                    if (poll and 4 != 0) {
                        lastRead = now
                        if (song != null) {
                            val source = PlaybackNative.desktopSource(
                                com.muses.player.core.model.online.parseOnlineTrack(song.path) != null,
                                fallback.document != null, fallback.document?.hasPreciseDesktopLyrics() == true,
                                lyricsJob != null)
                            if (source and 1 != 0) fallback = DesktopLyricsSnapshot(
                                id, song.title, song.artist, raw = song.lyrics, format = song.lyricsFormat?.wire)
                            if (source and 2 != 0) lyricsJob = loadOnlineLyrics(song, "DesktopLyrics",
                                { controls.enabled && player.currentMediaItem?.mediaId == id }) { selected ->
                                fallback = DesktopLyricsSnapshot(id, song.title, song.artist, selected)
                            }
                        }
                    }
                    if (!controls.enabled || player.currentMediaItem?.mediaId != id) continue
                    val artwork = if (controls.coverAccentEnabled) coverUri?.takeIf { it.isNotBlank() }
                        ?: player.mediaMetadata.artworkUri?.toString()?.takeIf { allowArtworkFallback } else null
                    if (colorKey?.first != id || colorKey?.second != artwork) {
                        val nextColorKey = id to artwork
                        colorJob?.cancel()
                        colorKey = nextColorKey
                        overlay.setAccentColor(null)
                        colorJob = artwork?.let { uri -> launch {
                            val color = try {
                                kotlinx.coroutines.withContext(Dispatchers.IO) {
                                    OverlayNative.accent(uri.encodeToByteArray()).takeUnless { it == 0 }
                                }
                            } catch (e: CancellationException) { throw e }
                            catch (_: Exception) { null }
                            if (controls.enabled && controls.coverAccentEnabled && player.currentMediaItem?.mediaId == id && colorKey == nextColorKey) {
                                overlay.setAccentColor(color)
                                if (color == null) {
                                    kotlinx.coroutines.delay(30_000)
                                    if (colorKey == nextColorKey) colorKey = null
                                }
                            }
                        } }
                    }
                    // 当前播放页已有逐字歌词时，只传这份文档，避免重复编码后台歌词。
                    overlay.update(id, if (precise) null else shared, if (precise) shared else fallback,
                        player.currentPosition, controls.translation, player.isPlaying) {
                        controls.enabled && player.currentMediaItem?.mediaId == id
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    overlay.hide()
                    errorLogStore.log(ErrorLogStore.Level.WARN, "DesktopLyrics", "桌面歌词更新失败：${e.message}", e)
                    kotlinx.coroutines.delay(1_000)
                }
            }
        }
    }

    // 系统只接收已经构建好的模板与缩略图。附加失败时仍保留原媒体通知。
    private fun decorateFocusNotification(notification: android.app.Notification) {
        if (!PlaybackNative.focusSupported()) return
        runCatching {
            val extras = notification.extras ?: return
            val title = extras.getCharSequence(android.app.Notification.EXTRA_TITLE)?.toString().orEmpty()
            val artist = extras.getCharSequence(android.app.Notification.EXTRA_TEXT)?.toString().orEmpty()
            val cover = runCatching icon@{
                val drawable = notification.getLargeIcon()?.loadDrawable(this) ?: return@icon null
                val size = PlaybackNative.focusSize(drawable.intrinsicWidth, drawable.intrinsicHeight)
                android.graphics.Bitmap.createBitmap(
                    (size ushr 32).toInt(), size.toInt(),
                    android.graphics.Bitmap.Config.ARGB_8888,
                ).also {
                    drawable.setBounds(0, 0, it.width, it.height)
                    drawable.draw(android.graphics.Canvas(it))
                }
            }.getOrNull()
            val param = PlaybackNative.focusNotification(title.encodeToByteArray(), artist.encodeToByteArray(), cover != null)
            if (param.isEmpty()) return
            if (cover != null) extras.putBundle("miui.focus.pics", android.os.Bundle().apply {
                putParcelable("miui.focus.pic_ticker", cover)
                putParcelable("miui.focus.pic_cover", cover)
            })
            extras.putString("miui.focus.param", param.decodeToString())
        }
    }

    /**
     * 监听 [SettingsRepository.notificationLyricsEnabled]，开启后：
     * - 标题位置显示当前歌词行
     * - 艺术家位置显示原始标题与原始艺术家；两项都有值时以「 - 」分隔
     * 关闭时恢复原始 MediaMetadata。
     */
    private fun cancelNotificationLookup() {
        onlineNotificationLyricsJob?.cancel()
        onlineNotificationLyricsJob = null
    }

    private fun startNotificationLyricsMonitoring(player: Player) {
        serviceScope.launch {
            val enabled = MutableStateFlow(false)
            var previous: String? = null
            var previousKey = byteArrayOf()
            var lastRead = 0L
            launch {
                settingsRepository.notificationLyricsEnabled.collect {
                    enabled.value = it
                    if (!it) {
                        previous = null
                        cancelNotificationLookup()
                        restoreNotificationMetadata(player)
                    }
                }
            }
            while (true) {
                if (!enabled.value) enabled.first { it }
                if (previous == null && !hasMedia.value) hasMedia.first { it }
                delay(100)
                if (!enabled.value) continue
                val id = player.currentMediaItem?.mediaId
                fun current() = enabled.value && player.currentMediaItem?.mediaId == id
                try {
                    val shared = DesktopLyricsState.snapshot.value
                    val document = shared.document
                    val changed = id != previous
                    val songKey = if (changed && id != null) id.encodeToByteArray() else previousKey
                    val flags = PlaybackNative.notificationPoll(android.os.SystemClock.elapsedRealtime(), lastRead,
                        changed, id != null, notificationSession != 0L, onlineNotificationLyricsJob != null,
                        shared.songId == id, !document?.lines.isNullOrEmpty(), document === onlineNotificationDocument, songKey)
                    if (flags and 1 != 0) {
                        cancelNotificationLookup()
                        clearNotificationLyrics()
                        SessionLyricsBridge.push(mediaSession, null)
                        appliedLyricMetadata = null
                        original = null
                    }
                    if (flags and 2 != 0) {
                        val songId = requireNotNull(id)
                        val local = songRepository.getSong(songId)
                        if (!current()) continue
                        val allowOnline = flags and 8 == 0
                        val online = if (allowOnline && (local == null || changed && local.artist == null))
                            OnlineTrackSession.find(songId) else null
                        if (flags and 1 != 0) {
                            val item = player.currentMediaItem?.mediaMetadata
                            original = HostApi.Media.mediaMetadata(
                                library = MediaTitle(local?.title, local?.artist),
                                online = MediaTitle(online?.title, online?.artist),
                                item = MediaTitle(item?.title?.toString(), item?.artist?.toString()),
                            )
                        }
                        (local ?: online)?.let { song ->
                            if (song.sourceType != com.muses.player.core.model.SourceType.ONLINE) {
                                installNotificationLyrics(null, song.lyrics, song.lyricsFormat?.wire, ::current)
                            } else if (allowOnline) {
                                onlineNotificationLyricsJob = loadOnlineLyrics(song, "NotificationLyrics", ::current) {
                                    installNotificationLyrics(it, null, current = ::current)
                                }
                            }
                        }
                        if (!current()) continue
                        lastRead = android.os.SystemClock.elapsedRealtime()
                    }
                    // 挂起读取期间可能切回上一曲，确认读取完成后再一起更新。
                    previous = id
                    previousKey = songKey
                    if (flags and 4 != 0 && DesktopLyricsState.snapshot.value === shared) {
                        onlineNotificationLyricsJob?.cancel()
                        installNotificationLyrics(document, null, current = ::current)
                    }
                    if (current()) updateNotificationMetadataWithLyric(player)
                } catch (e: CancellationException) { throw e }
                catch (e: Exception) {
                    errorLogStore.log(ErrorLogStore.Level.WARN, "NotificationLyrics", "歌词通知更新失败，下轮重试：${e.message}", e)
                    previous = null
                }
            }
        }
    }

    private fun updateNotificationMetadataWithLyric(player: Player) {
        val session = mediaSession ?: return
        if (notificationSession == 0L) {
            if (appliedLyricMetadata != null) restoreNotificationMetadata(player)
            return
        }
        val index = OverlayNative.lineIndex(notificationSession, player.currentPosition)
        val cached = appliedLyricMetadata?.takeIf { index >= 0 && index == appliedLyricIndex }
        val lyricLine = if (index < 0) null else cached?.title?.toString()
            ?: OverlayNative.lineText(notificationSession, index).decodeToString().ifEmpty { null }
        val current = player.mediaMetadata
        if (lyricLine != null && current != cached) {
            val metadata = PlaybackMetadataUpdates.notificationText(current, lyricLine, original?.label.orEmpty())
            val now = android.os.SystemClock.elapsedRealtime()
            val sessionOverwritten = PlaybackMetadataUpdates.overwritten(current, metadata)
            if (PlaybackNative.reassertLine(now, lastLyricReassertAt, metadata != appliedLyricMetadata, sessionOverwritten)) {
                if (!player.replaceMetadata(metadata)) return
                appliedLyricMetadata = metadata
                lastLyricReassertAt = now
            }
            appliedLyricIndex = index
        }
        // 注入会话歌词 key 放在 replaceMediaItem **之后**：替换会让 media3 整体重建 metadata
        // （白名单重建），把刚注入的 LYRICS/ucar.* 抹掉——先注入后替换等于每换一行歌词都
        // 白注入一次、空窗到下一轮轮询（≤100ms）；先替换再注入则 key 在本次即生效。
        SessionLyricsBridge.push(
            session,
            lyricsRaw = lyricsRaw,
            ucarTitle = original?.title,
            ucarArtist = original?.artist,
            ucarLine = lyricLine,
        )
    }

    /** 恢复原始 MediaMetadata（关闭歌词模式或切歌时） */
    private fun restoreNotificationMetadata(player: Player) {
        clearNotificationLyrics()
        val title = original?.title ?: return
        val metadata = PlaybackMetadataUpdates.notificationText(player.mediaMetadata, title, original?.artist)
        if (!player.replaceMetadata(metadata)) return
        appliedLyricMetadata = null
        // 关歌词模式/切歌走此恢复：清掉平台会话里的歌词 key（media3 若已重建 metadata 则幂等跳过）
        SessionLyricsBridge.push(mediaSession, null)
    }

    /**
     * 冷启动恢复（后台读库；[onMain] 把 ExoPlayer 调用投递回主线程）：
     * 按快照重建队列（已被曲库删除的歌曲自然过滤）→ seekTo 上次进度。
     * 只恢复不自动播放（playWhenReady 保持 false）。
     */
    private suspend fun restoreFromSnapshot(player: Player, onMain: (() -> Unit) -> Unit) {
        val snapshot = playbackStateRepository.readSnapshot() ?: return
        if (snapshot.items.isEmpty()) return

        val ids = snapshot.items.map { it.songId }
        val online = snapshot.restoreOnlineSongs(Listening.online(ids))
        val songs = GoLibrary.playback(ids, online.associateBy { it.id }, restore = true)
        if (songs.isEmpty()) return
        val (index, position) = queueStart(songs, snapshot.currentSongId, snapshot.positionMs)
        val items = songs.map { it.mediaItem() }
        onMain {
            if (player.mediaItemCount != 0) return@onMain
            OnlineTrackSession.remember(online)
            player.setMediaItems(items, index, position)
            player.prepare()
        }
    }

    private fun scheduleSnapshotSave(player: Player) {
        saveJob?.cancel()
        saveJob = serviceScope.launch {
            kotlinx.coroutines.delay(PlayerBindings.snapshotDelay)
            saveSnapshotNow(player)
        }
    }

    private suspend fun saveSnapshotNow(player: Player, config: PlayerConfig? = null) {
        val ids = (0 until player.mediaItemCount).map { player.getMediaItemAt(it).mediaId }
        playbackStateRepository.saveTimeline(ids, player.currentMediaItem?.mediaId,
            player.currentMediaItemIndex, player.currentPosition, config)
    }

    private val persistenceListener = object : Player.Listener {

        /**
         * 播放失败自动恢复（规格书 = controller.ts 播放失败分支）：
         * 登记失败曲 → 沿 active order 回绕查找未尝试候选 → seek+prepare+play；
         * 无候选才停止并暴露安全文案。
         */
        override fun onPlayerError(error: androidx.media3.common.PlaybackException) {
            val player = mediaSession?.player ?: return
            val item = player.currentMediaItem
            val response = generateSequence(error.cause) { it.cause }.take(64)
                .filterIsInstance<androidx.media3.datasource.HttpDataSource.InvalidResponseCodeException>().firstOrNull()
            val order = if (player.shuffleModeEnabled) player.currentTimeline.playbackQueueIndices(true) else null
            val input = RecoveryInput(order, error.errorCode, item?.mediaMetadata?.title?.toString(),
                item?.localConfiguration?.uri?.toString(), response?.dataSpec?.uri?.host,
                error.errorCodeName, PlaybackSourceMetadata.sourceType(item)?.name, response?.responseCode,
                item?.mediaId, player.currentMediaItemIndex,
                List(order?.size ?: player.mediaItemCount) { player.getMediaItemAt(order?.get(it) ?: it).mediaId })
            val payload = Json.encodeToString(RecoveryInput.serializer(), input).encodeToByteArray()
            val decision = Json.decodeFromString<RecoveryDecision>(PlaybackNative.recoverQueue(payload).decodeToString())
            errorLogStore.log(ErrorLogStore.Level.ERROR, "Playback", decision.Report.detail, error)
            decision.Report.warning?.let { errorLogStore.log(ErrorLogStore.Level.WARN, "Playback", it, error) }
            PlaybackNative.error = decision.Visible
            if (decision.Stop) {
                player.stop()
            } else if (decision.Next in 0 until player.mediaItemCount) {
                player.seekTo(decision.Next, 0)
                player.prepare()
                player.playWhenReady = true
            }
        }

        override fun onEvents(player: Player, events: Player.Events) {
            val id = player.currentMediaItem?.mediaId
            hasMedia.value = id != null
            val plan = MediaEvents(events, id != transitionSongId)
            if (plan.config) saveConfigIfChanged(player)
            if (plan.save) scheduleSnapshotSave(player)
            if (!plan.reset) return
            appliedLyricMetadata = null
            transitionSongId = id
            if (id == null) return
            val requested = player.playWhenReady
            val playing = player.isPlaying
            serviceScope.launch {
                val local = GoLibrary.playbackInfo(id)
                val song = local ?: OnlineTrackSession.find(id) ?: return@launch
                Listening.event("transition", playing, requested, song.toRecentPlayEntry(System.currentTimeMillis()))
                if (local == null || local.sourceType == com.muses.player.core.model.SourceType.ONLINE) return@launch
                kotlinx.coroutines.withContext(Dispatchers.IO) {
                    try {
                        val tags = audioTagReader.readTagForUpdate(local.path, id) ?: return@withContext
                        GoLibrary.commitPlaybackTags(id, local.sourceId, local.path, tags)
                    } catch (e: CancellationException) { throw e }
                    catch (e: Exception) {
                        errorLogStore.log(ErrorLogStore.Level.WARN, "PlaybackLazyScan", "读取标签失败 id=$id", e)
                    }
                }
            }
        }

        override fun onIsPlayingChanged(isPlaying: Boolean) {
            playingNow.value = isPlaying
            val player = mediaSession?.player ?: return
            serviceScope.launch {
                Listening.event("state", isPlaying && player.currentMediaItem != null)
            }
        }
    }

    private fun clearNotificationLyrics() {
        if (notificationSession != 0L) OverlayNative.release(notificationSession)
        notificationSession = 0L
        appliedLyricIndex = -1
        onlineNotificationDocument = null
        lyricsRaw = null
    }

    private suspend fun installNotificationLyrics(document: LyricsDocument?, raw: String?, format: String? = null, current: () -> Boolean) {
        if ((document?.lines.isNullOrEmpty() && raw.isNullOrBlank()) || !current()) return
        var pending = 0L
        try {
            val full = kotlinx.coroutines.withContext(Dispatchers.Default) {
                val snapshot = DesktopLyricsSnapshot(document = document, raw = raw, format = format)
                pending = OverlayNative.open(snapshot.encodeForNotification(), byteArrayOf(), notification = true)
                if (pending == 0L) return@withContext null
                raw ?: OverlayNative.sessionLrc(pending).decodeToString()
            }
            if (full == null || !current()) return
            clearNotificationLyrics()
            notificationSession = pending
            pending = 0L
            onlineNotificationDocument = document.takeIf { raw == null }
            lyricsRaw = full
        } finally {
            if (pending != 0L) OverlayNative.release(pending)
        }
    }

    /**
     * 回应用启动意图（通知卡片/系统卡片点击用）。
     *
     * 经包名取启动意图，不直引 :app 的 MainActivity——core:media 不能反向依赖 app，
     * 且 muses/miui 双 flavor 包名不同，包名口径自动适配。MainActivity 为 singleTask，
     * NEW_TASK 下点击直接把已有任务抬到前台，不会重复建栈。
     */
    private fun buildSessionActivity(): PendingIntent? {
        return runCatching {
            val launchIntent = (application as PlaybackAudioOutput).playbackLaunchIntent(this)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            PendingIntent.getActivity(
                this,
                0,
                launchIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        }.getOrNull()
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? {
        return mediaSession
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        val player = mediaSession?.player
        if (player == null || !player.playWhenReady || player.mediaItemCount == 0) {
            stopSelf()
        }
    }

    override fun onDestroy() {
        // 销毁前强制落盘一次快照（runBlocking 短超时；服务销毁路径可接受）
        mediaSession?.player?.let { player ->
            runBlocking {
                withTimeoutOrNull(2_000) { saveSnapshotNow(player, lastConfig) }
                withTimeoutOrNull(2_000) { Listening.event("flush") }
            }
        }
        desktopLyricsOverlay?.hide()
        desktopLyricsOverlay = null
        serviceScope.cancel()
        clearNotificationLyrics()
        mediaSession?.run {
            player.release()
            release()
        }
        mediaSession = null
        super.onDestroy()
    }
}
`,
		"PlaybackSourceMetadata.kt": `package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.model.Song
import kotlinx.serialization.json.*

/** 请求元数据随媒体会话传递，且不会被通知歌词的展示元数据替换清掉。 */
internal fun queueStart(songs: List<Song>, id: String?, position: Long? = null): Pair<Int, Long> {
    val result = HostApi.Library.startQueue(items = songs.map { it.id }, id = id, restore = position != null, position = position)
    return result.index to result.position
}

internal fun queueChanges(cmd: String, items: List<String>, known: Collection<String>): List<Int> =
    HostApi.Library.queueChanges(cmd = cmd, items = items, known = known.toList())
`,
		"PlayerConnection.kt": `@file:Suppress("UnsafeOptInUsageError")

package com.muses.player.core.media.playback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.HostNotice
import android.content.ComponentName
import android.content.Context
import android.net.Uri
import kotlinx.serialization.json.*
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.Player
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import com.google.common.util.concurrent.ListenableFuture
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.webdav.WebDavAudioCache

typealias PlaybackMeta = com.muses.player.core.scrape.DisplayMetadata

/** 连接系统播放服务，向 MyGo 提供 Media3 状态。 */
class PlayerConnection(
    private val context: Context,
    private val webDavCache: WebDavAudioCache,
    /** 播放失败/解析失败日志（R2 埋点，与 PlaybackService 同源） */
    private val errorLogStore: ErrorLogStore,
) : PlayerPort() {
    private var controllerFuture: ListenableFuture<MediaController>? = null
    private val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())

    fun connect() {
        if (android.os.Looper.myLooper() != mainHandler.looper) {
            mainHandler.post { connect() }
            return
        }
        // 首次连接同步完整状态，之后由播放器事件更新队列、元数据和时长。
        if (controller?.isConnected == true) return
        if (controllerFuture?.isDone == false) return
        val previous = controllerFuture
        controllerFuture = null
        controller?.removeListener(playerListener)
        controller = null
        previous?.let { MediaController.releaseFuture(it) }
        val sessionToken = SessionToken(
            context,
            ComponentName(context, PlaybackService::class.java),
        )
        val future = MediaController.Builder(context, sessionToken).buildAsync()
        controllerFuture = future
        // MediaController 所有方法必须在主线程调用：Future 回调也需投递主线程，
        // 否则 syncState 里的 isPlaying 等直接抛 IllegalStateException（MuMu 实测崩溃）
        future.addListener(
            { connectOnMainThread(future) },
            java.util.concurrent.Executor { mainHandler.post(it) },
        )
    }

    private fun connectOnMainThread(future: ListenableFuture<MediaController>) {
        if (controllerFuture !== future) return // 丢弃旧连接的迟到回调。
        val connected = runCatching { future.get() }.getOrNull()
        if (connected == null || !connected.isConnected) {
            controllerFuture = null
            MediaController.releaseFuture(future)
            errorLogStore.log(ErrorLogStore.Level.WARN, "Playback", HostNotice.PlaybackConnection.text)
            return
        }
        controller = connected.also { player ->
            player.addListener(playerListener)
            syncState(player)
        }
    }

    /** 从歌曲列表中选择 songId 开始播放（WebDAV 直接 HTTP 流播，标签由 ExoPlayer 解析回退显示） */
    fun play(songId: String, songs: List<com.muses.player.core.model.Song>) {
        // 用户主动切歌：重置恢复链与错误状态（controller.ts 语义）
        resetRecovery()
        clearPlaybackError()
        submitQueue(songs, songId)
    }

    fun addToQueue(songs: List<com.muses.player.core.model.Song>) = submitQueue(songs, null)

    private fun submitQueue(songs: List<com.muses.player.core.model.Song>, id: String?) {
        val player = controller ?: return
        val queued = if (id == null) List(player.mediaItemCount) { player.getMediaItemAt(it).mediaId } else emptyList()
        val plan = HostApi.Library.playSelection(items = songs.map { it.id }, types = songs.map { it.sourceType }, id = id, known = queued)
        // Media3 回调可能同步触发查库，在线曲目必须先登记。
        if (plan.online) OnlineTrackSession.remember(songs)
        when (plan.action) {
            "append" -> return player.addMediaItems(plan.additions.map { toMediaItem(songs[it]) })
            "initialize" -> player.setMediaItems(plan.additions.map { toMediaItem(songs[it]) }, 0, C.TIME_UNSET)
            "replace" -> {
                val current = songs[plan.index]
                player.setMediaItems(songs.map(::toMediaItem), plan.index, C.TIME_UNSET)
                currentSongId = id
                currentMeta = PlaybackMeta(current.title, current.artist, current.album, current.coverUri)
                duration = current.durationMs
            }
            else -> return
        }
        player.prepare()
        player.playWhenReady = true
    }

    /** Song → MediaItem（[applyPlayback] 与 [addToQueue] 共用同一份元数据口径） */
    private fun toMediaItem(song: com.muses.player.core.model.Song): MediaItem {
        val local = if (song.sourceType == SourceType.WEBDAV) webDavCache.getCachedFile(song.path) else null
        return if (local == null) song.mediaItem() else song.mediaItem(Uri.fromFile(local))
    }

    fun removeFromQueue(songIds: Set<String>) {
        if (songIds.isEmpty()) return
        val player = controller ?: return
        // 需要在主线程操作 ExoPlayer（Media3 主线程铁律），此处由主线程调用方保证或 post
        if (android.os.Looper.myLooper() != android.os.Looper.getMainLooper()) {
            mainHandler.post { removeFromQueue(songIds) }
            return
        }
        // 倒序删除避免索引错位
        val queued = List(player.mediaItemCount) { player.getMediaItemAt(it).mediaId }
        queueChanges("remove", queued, songIds).forEach(player::removeMediaItem)
        if (player.mediaItemCount == 0) {
            player.stop()
            player.clearMediaItems()
        }
    }

    override fun syncMetadata(player: Player, raw: androidx.media3.common.MediaMetadata) {
        var meta = raw
        if (meta.artworkData != null && meta.artworkUri == null) {
            meta.artworkData?.takeIf { it.isNotEmpty() }?.let { bytes ->
                val cacheKey = player.currentMediaItem?.mediaId ?: meta.title?.toString() ?: "cover"
                PlaybackNative.cacheCover(cacheKey.encodeToByteArray(), bytes, false).decodeToString().takeIf { it.isNotEmpty() }?.let { uri ->
                    meta = meta.buildUpon().setArtworkUri(Uri.parse(uri)).build()
                }
            }
        }
        currentSongId = player.currentMediaItem?.mediaId
        currentMeta = HostApi.Library.displayMetadata(title = meta.title?.toString(), artist = meta.artist?.toString(),
            album = meta.albumTitle?.toString(), cover = meta.artworkUri?.toString())
    }

    private fun syncState(player: MediaController) {
        syncMetadata(player)
        syncQueue(player)
        duration = if (player.duration > 0) player.duration else 0L
    }
}
`,
		"LocalLibraryScanner.kt": `package com.muses.player.core.media.scanner

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*
import android.content.Context
import android.media.MediaScannerConnection
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import org.jaudiotagger.audio.AudioFileIO
import com.muses.player.core.media.playback.PlaybackNative
import org.jaudiotagger.tag.Tag
import org.jaudiotagger.tag.id3.AbstractID3v2Frame
import org.jaudiotagger.tag.id3.framebody.FrameBodyUSLT
import java.io.File
import java.io.Writer
import org.json.JSONObject
import java.util.concurrent.atomic.AtomicInteger
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.ensureActive
import kotlin.coroutines.coroutineContext

/** 安卓负责媒体索引和文件解码，MyGo 决定扫描格式、字段优先级、歌词和音质。 */
class LocalLibraryScanner constructor(
    private val context: Context,
) {

    suspend fun request(args: JSONObject): Int {
        val root = File(args.getString("path")).absoluteFile
        val action = args.getString("action")
        fun strings(key: String) = args.getJSONArray(key).let { values ->
            List(values.length()) { values.getString(it) }
        }
        val files = if (action == "list") emptyList() else strings("files")
        val plan = requireNotNull(HostApi.Library.scannerRequest(
            root = root.canonicalFile.invariantSeparatorsPath,
            operation = action,
            files = files.map { File(it).canonicalFile.invariantSeparatorsPath },
            fresh = args.optBoolean("fresh"),
            output = args.optString("output"),
        )) { HostNotice.ScanInput.text }
        if (action == "index") {
            withTimeoutOrNull(plan.timeout) {
                suspendCancellableCoroutine<Unit> { continuation ->
                    val pending = AtomicInteger(files.size)
                    MediaScannerConnection.scanFile(context, files.toTypedArray(), null) { _, _ ->
                        if (pending.decrementAndGet() == 0 && continuation.isActive) continuation.resume(Unit)
                    }
                }
            } ?: HostNotice.IndexTimeout.fail()
            return files.size
        }
        // 只打开 Go 已创建的文件，取消后不能重新创建缓存。
        val name = args.getString("output")
        val file = File(context.cacheDir, name)
        require(file.isFile && file.canonicalFile.parentFile == context.cacheDir.canonicalFile)
        val fd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY)
        return ParcelFileDescriptor.AutoCloseOutputStream(fd).bufferedWriter().use { output ->
            if (action == "list") return@use queryMediaStore(root.path.trimEnd('/') + "/", output, plan)
            val fields = strings("fields").toSet()
            val id = args.getString("id")
            for (path in files) {
                coroutineContext.ensureActive()
                val row = JSONObject().put("file", path)
                try {
                    readMetadata(path, fields, row, id)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    // 单个文件解码失败仍输出路径，Go 使用系统标签。
                }
                output.appendLine(row.toString())
            }
            files.size
        }
    }

    private suspend fun queryMediaStore(prefix: String, output: Writer, plan: com.muses.player.core.scrape.ScanRequest): Int {
        val collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI
        val columns = plan.columns.toTypedArray()
        val selection = requireNotNull(plan.selection)
        val batch = mutableListOf<List<String?>>()
        var count = 0
        fun flush() {
            if (batch.isEmpty()) return
            val rows = HostApi.Library.scannerRows(
                rows = batch,
                prefix = prefix,
                collection = collection.toString(),
                unknown = MediaStore.UNKNOWN_STRING,
            )
            rows.forEach { output.appendLine(it.toString()) }
            count += rows.size
            batch.clear()
        }
        requireNotNull(context.contentResolver.query(collection, columns, selection, null, null)) { HostNotice.MediaStore.text }.use { cursor ->
            val indices = columns.map(cursor::getColumnIndexOrThrow)
            while (cursor.moveToNext()) {
                coroutineContext.ensureActive()
                batch.add(indices.map { cursor.getString(it) })
                if (batch.size == 128) flush()
            }
            flush()
        }
        return count
    }

    private fun readMetadata(path: String, fields: Set<String>, row: JSONObject, sourceId: String) {
        val audio = AudioFileIO.read(File(path))
        val metadata = audio.audioHeader.scanHeader()
        row.put("metadata", metadata.put("fields", JSONObject(scanTextFields(audio.tag, fields))))
        runCatching { audio.tag?.firstArtwork?.binaryData }.getOrNull()?.let { bytes ->
            val uri = PlaybackNative.cacheCover("$sourceId|$path".encodeToByteArray(), bytes, true).decodeToString()
            if (uri.isNotEmpty()) row.put("coverUri", uri)
        }
    }
}

/** 只传标准文本和 Go 请求的补充字段，避免将封面二进制转成字符串。 */
internal fun scanTextFields(tag: Tag?, fields: Set<String>): Map<String, String> {
    if (tag == null) return emptyMap()
    val raw = runCatching { tag.fields.asSequence().toList() }.getOrDefault(emptyList())
    val plan = HostApi.Library.scannerFields(fields, raw.map { it.id }, tag.standardText())
    val values = plan.names.mapIndexed { i, key ->
        if (key.isEmpty()) return@mapIndexed null
        val field = raw[i]
        val lyric = ((field as? AbstractID3v2Frame)?.body as? FrameBodyUSLT)?.lyric
        lyric ?: runCatching { field.javaClass.getMethod("getContent").invoke(field) as? String }.getOrNull()
            ?: field.toString()
    }
    return HostApi.Library.scanMerge(plan.fields, plan.names, values)
}
`,
	},
}

func writePlatformSources(dir string, app bool) {
	for name, source := range platformSources[app] {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0644); err != nil {
			panic(err)
		}
	}
}
