package com.muses.player.core.scrape.editmeta

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.store.createDataStore
import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.gdstudio.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.international.*
import com.muses.player.core.scrape.ports.JaudiotaggerTagPort
import com.muses.player.core.scrape.ports.TagPort
import com.muses.player.core.scrape.queue.ScrapeHistoryStore
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.writeback.*
import com.muses.player.core.webdav.WebDavClient
import com.muses.player.core.webdav.WebDavRateLimiter
import java.io.File
import kotlinx.coroutines.flow.first
import org.koin.core.scope.Scope
import org.koin.dsl.module

private class ScrapePreferences(val store: DataStore<Preferences>)

// 目录和服务均在首次请求时解析，桌面端此时已经登记 Go 目录服务。
fun scrapeServices(desktop: Boolean, local: Scope.(TagPort) -> AudioTagFileWriter) = module {
    single { hostResult<ScrapeProfile>(HostApi.chains(desktop)) }
    single { ScrapePreferences(get<ScrapeProfile>().preferences?.let { createDataStore(it) } ?: get()) }
    single { ScrapeHttp(rateLimiter = get<WebDavRateLimiter>()) }
    single {
        val settings = get<SettingsRepository>()
        GdScrapeClient(get(), enabled = { settings.builtinLxSourcesEnabled.first() })
    }
    single { MusicBrainzClient(get()) }
    single { LrcApiSettingsStore(get<DataStore<Preferences>>()) }
    single { ScrapeChains(get(), get(), get(), get(), get(), get(), get(), get()) }
    single { get<ScrapeChains>().textMatcher }
    single { get<ScrapeChains>().coverMatcher }
    single { get<ScrapeChains>().search }
    single { RollbackJournalStore(dataStore = get<ScrapePreferences>().store) }
    single { ScrapeQueueStore(dataStore = get<ScrapePreferences>().store, existingSongIds = { GoLibrary.visibleIds() }) }
    single { ScrapeHistoryStore(dataStore = get<ScrapePreferences>().store) }
    single<CoverBytesFetcher> { HttpCoverBytesFetcher(http = get()) }
    single<TagPort> { JaudiotaggerTagPort }
    single<AudioTagFileWriter> {
        val port = get<TagPort>()
        val remote = WebDavAudioTagFileWriter(
            sourceRepository = get(), credentialsRepository = get(),
            webDavClientFactory = { get<WebDavClient>() }, tagPort = port,
            tempDir = File(PlatformDirs.cacheDir(), get<ScrapeProfile>().temporary).apply { mkdirs() },
        )
        SourceTagWriter(local(port), remote)
    }
    single {
        val history = get<ScrapeHistoryStore>()
        val cache = get<UploadedAudioInvalidator>()
        WritebackOrchestrator(
            songRepository = get(), journalStore = get(), fileWriter = get(),
            coverSnapshotStore = CoverSnapshotStore(File(PlatformDirs.appDataDir(), get<ScrapeProfile>().snapshots)),
            coverBytesFetcher = get(), historySink = { history.append(it) },
            nowMs = System::currentTimeMillis, audioTagCacheInvalidator = { cache.invalidate(it) },
        )
    }
}
