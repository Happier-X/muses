package com.muses.player.core.lxsdk.di

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.LxOnlineMetadataResolver
import com.muses.player.core.lxsdk.LxOnlineTrackResolver
import com.muses.player.core.lxsdk.LxScriptRepository
import com.muses.player.core.lxsdk.PlaybackPreferences
import com.muses.player.core.lxsdk.crypto.LxCrypto
import com.muses.player.core.lxsdk.crypto.LxCryptoJvm
import com.muses.player.core.lxsdk.http.LxHttpClient
import com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater
import com.muses.player.core.lxsdk.store.FileLxScriptStore
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.model.online.CachedOnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackMetadataResolver
import com.muses.player.core.model.online.OnlineTrackResolver
import kotlinx.coroutines.flow.first
import org.koin.dsl.module

/** 仅在首次解析或显式刷新时加载 Go 选出的脚本，避免在应用目录初始化前读文件。 */
fun lxSdkModule() = module {
    single<LxCrypto> { LxCryptoJvm() }
    single { LxHttpClient() }
    single { FileLxScriptStore() }
    single {
        val store = get<FileLxScriptStore>()
        val settings = get<SettingsRepository>()
        LxScriptRepository(get(), get(), storedScriptsProvider = {
            store.active(settings.builtinLxSourcesEnabled.first())
        })
    }
    single { BuiltinLxSourceUpdater(get(), get(), get(), get()) }
    single { LxSourceManager(get(), get(), get(), get()) }
    single { PlaybackPreferences(get()) }
    single<OnlineTrackResolver> { LxOnlineTrackResolver(get(), candidateProvider = getOrNull(), urlProbe = getOrNull()) }

    /**
     * 播放页封面/歌词端口（脚本 `pic` / `lyric` 动作）。
     * 与直链端口同源共享 [LxScriptRepository]，复用同一批已加载引擎，不额外拉起 QuickJS runtime。
     *
     * 外层套 [CachedOnlineTrackMetadataResolver]：播放页与迷你条各自订阅当前曲，
     * 同一首歌只应真正拉一次脚本（Koin 单例共享同一份缓存）。
     */
    single<OnlineTrackMetadataResolver> {
        CachedOnlineTrackMetadataResolver(LxOnlineMetadataResolver(get()))
    }
}
