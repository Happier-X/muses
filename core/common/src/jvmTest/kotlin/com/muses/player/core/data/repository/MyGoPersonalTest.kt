package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.emptyPreferences
import com.muses.player.core.data.db.createJvmInMemoryDatabase
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlin.test.Test
import kotlin.test.assertEquals

class MyGoPersonalTest {
    @Test fun 收藏变更校验版本与曲目() = runTest {
        val store = object : DataStore<Preferences> {
            override val data = MutableStateFlow(emptyPreferences())
            override suspend fun updateData(transform: suspend (Preferences) -> Preferences): Preferences =
                transform(data.value).also { data.value = it }
        }
        val db = createJvmInMemoryDatabase()
        try {
            val favorites = FavoriteSongsStore(store, RoomSongRepository(db.songDao(), db.albumDao(), db.artistDao()), backgroundScope)
            val track = Song("online", "来源", OnlineTrackRef("wy", "{}", "来源").encode(), "线上", "甲", "专辑",
                durationMs = 2000, coverUri = "封面", sourceType = SourceType.ONLINE)
            favorites.setLiked(track, true)
            val alias = track.copy(id = "alias", artist = "甲（Artist）")
            suspend fun change() = buildJsonObject {
                put("revision", favorites.selectionData(listOf(alias)).getValue("revision"))
                put("liked", false)
                putJsonArray("replace") { add(0) }
            }
            val old = change()
            val otherTrack = track.copy(id = "other", title = "另一首")
            favorites.setLiked(otherTrack, true)
            assertEquals("false", favorites.commitSelection(alias, old).getValue("committed").toString())
            val current = change()
            assertEquals("false", favorites.commitSelection(otherTrack, current).getValue("committed").toString())
            assertEquals("true", favorites.commitSelection(alias, current).getValue("committed").toString())
            assertEquals(listOf("other" to true, "alias" to false), favorites.selections().map { it.track.id to it.liked })
            assertEquals(alias.path, favorites.selections().last().track.reference)
        } finally {
            db.close()
        }
    }
}
