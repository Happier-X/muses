package com.muses.player.core.search.di

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.search.OnlineSearchSession
import com.muses.player.core.search.http.SearchHttp
import org.koin.dsl.module

import com.muses.player.core.search.OnlineSearchResult
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.add

fun searchModule(lookup: suspend (ByteArray) -> ByteArray) = module {
    single { SearchHttp() }
    single<OnlineTrackCandidateProvider> {
        OnlineTrackCandidateProvider { ref, platforms ->
            val request = buildJsonObject {
                put("platform", ref.platform)
                put("musicInfoJson", ref.musicInfoJson)
                putJsonArray("platforms") { platforms.forEach { add(it) } }
            }
            try {
                val data = lookup(request.toString().encodeToByteArray())
                Json.decodeFromString<List<OnlineSearchResult>>(data.decodeToString())
                    .map { it.toTrackRef(ref.sourceId, ref.quality) }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                emptyList()
            }
        }
    }
    single { OnlineSearchSession(get<SettingsRepository>().onlinePreferredQuality) }
    single<OnlinePlayableUrlProbe> {
        val http: SearchHttp = get()
        object : OnlinePlayableUrlProbe {
            override suspend fun canOpen(url: String) = http.canOpenAudio(url)
            override suspend fun canOpen(url: String, expectedDurationMs: Long?) =
                http.canOpenAudio(url, expectedDurationMs)
        }
    }
}
