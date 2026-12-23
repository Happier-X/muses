package com.muses.player.core.webdav

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.encodeWebDavSourcePaths
import com.muses.player.core.model.buildWebDavUrl
import com.muses.player.core.model.normalizeWebDavPath
import java.net.URI
import java.util.UUID
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

class WebDavSourceManager(
    private val sources: SourceRepository,
    private val credentials: CredentialsRepository,
    private val client: WebDavClient,
    private val registry: WebDavAuthRegistry,
) {
    private val writes = Mutex()
    data class Connection(val id: String, val url: String, val username: String, val password: String) {
        override fun toString(): String = "WebDAV 连接"
    }

    suspend fun save(connection: Connection, name: String, paths: List<String>): JsonObject = writes.withLock {
        val previous = connection.id.takeIf { it.isNotBlank() }?.let { source(it) }
        val base = validateUrl(connection.url).toString()
        val login = username(connection)
        val roots = paths.map(::checkedPath).distinct()
        require(roots.isNotEmpty()) { "请至少选择一个音乐目录" }
        val title = name.trim()
        require(title.length in 1..80) { "音源名称应为 1 至 80 个字符" }
        val secret = password(connection)
        val session = client.newSession().apply { authenticate(login, secret) }
        for (root in roots) session.list(buildWebDavUrl(base, root))
        val now = System.currentTimeMillis()
        val id = previous?.id ?: UUID.randomUUID().toString()
        val updated = Source(id, title, SourceType.WEBDAV, base, encodeWebDavSourcePaths(roots), login,
            previous?.createdAt ?: now, now)
        withContext(NonCancellable) {
            val replaceSecret = previous == null || connection.password.isNotEmpty()
            val oldSecret = if (previous != null && replaceSecret) credentials.getPassword(id) else null
            if (replaceSecret) credentials.savePassword(id, secret)
            try {
                sources.upsert(updated)
            } catch (failure: Exception) {
                if (replaceSecret) {
                    try {
                        if (oldSecret == null) credentials.clearPassword(id) else credentials.savePassword(id, oldSecret)
                    } catch (rollback: Exception) {
                        failure.addSuppressed(rollback)
                    }
                }
                throw failure
            }
            registry.refresh()
        }
        buildJsonObject {
            put("id", id)
            put("message", "已保存 WebDAV 音源")
        }
    }

    /** 仅在原服务器和账号上使用已保存的密码，凭据不经过客户端桥接。 */
    suspend fun listSaved(connection: Connection, directory: String): JsonObject = writes.withLock {
        val stored = source(connection.id)
        val base = validateUrl(stored.url.orEmpty())
        val login = username(connection)
        require(base == validateUrl(connection.url) && login == stored.username) {
            "服务器或用户名已更改，请重新输入密码"
        }
        val secret = credentials.getPassword(stored.id)?.takeIf { it.isNotEmpty() }
            ?: error("WebDAV 密码不存在，请重新添加该音源。")
        val session = client.newSession().apply { authenticate(login, secret) }
        val items = session.list(buildWebDavUrl(base.toString(), checkedPath(directory)))
        buildJsonObject {
            putJsonArray("items") {
                for (item in items) add(buildJsonObject {
                    put("href", item.rawHref ?: item.url)
                    put("legacyUrl", item.url)
                    put("isDirectory", item.isDirectory)
                })
            }
        }
    }

    suspend fun remove(id: String, removeLibraryEntries: suspend () -> Set<String>): Set<String> = writes.withLock {
        source(id)
        withContext(NonCancellable) {
            val password = credentials.getPassword(id)
            credentials.clearPassword(id)
            val removed = try {
                removeLibraryEntries()
            } catch (failure: Exception) {
                if (password != null) {
                    try {
                        credentials.savePassword(id, password)
                    } catch (rollback: Exception) {
                        failure.addSuppressed(rollback)
                    }
                }
                throw failure
            }
            runCatching { registry.refresh() }.onFailure { registry.invalidate() }
            removed
        }
    }

    private suspend fun source(id: String): Source =
        requireNotNull(sources.getSource(id)?.takeIf { it.type == SourceType.WEBDAV }) { "找不到 WebDAV 音源" }

    private fun username(connection: Connection): String = connection.username.trim().also {
        require(it.isNotEmpty() && ':' !in it) { "请输入有效的 WebDAV 用户名" }
    }

    private suspend fun password(connection: Connection): String {
        if (connection.password.isNotEmpty()) return connection.password
        require(connection.id.isNotBlank()) { "请输入 WebDAV 密码" }
        val old = source(connection.id)
        require(validateUrl(connection.url) == validateUrl(old.url.orEmpty()) && username(connection) == old.username) {
            "服务器或用户名已更改，请重新输入密码"
        }
        return credentials.getPassword(old.id)?.takeIf { it.isNotEmpty() } ?: error("请输入 WebDAV 密码")
    }

    private fun checkedPath(value: String): String = normalizeWebDavPath(value).also { path ->
        require(path.split('/').none { it == "." || it == ".." }) { "目录路径无效" }
    }

    private fun validateUrl(raw: String): URI {
        val url = runCatching { URI(raw.trim().trimEnd('/')) }.getOrNull()
        require(url != null && url.host != null && url.scheme in listOf("http", "https") &&
            url.rawUserInfo == null && url.rawQuery == null && url.rawFragment == null
        ) { "请输入有效的 WebDAV 服务器地址" }
        return url
    }

}
