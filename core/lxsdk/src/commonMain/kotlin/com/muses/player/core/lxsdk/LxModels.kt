package com.muses.player.core.lxsdk

import com.muses.player.core.scrape.HostNotice


/** 脚本可响应的 action 类型 */
enum class LxAction(val key: String) {
    MUSIC_URL("musicUrl"),
    LYRIC("lyric"),
    PIC("pic"),
    ;

    companion object {
        fun fromKey(key: String): LxAction? = entries.firstOrNull { it.key == key }
    }
}

fun LxSourceDeclaration.supports(action: LxAction) = actions.contains(action.key)
fun LxSourceDeclaration.supports(quality: LxQuality) = qualitys.contains(quality.key)

/**
 * 直链解析结果。
 * [url] 为 HTTP(S) 播放地址；[quality] 为实际生效音质（供上层展示）。
 */
data class LxMusicUrl(
    val url: String,
    val quality: LxQuality? = null,
)

typealias LxLyric = com.muses.player.core.model.online.OnlineTrackLyrics

/**
 * 引擎错误类型。
 * 脚本执行失败、超时、源不支持等均经此暴露给上层，便于 UI 归类展示。
 */
sealed class LxException(message: String, cause: Throwable? = null) : Exception(message, cause) {
    /** 脚本语法错误 / 初始化失败（未发送 inited） */
    class ScriptInitFailed(message: String, cause: Throwable? = null) : LxException(message, cause)

    /** 脚本运行时错误（handler 抛错） */
    class ScriptRuntimeError(message: String, cause: Throwable? = null) : LxException(message, cause)

    /** 请求超时 */
    class Timeout(message: String) : LxException(message)

    /** 源未声明 / 不支持该 action 或音质 */
    class UnsupportedRequest(message: String) : LxException(message)

    /** 引擎已关闭 */
    class Closed : LxException(HostNotice.EngineClosed.text)
}
