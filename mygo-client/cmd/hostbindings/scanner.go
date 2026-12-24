package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func scanBindings() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.core.media.scanner

import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import org.jaudiotagger.audio.AudioHeader
import org.jaudiotagger.tag.*
import org.json.JSONObject

internal fun AudioHeader?.scanHeader() = JSONObject().also { out ->
    val header = this ?: return@also
`)
	for _, f := range contract.AudioHeaderFields {
		k := f.Key
		switch k {
		case "codec":
			continue
		case "bitDepth":
			k = "bits"
		case "bitrate":
			k = "bitrateKbps"
		}
		fmt.Fprintf(&b, "    runCatching { out.put(%q, header.%s) }\n", k, f.Getter)
	}
	b.WriteString(`}

internal fun Tag.standardText() = buildJsonObject {
`)
	for _, key := range contract.TagFields {
		name := strings.ToUpper(key)
		fmt.Fprintf(&b, "    put(%q, runCatching { getFirst(FieldKey.%s) }.getOrNull())\n", name, name)
	}
	return b.String() + "}\n"
}
