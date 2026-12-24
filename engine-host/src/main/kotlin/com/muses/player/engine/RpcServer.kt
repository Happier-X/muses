package com.muses.player.engine

import com.muses.player.download.HostCommand
import com.muses.player.core.data.repository.RecommendationStorage
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.webdav.WebDavAuthRegistry
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.sync.SyncStorage
import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.util.concurrent.Executors
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.add
import kotlinx.serialization.json.putJsonArray

/**
 * 引擎 RPC：本机回环 HTTP + JSON，供 MyGo 桌面客户端调用。
 *
 * - 只绑 127.0.0.1，端口由系统分配（0），启动时连同一次性 token 写进握手文件；
 * - 每个请求校验 `Authorization: Bearer <token>`；token 每次进程启动随机生成，
 *   文件在退出时删除。
 *
 * 用 JDK 自带 HttpServer：不引入服务端框架，依赖面与打包体积都不变。
 */
class RpcServer(
    private val engine: MusicEngine,
    credentials: CredentialsRepository,
    private val webDav: WebDavAuthRegistry,
    private val online: LxSourceManager,
    private val settings: SettingsRepository,
    private val scrape: () -> MyGoScrape,
    private val singleReview: () -> MyGoSingleReview,
    private val sync: () -> SyncStorage,
) {

    private val recommendations = RecommendationStorage(settings, credentials)

    /** 开发模式（MUSES_ENGINE_DEV=1）：固定端口、免鉴权，供本机开发调试 */
    private val devMode = System.getenv("MUSES_ENGINE_DEV") == "1"

    val token: String = if (devMode) "" else java.util.UUID.randomUUID().toString()

    private val server: HttpServer =
        HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), if (devMode) 47821 else 0), 0)

    val port: Int get() = server.address.port
    private val executor = Executors.newVirtualThreadPerTaskExecutor()

    fun start() {
        server.executor = executor

        route("/health") { _, _ ->
            buildJsonObject {
                put("ok", true)
                put("app", "muses-engine")
                put("version", EngineHost.version)
            }
        }
        route("/") { ex, body ->
            val request = HostCommand(ex.requestURI.path, body, ex.requestMethod)
            with(request) {
                when (name) {
                    "untagged" -> {
                        scrape().enqueueUntaggedAfterScan(settings, engineDatabase.songDao())
                        emptyJson()
                    }
                    "playbackSource" -> engine.playbackSource(required("songId"))
                    "playbackSettings" -> {
                        engine.playbackPreferences.update(required("key"), body["value"] as? JsonPrimitive, android = false)
                        emptyJson()
                    }
                    "credential" -> {
                        require(token.isNotEmpty() && ex.requestMethod == "POST") { "请从客户端管理音源" }
                        webDav.credential(required("action"), required("id"), required("token"), text("password").orEmpty())
                        emptyJson()
                    }
                    "deleteWithSongs" -> {
                        sources(online)
                        val ids = engine.removeSourceSongs(required("id"))
                        buildJsonObject {
                            putJsonArray("songIds") { ids.forEach { add(JsonPrimitive(it)) } }
                            put("message", "删除成功")
                        }
                    }
                    "queueTrack" -> engine.queueTrack(required("songId"))
                    "onlineTracks" -> engine.onlineTracks(body)
                    "storeRecommendations", "editor", "recommendations", "readRecommendations" ->
                        recommendations(this@RpcServer.recommendations, token.isNotEmpty())
                    "candidates" -> engine.searchFavorites(pageIds())
                    "sync" -> sync().request(body)
                    "scrape" -> scrape().request(body)
                    "scrapeSnapshot" -> scrape().request()
                    "review" -> singleReview().request(body)
                    "downloads", "downloadSnapshot", "downloadSettings" -> downloads(engine.downloadQueue)
                    "enqueue" -> engine.enqueueDownload(required("songId"))
                    "favorite" -> engine.favorite(required("songId"), body)
                    "lyrics" -> engine.lyrics(ex.queryParams["songId"].orEmpty())
                    else -> sources(online)
                }
            }
        }
        server.start()
    }

    fun stop() {
        server.stop(0)
        executor.shutdownNow()
    }

    private fun route(path: String, handler: suspend (HttpExchange, JsonObject) -> JsonObject) {
        server.createContext(path) { ex ->
            if (!authorized(ex)) return@createContext reply(ex, 401, "unauthorized")
            if (token.isNotEmpty()) ex.requestHeaders.getFirst("X-Muses-Catalog")?.let(CatalogClient::register)
            val result = try {
                val body = ex.requestBody.use { it.readBytes() }
                val json = if (body.isEmpty()) emptyJson() else Json.parseToJsonElement(body.decodeToString()).jsonObject
                runBlocking { handler(ex, json) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                val failure = buildJsonObject { put("error", e.message ?: "请求处理失败") }
                return@createContext reply(ex, 400, failure.toString())
            }
            // 审核页的 error 是页面状态，成功返回的快照仍需交给客户端展示。
            reply(ex, 200, result.toString())
        }
    }

    private fun emptyJson(): JsonObject = buildJsonObject { }

    private fun authorized(ex: HttpExchange): Boolean =
        token.isEmpty() || ex.requestHeaders.getFirst("Authorization") == "Bearer $token"

    private val HttpExchange.queryParams: Map<String, String>
        get() = requestURI.rawQuery.orEmpty()
            .split('&')
            .filter { it.contains('=') }
            .associate { it.substringBefore('=') to URLDecoder.decode(it.substringAfter('='), Charsets.UTF_8) }

    private fun reply(ex: HttpExchange, status: Int, body: String) {
        val bytes = body.toByteArray()
        ex.responseHeaders.add("Content-Type", "application/json; charset=utf-8")
        ex.sendResponseHeaders(status, bytes.size.toLong())
        ex.responseBody.use { it.write(bytes) }
    }
}
