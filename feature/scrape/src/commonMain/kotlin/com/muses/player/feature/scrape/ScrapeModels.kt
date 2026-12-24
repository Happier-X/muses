package com.muses.player.feature.scrape

import com.muses.player.core.scrape.*

fun PreviewCandidate.resolvedTitle(): String? = editTitle ?: matchedTitle
fun PreviewCandidate.resolvedArtist(): String? = editArtist ?: matchedArtist
fun PreviewCandidate.resolvedAlbum(): String? = editAlbum ?: matchedAlbum
fun PreviewCandidate.resolvedLyrics(): String? = editLyrics ?: matchedLyrics
fun PreviewCandidate.hasLyricsChange(): Boolean = !resolvedLyrics().isNullOrBlank()

/** 只允许选择确实存在的新值，空候选不能产生无效写回。 */
fun PreviewCandidate.availableFields(): Set<String> = HostApi.Review.reviewAvailable(payload(this))
