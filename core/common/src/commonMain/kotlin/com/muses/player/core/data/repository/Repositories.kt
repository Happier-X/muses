package com.muses.player.core.data.repository

import com.muses.player.core.data.dao.SourceDao
import com.muses.player.core.data.dao.SongDao
import com.muses.player.core.data.mapper.toDomain
import com.muses.player.core.data.mapper.toEntity
import com.muses.player.core.model.Song
import com.muses.player.core.model.Source
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map

/** 曲库仓库 */
interface SongRepository {
    fun observeSongs(): Flow<List<Song>>
    /** 删除该音源下全部歌曲（删除音源时同步清理，对齐 Web reconcileSourceSongs(id, [])） */
    suspend fun deleteSourceSongs(sourceId: String)
    /** 按 id 取单曲（M3 刮削写回链路） */
    suspend fun getSong(id: String): Song?
    /** 批量取单曲（写回等多选链路一次查全量，分片防 IN 上限；默认逐条，Room 实现覆盖为单查询） */
    suspend fun getSongs(ids: List<String>): Map<String, Song> =
        ids.mapNotNull { id -> getSong(id)?.let { id to it } }.toMap()
    /** 单曲写入/更新（M3 刮削写回链路，对齐 Web upsertSong） */
    suspend fun upsert(song: Song)
}

class RoomSongRepository constructor(
    private val songDao: SongDao,
) : SongRepository {
    override fun observeSongs(): Flow<List<Song>> =
        songDao.observeAll().map { entities -> entities.map { it.toDomain() } }

    override suspend fun deleteSourceSongs(sourceId: String) {
        songDao.deleteBySource(sourceId)
    }

    override suspend fun getSong(id: String): Song? = songDao.getById(id)?.toDomain()

    override suspend fun getSongs(ids: List<String>): Map<String, Song> {
        if (ids.isEmpty()) return emptyMap()
        return ids.chunked(900).flatMap { chunk ->
            runCatching { songDao.getByIds(chunk) }.getOrDefault(emptyList())
        }.associate { it.id to it.toDomain() }
    }

    override suspend fun upsert(song: Song) {
        songDao.upsert(song.toEntity())
    }
}

/** 音源仓库 */
interface SourceRepository {
    fun observeSources(): Flow<List<Source>>
    suspend fun getSource(id: String): Source?
    suspend fun upsert(source: Source)
    suspend fun deleteById(id: String)
}

class RoomSourceRepository constructor(
    private val sourceDao: SourceDao,
) : SourceRepository {
    override fun observeSources(): Flow<List<Source>> =
        sourceDao.observeAll().map { entities -> entities.map { it.toDomain() } }

    override suspend fun getSource(id: String): Source? =
        sourceDao.getById(id)?.toDomain()

    override suspend fun upsert(source: Source) {
        sourceDao.upsert(source.toEntity())
    }

    override suspend fun deleteById(id: String) {
        sourceDao.deleteById(id)
    }
}
