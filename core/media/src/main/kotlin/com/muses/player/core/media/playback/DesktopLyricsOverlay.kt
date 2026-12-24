package com.muses.player.core.media.playback

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.PixelFormat
import android.hardware.input.InputManager
import android.os.*
import android.provider.Settings
import android.view.*
import android.view.accessibility.AccessibilityManager
import android.widget.FrameLayout
import com.muses.player.core.lyrics.DesktopLyricsSnapshot
import com.muses.player.core.lyrics.overlayPayload
import java.nio.ByteBuffer
import kotlinx.coroutines.*
import org.json.JSONObject
import kotlin.math.roundToInt

object OverlayNative {
    init { System.loadLibrary("mygoapp") }
    external fun open(data: ByteArray): Long
    external fun lineText(session: Long, position: Long): ByteArray
    external fun sessionLrc(session: Long): ByteArray
    external fun tick(session: Long, position: Long, now: Long, playing: Boolean, translation: Boolean): Long
    external fun prepare(session: Long, data: ByteArray): ByteArray
    external fun paint(frameId: Long, pixels: ByteBuffer, now: Long)
    external fun release(frameId: Long)
    external fun accent(uri: ByteArray): Int

    // 供 Go 调用。仅在需要系统内容权限、原生降采样或特殊格式解码时进入。
    fun decodeSystemThumbnail(uri: ByteArray, raw: ByteArray): ByteArray? = runCatching {
        fun decode(options: android.graphics.BitmapFactory.Options): Bitmap? {
            if (raw.isNotEmpty()) return android.graphics.BitmapFactory.decodeByteArray(raw, 0, raw.size, options)
            val context = org.koin.core.context.GlobalContext.get().get<Context>()
            val source = android.net.Uri.parse(uri.decodeToString())
            require(source.scheme == "content")
            return context.contentResolver.openInputStream(source)?.use {
                android.graphics.BitmapFactory.decodeStream(it, null, options)
            }
        }
        val opts = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
        decode(opts)
        require(opts.outWidth > 0 && opts.outHeight > 0)
        opts.inJustDecodeBounds = false
        opts.inSampleSize = 1
        while (maxOf(opts.outWidth, opts.outHeight) / opts.inSampleSize >= 320) opts.inSampleSize *= 2
        val image = decode(opts) ?: return@runCatching null
        try {
            val bytes = java.io.ByteArrayOutputStream()
            check(image.compress(Bitmap.CompressFormat.PNG, 100, bytes))
            bytes.toByteArray()
        } finally {
            image.recycle()
        }
    }.getOrNull()
}

/** 由播放服务持有，不获取焦点；关闭或服务停止时立即移除窗口。 */
class DesktopLyricsOverlay(private val context: Context, private val onClose: () -> Unit,
    private val onLock: () -> Unit, private val onPrevious: () -> Unit,
    private val onPlayPause: () -> Unit, private val onNext: () -> Unit,
    private val onColor: (Long) -> Unit, private val onFontSize: (Int) -> Unit) {
    private val manager = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager
    private val preferences = context.getSharedPreferences("desktop_lyrics_window", Context.MODE_PRIVATE)
    private val handler = Handler(Looper.getMainLooper())
    private val renderer = CoroutineScope(Dispatchers.Default.limitedParallelism(1))
    private var preparation: Job? = null
    private var view: Surface? = null
    private var params: WindowManager.LayoutParams? = null
    private var anchorY = 0
    private var locked = false
    private var controlsVisible = false
    private var editingStyle = false
    private var accent = 0
    private var color = 0L
    private var size = 22
    private var page: DesktopLyricsSnapshot? = null
    private var service: DesktopLyricsSnapshot? = null
    private var session = 0L
    private var revision = 0L
    private var generation = 0L
    private var lastSpec = ""
    private val hideControls = Runnable {
        controlsVisible = false
        editingStyle = false
        refresh()
    }

    fun setAccentColor(argb: Int?) { accent = argb ?: 0; refresh() }
    fun setStyle(size: Int, color: Long) {
        this.size = size.coerceIn(14, 40)
        this.color = color
        refresh()
    }
    fun setLocked(value: Boolean) {
        if (locked == value) return
        locked = value
        handler.removeCallbacks(hideControls)
        params?.let { applyLock(it); view?.let { v -> manager.updateViewLayout(v, it) } }
        hideControls.run()
    }

    private fun applyLock(layout: WindowManager.LayoutParams) {
        layout.flags = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
            if (locked) WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE else 0
        layout.alpha = if (!locked) 1f else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S)
            context.getSystemService(InputManager::class.java).maximumObscuringOpacityForTouch else 0.8f
    }

    private fun scheduleHide() {
        handler.removeCallbacks(hideControls)
        if (!controlsVisible || editingStyle) return
        val timeout = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q)
            context.getSystemService(AccessibilityManager::class.java).getRecommendedTimeoutMillis(8000,
                AccessibilityManager.FLAG_CONTENT_CONTROLS or AccessibilityManager.FLAG_CONTENT_TEXT or AccessibilityManager.FLAG_CONTENT_ICONS)
        else 8000
        handler.postDelayed(hideControls, timeout.toLong())
    }

    suspend fun update(id: String, shared: DesktopLyricsSnapshot, fallback: DesktopLyricsSnapshot,
        position: Long, translation: Boolean, playing: Boolean, current: () -> Boolean) {
        if (!Settings.canDrawOverlays(context)) { hide(); return }
        val now = SystemClock.uptimeMillis()
        if (page != shared || service != fallback || session == 0L) {
            val token = generation
            var pending = 0L
            try {
                withContext(Dispatchers.Default) {
                    pending = OverlayNative.open(overlayPayload(id, shared, fallback))
                }
                if (token != generation || !current()) return
                check(pending != 0L) { "无法读取悬浮歌词文档" }
                if (session != 0L) OverlayNative.release(session)
                session = pending
                pending = 0L
                page = shared
                service = fallback
                revision = 0
            } finally {
                if (pending != 0L) OverlayNative.release(pending)
            }
        }
        val next = OverlayNative.tick(session, position, now, playing, translation)
        val metrics = context.resources.displayMetrics
        if (revision != next || params?.width != windowWidth(metrics)) {
            revision = next
            refresh()
        } else if (!playing) view?.invalidate()
    }

    private fun windowWidth(m: android.util.DisplayMetrics) =
        minOf(m.widthPixels - (24 * m.density).toInt(), (520 * m.density).toInt())

    private fun refresh() {
        val handle = session.takeIf { it != 0L } ?: return
        val m = context.resources.displayMetrics
        val spec = JSONObject().put("Width", windowWidth(m)).put("Density", m.density).put("Scaled", m.scaledDensity)
            .put("Size", size).put("Color", color).put("Accent", accent.toLong() and 0xffffffffL)
            .put("Controls", controlsVisible).put("Editing", editingStyle)
            .put("Session", handle).put("Revision", revision).toString()
        if (lastSpec == spec) return
        lastSpec = spec
        preparation?.cancel()
        preparation = renderer.launch {
            var frameId = 0L
            try {
                val bytes = OverlayNative.prepare(handle, spec.encodeToByteArray())
                if (bytes.isEmpty()) return@launch
                val frame = JSONObject(bytes.decodeToString())
                frameId = frame.getLong("ID")
                withContext(Dispatchers.Main.immediate) {
                    if (lastSpec == spec && Settings.canDrawOverlays(context)) {
                        install(frame)
                        frameId = 0
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                android.util.Log.w("Muses", "悬浮歌词窗口更新失败", e)
                withContext(Dispatchers.Main.immediate) { hide() }
            } finally {
                if (frameId != 0L) OverlayNative.release(frameId)
            }
        }
    }

    private fun install(frame: JSONObject) {
        val metrics = context.resources.displayMetrics
        val width = frame.getInt("Width")
        val height = frame.getInt("Height")
        val current = view ?: Surface()
        val layout = params ?: WindowManager.LayoutParams(width, height,
            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT).apply {
            gravity = Gravity.TOP or Gravity.LEFT
            x = preferences.getInt("x", (12 * metrics.density).toInt())
            anchorY = preferences.getInt("y", (metrics.heightPixels * 0.18f).toInt())
        }
        layout.width = width
        layout.height = height
        place(layout, layout.x, anchorY, width, height)
        applyLock(layout)
        if (view == null) manager.addView(current, layout) else manager.updateViewLayout(current, layout)
        view = current
        params = layout
        current.bind(frame)
    }

    private fun place(layout: WindowManager.LayoutParams, x: Int, y: Int, w: Int, h: Int) {
        val screen = context.resources.displayMetrics
        val position = PlaybackNative.overlayPosition(x, y, w, h, screen.widthPixels, screen.heightPixels)
        layout.x = (position ushr 32).toInt()
        layout.y = position.toInt()
    }

    private fun action(name: String, value: Long) {
        when (name) {
            "toggle" -> { controlsVisible = !controlsVisible; editingStyle = false; refresh() }
            "style" -> { editingStyle = !editingStyle; refresh() }
            "close" -> { hide(); onClose() }
            "lock" -> { setLocked(true); onLock() }
            "prev" -> onPrevious()
            "play" -> onPlayPause()
            "next" -> onNext()
            "color" -> onColor(value)
            "size" -> onFontSize(value.toInt())
        }
        scheduleHide()
    }

    // Android 只承载透明位图、系统无障碍点击区域和窗口拖动。
    private inner class Surface : FrameLayout(this@DesktopLyricsOverlay.context) {
        var frameId = 0L
        private var animated = false
        private lateinit var bitmap: Bitmap
        private lateinit var pixels: ByteBuffer
        private var downX = 0f
        private var downY = 0f
        private var initialX = 0
        private var initialY = 0
        private var moving = false
        private val slop = ViewConfiguration.get(context).scaledTouchSlop

        init { setWillNotDraw(false) }

        fun bind(frame: JSONObject) {
            if (frameId != 0L) OverlayNative.release(frameId)
            frameId = frame.getLong("ID")
            animated = frame.getBoolean("Animated")
            val w = frame.getInt("Width")
            val h = frame.getInt("Height")
            if (!::bitmap.isInitialized || bitmap.width != w || bitmap.height != h) {
                bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
                pixels = ByteBuffer.allocateDirect(bitmap.byteCount)
            }
            removeAllViews()
            val buttons = frame.getJSONArray("Buttons")
            repeat(buttons.length()) { index ->
                val button = buttons.getJSONObject(index)
                val target = View(context).apply {
                    contentDescription = button.getString("Label")
                    isSelected = button.getBoolean("Selected")
                    isFocusable = true
                    setOnClickListener { action(button.getString("Action"), button.getLong("Value")) }
                }
                addView(target, FrameLayout.LayoutParams(button.getInt("W"), button.getInt("H"), Gravity.TOP or Gravity.LEFT).apply {
                    leftMargin = button.getInt("X")
                    topMargin = button.getInt("Y")
                })
            }
            invalidate()
        }

        override fun onDraw(canvas: Canvas) {
            if (frameId == 0L) return
            OverlayNative.paint(frameId, pixels, SystemClock.uptimeMillis())
            pixels.rewind()
            bitmap.copyPixelsFromBuffer(pixels)
            canvas.drawBitmap(bitmap, 0f, 0f, null)
            if (animated) postInvalidateDelayed(30L)
        }

        override fun dispatchTouchEvent(event: MotionEvent): Boolean {
            val layout = params ?: return false
            when (event.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    this@DesktopLyricsOverlay.handler.removeCallbacks(hideControls)
                    downX = event.rawX
                    downY = event.rawY
                    initialX = layout.x
                    initialY = layout.y
                    moving = false
                }
                MotionEvent.ACTION_MOVE -> {
                    val dx = event.rawX - downX
                    val dy = event.rawY - downY
                    if (!moving && dx * dx + dy * dy > slop * slop) {
                        moving = true
                        val cancel = MotionEvent.obtain(event)
                        cancel.action = MotionEvent.ACTION_CANCEL
                        super.dispatchTouchEvent(cancel)
                        cancel.recycle()
                    }
                    if (moving) {
                        place(layout, (initialX + dx).roundToInt(), (initialY + dy).roundToInt(), width, height)
                        anchorY = layout.y
                        manager.updateViewLayout(this, layout)
                    }
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                    if (moving) preferences.edit().putInt("x", layout.x).putInt("y", anchorY).apply()
                    scheduleHide()
                }
            }
            if (!moving) super.dispatchTouchEvent(event)
            return true
        }
    }

    fun hide() {
        preparation?.cancel()
        handler.removeCallbacks(hideControls)
        view?.let {
            runCatching { manager.removeViewImmediate(it) }
            if (it.frameId != 0L) OverlayNative.release(it.frameId)
        }
        view = null
        params = null
        generation++
        if (session != 0L) OverlayNative.release(session)
        session = 0L
        page = null
        service = null
        lastSpec = ""
        controlsVisible = false
        editingStyle = false
    }
}
