package com.muses.player.core.lxsdk

import com.muses.player.core.scrape.HostNotice

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.model.online.OnlinePlayableUrl
import com.muses.player.core.model.online.OnlineResolveException
import com.muses.player.core.model.online.OnlineTrackRef
import com.muses.player.core.model.online.OnlineTrackSession
import com.muses.player.core.model.online.OnlineTrackResolver
import com.muses.player.core.model.online.OnlineTrackCandidateProvider
import com.muses.player.core.model.online.OnlinePlayableUrlProbe
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.withTimeoutOrNull
import com.muses.player.core.model.online.expectedDurationMs

/**
 * 把 [LxScriptRepository] 适配为播放链路的 [OnlineTrackResolver] 端口。
 *
 * 播放器（Android `PlayerConnection` / 桌面 `JvmPlayerPort`）只依赖 [:core:common]
 * 的端口接口，本适配器把洛雪引擎的具体调用封装在 [:core:lxsdk] 内，
 * 避免播放层反向依赖 JS 引擎。
 *
 * 直链**不做缓存**：洛雪直链普遍带时效签名，缓存会导致播放中途失效；
 * 每次播放/重播都重新解析（见端口契约）。
 */
class LxOnlineTrackResolver(
    private val repository: LxScriptRepository,
    /** 默认请求音质；null = 完全交给脚本自身的 mapQuality 兜底 */
    private val defaultQuality: LxQuality? = LxQuality.DEFAULT,
    private val candidateProvider: OnlineTrackCandidateProvider? = null,
    private val urlProbe: OnlinePlayableUrlProbe? = null,
) : OnlineTrackResolver {

    override suspend fun resolve(ref: OnlineTrackRef): OnlinePlayableUrl {
        if (candidateProvider == null) return resolveDirect(ref).also { OnlineTrackSession.rememberResolution(ref, ref) }
        return withTimeoutOrNull(50_000) { resolveWithFallback(ref) }
            ?: throw OnlineResolveException(HostNotice.ResolveTimeout.text)
    }

    private suspend fun resolveWithFallback(ref: OnlineTrackRef): OnlinePlayableUrl {
        val platforms = repository.musicPlatforms()
        if (platforms.isEmpty()) throw OnlineResolveException(HostNotice.NoSource.text)
        var failure: Exception? = null
        suspend fun attempt(candidate: OnlineTrackRef, timeout: Long): OnlinePlayableUrl? = hostAttempt({
            withTimeoutOrNull(timeout) { resolveDirect(candidate) }?.also {
                OnlineTrackSession.rememberResolution(ref, candidate)
            }
        }) { e -> failure = e; null }

        if (ref.platform in platforms) attempt(ref, 12_000)?.let { return it }
        for (candidate in candidateProvider!!.candidates(ref, platforms).take(4)) {
            attempt(candidate, 7_000)?.let { return it }
        }
        throw OnlineResolveException(HostNotice.PlaybackUnavailable.text, failure)
    }

    private suspend fun resolveDirect(ref: OnlineTrackRef): OnlinePlayableUrl {
        val quality = ref.quality?.let(LxQuality::fromKey) ?: defaultQuality
        val expectedDurationMs = ref.expectedDurationMs()
        return try {
            val result = repository.resolveMusicUrlInfo(
                platform = ref.platform,
                musicInfoJson = ref.musicInfoJson,
                quality = quality,
                acceptUrl = { url ->
                    urlProbe == null || withTimeoutOrNull(4_000) { urlProbe.canOpen(url, expectedDurationMs) } == true
                },
            )
            OnlinePlayableUrl(url = result.url, quality = result.quality?.key)
        } catch (e: CancellationException) {
            throw e
        } catch (e: LxResolveException) {
            throw OnlineResolveException(HostNotice.ResolveFailed.detail(e), e)
        } catch (e: LxException) {
            throw OnlineResolveException(HostNotice.ResolveFailed.detail(e), e)
        } catch (e: Exception) {
            throw OnlineResolveException("在线音源解析异常：${e.message}", e)
        }
    }
}
