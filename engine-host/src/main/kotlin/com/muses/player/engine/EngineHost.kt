package com.muses.player.engine
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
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

    fun handshakeFile() = EngineProtocol.handshakeFile()
}

fun main() {
    com.muses.player.core.lyrics.parser.GoLyrics.request = CatalogClient::exchange
    com.muses.player.core.scrape.GoMetadata.request = CatalogClient::exchange
    System.setProperty("java.awt.headless", "true")
    val logOffset = runCatching { engineLogFile().length() }.getOrDefault(0L)
    val koin = startKoin { modules(engineModules) }.koin

    val server = koin.get<RpcServer>()
    server.start()

    val handshake = EngineHost.handshakeFile()
    handshake.parentFile.mkdirs()
    handshake.writeText(EngineProtocol.handshake(server, logOffset).toString())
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
