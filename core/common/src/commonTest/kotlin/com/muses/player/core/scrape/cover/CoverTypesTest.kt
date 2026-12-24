package com.muses.player.core.scrape.cover

import kotlin.test.Test
import kotlin.test.assertEquals

// 规格 = src/features/cover/types.ts 类型定义与 wire 值

class CoverTypesTest {

    @Test
    fun `wire值对齐Web字符串`() {
        assertEquals("itunes", OnlineCoverSource.ITUNES.wire)
        assertEquals("kw", OnlineCoverSource.KW.wire)
        assertEquals("mg", OnlineCoverSource.MG.wire)
        assertEquals("kg", OnlineCoverSource.KG.wire)
        assertEquals("tx", OnlineCoverSource.TX.wire)
        assertEquals("wy", OnlineCoverSource.WY.wire)

        assertEquals("no-match", OnlineCoverMatchFailReason.NO_MATCH.wire)
        assertEquals("network", OnlineCoverMatchFailReason.NETWORK.wire)
        assertEquals("aborted", OnlineCoverMatchFailReason.ABORTED.wire)
    }
}
