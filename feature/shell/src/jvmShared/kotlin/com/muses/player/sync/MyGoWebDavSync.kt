package com.muses.player.sync

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/** MyGo 复用旧版同步存储与传输，任务生命周期独立于设置页。 */
class MyGoWebDavSync(private val manager: WebDavSyncManager) {
    private val dispatcher = Dispatchers.IO.limitedParallelism(1)
    private val scope = CoroutineScope(SupervisorJob() + dispatcher)
    private val actions = Mutex()
    private var running: Job? = null

    suspend fun request(body: JsonObject = buildJsonObject {}): JsonObject = actions.withLock {
        val action = body.text("action")
        if (action.isNotEmpty()) {
            check(running?.isActive != true && !manager.busy.value) { "请等待当前同步操作完成" }
            when (action) {
                "select" -> {
                    val content = SyncContent.entries.firstOrNull { it.name.equals(body.text("content"), true) }
                        ?: error("未知的同步内容")
                    val enabled = requireNotNull(body["enabled"]?.jsonPrimitive?.booleanOrNull) { "无效的同步选项" }
                    manager.setContentEnabled(content, enabled)
                }
                "test", "sync" -> {
                    if (action == "sync") check(manager.selection.first().anyEnabled) { "请先选择要同步的内容" }
                    try {
                        manager.save(WebDavSyncConfig(body.text("url").trim(), body.text("username").trim(), body.text("directory").trim()),
                            body.text("password"))
                    } catch (e: CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        error("无法保存同步配置，请检查地址、账号、密码和目录")
                    }
                    val job = scope.launch(start = CoroutineStart.LAZY) {
                        if (action == "sync") manager.synchronize() else manager.testConnection()
                    }
                    running = job
                    job.start()
                }
                else -> error("未知的同步操作")
            }
        }
        val busy = running?.isActive == true || manager.busy.value
        val status = if (busy && !manager.busy.value) "正在准备…" else manager.status.value
        val config = manager.config.first()
        val selection = manager.selection.first()
        val lastSync = manager.lastSync.first()
        buildJsonObject {
            put("busy", busy)
            put("status", status)
            put("lastSync", lastSync)
            putJsonObject("config") {
                put("url", config.url)
                put("username", config.username)
                put("directory", config.directory)
            }
            putJsonObject("selection") {
                put("preferences", selection.preferences)
                put("sources", selection.sources)
                put("history", selection.history)
                put("stats", selection.stats)
            }
        }
    }

    private fun JsonObject.text(key: String) = this[key]?.jsonPrimitive?.contentOrNull.orEmpty()
}
