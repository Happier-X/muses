package com.muses.player.engine

import com.muses.player.core.data.db.MusesDatabase
import com.muses.player.core.data.repository.removeLibrarySource
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

internal class LocalFolderLibrary(private val database: MusesDatabase) {
    private val scanLock = Mutex()

    suspend fun remove(id: String): Set<String> =
        scanLock.withLock { database.removeLibrarySource(id, SourceType.LOCAL) }
}
