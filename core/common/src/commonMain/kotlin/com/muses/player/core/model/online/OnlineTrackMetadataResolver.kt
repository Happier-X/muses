package com.muses.player.core.model.online

/**
 * 在线曲目歌词（洛雪四字段原样透传）。
 *
 * 字段语义与洛雪 `lyric` 动作一致；**解析与对齐**（转成 [com.muses.player.core.lyrics.model.LyricsDocument]）
 * 归 `:core:common` 的 `LxLyricParser`，本模型只负责过桥，避免 lxsdk 反向依赖歌词模型。
 */
val OnlineTrackLyrics.isEmpty: Boolean
    get() = lyric.isNullOrBlank() && tlyric.isNullOrBlank() &&
        rlyric.isNullOrBlank() && lxlyric.isNullOrBlank()

/**
 * 空实现：宿主未装配在线音源（或未接 `:core:lxsdk`）时使用。
 *
 * 有了它，播放页无需判空端口，也不会因为「没装洛雪脚本」而在切歌时崩掉。
 */
object NoOpOnlineTrackMetadataResolver : OnlineTrackMetadataResolver {
    override suspend fun resolveCover(ref: OnlineTrackRef): String? = null
    override suspend fun resolveLyrics(ref: OnlineTrackRef): OnlineTrackLyrics? = null
}
