package com.muses.player.core.model.online
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*


/**
 * 在线曲目引用（[SourceType.ONLINE] 曲目的 [Song.path] 编码）。
 *
 * ## 为什么用 URI 编码而不是新增数据库列
 * `songs.path` 是既有列，草率改写语义会污染扫描器与去重逻辑；而新增列要动 Room
 * schema 与迁移。用带协议的 URI 把「在线曲目信息」完整装进既有 `path` 列，
 * **零 schema 变更**，且天然可辨识（`muslx://` 前缀）。
 *
 * ## 格式
 * ```
 * muslx://<platform>/<base64url(musicInfoJson)>?src=<sourceId>&q=<quality>
 * ```
 * - `platform`：洛雪源 key（kw/kg/tx/wy/mg/local）
 * - `musicInfoJson`：脚本所需的音乐信息对象（各源自有字段：songmid/songid/hash 等）
 * - `src`：Muses 音源 id（对应 `sources` 表，用于定位音源脚本）
 * - `q`：上次成功解析的音质（可选，用于回退策略与展示）
 *
 * 设计取舍：`musicInfoJson` 用 base64url 编码，避免 JSON 里的 `/`、`?`、`#`
 * 等字符破坏 URI 结构；base64url 无填充且不含 `+`/`/`，可安全内嵌。
 */
@kotlinx.serialization.Serializable
data class OnlineTrackRef(
    /** 洛雪源 key（kw/kg/tx/wy/mg/local） */
    val platform: String,
    /** 脚本所需的音乐信息对象 JSON（原样透传给脚本） */
    val musicInfoJson: String,
    /** Muses 侧音源 id（定位音源脚本） */
    val sourceId: String,
    /** 上次成功解析的音质（可空） */
    val quality: String? = null,
) {

    /** 编码为 `Song.path` 可存的 URI 字符串 */
    fun encode(): String = workflow("playback") {
        put("cmd", "uri")
        put("doc", payload(this@OnlineTrackRef))
    }

    companion object {
        const val SCHEME = "muslx"
        fun isOnlineUri(path: String?): Boolean = path?.startsWith("$SCHEME://") == true
        fun parse(path: String?): OnlineTrackRef? =
            if (!isOnlineUri(path)) null else workflow<OnlineTrackRef?>("playback") {
                put("cmd", "parse")
                put("path", path)
            }
    }
}

/** 在线曲目解析结果（异步换取到的可播放地址） */
data class OnlinePlayableUrl(
    /** HTTP(S) 直链，可直接交给播放器 */
    val url: String,
    /** 实际生效音质（供展示） */
    val quality: String? = null,
)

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
