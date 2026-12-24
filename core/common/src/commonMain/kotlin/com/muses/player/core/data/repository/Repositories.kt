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

    private suspend fun <T> read(block: () -> T) = withContext(Dispatchers.IO) { block() }

    suspend fun visibleIds() = read(NativeApi::libraryVisible)
    suspend fun untaggedIds() = read(NativeApi::libraryUntagged)
    suspend fun playable(id: String) = read { NativeApi.libraryPlayable(id) }

    private suspend fun rows(ids: List<String>, fetch: (List<String>) -> List<Song>) =
        ids.distinct().chunked(128).flatMap { batch -> read { fetch(batch) } }

    suspend fun queue(ids: List<String>) = rows(ids, NativeApi::libraryQueue)
    override suspend fun duplicates(song: Song) =
        queue(read { NativeApi.libraryMatches(song.id, song.title, song.artist) })
    override suspend fun getSong(id: String) = read { NativeApi.librarySong(id) }
    override suspend fun getSongs(ids: List<String>) = rows(ids, NativeApi::librarySongs).associateBy { it.id }

    override suspend fun upsert(song: Song) = read {
        check(NativeApi.librarySaveSong(song))
        songRevision.update { it + 1 }
    }

    suspend fun removeSourceSongs(id: String) = read {
        NativeApi.libraryRemove(id).also { songRevision.update { it + 1 } }
    }

    override suspend fun deleteSourceSongs(sourceId: String) { removeSourceSongs(sourceId) }
    fun sourcesChanged() = sourceRevision.update { it + 1 }
    override fun observeSources() = sourceRevision.map { read(NativeApi::librarySources) }
    override suspend fun getSource(id: String) = read { NativeApi.librarySource(id).singleOrNull() }
    override suspend fun upsert(source: Source) = read {
        check(NativeApi.librarySaveSource(source))
        sourcesChanged()
    }
    override suspend fun deleteById(id: String) = read {
        check(NativeApi.libraryDelete(id))
        sourcesChanged()
    }
}
