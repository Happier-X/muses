package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func snapshotCodec() string {
	var w strings.Builder
	fmt.Fprintf(&w, `package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.*
import com.muses.player.core.model.scrape.*
import kotlinx.serialization.json.*

object WritebackJson {
    private val json = Json { encodeDefaults = true; explicitNulls = false }
    private const val limit = %d
    private class Format(val stage: String, val key: String) {
        fun convert(doc: JsonObject, encoding: Boolean): JsonObject {
            val rows = doc.getValue(key).jsonArray
            val input = buildJsonObject {
                put("op", "metadata")
                put("action", "writeback")
                put("stage", stage)
                put("document", doc)
                put("encode", encoding)
            }.toString().encodeToByteArray()
            if (input.size <= limit || rows.size < 2) {
                val raw = GoMetadata.request(input).decodeToString()
                check(raw.startsWith("{")) { HostNotice.SnapshotFormat.text }
                return json.parseToJsonElement(raw).jsonObject
            }
            val half = (rows.size + 1) / 2
            fun slice(from: Int, to: Int) = convert(JsonObject(doc + (key to JsonArray(rows.subList(from, to)))), encoding)
            val left = slice(0, half)
            val right = slice(half, rows.size)
            return JsonObject(left + (key to JsonArray(left.getValue(key).jsonArray + right.getValue(key).jsonArray)))
        }

        inline fun <reified T> encode(value: T) = convert(json.encodeToJsonElement(value).jsonObject, true).toString()
        inline fun <reified T> decode(raw: String?): T? {
            if (raw.isNullOrEmpty()) return null
            val doc = runCatching { json.parseToJsonElement(raw) }.getOrNull() as? JsonObject ?: return null
            if (doc[key] !is JsonArray) return null
            // 不能将桥接失败当作空快照，否则后续事务会覆盖历史。
            return json.decodeFromJsonElement<T>(convert(doc, false))
        }
    }
`, contract.SnapshotLimit)
	for _, s := range contract.Snapshots {
		n := strings.ToUpper(s.Stage[:1]) + s.Stage[1:]
		fmt.Fprintf(&w, "    private val %sFormat = Format(%q, %q)\n", s.Stage, s.Stage, s.Rows)
		fmt.Fprintf(&w, "    fun encode%s(%s: %s) = %sFormat.encode(%s)\n", n, s.Param, s.Model, s.Stage, s.Param)
		fmt.Fprintf(&w, "    fun decode%s(raw: String?) = %sFormat.decode<%s>(raw)\n", n, s.Stage, s.Model)
	}
	return w.String() + "}\n"
}
