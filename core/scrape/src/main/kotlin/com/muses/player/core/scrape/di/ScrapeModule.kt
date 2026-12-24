package com.muses.player.core.scrape.di

import com.muses.player.core.data.tag.AudioTagReader
import com.muses.player.core.scrape.editmeta.scrapeServices
import com.muses.player.core.scrape.writeback.AndroidLocalAudioTagFileWriter
import com.muses.player.core.scrape.writeback.UploadedAudioInvalidator
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val scrapeModule = module {
    includes(scrapeServices(desktop = false) { AndroidLocalAudioTagFileWriter(androidContext(), it) })
    single {
        val reader = get<AudioTagReader>()
        UploadedAudioInvalidator { reader.invalidate(it) }
    }
}
