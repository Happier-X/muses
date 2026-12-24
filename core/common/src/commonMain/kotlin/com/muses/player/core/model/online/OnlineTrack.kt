package com.muses.player.core.model.online

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

fun OnlineTrackRef.encode(): String = hostResult(HostApi.playbackUri(doc = payload(this@encode)))

fun isOnlineUri(path: String?) = path?.startsWith("muslx://") == true

fun parseOnlineTrack(path: String?): OnlineTrackRef? =
    if (!isOnlineUri(path)) null else hostResult<OnlineTrackRef?>(HostApi.playbackParse(path = path))

/**
 * 在线曲目直链解析端口（双端播放器注入）。
 *
 * 播放链路在遇到 [SourceType.ONLINE] 曲目时调用本端口，异步换取 HTTP 直链。
 * 实现方（如 `:core:lxsdk` 的适配层）负责：定位音源脚本 → 调 `musicUrl` → 缓存与回源。
 *
 * 约定：
 * - 实现方应按 [priority] 选择音质（高音质优先，失败回退）；
 * - 直链**会过期**，播放失败时上层应重新调用本端口（不做长期缓存）；
 * - 抛错表示解析失败，由播放器归入既有失败恢复链。
 */
interface OnlineTrackResolver {
    /**
     * 解析在线曲目为可播放直链。
     *
     * @param ref 曲目引用（含 platform / musicInfoJson / sourceId）
     * @throws OnlineResolveException 解析失败（脚本未加载、源不支持、脚本报错、超时等）
     */
    suspend fun resolve(ref: OnlineTrackRef): OnlinePlayableUrl
}

/** 在线解析失败（与播放器既有失败恢复链对接） */
class OnlineResolveException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)
