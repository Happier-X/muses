package com.muses.player.core.media.playback

import android.os.Bundle
import android.util.Log
import androidx.media3.session.MediaSession
import java.lang.reflect.Field

/**
 * 平台 MediaSession 歌词桥：向系统会话 metadata 注入歌词相关 key。
 *
 * 写入的 key（均以裸 Bundle 注入，绕过 media3 的 [androidx.media3.common.MediaMetadata] 白名单）：
 * - `android.media.metadata.LYRICS`：LRC 全文（蓝牙车机/第三方读取）
 * - `ucar.media.metadata.UCAR_TITLE` / `UCAR_ARTIST` / `LYRICS_LINE`：**vivo 智能车载（Jovi InCar）
 *   私有协议**，2026-09 从椒盐音乐 12.3.2 反编译还原（`参考/decompiled/ANALYSIS.md` 第 6 节）——
 *   椒盐在“vivo 智能车载歌词”开启时写这三个 key（歌名 / 艺术家 / 当前歌词行）
 *
 * 关于 CarWith：椒盐/洛雪能让 CarWith 显示歌词，靠的是把当前歌词行写进**标准 TITLE**
 * （见 `PlaybackService` 的通知歌词模式），不是 LYRICS 字段、也与包名无关；本桥的 LYRICS
 * 注入属 fail-soft 兜底，未在真机证实，保留不影响播放与通知。
 *
 * 背景：车机/状态栏歌词普遍读“当前活跃媒体会话” metadata。media3 的 MediaMetadata 是
 * 白名单字段对象，携带不了自定义 key；本桥绕过它，直取 media3 内置的 legacy
 * MediaSessionCompat（对外平台 token 即出自该会话），裸 Bundle 注入后回写。
 *
 * 反射链（media3-session 自带 legacy 包，逐层缓存，全部是三方库内部字段 + 其 public API，
 * 不触碰任何平台 hidden API）：
 * ```
 * MediaSession.impl → MediaSessionImpl.sessionLegacyStub → MediaSessionLegacyStub.sessionCompat
 *   └ getController()/getMetadata()/getBundle()  读现状（public）
 *   └ setMetadata(MediaMetadataCompat)           回写（public；(Bundle) 构造为包私有，反射一次）
 * ```
 *
 * 行为约定：
 * - **幂等短路**：回写前经 controller 读系统会话现有 metadata，目标 key 与现状全部一致则直接返回。
 *   media3 每次整体重建 metadata（白名单重建）都会丢掉这些 key，下一次 [push]
 *   （随 100ms 歌词轮询）自动补回——最终一致，丢失窗口 ≤ 轮询周期。
 * - **fail-soft**：任一步骤失败仅打一条 w 日志并永久禁用本桥，绝不影响播放与通知。
 * - 除写入的 key 外，bundle 其余内容（title/artist/封面等）以系统会话当前值为基底原样保留。
 *
 * 注意：读现状走 MediaControllerCompat.getMetadata()（binder 到系统会话服务），主线程同步调用
 * 是 androidx 官方常规用法；幂等短路保证无变化时只读不写。
 */
internal object SessionLyricsBridge {

    private const val TAG = "SessionLyricsBridge"
    private var dead = false
    private val fields = mutableMapOf<Pair<Class<*>, String>, Field>()

    private class Access {
        private fun legacy(name: String) = Class.forName("androidx.media3.session.legacy.$name")
        private val compat = legacy("MediaSessionCompat")
        private val meta = legacy("MediaMetadataCompat")
        private val controller = compat.getMethod("getController").apply { isAccessible = true }
        private val metadata = legacy("MediaControllerCompat").getMethod("getMetadata").apply { isAccessible = true }
        private val bundle = meta.getMethod("getBundle").apply { isAccessible = true }
        private val write = compat.getMethod("setMetadata", meta).apply { isAccessible = true }
        private val create = meta.getDeclaredConstructor(Bundle::class.java).apply { isAccessible = true }

        fun update(session: Any, values: Array<Pair<String, String?>>) {
            val control = controller.invoke(session) ?: return
            val old = metadata.invoke(control)?.let { bundle.invoke(it) as Bundle? }
            if (values.all { (key, value) -> old?.getString(key) == value }) return
            val next = old?.let { Bundle(it) } ?: Bundle()
            for ((key, value) in values) {
                if (value == null) next.remove(key) else next.putString(key, value)
            }
            write.invoke(session, create.newInstance(next))
        }
    }
    private val access by lazy { Access() }

    @Synchronized
    fun push(
        media3Session: MediaSession?,
        lyricsRaw: String?,
        ucarTitle: String? = null,
        ucarArtist: String? = null,
        ucarLine: String? = null,
    ) {
        if (dead || media3Session == null) return
        try {
            var current: Any = media3Session
            for (key in SessionFields.path) {
                val owner = current.javaClass
                val field = fields.getOrPut(owner to key) { resolveField(owner, key) ?: return }
                current = field.get(current) ?: return
            }
            access.update(current, SessionFields.values(lyricsRaw, ucarTitle, ucarArtist, ucarLine))
        } catch (failure: Throwable) {
            dead = true
            Log.w(TAG, "系统会话歌词不可用，已停用该功能", failure)
        }
    }

    private fun resolveField(cls: Class<*>, name: String): Field? {
        var c: Class<*>? = cls
        while (c != null) {
            try {
                return c.getDeclaredField(name).apply { isAccessible = true }
            } catch (_: NoSuchFieldException) {
                c = c.superclass
            }
        }
        return null
    }
}
