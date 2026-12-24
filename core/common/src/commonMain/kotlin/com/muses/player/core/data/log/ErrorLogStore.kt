package com.muses.player.core.data.log

/** 平台事件入口，缓冲、恢复和导出由 MyGo 处理。 */
interface ErrorLogStore {
    enum class Level { WARN, ERROR }
    fun log(level: Level, tag: String, message: String, throwable: Throwable? = null)
}
