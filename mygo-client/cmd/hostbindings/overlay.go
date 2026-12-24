package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func overlayBindings() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.core.media.playback

import android.content.Context
import android.view.*
import android.widget.FrameLayout
import com.muses.player.core.scrape.*

@JvmInline internal value class TouchResult(private val bits: Long) {
    val x get() = (bits ushr 24).toInt() and 0xffffff
    val y get() = bits.toInt() and 0xffffff
`)
	for _, v := range contract.TouchActions {
		fmt.Fprintf(&b, "    val %s get() = (bits ushr 48).toInt() and %d != 0\n", v.Name, v.Flag)
	}
	b.WriteString(`}

internal abstract class OverlayView(context: Context) : FrameLayout(context) {
    private val slop = ViewConfiguration.get(context).scaledTouchSlop
    private val input = lazy { OverlayNative.gesture() }
    fun releaseInput() { if (input.isInitialized()) OverlayNative.release(input.value) }

    protected fun handle(event: MotionEvent, layout: WindowManager.LayoutParams): TouchResult {
        val bounds = resources.displayMetrics
        val result = TouchResult(OverlayNative.touch(input.value, event.actionMasked, event.rawX, event.rawY,
            slop, layout.x, layout.y, width, height, bounds.widthPixels, bounds.heightPixels))
        if (result.cancel) {
            val copy = MotionEvent.obtain(event)
            try {
                copy.action = MotionEvent.ACTION_CANCEL
                super.dispatchTouchEvent(copy)
            } finally { copy.recycle() }
        }
        if (result.forward) super.dispatchTouchEvent(event)
        return result
    }

    protected fun bindControls(layout: OverlayLayout, invoke: (String, Long) -> Unit) {
        removeAllViews()
        layout.Buttons.forEach { item ->
            val button = View(context)
`)
	for _, p := range []struct{ target, source string }{{"contentDescription", "Label"}, {"isSelected", "Selected"}} {
		fmt.Fprintf(&b, "            button.%s = item.%s\n", p.target, p.source)
	}
	b.WriteString(`            button.isFocusable = true
            button.setOnClickListener { invoke(item.Action, item.Value) }
            val box = LayoutParams(item.W, item.H, Gravity.TOP or Gravity.LEFT)
            box.setMargins(item.X, item.Y, 0, 0)
            addView(button, box)
        }
    }
}
`)
	return b.String()
}
