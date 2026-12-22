package com.muses.player.core.appupdate

import com.sun.net.httpserver.HttpServer
import java.net.InetSocketAddress
import java.nio.file.Files
import java.security.MessageDigest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking

class MyGoUpdateTest {
    @Test
    fun 正式版本按数字比较并兼容渠道后缀() {
        assertTrue(isNewerStableRelease("v0.9.10", "0.9.9-miui"))
        assertTrue(isNewerStableRelease("v1.0.0", "1.0.0-rc.1+build"))
        assertFalse(isNewerStableRelease("v1.0.0", "1.0.0-miui"))
        assertFalse(isNewerStableRelease("v0.9.9", "0.9.10"))
        assertFalse(isNewerStableRelease("v1.0.0-beta", "0.9.10"))
    }

    @Test
    fun 分段续传并校验完整安装包() = runBlocking {
        val bytes = byteArrayOf(1, 2, 3, 4, 5, 6)
        val sha = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        val dir = Files.createTempDirectory("muses-update-test").toFile()
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/update") { exchange ->
            exchange.use {
                if (it.requestHeaders.getFirst("Range") == "bytes=3-") {
                    it.responseHeaders.set("Content-Range", "bytes 3-5/6")
                    it.sendResponseHeaders(206, 3)
                    it.responseBody.write(bytes, 3, 3)
                } else {
                    it.sendResponseHeaders(400, -1)
                }
            }
        }
        try {
            server.start()
            val url = "http://127.0.0.1:${server.address.port}/update"
            val release = ReleaseInfo("v1.0.0", "", url, "setup.exe", 6, "", "sha256:$sha")
            val part = dir.resolve("setup.part")
            part.writeBytes(bytes.copyOf(3))
            var downloaded = 0L
            transferUpdate(url, part, 6) { count, _, _ -> downloaded = count }
            assertEquals(6, downloaded)
            assertTrue(verifyUpdateFile(part, release))
            part.writeBytes(ByteArray(6))
            assertFalse(verifyUpdateFile(part, release))
        } finally {
            server.stop(0)
            dir.deleteRecursively()
        }
    }
}
