package com.muses.player.core.data.dao

import androidx.room.Dao
import androidx.room.Query
import androidx.room.Transaction
import androidx.room.Upsert
import com.muses.player.core.data.db.SongAlbumCrossRef
import com.muses.player.core.data.db.SongArtistCrossRef
import com.muses.player.core.data.db.SongEntity
import kotlinx.coroutines.flow.Flow

@Dao
interface SongDao {

    @Upsert
    suspend fun insertAll(songs: List<SongEntity>)

    @Upsert
    suspend fun upsert(song: SongEntity)

    @Query("SELECT * FROM songs WHERE missing = 0 ORDER BY title COLLATE NOCASE ASC")
    fun observeAll(): Flow<List<SongEntity>>

    /** 全量可见歌曲（派生索引重建 / AI 画像用；丢失歌不参与） */
    @Query("SELECT * FROM songs WHERE missing = 0")
    suspend fun getAll(): List<SongEntity>

    /** M3 自动补缺：未读过标签的歌（文件名建库 tagsVersion=0 或本地未扫）；丢失歌不参与 */
    @Query("SELECT id FROM songs WHERE tagsVersion < 1 AND missing = 0")
    suspend fun getUntaggedSongIds(): List<String>

    @Query("SELECT * FROM songs WHERE id = :id")
    suspend fun getById(id: String): SongEntity?

    /** 批量取单曲（写回等多选链路一次查全量，避免 N 次逐条；分片防 IN 参数上限） */
    @Query("SELECT * FROM songs WHERE id IN (:ids)")
    suspend fun getByIds(ids: List<String>): List<SongEntity>

    /** 按界面传入的顺序恢复曲目，忽略已移除和丢失的条目。 */
    @Transaction
    suspend fun getPlayableInOrder(ids: List<String>): List<SongEntity> {
        val ordered = ids.distinct()
        val available = ordered.chunked(900).flatMap { getByIds(it) }
            .filterNot { it.missing }.associateBy { it.id }
        return ordered.mapNotNull(available::get)
    }

    /** 标题模糊搜索（丢失歌不参与） */
    @Query("SELECT * FROM songs WHERE missing = 0 AND title LIKE '%' || :query || '%' COLLATE NOCASE ORDER BY title COLLATE NOCASE ASC")
    suspend fun searchByTitle(query: String): List<SongEntity>

    /** 按音源取全部行（**含 missing**：扫描合并需保留旧行数据，删音源需清全部 id） */
    @Query("SELECT * FROM songs WHERE sourceId = :sourceId")
    suspend fun getBySource(sourceId: String): List<SongEntity>

    /**
     * 扫描前把该音源存量行全部标记为「丢失」，随后扫描到的行 upsert 时复位。
     * 取代旧 `deleteBySourceExcept` 硬删：网络/挂载抖动不再清库。
     */
    @Query("UPDATE songs SET missing = 1 WHERE sourceId = :sourceId")
    suspend fun markAllMissing(sourceId: String)

    @Query("DELETE FROM songs WHERE sourceId = :sourceId")
    suspend fun deleteBySource(sourceId: String)

    /** 删除单曲 */
    @Query("DELETE FROM songs WHERE id = :id")
    suspend fun deleteById(id: String)

    @Query("SELECT COUNT(*) FROM songs")
    suspend fun count(): Int

    /** 清空专辑/艺术家索引（重建前调用） */
    @Query("DELETE FROM song_album_cross_ref")
    suspend fun clearSongAlbumRefs()

    @Query("DELETE FROM song_artist_cross_ref")
    suspend fun clearSongArtistRefs()

    @Upsert
    suspend fun insertSongAlbumRefs(refs: List<SongAlbumCrossRef>)

    @Upsert
    suspend fun insertSongArtistRefs(refs: List<SongArtistCrossRef>)
}
