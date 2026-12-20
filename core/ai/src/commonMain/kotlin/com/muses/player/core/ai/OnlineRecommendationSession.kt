package com.muses.player.core.ai

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.FavoriteSongsState
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.model.download.DownloadStatus
import com.muses.player.core.search.OnlineSearchResult
import com.muses.player.core.search.OnlineSearchSession
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/** 复用旧版推荐池、曲库画像和在线匹配服务，向 MyGo 提供预览、补齐和反馈。 */
class OnlineRecommendationSession(
    private val settings: SettingsRepository,
    private val credentials: CredentialsRepository,
    private val profileBuilder: LibraryProfileBuilder,
    private val service: AiRecommendService,
    private val results: OnlineSearchSession,
    private val downloads: DownloadQueueStore,
    private val chat: AiChatClient,
) {
    private val poolLock = Mutex()
    private val refillLock = Mutex()
    private val configLock = Mutex()

    suspend fun preview(favorites: FavoriteSongsState): JsonObject {
        val tracks = loadPool().result.tracks.asSequence()
            .map { it.result }
            .filterNot { favorites.isInLibrary(it.toSong("online")) }
            .take(3)
            .toList()
        return buildJsonObject {
            putJsonArray("titles") {
                tracks.forEach { add(it.name) }
            }
            putJsonArray("coverIds") {
                tracks.forEach { add(if (it.coverUrl.isNullOrBlank()) "" else it.previewCoverId()) }
            }
        }
    }

    suspend fun artwork(id: String): String? {
        if (!id.startsWith("recommendation:")) return null
        return loadPool().result.tracks.firstOrNull { it.result.previewCoverId() == id }?.result?.coverUrl
    }

    private fun OnlineSearchResult.previewCoverId(): String = "recommendation:$platform:$songId"

    suspend fun list(): JsonObject {
        val tracks = loadPool().result.tracks
        val page = results.publish(tracks.map { it.result })
        return buildJsonObject {
            page.forEach { (name, value) -> put(name, value) }
            putJsonObject("reasons") {
                for (track in tracks) {
                    track.suggestion.reason?.let { put(track.result.toSong("online").id, it) }
                }
            }
        }
    }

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

    suspend fun dismiss(songId: String): JsonObject {
        updatePool { pool ->
            val track = pool.result.tracks.firstOrNull { it.result.toSong("online").id == songId }
            if (track == null) pool else pool.respond(track.result.name, track.result.artist, liked = false)
        }
        return buildJsonObject { }
    }

    suspend fun refill(): JsonObject {
        if (!refillLock.tryLock()) return status("正在补充推荐")
        return try {
            withTimeout(180_000) { fillPool() }
        } catch (_: TimeoutCancellationException) {
            status("补充推荐超时，已保留现有歌曲")
        } catch (e: CancellationException) {
            throw e
        } catch (_: AiServiceUrlException) {
            status("服务地址无效，请在设置中检查")
        } catch (_: Exception) {
            status("补充推荐失败，请检查网络和推荐设置")
        } finally {
            refillLock.unlock()
        }
    }

    private suspend fun fillPool(): JsonObject {
        val base = profileBuilder.build()
        val completed = downloads.load().filter { it.status == DownloadStatus.COMPLETED }
        var pool = updatePool { old ->
            var updated = old
            for (task in completed) {
                if (updated.feedback.none { it.liked && it.name == task.track.title && it.artist == task.track.artist }) {
                    updated = updated.respond(task.track.title, task.track.artist, liked = true)
                }
            }
            updated.merge(RecommendPool().result, base)
        }
        if (pool.result.tracks.size >= AiRecommendService.DEFAULT_COUNT) return status("推荐已补齐")
        val config = configLock.withLock {
            AiRecommendConfig(
                settings.aiBaseUrl.first(), settings.aiModel.first(),
                credentials.getPassword(AI_API_KEY_SOURCE_ID).orEmpty(),
            )
        }
        if (!config.isUsable) return status("请先配置推荐服务")
        if (base.isEmpty) return status("曲库还没有歌曲，请先扫描本地或 WebDAV 音源")
        repeat(3) {
            val missing = AiRecommendService.DEFAULT_COUNT - pool.result.tracks.size
            if (missing <= 0) return status("推荐已补齐")
            val batch = service.recommend(pool.profile(base), config, missing)
            val latest = profileBuilder.build()
            pool = updatePool { it.merge(batch, latest) }
        }
        return status(
            if (pool.result.tracks.size >= AiRecommendService.DEFAULT_COUNT) "推荐已补齐"
            else "匹配到的新歌曲暂时不足，已保留现有推荐",
        )
    }

    private suspend fun loadPool(): RecommendPool = RecommendPoolSnapshot.decode(settings.aiDailyRecommend.first())

    private suspend fun updatePool(update: (RecommendPool) -> RecommendPool): RecommendPool = poolLock.withLock {
        val old = loadPool()
        val updated = update(old)
        if (updated != old) settings.setAiDailyRecommend(RecommendPoolSnapshot.encode(updated))
        updated
    }

    private fun status(message: String): JsonObject = buildJsonObject { put("message", message) }
}
