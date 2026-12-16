package com.muses.player.engine

import com.muses.player.core.ai.di.aiModule
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.DataStoreSettingsRepository
import com.muses.player.core.data.repository.PlayStatsRepository
import com.muses.player.core.data.repository.RecentPlaysRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.lxsdk.di.lxSdkModule
import com.muses.player.core.search.di.searchModule
import com.muses.player.desktop.di.DesktopContainer
import org.koin.core.module.Module
import org.koin.dsl.module

val engineModule: Module = module {
    single { DesktopContainer.settingsStore }
    single<SettingsRepository> { DataStoreSettingsRepository(DesktopContainer.settingsStore) }
    single<CredentialsRepository> { DesktopContainer.credentials() }
    single { DesktopContainer.database().songDao() }
    single { RecentPlaysRepository(get()) }
    single { PlayStatsRepository(get()) }
    single { DownloadQueueStore(get()) }
}

val engineModules: List<Module> = listOf(engineModule, lxSdkModule(), searchModule(), aiModule())
