package com.muses.player.core.lxsdk
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*
import com.dokar.quickjs.QuickJs
import com.dokar.quickjs.evaluate
import com.muses.player.core.lxsdk.crypto.LxCrypto
import com.muses.player.core.lxsdk.http.LxHttpClient
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.serialization.json.Json
import kotlin.math.abs

/**
 * 洛雪自定义音源脚本引擎。
 *
 * 一个实例 = 一份脚本 = 一个长生命周期 QuickJS runtime（spike 结论：DSL 形式每次新建
 * runtime 会丢 handler，必须持有实例并跨请求复用）。
 *
 * 生命周期：
 * ```
 * val engine = LxScriptEngine(scriptSource)
 * val descriptor = engine.load()      // 加载 + inited，拿到源声明
 * val url = engine.getMusicUrl("kw", LxQuality.Q_320K, """{"songid":123}""")
 * engine.close()
 * ```
 *
 * 线程模型：QuickJS 实例**不可并发访问**（同一 runtime 内多次 evaluate 会相互干扰），
 * 故所有 evaluate 经 [evalMutex] 串行化。HTTP 请求在锁外等待，不阻塞其它调用。
 */
class LxScriptEngine(
    private val scriptSource: String,
    private val crypto: LxCrypto,
    private val httpClient: LxHttpClient = LxHttpClient(),
    private val json: Json = LxJson,
    /** 单次请求等待脚本返回的超时（脚本可能挂死，必须兜底） */
    private val requestTimeoutMs: Long = 15_000L,
    /**
     * 脚本 console 输出回调（level = log/info/warn/error/debug）。
     * 洛雪脚本大量用 console.log 排错，透出日志是排查「脚本静默失败」的关键。
     */
    private val onScriptLog: ((level: String, message: String) -> Unit)? = null,
) : ScriptActions() {
    private companion object {
        // QuickJS JNI 初始化会替换进程共享的 Java 类引用，多个 runtime 同时创建会触发
        // DeleteGlobalRef 崩溃。仅串行创建，脚本加载和网络解析仍可并行。
        val runtimeCreationMutex = Mutex()
    }

    private var js: QuickJs? = null
    private var descriptor: LxScriptDescriptor? = null
    private val initialized = CompletableDeferred<LxScriptDescriptor>()
    private var closed = false

    /** QuickJS 实例互斥：同 runtime 不可并发 evaluate */
    private val evalMutex = Mutex()

    /** 并发请求的结果槽位（key = 槽位名） */
    private val pendingResults = MutableStateFlow<Map<String, CompletableDeferred<String?>>>(emptyMap())

    /** 脚本元信息（解析自源码头部注释；加载前后均可读） */
    val meta: LxScriptMeta by lazy { LxScriptMetaParser.parse(scriptSource) }

    /** 加载后的源声明；未加载时为 null */
    val sources: Map<String, LxSourceDeclaration>? get() = descriptor?.sources

    /**
     * 加载并初始化脚本。
     *
     * @throws LxException.ScriptInitFailed 脚本语法错误，或未在初始化期发送 `inited` 事件
     */
    suspend fun load(): LxScriptDescriptor {
        checkNotClosed()
        if (descriptor != null) return descriptor!!

        val instance = runtimeCreationMutex.withLock { QuickJs.create(Dispatchers.Default) }
        instance.evaluationTimeoutMillis = requestTimeoutMs
        js = instance
        try {
            instance.bindScript(httpClient, crypto, onScriptLog, { pendingResults.value[it] }) { payload ->
                val ready = parseInited(payload)
                descriptor = ready
                initialized.complete(ready)
            }
            instance.evaluate<Any?>(HostApi.Source.lxBoot(raw = scriptSource))
            withTimeout(requestTimeoutMs) {
                instance.evaluate<Any?>(scriptSource, filename = "lx-source.js")
                initialized.await()
            }
            return descriptor ?: throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInitMissing(missing = true))
        } catch (e: Exception) {
            runCatching { instance.close() }
            js = null
            val timeout = e is kotlinx.coroutines.TimeoutCancellationException
            if (e is LxException || e is kotlinx.coroutines.CancellationException && !timeout) throw e
            throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInit(timeout = timeout, reason = e.message), e)
        }
    }

    fun close() {
        if (closed) return
        closed = true
        runCatching { js?.close() }
        js = null
    }

    // ── 内部实现 ──

    /**
     * 统一的 request 调用：校验声明 → 序列化 payload → JS 侧 await → 等待回填。
     *
     * 关键（spike §4.3）：`evaluate()` 不会 await 脚本的 async IIFE，
     * 故用「JS 侧完成后回调 binding + Kotlin CompletableDeferred」取回结果。
     */
    override suspend fun request(
        action: String, platform: String, rawInfo: String, quality: LxQuality?,
    ): String? {
        checkNotClosed()
        val desc = descriptor ?: throw LxException.ScriptInitFailed(HostNotice.ScriptNotLoaded.text)

        val slotKey = "$action-${nextSlotId()}"
        val command = HostApi.Source.lxRuntimeInvoke(
            actions = desc.sources[platform]?.actions,
            method = action,
            platform = platform,
            raw = rawInfo,
            quality = quality?.key,
            slot = slotKey,
        )
        val script = command.script
            ?: throw LxException.UnsupportedRequest(requireNotNull(command.error))
        val deferred = CompletableDeferred<String?>()
        pendingResults.update { it + (slotKey to deferred) }

        try {
            val instance = js ?: throw LxException.Closed()
            evalMutex.withLock {
                instance.evaluate<Any?>(script)
            }
            // 超时兜底：脚本挂死时不能无限等待
            val raw = try {
                withTimeout(requestTimeoutMs) { deferred.await() }
            } catch (e: kotlinx.coroutines.TimeoutCancellationException) {
                throw LxException.Timeout(
                    "$action 请求超时（${requestTimeoutMs}ms），源 '$platform' 无响应",
                )
            }
            if (raw.isNullOrBlank()) return null
            return HostApi.Source.lxResponse(method = action, raw = raw)
        } finally {
            pendingResults.update { it - slotKey }
        }
    }

    private fun parseInited(payloadJson: String?) = LxScriptDescriptor(meta, HostApi.Source.lxDescriptor(raw = payloadJson))

    private fun checkNotClosed() {
        if (closed) throw LxException.Closed()
    }

    private var slotCounter = 0
    private val slotLock = Any()
    private fun nextSlotId(): Int = synchronized(slotLock) { abs(++slotCounter) }
}

/** 洛雪源返回结构不稳定，统一用宽松 Json 配置 */
internal val LxJson: Json = Json {
    ignoreUnknownKeys = true
    isLenient = true
    explicitNulls = false
}
