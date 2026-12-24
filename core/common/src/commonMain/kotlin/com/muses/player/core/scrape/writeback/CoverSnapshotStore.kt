package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import kotlinx.serialization.json.*

import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** 主封面内容寻址存储；不删除仍可能被记录引用的数据，容量满时拒绝新快照。 */
class CoverSnapshotStore(private val directory: File, private val maxTotalBytes: Long = 256L * 1024 * 1024) {
    private fun hash(bytes: ByteArray) = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
    private fun target(id: String): File {
        require(Regex("[0-9a-f]{64}").matches(id)) { "封面快照标识无效" }
        return File(directory, id)
    }
    suspend fun save(bytes: ByteArray): String = withContext(Dispatchers.IO) {
        require(bytes.isNotEmpty() && bytes.size <= 20 * 1024 * 1024) { "主封面快照超出大小上限" }
        check(directory.isDirectory || directory.mkdirs()) { "无法创建封面快照目录" }
        val temporary = File.createTempFile("snapshot-", ".tmp", directory)
        try {
            temporary.outputStream().use { it.write(bytes); it.fd.sync() }
            val result = hostResult<JsonObject?>(HostApi.coverStore(
                directory = directory.absolutePath,
                temporary = temporary.name,
                limit = maxTotalBytes,
            )) ?: error("无法保存主封面快照")
            result["id"]?.jsonPrimitive?.content ?: error(result.getValue("error").jsonPrimitive.content)
        } finally { temporary.delete() }
    }

    suspend fun read(id: String): ByteArray = withContext(Dispatchers.IO) {
        val file = target(id)
        check(file.isFile && file.length() in 1..(20L * 1024 * 1024)) { "封面快照不存在或大小无效" }
        file.readBytes().also { check(hash(it) == id) { "封面快照已损坏" } }
    }
    fun location(id: String): String = target(id).toURI().toString()
}
