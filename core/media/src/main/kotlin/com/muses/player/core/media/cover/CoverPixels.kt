package com.muses.player.core.media.cover

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.koin.core.context.GlobalContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.net.URL

data class CoverPixels(
    val pixels: IntArray,
    val width: Int,
    val height: Int,
)

/** 安卓解码：BitmapFactory 降采样到最长边不大于 192px 后取 ARGB 像素。 */
suspend fun decodeCoverPixels(coverUri: String): CoverPixels? = withContext(Dispatchers.IO) {
    runCatching {
        val directStream: (() -> InputStream?)? = when {
            coverUri.startsWith("content://") -> {
                val appContext: Context = GlobalContext.get().get()
                val uri = Uri.parse(coverUri)
                ({ appContext.contentResolver.openInputStream(uri) })
            }
            else -> null
        }

        var sampleSize = 1
        var bytes: ByteArray? = null
        if (directStream != null) {
            val bounds = BitmapFactory.Options().also { it.inJustDecodeBounds = true }
            directStream().use { BitmapFactory.decodeStream(it, null, bounds) }
            sampleSize = sampleFor(bounds.outWidth, bounds.outHeight)
        } else {
            bytes = when {
                coverUri.startsWith("http://") || coverUri.startsWith("https://") -> {
                    val connection = URL(coverUri).openConnection()
                    connection.connectTimeout = 5000
                    connection.readTimeout = 5000
                    connection.getInputStream().use { it.readBytesCapped() }
                }
                else -> {
                    val path = if (coverUri.startsWith("file://")) Uri.parse(coverUri).path else coverUri
                    val file = if (path != null) File(path) else return@runCatching null
                    if (!file.isFile || !file.canRead()) return@runCatching null
                    file.inputStream().use { it.readBytesCapped() }
                }
            }
            if (bytes.isEmpty()) return@runCatching null
            val bounds = BitmapFactory.Options().also { it.inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
            sampleSize = sampleFor(bounds.outWidth, bounds.outHeight)
        }

        val opts = BitmapFactory.Options().also {
            it.inSampleSize = sampleSize
            it.inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val bitmap = if (directStream != null) {
            directStream().use { BitmapFactory.decodeStream(it, null, opts) }
        } else {
            BitmapFactory.decodeByteArray(bytes, 0, bytes!!.size, opts)
        } ?: return@runCatching null

        try {
            val width = bitmap.width
            val height = bitmap.height
            if (width <= 0 || height <= 0) return@runCatching null
            val pixels = IntArray(width * height)
            bitmap.getPixels(pixels, 0, width, 0, 0, width, height)
            CoverPixels(pixels, width, height)
        } finally {
            if (!bitmap.isRecycled) bitmap.recycle()
        }
    }.getOrNull()
}

private fun sampleFor(w: Int, h: Int): Int {
    if (w <= 0 || h <= 0) return 1
    var sample = 1
    while (maxOf(w, h) / (sample * 2) >= 160) sample *= 2
    return sample
}

private fun InputStream.readBytesCapped(limit: Int = 8 * 1024 * 1024): ByteArray {
    val out = ByteArrayOutputStream()
    val buf = ByteArray(32 * 1024)
    var total = 0
    while (true) {
        val n = read(buf)
        if (n < 0) break
        total += n
        if (total > limit) break
        out.write(buf, 0, n)
    }
    return out.toByteArray()
}
