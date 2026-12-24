package com.muses.player.feature.scrape

import com.muses.player.core.scrape.editmeta.*

@kotlinx.serialization.Serializable
data class SourceDiagnosticsState(
    val query: EditCloudMetaQuery? = null,
    val sources: ScrapeSearchSources = ScrapeSearchSources(),
    val running: Boolean = false,
    val targets: List<SourceDiagnosticTarget> = emptyList(),
    val rows: List<SourceDiagnosticResult> = emptyList(),
    val error: String? = null,
)
