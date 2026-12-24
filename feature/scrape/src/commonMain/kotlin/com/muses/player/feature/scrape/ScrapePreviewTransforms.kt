package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

internal inline fun <reified T> List<PreviewCandidate>.batchPart(cmd: String, crossinline args: JsonObjectBuilder.() -> Unit = {}): T =
    workflow("batch") {
        put("items", payload(this@batchPart))
        put("cmd", cmd)
        args()
    }

internal fun List<PreviewCandidate>.batch(cmd: String, args: JsonObjectBuilder.() -> Unit = {}): List<PreviewCandidate> =
    chunked(64).flatMap { part ->
        part.batchPart<List<PreviewCandidate>>(cmd, args).also { result ->
            check(result.size == part.size) { "未能完整更新预览，请重试" }
        }
    }

internal fun List<PreviewCandidate>.toggleChecked(songId: String): List<PreviewCandidate> =
    batch("toggle") { put("id", songId) }
internal fun List<PreviewCandidate>.setAllChecked(checked: Boolean): List<PreviewCandidate> =
    batch("all") { put("checked", checked) }
internal fun List<PreviewCandidate>.toggleField(songId: String, field: String): List<PreviewCandidate> =
    batch("toggleField") { put("id", songId); put("field", field) }
internal fun List<PreviewCandidate>.setAllFields(field: String, checked: Boolean): List<PreviewCandidate> =
    batch("setField") { put("checked", checked); put("field", field) }
internal fun List<PreviewCandidate>.selectFields(fields: Set<String>): List<PreviewCandidate> =
    batch("select") { put("fields", payload(fields)) }
internal fun List<PreviewCandidate>.updateItem(songId: String, title: String?, artist: String?, album: String?, lyrics: String? = null): List<PreviewCandidate> =
    batch("edit") {
        put("id", songId)
        put("title", title)
        put("artist", artist)
        put("album", album)
        put("lyrics", lyrics)
    }
