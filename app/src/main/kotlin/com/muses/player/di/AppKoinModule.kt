package com.muses.player.di

import com.muses.player.core.data.di.databaseModule
import com.muses.player.core.data.repository.repositoryModule
import com.muses.player.core.data.tag.tagModule
import com.muses.player.core.lyrics.di.lyricsModule
import com.muses.player.core.lxsdk.di.lxSdkModule
import com.muses.player.core.media.playback.playbackModule
import com.muses.player.feature.shell.di.catalogModule
import com.muses.player.core.scrape.di.scrapeModule
// U11：webdavCoreModule（Ktor 客户端/AuthRegistry/限流器跨平台绑定）+ webdavModule（OkHttp 流播绑定）
import com.muses.player.core.webdav.webdavCoreModule
import com.muses.player.core.webdav.webdavModule
import com.muses.player.feature.scrape.scrapeFeatureModule
// 下载与同步服务装配
import com.muses.player.feature.shell.di.shellModule

/** 全量模块聚合：`MusesApplication.startKoin` 唯一入口（P2a design §3）。 */
val appModules = listOf(
    databaseModule,
    tagModule,
    repositoryModule,
    lyricsModule,
    playbackModule,
    // 洛雪自定义音源（在线音源）引擎与端口装配
    lxSdkModule(),
    catalogModule { data ->
        kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
            dev.mygo.MusesCatalog.request(data)
        }
    },
    scrapeModule,
    webdavModule,
    webdavCoreModule,
    scrapeFeatureModule,
    shellModule,
)
