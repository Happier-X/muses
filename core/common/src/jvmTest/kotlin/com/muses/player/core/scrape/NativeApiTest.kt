package com.muses.player.core.scrape

import com.muses.player.core.data.repository.GoLibrary
import com.muses.player.core.download.DownloadScheduler
import com.muses.player.core.lyrics.fixture.GoLyricFixture
import com.muses.player.core.model.Song
import java.io.File
import kotlinx.coroutines.runBlocking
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

    @Test fun 集合参数保留顺序空值和特殊字符() {
        val ids = listOf("中文🎶", "引号\"和换行\n", "null", "[1,2]", "中文🎶")
        withReply("[]", { request ->
            val args = request.getValue("arguments").jsonObject
            assertEquals(payload(ids), args["items"])
            assertEquals(JsonArray(emptyList()), args["known"])
        }) {
            assertEquals(emptyList(), HostApi.Library.queueChanges("append", ids, emptyList()))
        }
        for (saved in listOf(null, emptyList(), listOf(false, true))) {
            withReply("null", { request ->
                assertEquals(payload(saved), request.getValue("arguments").jsonObject.getValue("saved"))
            }) {
                assertNull(HostApi.Batch.batchProgressPending(null, saved))
            }
        }
        val online = mapOf("键\n" to """{"id":"甲"}""", "空" to "")
        withReply("""{"value":[]}""", { request ->
            assertEquals(payload(ids), request["ids"])
            assertEquals(payload(online), request["online"])
            assertEquals(buildJsonObject {}, request["saved"])
        }) {
            assertEquals(emptyList(), NativeApi.libraryPlayback(ids, online, emptyMap(), null, false))
        }
    }

    @Test fun 下载查重一次请求只传歌曲身份和音质() {
        val song = Song("online:1", "online", "不传路径", "歌曲", "歌手", lyrics = "不传歌词")
        var calls = 0
        val prompt = """{"id":"提示","title":"歌曲","quality":"flac","count":7,"songIds":["a","b","c","d","e"]}"""
        withReply("""{"value":$prompt}""", { request ->
            calls++
            assertEquals(buildJsonObject {
                put("op", "libraryRepository")
                put("cmd", "duplicatePrompt")
                put("id", song.id)
                put("title", song.title)
                put("artist", song.artist)
                put("quality", "flac")
            }, request)
        }) {
            val got = runBlocking { GoLibrary.duplicatePrompt(song, "flac") }
            assertEquals(Json.parseToJsonElement(prompt), payload(got))
            assertEquals(1, calls)
        }
        withReply("""{"value":null}""") {
            assertNull(runBlocking { GoLibrary.duplicatePrompt(song, "flac") })
        }
    }

    @Test fun 超限下载按编号读取到目标行即停止() {
        val file = File.createTempFile("queue", ".json")
        try {
            // 末项包含当前宿主未知的字段，选中前面的任务时无需还原它。
            file.writeText("""[
                {"id":"a","track":{"id":"1","sourceId":"s","reference":"r","title":"甲"}},
                {"id":"b","track":{"id":"2","sourceId":"s","reference":"r","title":"乙","lyrics":"原歌词"}},
                {"id":"c","track":{"id":"3","sourceId":"s","reference":"r","title":"丙"},"future":true}
            ]""")
            withReply("""{"value":{"fileId":"b"}}""") {
                val step = DownloadScheduler(file).next(emptyList(), false)
                assertEquals("b", step.task?.id)
                assertEquals("原歌词", step.task?.track?.lyrics)
            }
            withReply("""{"value":{"fileId":"missing"}}""") {
                file.writeText("[]")
                assertFailsWith<NoSuchElementException> { DownloadScheduler(file).next(emptyList(), false) }
            }
        } finally {
            file.delete()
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
