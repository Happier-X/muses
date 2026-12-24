package com.muses.player.core.scrape.editmeta

@kotlinx.serialization.Serializable
data class SourceDiagnosticResult(
    val target: SourceDiagnosticTarget,
    val status: SourceDiagnosticStatus,
    val elapsedMs: Long,
    val candidateCount: Int = 0,
    val failure: EditSourceFailure? = null,
    val imageChecked: Boolean = false,
)
