package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// DataStore 负责原子编辑，允许写入的字段及方法由命令表限定。变更只在 edit 成功后通知。
func renderStores(files map[string]*bytes.Buffer) {
	file := func(name, pkg string) *bytes.Buffer {
		w := new(bytes.Buffer)
		files[name] = w
		fmt.Fprintf(w, `package com.muses.player.core.%s

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import com.muses.player.core.data.repository.*
import com.muses.player.core.data.store.platformNowIso
import com.muses.player.core.model.Song
import com.muses.player.core.model.playback.*
import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.*

`, pkg)
		return w
	}
	w := file("PlaybackStateRepository", "data.repository")
	w.WriteString(`class PlaybackStateRepository(private val dataStore: DataStore<Preferences>) {
    private suspend fun commit(block: (Preferences) -> JsonObject?) {
        dataStore.edit { row ->
            val patch = block(row) ?: return@edit
            if ("clear" in patch) row.remove(SavedData.snapshot)
`)
	for _, v := range contract.PlaybackFields {
		fmt.Fprintf(w, "            patch[%q]?.let { row[SavedData.%s] = it.toString() }\n", v.Key, v.Key)
	}
	w.WriteString(`        }
    }
    suspend fun saveTimeline(queue: List<String>, current: String?, index: Int, position: Long, config: PlayerConfig?) {
        dataStore.edit { row ->
            val patch = HostApi.Library.sessionTimeline(queue, current, index, position, config)
            row[SavedData.snapshot] = patch.getValue("snapshot")
            patch["config"]?.let { row[SavedData.config] = it }
        }
    }
    suspend fun clearSnapshot() { dataStore.edit { it.remove(SavedData.snapshot) } }
    suspend fun removeSongs(songIds: Set<String>) {
        if (songIds.isNotEmpty()) commit { HostApi.Library.sessionRemove(it[SavedData.snapshot], songIds) }
    }
`)
	for _, v := range contract.PlaybackFields {
		fmt.Fprintf(w, "    suspend fun read%s() = HostApi.Library.%s(dataStore.data.first()[SavedData.%s])%s\n", strings.ToUpper(v.Key[:1])+v.Key[1:], v.Reader, v.Key, v.Default)
	}
	for _, op := range contract.PlaybackSaves {
		var args, values []string
		for _, v := range contract.PlaybackFields {
			value := "null"
			if op.Field == "" || op.Field == v.Key {
				args = append(args, v.Key+": "+v.Type)
				value = v.Key
			}
			values = append(values, v.Key+" = "+value)
		}
		fmt.Fprintf(w, "    suspend fun write%s(%s) = commit { HostApi.Library.sessionSave(%s) }\n", op.Name, strings.Join(args, ", "), strings.Join(values, ", "))
	}
	w.WriteString(`}
fun PlaybackSnapshot.restoreOnlineSongs(recent: List<RecentPlayEntry> = emptyList()): List<Song> =
    HostApi.Library.listeningFlowRestore(items.map { it.songId }, onlineSongs, recent)
`)
	w = file("SettingsRepository", "data.repository")
	w.WriteString("class SettingsRepository(private val dataStore: DataStore<Preferences>) : SettingBindings(dataStore) {\n")
	for _, op := range contract.StringTransactions {
		var params []string
		var writes strings.Builder
		for _, f := range op.Fields {
			k, t, _ := strings.Cut(f, ":")
			value, opt := strings.CutSuffix(t, "?")
			if opt {
				params = append(params, value+": String? = null")
				fmt.Fprintf(&writes, "            %s?.let { row[SavedData.%s] = it }\n", value, k)
			} else {
				params = append(params, value+": String")
				fmt.Fprintf(&writes, "            row[SavedData.%s] = %s\n", k, value)
			}
		}
		ret := ""
		if op.Compare != "" {
			params = append([]string{"previous: String"}, params...)
			ret = ": Boolean"
		}
		fmt.Fprintf(w, "    suspend fun %s(%s)%s {\n", op.Name, strings.Join(params, ", "), ret)
		if ret != "" {
			w.WriteString("        var applied = false\n")
		}
		w.WriteString("        dataStore.edit { row ->\n")
		if ret != "" {
			fmt.Fprintf(w, "            if (row[SavedData.%s].orEmpty() != previous) return@edit\n            applied = true\n", op.Compare)
		}
		w.WriteString(writes.String() + "        }\n")
		if ret != "" {
			w.WriteString("        return applied\n")
		}
		w.WriteString("    }\n")
	}
	w.WriteString("}\n")
	w = file("QueueStores", "scrape.queue")
	w.WriteString(`abstract class ObservableStore(private val store: DataStore<Preferences>, private val key: Preferences.Key<String>) {
    private val updates = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val updated = updates.asSharedFlow()
    protected suspend fun raw() = store.data.first()[key]
    protected suspend fun mutate(plan: (String?) -> JsonElement?) {
        var changed = false
        store.edit { row ->
            val next = plan(row[key]) ?: return@edit
            row[key] = next.toString()
            changed = true
        }
        if (changed) updates.tryEmit(Unit)
    }
}

`)
	for _, field := range []string{"queue", "history"} {
		name := strings.ToUpper(field[:1]) + field[1:]
		fmt.Fprintf(w, "class Scrape%sStore(dataStore: DataStore<Preferences>,\n", name)
		if field == "queue" {
			w.WriteString("    private val existingSongIds: suspend () -> Set<String>,\n")
		}
		fmt.Fprintf(w, "    private val nowIso: () -> String = { platformNowIso() }) : ObservableStore(dataStore, SavedData.%s) {\n", field)
		if field == "queue" {
			w.WriteString(`    private suspend fun change(op: String, ids: Collection<String> = emptyList()): QueueChange {
        val input = payload(ids)
        lateinit var result: QueueChange
        mutate { raw ->
            result = HostApi.Library.scrapeQueue(op, raw, input, if (op == "add") nowIso() else null, null)
            result.save
        }
        return result
    }
    suspend fun contains(songId: String) = HostApi.Library.queueContains("contains", raw(), JsonNull, null, songId)
    suspend fun load() = change("keep", existingSongIds()).items
    suspend fun clear() { change("clear") }
`)
			for _, op := range contract.QueueEdits {
				typ := strings.ToUpper(op.Name[:1]) + op.Name[1:] + "Result"
				fmt.Fprintf(w, "    data class %s(val %s: Int)\n    suspend fun %s(songIds: List<String>) = %s(change(%q, songIds).count)\n", typ, op.Field, op.Name, typ, op.Operation)
			}
		} else {
			w.WriteString(`    suspend fun load() = HostApi.Library.historyRead(raw(), JsonNull, null, false)
    suspend fun append(entries: List<ScrapeHistoryEntry>) {
        if (entries.isNotEmpty()) mutate { HostApi.Library.scrapeHistory(it, payload(entries), nowIso(), false) }
    }
    suspend fun clear() = mutate { HostApi.Library.scrapeHistory(it, JsonNull, null, true) }
`)
		}
		w.WriteString("}\n")
	}
}
