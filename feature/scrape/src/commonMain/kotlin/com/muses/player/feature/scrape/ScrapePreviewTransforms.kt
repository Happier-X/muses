package com.muses.player.feature.scrape

import kotlinx.serialization.json.*

internal fun List<PreviewCandidate>.batch(action: String, args: JsonObjectBuilder.() -> Unit) =
    applyPreview(buildJsonObject { put("action", action); args() })
