package com.muses.player.core.webdav

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.model.SourceType
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking

/**
 * WebDAV 播放认证注册表：内存持有「baseUrl → Basic 凭据」映射，
 * 供 OkHttp 认证 interceptor 为播放流播请求注入 Authorization header。
 *
 * - [refresh] 全量加载音源列表并逐源解密密码；密码加载失败（未存储/解密异常）的源跳过；
 * - 密码仅在内存中短生命周期存在，不落日志/持久化（沿用项目安全惯例）；
 * - 匹配规则：请求 URL 以某注册源 baseUrl 为前缀（'/' 边界对齐），取最长匹配。
 */
class WebDavAuthRegistry constructor(
    private val sourceRepository: SourceRepository,
    private val credentialsRepository: CredentialsRepository,
) {

    // 只有凭据保管和播放认证缓存留在宿主。Go 持有曲库写锁时不能再从 Room 读取。
    private val changes = Mutex()
    private class Pending(val id: String, val token: String, val old: String?, val existing: Boolean) {
        var applied = false
    }
    private var pending: Pending? = null

    suspend fun savedPassword(id: String, url: String, username: String): String = changes.withLock {
        val source = sourceRepository.getSource(id)
        require(source?.type == SourceType.WEBDAV && source.url == url && source.username == username) {
            "服务器或用户名已更改，请重新输入密码"
        }
        requireNotNull(credentialsRepository.getPassword(id)) { "请重新输入 WebDAV 密码" }
    }

    suspend fun credential(action: String, id: String, token: String, password: String) = changes.withLock {
        require(id.isNotBlank() && token.isNotBlank())
        if (action == "prepare") {
            val source = sourceRepository.getSource(id)
            val old = credentialsRepository.getPassword(id)
            require(workflow<Boolean>("dav") {
                put("cmd", "authorize")
                put("operation", action)
                put("id", id)
                put("type", source?.type?.name)
                put("hasOld", old != null)
            })
            pending = Pending(id, token, old, source != null)
            return@withLock
        }
        val previous = pending
        require(previous != null && workflow<Boolean>("dav") {
            put("cmd", "authorize")
            put("operation", action)
            put("valid", previous.token == token && previous.id == id)
            put("existing", previous.existing)
            put("password", password.isNotEmpty())
        }) { "音源更新已失效" }
        withContext(NonCancellable) {
            when (action) {
                "save", "clear" -> {
                    previous.applied = true
                    if (action == "save") credentialsRepository.savePassword(id, password)
                    else credentialsRepository.clearPassword(id)
                }
                "commit", "rollback" -> {
                    if (action == "rollback" && previous.applied) {
                        if (previous.old == null) credentialsRepository.clearPassword(id)
                        else credentialsRepository.savePassword(id, previous.old)
                    }
                    pending = null
                    invalidate()
                }
                else -> error("未知凭据操作")
            }
        }
    }

    /** 单条注册项（baseUrl 已归一化） */
    private data class RegisteredSource(
        val baseUrl: String,
        val username: String?,
        val password: String,
    )

    @Volatile
    private var registered: List<RegisteredSource> = emptyList()

    /** 首次查询前懒加载标记；refresh 成功后置 true */
    @Volatile
    private var loaded: Boolean = false

    /**
     * 全量重新加载：Web 端音源增删改后由调用方触发，保持内存表与库一致。
     */
    suspend fun refresh() {
        val sources = sourceRepository.observeSources().first()
            .filter { it.type == SourceType.WEBDAV && !it.url.isNullOrBlank() }
        registered = sources.mapNotNull { source ->
            // 密码缺失/解密失败的源跳过：无凭据的请求只会换来 401，交给播放失败文案兜底
            val password = runCatching { credentialsRepository.getPassword(source.id) }
                .getOrNull() ?: return@mapNotNull null
            RegisteredSource(
                baseUrl = requireNotNull(source.url),
                username = source.username,
                password = password,
            )
        }
        loaded = true
    }

    internal fun invalidate() {
        registered = emptyList()
        loaded = false
    }

    /**
     * 返回该 URL 应携带的 Authorization header 值；无匹配注册源返回 null。
     *
     * 未加载时阻塞式全量加载一次：本方法只在 OkHttp interceptor（IO 线程）执行，
     * 不在主线程调用；权衡为避免引入异步预热链路，代价是首个请求多一次同步读库。
     */
    fun authorizationHeader(url: String): String? {
        if (!loaded) {
            runBlocking { refresh() }
        }
        val snapshot = registered
        val index = workflow<Int?>("dav") {
            put("cmd", "account")
            put("url", url)
            put("servers", payload(snapshot.map { it.baseUrl }))
        } ?: return null
        val match = snapshot[index]
        return KtorWebDavClient.basicHeader(match.username.orEmpty(), match.password)
    }

    companion object {
        internal fun normalizeBaseUrl(url: String): String = workflow("dav") {
            put("cmd", "base")
            put("url", url)
        }
    }
}
