package com.muses.player.core.search.di

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.search.CrossPlatformTrackMatcher
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import com.muses.player.core.search.OnlineSearchService
import com.muses.player.core.search.OnlineSearchSession
import com.muses.player.core.search.OnlineSongVersionService
import com.muses.player.core.search.http.SearchHttp
import com.muses.player.core.search.provider.KgSearchProvider
import com.muses.player.core.search.provider.KwSearchProvider
import com.muses.player.core.search.provider.MgSearchProvider
import com.muses.player.core.search.provider.TxSearchProvider
import com.muses.player.core.search.provider.WySearchProvider
import org.koin.dsl.module

fun searchModule() = module {
    single { SearchHttp() }
    single { OnlineSongVersionService(get()) }
    single { KwSearchProvider(get()) }
    single { TxSearchProvider(get()) }
    single { WySearchProvider(get()) }
    single { KgSearchProvider(get()) }
    single { MgSearchProvider(get()) }
    single {
        OnlineSearchService(
            providers = listOf(get<KwSearchProvider>(), get<TxSearchProvider>(), get<WySearchProvider>(), get<KgSearchProvider>(), get<MgSearchProvider>()),
        )
    }

    single<OnlineTrackCandidateProvider> { CrossPlatformTrackMatcher(get()) }
    single { OnlineSearchSession(get(), get<SettingsRepository>().onlinePreferredQuality) }
    single<OnlinePlayableUrlProbe> {
        val http: SearchHttp = get()
        object : OnlinePlayableUrlProbe {
            override suspend fun canOpen(url: String) = http.canOpenAudio(url)
            override suspend fun canOpen(url: String, expectedDurationMs: Long?) =
                http.canOpenAudio(url, expectedDurationMs)
        }
    }
}
