package com.muses.player.core.scrape

import com.muses.player.core.lyrics.fixture.GoLyricFixture
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class NativeApiTest : GoLyricFixture() {
    private fun withReply(reply: String, check: (JsonObject) -> Unit = {}, call: () -> Unit) {
        val original = GoMetadata.request
        try {
            GoMetadata.request = { bytes ->
                check(Json.parseToJsonElement(bytes.decodeToString()).jsonObject)
                reply.encodeToByteArray()
            }
            call()
        } finally {
            GoMetadata.request = original
        }
    }

    @Test fun typedValuesKeepNullAndCollectionSemantics() {
        withReply("""{"value":null}""", { request ->
            assertEquals(buildJsonObject {
                put("op", "downloadQueue")
                put("cmd", "lookup")
                put("id", "曲目\n甲")
                put("byTrack", false)
            }, request)
        }) {
            assertNull(NativeApi.queueLookup("曲目\n甲", false))
        }
        withReply("""{"extra":true,"value":["甲","乙","甲"]}""") {
            assertEquals(setOf("甲", "乙"), NativeApi.libraryVisible())
            assertEquals(listOf("甲", "乙", "甲"), NativeApi.libraryUntagged())
        }
    }

    @Test fun errorsAndMissingValuesDoNotBecomeEmptyResults() {
        for (reply in listOf("""{"error":"读写失败"}""", """{"value":null,"error":"读写失败"}""")) {
            withReply(reply) {
                assertEquals("读写失败", assertFailsWith<IllegalStateException> { NativeApi.queueNotification() }.message)
            }
        }
        withReply("{}") {
            assertFailsWith<IllegalStateException> { NativeApi.queueNotification() }
        }
        withReply("""{"value":{}}""") {
            assertFailsWith<SerializationException> { NativeApi.libraryUntagged() }
        }
    }
}
