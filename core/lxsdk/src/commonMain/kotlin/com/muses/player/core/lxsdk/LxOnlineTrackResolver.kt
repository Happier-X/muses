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
import com.muses.player.core.scrape.HostApi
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

    private val policy by lazy { HostApi.Source.resolutionPolicy() }

    override suspend fun resolve(ref: OnlineTrackRef): OnlinePlayableUrl {
        val provider = candidateProvider ?: return resolveDirect(ref).also { OnlineTrackSession.rememberResolution(ref, ref) }
        return withTimeoutOrNull(policy.total) { resolveAvailable(ref, provider) }
            ?: throw OnlineResolveException(HostNotice.ResolveTimeout.text)
    }

    private suspend fun resolveAvailable(ref: OnlineTrackRef, provider: OnlineTrackCandidateProvider): OnlinePlayableUrl {
        val platforms = repository.musicPlatforms()
        var failure: Exception? = null
        var alternatives: List<OnlineTrackRef>? = null
        val steps = HostApi.Source.resolutionAttempt(ref.platform, platforms)
        for (attempt in steps) {
            val candidate = if (attempt.index < 0) ref else {
                val options = alternatives ?: provider.candidates(ref, platforms).also { alternatives = it }
                options.getOrNull(attempt.index) ?: break
            }
            val resolved = hostAttempt({ withTimeoutOrNull(attempt.timeout) { resolveDirect(candidate) } }) {
                failure = it
                null
            }
            if (resolved != null) {
                OnlineTrackSession.rememberResolution(ref, candidate)
                return resolved
            }
        }
        throw OnlineResolveException(if (platforms.isEmpty()) HostNotice.NoSource.text else HostNotice.PlaybackUnavailable.text, failure)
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
                    urlProbe == null || withTimeoutOrNull(policy.probe) { urlProbe.canOpen(url, expectedDurationMs) } == true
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
