package com.muses.player.core.data.dao

import androidx.room.Dao
import androidx.room.Query
import androidx.room.Upsert
import com.muses.player.core.data.db.AlbumEntity

@Dao
interface AlbumDao {

    @Upsert
    suspend fun insertAll(albums: List<AlbumEntity>)

    @Query("DELETE FROM albums")
    suspend fun deleteAll()
}
