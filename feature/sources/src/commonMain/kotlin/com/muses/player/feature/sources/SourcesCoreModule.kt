package com.muses.player.feature.sources

import org.koin.dsl.module

/** 本地曲库刷新与安卓平台扫描端口装配。 */
val sourcesCoreModule = module {
    single { LibraryRefreshScanner(get(), get(), get()) }
}
