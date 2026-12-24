package com.muses.player.core.data.store

/**
 * P2b-S2 平台时钟（ScrapeQueueStore/ScrapeHistoryStore 的 nowIso 默认值供给）。
 * commonMain 无 java.time；androidMain/jvmMain 均有 JDK，用真实实现。
 */
expect fun platformNowIso(): String

/**
 * 毫秒时钟，供请求退避、缓存过期和限流使用。
 * commonMain 无 System.currentTimeMillis；双端 actual 均为 JDK 真实时间。
 */
expect fun platformNowMs(): Long

/**
 * U17 单调时钟（歌词渲染锚点计时用，墙钟回拨不影响节奏）：
 * android = SystemClock.elapsedRealtime()；jvm = System.nanoTime()/1e6。
 */
expect fun platformMonotonicMs(): Long
