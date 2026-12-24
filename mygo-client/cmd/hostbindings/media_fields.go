package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// Media3 的元数据构造、重复更新检测和车机字段均从同一张表展开。
func mediaFields() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.core.media.playback

import androidx.media3.common.*
import android.net.Uri
import android.os.Bundle
import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.model.online.parseOnlineTrack
import com.muses.player.core.scrape.HostApi
import androidx.media3.session.MediaSession

internal object PlaybackSourceMetadata {
    private const val source = "muses.playback.sourceType"
    fun requestMetadata(sourceType: SourceType) = MediaItem.RequestMetadata.Builder()
        .setExtras(Bundle().apply { putString(source, sourceType.name) }).build()

    fun sourceType(item: MediaItem?): SourceType? {
        val tag = item?.requestMetadata?.extras?.getString(source)
        return SourceType.entries.find { it.name == tag }
            ?: item?.localConfiguration?.uri?.let { parseOnlineTrack(it.toString()) }?.let { SourceType.ONLINE }
    }
}

internal object PlaybackMetadataUpdates {
    fun artwork(item: MediaItem?, songId: String, coverUri: String): MediaItem? {
        if (item?.mediaId != songId || coverUri.isBlank()) return null
        val old = item.mediaMetadata
        val uri = Uri.parse(coverUri.trim())
        if (old.artworkData == null && old.artworkUri == uri) return null
        return item.withMetadata(old.buildUpon().setArtworkData(null, MediaMetadata.PICTURE_TYPE_FRONT_COVER).setArtworkUri(uri).build())
    }
`)
	var args, cmp, set []string
	for _, v := range contract.NotificationText {
		k := v.Source
		args = append(args, k+": CharSequence"+map[bool]string{true: "?"}[k != "title"])
		cmp = append(cmp, "current."+k+" != next."+k)
		set = append(set, ".set"+strings.ToUpper(k[:1])+k[1:]+"("+k+")")
	}
	fmt.Fprintf(&b, `    fun notificationText(base: MediaMetadata, %s) = base.buildUpon()%s.build()
    fun overwritten(current: MediaMetadata, next: MediaMetadata) = %s
}

internal fun MediaItem.withMetadata(next: MediaMetadata) = buildUpon().setMediaMetadata(next).build()
internal fun Player.replaceMetadata(next: MediaMetadata): Boolean {
    val updated = currentMediaItem?.withMetadata(next) ?: return false
    replaceMediaItem(currentMediaItemIndex, updated)
    return true
}

internal fun Song.mediaItem(uri: Uri = Uri.parse(path)): MediaItem {
    val fields = MediaMetadata.Builder()%s
    if (sourceType == SourceType.ONLINE && coverUri?.startsWith("http", true) == true)
        fields.setArtworkUri(Uri.parse(coverUri))
    return MediaItem.Builder().setUri(uri).setMediaId(id).setMediaMetadata(fields.build())
        .setRequestMetadata(PlaybackSourceMetadata.requestMetadata(sourceType)).build()
}

`, strings.Join(args, ", "), strings.Join(set, ""), strings.Join(cmp, " || "), strings.Join(set, ""))
	// 老版系统会话的类名只在这里定义。反射初始化延迟到首次推送。
	b.WriteString(`internal object SessionLyricsBridge {
    private var disabled = false
    private val cache = mutableMapOf<Pair<Class<*>, String>, java.lang.reflect.Field>()
    private fun child(instance: Any, name: String): Any? {
        val key = instance.javaClass to name
        val field = cache[key] ?: generateSequence<Class<*>>(instance.javaClass) { it.superclass }
            .firstNotNullOfOrNull { type ->
                try { type.getDeclaredField(name) } catch (_: NoSuchFieldException) { null }
            }?.apply { isAccessible = true; cache[key] = this }
        return field?.get(instance)
    }
    private class Legacy {
`)
	for _, c := range []string{"Session", "Metadata", "Controller"} {
		fmt.Fprintf(&b, "        private val %s = Class.forName(%q)\n", strings.ToLower(c), "androidx.media3.session.legacy.Media"+c+"Compat")
	}
	for _, f := range []struct{ owner, name, arg string }{{"session", "getController", ""}, {"controller", "getMetadata", ""}, {"metadata", "getBundle", ""}, {"session", "setMetadata", ", metadata"}} {
		fmt.Fprintf(&b, "        private val %s = %s.getMethod(%q%s).apply { isAccessible = true }\n", f.name, f.owner, f.name, f.arg)
	}
	b.WriteString(`        private val ctor = metadata.getDeclaredConstructor(Bundle::class.java).apply { isAccessible = true }
        fun applyTo(target: Any, fields: Array<Pair<String, String?>>) {
            val control = getController.invoke(target) ?: return
            val before = getMetadata.invoke(control)?.let { getBundle.invoke(it) as? Bundle }
            if (fields.none { (k, v) -> before?.getString(k) != v }) return
            val after = before?.let(::Bundle) ?: Bundle()
            fields.forEach { (k, v) -> if (v == null) after.remove(k) else after.putString(k, v) }
            setMetadata.invoke(target, ctor.newInstance(after))
        }
    }
    private val legacy by lazy { Legacy() }

    @Synchronized fun push(media3Session: MediaSession?,`)
	var values []string
	for i, f := range contract.SessionFields {
		suffix := " = null"
		if i == 0 {
			suffix = ""
		}
		fmt.Fprintf(&b, " %s: String?%s,", f.Name, suffix)
		values = append(values, f.Name)
	}
	fmt.Fprintf(&b, `) {
        if (disabled) return
        var target: Any = media3Session ?: return
        try {
            SessionFields.path.forEach { target = child(target, it) ?: return }
            legacy.applyTo(target, SessionFields.values(%s))
        } catch (failure: Throwable) {
            disabled = true
            android.util.Log.w("SessionLyricsBridge", "系统会话歌词不可用，已停用该功能", failure)
        }
    }
}
`, strings.Join(values, ", "))
	return b.String()
}
