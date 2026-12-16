package com.muses.player.core.lxsdk

import com.muses.player.core.data.repository.SettingsRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.OnlineTrackRef
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 向 MyGo 提供和旧版播放器共用的设置。 */
class PlaybackPreferences(private val settings: SettingsRepository) {
    suspend fun snapshot(android: Boolean): JsonObject {
        val quality = preferredQuality()
        val miniLyrics = settings.miniPlayerLyricsEnabled.first()
        val coverContentColor = settings.coverContentColorEnabled.first()
        val translation = settings.lyricTranslationEnabled.first()
        val romanization = settings.lyricRomanizationEnabled.first()
        val audioFocus = android && settings.audioFocusEnabled.first()
        val notificationLyrics = android && settings.notificationLyricsEnabled.first()
        val desktopLyrics = !android && settings.desktopLyricsEnabled.first()
        val desktopLocked = !android && settings.desktopLyricsLocked.first()
        val desktopSize = if (android) 22L else settings.desktopLyricsFontSize.first()
        val desktopColor = if (android) 0L else settings.desktopLyricsColor.first()
        return buildJsonObject {
            put("quality", quality)
            put("miniLyrics", miniLyrics)
            put("coverContentColor", coverContentColor)
            put("translation", translation)
            put("romanization", romanization)
            put("android", android)
            put("audioFocus", audioFocus)
            put("notificationLyrics", notificationLyrics)
            put("desktopLyrics", desktopLyrics)
            put("desktopLocked", desktopLocked)
            put("desktopFontSize", desktopSize)
            put("desktopColor", desktopColor)
            putJsonArray("qualities") {
                for (item in LxQuality.ordered()) add(buildJsonObject {
                    put("key", item.key)
                    put("label", item.label)
                })
            }
        }
    }

    suspend fun update(key: String, value: JsonPrimitive?, android: Boolean): JsonObject {
        fun enabled(): Boolean = requireNotNull(value?.booleanOrNull) { "无效的开关状态" }
        when (key) {
            "quality" -> settings.setOnlinePreferredQuality(
                requireNotNull(value?.contentOrNull?.let(LxQuality::fromKey)) { "不支持此在线音质" }.key,
            )
            "miniLyrics" -> settings.setMiniPlayerLyricsEnabled(enabled())
            "coverContentColor" -> settings.setCoverContentColorEnabled(enabled())
            "translation" -> settings.setLyricTranslationEnabled(enabled())
            "romanization" -> settings.setLyricRomanizationEnabled(enabled())
            "audioFocus" -> {
                require(android) { "此平台不支持音频焦点设置" }
                settings.setAudioFocusEnabled(enabled())
            }
            "notificationLyrics" -> {
                require(android) { "此平台不支持通知栏歌词设置" }
                settings.setNotificationLyricsEnabled(enabled())
            }
            "desktopLyrics", "desktopLocked", "desktopFontSize", "desktopColor" -> {
                require(!android) { "请在 Windows 客户端配置桌面歌词" }
                when (key) {
                    "desktopLyrics" -> settings.setDesktopLyricsEnabled(enabled())
                    "desktopLocked" -> settings.setDesktopLyricsLocked(enabled())
                    "desktopFontSize" -> settings.setDesktopLyricsFontSize(
                        requireNotNull(value?.longOrNull) { "无效的歌词字号" },
                    )
                    "desktopColor" -> settings.setDesktopLyricsColor(
                        requireNotNull(value?.longOrNull?.takeIf { it in 0L..0xFFFFFFFFL }) { "无效的歌词颜色" },
                    )
                }
            }
            else -> error("未知的播放设置")
        }
        return snapshot(android)
    }

    suspend fun preferredQuality(): String =
        (LxQuality.fromKey(settings.onlinePreferredQuality.first()) ?: LxQuality.DEFAULT).key

    suspend fun applyQuality(queue: List<Song>): List<Song> {
        if (queue.none { it.sourceType == SourceType.ONLINE }) return queue
        val quality = preferredQuality()
        return queue.map { song ->
            val reference = if (song.sourceType == SourceType.ONLINE) OnlineTrackRef.parse(song.path) else null
            if (reference == null || reference.quality == quality) song
            else song.copy(path = reference.copy(quality = quality).encode())
        }
    }
}
