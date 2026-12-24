package com.muses.player.core.data.repository

import com.muses.player.core.model.Song
import com.muses.player.core.model.Source
import com.muses.player.core.scrape.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*

/** 曲库仓库 */
interface SongRepository {
    suspend fun duplicates(song: Song): List<Song>
    /** 删除该音源下全部歌曲（删除音源时同步清理，对齐 Web reconcileSourceSongs(id, [])） */
    suspend fun deleteSourceSongs(sourceId: String)
    /** 按 id 取单曲（M3 刮削写回链路） */
    suspend fun getSong(id: String): Song?
    /** 批量取单曲（写回等多选链路一次查全量，分片防 IN 上限；默认逐条，Go 端在事务内查询） */
    suspend fun getSongs(ids: List<String>): Map<String, Song> =
        ids.mapNotNull { id -> getSong(id)?.let { id to it } }.toMap()
    /** 单曲写入/更新（M3 刮削写回链路，对齐 Web upsertSong） */
    suspend fun upsert(song: Song)
}

/** 音源仓库 */
interface SourceRepository {
    fun observeSources(): Flow<List<Source>>
    suspend fun getSource(id: String): Source?
    suspend fun upsert(source: Source)
    suspend fun deleteById(id: String)
}

/** 双端共用同一个曲库。只传业务字段，不允许调用方指定数据库路径或 SQL。 */
object GoLibrary : SongRepository, SourceRepository {
    private val songRevision = MutableStateFlow(0L)
    private val sourceRevision = MutableStateFlow(0L)
    val changes = songRevision.asStateFlow()

    private suspend inline fun <reified T> request(
        cmd: String, id: String? = null, crossinline fields: JsonObjectBuilder.() -> Unit = {},
    ): T = withContext(Dispatchers.IO) {
        val input = buildJsonObject {
            put("op", "libraryRepository")
            put("cmd", cmd)
            put("id", id)
            fields()
        }.toString().encodeToByteArray()
        require(input.size <= 16 * 1024 * 1024) { "曲库请求过大" }
        val result = hostResult<JsonObject>(GoMetadata.request(input).decodeToString())
        result["error"]?.let { error(it.jsonPrimitive.content) }
        val value = workflowJson.decodeFromJsonElement<T>(result.getValue("value"))
        when (cmd) {
            "saveSong", "removeSongs" -> songRevision.update { it + 1 }
            "saveSource", "deleteSource" -> sourceRevision.update { it + 1 }
        }
        value
    }

    suspend fun visibleIds(): Set<String> = request("visible")
    suspend fun untaggedIds(): List<String> = request("untagged")
    suspend fun playable(id: String): Song? = request("playable", id)

    private suspend fun rows(ids: List<String>, cmd: String): List<Song> =
        ids.distinct().chunked(128).flatMap { batch ->
            request<List<Song>>(cmd) { put("ids", payload(batch)) }
        }

    suspend fun queue(ids: List<String>) = rows(ids, "queue")
    override suspend fun duplicates(song: Song): List<Song> = queue(request<List<String>>("matches", song.id) {
        put("title", song.title)
        put("artist", song.artist)
    })
    override suspend fun getSong(id: String): Song? = request("song", id)
    override suspend fun getSongs(ids: List<String>) = rows(ids, "songs").associateBy { it.id }
    override suspend fun upsert(song: Song) {
        check(request<Boolean>("saveSong") { put("song", payload(song)) })
    }
    suspend fun removeSourceSongs(id: String): Set<String> =
        request<Set<String>>("removeSongs", id)

    override suspend fun deleteSourceSongs(sourceId: String) { removeSourceSongs(sourceId) }
    fun sourcesChanged() = sourceRevision.update { it + 1 }
    override fun observeSources() = sourceRevision.map { request<List<Source>>("sources") }
    override suspend fun getSource(id: String) = request<List<Source>>("source", id).singleOrNull()
    override suspend fun upsert(source: Source) {
        check(request<Boolean>("saveSource") { put("source", payload(source)) })
    }
    override suspend fun deleteById(id: String) {
        check(request<Boolean>("deleteSource", id))
    }
}
