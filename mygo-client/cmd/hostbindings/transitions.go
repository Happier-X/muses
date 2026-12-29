package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 生成每种任务变更的原子入口。文件队列只传本次操作参数，旧队列按原事务更新。
func transitions() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.download

import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.model.download.*
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.JsonPrimitive

internal fun DownloadTask.summary() = copy(track = track.copy(lyrics = null), localLyrics = null)

internal class DownloadTransitions(private val store: DownloadQueueStore) {
`)
	names := map[reflect.Type]string{}
	for _, v := range contract.Models {
		names[reflect.TypeOf(v.Value)] = v.Package
	}
	for _, m := range contract.Methods {
		if m.Stage != "taskFlow" || m.Result != reflect.TypeFor[contract.DownloadTask]() {
			continue
		}
		params := []string{"id: String"}
		var args, fields []string
		for _, a := range m.Params() {
			if a.Key == "task" {
				args = append(args, "row.summary()")
				continue
			}
			typ := types[a.Kind]
			if t := contract.Inputs[m.Name+"."+a.Key]; t != nil {
				typ = fieldType(t, false, "", names)
			} else if !a.Required {
				typ += "?"
			}
			params = append(params, a.Key+": "+typ)
			args = append(args, a.Key)
			encode := "JsonPrimitive"
			if a.Kind == "j" {
				encode = "payload"
			}
			fields = append(fields, fmt.Sprintf("put(%q, %s(%s))", a.Key, encode, a.Key))
		}
		keep, embedded := "row.localLyrics", "null"
		switch m.Command {
		case "complete", "rejectAudio":
			keep = "null"
		case "cached":
			params = append(params, "embedded: String?")
			keep, embedded = "embedded", "embedded"
		}
		fmt.Fprintf(&b, `    suspend fun %s(%s) = store.execute(id, %q, %s,
        { buildJsonObject { %s } }) { row ->
        HostApi.Download.%s(%s).copy(track = row.track, localLyrics = %s)
    }
`, m.Name, strings.Join(params, ", "), m.ID(), embedded, strings.Join(fields, "; "), m.Name, strings.Join(args, ", "), keep)
	}
	return b.String() + "}\n"
}
