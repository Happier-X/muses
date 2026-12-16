package com.muses.player.engine

import java.io.File
import com.muses.player.download.MyGoDownloads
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
    System.setProperty("java.awt.headless", "true")
    val koin = startKoin { modules(engineModules) }.koin

    val engine = MusicEngine(
        koin.get(), koin.get(), koin.get(), koin.get(), koin.get(),
        koin.get(), koin.get(), koin.get(), koin.get(),
        downloads = { favorites -> MyGoDownloads(koin.get(), favorites, koin.get()) },
    )
    val server = RpcServer(engine, koin.get(), koin.get(), koin.get(), scrape = { koin.get() },
        singleReview = { koin.get() }, sync = { koin.get() })
    server.start()

    val handshake = EngineHost.handshakeFile()
    handshake.parentFile.mkdirs()
    handshake.writeText(
        buildJsonObject {
            put("port", server.port)
            put("token", server.token)
            put("pid", ProcessHandle.current().pid())
            put("version", EngineHost.version)
        }.toString(),
    )
    println("[muses-engine] RPC 就绪 127.0.0.1:${server.port} (握手文件 ${handshake.absolutePath})")

    Runtime.getRuntime().addShutdownHook(
        Thread {
            handshake.delete()
            server.stop()
        },
    )
    Thread.currentThread().join()
}
