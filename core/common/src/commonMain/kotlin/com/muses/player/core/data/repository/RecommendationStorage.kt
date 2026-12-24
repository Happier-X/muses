package com.muses.player.core.data.repository

import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private const val AI_API_KEY_SOURCE_ID = "ai-recommend"

// 仅桥接原有加密凭据、设置和推荐池的条件写入。模型调用均由 MyGo 完成。
class RecommendationStorage(
    private val settings: SettingsRepository,
    private val credentials: CredentialsRepository,
) {
    private val configLock = Mutex()

    suspend fun configuration(includeKey: Boolean = false): JsonObject = configLock.withLock { snapshot(includeKey) }

    private suspend fun snapshot(includeKey: Boolean): JsonObject {
        val serviceName = settings.aiServiceName.first()
        val baseUrl = settings.aiBaseUrl.first()
        val model = settings.aiModel.first()
        val key = credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty()
        return buildJsonObject {
            put("serviceName", serviceName)
            put("baseUrl", baseUrl)
            put("model", model)
            put("hasKey", key.isNotBlank())
            if (includeKey) put("apiKey", key)
        }
    }

    suspend fun saveConfiguration(baseUrl: String, model: String, apiKey: String, serviceName: String?): JsonObject =
        configLock.withLock {
            require(baseUrl.isNotBlank() && model.isNotBlank() && apiKey.isNotBlank())
            val previous = credentials.getPassword(AI_API_KEY_SOURCE_ID)
            credentials.savePassword(AI_API_KEY_SOURCE_ID, apiKey)
            try {
                settings.setAiEndpoint(baseUrl, model, serviceName)
            } catch (failure: Exception) {
                if (previous == null) credentials.clearPassword(AI_API_KEY_SOURCE_ID)
                else credentials.savePassword(AI_API_KEY_SOURCE_ID, previous)
                throw failure
            }
            snapshot(false)
        }

    suspend fun store(previous: String, snapshot: String): JsonObject {
        val saved = settings.replaceRecommendationPool(previous, snapshot)
        return buildJsonObject { put("saved", saved) }
    }
}
