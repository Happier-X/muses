package com.muses.player.feature.sources

import com.muses.player.core.lyrics.LibraryLyricMatch

enum class SearchCategory { ALL, LYRICS }

data class LibraryLyricsResults(
    val keyword: String = "",
    val loading: Boolean = false,
    val matches: List<LibraryLyricMatch> = emptyList(),
    val songsWithLyrics: Int = 0,
)
