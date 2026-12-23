package com.muses.player.feature.scrape

import com.muses.player.core.ai.AI_API_KEY_SOURCE_ID
import com.muses.player.core.ai.AiRecommendConfig
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import kotlinx.coroutines.flow.first
import org.koin.dsl.module

val scrapeFeatureModule = module {
    single { ScrapeReviewDraftStore(get()) }
}

internal suspend fun readScrapeAiConfig(settings: SettingsRepository, credentials: CredentialsRepository) =
    AiRecommendConfig(
        baseUrl = settings.aiBaseUrl.first(),
        model = settings.aiModel.first(),
        apiKey = credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty(),
    )
