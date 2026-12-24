package com.muses.player.core.scrape.text.provider

import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.GoTextProvider
import com.muses.player.core.model.scrape.OnlineTextSource

class KwProvider(http: ScrapeHttp) : GoTextProvider(http, OnlineTextSource.KW)
class KgProvider(http: ScrapeHttp) : GoTextProvider(http, OnlineTextSource.KG)
class TxProvider(http: ScrapeHttp) : GoTextProvider(http, OnlineTextSource.TX)
class WyProvider(http: ScrapeHttp) : GoTextProvider(http, OnlineTextSource.WY)
class MgProvider(http: ScrapeHttp) : GoTextProvider(http, OnlineTextSource.MG)

expect fun urlEncode(value: String): String
