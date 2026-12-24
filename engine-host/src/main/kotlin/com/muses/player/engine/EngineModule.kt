package com.muses.player.engine
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.PlatformCredentials
import com.muses.player.core.data.store.createDataStore
import java.io.File

// 同一个偏好文件只能有一个活动实例。凭据和设置共用引擎的数据目录。
internal val engineSettings by lazy { createDataStore() }
internal val engineCredentials by lazy { PlatformCredentials(engineSettings) }

internal fun invalidateAudioCache(url: String) {
    runCatching { com.muses.player.core.scrape.NativeApi.invalidateDAV(url) }
}

internal fun engineLogFile() = File(PlatformDirs.errorLogDir(), "crash-latest.txt")

internal class EngineLog : ErrorLogStore {
    @Synchronized
    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {
        runCatching {
            val now = java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss.SSS", java.util.Locale.US).format(java.util.Date())
            val stack = throwable?.let { "\n" + it.stackTraceToString() }.orEmpty()
            engineLogFile().appendText("[$now][$level][$tag] $message$stack\n")
        }
    }
}

internal object CatalogClient {
    val connected = kotlinx.coroutines.CompletableDeferred<Unit>()
    @Volatile private var endpoint: String? = null
    private val format = EngineProtocol.address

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
        val url = java.net.URI("http://127.0.0.1:${port}${EngineProtocol.callbackPath}").toURL()
        val connection = url.openConnection(java.net.Proxy.NO_PROXY) as java.net.HttpURLConnection
        return try {
            EngineProtocol.configure(connection, data.size, address.substringAfter(':'))
            connection.outputStream.use { it.write(data) }
            connection.inputStream.use {
                val limit = EngineProtocol.limit
                it.readNBytes(limit + 1).also { bytes -> require(bytes.size <= limit) { HostNotice.CatalogSize.text } }
            }
        } finally {
            connection.disconnect()
        }
    }
}
