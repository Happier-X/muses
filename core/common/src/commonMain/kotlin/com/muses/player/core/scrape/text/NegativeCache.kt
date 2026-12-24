package com.muses.player.core.scrape.text

import com.muses.player.core.scrape.hostAttempt

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

class NegativeCache(internal val now: () -> Long = ::platformNowMs) {
    internal val scope = java.util.UUID.randomUUID().toString()

    internal fun size(): Int = hostResult(HostApi.Search.negativeCache(scope = scope, cmd = "size", id = null, now = null, query = null))
    internal fun remove(songId: String) {
        HostApi.Search.negativeCache(scope = scope, cmd = "remove", id = songId, now = null, query = null)
    }

    internal suspend fun <P, T> search(
        songId: String, query: String, providers: List<P>,
        failed: (Boolean) -> T, lookup: suspend (P) -> T?,
    ): T {
        var network = false
        for (provider in providers) {
            hostAttempt({ lookup(provider)?.let { return it } }) { _ -> network = true }
        }
        if (!network) HostApi.Search.negativeCache(scope = scope, cmd = "miss", id = songId, now = now(), query = query)
        return failed(network)
    }
}
