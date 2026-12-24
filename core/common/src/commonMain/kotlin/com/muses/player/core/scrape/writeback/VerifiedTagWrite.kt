package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.workflow
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.*

import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.scrape.ports.TagPort
import java.io.File

/** 写入后回读核验，不能仅凭标签库返回成功就宣称文件已保存。 */
fun TagPort.writeAndVerify(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
    workflow<FileWriteResult?>("tagPlan") {
        put("cmd", "before")
        put("changes", payload(changes))
        put("cover", coverBytes?.isNotEmpty() == true)
    }?.let { return it }
    val result = writeTags(file, changes, coverBytes)
    if (!result.ok) return result
    return verifyTags(file, changes, coverBytes)
}

fun TagPort.verifyTags(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
    val actual = readTags(file)
    return workflow("tagPlan") {
        put("cmd", "verify")
        put("changes", payload(changes))
        actual?.let { put("actual", payload(mapOf("title" to it.title, "artist" to it.artist, "album" to it.album, "lyrics" to it.lyrics))) }
        put("hasCover", actual?.cover?.isNotEmpty() == true)
        put("matches", coverBytes?.isNotEmpty() != true || actual?.cover.contentEquals(coverBytes))
    }
}
