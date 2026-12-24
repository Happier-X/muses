package com.muses.player.core.data.log

import android.content.Context
import android.util.Log

internal object NativeErrorLog : ErrorLogStore {
    init { System.loadLibrary("mygoapp") }
    external fun restore(directory: ByteArray)
    private external fun record(error: Boolean, tag: ByteArray, message: ByteArray)
    external fun crash(message: ByteArray)

    override fun log(level: ErrorLogStore.Level, tag: String, message: String, throwable: Throwable?) {
        val text = if (throwable == null) message else "$message\n${throwable.stackTraceToString()}"
        record(level == ErrorLogStore.Level.ERROR, tag.encodeToByteArray(), text.encodeToByteArray())
    }
}

object CrashHandler {
    fun install(context: Context) {
        try {
            NativeErrorLog.restore(context.filesDir.absolutePath.encodeToByteArray())
            attach { NativeErrorLog.crash(it) }
        } catch (e: Throwable) {
            Log.w("CrashHandler", "安装异常处理器失败", e)
        }
    }

    internal fun attach(save: (ByteArray) -> Unit) {
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            runCatching {
                val message = error.message ?: error.javaClass.name
                save("未捕获异常：$message\n${error.stackTraceToString()}".encodeToByteArray())
            }
            previous?.uncaughtException(thread, error) ?: Runtime.getRuntime().exit(2)
        }
    }
}
