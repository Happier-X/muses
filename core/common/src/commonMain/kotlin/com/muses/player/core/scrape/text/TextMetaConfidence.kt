package com.muses.player.core.scrape.text

import com.muses.player.core.model.scrape.MatchConfidence
import com.muses.player.core.model.scrape.OnlineTextQuery

fun classifyTextMetaConfidence(hitTitle: String?, hitArtist: String?, queryTitle: String?, queryArtist: String?): MatchConfidence {
    val high: Boolean = match("confidence", OnlineTextNeedQuery(queryTitle, queryArtist),
        com.muses.player.core.model.scrape.TextMetaHit(hitTitle, hitArtist, source = com.muses.player.core.model.scrape.OnlineTextSource.WY))
    return if (high) MatchConfidence.HIGH else MatchConfidence.LOW
}

fun classifyTextMetaConfidence(
    hit: com.muses.player.core.model.scrape.TextMetaHit,
    query: OnlineTextQuery,
): MatchConfidence = classifyTextMetaConfidence(
    hitTitle = hit.title,
    hitArtist = hit.artist,
    queryTitle = query.title,
    queryArtist = query.artist,
)
