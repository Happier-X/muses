package com.muses.player.engine

import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.db.createJvmDatabase
import com.muses.player.core.data.log.RingBufferErrorLogStore
import com.muses.player.core.data.repository.PlatformCredentials
import com.muses.player.core.data.store.createDataStore
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.DataStoreSettingsRepository
import com.muses.player.core.data.repository.PlayStatsRepository
import com.muses.player.core.data.repository.RecentPlaysRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.RoomSongRepository
import com.muses.player.core.data.repository.RoomSourceRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.lxsdk.di.lxSdkModule
import com.muses.player.feature.shell.di.catalogModule
import com.muses.player.core.scrape.writeback.PendingScrapeUploads
import com.muses.player.core.scrape.writeback.UploadedAudioInvalidator
import com.muses.player.core.webdav.webdavCoreModule
import com.muses.player.desktop.DesktopScrapeGraph
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.feature.scrape.ScrapeReviewDraftStore
import com.muses.player.download.DownloadManager
import com.muses.player.download.createDownloadStorage
import com.muses.player.sync.SyncStorage
import com.muses.player.core.model.online.NoOpOnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import org.koin.core.module.Module
import org.koin.dsl.module
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.core.mutablePreferencesOf
import com.muses.player.core.data.platform.PlatformDirs
import java.io.File
import java.io.RandomAccessFile
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json

// 同一个偏好文件只能有一个活动实例。凭据和设置共用引擎的数据目录。
internal val engineSettings by lazy { createDataStore() }
internal val engineDatabase by lazy { createJvmDatabase() }
internal val engineCredentials by lazy { PlatformCredentials(engineSettings) }

internal fun invalidateAudioCache(url: String) {
    runCatching {
        val key = java.security.MessageDigest.getInstance("SHA-256")
            .digest(url.toByteArray()).joinToString("") { "%02x".format(it) }
        File(PlatformDirs.cacheDir(), "webdav-cache").listFiles()
            ?.filter { it.name.startsWith("$key.") }?.forEach { it.delete() }
    }
}

private class EngineLog(private val buffer: RingBufferErrorLogStore = RingBufferErrorLogStore()) :
    ErrorLogStore by buffer {
    @Synchronized
    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {
        buffer.log(level, tag, message, throwable)
        runCatching {
            val now = java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss.SSS", java.util.Locale.US).format(java.util.Date())
            val stack = throwable?.let { "\n" + it.stackTraceToString() }.orEmpty()
            File(PlatformDirs.errorLogDir(), "crash-latest.txt").appendText("[$now][$level][$tag] $message$stack\n")
        }
    }
}

val engineModule: Module = module {
    single { engineSettings }
    single<SettingsRepository> { DataStoreSettingsRepository(engineSettings) }
    single<CredentialsRepository> { engineCredentials }
    single { engineDatabase.songDao() }
    single<SongRepository> {
        val db = engineDatabase
        RoomSongRepository(db.songDao(), db.albumDao(), db.artistDao())
    }
    single<SourceRepository> { RoomSourceRepository(engineDatabase.sourceDao()) }
    single<ErrorLogStore> { EngineLog() }
    single { DesktopListeningStore() }
    single { RecentPlaysRepository(get<DesktopListeningStore>()) }
    single { PlayStatsRepository(get<DesktopListeningStore>()) }
    single { DownloadQueueStore(get()) }
    single { SyncStorage(get(), get(), get(), get(), get(), get()) }
    single { ScrapeReviewDraftStore(get()) }
    single {
        MyGoScrape(DesktopScrapeGraph.queueStore, DesktopScrapeGraph.textMetaMatcher,
            DesktopScrapeGraph.coverMatcher, DesktopScrapeGraph.orchestrator, get())
    }
    single {
        val batch = get<MyGoScrape>()
        MyGoSingleReview(DesktopScrapeGraph.queueStore, DesktopScrapeGraph.editSearch,
            DesktopScrapeGraph.orchestrator, get(), get(),
            DesktopScrapeGraph.lrcApiSettings, batch::refreshAfterSingleWriteback)
    }
    single {
        DownloadManager(
            get(), get(), get(), get(), get(), get(),
            getOrNull<OnlineTrackMetadataResolver>() ?: NoOpOnlineTrackMetadataResolver,
            getOrNull(), createDownloadStorage(get()), urlProbe = getOrNull(),
            errorLog = getOrNull(), candidateProvider = getOrNull(),
            scrapeUploads = PendingScrapeUploads.shared,
            scrapeUploadClient = DesktopScrapeGraph.webDavClient,
            uploadedAudioInvalidator = UploadedAudioInvalidator { invalidateAudioCache(it) },
            scrapeQueueStore = DesktopScrapeGraph.queueStore,
        )
    }
}

val engineModules: List<Module> = listOf(engineModule, lxSdkModule(), catalogModule(CatalogClient::request), webdavCoreModule)

// 仅供现有同步与在线服务读取或合并 Go 的听歌记录。文件锁与 Go 共用，不另存副本。
private class DesktopListeningStore : DataStore<Preferences> {
    private val gate = Mutex()
    private val file = File(PlatformDirs.appDataDir(), "listening-v1.json")
    private val keys = listOf("recent_plays", "play_stats", "sync_remote_play_stats").map(::stringPreferencesKey)

    override val data = flow { emit(updateData { it }) }

    override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences =
        withContext(Dispatchers.IO) {
            gate.withLock {
                file.parentFile.mkdirs()
                RandomAccessFile(File(file.path + ".lock"), "rw").use { lock ->
                    lock.channel.lock(0, 1, false).use {
                        val values = if (file.exists()) Json.decodeFromString<Map<String, String>>(file.readText())
                        else {
                            val prefs = engineSettings.data.first()
                            keys.mapNotNull { key -> prefs[key]?.let { key.name to it } }.toMap()
                        }
                        val current = mutablePreferencesOf()
                        keys.forEach { key -> values[key.name]?.let { current[key] = it } }
                        val next = transform(current.toPreferences())
                        if (next != current) {
                            val saved = keys.mapNotNull { key -> next[key]?.let { key.name to it } }.toMap()
                            val temp = File.createTempFile("listening-", ".tmp", file.parentFile)
                            try {
                                temp.outputStream().use { out ->
                                    out.write(Json.encodeToString(saved).toByteArray())
                                    out.fd.sync()
                                }
                                Files.move(temp.toPath(), file.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
                            } finally {
                                temp.delete()
                            }
                        }
                        next
                    }
                }
            }
        }
}

internal object CatalogClient {
    @Volatile private var endpoint: String? = null
    private val format = Regex("[0-9]{1,5}:[a-f0-9]{64}")

    fun register(value: String) {
        if (format.matches(value) && value.substringBefore(':').toInt() in 1..65535) endpoint = value
    }

    suspend fun request(data: ByteArray): ByteArray = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
        val address = endpoint ?: return@withContext "[]".encodeToByteArray()
        val port = address.substringBefore(':')
        val url = java.net.URI("http://127.0.0.1:$port/catalog").toURL()
        val connection = url.openConnection(java.net.Proxy.NO_PROXY) as java.net.HttpURLConnection
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 1000
            connection.readTimeout = 17000
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setFixedLengthStreamingMode(data.size)
            connection.setRequestProperty("Authorization", "Bearer " + address.substringAfter(':'))
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(data) }
            connection.inputStream.use {
                val limit = 32 * 1024 * 1024
                it.readNBytes(limit + 1).also { bytes -> require(bytes.size <= limit) { "目录响应过大" } }
            }
        } finally {
            connection.disconnect()
        }
    }
}
