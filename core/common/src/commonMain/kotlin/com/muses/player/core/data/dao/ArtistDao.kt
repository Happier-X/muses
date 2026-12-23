package com.muses.player.core.data.dao

import androidx.room.Dao
import androidx.room.Query
import androidx.room.Upsert
import com.muses.player.core.data.db.ArtistEntity

@Dao
interface ArtistDao {

    @Upsert
    suspend fun insertAll(artists: List<ArtistEntity>)

    @Query("DELETE FROM artists")
    suspend fun deleteAll()
}
