package com.muses.player.engine

import com.muses.player.core.data.repository.DataStoreSettingsRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.di.lxSdkModule
import com.muses.player.core.search.di.searchModule
import com.muses.player.desktop.di.DesktopContainer
import org.koin.core.module.Module
import org.koin.dsl.module

val engineModule: Module = module {
    single { DesktopContainer.settingsStore }
    single<SettingsRepository> { DataStoreSettingsRepository(DesktopContainer.settingsStore) }
}

val engineModules: List<Module> = listOf(engineModule, lxSdkModule(), searchModule())
