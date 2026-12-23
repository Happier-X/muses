package com.muses.player.engine

import com.muses.player.core.data.db.createJvmInMemoryDatabase
import com.muses.player.core.media.scanner.WebDavLibraryScanner
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.*

class LocalFolderLibraryTest {
    @Test fun 扫描提交保留标签并保护旧曲库() = runBlocking {
        val db = createJvmInMemoryDatabase()
        val dir = Files.createTempDirectory("muses-scan").toRealPath()
        try {
            val folders = LocalFolderLibrary(db)
            val target = folders.prepare(null, dir.toString())
            val id = target.getValue("id").jsonPrimitive.content
            fun payload(count: Int, fresh: Boolean = false) = buildJsonObject {
                put("id", id)
                put("root", dir.toString())
                put("fresh", fresh)
                putJsonArray("tracks") {
                    repeat(count) { index -> add(buildJsonObject {
                        put("path", dir.resolve("歌曲$index.flac").toString())
                        put("title", "原始标题")
                        put("album", "原始专辑")
                        put("durationMs", 12345)
                        put("tagged", true)
                    }) }
                }
            }
            assertEquals(10, folders.commit(payload(10, true)).added)
            val songId = WebDavLibraryScanner.stableSongId(id, dir.resolve("歌曲0.flac").toString())
            val song = requireNotNull(db.songDao().getById(songId))
            assertEquals(12345L, song.durationMs)
            assertEquals(10, db.albumDao().getById("album:原始专辑")?.songCount)
            assertEquals(10, folders.prepare(id, "").getValue("known").jsonArray.size)
            db.songDao().upsert(song.copy(title = "手动修改"))
            assertTrue(folders.commit(payload(4)).skipped)
            assertEquals(10, db.songDao().getAll().size)
            assertEquals(5, folders.commit(payload(5)).missing)
            assertTrue(folders.commit(payload(0)).skipped)
            assertEquals(0, folders.commit(payload(10)).added)
            assertEquals("手动修改", db.songDao().getById(songId)?.title)
            folders.remove(id)
            assertFailsWith<IllegalArgumentException> { folders.commit(payload(10)) }
            assertTrue(db.songDao().getAll().isEmpty())
        } finally {
            db.close()
            Files.deleteIfExists(dir)
        }
    }
}
