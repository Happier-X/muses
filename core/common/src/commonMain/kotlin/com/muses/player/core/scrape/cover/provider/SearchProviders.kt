package com.muses.player.core.scrape.cover.provider

import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.GoCoverProvider
import com.muses.player.core.scrape.cover.OnlineCoverSource

class KwCoverProvider(http: ScrapeHttp) : GoCoverProvider(http, OnlineCoverSource.KW)
class KgCoverProvider(http: ScrapeHttp) : GoCoverProvider(http, OnlineCoverSource.KG)
class TxCoverProvider(http: ScrapeHttp) : GoCoverProvider(http, OnlineCoverSource.TX)
class WyCoverProvider(http: ScrapeHttp) : GoCoverProvider(http, OnlineCoverSource.WY)
class MgCoverProvider(http: ScrapeHttp) : GoCoverProvider(http, OnlineCoverSource.MG)
class ItunesCoverProvider(http: ScrapeHttp) : GoCoverProvider(http, OnlineCoverSource.ITUNES)

internal fun enlargeItunesArtworkUrl(url: String) = kotlinx.serialization.json.Json.decodeFromString<String>(
    com.muses.player.core.scrape.GoMetadata.call("artwork") { put("value", kotlinx.serialization.json.JsonPrimitive(url)) },
)
