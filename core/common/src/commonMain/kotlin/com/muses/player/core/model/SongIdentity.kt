package com.muses.player.core.model

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

private fun Song.identity() = buildJsonObject {
    put("id", id)
    put("title", title)
    put("artist", artist)
}

fun Song.matchingTracks(items: List<Song>): List<Song> = items.chunked(512).flatMap { rows ->
    val matches = hostResult<List<Int>>(HostApi.duplicates(song = identity(), items = JsonArray(rows.map { it.identity() })))
    matches.map(rows::get)
}

fun sameSong(left: Song, right: Song) = left.id == right.id || left.matchingTracks(listOf(right)).isNotEmpty()
