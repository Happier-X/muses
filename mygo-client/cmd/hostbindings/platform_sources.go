package main

import (
	"os"
	"path/filepath"
)

// 平台适配层随 MyGo 宿主生成，Android 构建只消费生成结果。
var platformSources = map[bool]map[string]string{
	true: {
		"BuiltinLxUpdateWorker.kt": "package com.muses.player\n" +
			"\n" +
			"import android.content.Context\n" +
			"import androidx.work.*\n" +
			"import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater\n" +
			"import org.koin.core.component.KoinComponent\n" +
			"import org.koin.core.component.inject\n" +
			"import java.util.concurrent.TimeUnit\n" +
			"\n" +
			"/** 有网络时每周检查内置音源；关闭开关时更新器直接跳过。 */\n" +
			"class BuiltinLxUpdateWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params), KoinComponent {\n" +
			"    private val updater: BuiltinLxSourceUpdater by inject()\n" +
			"    override suspend fun doWork(): Result = if (updater.checkIfDue()) Result.success() else Result.retry()\n" +
			"\n" +
			"    companion object {\n" +
			"        fun schedule(context: Context) {\n" +
			"            val request = PeriodicWorkRequestBuilder<BuiltinLxUpdateWorker>(7, TimeUnit.DAYS)\n" +
			"                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())\n" +
			"                .setInitialDelay(7, TimeUnit.DAYS)\n" +
			"                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.HOURS)\n" +
			"                .build()\n" +
			"            WorkManager.getInstance(context).enqueueUniquePeriodicWork(\"builtin-lx-weekly-update\", ExistingPeriodicWorkPolicy.KEEP, request)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"MusesApplication.kt": "package com.muses.player\n" +
			"\n" +
			"import android.app.Application\n" +
			"import androidx.work.Configuration\n" +
			"import com.muses.player.core.data.log.CrashHandler\n" +
			"import com.muses.player.core.data.platform.PlatformDirs\n" +
			"import com.muses.player.di.appModules\n" +
			"import org.jaudiotagger.tag.TagOptionSingleton\n" +
			"import org.koin.android.ext.koin.androidContext\n" +
			"import org.koin.core.context.startKoin\n" +
			"\n" +
			"const val OPEN_SETTINGS_ACTION = \"com.muses.player.OPEN_SETTINGS\"\n" +
			"\n" +
			"/**\n" +
			" * 应用入口（P2a Hilt→Koin：改 `startKoin`，字段注入改懒委托；\n" +
			" * Worker 工厂接线删除，WorkManager 回默认配置——仍经 Configuration.Provider\n" +
			" * 手动初始化，manifest 保持移除默认 Initializer 不变）。\n" +
			" */\n" +
			"open class MusesApplication : Application(), Configuration.Provider {\n" +
			"\n" +
			"    override fun onCreate() {\n" +
			"        super.onCreate()\n" +
			"        dev.mygo.MusesCatalog.initialize(org.json.JSONObject()\n" +
			"            .put(\"files\", filesDir.absolutePath)\n" +
			"            .put(\"database\", getDatabasePath(\"muses.db\").absolutePath)\n" +
			"            .toString().encodeToByteArray())\n" +
			"        com.muses.player.core.media.playback.Listening.request = { dev.mygo.MusesCatalog.request(it) }\n" +
			"        com.muses.player.core.lyrics.parser.GoLyrics.request = { dev.mygo.MusesCatalog.request(it) }\n" +
			"        com.muses.player.core.scrape.GoMetadata.request = { dev.mygo.MusesCatalog.request(it) }\n" +
			"        // 平台目录初始化：必须在任何可能访问平台目录的功能之前。\n" +
			"        // 修正既有缺陷——PlatformDirs.android.kt 的文档声称「DatabaseModule 装配处调用」，\n" +
			"        // 但全仓从未有调用点（Android 侧此前无消费者）。lxsdk 的音源脚本目录是首个消费者，\n" +
			"        // 未初始化会崩：IllegalArgumentException: initPlatformDirs 未初始化就调用 appDataDir。\n" +
			"        PlatformDirs.initPlatformDirs(filesDir, cacheDir)\n" +
			"        startKoin {\n" +
			"            androidContext(this@MusesApplication)\n" +
			"            modules(appModules)\n" +
			"        }\n" +
			"        // 强制 jaudiotagger 走 Android 分支，避免 StandardArtwork 触发 javax.imageio.ImageIO（Android 不存在）\n" +
			"        try {\n" +
			"            TagOptionSingleton.getInstance().setAndroid(true)\n" +
			"        } catch (_: Throwable) {\n" +
			"            // 兜底：初始化失败不阻断启动，TagWriter 侧已有 SafeArtwork 兜底\n" +
			"        }\n" +
			"        // crash handler 必须最先安装，install 内部已 try-catch，不会把正常启动变成崩溃\n" +
			"        CrashHandler.install(this)\n" +
			"        BuiltinLxUpdateWorker.schedule(this)\n" +
			"    }\n" +
			"\n" +
			"    override val workManagerConfiguration: Configuration\n" +
			"        get() = Configuration.Builder().build()\n" +
			"}\n",
		"LocalMusic.kt": "package dev.mygo\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import android.content.Intent\n" +
			"import androidx.activity.result.contract.ActivityResultContract\n" +
			"import androidx.activity.result.contract.ActivityResultContracts\n" +
			"import android.net.Uri\n" +
			"import android.os.Environment\n" +
			"import android.provider.DocumentsContract\n" +
			"import java.util.UUID\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"\n" +
			"internal suspend fun MyGoActivity.pickLocalMusicDirectory(): String? {\n" +
			"    val uri = awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null\n" +
			"    val path = requireNotNull(resolveLocalFolderPath(uri)) { HostNotice.SelectStorage.text }\n" +
			"    contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)\n" +
			"    return path\n" +
			"}\n" +
			"\n" +
			"internal suspend fun <I, O> MyGoActivity.awaitResult(contract: ActivityResultContract<I, O>, input: I): O {\n" +
			"    val result = CompletableDeferred<O>()\n" +
			"    val launcher = activityResultRegistry.register(\"muses-picker-${UUID.randomUUID()}\", contract) {\n" +
			"        result.complete(it)\n" +
			"    }\n" +
			"    try {\n" +
			"        launcher.launch(input)\n" +
			"        return result.await()\n" +
			"    } finally {\n" +
			"        launcher.unregister()\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** DocumentsContract 文档 id 转物理路径（externalstorage provider 标准格式）。 */\n" +
			"internal fun resolveLocalFolderPath(treeUri: Uri): String? =\n" +
			"    runCatching {\n" +
			"        com.muses.player.core.scrape.HostApi.Storage.localFolder(\n" +
			"            treeUri.authority,\n" +
			"            DocumentsContract.getTreeDocumentId(treeUri),\n" +
			"            Environment.getExternalStorageDirectory().absolutePath,\n" +
			"        )\n" +
			"    }.getOrNull()\n" +
			"\n" +
			"internal fun MyGoActivity.requireMusicPermission(path: String) {\n" +
			"    require(contentResolver.persistedUriPermissions.any {\n" +
			"        it.isReadPermission && resolveLocalFolderPath(it.uri)?.trimEnd('/') == path.trimEnd('/')\n" +
			"    }) { HostNotice.MusicPermission.text }\n" +
			"}\n",
		"Muses.kt": "package dev.mygo\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.http.read\n" +
			"import android.content.ActivityNotFoundException\n" +
			"import android.content.Intent\n" +
			"import android.net.Uri\n" +
			"import android.provider.Settings\n" +
			"import android.util.Base64\n" +
			"import androidx.activity.result.contract.ActivityResultContracts\n" +
			"import com.muses.player.BuildConfig\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.data.repository.RecommendationStorage\n" +
			"import com.muses.player.core.lxsdk.lyricLines\n" +
			"import com.muses.player.core.lyrics.DesktopLyricsSnapshot\n" +
			"import com.muses.player.core.lyrics.DesktopLyricsState\n" +
			"import com.muses.player.core.lyrics.model.LyricsDocument\n" +
			"import com.muses.player.core.lyrics.model.timedLyricsJson\n" +
			"import com.muses.player.core.media.playback.Listening\n" +
			"import com.muses.player.core.media.playback.OverlayNative\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.download.DownloadTargetKind\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"import com.muses.player.core.model.playback.onlineSong\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.PlayerAction\n" +
			"import com.muses.player.download.HostCommand\n" +
			"import com.muses.player.download.MyGoDownloads\n" +
			"import com.muses.player.feature.shell.platform.submitUpdateApk\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"import kotlinx.serialization.json.*\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlinx.serialization.json.JsonPrimitive\n" +
			"import kotlinx.serialization.json.jsonObject\n" +
			"import org.json.JSONArray\n" +
			"import org.json.JSONObject\n" +
			"\n" +
			"internal class MusesPlugin : PlatformBridge() {\n" +
			"    private val recommendations by lazy { RecommendationStorage(settings, syncCredentials) }\n" +
			"    private val downloadQueue by lazy { MyGoDownloads(downloads, settings) }\n" +
			"    private suspend fun requireDesktopLyricsPermission(host: MyGoActivity) {\n" +
			"        if (Settings.canDrawOverlays(host)) return\n" +
			"        val intent = Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, Uri.parse(\"package:${host.packageName}\"))\n" +
			"        try {\n" +
			"            host.awaitResult(ActivityResultContracts.StartActivityForResult(), intent)\n" +
			"        } catch (_: ActivityNotFoundException) {\n" +
			"            HostNotice.OverlaySettings.fail()\n" +
			"        }\n" +
			"        check(Settings.canDrawOverlays(host)) { HostNotice.OverlayPermission.text }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun recentTrack(id: String) = Listening.online(listOf(id)).firstOrNull()?.onlineSong()\n" +
			"\n" +
			"    private suspend fun findTrack(id: String): Song =\n" +
			"        search.lookup(id, favorites, true, \"selection\") { recentTrack(id) } ?: HostNotice.TrackExpired.fail()\n" +
			"\n" +
			"    private suspend fun playbackSongs(args: JSONObject, plan: PlayerAction): List<Song> {\n" +
			"        val ordered = plan.ordered\n" +
			"        val online = args.optJSONArray(\"online\")?.let { raw ->\n" +
			"            OnlineTrackSession.decodeSaved(Json.parseToJsonElement(raw.toString())).associateBy { it.id }\n" +
			"        }.orEmpty()\n" +
			"        val local = GoLibrary.queue(ordered.filterNot { it in online })\n" +
			"        val saved = if (plan.saved) favorites.savedOnlineSongs() else emptyMap()\n" +
			"        val pool = online.values + local + saved.values\n" +
			"        return HostApi.Media.trackOrder(ordered, online.keys.toList(), local.map { it.id }, saved.keys.toList()).map(pool::get)\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun dispatch(host: MyGoActivity, cmd: HostCommand): JSONObject {\n" +
			"        suspend fun authorize(target: com.muses.player.core.model.download.DownloadTarget) =\n" +
			"            target.kind != DownloadTargetKind.LOCAL || authorizeDownloadTarget(host, target.directory)\n" +
			"        suspend fun io(task: suspend () -> JsonObject) = withContext(Dispatchers.IO) { task() }\n" +
			"        val result = cmd.dispatch(onlineSources, { downloadQueue }, recommendations, true,\n" +
			"            { search }, { favorites }, ::recentTrack, { dataSync }, ::authorize,\n" +
			"            onReview = { singleReview.request(cmd.body) }, onScrape = { scrape.request(cmd.body) },\n" +
			"            onPickDirectory = {\n" +
			"                val path = pickWritableDownloadDirectory(host)\n" +
			"                io { downloadQueue.preferences(path?.let { \"directory\" }, path.orEmpty(), ::authorize) }\n" +
			"            },\n" +
			"            onPlaybackSettings = { key, value ->\n" +
			"                observeActivity(host)\n" +
			"                if (key != null) {\n" +
			"                    if (key == \"desktopLyrics\" && value == JsonPrimitive(true)) requireDesktopLyricsPermission(host)\n" +
			"                    playbackPreferences.update(key, value, android = true)\n" +
			"                }\n" +
			"                buildJsonObject {}\n" +
			"            },\n" +
			"            onCredential = { action, id, token, password ->\n" +
			"                webDav.credential(action, id, token, password)\n" +
			"                buildJsonObject {}\n" +
			"            },\n" +
			"        )\n" +
			"        return JSONObject(result.toString())\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun updateInfo(host: MyGoActivity) = JSONObject().put(\"version\", BuildConfig.VERSION_NAME)\n" +
			"        .put(\"package\", host.packageName).put(\"filesDir\", host.filesDir.absolutePath)\n" +
			"\n" +
			"    override suspend fun installUpdate(host: MyGoActivity, name: String): String {\n" +
			"        require(HostApi.Storage.updateName(name)) { HostNotice.PackageName.text }\n" +
			"        val root = File(host.filesDir, \"updates\").canonicalFile\n" +
			"        val file = File(root, name).canonicalFile\n" +
			"        require(file.parentFile == root && file.isFile) { HostNotice.PackageMissing.text }\n" +
			"        return if (host.packageManager.canRequestPackageInstalls()) {\n" +
			"            withContext(Dispatchers.IO) { submitUpdateApk(host, file) }\n" +
			"            HostNotice.InstallSubmitted.text\n" +
			"        } else {\n" +
			"            host.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse(\"package:${host.packageName}\")))\n" +
			"            HostNotice.InstallPermission.text\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun syncSecret(host: MyGoActivity) = syncCredentials.getPassword(\"muses-data-sync\").orEmpty()\n" +
			"\n" +
			"    override suspend fun pickScript(host: MyGoActivity): String? {\n" +
			"        val uri = host.awaitResult(ActivityResultContracts.OpenDocument(), arrayOf(\"*/*\"))\n" +
			"        return if (uri == null) null else withContext(Dispatchers.IO) {\n" +
			"            val input = requireNotNull(host.contentResolver.openInputStream(uri)) { HostNotice.ScriptRead.text }\n" +
			"            val plan = com.muses.player.core.scrape.http.ReadPlan(8192, scriptLimit + 1, true)\n" +
			"            val bytes = input.use { stream -> plan.read { data, count -> stream.read(data, 0, count) } }\n" +
			"            Base64.encodeToString(bytes, Base64.NO_WRAP)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun webdavSecret(host: MyGoActivity, id: String, url: String, username: String) =\n" +
			"        webDav.savedPassword(id, url, username)\n" +
			"\n" +
			"    override suspend fun localPermission(host: MyGoActivity) =\n" +
			"        JSONObject().put(\"allowed\", host.requestLocalMusicPermission()).put(\"cache\", host.cacheDir.absolutePath)\n" +
			"\n" +
			"    override suspend fun enqueueUntagged(host: MyGoActivity) = scrape.enqueueUntaggedAfterScan(settings)\n" +
			"\n" +
			"    override suspend fun scanLocal(host: MyGoActivity, args: JSONObject): Int {\n" +
			"        if (args.getBoolean(\"fresh\")) host.requireMusicPermission(args.getString(\"path\"))\n" +
			"        return withContext(Dispatchers.IO) { libraryScanner.request(args) }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun pickDirectory(host: MyGoActivity) = host.pickLocalMusicDirectory().orEmpty()\n" +
			"    override suspend fun checkDirectory(host: MyGoActivity, path: String) { host.requireMusicPermission(path) }\n" +
			"\n" +
			"    override suspend fun lyrics(host: MyGoActivity, songId: String): JSONObject {\n" +
			"        val (result, lines) = withContext(Dispatchers.IO) {\n" +
			"            val path = OnlineTrackSession.find(songId)?.path ?: GoLibrary.getSong(songId)?.path\n" +
			"            val parsed = path?.let { parseOnlineTrack(it) }?.let { onlineMetadata.lyricLines(it) }.orEmpty()\n" +
			"            JSONObject().put(\"lines\", JSONArray(timedLyricsJson(parsed).toString())) to parsed\n" +
			"        }\n" +
			"        if (lines.isNotEmpty() && player.currentSongId == songId) {\n" +
			"            val meta = player.currentMeta\n" +
			"            DesktopLyricsState.publish(DesktopLyricsSnapshot(songId, meta?.title.orEmpty(), meta?.artist,\n" +
			"                LyricsDocument(lines)))\n" +
			"        }\n" +
			"        return result\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun cover(host: MyGoActivity, songId: String) =\n" +
			"        player.currentMeta?.coverUri.takeIf { player.currentSongId == songId }.orEmpty()\n" +
			"\n" +
			"    override suspend fun thumbnail(host: MyGoActivity, uri: String, data: String): String {\n" +
			"        val png = OverlayNative.decodeSystemThumbnail(uri.encodeToByteArray(), Base64.decode(data, Base64.DEFAULT))\n" +
			"        return png?.let { Base64.encodeToString(it, Base64.NO_WRAP) }.orEmpty()\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun libraryPath(host: MyGoActivity) = host.getDatabasePath(\"muses.db\").absolutePath\n" +
			"\n" +
			"    override suspend fun playback(method: String, args: JSONObject): JSONObject {\n" +
			"        player.connect()\n" +
			"        var sourceNotice = \"\"\n" +
			"        if (method != playerStatePath) {\n" +
			"            val plan = player.planAction(method, JsonObject(Json.parseToJsonElement(args.toString()).jsonObject - \"online\"))\n" +
			"            plan.error?.let { error(it) }\n" +
			"            when (plan.cmd) {\n" +
			"                \"source-remove\" -> withContext(NonCancellable) {\n" +
			"                    val id = requireNotNull(plan.source)\n" +
			"                    val removed = if (plan.online) {\n" +
			"                        onlineSources.delete(id)\n" +
			"                        GoLibrary.removeSourceSongs(id)\n" +
			"                    } else plan.removed.toSet()\n" +
			"                    player.removeFromQueue(removed)\n" +
			"                    val snapshot = runCatching { playbackState.removeSongs(removed) }.isSuccess\n" +
			"                    val history = runCatching { Listening.removeSongs(removed) }.isSuccess\n" +
			"                    sourceNotice = HostApi.Media.playerNotice(method = \"notice\", snapshot = snapshot, history = history)\n" +
			"                }\n" +
			"                \"play\" -> {\n" +
			"                    val id = requireNotNull(plan.songId)\n" +
			"                    val queue = withContext(Dispatchers.IO) { playbackSongs(args, plan) }\n" +
			"                    require(queue.any { it.id == id }) { HostNotice.SongRemoved.text }\n" +
			"                    player.play(id, playbackPreferences.applyQuality(queue))\n" +
			"                    check(player.currentSongId == id) { HostNotice.Connecting.text }\n" +
			"                    plan.shuffle?.let(player::setShuffleEnabled)\n" +
			"                }\n" +
			"                \"queue-add\" -> {\n" +
			"                    val id = requireNotNull(plan.songId)\n" +
			"                    val track = withContext(Dispatchers.IO) { findTrack(id) }\n" +
			"                    player.addToQueue(playbackPreferences.applyQuality(listOf(track)))\n" +
			"                    check(withTimeoutOrNull(2_000) { player.queueSongIds.first { id in it } } != null) { HostNotice.EnqueueFailed.text }\n" +
			"                }\n" +
			"                else -> player.applyAction(plan)\n" +
			"            }\n" +
			"        }\n" +
			"        return JSONObject(player.snapshot(sourceNotice, MusesCatalog.historyRevision()))\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"private suspend fun pickWritableDownloadDirectory(host: MyGoActivity, requiredPath: String? = null): String? {\n" +
			"    val uri = host.awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null\n" +
			"    val path = requireNotNull(resolveLocalFolderPath(uri)) { HostNotice.StorageSelection.text }\n" +
			"    if (requiredPath != null) {\n" +
			"        require(directoryAllowed(requiredPath, listOf(File(path).canonicalPath))) { HostNotice.MusicFolder.text }\n" +
			"    }\n" +
			"    host.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)\n" +
			"    return path\n" +
			"}\n" +
			"\n" +
			"private suspend fun authorizeDownloadTarget(host: MyGoActivity, directory: String): Boolean {\n" +
			"    val target = File(directory).canonicalPath\n" +
			"    val roots = host.contentResolver.persistedUriPermissions.filter { it.isWritePermission }\n" +
			"        .mapNotNull { resolveLocalFolderPath(it.uri)?.let { path -> File(path).canonicalPath } }\n" +
			"    return directoryAllowed(target, roots) || withContext(Dispatchers.Main) { pickWritableDownloadDirectory(host, target) != null }\n" +
			"}\n" +
			"\n" +
			"private fun directoryAllowed(target: String, roots: List<String>) =\n" +
			"    HostApi.Media.playerDirectory(method = \"directory\", target = target, roots = roots)\n",
		"MusesAudio.kt": "package dev.mygo\n" +
			"\n" +
			"import android.content.Context\n" +
			"import android.content.Intent\n" +
			"import android.media.AudioDeviceInfo\n" +
			"import androidx.media3.common.C\n" +
			"import androidx.media3.common.MimeTypes\n" +
			"import androidx.media3.common.PlaybackParameters\n" +
			"import androidx.media3.common.util.UnstableApi\n" +
			"import androidx.media3.exoplayer.audio.AudioOutput\n" +
			"import androidx.media3.exoplayer.audio.AudioOutputProvider\n" +
			"import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatConfig\n" +
			"import androidx.media3.exoplayer.audio.AudioOutputProvider.FormatSupport\n" +
			"import androidx.media3.exoplayer.audio.AudioOutputProvider.OutputConfig\n" +
			"import androidx.media3.exoplayer.audio.AudioTrackAudioOutputProvider\n" +
			"import androidx.media3.exoplayer.audio.ForwardingAudioOutputProvider\n" +
			"import com.muses.player.MusesApplication\n" +
			"import com.muses.player.core.media.playback.PlaybackAudioOutput\n" +
			"import java.nio.ByteBuffer\n" +
			"\n" +
			"@UnstableApi\n" +
			"class MusesMyGoApplication : MusesApplication(), PlaybackAudioOutput {\n" +
			"    override fun createAudioOutput(context: Context): AudioOutputProvider {\n" +
			"        HostImpl.startHeadless(this)\n" +
			"        return MyGoAudioOutputProvider(context)\n" +
			"    }\n" +
			"\n" +
			"    override fun playbackLaunchIntent(context: Context): Intent = Intent(context, MyGoActivity::class.java)\n" +
			"}\n" +
			"\n" +
			"@UnstableApi\n" +
			"private class MyGoAudioOutputProvider(context: Context) : ForwardingAudioOutputProvider(\n" +
			"    AudioTrackAudioOutputProvider.Builder(context).build(),\n" +
			") {\n" +
			"    override fun getFormatSupport(formatConfig: FormatConfig): FormatSupport {\n" +
			"        if (formatConfig.format.sampleMimeType != MimeTypes.AUDIO_RAW) return FormatSupport.UNSUPPORTED\n" +
			"        return super.getFormatSupport(pcmConfig(formatConfig))\n" +
			"    }\n" +
			"\n" +
			"    override fun getOutputConfig(formatConfig: FormatConfig): OutputConfig =\n" +
			"        super.getOutputConfig(pcmConfig(formatConfig))\n" +
			"\n" +
			"    override fun getAudioOutput(config: OutputConfig): AudioOutput {\n" +
			"        if (config.encoding != C.ENCODING_PCM_16BIT) {\n" +
			"            throw AudioOutputProvider.InitializationException()\n" +
			"        }\n" +
			"        return MyGoAudioOutput(config)\n" +
			"    }\n" +
			"\n" +
			"}\n" +
			"\n" +
			"@UnstableApi\n" +
			"private class MyGoAudioOutput(config: OutputConfig) : PcmOutput(config) {\n" +
			"    private val channels = config.channelMask.countOneBits()\n" +
			"    private val listeners = mutableSetOf<AudioOutput.Listener>()\n" +
			"    private var reportedAdvance = false\n" +
			"    private val scratch by lazy { ByteBuffer.allocateDirect(stagingSize) }\n" +
			"\n" +
			"    override val handle = MusesPcm.open(config.sampleRate, channels).also { id ->\n" +
			"        if (id == 0L) throw AudioOutputProvider.InitializationException()\n" +
			"    }\n" +
			"\n" +
			"    override fun write(buffer: ByteBuffer, encodedAccessUnitCount: Int, presentationTimeUs: Long): Boolean {\n" +
			"        if (!buffer.hasRemaining()) return true\n" +
			"        val offset = buffer.position()\n" +
			"        val written = if (buffer.isDirect) {\n" +
			"            MusesPcm.write(handle, buffer, offset, buffer.remaining())\n" +
			"        } else {\n" +
			"            val count = minOf(scratch.capacity(), buffer.remaining()).let { it - it % frameBytes }\n" +
			"            val view = buffer.duplicate()\n" +
			"            view.limit(offset + count)\n" +
			"            scratch.clear()\n" +
			"            scratch.put(view)\n" +
			"            MusesPcm.write(handle, scratch, 0, count)\n" +
			"        }\n" +
			"        if (written < 0) throw AudioOutput.WriteException(-1, false)\n" +
			"        buffer.position(offset + written)\n" +
			"        return !buffer.hasRemaining()\n" +
			"    }\n" +
			"\n" +
			"    override fun flushed() { reportedAdvance = false }\n" +
			"\n" +
			"    override fun released() {\n" +
			"        listeners.toList().forEach { it.onReleased() }\n" +
			"        listeners.clear()\n" +
			"    }\n" +
			"\n" +
			"    override fun getPositionUs(): Long {\n" +
			"        val position = MusesPcm.positionUs(handle)\n" +
			"        if (position > 0 && !reportedAdvance) {\n" +
			"            reportedAdvance = true\n" +
			"            listeners.toList().forEach { it.onPositionAdvancing(System.currentTimeMillis() - position / 1000) }\n" +
			"        }\n" +
			"        return position\n" +
			"    }\n" +
			"\n" +
			"    override fun addListener(listener: AudioOutput.Listener) { listeners.add(listener) }\n" +
			"    override fun removeListener(listener: AudioOutput.Listener) { listeners.remove(listener) }\n" +
			"}\n",
	},
	false: {
		"DesktopLyricsOverlay.kt": "package com.muses.player.core.media.playback\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import android.content.Context\n" +
			"import android.graphics.Bitmap\n" +
			"import android.graphics.Canvas\n" +
			"import android.graphics.PixelFormat\n" +
			"import android.hardware.input.InputManager\n" +
			"import android.os.*\n" +
			"import android.provider.Settings\n" +
			"import android.view.*\n" +
			"import android.view.accessibility.AccessibilityManager\n" +
			"import com.muses.player.core.lyrics.DesktopLyricsSnapshot\n" +
			"import com.muses.player.core.lyrics.overlayPayload\n" +
			"import kotlinx.coroutines.*\n" +
			"import com.muses.player.core.scrape.*\n" +
			"\n" +
			"@androidx.annotation.Keep\n" +
			"open class SystemThumbnailDecoder {\n" +
			"    // 供 Go 调用。仅在需要系统内容权限、原生降采样或特殊格式解码时进入。\n" +
			"    fun decodeSystemThumbnail(uri: ByteArray, raw: ByteArray): ByteArray? = runCatching {\n" +
			"        fun decode(options: android.graphics.BitmapFactory.Options): Bitmap? {\n" +
			"            if (raw.isNotEmpty()) return android.graphics.BitmapFactory.decodeByteArray(raw, 0, raw.size, options)\n" +
			"            val context = org.koin.core.context.GlobalContext.get().get<Context>()\n" +
			"            val source = android.net.Uri.parse(uri.decodeToString())\n" +
			"            require(source.scheme == \"content\")\n" +
			"            return context.contentResolver.openInputStream(source)?.use {\n" +
			"                android.graphics.BitmapFactory.decodeStream(it, null, options)\n" +
			"            }\n" +
			"        }\n" +
			"        val opts = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }\n" +
			"        decode(opts)\n" +
			"        opts.inSampleSize = OverlayNative.sample(opts.outWidth, opts.outHeight)\n" +
			"        require(opts.inSampleSize > 0)\n" +
			"        opts.inJustDecodeBounds = false\n" +
			"        val image = decode(opts) ?: return@runCatching null\n" +
			"        try {\n" +
			"            val bytes = java.io.ByteArrayOutputStream()\n" +
			"            check(image.compress(Bitmap.CompressFormat.PNG, 100, bytes))\n" +
			"            bytes.toByteArray()\n" +
			"        } finally {\n" +
			"            image.recycle()\n" +
			"        }\n" +
			"    }.getOrNull()\n" +
			"}\n" +
			"\n" +
			"/** 由播放服务持有，不获取焦点；关闭或服务停止时立即移除窗口。 */\n" +
			"class DesktopLyricsOverlay(private val context: Context, private val onClose: () -> Unit,\n" +
			"    private val onLock: () -> Unit, private val onPrevious: () -> Unit,\n" +
			"    private val onPlayPause: () -> Unit, private val onNext: () -> Unit,\n" +
			"    private val onColor: (Long) -> Unit, private val onFontSize: (Int) -> Unit) {\n" +
			"    private val manager = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager\n" +
			"    private val preferences = context.getSharedPreferences(\"desktop_lyrics_window\", Context.MODE_PRIVATE)\n" +
			"    private val handler = Handler(Looper.getMainLooper())\n" +
			"    private val renderer = CoroutineScope(Dispatchers.Default.limitedParallelism(1))\n" +
			"    private var preparation: Job? = null\n" +
			"    private var view: Surface? = null\n" +
			"    private var params: WindowManager.LayoutParams? = null\n" +
			"    private var anchorY = 0\n" +
			"    private var locked = false\n" +
			"    private var controls = OverlayControls(false, false, 0, 22)\n" +
			"    private var accent = 0\n" +
			"    private var color = 0L\n" +
			"    private var page: DesktopLyricsSnapshot? = null\n" +
			"    private var service: DesktopLyricsSnapshot? = null\n" +
			"    private var session = 0L\n" +
			"    private var revision = 0L\n" +
			"    private var generation = 0L\n" +
			"    private var lastSpec: OverlayInput? = null\n" +
			"    private fun changeControls(action: String, size: Int = controls.size) {\n" +
			"        controls = HostApi.Media.overlayControls(actionName = action, visible = controls.visible, editing = controls.editing, size = size)\n" +
			"    }\n" +
			"    private val hideControls = Runnable { changeControls(\"hide\"); refresh() }\n" +
			"\n" +
			"    fun setAccentColor(argb: Int?) { accent = argb ?: 0; refresh() }\n" +
			"    fun setStyle(size: Int, color: Long) {\n" +
			"        changeControls(\"resize\", size)\n" +
			"        this.color = color\n" +
			"        refresh()\n" +
			"    }\n" +
			"    fun setLocked(value: Boolean) {\n" +
			"        if (locked == value) return\n" +
			"        locked = value\n" +
			"        handler.removeCallbacks(hideControls)\n" +
			"        params?.let { applyLock(it); view?.let { v -> manager.updateViewLayout(v, it) } }\n" +
			"        hideControls.run()\n" +
			"    }\n" +
			"\n" +
			"    private fun applyLock(layout: WindowManager.LayoutParams) {\n" +
			"        layout.flags = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or\n" +
			"            if (locked) WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE else 0\n" +
			"        layout.alpha = if (!locked) 1f else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S)\n" +
			"            context.getSystemService(InputManager::class.java).maximumObscuringOpacityForTouch else 0.8f\n" +
			"    }\n" +
			"\n" +
			"    private fun scheduleHide() {\n" +
			"        handler.removeCallbacks(hideControls)\n" +
			"        if (controls.timeout == 0) return\n" +
			"        val timeout = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q)\n" +
			"            context.getSystemService(AccessibilityManager::class.java).getRecommendedTimeoutMillis(controls.timeout,\n" +
			"                AccessibilityManager.FLAG_CONTENT_CONTROLS or AccessibilityManager.FLAG_CONTENT_TEXT or AccessibilityManager.FLAG_CONTENT_ICONS)\n" +
			"        else controls.timeout\n" +
			"        handler.postDelayed(hideControls, timeout.toLong())\n" +
			"    }\n" +
			"\n" +
			"    suspend fun update(id: String, shared: DesktopLyricsSnapshot, fallback: DesktopLyricsSnapshot,\n" +
			"        position: Long, translation: Boolean, playing: Boolean, current: () -> Boolean) {\n" +
			"        if (!Settings.canDrawOverlays(context)) { hide(); return }\n" +
			"        val now = SystemClock.uptimeMillis()\n" +
			"        if (page != shared || service != fallback || session == 0L) {\n" +
			"            val token = generation\n" +
			"            var pending = 0L\n" +
			"            try {\n" +
			"                withContext(Dispatchers.Default) {\n" +
			"                    pending = OverlayNative.open(overlayPayload(id, shared, fallback))\n" +
			"                }\n" +
			"                if (token != generation || !current()) return\n" +
			"                check(pending != 0L) { HostNotice.OverlayRead.text }\n" +
			"                if (session != 0L) OverlayNative.release(session)\n" +
			"                session = pending\n" +
			"                pending = 0L\n" +
			"                page = shared\n" +
			"                service = fallback\n" +
			"                revision = 0\n" +
			"            } finally {\n" +
			"                if (pending != 0L) OverlayNative.release(pending)\n" +
			"            }\n" +
			"        }\n" +
			"        val next = OverlayNative.tick(session, position, now, playing, translation)\n" +
			"        val metrics = context.resources.displayMetrics\n" +
			"        if (revision != next || params?.width != windowWidth(metrics)) {\n" +
			"            revision = next\n" +
			"            refresh()\n" +
			"        } else if (!playing) view?.invalidate()\n" +
			"    }\n" +
			"\n" +
			"    private fun windowWidth(m: android.util.DisplayMetrics) =\n" +
			"        OverlayNative.width(m.widthPixels, m.density)\n" +
			"\n" +
			"    private fun refresh() {\n" +
			"        val handle = session.takeIf { it != 0L } ?: return\n" +
			"        val m = context.resources.displayMetrics\n" +
			"        val spec = OverlayInput(windowWidth(m), m.density.toDouble(), m.scaledDensity.toDouble(),\n" +
			"            controls.size, color, accent.toLong() and 0xffffffffL, controls.visible, controls.editing, handle, revision)\n" +
			"        if (lastSpec == spec) return\n" +
			"        lastSpec = spec\n" +
			"        preparation?.cancel()\n" +
			"        preparation = renderer.launch {\n" +
			"            var frameId = 0L\n" +
			"            try {\n" +
			"                val bytes = OverlayNative.prepare(handle, workflowJson.encodeToString(OverlayInput.serializer(), spec).encodeToByteArray())\n" +
			"                if (bytes.isEmpty()) return@launch\n" +
			"                val frame = workflowJson.decodeFromString(OverlayLayout.serializer(), bytes.decodeToString())\n" +
			"                frameId = frame.ID\n" +
			"                withContext(Dispatchers.Main.immediate) {\n" +
			"                    if (lastSpec == spec && Settings.canDrawOverlays(context)) {\n" +
			"                        install(frame)\n" +
			"                        frameId = 0\n" +
			"                    }\n" +
			"                }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                android.util.Log.w(\"Muses\", HostNotice.OverlayUpdate.text, e)\n" +
			"                withContext(Dispatchers.Main.immediate) { hide() }\n" +
			"            } finally {\n" +
			"                if (frameId != 0L) OverlayNative.release(frameId)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun install(frame: OverlayLayout) {\n" +
			"        val metrics = context.resources.displayMetrics\n" +
			"        val width = frame.Width\n" +
			"        val height = frame.Height\n" +
			"        val current = view ?: Surface()\n" +
			"        val layout = params ?: WindowManager.LayoutParams(width, height,\n" +
			"            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,\n" +
			"            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT).apply {\n" +
			"            gravity = Gravity.TOP or Gravity.LEFT\n" +
			"            x = preferences.getInt(\"x\", (12 * metrics.density).toInt())\n" +
			"            anchorY = preferences.getInt(\"y\", (metrics.heightPixels * 0.18f).toInt())\n" +
			"        }\n" +
			"        layout.width = width\n" +
			"        layout.height = height\n" +
			"        place(layout, layout.x, anchorY, width, height)\n" +
			"        applyLock(layout)\n" +
			"        if (view == null) manager.addView(current, layout) else manager.updateViewLayout(current, layout)\n" +
			"        view = current\n" +
			"        params = layout\n" +
			"        current.bind(frame)\n" +
			"    }\n" +
			"\n" +
			"    private fun place(layout: WindowManager.LayoutParams, x: Int, y: Int, w: Int, h: Int) {\n" +
			"        val screen = context.resources.displayMetrics\n" +
			"        val position = PlaybackNative.overlayPosition(x, y, w, h, screen.widthPixels, screen.heightPixels)\n" +
			"        layout.x = (position ushr 32).toInt()\n" +
			"        layout.y = position.toInt()\n" +
			"    }\n" +
			"\n" +
			"    private fun action(name: String, value: Long) {\n" +
			"        when (name) {\n" +
			"            \"toggle\", \"style\" -> { changeControls(name); refresh() }\n" +
			"            \"close\" -> { hide(); onClose() }\n" +
			"            \"lock\" -> { setLocked(true); onLock() }\n" +
			"            \"prev\" -> onPrevious()\n" +
			"            \"play\" -> onPlayPause()\n" +
			"            \"next\" -> onNext()\n" +
			"            \"color\" -> onColor(value)\n" +
			"            \"size\" -> onFontSize(value.toInt())\n" +
			"        }\n" +
			"        scheduleHide()\n" +
			"    }\n" +
			"\n" +
			"    // Android 只承载透明位图、系统无障碍点击区域和窗口拖动。\n" +
			"    private inner class Surface : OverlayView(this@DesktopLyricsOverlay.context) {\n" +
			"        var frameId = 0L\n" +
			"        private var animated = false\n" +
			"        private lateinit var bitmap: Bitmap\n" +
			"        init { setWillNotDraw(false) }\n" +
			"\n" +
			"        fun bind(frame: OverlayLayout) {\n" +
			"            if (frameId != 0L) OverlayNative.release(frameId)\n" +
			"            frameId = frame.ID\n" +
			"            animated = frame.Animated\n" +
			"            val w = frame.Width\n" +
			"            val h = frame.Height\n" +
			"            if (!::bitmap.isInitialized || bitmap.width != w || bitmap.height != h) {\n" +
			"                bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)\n" +
			"            }\n" +
			"            bindControls(frame, this@DesktopLyricsOverlay::action)\n" +
			"            invalidate()\n" +
			"        }\n" +
			"\n" +
			"        override fun onDraw(canvas: Canvas) {\n" +
			"            if (frameId == 0L) return\n" +
			"            OverlayNative.paint(frameId, bitmap, SystemClock.uptimeMillis())\n" +
			"            canvas.drawBitmap(bitmap, 0f, 0f, null)\n" +
			"            if (animated) postInvalidateDelayed(30L)\n" +
			"        }\n" +
			"\n" +
			"        override fun dispatchTouchEvent(event: MotionEvent): Boolean {\n" +
			"            val layout = params ?: return false\n" +
			"            val touch = handle(event, layout)\n" +
			"            if (touch.begin) this@DesktopLyricsOverlay.handler.removeCallbacks(hideControls)\n" +
			"            if (touch.move) {\n" +
			"                layout.x = touch.x\n" +
			"                layout.y = touch.y\n" +
			"                anchorY = layout.y\n" +
			"                manager.updateViewLayout(this, layout)\n" +
			"            }\n" +
			"            if (touch.save) preferences.edit().putInt(\"x\", layout.x).putInt(\"y\", anchorY).apply()\n" +
			"            if (touch.end) scheduleHide()\n" +
			"            return true\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun hide() {\n" +
			"        preparation?.cancel()\n" +
			"        handler.removeCallbacks(hideControls)\n" +
			"        view?.let {\n" +
			"            runCatching { manager.removeViewImmediate(it) }\n" +
			"            it.releaseInput()\n" +
			"            if (it.frameId != 0L) OverlayNative.release(it.frameId)\n" +
			"        }\n" +
			"        view = null\n" +
			"        params = null\n" +
			"        generation++\n" +
			"        if (session != 0L) OverlayNative.release(session)\n" +
			"        session = 0L\n" +
			"        page = null\n" +
			"        service = null\n" +
			"        lastSpec = null\n" +
			"        controls = controls.copy(visible = false, editing = false, timeout = 0)\n" +
			"    }\n" +
			"}\n",
		"Listening.kt": "package com.muses.player.core.media.playback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"\n" +
			"import android.os.SystemClock\n" +
			"import android.util.Log\n" +
			"import com.muses.player.core.model.playback.RecentPlayEntry\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.*\n" +
			"import java.util.TimeZone\n" +
			"\n" +
			"/** 只传递 Media3 事件和本地时区，播放记录的读写、计时、去重与合并由 Go 处理。 */\n" +
			"object Listening {\n" +
			"    lateinit var request: (ByteArray) -> ByteArray\n" +
			"    private val events = Dispatchers.IO.limitedParallelism(1)\n" +
			"\n" +
			"    suspend fun online(ids: Collection<String>): List<RecentPlayEntry> =\n" +
			"        if (ids.isEmpty()) emptyList() else withContext(Dispatchers.IO) {\n" +
			"            NativeApi.listenOnline(send = request, ids = ids.toList()).orEmpty()\n" +
			"        }\n" +
			"\n" +
			"    suspend fun removeSongs(ids: Collection<String>) = withContext(events) {\n" +
			"        check(NativeApi.listenRemove(send = request, ids = ids.toList()))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun event(action: String, playing: Boolean = false, requested: Boolean = false, entry: RecentPlayEntry? = null) {\n" +
			"        val elapsed = SystemClock.elapsedRealtime()\n" +
			"        withContext(events) {\n" +
			"            val offset = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000\n" +
			"            if (!NativeApi.listenEvent(send = request, action = action, playing = playing, requested = requested, elapsedMs = elapsed, offsetMinutes = offset, entry = entry)) Log.w(\"Muses\", HostNotice.ListeningWrite.text)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"MediaNotificationActions.kt": "package com.muses.player.core.media.playback\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.serialization.json.*\n" +
			"import android.content.Context\n" +
			"import android.provider.Settings\n" +
			"import android.widget.Toast\n" +
			"import androidx.media3.common.Player\n" +
			"import androidx.media3.common.util.UnstableApi\n" +
			"import androidx.media3.session.MediaSession\n" +
			"import com.muses.player.core.data.repository.FavoriteSongsStore\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlinx.serialization.json.boolean\n" +
			"import kotlinx.serialization.json.jsonObject\n" +
			"import kotlinx.serialization.json.jsonPrimitive\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.flow.combine\n" +
			"import kotlinx.coroutines.flow.collectLatest\n" +
			"import kotlinx.coroutines.flow.distinctUntilChanged\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.launch\n" +
			"\n" +
			"/** 通知按钮只读取权威歌曲信息，避免把通知歌词当作歌曲标题收藏。 */\n" +
			"@UnstableApi\n" +
			"internal class MediaNotificationActions(\n" +
			"    private val context: Context,\n" +
			"    private val scope: CoroutineScope,\n" +
			"    private val favorites: FavoriteSongsStore,\n" +
			"    private val songs: SongRepository,\n" +
			"    private val settings: SettingsRepository,\n" +
			") : MediaCallback(scope) {\n" +
			"    private val currentSong = MutableStateFlow<Song?>(null)\n" +
			"    private suspend fun favoriteDecision(song: Song) = withContext(Dispatchers.IO) {\n" +
			"        val path = context.getDatabasePath(\"muses.db\").absolutePath.encodeToByteArray()\n" +
			"        val snapshot = favorites.selectionData(listOf(song)).toString().encodeToByteArray()\n" +
			"        val reply = PlaybackNative.notificationFavorite(path, snapshot)\n" +
			"        if (reply.isEmpty()) null else Json.parseToJsonElement(reply.decodeToString()).jsonObject\n" +
			"    }\n" +
			"\n" +
			"    fun bind(session: MediaSession) {\n" +
			"        val ids = MutableStateFlow(session.player.currentMediaItem?.mediaId)\n" +
			"        session.player.addListener(object : Player.Listener {\n" +
			"            override fun onEvents(player: Player, events: Player.Events) {\n" +
			"                ids.value = player.currentMediaItem?.mediaId\n" +
			"            }\n" +
			"        })\n" +
			"        scope.launch {\n" +
			"            combine(ids, OnlineTrackSession.changes) { id, _ -> id to id?.let { OnlineTrackSession.find(it) } }\n" +
			"                .distinctUntilChanged()\n" +
			"                .collectLatest { (id, online) ->\n" +
			"                    currentSong.value = null\n" +
			"                    currentSong.value = id?.let { songs.getSong(it) ?: online }\n" +
			"                }\n" +
			"        }\n" +
			"        scope.launch {\n" +
			"            val library = GoLibrary.changes\n" +
			"            combine(currentSong, favorites.changes, library, settings.desktopLyricsEnabled) { song, _, _, lyrics ->\n" +
			"                val state = song?.let { favoriteDecision(it) }\n" +
			"                val buttons = HostApi.Media.mediaButtons(state = state ?: JsonNull, enabled = lyrics)\n" +
			"                buttons.map(NotificationBindings::button)\n" +
			"            }.collect { session.setMediaButtonPreferences(it) }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun toggle(session: MediaSession, lyrics: Boolean, id: String?): Int {\n" +
			"        fun current() = session.player.currentMediaItem?.mediaId == id\n" +
			"        val enabled = lyrics && settings.desktopLyricsEnabled.first()\n" +
			"        val song = if (lyrics || id == null) null else songs.getSong(id) ?: OnlineTrackSession.find(id)\n" +
			"        val state = song?.takeIf { current() }?.let { favoriteDecision(it) }\n" +
			"        val plan = HostApi.Media.mediaToggle(lyrics, enabled, lyrics && Settings.canDrawOverlays(context), current(), state ?: JsonNull)\n" +
			"        plan.message?.let(::showMessage)\n" +
			"        return plan.applyEffects({ settings.setDesktopLyricsEnabled(it) }) {\n" +
			"            favorites.commitSelection(requireNotNull(song), requireNotNull(state)).getValue(\"committed\").jsonPrimitive.boolean\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override fun failure(error: Exception) {\n" +
			"        android.util.Log.w(\"MediaNotificationActions\", HostNotice.NotificationAction.text, error)\n" +
			"        showMessage(HostNotice.Retry.text)\n" +
			"    }\n" +
			"\n" +
			"    private fun showMessage(message: String) = Toast.makeText(context, message, Toast.LENGTH_SHORT).show()\n" +
			"}\n",
		"OnlineResolvingDataSourceFactory.kt": "package com.muses.player.core.media.playback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"\n" +
			"import android.net.Uri\n" +
			"import androidx.media3.datasource.DataSource\n" +
			"import androidx.media3.datasource.DataSpec\n" +
			"import androidx.media3.datasource.ResolvingDataSource\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import com.muses.player.core.model.online.OnlineTrackResolver\n" +
			"import com.muses.player.core.model.online.OnlinePlaybackHttp\n" +
			"import java.io.IOException\n" +
			"import java.io.InterruptedIOException\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.runBlocking\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"\n" +
			"/**\n" +
			" * 在线曲目直链解析数据源：MediaItem 保留 `muslx://` 引用，\n" +
			" * 在 **DataSource 真正打开时才**换取 HTTP 直链。\n" +
			" *\n" +
			" * ## 为什么必须这样做（而不是入队前批量解析）\n" +
			" * 初版实现在入队前对**整队**逐首解析，实测 20 首队列需串行等待约 30 秒才开始播放\n" +
			" * （每首含一次脚本调用 + 一次网络请求），用户点播放后长期无反应 = 功能不可用。\n" +
			" * 且在线直链**带时效签名**，预解析的地址在真正播到时可能已失效。\n" +
			" *\n" +
			" * 交给 Media3 的 [ResolvingDataSource] 后：\n" +
			" * - 点播放立即出声（只为当前曲解析一次）；\n" +
			" * - 切歌/重试/拖动时按需解析，每次 open 都是新鲜直链，天然规避过期；\n" +
			" * - 队列语义与本地曲目完全一致（MediaItem 仍持有稳定 `muslx://` 标识）。\n" +
			" *\n" +
			" * 线程：`resolveDataSpec` 在 Media3 的加载线程调用（非主线程），\n" +
			" * 故可用 [runBlocking] 桥接 suspend 解析器；带超时兜底避免加载线程被脚本挂死。\n" +
			" */\n" +
			"class OnlineResolvingDataSourceFactory(\n" +
			"    private val upstreamFactory: DataSource.Factory,\n" +
			"    private val resolver: OnlineTrackResolver,\n" +
			"    /** 单次解析超时；超时视为打开失败，交 Media3 播放错误链处理 */\n" +
			"    private val resolveTimeoutMs: Long = 60_000L,\n" +
			"    /** 解析失败/超时的上报（供 R2 埋点） */\n" +
			"    private val onResolveError: (trackUri: String, error: Throwable?) -> Unit = { _, _ -> },\n" +
			") : DataSource.Factory {\n" +
			"\n" +
			"    override fun createDataSource(): DataSource =\n" +
			"        ResolvingDataSource(upstreamFactory.createDataSource()) { dataSpec ->\n" +
			"            val trackUri = dataSpec.uri.toString()\n" +
			"            val ref = parseOnlineTrack(trackUri) ?: return@ResolvingDataSource dataSpec\n" +
			"            val resolved = try {\n" +
			"                runBlocking { withTimeoutOrNull(resolveTimeoutMs) { resolver.resolve(ref) } }\n" +
			"            } catch (e: InterruptedException) {\n" +
			"                // Media3 取消加载会中断线程；保留中断语义，不作为音源故障上报。\n" +
			"                Thread.currentThread().interrupt()\n" +
			"                throw InterruptedIOException(HostNotice.StreamInterrupted.text).apply { initCause(e) }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw InterruptedIOException(HostNotice.StreamCancelled.text).apply { initCause(e) }\n" +
			"            } catch (e: Exception) {\n" +
			"                onResolveError(trackUri, e)\n" +
			"                throw IOException(\"在线音源直链解析失败：${HostNotice.Unknown.detail(e)}\", e)\n" +
			"            }\n" +
			"            if (resolved == null) {\n" +
			"                val timeout = IOException(\"在线音源直链解析超时（${resolveTimeoutMs} ms）\")\n" +
			"                onResolveError(trackUri, timeout)\n" +
			"                throw timeout\n" +
			"            }\n" +
			"            dataSpec.withUri(Uri.parse(resolved.url))\n" +
			"                .withRequestHeaders(OnlinePlaybackHttp.requestHeaders(dataSpec.httpRequestHeaders))\n" +
			"        }\n" +
			"}\n",
		"OnlineSessionLyricsLoader.kt": "package com.muses.player.core.media.playback\n" +
			"\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.lyrics.DesktopLyricsState\n" +
			"import com.muses.player.core.lyrics.hasPreciseDesktopLyrics\n" +
			"import com.muses.player.core.lyrics.model.LyricsDocument\n" +
			"import com.muses.player.core.lyrics.model.storedLyricDocument\n" +
			"import com.muses.player.core.lyrics.parser.LxLyricParser\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.online.OnlineTrackLyrics\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.delay\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"\n" +
			"/** 播放服务独立加载在线歌词；页面已解析的文档优先，脚本缓存晚到时有限重试。 */\n" +
			"internal class OnlineSessionLyricsLoader(\n" +
			"    private val resolveLyrics: suspend (OnlineTrackRef) -> OnlineTrackLyrics?,\n" +
			"    private val matchLyrics: suspend (Song) -> LyricsDocument?,\n" +
			"    private val sharedLyrics: (String) -> LyricsDocument? = { id ->\n" +
			"        DesktopLyricsState.snapshot.value.takeIf { it.songId == id }?.document\n" +
			"    },\n" +
			") {\n" +
			"    suspend fun load(song: Song, publish: suspend (LyricsDocument) -> Unit) {\n" +
			"        val ref = parseOnlineTrack(song.path) ?: return\n" +
			"        var selected = withContext(Dispatchers.Default) {\n" +
			"            storedLyricDocument(song.lyrics, song.lyricsFormat?.wire)\n" +
			"        }\n" +
			"        selected?.let { publish(it) }\n" +
			"        if (selected?.hasPreciseDesktopLyrics() == true) return\n" +
			"        fun precision(doc: LyricsDocument?) = doc?.let { if (it.hasPreciseDesktopLyrics()) \"precise\" else \"line\" }\n" +
			"        val delays = HostApi.Search.lyricPlanDelays()\n" +
			"        for ((attempt, wait) in delays.withIndex()) {\n" +
			"            if (wait > 0) delay(wait)\n" +
			"            val shared = sharedLyrics(song.id)?.takeIf { it.lines.isNotEmpty() }\n" +
			"            fun step(phase: String, script: LyricsDocument? = null, match: LyricsDocument? = null) =\n" +
			"                HostApi.Search.lyricStep(attempt = attempt, selected = precision(selected), shared = precision(shared),\n" +
			"                    script = precision(script), matched = precision(match), phase = phase)\n" +
			"            val first = step(\"shared\")\n" +
			"            if (first.publish == \"shared\") {\n" +
			"                selected = requireNotNull(shared)\n" +
			"                publish(shared)\n" +
			"            }\n" +
			"            if (first.done) return\n" +
			"            val raw = optional(first.timeout) { resolveLyrics(ref) }\n" +
			"            val script = withContext(Dispatchers.Default) {\n" +
			"                raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }\n" +
			"            }?.takeIf { it.lines.isNotEmpty() }\n" +
			"            val next = step(\"script\", script)\n" +
			"            if (next.publish == \"script\") publish(requireNotNull(script))\n" +
			"            val match = if (next.match) optional(next.timeout) { matchLyrics(song) } else null\n" +
			"            val result = step(\"finish\", script, match)\n" +
			"            selected = when (result.publish) {\n" +
			"                \"selected\" -> selected\n" +
			"                \"matched\" -> match\n" +
			"                else -> script\n" +
			"            }\n" +
			"            selected?.let { publish(it) }\n" +
			"            if (result.done) return\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun <T> optional(timeout: Long, fetch: suspend () -> T?) = try {\n" +
			"        withTimeoutOrNull(timeout) { fetch() }\n" +
			"    } catch (e: CancellationException) { throw e }\n" +
			"    catch (_: Exception) { null }\n" +
			"\n" +
			"}\n",
		"PlaybackAudioOutput.kt": "package com.muses.player.core.media.playback\n" +
			"\n" +
			"import android.content.Context\n" +
			"import android.content.Intent\n" +
			"import androidx.media3.common.util.UnstableApi\n" +
			"import androidx.media3.exoplayer.audio.AudioOutputProvider\n" +
			"\n" +
			"/** 由应用变体提供 PCM 输出，媒体会话和播放控制继续由共享服务管理。 */\n" +
			"@UnstableApi\n" +
			"interface PlaybackAudioOutput {\n" +
			"    fun createAudioOutput(context: Context): AudioOutputProvider\n" +
			"    fun playbackLaunchIntent(context: Context): Intent\n" +
			"}\n",
		"PlaybackQueueOrder.kt": "@file:Suppress(\"UnsafeOptInUsageError\")\n" +
			"\n" +
			"package com.muses.player.core.media.playback\n" +
			"\n" +
			"import androidx.media3.common.C\n" +
			"import androidx.media3.common.Player\n" +
			"import androidx.media3.common.Timeline\n" +
			"\n" +
			"/** 按实际播放顺序返回媒体索引；关闭循环遍历，保证每个队列项只出现一次。 */\n" +
			"internal fun Timeline.playbackQueueIndices(shuffleEnabled: Boolean): List<Int> = buildList {\n" +
			"    var index = getFirstWindowIndex(shuffleEnabled)\n" +
			"    while (index != C.INDEX_UNSET && size < windowCount) {\n" +
			"        add(index)\n" +
			"        index = getNextWindowIndex(index, Player.REPEAT_MODE_OFF, shuffleEnabled)\n" +
			"    }\n" +
			"}\n",
		"PlaybackService.kt": "package com.muses.player.core.media.playback\n" +
			"import com.muses.player.core.model.playback.PlayerConfig\n" +
			"import com.muses.player.core.model.playback.RepeatMode\n" +
			"import com.muses.player.core.data.repository.restoreOnlineSongs\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"import com.muses.player.core.scrape.MediaTitle\n" +
			"import com.muses.player.core.scrape.RecoveryInput\n" +
			"import com.muses.player.core.scrape.RecoveryDecision\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.serialization.json.*\n" +
			"import android.app.Notification\n" +
			"import android.app.PendingIntent\n" +
			"import android.content.Context\n" +
			"import android.content.Intent\n" +
			"import androidx.media3.common.Player\n" +
			"import androidx.media3.common.util.UnstableApi\n" +
			"import androidx.media3.datasource.DataSource\n" +
			"import androidx.media3.datasource.DefaultDataSource\n" +
			"import androidx.media3.datasource.cache.CacheDataSource\n" +
			"import androidx.media3.datasource.okhttp.OkHttpDataSource\n" +
			"import androidx.media3.exoplayer.ExoPlayer\n" +
			"import androidx.media3.session.MediaSession\n" +
			"import androidx.media3.session.MediaSessionService\n" +
			"import androidx.media3.datasource.cache.SimpleCache\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import com.muses.player.core.data.repository.PlaybackStateRepository\n" +
			"import com.muses.player.core.model.playback.toRecentPlayEntry\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.data.tag.AudioTagReader\n" +
			"import com.muses.player.core.lyrics.hasPreciseDesktopLyrics\n" +
			"import com.muses.player.core.lyrics.DesktopLyricsSnapshot\n" +
			"import com.muses.player.core.lyrics.DesktopLyricsState\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.delay\n" +
			"import com.muses.player.core.lyrics.matchDocument\n" +
			"import com.muses.player.core.lyrics.model.LyricsDocument\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.flow.distinctUntilChanged\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.runBlocking\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"import com.muses.player.core.webdav.STREAMING_OKHTTP_QUALIFIER\n" +
			"import okhttp3.OkHttpClient\n" +
			"import org.koin.android.ext.android.inject\n" +
			"import org.koin.android.ext.android.getKoin\n" +
			"import org.koin.core.qualifier.named\n" +
			"\n" +
			"/**\n" +
			" * 播放服务：Media3 MediaSessionService。\n" +
			" * 持有 ExoPlayer，自动处理通知/媒体按钮/音频焦点/蓝牙断连暂停。\n" +
			" *\n" +
			" * P2a Hilt→Koin：`@AndroidEntryPoint` + `@Inject` 字段改 Koin 懒委托（Service 是 Context，直接 `inject()`）。\n" +
			" */\n" +
			"@UnstableApi\n" +
			"class PlaybackService : MediaSessionService() {\n" +
			"\n" +
			"    private var mediaSession: MediaSession? = null\n" +
			"\n" +
			"    /** 流播专用客户端：只带 WebDAV 认证 interceptor，不施加 4 rps 限流（见 [STREAMING_OKHTTP_QUALIFIER]） */\n" +
			"    private val okHttpClient: OkHttpClient by inject(named(STREAMING_OKHTTP_QUALIFIER))\n" +
			"\n" +
			"    /** Media3 流播磁盘缓存：探测性重复 Range 请求命中本地不再发网络（防网关限流） */\n" +
			"    private val playbackCache: SimpleCache by inject()\n" +
			"\n" +
			"    private val playbackStateRepository: PlaybackStateRepository by inject()\n" +
			"    private val errorLogStore: ErrorLogStore by inject()\n" +
			"    private val audioTagReader: AudioTagReader by inject()\n" +
			"    private val songRepository: SongRepository by inject()\n" +
			"    private val settingsRepository: com.muses.player.core.data.repository.SettingsRepository by inject()\n" +
			"\n" +
			"    private var saveJob: kotlinx.coroutines.Job? = null\n" +
			"    private var desktopLyricsOverlay: DesktopLyricsOverlay? = null\n" +
			"\n" +
			"    // ── 通知歌词模式 ──\n" +
			"    /** 原始元数据（切歌时快照；开启歌词模式后不从 player.currentMediaItem 读，防脏读） */\n" +
			"    private var originalTitle: CharSequence? = null\n" +
			"    private var originalArtist: CharSequence? = null\n" +
			"    /** 标记当前 MediaItem 是否已被歌词模式修改过（防重复 replaceMediaItem 触发持久化循环） */\n" +
			"    private var metadataModified = false\n" +
			"    /** 当前曲歌词行缓存（解析一次，position 轮询只做二分查找） */\n" +
			"    private var notificationSession = 0L\n" +
			"    /** 当前曲歌词 LRC 全文原样（随 [SessionLyricsBridge] 注入平台会话 LYRICS key） */\n" +
			"    private var lyricsRaw: String? = null\n" +
			"    private var onlineNotificationLyricsJob: kotlinx.coroutines.Job? = null\n" +
			"    private var notificationLyricsSongId: String? = null\n" +
			"    private var onlineNotificationDocument: com.muses.player.core.lyrics.model.LyricsDocument? = null\n" +
			"    /** 歌词模式已写入当前曲的替换 metadata（值相等即本轮跳过 replaceMediaItem） */\n" +
			"    private var appliedLyricMetadata: androidx.media3.common.MediaMetadata? = null\n" +
			"    /** 流媒体标签晚到后可能重新覆盖会话，限制重新写入频率。 */\n" +
			"    private var lastLyricReassertAt = 0L\n" +
			"    /** 仅真正切歌才清理歌词状态，歌词替换本身也可能触发转场事件。 */\n" +
			"    private var transitionSongId: String? = null\n" +
			"\n" +
			"    // ExoPlayer 强制主线程访问（player-accessed-on-wrong-thread 崩溃防护），\n" +
			"    // 服务生命周期本就在主线程；曲库/DataStore 挂起调用内部自行切 IO\n" +
			"    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)\n" +
			"\n" +
			"    override fun onCreate() {\n" +
			"        super.onCreate()\n" +
			"\n" +
			"        val okHttpFactory = OkHttpDataSource.Factory(okHttpClient)\n" +
			"        // 在线音源：muslx:// → HTTP 直链的换取放在**缓存内层**。\n" +
			"        // 这样缓存键是稳定的 muslx:// 标识（而非每次都变的签名 URL），重播可命中缓存；\n" +
			"        // 解析发生在真正 open 时，点播放立即出声、切歌按需解析，天然规避直链过期。\n" +
			"        val onlineResolver = runCatching {\n" +
			"            org.koin.core.context.GlobalContext.get().getOrNull<com.muses.player.core.model.online.OnlineTrackResolver>()\n" +
			"        }.getOrNull()\n" +
			"        val networkFactory: DataSource.Factory = if (onlineResolver == null) {\n" +
			"            okHttpFactory\n" +
			"        } else {\n" +
			"            OnlineResolvingDataSourceFactory(\n" +
			"                upstreamFactory = okHttpFactory,\n" +
			"                resolver = onlineResolver,\n" +
			"                onResolveError = { uri, e ->\n" +
			"                    errorLogStore.log(\n" +
			"                        ErrorLogStore.Level.WARN, \"Playback\",\n" +
			"                        \"在线直链解析失败（DataSource 打开期）uri=${uri.take(60)}：${e?.message}\",\n" +
			"                        e,\n" +
			"                    )\n" +
			"                },\n" +
			"            )\n" +
			"        }\n" +
			"        // CacheDataSource 边播边缓存：首次播放仍立即出声，但 ExoPlayer 对未知时长 mp3/flac 的\n" +
			"        // 探测性重复打开会命中本地缓存不再发网络请求，避免触发网关（Cloudflare）限流；\n" +
			"        // 出错时回落上游不阻断播放。file:// 由 DefaultDataSource 外层分派，不经缓存。\n" +
			"        val player = PlayerBindings.create(this, playbackCache, networkFactory, application as PlaybackAudioOutput)\n" +
			"        serviceScope.launch {\n" +
			"            settingsRepository.audioFocusEnabled.distinctUntilChanged().collect { enabled ->\n" +
			"                player.setAudioAttributes(PlayerBindings.attributes, enabled)\n" +
			"            }\n" +
			"        }\n" +
			"        // 注：media3 1.11 无 Player.setPreloadItems（相邻预加载 API 在 1.13+），默认不会预加载整队列；\n" +
			"        // 真正触发 429 的是流播 Range 被 4 rps 限流饿死，已通过流播专用 client（named streamingOkHttp）剥离限流解决。\n" +
			"        // 若实测恢复队列（465 首）一次性 prepare 仍发全列请求，再改为「只 prepare 当前曲 + 下一首」分批加载。\n" +
			"\n" +
			"        // 通知卡片点击回应用：Media3 通知的 contentIntent 取自 sessionActivity，\n" +
			"        // 缺省 null 即点击无反应（小米等：别家点卡片回应用，我方无反应即此缺口）。\n" +
			"        // 本版 setSessionActivity 不接受 null，取不到启动意图时保持缺省（行为不变，不崩溃）。\n" +
			"        val notificationActions = MediaNotificationActions(this, serviceScope, getKoin().get(), songRepository, settingsRepository)\n" +
			"        val sessionBuilder = MediaSession.Builder(this, player).setCallback(notificationActions)\n" +
			"        buildSessionActivity()?.let { sessionBuilder.setSessionActivity(it) }\n" +
			"        mediaSession = sessionBuilder.build()\n" +
			"        notificationActions.bind(checkNotNull(mediaSession))\n" +
			"\n" +
			"        // 09-07 定案：媒体通知口径 = 上面标题、下面艺术家，专辑不进通知（与迷你条窄屏形态一致）；\n" +
			"        // media3 1.11 默认行为相同，此处显式锁定防止后续升级改默认值。MediaMetadata.albumTitle\n" +
			"        // 保留不删——蓝牙/车载（AVRCP）仍需要专辑名。\n" +
			"        // 口径 provider：标题/艺术家显式锁定（与迷你条窄屏形态一致，防升级改默认值）\n" +
			"        setMediaNotificationProvider(PlayerBindings.notifications(this, ::decorateFocusNotification))\n" +
			"\n" +
			"        player.addListener(persistenceListener)\n" +
			"        // 09-07 通知歌词模式：监听开关 + 歌词 + 播放位置，动态替换 MediaMetadata\n" +
			"        startNotificationLyricsMonitoring(player)\n" +
			"        startDesktopLyricsMonitoring(player)\n" +
			"        // ExoPlayer 只能在主线程访问：恢复流程在后台查库，player 操作投递主线程\n" +
			"        val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())\n" +
			"        serviceScope.launch {\n" +
			"            val initial = playerConfig(player)\n" +
			"            val config = playbackStateRepository.readConfig()\n" +
			"            applyRestoredConfig(player, config, initial)\n" +
			"            restoreFromSnapshot(player) { block -> mainHandler.post { block() } }\n" +
			"        }\n" +
			"        // 听歌统计：播放中按节拍结算已播时长（暂停即结算、恢复才起新段），统计页据此近似实时刷新；\n" +
			"        // 一个节拍内的未落盘量在服务销毁时由 flush 兜底\n" +
			"        serviceScope.launch {\n" +
			"            while (true) {\n" +
			"                kotlinx.coroutines.delay(PlayerBindings.checkpoint)\n" +
			"                Listening.event(\"checkpoint\")\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 冷启动恢复（规格书 = queue.ts loadQueueData + session.ts loadPlaybackSession）：\n" +
			"     * 应用配置 → 按快照重建队列（已被曲库删除的歌曲自然过滤）→ seekTo 上次进度。\n" +
			"     * 只恢复不自动播放（playWhenReady 保持 false）。\n" +
			"     */\n" +
			"    private var lastConfig: PlayerConfig? = null\n" +
			"    private fun playerConfig(player: Player) = PlayerConfig(\n" +
			"        repeatMode = if (player.repeatMode == Player.REPEAT_MODE_ONE) RepeatMode.ONE else RepeatMode.ALL,\n" +
			"        shuffleEnabled = player.shuffleModeEnabled,\n" +
			"    )\n" +
			"\n" +
			"    private fun applyRestoredConfig(player: Player, config: PlayerConfig, initial: PlayerConfig) {\n" +
			"        // 读取期间用户已经切换的模式优先。两项都恢复后才允许写回。\n" +
			"        val current = playerConfig(player)\n" +
			"        if (current.repeatMode == initial.repeatMode) {\n" +
			"            player.repeatMode = if (config.repeatMode == RepeatMode.ONE) Player.REPEAT_MODE_ONE else Player.REPEAT_MODE_ALL\n" +
			"        }\n" +
			"        if (current.shuffleEnabled == initial.shuffleEnabled) player.shuffleModeEnabled = config.shuffleEnabled\n" +
			"        lastConfig = config\n" +
			"        saveConfigIfChanged(player)\n" +
			"    }\n" +
			"\n" +
			"    private fun saveConfigIfChanged(player: Player) {\n" +
			"        val previous = lastConfig ?: return\n" +
			"        val config = playerConfig(player)\n" +
			"        if (config == previous) return\n" +
			"        lastConfig = config\n" +
			"        serviceScope.launch { playbackStateRepository.writeConfig(config) }\n" +
			"    }\n" +
			"\n" +
			"    // ── 通知歌词模式 ──\n" +
			"\n" +
			"    /** 桌面歌词独立于通知开关，优先复用播放页，页面被回收时由服务兜底。 */\n" +
			"    private fun onlineLyricsLoader(): OnlineSessionLyricsLoader {\n" +
			"        val resolver = getKoin().getOrNull<com.muses.player.core.model.online.OnlineTrackMetadataResolver>()\n" +
			"        val matcher = getKoin().getOrNull<com.muses.player.core.lyrics.LyricsMatcher>()\n" +
			"        return OnlineSessionLyricsLoader(\n" +
			"            resolveLyrics = { resolver?.resolveLyrics(it) },\n" +
			"            matchLyrics = {\n" +
			"                matcher?.matchDocument(songId = it.id, title = it.title, artist = it.artist,\n" +
			"                    album = it.album, durationMs = it.durationMs, durationSec = it.durationSec, songPath = it.path)\n" +
			"            },\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    private fun loadOnlineLyrics(song: Song, tag: String, current: () -> Boolean,\n" +
			"        accept: suspend (LyricsDocument) -> Unit) = serviceScope.launch {\n" +
			"        try {\n" +
			"            onlineLyricsLoader().load(song) { selected ->\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                if (current()) accept(selected)\n" +
			"            }\n" +
			"        } catch (e: CancellationException) { throw e }\n" +
			"        catch (e: Exception) {\n" +
			"            errorLogStore.log(ErrorLogStore.Level.WARN, tag, \"在线歌词加载失败：${e.message}\", e)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun startDesktopLyricsMonitoring(player: Player) {\n" +
			"        val controls = LyricControls(this, player, serviceScope, settingsRepository)\n" +
			"        val overlay = controls.overlay\n" +
			"        desktopLyricsOverlay = overlay\n" +
			"        serviceScope.launch {\n" +
			"            var coverUri: String? = null\n" +
			"            var allowArtworkFallback = true\n" +
			"            var lastCoverRead = 0L\n" +
			"            var colorKey: Pair<String?, String?>? = null\n" +
			"            var colorJob: kotlinx.coroutines.Job? = null\n" +
			"            var lastId: String? = null\n" +
			"            var fallback = DesktopLyricsSnapshot()\n" +
			"            var lastRead = 0L\n" +
			"            var lyricsJob: kotlinx.coroutines.Job? = null\n" +
			"            while (true) {\n" +
			"                kotlinx.coroutines.delay(100)\n" +
			"                val id = player.currentMediaItem?.mediaId\n" +
			"                if (!controls.enabled || id == null || !android.provider.Settings.canDrawOverlays(this@PlaybackService)) {\n" +
			"                    overlay.hide()\n" +
			"                    lyricsJob?.cancel()\n" +
			"                    lyricsJob = null\n" +
			"                    lastId = null\n" +
			"                    colorJob?.cancel()\n" +
			"                    colorJob = null\n" +
			"                    colorKey = null\n" +
			"                    continue\n" +
			"                }\n" +
			"                try {\n" +
			"                    val now = android.os.SystemClock.elapsedRealtime()\n" +
			"                    val shared = DesktopLyricsState.snapshot.value\n" +
			"                    val poll = PlaybackNative.lyricPoll(now, lastRead, lastCoverRead, id != lastId,\n" +
			"                        shared.songId == id && shared.document?.hasPreciseDesktopLyrics() == true)\n" +
			"                    if (poll and 1 != 0) {\n" +
			"                        lyricsJob?.cancel()\n" +
			"                        lyricsJob = null\n" +
			"                        overlay.hide()\n" +
			"                        fallback = DesktopLyricsSnapshot(id,\n" +
			"                            player.mediaMetadata.title?.toString().orEmpty(), player.mediaMetadata.artist?.toString())\n" +
			"                        lastId = id\n" +
			"                    }\n" +
			"                    val song = if (poll and 6 != 0) songRepository.getSong(id)\n" +
			"                        ?: OnlineTrackSession.find(id) else null\n" +
			"                    if (poll and 2 != 0) {\n" +
			"                        lastCoverRead = now\n" +
			"                        coverUri = song?.coverUri\n" +
			"                        allowArtworkFallback = song?.metaSources?.cover == null\n" +
			"                    }\n" +
			"                    if (poll and 4 != 0) {\n" +
			"                        lastRead = now\n" +
			"                        if (song != null) {\n" +
			"                            if (!controls.enabled || player.currentMediaItem?.mediaId != id) continue\n" +
			"                            coverUri = song.coverUri\n" +
			"                            val source = PlaybackNative.desktopSource(\n" +
			"                                com.muses.player.core.model.online.parseOnlineTrack(song.path) != null,\n" +
			"                                fallback.document != null, fallback.document?.hasPreciseDesktopLyrics() == true,\n" +
			"                                lyricsJob != null)\n" +
			"                            if (source and 1 != 0) fallback = DesktopLyricsSnapshot(\n" +
			"                                id, song.title, song.artist, raw = song.lyrics, format = song.lyricsFormat?.wire)\n" +
			"                            if (source and 2 != 0) lyricsJob = loadOnlineLyrics(song, \"DesktopLyrics\",\n" +
			"                                { controls.enabled && player.currentMediaItem?.mediaId == id }) { selected ->\n" +
			"                                fallback = DesktopLyricsSnapshot(id, song.title, song.artist, selected)\n" +
			"                            }\n" +
			"                        }\n" +
			"                    }\n" +
			"                    if (!controls.enabled || player.currentMediaItem?.mediaId != id) continue\n" +
			"                    val artwork = if (controls.coverAccentEnabled) coverUri?.takeIf { it.isNotBlank() }\n" +
			"                        ?: player.mediaMetadata.artworkUri?.toString()?.takeIf { allowArtworkFallback } else null\n" +
			"                    val nextColorKey = id to artwork\n" +
			"                    if (nextColorKey != colorKey) {\n" +
			"                        colorJob?.cancel()\n" +
			"                        colorKey = nextColorKey\n" +
			"                        overlay.setAccentColor(null)\n" +
			"                        colorJob = artwork?.let { uri -> launch {\n" +
			"                            val color = try {\n" +
			"                                kotlinx.coroutines.withContext(Dispatchers.IO) {\n" +
			"                                    OverlayNative.accent(uri.encodeToByteArray()).takeUnless { it == 0 }\n" +
			"                                }\n" +
			"                            } catch (e: CancellationException) { throw e }\n" +
			"                            catch (_: Exception) { null }\n" +
			"                            if (controls.enabled && controls.coverAccentEnabled && player.currentMediaItem?.mediaId == id && colorKey == nextColorKey) {\n" +
			"                                overlay.setAccentColor(color)\n" +
			"                                if (color == null) {\n" +
			"                                    kotlinx.coroutines.delay(30_000)\n" +
			"                                    if (colorKey == nextColorKey) colorKey = null\n" +
			"                                }\n" +
			"                            }\n" +
			"                        } }\n" +
			"                    }\n" +
			"                    overlay.update(id, shared, fallback, player.currentPosition, controls.translation, player.isPlaying) {\n" +
			"                        controls.enabled && player.currentMediaItem?.mediaId == id\n" +
			"                    }\n" +
			"                } catch (e: CancellationException) {\n" +
			"                    throw e\n" +
			"                } catch (e: Exception) {\n" +
			"                    overlay.hide()\n" +
			"                    errorLogStore.log(ErrorLogStore.Level.WARN, \"DesktopLyrics\", \"桌面歌词更新失败：${e.message}\", e)\n" +
			"                    kotlinx.coroutines.delay(1_000)\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    // 系统只接收已经构建好的模板与缩略图。附加失败时仍保留原媒体通知。\n" +
			"    private fun decorateFocusNotification(notification: android.app.Notification) {\n" +
			"        if (!PlaybackNative.focusSupported()) return\n" +
			"        runCatching {\n" +
			"            val extras = notification.extras ?: return\n" +
			"            val title = extras.getCharSequence(android.app.Notification.EXTRA_TITLE)?.toString().orEmpty()\n" +
			"            val artist = extras.getCharSequence(android.app.Notification.EXTRA_TEXT)?.toString().orEmpty()\n" +
			"            val cover = runCatching icon@{\n" +
			"                val drawable = notification.getLargeIcon()?.loadDrawable(this) ?: return@icon null\n" +
			"                val size = PlaybackNative.focusSize(drawable.intrinsicWidth, drawable.intrinsicHeight)\n" +
			"                android.graphics.Bitmap.createBitmap(\n" +
			"                    (size ushr 32).toInt(), size.toInt(),\n" +
			"                    android.graphics.Bitmap.Config.ARGB_8888,\n" +
			"                ).also {\n" +
			"                    drawable.setBounds(0, 0, it.width, it.height)\n" +
			"                    drawable.draw(android.graphics.Canvas(it))\n" +
			"                }\n" +
			"            }.getOrNull()\n" +
			"            val param = PlaybackNative.focusNotification(title.encodeToByteArray(), artist.encodeToByteArray(), cover != null)\n" +
			"            if (param.isEmpty()) return\n" +
			"            if (cover != null) extras.putBundle(\"miui.focus.pics\", android.os.Bundle().apply {\n" +
			"                putParcelable(\"miui.focus.pic_ticker\", cover)\n" +
			"                putParcelable(\"miui.focus.pic_cover\", cover)\n" +
			"            })\n" +
			"            extras.putString(\"miui.focus.param\", param.decodeToString())\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 监听 [SettingsRepository.notificationLyricsEnabled]，开启后：\n" +
			"     * - 标题位置显示当前歌词行\n" +
			"     * - 艺术家位置显示原始标题与原始艺术家；两项都有值时以「 - 」分隔\n" +
			"     * 关闭时恢复原始 MediaMetadata。\n" +
			"     */\n" +
			"    private fun cancelNotificationLookup() {\n" +
			"        onlineNotificationLyricsJob?.cancel()\n" +
			"        onlineNotificationLyricsJob = null\n" +
			"        notificationLyricsSongId = null\n" +
			"    }\n" +
			"\n" +
			"    private fun startNotificationLyricsMonitoring(player: Player) {\n" +
			"        serviceScope.launch {\n" +
			"            var enabled = false\n" +
			"            var previous: String? = null\n" +
			"            var lastRead = 0L\n" +
			"            launch {\n" +
			"                settingsRepository.notificationLyricsEnabled.collect {\n" +
			"                    enabled = it\n" +
			"                    if (!it) {\n" +
			"                        previous = null\n" +
			"                        cancelNotificationLookup()\n" +
			"                        restoreNotificationMetadata(player)\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            while (true) {\n" +
			"                delay(100)\n" +
			"                if (!enabled) continue\n" +
			"                val id = player.currentMediaItem?.mediaId\n" +
			"                fun current() = enabled && player.currentMediaItem?.mediaId == id\n" +
			"                try {\n" +
			"                    val shared = DesktopLyricsState.snapshot.value\n" +
			"                    val document = shared.document?.takeIf { shared.songId == id && it.lines.isNotEmpty() }\n" +
			"                    val flags = PlaybackNative.notificationPoll(android.os.SystemClock.elapsedRealtime(), lastRead,\n" +
			"                        id != previous, id != null, notificationSession != 0L,\n" +
			"                        id != null && OnlineTrackSession.find(id) != null,\n" +
			"                        document != null && document !== onlineNotificationDocument)\n" +
			"                    if (flags and 1 != 0) {\n" +
			"                        cancelNotificationLookup()\n" +
			"                        clearNotificationLyrics()\n" +
			"                        SessionLyricsBridge.push(mediaSession, null)\n" +
			"                        metadataModified = false\n" +
			"                        appliedLyricMetadata = null\n" +
			"                        snapshotOriginalMetadata(player)\n" +
			"                    }\n" +
			"                    if (!current()) continue\n" +
			"                    if (flags and 2 != 0) {\n" +
			"                        parseCurrentSongLyrics(requireNotNull(id), ::current)\n" +
			"                        if (!current()) continue\n" +
			"                        lastRead = android.os.SystemClock.elapsedRealtime()\n" +
			"                    }\n" +
			"                    previous = id\n" +
			"                    if (flags and 4 != 0 && DesktopLyricsState.snapshot.value === shared) {\n" +
			"                        onlineNotificationLyricsJob?.cancel()\n" +
			"                        installNotificationLyrics(document, null, current = ::current)\n" +
			"                    }\n" +
			"                    if (current()) updateNotificationMetadataWithLyric(player)\n" +
			"                } catch (e: CancellationException) { throw e }\n" +
			"                catch (e: Exception) {\n" +
			"                    errorLogStore.log(ErrorLogStore.Level.WARN, \"NotificationLyrics\", \"歌词通知更新失败，下轮重试：${e.message}\", e)\n" +
			"                    previous = null\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun snapshotOriginalMetadata(player: Player) {\n" +
			"        if (metadataModified) return\n" +
			"        val item = player.currentMediaItem ?: return\n" +
			"        // 快照优先走 曲库：媒体元数据的 title 可能是「标题-艺术家」等解析拼接值，\n" +
			"        // 而 artist 字段才是库里的原始艺术家；车机展示的 ucar.* 直接依赖该快照。\n" +
			"        // 查库失败（如在线曲目）回退媒体元数据，行为不变。\n" +
			"        val dbSong = withTimeoutOrNull(500) {\n" +
			"            songRepository.getSong(item.mediaId)\n" +
			"        }\n" +
			"        if (player.currentMediaItem?.mediaId != item.mediaId) return\n" +
			"        val online = OnlineTrackSession.find(item.mediaId)\n" +
			"        val original = HostApi.Media.mediaMetadata(\n" +
			"            library = MediaTitle(dbSong?.title, dbSong?.artist),\n" +
			"            online = MediaTitle(online?.title, online?.artist),\n" +
			"            item = MediaTitle(item.mediaMetadata.title?.toString(), item.mediaMetadata.artist?.toString()),\n" +
			"        )\n" +
			"        originalTitle = original.title\n" +
			"        originalArtist = original.artist\n" +
			"        trackLabel = original.label.orEmpty()\n" +
			"    }\n" +
			"\n" +
			"    private var trackLabel = \"\"\n" +
			"\n" +
			"    private suspend fun parseCurrentSongLyrics(songId: String, current: () -> Boolean) {\n" +
			"        val song = kotlinx.coroutines.withContext(Dispatchers.IO) { songRepository.getSong(songId) }\n" +
			"            ?: OnlineTrackSession.find(songId) ?: return\n" +
			"        if (!current()) return\n" +
			"        if (song.sourceType == com.muses.player.core.model.SourceType.ONLINE) {\n" +
			"            if (notificationLyricsSongId == songId) return\n" +
			"            notificationLyricsSongId = songId\n" +
			"            onlineNotificationLyricsJob = loadOnlineLyrics(song, \"NotificationLyrics\", current) {\n" +
			"                installNotificationLyrics(it, null, current = current)\n" +
			"            }\n" +
			"        } else installNotificationLyrics(null, song.lyrics, song.lyricsFormat?.wire, current)\n" +
			"    }\n" +
			"\n" +
			"    private fun updateNotificationMetadataWithLyric(player: Player) {\n" +
			"        val session = mediaSession ?: return\n" +
			"        if (notificationSession == 0L) {\n" +
			"            if (metadataModified) restoreNotificationMetadata(player)\n" +
			"            return\n" +
			"        }\n" +
			"        val lyricLine = OverlayNative.lineText(notificationSession, player.currentPosition).decodeToString().ifEmpty { null }\n" +
			"        if (lyricLine != null) {\n" +
			"            val metadata = PlaybackMetadataUpdates.notificationText(player.mediaMetadata, lyricLine, trackLabel)\n" +
			"            // 相同值跳过：媒体元数据没变就不反复 replaceMediaItem（每轮 Timeline 变更都会触发\n" +
			"            // 持久化保存），车机端同值 setMetadata 也少一次通知刷新。\n" +
			"            val now = android.os.SystemClock.elapsedRealtime()\n" +
			"            val sessionOverwritten = PlaybackMetadataUpdates.overwritten(player.mediaMetadata, metadata)\n" +
			"            if (PlaybackNative.reassertLine(now, lastLyricReassertAt, metadata != appliedLyricMetadata, sessionOverwritten)) {\n" +
			"                if (!player.replaceMetadata(metadata)) return\n" +
			"                appliedLyricMetadata = metadata\n" +
			"                metadataModified = true\n" +
			"                lastLyricReassertAt = now\n" +
			"            }\n" +
			"        }\n" +
			"        // 注入会话歌词 key 放在 replaceMediaItem **之后**：替换会让 media3 整体重建 metadata\n" +
			"        // （白名单重建），把刚注入的 LYRICS/ucar.* 抹掉——先注入后替换等于每换一行歌词都\n" +
			"        // 白注入一次、空窗到下一轮轮询（≤100ms）；先替换再注入则 key 在本次即生效。\n" +
			"        SessionLyricsBridge.push(\n" +
			"            session,\n" +
			"            lyricsRaw = lyricsRaw,\n" +
			"            ucarTitle = originalTitle?.toString(),\n" +
			"            ucarArtist = originalArtist?.toString(),\n" +
			"            ucarLine = lyricLine,\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    /** 恢复原始 MediaMetadata（关闭歌词模式或切歌时） */\n" +
			"    private fun restoreNotificationMetadata(player: Player) {\n" +
			"        clearNotificationLyrics()\n" +
			"        val origTitle = originalTitle ?: return\n" +
			"        val origArtist = originalArtist\n" +
			"        val metadata = PlaybackMetadataUpdates.notificationText(player.mediaMetadata, origTitle, origArtist)\n" +
			"        if (!player.replaceMetadata(metadata)) return\n" +
			"        metadataModified = false\n" +
			"        appliedLyricMetadata = null\n" +
			"        // 关歌词模式/切歌走此恢复：清掉平台会话里的歌词 key（media3 若已重建 metadata 则幂等跳过）\n" +
			"        SessionLyricsBridge.push(mediaSession, null)\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 冷启动恢复（后台读库；[onMain] 把 ExoPlayer 调用投递回主线程）：\n" +
			"     * 按快照重建队列（已被曲库删除的歌曲自然过滤）→ seekTo 上次进度。\n" +
			"     * 只恢复不自动播放（playWhenReady 保持 false）。\n" +
			"     */\n" +
			"    private suspend fun restoreFromSnapshot(player: Player, onMain: (() -> Unit) -> Unit) {\n" +
			"        val snapshot = playbackStateRepository.readSnapshot() ?: return\n" +
			"        if (snapshot.items.isEmpty()) return\n" +
			"\n" +
			"        val ids = snapshot.items.map { it.songId }\n" +
			"        val online = snapshot.restoreOnlineSongs(Listening.online(ids))\n" +
			"        val onlineById = online.associateBy { it.id }\n" +
			"        val local = songRepository.getSongs(ids)\n" +
			"        val plan = HostApi.Media.restoreTimeline(ids, local.keys.toList(), onlineById.keys.toList(),\n" +
			"            snapshot.currentSongId, snapshot.positionMs)\n" +
			"        if (plan.ids.isEmpty()) return\n" +
			"        val items = plan.ids.map { (local[it] ?: onlineById.getValue(it)).mediaItem() }\n" +
			"        onMain {\n" +
			"            if (player.mediaItemCount != 0) return@onMain\n" +
			"            OnlineTrackSession.remember(online)\n" +
			"            player.setMediaItems(items, plan.index, plan.position)\n" +
			"            player.prepare()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun scheduleSnapshotSave(player: Player) {\n" +
			"        saveJob?.cancel()\n" +
			"        saveJob = serviceScope.launch {\n" +
			"            kotlinx.coroutines.delay(PlayerBindings.snapshotDelay)\n" +
			"            saveSnapshotNow(player)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun saveSnapshotNow(player: Player, config: PlayerConfig? = null) {\n" +
			"        val ids = (0 until player.mediaItemCount).map { player.getMediaItemAt(it).mediaId }\n" +
			"        val snapshot = HostApi.Media.mediaSnapshot(\n" +
			"            queue = ids,\n" +
			"            current = player.currentMediaItem?.mediaId,\n" +
			"            index = player.currentMediaItemIndex,\n" +
			"            position = player.currentPosition,\n" +
			"        )\n" +
			"        if (config == null) playbackStateRepository.writeSnapshot(snapshot)\n" +
			"        else playbackStateRepository.writeSession(snapshot, config)\n" +
			"    }\n" +
			"\n" +
			"    private val persistenceListener = object : Player.Listener {\n" +
			"\n" +
			"        /**\n" +
			"         * 播放失败自动恢复（规格书 = controller.ts 播放失败分支）：\n" +
			"         * 登记失败曲 → 沿 active order 回绕查找未尝试候选 → seek+prepare+play；\n" +
			"         * 无候选才停止并暴露安全文案。\n" +
			"         */\n" +
			"        override fun onPlayerError(error: androidx.media3.common.PlaybackException) {\n" +
			"            val player = mediaSession?.player ?: return\n" +
			"            val item = player.currentMediaItem\n" +
			"            val response = generateSequence(error.cause) { it.cause }.take(64)\n" +
			"                .filterIsInstance<androidx.media3.datasource.HttpDataSource.InvalidResponseCodeException>().firstOrNull()\n" +
			"            val order = player.currentTimeline.playbackQueueIndices(player.shuffleModeEnabled)\n" +
			"            val input = RecoveryInput(order, error.errorCode, item?.mediaMetadata?.title?.toString(),\n" +
			"                item?.localConfiguration?.uri?.toString(), response?.dataSpec?.uri?.host,\n" +
			"                error.errorCodeName, PlaybackSourceMetadata.sourceType(item)?.name, response?.responseCode,\n" +
			"                item?.mediaId, player.currentMediaItemIndex, order.map { player.getMediaItemAt(it).mediaId })\n" +
			"            val payload = Json.encodeToString(RecoveryInput.serializer(), input).encodeToByteArray()\n" +
			"            val decision = Json.decodeFromString<RecoveryDecision>(PlaybackNative.recoverQueue(payload).decodeToString())\n" +
			"            errorLogStore.log(ErrorLogStore.Level.ERROR, \"Playback\", decision.Report.detail, error)\n" +
			"            decision.Report.warning?.let { errorLogStore.log(ErrorLogStore.Level.WARN, \"Playback\", it, error) }\n" +
			"            PlaybackNative.error = decision.Visible\n" +
			"            if (decision.Stop) {\n" +
			"                player.stop()\n" +
			"            } else if (decision.Next in 0 until player.mediaItemCount) {\n" +
			"                player.seekTo(decision.Next, 0)\n" +
			"                player.prepare()\n" +
			"                player.playWhenReady = true\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"        override fun onEvents(player: Player, events: Player.Events) {\n" +
			"            val id = player.currentMediaItem?.mediaId\n" +
			"            val plan = MediaEvents(events, id != transitionSongId)\n" +
			"            if (plan.config) saveConfigIfChanged(player)\n" +
			"            if (plan.save) scheduleSnapshotSave(player)\n" +
			"            if (!plan.reset) return\n" +
			"            metadataModified = false\n" +
			"            appliedLyricMetadata = null\n" +
			"            transitionSongId = id\n" +
			"            if (id == null) return\n" +
			"            val requested = player.playWhenReady\n" +
			"            val playing = player.isPlaying\n" +
			"            serviceScope.launch {\n" +
			"                val local = songRepository.getSong(id)\n" +
			"                val song = local ?: OnlineTrackSession.find(id) ?: return@launch\n" +
			"                Listening.event(\"transition\", playing, requested, song.toRecentPlayEntry(System.currentTimeMillis()))\n" +
			"                if (local == null || local.sourceType == com.muses.player.core.model.SourceType.ONLINE) return@launch\n" +
			"                kotlinx.coroutines.withContext(Dispatchers.IO) {\n" +
			"                    try {\n" +
			"                        val tags = audioTagReader.readTagForUpdate(local.path, id)\n" +
			"                        com.muses.player.core.media.scanner.PlaybackLazyScan.merge(local, tags)?.let { songRepository.upsert(it) }\n" +
			"                    } catch (e: CancellationException) { throw e }\n" +
			"                    catch (e: Exception) {\n" +
			"                        errorLogStore.log(ErrorLogStore.Level.WARN, \"PlaybackLazyScan\", \"读取标签失败 id=$id\", e)\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"        override fun onIsPlayingChanged(isPlaying: Boolean) {\n" +
			"            val player = mediaSession?.player ?: return\n" +
			"            serviceScope.launch {\n" +
			"                Listening.event(\"state\", isPlaying && player.currentMediaItem != null)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun clearNotificationLyrics() {\n" +
			"        if (notificationSession != 0L) OverlayNative.release(notificationSession)\n" +
			"        notificationSession = 0L\n" +
			"        onlineNotificationDocument = null\n" +
			"        lyricsRaw = null\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun installNotificationLyrics(document: LyricsDocument?, raw: String?, format: String? = null, current: () -> Boolean) {\n" +
			"        if ((document?.lines.isNullOrEmpty() && raw.isNullOrBlank()) || !current()) return\n" +
			"        var pending = 0L\n" +
			"        try {\n" +
			"            val full = kotlinx.coroutines.withContext(Dispatchers.Default) {\n" +
			"                val payload = if (document != null) com.muses.player.core.lyrics.notificationPayload(document)\n" +
			"                else org.json.JSONObject().put(\"service\", org.json.JSONObject().put(\"raw\", raw).put(\"format\", format))\n" +
			"                    .toString().encodeToByteArray()\n" +
			"                pending = OverlayNative.open(payload)\n" +
			"                if (pending == 0L) return@withContext null\n" +
			"                raw ?: OverlayNative.sessionLrc(pending).decodeToString()\n" +
			"            }\n" +
			"            if (full == null || !current()) return\n" +
			"            clearNotificationLyrics()\n" +
			"            notificationSession = pending\n" +
			"            pending = 0L\n" +
			"            onlineNotificationDocument = document.takeIf { raw == null }\n" +
			"            lyricsRaw = full\n" +
			"        } finally {\n" +
			"            if (pending != 0L) OverlayNative.release(pending)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 回应用启动意图（通知卡片/系统卡片点击用）。\n" +
			"     *\n" +
			"     * 经包名取启动意图，不直引 :app 的 MainActivity——core:media 不能反向依赖 app，\n" +
			"     * 且 muses/miui 双 flavor 包名不同，包名口径自动适配。MainActivity 为 singleTask，\n" +
			"     * NEW_TASK 下点击直接把已有任务抬到前台，不会重复建栈。\n" +
			"     */\n" +
			"    private fun buildSessionActivity(): PendingIntent? {\n" +
			"        return runCatching {\n" +
			"            val launchIntent = (application as PlaybackAudioOutput).playbackLaunchIntent(this)\n" +
			"                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)\n" +
			"            PendingIntent.getActivity(\n" +
			"                this,\n" +
			"                0,\n" +
			"                launchIntent,\n" +
			"                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,\n" +
			"            )\n" +
			"        }.getOrNull()\n" +
			"    }\n" +
			"\n" +
			"    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? {\n" +
			"        return mediaSession\n" +
			"    }\n" +
			"\n" +
			"    override fun onTaskRemoved(rootIntent: Intent?) {\n" +
			"        val player = mediaSession?.player\n" +
			"        if (player == null || !player.playWhenReady || player.mediaItemCount == 0) {\n" +
			"            stopSelf()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override fun onDestroy() {\n" +
			"        // 销毁前强制落盘一次快照（runBlocking 短超时；服务销毁路径可接受）\n" +
			"        mediaSession?.player?.let { player ->\n" +
			"            runBlocking {\n" +
			"                withTimeoutOrNull(2_000) { saveSnapshotNow(player, lastConfig) }\n" +
			"                withTimeoutOrNull(2_000) { Listening.event(\"flush\") }\n" +
			"            }\n" +
			"        }\n" +
			"        desktopLyricsOverlay?.hide()\n" +
			"        desktopLyricsOverlay = null\n" +
			"        serviceScope.cancel()\n" +
			"        clearNotificationLyrics()\n" +
			"        mediaSession?.run {\n" +
			"            player.release()\n" +
			"            release()\n" +
			"        }\n" +
			"        mediaSession = null\n" +
			"        super.onDestroy()\n" +
			"    }\n" +
			"}\n",
		"PlaybackSourceMetadata.kt": "package com.muses.player.core.media.playback\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.model.Song\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/** 请求元数据随媒体会话传递，且不会被通知歌词的展示元数据替换清掉。 */\n" +
			"internal fun queueStart(songs: List<Song>, id: String?, position: Long? = null): Pair<Int, Long> {\n" +
			"    val result = HostApi.Library.startQueue(items = songs.map { it.id }, id = id, restore = position != null, position = position)\n" +
			"    return result.index to result.position\n" +
			"}\n" +
			"\n" +
			"internal fun queueChanges(cmd: String, items: List<String>, known: Collection<String>): List<Int> =\n" +
			"    HostApi.Library.queueChanges(cmd = cmd, items = items, known = known.toList())\n",
		"PlayerConnection.kt": "@file:Suppress(\"UnsafeOptInUsageError\")\n" +
			"\n" +
			"package com.muses.player.core.media.playback\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import android.content.ComponentName\n" +
			"import android.content.Context\n" +
			"import android.net.Uri\n" +
			"import kotlinx.serialization.json.*\n" +
			"import androidx.media3.common.C\n" +
			"import androidx.media3.common.MediaItem\n" +
			"import androidx.media3.common.Player\n" +
			"import androidx.media3.session.MediaController\n" +
			"import androidx.media3.session.SessionToken\n" +
			"import com.google.common.util.concurrent.ListenableFuture\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import com.muses.player.core.model.online.OnlineTrackSession\n" +
			"import com.muses.player.core.webdav.WebDavAudioCache\n" +
			"\n" +
			"typealias PlaybackMeta = com.muses.player.core.scrape.DisplayMetadata\n" +
			"\n" +
			"/** 连接系统播放服务，向 MyGo 提供 Media3 状态。 */\n" +
			"class PlayerConnection(\n" +
			"    private val context: Context,\n" +
			"    private val webDavCache: WebDavAudioCache,\n" +
			"    /** 播放失败/解析失败日志（R2 埋点，与 PlaybackService 同源） */\n" +
			"    private val errorLogStore: ErrorLogStore,\n" +
			") : PlayerPort() {\n" +
			"    private var controllerFuture: ListenableFuture<MediaController>? = null\n" +
			"    private val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())\n" +
			"\n" +
			"    fun connect() {\n" +
			"        if (android.os.Looper.myLooper() != mainHandler.looper) {\n" +
			"            mainHandler.post { connect() }\n" +
			"            return\n" +
			"        }\n" +
			"        controller?.takeIf { it.isConnected }?.let { syncState(it); return }\n" +
			"        if (controllerFuture?.isDone == false) return\n" +
			"        val previous = controllerFuture\n" +
			"        controllerFuture = null\n" +
			"        controller?.removeListener(playerListener)\n" +
			"        controller = null\n" +
			"        previous?.let { MediaController.releaseFuture(it) }\n" +
			"        val sessionToken = SessionToken(\n" +
			"            context,\n" +
			"            ComponentName(context, PlaybackService::class.java),\n" +
			"        )\n" +
			"        val future = MediaController.Builder(context, sessionToken).buildAsync()\n" +
			"        controllerFuture = future\n" +
			"        // MediaController 所有方法必须在主线程调用：Future 回调也需投递主线程，\n" +
			"        // 否则 syncState 里的 isPlaying 等直接抛 IllegalStateException（MuMu 实测崩溃）\n" +
			"        future.addListener(\n" +
			"            { connectOnMainThread(future) },\n" +
			"            java.util.concurrent.Executor { mainHandler.post(it) },\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    private fun connectOnMainThread(future: ListenableFuture<MediaController>) {\n" +
			"        if (controllerFuture !== future) return // 丢弃旧连接的迟到回调。\n" +
			"        val connected = runCatching { future.get() }.getOrNull()\n" +
			"        if (connected == null || !connected.isConnected) {\n" +
			"            controllerFuture = null\n" +
			"            MediaController.releaseFuture(future)\n" +
			"            errorLogStore.log(ErrorLogStore.Level.WARN, \"Playback\", HostNotice.PlaybackConnection.text)\n" +
			"            return\n" +
			"        }\n" +
			"        controller = connected.also { player ->\n" +
			"            player.addListener(playerListener)\n" +
			"            syncState(player)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /** 从歌曲列表中选择 songId 开始播放（WebDAV 直接 HTTP 流播，标签由 ExoPlayer 解析回退显示） */\n" +
			"    fun play(songId: String, songs: List<com.muses.player.core.model.Song>) {\n" +
			"        // 用户主动切歌：重置恢复链与错误状态（controller.ts 语义）\n" +
			"        resetRecovery()\n" +
			"        clearPlaybackError()\n" +
			"        submitQueue(songs, songId)\n" +
			"    }\n" +
			"\n" +
			"    fun addToQueue(songs: List<com.muses.player.core.model.Song>) = submitQueue(songs, null)\n" +
			"\n" +
			"    private fun submitQueue(songs: List<com.muses.player.core.model.Song>, id: String?) {\n" +
			"        val player = controller ?: return\n" +
			"        val queued = if (id == null) List(player.mediaItemCount) { player.getMediaItemAt(it).mediaId } else emptyList()\n" +
			"        val plan = HostApi.Library.playSelection(items = songs.map { it.id }, types = songs.map { it.sourceType }, id = id, known = queued)\n" +
			"        // Media3 回调可能同步触发查库，在线曲目必须先登记。\n" +
			"        if (plan.online) OnlineTrackSession.remember(songs)\n" +
			"        when (plan.action) {\n" +
			"            \"append\" -> return player.addMediaItems(plan.additions.map { toMediaItem(songs[it]) })\n" +
			"            \"initialize\" -> player.setMediaItems(plan.additions.map { toMediaItem(songs[it]) }, 0, C.TIME_UNSET)\n" +
			"            \"replace\" -> {\n" +
			"                val current = songs[plan.index]\n" +
			"                player.setMediaItems(songs.map(::toMediaItem), plan.index, C.TIME_UNSET)\n" +
			"                currentSongId = id\n" +
			"                currentMeta = PlaybackMeta(current.title, current.artist, current.album, current.coverUri)\n" +
			"                duration = current.durationMs\n" +
			"            }\n" +
			"            else -> return\n" +
			"        }\n" +
			"        player.prepare()\n" +
			"        player.playWhenReady = true\n" +
			"    }\n" +
			"\n" +
			"    /** Song → MediaItem（[applyPlayback] 与 [addToQueue] 共用同一份元数据口径） */\n" +
			"    private fun toMediaItem(song: com.muses.player.core.model.Song): MediaItem {\n" +
			"        val local = if (song.sourceType == SourceType.WEBDAV) webDavCache.getCachedFile(song.path) else null\n" +
			"        return if (local == null) song.mediaItem() else song.mediaItem(Uri.fromFile(local))\n" +
			"    }\n" +
			"\n" +
			"    fun removeFromQueue(songIds: Set<String>) {\n" +
			"        if (songIds.isEmpty()) return\n" +
			"        val player = controller ?: return\n" +
			"        // 需要在主线程操作 ExoPlayer（Media3 主线程铁律），此处由主线程调用方保证或 post\n" +
			"        if (android.os.Looper.myLooper() != android.os.Looper.getMainLooper()) {\n" +
			"            mainHandler.post { removeFromQueue(songIds) }\n" +
			"            return\n" +
			"        }\n" +
			"        // 倒序删除避免索引错位\n" +
			"        val queued = List(player.mediaItemCount) { player.getMediaItemAt(it).mediaId }\n" +
			"        queueChanges(\"remove\", queued, songIds).forEach(player::removeMediaItem)\n" +
			"        if (player.mediaItemCount == 0) {\n" +
			"            player.stop()\n" +
			"            player.clearMediaItems()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override fun syncMetadata(player: Player, raw: androidx.media3.common.MediaMetadata) {\n" +
			"        var meta = raw\n" +
			"        if (meta.artworkData != null && meta.artworkUri == null) {\n" +
			"            meta.artworkData?.takeIf { it.isNotEmpty() }?.let { bytes ->\n" +
			"                val cacheKey = player.currentMediaItem?.mediaId ?: meta.title?.toString() ?: \"cover\"\n" +
			"                PlaybackNative.cacheCover(cacheKey.encodeToByteArray(), bytes, false).decodeToString().takeIf { it.isNotEmpty() }?.let { uri ->\n" +
			"                    meta = meta.buildUpon().setArtworkUri(Uri.parse(uri)).build()\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"        currentSongId = player.currentMediaItem?.mediaId\n" +
			"        currentMeta = HostApi.Library.displayMetadata(title = meta.title?.toString(), artist = meta.artist?.toString(),\n" +
			"            album = meta.albumTitle?.toString(), cover = meta.artworkUri?.toString())\n" +
			"    }\n" +
			"\n" +
			"    private fun syncState(player: MediaController) {\n" +
			"        syncMetadata(player)\n" +
			"        syncQueue(player)\n" +
			"        duration = if (player.duration > 0) player.duration else 0L\n" +
			"    }\n" +
			"}\n",
		"LocalLibraryScanner.kt": "package com.muses.player.core.media.scanner\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"import android.content.Context\n" +
			"import android.media.MediaScannerConnection\n" +
			"import android.os.ParcelFileDescriptor\n" +
			"import android.provider.MediaStore\n" +
			"import org.jaudiotagger.audio.AudioFileIO\n" +
			"import com.muses.player.core.media.playback.PlaybackNative\n" +
			"import org.jaudiotagger.tag.Tag\n" +
			"import org.jaudiotagger.tag.id3.AbstractID3v2Frame\n" +
			"import org.jaudiotagger.tag.id3.framebody.FrameBodyUSLT\n" +
			"import java.io.File\n" +
			"import java.io.Writer\n" +
			"import org.json.JSONObject\n" +
			"import java.util.concurrent.atomic.AtomicInteger\n" +
			"import kotlin.coroutines.resume\n" +
			"import kotlinx.coroutines.suspendCancellableCoroutine\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlin.coroutines.coroutineContext\n" +
			"\n" +
			"/** 安卓负责媒体索引和文件解码，MyGo 决定扫描格式、字段优先级、歌词和音质。 */\n" +
			"class LocalLibraryScanner constructor(\n" +
			"    private val context: Context,\n" +
			") {\n" +
			"\n" +
			"    suspend fun request(args: JSONObject): Int {\n" +
			"        val root = File(args.getString(\"path\")).absoluteFile\n" +
			"        val action = args.getString(\"action\")\n" +
			"        fun strings(key: String) = args.getJSONArray(key).let { values ->\n" +
			"            List(values.length()) { values.getString(it) }\n" +
			"        }\n" +
			"        val files = if (action == \"list\") emptyList() else strings(\"files\")\n" +
			"        val plan = requireNotNull(HostApi.Library.scannerRequest(\n" +
			"            root = root.canonicalFile.invariantSeparatorsPath,\n" +
			"            operation = action,\n" +
			"            files = files.map { File(it).canonicalFile.invariantSeparatorsPath },\n" +
			"            fresh = args.optBoolean(\"fresh\"),\n" +
			"            output = args.optString(\"output\"),\n" +
			"        )) { HostNotice.ScanInput.text }\n" +
			"        if (action == \"index\") {\n" +
			"            withTimeoutOrNull(plan.timeout) {\n" +
			"                suspendCancellableCoroutine<Unit> { continuation ->\n" +
			"                    val pending = AtomicInteger(files.size)\n" +
			"                    MediaScannerConnection.scanFile(context, files.toTypedArray(), null) { _, _ ->\n" +
			"                        if (pending.decrementAndGet() == 0 && continuation.isActive) continuation.resume(Unit)\n" +
			"                    }\n" +
			"                }\n" +
			"            } ?: HostNotice.IndexTimeout.fail()\n" +
			"            return files.size\n" +
			"        }\n" +
			"        // 只打开 Go 已创建的文件，取消后不能重新创建缓存。\n" +
			"        val name = args.getString(\"output\")\n" +
			"        val file = File(context.cacheDir, name)\n" +
			"        require(file.isFile && file.canonicalFile.parentFile == context.cacheDir.canonicalFile)\n" +
			"        val fd = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY)\n" +
			"        return ParcelFileDescriptor.AutoCloseOutputStream(fd).bufferedWriter().use { output ->\n" +
			"            if (action == \"list\") return@use queryMediaStore(root.path.trimEnd('/') + \"/\", output, plan)\n" +
			"            val fields = strings(\"fields\").toSet()\n" +
			"            val id = args.getString(\"id\")\n" +
			"            for (path in files) {\n" +
			"                coroutineContext.ensureActive()\n" +
			"                val row = JSONObject().put(\"file\", path)\n" +
			"                try {\n" +
			"                    readMetadata(path, fields, row, id)\n" +
			"                } catch (e: kotlinx.coroutines.CancellationException) {\n" +
			"                    throw e\n" +
			"                } catch (_: Exception) {\n" +
			"                    // 单个文件解码失败仍输出路径，Go 使用系统标签。\n" +
			"                }\n" +
			"                output.appendLine(row.toString())\n" +
			"            }\n" +
			"            files.size\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun queryMediaStore(prefix: String, output: Writer, plan: com.muses.player.core.scrape.ScanRequest): Int {\n" +
			"        val collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI\n" +
			"        val columns = plan.columns.toTypedArray()\n" +
			"        val selection = requireNotNull(plan.selection)\n" +
			"        val batch = mutableListOf<List<String?>>()\n" +
			"        var count = 0\n" +
			"        fun flush() {\n" +
			"            if (batch.isEmpty()) return\n" +
			"            val rows = HostApi.Library.scannerRows(\n" +
			"                rows = batch,\n" +
			"                prefix = prefix,\n" +
			"                collection = collection.toString(),\n" +
			"                unknown = MediaStore.UNKNOWN_STRING,\n" +
			"            )\n" +
			"            rows.forEach { output.appendLine(it.toString()) }\n" +
			"            count += rows.size\n" +
			"            batch.clear()\n" +
			"        }\n" +
			"        requireNotNull(context.contentResolver.query(collection, columns, selection, null, null)) { HostNotice.MediaStore.text }.use { cursor ->\n" +
			"            val indices = columns.map(cursor::getColumnIndexOrThrow)\n" +
			"            while (cursor.moveToNext()) {\n" +
			"                coroutineContext.ensureActive()\n" +
			"                batch.add(indices.map { cursor.getString(it) })\n" +
			"                if (batch.size == 128) flush()\n" +
			"            }\n" +
			"            flush()\n" +
			"        }\n" +
			"        return count\n" +
			"    }\n" +
			"\n" +
			"    private fun readMetadata(path: String, fields: Set<String>, row: JSONObject, sourceId: String) {\n" +
			"        val audio = AudioFileIO.read(File(path))\n" +
			"        val metadata = audio.audioHeader.scanHeader()\n" +
			"        row.put(\"metadata\", metadata.put(\"fields\", JSONObject(scanTextFields(audio.tag, fields))))\n" +
			"        runCatching { audio.tag?.firstArtwork?.binaryData }.getOrNull()?.let { bytes ->\n" +
			"            val uri = PlaybackNative.cacheCover(\"$sourceId|$path\".encodeToByteArray(), bytes, true).decodeToString()\n" +
			"            if (uri.isNotEmpty()) row.put(\"coverUri\", uri)\n" +
			"        }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 只传标准文本和 Go 请求的补充字段，避免将封面二进制转成字符串。 */\n" +
			"internal fun scanTextFields(tag: Tag?, fields: Set<String>): Map<String, String> {\n" +
			"    if (tag == null) return emptyMap()\n" +
			"    val raw = runCatching { tag.fields.asSequence().toList() }.getOrDefault(emptyList())\n" +
			"    val plan = HostApi.Library.scannerFields(fields, raw.map { it.id }, tag.standardText())\n" +
			"    val values = plan.names.mapIndexed { i, key ->\n" +
			"        if (key.isEmpty()) return@mapIndexed null\n" +
			"        val field = raw[i]\n" +
			"        val lyric = ((field as? AbstractID3v2Frame)?.body as? FrameBodyUSLT)?.lyric\n" +
			"        lyric ?: runCatching { field.javaClass.getMethod(\"getContent\").invoke(field) as? String }.getOrNull()\n" +
			"            ?: field.toString()\n" +
			"    }\n" +
			"    return HostApi.Library.scanMerge(plan.fields, plan.names, values)\n" +
			"}\n",
	},
}

func writePlatformSources(dir string, app bool) {
	for name, source := range platformSources[app] {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0644); err != nil {
			panic(err)
		}
	}
}
