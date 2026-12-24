package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
)

func renderStorage(files map[string]*bytes.Buffer) {
	w := &bytes.Buffer{}
	files["SavedData"] = w
	w.WriteString(`package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.Json
import kotlinx.serialization.encodeToString

class SavedField<T>(val key: Preferences.Key<String>, private val decode: (String?) -> T, private val encode: (T) -> String?) {
    fun read(row: Preferences) = decode(row[key])
    fun write(row: MutablePreferences, value: T) {
        val raw = encode(value)
        if (raw == null) row.remove(key) else row[key] = raw
    }
    fun observe(store: DataStore<Preferences>) = store.data.map(::read)
    suspend fun load(store: DataStore<Preferences>) = read(store.data.first())
    suspend fun save(store: DataStore<Preferences>, value: T) { store.edit { write(it, value) } }
    suspend fun update(store: DataStore<Preferences>, change: (T) -> T) {
        store.edit { write(it, change(read(it))) }
    }
    suspend fun <R> transact(store: DataStore<Preferences>, plan: (Preferences, T) -> Pair<T?, R>): R {
        var outcome: Pair<T?, R>? = null
        store.edit { row ->
            val result = plan(row, read(row))
            result.first?.let { write(row, it) }
            outcome = result
        }
        return checkNotNull(outcome).second
    }
    suspend fun replace(store: DataStore<Preferences>, expected: T, value: T): Boolean {
        var changed = false
        store.edit { if (read(it) == expected) { write(it, value); changed = true } }
        return changed
    }
}

object SavedData {
    private val json = Json { ignoreUnknownKeys = true }
`)
	names := map[reflect.Type]string{}
	for _, m := range contract.Models {
		names[reflect.TypeOf(m.Value)] = m.Package
	}
	seen := map[string]bool{}
	for _, f := range contract.Storage {
		if seen[f.Key] {
			panic(f.Key)
		}
		seen[f.Key] = true
		switch f.Default.(type) {
		case nil:
			fmt.Fprintf(w, "    val %s = stringPreferencesKey(%q)\n", f.Name, f.Key)
		case int64:
			fmt.Fprintf(w, "    val %s = longPreferencesKey(%q)\n", f.Name, f.Key)
		default:
			t := reflect.TypeOf(f.Default)
			typ := fieldType(t, false, "data.repository", names)
			def := typ + "()"
			if t.Kind() == reflect.Slice {
				def = "emptyList()"
			}
			fmt.Fprintf(w, "    val %s = SavedField<%s>(stringPreferencesKey(%q),\n        { raw -> if (raw == null) %s else json.decodeFromString(raw) },\n        { json.encodeToString(it) })\n", f.Name, typ, f.Key, def)
		}
	}
	w.WriteString("}\n")
}
