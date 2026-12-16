package com.muses.player.core.data.repository

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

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
