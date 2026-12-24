package com.muses.player.core.scrape.text

import com.muses.player.core.data.store.platformNowMs
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult
import kotlinx.coroutines.CancellationException

class NegativeCache(internal val now: () -> Long = ::platformNowMs) {
    internal val scope = java.util.UUID.randomUUID().toString()

    internal fun size(): Int = hostResult(HostApi.negativeCache(scope, "size", null, null, null))
    internal fun remove(songId: String) {
        HostApi.negativeCache(scope, "remove", songId, null, null)
    }

    internal suspend fun <P, T> search(
        songId: String, query: String, providers: List<P>,
        failed: (Boolean) -> T, lookup: suspend (P) -> T?,
    ): T {
        var network = false
        for (provider in providers) {
            try { lookup(provider)?.let { return it } }
            catch (e: CancellationException) { throw e }
            catch (_: Exception) { network = true }
        }
        if (!network) HostApi.negativeCache(scope, "miss", songId, now(), query)
        return failed(network)
    }
}
