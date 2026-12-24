package com.muses.player.core.model.download

import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult
import kotlinx.serialization.json.*

fun DownloadTrack.toSong() = Song(id, sourceId, reference, title, artist, album, durationMs,
    durationMs / 1000, coverUri, lyrics, sourceType = SourceType.ONLINE)

fun Song.downloadTrack() = DownloadTrack(id, sourceId, path, title, artist, album, durationMs, coverUri, lyrics)

fun downloadBaseName(track: DownloadTrack): String = hostResult(HostApi.destinationName(title = track.title, artist = track.artist))
