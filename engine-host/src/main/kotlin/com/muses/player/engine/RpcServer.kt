package com.muses.player.engine

import com.muses.player.core.ai.OnlineRecommendationSession
import com.muses.player.core.appupdate.installMyGoUpdate
import com.muses.player.core.appupdate.launchMyGoWindowsInstaller
import com.muses.player.core.appupdate.myGoAppUpdate
import com.muses.player.core.appupdate.myGoAutomaticInstaller
import com.muses.player.core.appupdate.myGoAutoUpdatePreference
import com.muses.player.core.appupdate.myGoUpdateDownload
import com.muses.player.core.appupdate.windowsUpdateDir
import com.muses.player.core.data.log.ErrorLogStore
import com.muses.player.core.data.log.dumpWithVersion
import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.data.repository.removeLibrarySource
import com.muses.player.core.media.scanner.toJson
import com.muses.player.core.media.scanner.scanLibrarySources
import com.muses.player.core.lxsdk.store.LxSourceManager
import com.muses.player.core.model.SourceType
import com.muses.player.core.webdav.WebDavSourceManager
import com.muses.player.desktop.di.DesktopContainer
import com.muses.player.feature.scrape.MyGoScrape
import com.muses.player.feature.scrape.MyGoSingleReview
import com.muses.player.sync.MyGoWebDavSync
import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.util.concurrent.Executors
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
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
    private val recommendations: OnlineRecommendationSession,
    private val webDav: WebDavSourceManager,
    private val online: LxSourceManager,
    private val settings: SettingsRepository,
    private val errorLog: ErrorLogStore,
    private val scrape: () -> MyGoScrape,
    private val singleReview: () -> MyGoSingleReview,
    private val sync: () -> MyGoWebDavSync,
) {

    /** 开发模式（MUSES_ENGINE_DEV=1）：固定端口、免鉴权，供本机开发调试 */
    private val devMode = System.getenv("MUSES_ENGINE_DEV") == "1"

    val token: String = if (devMode) "" else java.util.UUID.randomUUID().toString()

    private val server: HttpServer =
        HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), if (devMode) 47821 else 0), 0)

    val port: Int get() = server.address.port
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
        route("/library/scan-all") { ex, _ ->
            if (ex.requestMethod != "POST") return@route error("请从曲库扫描音源")
            val message = scanLibrarySources(localFolders.sources(), localFolders::rescanOne) { id ->
                webDav.scan(id).stringOrNull("message").orEmpty()
            }
            buildJsonObject { put("message", message) }
        }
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
        for (endpoint in listOf("/sources/edit-local", "/sources/rename-local")) {
            route(endpoint) { ex, body ->
                if (ex.requestMethod != "POST") return@route error("请从音源页编辑")
                val id = body.stringOrNull("id") ?: return@route error("缺少音源")
                val name = body.stringOrNull("name") ?: return@route error("缺少音源名称")
                val path = body.stringOrNull("path").takeIf { endpoint == "/sources/edit-local" }
                buildJsonObject { put("message", localFolders.edit(id, name, path)) }
            }
        }
        route("/sources/remove") { ex, body ->
            if (ex.requestMethod != "POST" || ex.requestHeaders.getFirst("Content-Type") != "application/json") {
                return@route error("请从音源页移除音源")
            }
            val id = body.stringOrNull("id") ?: return@route error("缺少音源")
            val ids = when (body.stringOrNull("type")) {
                "LOCAL" -> localFolders.remove(id)
                "WEBDAV" -> webDav.remove(id) { DesktopContainer.database().removeLibrarySource(id, SourceType.WEBDAV) }
                else -> return@route error("请选择本地或 WebDAV 音源")
            }
            val cleaned = engine.removeSourceHistory(ids)
            buildJsonObject {
                putJsonArray("songIds") { ids.forEach { add(JsonPrimitive(it)) } }
                put("message", if (cleaned) "已移除音源" else "已移除音源，部分历史记录未能清理")
            }
        }
        route("/sources/scan-local") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从音源页扫描目录")
            val id = body.stringOrNull("id") ?: return@route error("缺少音源")
            val (message, result) = localFolders.scanOne(id)
            scrape().enqueueUntaggedAfterScan(settings, DesktopContainer.database().songDao())
            buildJsonObject {
                put("message", message)
                put("scanned", result.scanned)
                put("added", result.added)
                put("missing", result.missing)
                put("skipped", result.skipped)
            }
        }
        route("/sources/scan-progress") { _, body ->
            val id = body.stringOrNull("id") ?: return@route error("缺少音源")
            when (body.stringOrNull("type")) {
                "LOCAL" -> localFolders.progress(id).toJson()
                "WEBDAV" -> webDav.progress(id).toJson()
                else -> error("无效的音源类型")
            }
        }
        route("/library/playback-source") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            engine.playbackSource(songId)
        }
        route("/library/playback-failure") { _, body ->
            engine.playbackFailure(body.stringOrNull("songId").orEmpty())
        }
        route("/library/playback-tags") { ex, body ->
            require(ex.requestMethod == "POST") { "无效的标签扫描请求" }
            engine.refreshPlaybackTags(body.stringOrNull("songId").orEmpty())
        }
        route("/settings/error-log") { _, _ ->
            val text = errorLog.dumpWithVersion(EngineHost.version)
            buildJsonObject { put("text", text.orEmpty()) }
        }
        route("/settings/app-update") { ex, body ->
            if (ex.requestMethod == "POST") body["autoUpdate"]?.jsonPrimitive?.booleanOrNull?.let {
                return@route myGoAutoUpdatePreference(settings, it)
            }
            if (ex.requestMethod == "POST") body.stringOrNull("action")?.let { action ->
                val tag = body.stringOrNull("tag").orEmpty()
                val directory = windowsUpdateDir()
                if (action == "exit-installer") {
                    return@route if (devMode) emptyJson() else myGoAutomaticInstaller(settings, directory)
                }
                if (action == "install") {
                    check(!devMode) { "请使用正式客户端安装更新" }
                    return@route installMyGoUpdate(tag, directory) { launchMyGoWindowsInstaller(it) }
                }
                return@route myGoUpdateDownload(action, tag, directory)
            }
            val check = ex.requestMethod == "POST" && body["check"]?.jsonPrimitive?.booleanOrNull == true
            val startup = body["startup"]?.jsonPrimitive?.booleanOrNull == true
            myGoAppUpdate(EngineHost.version, check, settings, startup, windowsUpdateDir(), !devMode) { tag -> "Muses-$tag-setup.exe" }
        }
        route("/settings/playback") { ex, body ->
            if (ex.requestMethod == "POST") {
                val key = body.stringOrNull("key") ?: return@route error("缺少播放设置项")
                engine.playbackPreferences.update(key, body["value"] as? JsonPrimitive, android = false)
            } else engine.playbackPreferences.snapshot(android = false)
        }
        route("/sources/webdav-settings") { _, body ->
            webDav.settings(body.stringOrNull("id").orEmpty())
        }
        route("/sources/webdav-browse") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从音源页浏览目录")
            webDav.browse(body.webDavConnection(), body.stringOrNull("path").orEmpty())
        }
        route("/sources/webdav-save") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从音源页保存配置")
            val paths = body["paths"]?.jsonArray.orEmpty().map { it.jsonPrimitive.content }
            webDav.save(body.webDavConnection(), body.stringOrNull("name").orEmpty(), paths)
        }
        route("/sources/webdav-scan") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从音源页开始扫描")
            val result = webDav.scan(body.stringOrNull("id").orEmpty())
            scrape().enqueueUntaggedAfterScan(settings, DesktopContainer.database().songDao())
            result
        }
        route("/sources/lx-list") { _, _ -> online.list() }
        route("/sources/lx-edit-details") { _, body -> online.editDetails(body.stringOrNull("id").orEmpty()) }
        route("/sources/lx-qualities") { _, _ -> online.qualities() }
        route("/sources/lx-validate") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页校验脚本")
            online.validate(body.stringOrNull("script").orEmpty())
        }
        route("/sources/lx-validate-url") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页下载脚本")
            online.validateUrl(body.stringOrNull("url").orEmpty(), body.stringOrNull("id"))
        }
        route("/sources/lx-check-update") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页检查更新")
            online.validateUpdate(body.stringOrNull("id").orEmpty())
        }
        route("/sources/lx-rename") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页编辑名称")
            online.rename(body.stringOrNull("id").orEmpty(), body.stringOrNull("name").orEmpty())
        }
        route("/sources/lx-delete") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页删除脚本")
            val id = body.stringOrNull("id").orEmpty()
            val cleanup = body["cleanup"]?.jsonPrimitive?.booleanOrNull == true
            val result = online.delete(id)
            if (!cleanup) return@route result
            val ids = engine.removeSourceSongs(id)
            val cleaned = ids.isEmpty() || engine.removeSourceHistory(ids)
            buildJsonObject {
                putJsonArray("songIds") { ids.forEach { add(JsonPrimitive(it)) } }
                put("message", if (cleaned) "删除成功" else "删除成功，部分播放记录未能清理")
            }
        }
        route("/sources/lx-import") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页导入脚本")
            online.confirmImport(body.stringOrNull("token").orEmpty(), body.stringOrNull("name").orEmpty())
        }
        route("/sources/lx-enabled") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从在线音源页修改启用状态")
            val enabled = body["enabled"]?.jsonPrimitive?.booleanOrNull ?: return@route error("无效的开关状态")
            online.setEnabled(body.stringOrNull("id").orEmpty(), enabled)
        }
        route("/sources/lx-builtins") { ex, body ->
            if (ex.requestMethod == "GET") return@route online.builtinSettings()
            require(ex.requestMethod == "POST") { "请从设置页修改内置音源" }
            val enabled = body["enabled"]?.jsonPrimitive?.booleanOrNull ?: return@route error("无效的开关状态")
            online.setBuiltins(enabled)
        }
        route("/library/queue-track") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少曲目编号")
            engine.queueTrack(songId)
        }
        route("/player/session") { ex, body ->
            if (ex.requestMethod == "GET") return@route engine.restorePlayback()
            require(ex.requestMethod == "POST") { "无效的播放会话请求" }
            engine.savePlayback(
                body["original"]?.jsonArray.orEmpty().map { it.jsonPrimitive.content },
                body["queue"]?.jsonArray.orEmpty().map { it.jsonPrimitive.content },
                body.stringOrNull("songId").orEmpty(),
                body["positionMs"]?.jsonPrimitive?.longOrNull ?: 0,
                body["shuffleEnabled"]?.jsonPrimitive?.booleanOrNull ?: false,
                body.stringOrNull("repeatMode").orEmpty(),
            )
            emptyJson()
        }
        route("/library/queue-tracks") { _, body ->
            engine.queueTracks(body["songIds"]?.jsonArray.orEmpty().map { it.jsonPrimitive.content })
        }
        route("/library/playback-queue") { _, body ->
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            engine.playbackQueue(
                songId, body.stringOrNull("albumId"), body.stringOrNull("artistId"),
                body.stringOrNull("scope"), body.stringOrNull("pageId"),
                body["songIds"]?.jsonArray?.map { it.jsonPrimitive.content },
            )
        }
        route("/explore/platforms") { _, _ -> engine.search.platforms() }
        route("/explore/charts") { _, body ->
            engine.charts.catalog(body["refresh"]?.jsonPrimitive?.booleanOrNull ?: false)
        }
        route("/explore/playlists") { _, body ->
            engine.playlists.recommended(body["refresh"]?.jsonPrimitive?.booleanOrNull ?: false)
        }
        route("/explore/recommendations-preview") { _, _ -> recommendations.preview(engine.favoriteSnapshot()) }
        route("/explore/recommendations") { _, _ -> recommendations.list() }
        route("/explore/recommendations-refill") { ex, _ ->
            if (ex.requestMethod != "POST") return@route error("请从猜你喜欢补充推荐")
            recommendations.refill()
        }
        route("/explore/recommendations-dismiss") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从猜你喜欢提交反馈")
            recommendations.dismiss(body.stringOrNull("songId") ?: return@route error("缺少曲目"))
        }
        route("/explore/recommendations-editor") { _, _ ->
            if (token.isEmpty()) recommendations.configuration() else recommendations.configuration(includeKey = true)
        }
        route("/explore/recommendations-settings") { ex, body ->
            if (ex.requestMethod != "POST") recommendations.configuration()
            else recommendations.saveConfiguration(
                body.stringOrNull("baseUrl").orEmpty(), body.stringOrNull("model").orEmpty(),
                body.stringOrNull("apiKey").orEmpty(), body.stringOrNull("serviceName"),
                body["testConnection"]?.jsonPrimitive?.booleanOrNull ?: false,
            )
        }
        route("/explore/recommendations-models") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请从推荐设置获取模型列表")
            recommendations.models(body.stringOrNull("baseUrl").orEmpty(), body.stringOrNull("apiKey").orEmpty())
        }
        route("/explore/chart-songs") { _, body ->
            val chartId = body.stringOrNull("chartId") ?: return@route error("缺少榜单编号")
            engine.charts.songs(chartId, body["refresh"]?.jsonPrimitive?.booleanOrNull ?: false)
        }
        route("/explore/search-groups") { _, body ->
            engine.search.searchGroups(body.stringOrNull("keyword").orEmpty())
        }
        route("/explore/search-favorites") { _, body ->
            engine.searchFavorites(body["pageIds"]?.jsonArray.orEmpty().map { it.jsonPrimitive.content })
        }
        route("/explore/search") { _, body ->
            engine.search.search(
                body.stringOrNull("keyword").orEmpty(), body.stringOrNull("platform").orEmpty(),
                body["page"]?.jsonPrimitive?.intOrNull ?: 1,
                body.stringOrNull("appendTo"),
            )
        }
        route("/explore/search-library") { _, body ->
            engine.searchLibrary(body.stringOrNull("keyword").orEmpty())
        }
        route("/explore/search-lyrics") { _, body ->
            engine.searchLibraryLyrics(body.stringOrNull("keyword").orEmpty())
        }
        route("/library/history") { _, body -> engine.historyEntries(body.stringOrNull("after")) }
        route("/library/statistics") { _, body -> engine.statistics(body.stringOrNull("after")) }
        route("/settings/webdav-sync") { ex, body ->
            if (ex.requestMethod == "POST") sync().request(body) else sync().request()
        }
        route("/library/scrape") { ex, body ->
            if (ex.requestMethod == "POST") {
                scrape().request(body)
            } else scrape().request()
        }
        route("/library/scrape-review") { ex, body ->
            require(ex.requestMethod == "POST") { "缺少审核曲目" }
            singleReview().request(body)
        }
        route("/library/downloads") { ex, body ->
            if (ex.requestMethod == "POST") {
                engine.downloadQueue.act(
                    requireNotNull(body.stringOrNull("action")), body.stringOrNull("id"), body.stringOrNull("value").orEmpty(),
                )
            } else engine.downloadQueue.snapshot()
        }
        route("/library/download-enqueue") { ex, body ->
            require(ex.requestMethod == "POST") { "请在曲目上添加下载" }
            engine.enqueueDownload(requireNotNull(body.stringOrNull("songId")) { "缺少曲目编号" })
        }
        route("/settings/downloads") { ex, body ->
            if (ex.requestMethod == "POST") {
                engine.downloadQueue.preferences(requireNotNull(body.stringOrNull("action")), body.stringOrNull("value").orEmpty())
            } else engine.downloadQueue.preferences()
        }
        route("/library/listen-time") { ex, body ->
            require(ex.requestMethod == "POST") { "请通过播放器记录听歌时长" }
            val listenMs = requireNotNull(body["listenMs"]?.jsonPrimitive?.longOrNull) { "无效的听歌时长" }
            engine.addListenTime(listenMs)
        }
        route("/library/favorites") { _, _ -> engine.favoritesList() }
        route("/library/favorite") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请通过播放器操作喜欢标记")
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            val liked = if ("liked" in body) {
                body["liked"]?.jsonPrimitive?.booleanOrNull ?: return@route error("无效的喜欢标记")
            } else null
            engine.favorite(songId, liked)
        }
        route("/library/history-record") { ex, body ->
            if (ex.requestMethod != "POST") return@route error("请通过播放器记录历史")
            val songId = body.stringOrNull("songId") ?: return@route error("缺少 songId")
            engine.recordHistory(songId)
        }
        route("/lyrics") { ex, _ -> engine.lyrics(ex.queryParams["songId"].orEmpty()) }

        // 封面：直接吐封面文件字节，界面按 URL 取
        server.createContext("/cover") { ex ->
            // 图片组件带不了请求头，token 也可以走查询参数
            if (!authorized(ex) && ex.queryParams["token"] != token) {
                return@createContext reply(ex, 401, "unauthorized")
            }
            val id = ex.queryParams["songId"].orEmpty()
            val bytes = runBlocking { engine.cover(id, recommendations.artwork(id)) }
            if (bytes == null) {
                reply(ex, 404, "no cover")
            } else {
                ex.responseHeaders.add("Content-Type", "image/jpeg")
                ex.responseHeaders.add("Cache-Control", "max-age=86400")
                ex.sendResponseHeaders(200, bytes.size.toLong())
                ex.responseBody.use { it.write(bytes) }
            }
        }

        server.start()
    }

    fun stop() {
        server.stop(0)
        engine.close()
        executor.shutdownNow()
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

    private fun JsonObject.webDavConnection() = WebDavSourceManager.Connection(
        stringOrNull("id").orEmpty(), stringOrNull("url").orEmpty(),
        stringOrNull("username").orEmpty(), stringOrNull("password").orEmpty(),
    )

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
