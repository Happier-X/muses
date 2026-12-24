package com.muses.player.core.model.download

import com.muses.player.core.model.Song
import com.muses.player.core.model.SourceType
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*

fun DownloadTrack.toSong() = Song(id, sourceId, reference, title, artist, album, durationMs,
    durationMs / 1000, coverUri, lyrics, sourceType = SourceType.ONLINE)

fun Song.downloadTrack() = DownloadTrack(id, sourceId, path, title, artist, album, durationMs, coverUri, lyrics)

fun downloadBaseName(track: DownloadTrack): String = HostApi.Download.destinationName(title = track.title, artist = track.artist)
