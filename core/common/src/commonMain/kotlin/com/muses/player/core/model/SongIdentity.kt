package com.muses.player.core.model

import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

private fun Song.identity() = buildJsonObject {
    put("id", id)
    put("title", title)
    put("artist", artist)
}

fun Song.matchingTracks(items: List<Song>): List<Song> = items.chunked(512).flatMap { rows ->
    val matches = HostApi.duplicates(song = identity(), items = JsonArray(rows.map { it.identity() }))
    matches.map(rows::get)
}
