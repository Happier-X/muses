package com.muses.player.engine

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.PlatformCredentials
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.data.store.createDataStore
import com.muses.player.core.lxsdk.di.lxSdkModule
import com.muses.player.core.lyrics.di.lyricsModule
import com.muses.player.core.scrape.editmeta.scrapeServices
import com.muses.player.core.scrape.writeback.LocalAudioTagFileWriter
import com.muses.player.core.scrape.writeback.UploadedAudioInvalidator
import com.muses.player.core.webdav.webdavCoreModule
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.feature.scrape.ScrapeReviewDraftStore
import com.muses.player.feature.shell.di.catalogModule
import com.muses.player.feature.shell.di.shellModule
import java.io.File
import org.koin.core.module.Module
import org.koin.dsl.module

// 同一个偏好文件只能有一个活动实例。凭据和设置共用引擎的数据目录。
internal val engineSettings by lazy { createDataStore() }
internal val engineCredentials by lazy { PlatformCredentials(engineSettings) }

internal fun invalidateAudioCache(url: String) {
    runCatching {
        val key = java.security.MessageDigest.getInstance("SHA-256")
            .digest(url.toByteArray()).joinToString("") { "%02x".format(it) }
        File(PlatformDirs.cacheDir(), "webdav-cache").listFiles()
            ?.filter { it.name.startsWith("$key.") }?.forEach { it.delete() }
    }
}

internal fun engineLogFile() = File(PlatformDirs.errorLogDir(), "crash-latest.txt")

private class EngineLog : ErrorLogStore {
    @Synchronized
    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {
        runCatching {
            val now = java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss.SSS", java.util.Locale.US).format(java.util.Date())
            val stack = throwable?.let { "\n" + it.stackTraceToString() }.orEmpty()
            engineLogFile().appendText("[$now][$level][$tag] $message$stack\n")
        }
    }
}

val engineModule: Module = module {
    single { engineSettings }
    single<SettingsRepository> { SettingsRepository(engineSettings) }
    single<CredentialsRepository> { engineCredentials }
    single<SongRepository> { GoLibrary }
    single<SourceRepository> { GoLibrary }
    single<ErrorLogStore> { EngineLog() }
    single { UploadedAudioInvalidator(::invalidateAudioCache) }
    single { ScrapeReviewDraftStore(get()) }
    single { MyGoScrape(get(), get(), get(), get(), get()) }
    single {
        val batch = get<MyGoScrape>()
        MyGoSingleReview(get(), get(), get(), get(), get(), get(), batch::refreshAfterSingleWriteback)
    }
}

val engineModules: List<Module> = listOf(
    engineModule, lxSdkModule(), catalogModule(CatalogClient::request), webdavCoreModule,
    lyricsModule, scrapeServices(desktop = true) { LocalAudioTagFileWriter(it) }, shellModule,
)

internal object CatalogClient {
    val connected = kotlinx.coroutines.CompletableDeferred<Unit>()
    @Volatile private var endpoint: String? = null
    private val format = Regex("[0-9]{1,5}:[a-f0-9]{64}")

    fun register(value: String) {
        if (format.matches(value) && value.substringBefore(':').toInt() in 1..65535) {
            endpoint = value
            connected.complete(Unit)
        }
    }

    suspend fun request(data: ByteArray): ByteArray = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
        exchange(data)
    }

    fun exchange(data: ByteArray): ByteArray {
        val address = endpoint ?: return "[]".encodeToByteArray()
        val port = address.substringBefore(':')
        val url = java.net.URI("http://127.0.0.1:$port/catalog").toURL()
        val connection = url.openConnection(java.net.Proxy.NO_PROXY) as java.net.HttpURLConnection
        return try {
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
                it.readNBytes(limit + 1).also { bytes -> require(bytes.size <= limit) { HostNotice.CatalogSize.text } }
            }
        } finally {
            connection.disconnect()
        }
    }
}
