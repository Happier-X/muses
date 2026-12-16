package com.muses.player.engine

import com.muses.player.core.model.SourceType
import com.muses.player.desktop.di.DesktopContainer
import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.util.concurrent.Executors
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.add
import kotlinx.serialization.json.putJsonArray

/**
 * 引擎 RPC：本机回环 HTTP + JSON，供 NSH 界面（TSX）调用。
 *
 * - 只绑 127.0.0.1，端口由系统分配（0），启动时连同一次性 token 写进握手文件；
 * - 每个请求校验 `Authorization: Bearer <token>`；token 每次进程启动随机生成，
 *   文件在退出时删除，别的进程拿不到就调不动；
 * - 播放指令转发给 Rust 音频进程，状态附带曲库里的曲目信息。
 *
 * 用 JDK 自带 HttpServer：不引入服务端框架，依赖面与打包体积都不变。
 */
class RpcServer(private val engine: MusicEngine) {

    /** 开发模式（MUSES_ENGINE_DEV=1）：固定端口、免鉴权，方便直接 nsh run 调界面 */
    private val devMode = System.getenv("MUSES_ENGINE_DEV") == "1"

    val token: String = if (devMode) "" else java.util.UUID.randomUUID().toString()

    private val server: HttpServer =
        HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), if (devMode) 47821 else 0), 0)

    val port: Int get() = server.address.port
    private val playback = lazy { RustPlayback(port, token) }
    private val executor = Executors.newVirtualThreadPerTaskExecutor()
    private val localFolders by lazy { LocalFolderLibrary(DesktopContainer.database()) }

    fun start() {
        server.executor = executor

        route("/health") { _, _ ->
            buildJsonObject {
                put("ok", true)
                put("app", "muses-engine")
                put("version", EngineHost.version)
            }
        }
        route("/library/songs") { ex, _ ->
            val query = ex.queryParams
            engine.songs(
                query["query"].orEmpty(),
                query["offset"]?.toIntOrNull() ?: 0,
                query["limit"]?.toIntOrNull() ?: 0,
                query["albumId"],
                query["artistId"],
            )
        }
        route("/library/albums") { _, _ -> engine.albums() }
        route("/library/artists") { _, _ -> engine.artists() }
        route("/library/refresh") { _, _ -> emptyJson() }
        route("/library/import-local") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请通过安装的 Muses 添加目录")
            val folder = body.stringOrNull("path") ?: return@route error("缺少音乐文件夹")
            buildJsonObject { put("message", localFolders.add(folder)) }
        }
        route("/library/scan-local") { ex, _ ->
            if (ex.requestMethod != "POST") return@route error("请通过安装的 Muses 扫描目录")
            buildJsonObject { put("message", localFolders.rescan()) }
        }
        route("/sources/list") { _, _ ->
            val sources = localFolders.sources()
            buildJsonObject {
                putJsonArray("sources") {
                    sources.forEach { source ->
                        add(buildJsonObject {
                            put("id", source.id)
                            put("name", source.name)
                            put("type", source.type.name)
                            if (source.type == SourceType.LOCAL) put("path", source.path)
                        })
                    }
                }
            }
        }
        route("/sources/rename-local") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从音源页修改名称")
            val id = body.stringOrNull("id") ?: return@route error("缺少音源")
            val name = body.stringOrNull("name") ?: return@route error("缺少音源名称")
            buildJsonObject { put("message", localFolders.rename(id, name)) }
        }
        route("/sources/scan-local") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从音源页扫描目录")
            val id = body.stringOrNull("id") ?: return@route error("缺少音源")
            buildJsonObject { put("message", localFolders.rescanOne(id)) }
        }
        route("/library/playback-source") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            engine.playbackSource(songId)
        }
        route("/player/state") { _, _ -> player("state") }
        route("/library/playback-item") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            engine.playbackItem(songId)
        }
        route("/library/playback-queue") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            engine.playbackQueue(songId, body.stringOrNull("albumId"), body.stringOrNull("artistId"))
        }
        route("/player/fallback-play") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            player("fallbackPlay", buildJsonObject {
                put("id", songId)
                put("paused", body["paused"]?.jsonPrimitive?.booleanOrNull ?: false)
            })
        }
        route("/player/fallback-stop") { _, _ -> player("fallbackStop") }
        route("/player/play") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            player("play", engine.playbackQueue(songId, body.stringOrNull("albumId"), body.stringOrNull("artistId")))
        }
        route("/player/toggle") { _, _ -> player("toggle") }
        queueAction("/player/queue-play", "playAt")
        queueAction("/player/queue-remove", "removeAt")
        route("/player/queue-clear") { _, body ->
            val expected = body["expected"] as? JsonArray ?: return@route error("缺少队列快照")
            if (expected.any { it !is JsonPrimitive || !it.isString }) return@route error("无效的队列快照")
            player("clearQueue", buildJsonObject { put("expected", expected) })
        }
        route("/player/shuffle") { _, body ->
            val enabled = body["enabled"]?.jsonPrimitive?.booleanOrNull ?: return@route error("无效的随机播放状态")
            player("shuffle", buildJsonObject { put("enabled", enabled) })
        }
        route("/player/repeat") { _, body ->
            val mode = body.stringOrNull("mode") ?: return@route error("缺少循环模式")
            if (mode != "all" && mode != "one") return@route error("无效的循环模式")
            player("repeat", buildJsonObject { put("mode", mode) })
        }
        route("/player/next") { _, _ -> player("next") }
        route("/player/previous") { _, _ -> player("previous") }
        route("/player/seek") { _, body ->
            val position = body["positionMs"]?.jsonPrimitive?.longOrNull ?: return@route error("缺少播放位置")
            player("seek", buildJsonObject {
                put("milliseconds", position.coerceAtLeast(0))
                body.stringOrNull("songId")?.let { put("id", it) }
            })
        }
        route("/player/volume") { _, body ->
            val value = body.stringOrNull("value")?.toIntOrNull() ?: return@route error("缺少音量")
            player("volume", buildJsonObject { put("value", value.coerceIn(0, 100)) })
        }
        route("/lyrics") { ex, _ -> engine.lyrics(ex.queryParams["songId"].orEmpty()) }

        // 封面：直接吐封面文件字节，界面按 URL 取（NSH 图片组件支持 http 源）
        server.createContext("/cover") { ex ->
            // 图片组件带不了请求头，token 也可以走查询参数
            if (!authorized(ex) && ex.queryParams["token"] != token) {
                return@createContext reply(ex, 401, "unauthorized")
            }
            val bytes = runBlocking { engine.cover(ex.queryParams["songId"].orEmpty()) }
            if (bytes == null) {
                reply(ex, 404, "no cover")
            } else {
                ex.responseHeaders.add("Content-Type", "image/jpeg")
                ex.responseHeaders.add("Cache-Control", "max-age=86400")
                ex.sendResponseHeaders(200, bytes.size.toLong())
                ex.responseBody.use { it.write(bytes) }
            }
        }

        // SSE：状态变了才推一整帧，没变就发心跳保活
        server.createContext("/player/events") { ex ->
            if (!authorized(ex)) return@createContext reply(ex, 401, "unauthorized")
            ex.responseHeaders.add("Content-Type", "text/event-stream; charset=utf-8")
            ex.responseHeaders.add("Cache-Control", "no-cache")
            ex.sendResponseHeaders(200, 0)
            ex.responseBody.use { out ->
                var last = ""
                while (true) {
                    val frame = runBlocking { player("state") }.toString()
                    val payload = if (frame == last) ": keep-alive\n\n" else "data: $frame\n\n"
                    out.write(payload.toByteArray())
                    out.flush()
                    last = frame
                    Thread.sleep(500)
                }
            }
        }

        server.start()
    }

    fun stop() {
        server.stop(0)
        if (playback.isInitialized()) playback.value.close()
        engine.close()
        executor.shutdownNow()
    }

    private suspend fun player(action: String, fields: JsonObject = emptyJson()): JsonObject =
        engine.state(playback.value.request(action, fields))

    private fun queueAction(path: String, action: String) = route(path) { _, body ->
        val songId = body.stringOrNull("songId") ?: return@route error("缺少曲目")
        val index = body["index"]?.jsonPrimitive?.intOrNull?.takeIf { it >= 0 } ?: return@route error("无效的队列位置")
        player(action, buildJsonObject {
            put("id", songId)
            put("index", index)
        })
    }

    private fun route(path: String, handler: suspend (HttpExchange, JsonObject) -> JsonObject) {
        server.createContext(path) { ex ->
            if (!authorized(ex)) return@createContext reply(ex, 401, "unauthorized")
            val body = ex.requestBody.use { it.readBytes() }
            val json = if (body.isEmpty()) {
                emptyJson()
            } else {
                Json.parseToJsonElement(body.decodeToString()).jsonObject
            }
            val result = try {
                runBlocking { handler(ex, json) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error(e.message ?: "请求处理失败")
            }
            reply(ex, if (result.containsKey("error")) 400 else 200, result.toString())
        }
    }

    private fun emptyJson(): JsonObject = buildJsonObject { }

    private fun error(message: String): JsonObject = buildJsonObject { put("error", message) }

    private fun JsonObject.stringOrNull(key: String): String? {
        val element: JsonElement = this[key] ?: return null
        return element.jsonPrimitive.content
    }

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
