package com.muses.player.desktop.playback

import com.muses.player.desktop.cache.DesktopWebDavAudioCache
import com.sun.net.httpserver.HttpServer
import java.net.InetSocketAddress
import java.net.URI
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class DesktopWebDavMetadataTest {
    @Test fun `整曲范围响应写入缓存而部分响应不写入`() {
        val directory = Files.createTempDirectory("dav-range-test").toFile()
        val fullAudio = byteArrayOf(1, 2, 3)
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { exchange ->
            exchange.responseHeaders.set("ETag", "\"v1\"")
            if (exchange.requestMethod == "HEAD") {
                exchange.sendResponseHeaders(200, -1)
                exchange.close()
            } else {
                val full = exchange.requestURI.path == "/full.mp3"
                val audio = if (full) fullAudio else fullAudio.copyOfRange(1, 3)
                exchange.responseHeaders.set("Content-Range", if (full) "bytes 0-2/3" else "bytes 1-2/3")
                exchange.sendResponseHeaders(206, audio.size.toLong())
                exchange.responseBody.use { it.write(audio) }
            }
        }
        val cache = DesktopWebDavAudioCache(directory)
        val proxy = DesktopWebDavStreamProxy(cache)
        server.start()
        try {
            val base = "http://127.0.0.1:${server.address.port}"
            for ((name, start) in listOf("full" to 0, "partial" to 1)) {
                val url = "$base/$name.mp3"
                val connection = URI(proxy.open(url, "Basic test")).toURL().openConnection()
                connection.setRequestProperty("Range", "bytes=$start-")
                connection.getInputStream().use { assertContentEquals(fullAudio.copyOfRange(start, 3), it.readBytes()) }
                if (start == 0) {
                    val deadline = System.nanoTime() + 2_000_000_000
                    while (cache.getCachedMeta(url) == null && System.nanoTime() < deadline) Thread.sleep(5)
                    assertContentEquals(fullAudio, assertNotNull(proxy.validatedCache(url, "Basic test")).readBytes())
                } else {
                    assertNull(proxy.validatedCache(url, "Basic test"))
                }
            }
        } finally {
            proxy.close()
            server.stop(0)
            directory.deleteRecursively()
        }
    }

    @Test fun `远端版本改变或没有版本时不能复用旧音频`() {
        val directory = Files.createTempDirectory("dav-metadata-test").toFile()
        var etag: String? = "\"v1\""
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/song.mp3") { exchange ->
            etag?.let { exchange.responseHeaders.set("ETag", it) }
            exchange.responseHeaders.set("Content-Length", "3")
            exchange.sendResponseHeaders(200, -1)
            exchange.close()
        }
        server.start()
        val proxy = DesktopWebDavStreamProxy(DesktopWebDavAudioCache(directory))
        try {
            val url = "http://127.0.0.1:${server.address.port}/song.mp3"
            val cache = DesktopWebDavAudioCache(directory)
            val audio = java.io.File(directory, "original.mp3").apply { writeBytes(byteArrayOf(1, 2, 3)) }
            cache.putToCache(url, audio, "\"v1\"")
            assertNotNull(proxy.validatedCache(url, "Basic test"))
            etag = "\"v2\""
            assertNull(proxy.validatedCache(url, "Basic test"))
            etag = null
            assertNull(proxy.validatedCache(url, "Basic test"))
            // 核对失效不删除已保存的音频副本，离线仍可使用。
            assertTrue(cache.getCachedFile(url)?.isFile == true)
        } finally { proxy.close(); server.stop(0); directory.deleteRecursively() }
    }
}
