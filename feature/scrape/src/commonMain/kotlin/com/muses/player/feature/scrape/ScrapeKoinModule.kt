package com.muses.player.feature.scrape

import org.koin.dsl.module

val scrapeFeatureModule = module {
    single { ScrapeReviewDraftStore(get()) }
}
