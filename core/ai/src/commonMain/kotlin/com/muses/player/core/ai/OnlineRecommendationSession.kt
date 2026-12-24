package com.muses.player.core.ai

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

class OnlineRecommendationSession(
    private val settings: SettingsRepository,
    private val credentials: CredentialsRepository,
    private val chat: AiChatClient,
) {
    private val configLock = Mutex()

    suspend fun configuration(includeKey: Boolean = false): JsonObject = configLock.withLock {
        val serviceName = settings.aiServiceName.first()
        val baseUrl = settings.aiBaseUrl.first()
        val model = settings.aiModel.first()
        val key = credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty()
        buildJsonObject {
            put("serviceName", serviceName)
            put("baseUrl", baseUrl)
            put("model", model)
            put("hasKey", key.isNotBlank())
            if (includeKey) put("apiKey", key)
        }
    }

    suspend fun models(baseUrl: String, apiKey: String): JsonObject {
        val url = validateAiBaseUrl(baseUrl)
        val key = apiKey.trim().ifEmpty {
            configLock.withLock {
                require(url == normalizeAiBaseUrl(settings.aiBaseUrl.first())) {
                    "服务地址已变更，请输入对应的 API 密钥"
                }
                credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty()
            }
        }
        require(key.isNotBlank()) { "请输入 API 密钥" }
        val models = chat.listModels(url, key)
        return buildJsonObject {
            putJsonArray("models") { models.forEach { add(it) } }
        }
    }

    suspend fun saveConfiguration(
        baseUrl: String,
        model: String,
        apiKey: String,
        serviceName: String?,
        testConnection: Boolean,
    ): JsonObject {
        val url = validateAiBaseUrl(baseUrl)
        val modelName = model.trim()
        require(modelName.isNotEmpty()) { "请输入模型名称" }
        val enteredKey = apiKey.trim()
        val key = configLock.withLock {
            val effectiveKey = enteredKey.ifEmpty {
                val storedKey = credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty()
                require(storedKey.isNotBlank()) { "请输入 API 密钥" }
                require(url == normalizeAiBaseUrl(settings.aiBaseUrl.first())) {
                    "服务地址已变更，请输入对应的 API 密钥"
                }
                storedKey
            }
            if (enteredKey.isNotEmpty()) credentials.savePassword(AI_API_KEY_SOURCE_ID, enteredKey)
            settings.setAiEndpoint(url, modelName, serviceName?.trim())
            effectiveKey
        }
        val saved = configuration()
        if (!testConnection) return saved
        val testStatus = try {
            withTimeoutOrNull(15_000) {
                chat.complete(AiRecommendConfig(url, modelName, key), "你是连通性测试助手。", "只回复两个字：正常")
                "连接成功"
            } ?: "连接测试超时，配置已保存"
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            "连接失败，配置已保存，请检查服务地址、密钥和模型"
        }
        return JsonObject(saved + ("testStatus" to JsonPrimitive(testStatus)))
    }

    suspend fun store(previous: String, snapshot: String): JsonObject {
        val saved = settings.replaceRecommendationPool(previous, snapshot)
        return buildJsonObject { put("saved", saved) }
    }

    suspend fun generate(prompt: String): JsonObject {
        val config = configLock.withLock {
            AiRecommendConfig(settings.aiBaseUrl.first(), settings.aiModel.first(),
                credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty())
        }
        if (!config.isUsable) return buildJsonObject { put("message", "请先配置推荐服务") }
        return try {
            val content = chat.complete(config, systemPrompt, prompt)
            buildJsonObject { put("content", content) }
        } catch (_: AiServiceUrlException) {
            buildJsonObject { put("message", "服务地址无效，请在设置中检查") }
        }
    }

    private companion object {
        val systemPrompt: String = """
            你是一位资深音乐推荐助手，熟悉华语与欧美流行、摇滚、民谣、说唱、电子、古典等各流派。

            你的任务：根据用户曲库画像，推荐用户很可能喜欢、但曲库里还没有的歌曲。

            硬性要求：
            1. 只输出 JSON 数组，不要任何解释文字，不要 markdown 代码块标记。
            2. 每个元素固定三个字段：name（歌名，必填）、artist（歌手，必填）、reason（推荐理由，12 字以内）。
            3. 推荐歌曲必须真实存在且有正式发行，歌名与歌手名要写准确——系统会去音乐平台核对，核对不到的直接丢弃。
            4. 不要推荐画像「抽样曲目」里已出现过的歌。
            5. 兼顾口味与发现：约七成选择画像中熟悉歌手的其它作品，约三成选择画像中未出现过的歌手，但流派、年代或听感要相近，避免毫无依据的跨界。
            6. 每位歌手最多推荐三首，分散歌手和专辑；推荐理由应说明相似点，不能只说“猜你喜欢”。
        """.trimIndent()
    }
}
