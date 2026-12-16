package com.muses.player.core.data.log

suspend fun ErrorLogStore.dumpWithVersion(versionName: String): String? {
    val body = dump() ?: return null
    val time = formatLogTime(System.currentTimeMillis(), "yyyy-MM-dd HH:mm")
    return "[Muses 错误日志] v$versionName @ $time\n$body"
}
