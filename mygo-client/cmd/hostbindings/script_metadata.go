package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func scriptMetadata() string {
	var b, adapter strings.Builder
	b.WriteString(`package com.muses.player.core.lxsdk

import com.muses.player.core.scrape.hostOptional
import com.muses.player.core.model.online.*

abstract class ScriptMetadata {
    protected abstract suspend fun <T> routeToEngine(platform: String, action: LxAction, what: String,
        call: suspend (LxScriptEngine) -> T): T
`)
	adapter.WriteString(`class LxOnlineMetadataResolver(private val repository: LxScriptRepository) : OnlineTrackMetadataResolver {
`)
	for _, op := range contract.ScriptMethods {
		var call, port, label, convert, filter string
		switch op.Key {
		case "musicUrl":
			continue
		case "pic":
			call, port, label, convert, filter = "resolveCover", "resolveCover", "封面", ".url", ".takeIf { it.isNotBlank() }"
		case "lyric":
			call, port, label, filter = "resolveLyric", "resolveLyrics", "歌词", ".takeUnless { it.isEmpty }"
		default:
			panic(op.Key)
		}
		fmt.Fprintf(&b, `    suspend fun %s(platform: String, musicInfoJson: String) =
        routeToEngine(platform, LxAction.%s, %q) { it.%s(platform, musicInfoJson)%s }
`, call, op.Action, label, op.Method, convert)
		fmt.Fprintf(&adapter, `    override suspend fun %s(ref: OnlineTrackRef) = hostOptional {
        repository.%s(ref.platform, ref.musicInfoJson)%s
    }
`, port, call, filter)
	}
	return b.String() + "}\n\n" + adapter.String() + "}\n"
}
