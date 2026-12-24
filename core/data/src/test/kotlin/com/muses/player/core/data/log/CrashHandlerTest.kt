package com.muses.player.core.data.log

import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class CrashHandlerTest {
    @Test fun 崩溃保存失败也必须委托系统处理器() {
        val original = Thread.getDefaultUncaughtExceptionHandler()
        var delegated: Throwable? = null
        var text = ""
        try {
            Thread.setDefaultUncaughtExceptionHandler { _, error -> delegated = error }
            CrashHandler.attach { text = it.decodeToString(); error("模拟保存失败") }
            val crash = IllegalStateException("测试")
            Thread.getDefaultUncaughtExceptionHandler()!!.uncaughtException(Thread.currentThread(), crash)
            assertSame(crash, delegated)
            assertTrue(text.startsWith("未捕获异常：测试\n"))
            assertTrue(text.contains("IllegalStateException: 测试"))
        } finally {
            Thread.setDefaultUncaughtExceptionHandler(original)
        }
    }
}
