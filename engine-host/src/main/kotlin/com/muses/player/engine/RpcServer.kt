package com.muses.player.engine

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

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
        HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), if (devMode) EngineProtocol.port else 0), 0)

    val port: Int get() = server.address.port
    private val executor = Executors.newVirtualThreadPerTaskExecutor()

    fun start() {
        server.executor = executor

        route("/health") { _, _ -> EngineProtocol.health() }
        route("/") { ex, body ->
            val request = HostCommand(ex.requestURI.path, body, ex.requestMethod)
            request.dispatch(online, { engine.downloadQueue }, recommendations, token.isNotEmpty(),
                { engine.search }, { engine.favorites }, engine::recentTrack, sync,
                onUntagged = { scrape().enqueueUntaggedAfterScan(settings); emptyJson() },
                onPlaybackSource = engine::playbackSource,
                onPlaybackSettings = { key, value ->
                    engine.playbackPreferences.update(requireNotNull(key) { HostNotice.MissingKey.text }, value, android = false)
                    emptyJson()
                },
                onCredential = { action, id, key, password ->
                    webDav.credential(action, id, key, password)
                    emptyJson()
                },
                onDeleteWithSongs = { id ->
                    val ids = engine.removeSourceSongs(id)
                    buildJsonObject {
                        putJsonArray("songIds") { ids.forEach { add(JsonPrimitive(it)) } }
                        put("message", HostNotice.Deleted.text)
                    }
                },
                onQueueTrack = engine::queueTrack,
                onScrape = { scrape().request(body) }, onScrapeSnapshot = { scrape().request() },
                onReview = { singleReview().request(body) },
                onLyrics = { engine.lyrics(ex.queryParams["songId"].orEmpty()) },
            )
        }
        server.start()
    }

    fun stop() {
        server.stop(0)
        executor.shutdownNow()
    }

    private fun route(path: String, handler: suspend (HttpExchange, JsonObject) -> JsonObject) {
        server.createContext(path) { ex ->
            if (!authorized(ex)) return@createContext ex.reply(401, "unauthorized")
            if (token.isNotEmpty()) ex.requestHeaders.getFirst(EngineProtocol.catalog)?.let(CatalogClient::register)
            val result = hostAttempt({
                val body = ex.requestBody.use { it.readBytes() }
                val json = if (body.isEmpty()) emptyJson() else Json.parseToJsonElement(body.decodeToString()).jsonObject
                runBlocking { handler(ex, json) }
            }) { e ->
                val failure = buildJsonObject { put("error", HostNotice.RequestFailed.detail(e)) }
                return@createContext ex.reply(400, failure.toString())
            }
            // 审核页的 error 是页面状态，成功返回的快照仍需交给客户端展示。
            ex.reply(200, result.toString())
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
}
