package com.muses.player.core.media.scanner

import java.io.File
import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(manifest = Config.NONE, sdk = [28])
class LocalLibraryScannerTest : com.muses.player.core.lyrics.fixture.GoLyricFixture() {
    @Test fun tagBatchKeepsOrderAndChecksDirectory() {
        val context = RuntimeEnvironment.getApplication()
        val scanner = LocalLibraryScanner(context)
        val output = File(context.cacheDir, "muses-scan-123")
        val root = File(context.cacheDir, "Music").apply { mkdirs() }
        val files = listOf("甲.mp3", "乙.flac").map { File(root, it).path }
        val args = JSONObject().put("action", "tags").put("id", "source").put("fresh", true)
            .put("path", root.path).put("output", output.name).put("files", JSONArray(files)).put("fields", JSONArray())
        output.writeText("")
        try {
            assertEquals(2, runBlocking { scanner.request(args) })
            // 文件无法解码也要保留原路径，供 Go 按原顺序回退系统标签。
            assertEquals(files, output.readLines().map { JSONObject(it).getString("file") })
            args.put("files", JSONArray(listOf(File(root, "../Music2/外部.mp3").path)))
            assertThrows(IllegalArgumentException::class.java) { runBlocking { scanner.request(args) } }
        } finally {
            output.delete()
        }
        args.put("files", JSONArray(files))
        assertThrows(IllegalArgumentException::class.java) { runBlocking { scanner.request(args) } }
        assertFalse(output.exists())
    }
}
