package com.muses.player.core.webdav

import com.muses.player.core.scrape.workflowRaw
import kotlinx.serialization.json.*
import java.net.Proxy
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import org.koin.core.module.dsl.singleOf
import org.koin.core.qualifier.named
import org.koin.dsl.module

/** 流播专用 OkHttpClient 限定名：只注入 Basic Auth，不施加 4 rps 限流（见 [webdavModule]）。 */
const val STREAMING_OKHTTP_QUALIFIER = "streamingOkHttp"

/**
 * WebDAV 安卓侧装配（U11 KMP 拆分后仅剩 OkHttp/磁盘缓存绑定；AuthRegistry/Ktor 客户端/
 * 限流器已上收 jvmShared [webdavCoreModule]，安卓经 AppKoinModule 双模块装载）。
 * 两个 OkHttpClient 绑定明确保留（P2c 豁免）：
 * 流播 `@StreamingOkHttp` 喂 Media3 `OkHttpDataSource`，默认绑定喂 `AudioTagReader` Range 下载。
 */
val webdavModule = module {

    singleOf(::DiskWebDavAudioCache)
    single<WebDavAudioCache> { get<DiskWebDavAudioCache>() }

    single<OkHttpClient>(named(STREAMING_OKHTTP_QUALIFIER)) { webDavHttp(get(), null) }
    single<OkHttpClient> { webDavHttp(get(), get()) }
}

/** 流播直连，不占用扫描和预取的限流配额。 */
private fun webDavHttp(registry: WebDavAuthRegistry, limiter: WebDavRateLimiter?): OkHttpClient {
    val profile = Json.parseToJsonElement(workflowRaw("httpPolicy") {
        put("cmd", "profile")
        put("stream", limiter == null)
    }).jsonObject
    fun seconds(key: String) = profile.getValue(key).jsonPrimitive.long
    val client = OkHttpClient.Builder()
        .connectTimeout(seconds("connect"), TimeUnit.SECONDS)
        .readTimeout(seconds("read"), TimeUnit.SECONDS)
        .writeTimeout(seconds("write"), TimeUnit.SECONDS)
    if (profile.getValue("direct").jsonPrimitive.boolean) client.proxy(Proxy.NO_PROXY)
    if (profile.getValue("limited").jsonPrimitive.boolean) client.addInterceptor { chain ->
        val request = chain.request()
        val flag = "X-Muses-Rate-Limited"
        if (request.header(flag) != null) chain.proceed(request.newBuilder().removeHeader(flag).build())
        else {
            val delay = requireNotNull(limiter).reserveBlockingDelayMs()
            if (delay > 0) Thread.sleep(delay)
            chain.proceed(request)
        }
    }
    return client.addInterceptor { chain ->
        val request = chain.request()
        val auth = if (request.header("Authorization") == null) registry.authorizationHeader(request.url.toString()) else null
        chain.proceed(if (auth == null) request else request.newBuilder().header("Authorization", auth).build())
    }.build()
}
