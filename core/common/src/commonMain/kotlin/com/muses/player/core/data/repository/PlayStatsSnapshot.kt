package com.muses.player.core.data.repository

import kotlin.random.Random
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

private val repositoryEpoch = Random.nextLong()

fun repositoryRevisionToken(revision: Long): String = "$repositoryEpoch:$revision"

suspend fun StateFlow<Long>.awaitRepositoryRevision(after: String?): String? {
    val revision = if (after == null) value else withTimeoutOrNull(20_000L) {
        first { repositoryRevisionToken(it) != after }
    } ?: return null
    return repositoryRevisionToken(revision)
}

/** 等待统计仓库写入，超时只返回当前版本，供客户端继续等待。 */
suspend fun PlayStatsRepository.clientStatistics(
    after: String?,
    onTopSongs: (List<SongPlayStat>) -> Unit = {},
): JsonObject {
    val revision = updated.awaitRepositoryRevision(after)
        ?: return buildJsonObject { put("revision", after) }
    val stats = load()
    val top = stats.topSongs()
    onTopSongs(top)
    return buildJsonObject {
        put("revision", revision)
        stats.clientSnapshot(top).forEach { (key, value) -> put(key, value) }
    }
}

/** 供 MyGo 统计页读取的快照，榜单沿用原统计页的排序和条数。 */
fun PlayStats.clientSnapshot(top: List<SongPlayStat> = topSongs()): JsonObject = buildJsonObject {
    put("totalListenMs", totalListenMs)
    put("totalPlayCount", totalPlayCount)
    put("earliestMonth", earliestMonth)
    putJsonObject("days") {
        for ((date, stat) in days) {
            putJsonObject(date) {
                put("listenMs", stat.listenMs)
                put("playCount", stat.playCount)
            }
        }
    }
    putJsonArray("topSongs") {
        for (song in top) add(buildJsonObject {
            put("songId", song.songId)
            put("title", song.title)
            put("subtitle", song.subtitle)
            put("playCount", song.playCount)
            put("hasCover", !song.coverUri.isNullOrBlank())
        })
    }
}
