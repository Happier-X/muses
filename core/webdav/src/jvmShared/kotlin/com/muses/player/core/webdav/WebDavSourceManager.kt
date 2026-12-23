package com.muses.player.core.webdav

import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.data.repository.SourceRepository
import com.muses.player.core.media.scanner.WebDavLibraryScanner
import com.muses.player.core.media.scanner.ScanProgress
import com.muses.player.core.model.Source
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.decodeWebDavSourcePaths
import com.muses.player.core.model.encodeWebDavSourcePaths
import java.net.URI
import java.util.UUID
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

class WebDavSourceManager(
    private val sources: SourceRepository,
    private val credentials: CredentialsRepository,
    private val client: WebDavClient,
    private val registry: WebDavAuthRegistry,
    private val scanner: WebDavLibraryScanner,
    private val songs: SongRepository,
) {
    private val writes = Mutex()
    @Volatile private var activeScanId: String? = null

    fun progress(id: String): ScanProgress =
        if (activeScanId == id) scanner.scanProgress.value.takeUnless { it.finished } ?: ScanProgress()
        else ScanProgress()

    data class Connection(val id: String, val url: String, val username: String, val password: String) {
        override fun toString(): String = "WebDAV 连接"
    }

    suspend fun save(connection: Connection, name: String, paths: List<String>): JsonObject = writes.withLock {
        val previous = connection.id.takeIf { it.isNotBlank() }?.let { source(it) }
        val base = validateUrl(connection.url).toString()
        val login = username(connection)
        val roots = paths.map(::checkedPath).distinct()
        require(roots.isNotEmpty()) { "请至少选择一个音乐目录" }
        val title = name.trim().ifBlank { getWebDavDisplayName(roots.first()).takeUnless { it == "/" } ?: "WebDAV" }
        require(title.length <= 80) { "音源名称最多 80 个字符" }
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

    suspend fun scan(id: String): JsonObject = writes.withLock {
        val source = source(id)
        activeScanId = id
        val result = try {
            songs.replaceSourceSongs(id, scanner.scan(source))
        } finally {
            activeScanId = null
        }
        val text = when {
            result.skipped -> "${source.name} · 扫描结果异常，已保留原有歌曲"
            result.scanned == 0 -> "${source.name} · 未发现支持的音频文件"
            else -> "${source.name} · 找到 ${result.scanned} 首，新增 ${result.added} 首"
        }
        buildJsonObject {
            put("message", text)
            put("scanned", result.scanned)
            put("added", result.added)
            put("missing", result.missing)
            put("skipped", result.skipped)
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
