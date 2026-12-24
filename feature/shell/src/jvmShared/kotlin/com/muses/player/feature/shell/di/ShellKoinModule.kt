package com.muses.player.feature.shell.di
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.scrape.NativeApi
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.data.repository.FavoriteSongsStore
import com.muses.player.core.model.Song
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackSession
import kotlinx.serialization.json.*

/** 下载与同步服务装配。 */
class MyGoCatalog(val request: suspend (ByteArray) -> ByteArray) :
    OnlinePlayableUrlProbe, OnlineTrackCandidateProvider {
    override suspend fun canOpen(url: String) = canOpen(url, null)

    override suspend fun canOpen(url: String, expectedDurationMs: Long?) =
        NativeApi.probe(send = request, url = url, expectedMs = expectedDurationMs ?: 0)

    override suspend fun candidates(ref: OnlineTrackRef, platforms: List<String>): List<OnlineTrackRef> =
        hostAttempt({
            NativeApi.candidates(send = request, platform = ref.platform, musicInfoJson = ref.musicInfoJson, platforms = platforms).map {
                ref.copy(platform = it.platform, musicInfoJson = it.musicInfoJson)
            }
        }) { _ -> emptyList() }

    suspend fun lookup(id: String, favorites: FavoriteSongsStore, android: Boolean, purpose: String,
        history: suspend () -> Song?): Song? {
        for (source in HostApi.Bridge.trackLookup(android, purpose, id)) {
            val hit = when (source) {
                "session" -> OnlineTrackSession.find(id)
                "library" -> GoLibrary.playable(id)
                "favorites" -> favorites.savedOnlineSongs()[id]
                "history" -> history()
                "catalog" -> find(id)
                else -> null
            }
            if (hit != null) return hit
        }
        return null
    }

    suspend fun find(id: String): Song? = if (!id.startsWith("online:")) null else
        OnlineTrackSession.decodeSaved(NativeApi.trackIds(send = request, ids = listOf(id))).firstOrNull()

    suspend fun favoriteCandidates(pageIds: List<String>, favorites: FavoriteSongsStore) =
        favorites.selectionData(if (pageIds.isEmpty()) emptyList() else OnlineTrackSession.decodeSaved(NativeApi.trackPages(send = request, pages = pageIds)))

    suspend fun onlineTracks(body: JsonObject) = OnlineTrackSession.exchange(body)
}
