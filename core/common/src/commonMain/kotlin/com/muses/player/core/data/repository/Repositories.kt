package com.muses.player.core.data.repository

import com.muses.player.core.model.Song
import com.muses.player.core.model.Source
import com.muses.player.core.scrape.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.*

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
        queue(read { NativeApi.libraryMatches(id = song.id, title = song.title, artist = song.artist) })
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
