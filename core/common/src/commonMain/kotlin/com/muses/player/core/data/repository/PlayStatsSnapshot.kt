package com.muses.player.core.data.repository

import com.muses.player.core.model.online.OnlineTrackRef
import kotlin.random.Random
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

private val repositoryEpoch = Random.nextLong()

fun repositoryRevisionToken(revision: Long): String = "$repositoryEpoch:$revision"

suspend fun StateFlow<Long>.awaitRepositoryRevision(after: String?): String? {
    val revision = if (after == null) value else withTimeoutOrNull(20_000L) {
        first { repositoryRevisionToken(it) != after }
    } ?: return null
    return repositoryRevisionToken(revision)
}

/** 只传界面需要的快照字段，在线引用、歌词和封面路径不离开仓库。 */
suspend fun RecentPlaysRepository.historyData(
    after: String?,
    onCovers: (Map<String, String>) -> Unit = {},
): JsonObject {
    val revision = updated.awaitRepositoryRevision(after)
        ?: return buildJsonObject { put("revision", after) }
    val entries = load()
    onCovers(entries.mapNotNull { row -> row.coverUri?.let { row.songId to it } }.toMap())
    return buildJsonObject {
        put("revision", revision)
        putJsonArray("entries") {
            for (entry in entries) add(buildJsonObject {
                put("songId", entry.songId)
                put("title", entry.title)
                put("subtitle", entry.subtitle)
                put("playedAt", entry.playedAt)
                put("hasCover", !entry.coverUri.isNullOrBlank())
            })
        }
    }
}

suspend fun PlayStatsRepository.statisticsData(
    after: String?,
    onCovers: (Map<String, String>) -> Unit = {},
): JsonObject {
    val revision = updated.awaitRepositoryRevision(after)
        ?: return buildJsonObject { put("revision", after) }
    val devices = contributions()
    val covers = mutableMapOf<String, String>()
    val result = buildJsonObject {
        put("revision", revision)
        putJsonArray("devices") {
            for (stats in devices) add(buildJsonObject {
                put("totalListenMs", stats.totalListenMs)
                put("totalPlayCount", stats.totalPlayCount)
                put("days", Json.encodeToJsonElement(stats.days))
                putJsonArray("songs") {
                    for (row in stats.songs.values) add(buildJsonObject {
                        put("songId", row.songId)
                        put("title", row.title)
                        put("subtitle", row.subtitle)
                        put("playCount", row.playCount)
                        put("hasCover", !row.coverUri.isNullOrBlank())
                        if (row.coverUri != null) covers[row.songId] = row.coverUri else covers.remove(row.songId)
                    })
                }
            })
        }
    }
    onCovers(covers)
    return result
}

suspend fun FavoriteSongsStore.favoriteData(identityOnly: Boolean = false): JsonObject {
    val saved = selections()
    return buildJsonObject {
        putJsonArray("selections") {
            for (selection in saved) {
                val track = selection.track
                if (!selection.liked || OnlineTrackRef.parse(track.reference) == null) continue
                add(buildJsonObject {
                    put("id", track.id)
                    put("title", track.title)
                    put("artist", track.artist)
                    if (!identityOnly) {
                        put("album", track.album)
                        put("durationMs", track.durationMs)
                        put("hasCover", !track.coverUri.isNullOrBlank())
                    }
                })
            }
        }
    }
}
