package com.muses.player.core.data.repository

import androidx.room.immediateTransaction
import androidx.room.useWriterConnection
import com.muses.player.core.data.db.MusesDatabase
import com.muses.player.core.model.SourceType

suspend fun MusesDatabase.removeLibrarySource(id: String, type: SourceType): Set<String> {
    require(type == SourceType.LOCAL || type == SourceType.WEBDAV) { "请在在线音源管理中移除脚本" }
    return useWriterConnection { connection ->
        connection.immediateTransaction {
            val sources = sourceDao()
            val source = sources.getById(id)
            require(source?.type == type.name) { "找不到音源，请刷新列表" }
            val songs = songDao()
            val ids = songs.getBySource(id).map { it.id }.toSet()
            RoomSongRepository(songs, albumDao(), artistDao()).deleteSourceSongs(id)
            sources.deleteById(id)
            ids
        }
    }
}
