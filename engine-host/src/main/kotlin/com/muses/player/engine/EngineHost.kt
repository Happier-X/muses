package com.muses.player.engine

import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import com.muses.player.download.MyGoDownloads
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.koin.core.context.startKoin

/**
 * 引擎进程入口：无界面，只做播放与曲库。
 *
 * 启动顺序：Koin 装配 → 打开曲库 → 起 RPC → 写握手文件 → 阻塞等退出。
 * 握手文件（`%LOCALAPPDATA%\Muses\engine.json`）向 MyGo 客户端提供端口、令牌和进程编号，
 * 进程退出时删除；文件不存在就说明引擎没起来。
 */
object EngineHost {
    val version: String = System.getProperty("muses.engine.version", "0.0.0")

    fun handshakeFile(): File {
        val base = System.getenv("LOCALAPPDATA")?.takeIf { it.isNotBlank() } ?: System.getProperty("user.home")
        return File(base, "Muses/engine.json")
    }
}

fun main() {
    com.muses.player.core.lyrics.parser.GoLyrics.request = CatalogClient::exchange
    com.muses.player.core.scrape.GoMetadata.request = CatalogClient::exchange
    System.setProperty("java.awt.headless", "true")
    val logOffset = runCatching { engineLogFile().length() }.getOrDefault(0L)
    val koin = startKoin { modules(engineModules) }.koin

    val engine = MusicEngine(
        koin.get(), koin.get(),
        koin.get(), koin.get(),
        downloads = { MyGoDownloads(koin.get(), koin.get()) },
    )
    val server = RpcServer(
        engine, credentials = koin.get(), webDav = koin.get(), online = koin.get(), settings = koin.get(),
        scrape = { koin.get() }, singleReview = { koin.get() }, sync = { koin.get() },
    )
    server.start()

    val handshake = EngineHost.handshakeFile()
    handshake.parentFile.mkdirs()
    handshake.writeText(
        buildJsonObject {
            put("port", server.port)
            put("token", server.token)
            put("pid", ProcessHandle.current().pid())
            put("version", EngineHost.version)
            put("logOffset", logOffset)
        }.toString(),
    )
    println("[muses-engine] RPC 就绪 127.0.0.1:${server.port} (握手文件 ${handshake.absolutePath})")

    val updates = CoroutineScope(Dispatchers.IO)
    Runtime.getRuntime().addShutdownHook(
        Thread {
            updates.cancel()
            handshake.delete()
            server.stop()
        },
    )
    updates.launch {
        CatalogClient.connected.await()
        koin.get<BuiltinLxSourceUpdater>().runPeriodicChecks()
    }
    Thread.currentThread().join()
}
