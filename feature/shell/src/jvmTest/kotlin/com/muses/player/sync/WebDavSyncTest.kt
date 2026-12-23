package com.muses.player.sync

import com.muses.player.core.data.repository.PlayStats
import com.muses.player.core.data.repository.mergePlayStats
import kotlin.test.Test
import kotlin.test.assertEquals

class WebDavSyncTest {
    @Test fun statsOverflowCannotBecomeNegative() {
        val contribution = PlayStats(totalListenMs = Long.MAX_VALUE, totalPlayCount = Int.MAX_VALUE)
        val result = mergePlayStats(listOf(contribution, contribution))
        assertEquals(Long.MAX_VALUE, result.totalListenMs)
        assertEquals(Int.MAX_VALUE, result.totalPlayCount)
    }
}
