package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 生成每种任务变更的原子入口。大段歌词保存在 DataStore 事务中，避免随每次进度事件往返。
func transitions() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.download

import com.muses.player.core.download.DownloadQueueStore
import com.muses.player.core.model.download.*
import com.muses.player.core.scrape.HostApi

internal fun DownloadTask.summary() = copy(track = track.copy(lyrics = null), localLyrics = null)

internal class DownloadTransitions(private val store: DownloadQueueStore) {
    private suspend fun change(id: String, apply: (DownloadTask) -> DownloadTask) = store.update { rows ->
        rows.map { if (it.id == id) apply(it) else it }
    }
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
		var args []string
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
		}
		keep := "row.localLyrics"
		switch m.Command {
		case "complete":
			keep = "null"
		case "cached":
			params = append(params, "embedded: String?")
			keep = "embedded"
		}
		fmt.Fprintf(&b, `    suspend fun %s(%s) = change(id) { row ->
        HostApi.Download.%s(%s).copy(track = row.track, localLyrics = %s)
    }
`, m.Name, strings.Join(params, ", "), m.Name, strings.Join(args, ", "), keep)
	}
	return b.String() + "}\n"
}
