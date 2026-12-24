package com.muses.player.core.media.playback

import com.muses.player.core.scrape.HostNotice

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
import com.muses.player.core.scrape.*

@androidx.annotation.Keep
open class SystemThumbnailDecoder {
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
        opts.inSampleSize = OverlayNative.sample(opts.outWidth, opts.outHeight)
        require(opts.inSampleSize > 0)
        opts.inJustDecodeBounds = false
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
    private var controls = OverlayControls(false, false, 0, 22)
    private var accent = 0
    private var color = 0L
    private var page: DesktopLyricsSnapshot? = null
    private var service: DesktopLyricsSnapshot? = null
    private var session = 0L
    private var revision = 0L
    private var generation = 0L
    private var lastSpec: OverlayInput? = null
    private fun changeControls(action: String, size: Int = controls.size) {
        controls = HostApi.Media.overlayControls(actionName = action, visible = controls.visible, editing = controls.editing, size = size)
    }
    private val hideControls = Runnable { changeControls("hide"); refresh() }

    fun setAccentColor(argb: Int?) { accent = argb ?: 0; refresh() }
    fun setStyle(size: Int, color: Long) {
        changeControls("resize", size)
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
        if (controls.timeout == 0) return
        val timeout = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q)
            context.getSystemService(AccessibilityManager::class.java).getRecommendedTimeoutMillis(controls.timeout,
                AccessibilityManager.FLAG_CONTENT_CONTROLS or AccessibilityManager.FLAG_CONTENT_TEXT or AccessibilityManager.FLAG_CONTENT_ICONS)
        else controls.timeout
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
                check(pending != 0L) { HostNotice.OverlayRead.text }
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
        OverlayNative.width(m.widthPixels, m.density)

    private fun refresh() {
        val handle = session.takeIf { it != 0L } ?: return
        val m = context.resources.displayMetrics
        val spec = OverlayInput(windowWidth(m), m.density.toDouble(), m.scaledDensity.toDouble(),
            controls.size, color, accent.toLong() and 0xffffffffL, controls.visible, controls.editing, handle, revision)
        if (lastSpec == spec) return
        lastSpec = spec
        preparation?.cancel()
        preparation = renderer.launch {
            var frameId = 0L
            try {
                val bytes = OverlayNative.prepare(handle, workflowJson.encodeToString(OverlayInput.serializer(), spec).encodeToByteArray())
                if (bytes.isEmpty()) return@launch
                val frame = workflowJson.decodeFromString(OverlayLayout.serializer(), bytes.decodeToString())
                frameId = frame.ID
                withContext(Dispatchers.Main.immediate) {
                    if (lastSpec == spec && Settings.canDrawOverlays(context)) {
                        install(frame)
                        frameId = 0
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                android.util.Log.w("Muses", HostNotice.OverlayUpdate.text, e)
                withContext(Dispatchers.Main.immediate) { hide() }
            } finally {
                if (frameId != 0L) OverlayNative.release(frameId)
            }
        }
    }

    private fun install(frame: OverlayLayout) {
        val metrics = context.resources.displayMetrics
        val width = frame.Width
        val height = frame.Height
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
            "toggle", "style" -> { changeControls(name); refresh() }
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

        fun bind(frame: OverlayLayout) {
            if (frameId != 0L) OverlayNative.release(frameId)
            frameId = frame.ID
            animated = frame.Animated
            val w = frame.Width
            val h = frame.Height
            if (!::bitmap.isInitialized || bitmap.width != w || bitmap.height != h) {
                bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
                pixels = ByteBuffer.allocateDirect(bitmap.byteCount)
            }
            removeAllViews()
            for (button in frame.Buttons) {
                val target = View(context).apply {
                    contentDescription = button.Label
                    isSelected = button.Selected
                    isFocusable = true
                    setOnClickListener { action(button.Action, button.Value) }
                }
                addView(target, FrameLayout.LayoutParams(button.W, button.H, Gravity.TOP or Gravity.LEFT).apply {
                    leftMargin = button.X
                    topMargin = button.Y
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
                    val screen = context.resources.displayMetrics
                    val position = OverlayNative.drag(moving, event.rawX - downX, event.rawY - downY,
                        slop, initialX, initialY, width, height, screen.widthPixels, screen.heightPixels)
                    if (position >= 0 && !moving) {
                        moving = true
                        val cancel = MotionEvent.obtain(event)
                        cancel.action = MotionEvent.ACTION_CANCEL
                        super.dispatchTouchEvent(cancel)
                        cancel.recycle()
                    }
                    if (moving) {
                        layout.x = (position ushr 32).toInt()
                        layout.y = position.toInt()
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
        lastSpec = null
        controls = controls.copy(visible = false, editing = false, timeout = 0)
    }
}
