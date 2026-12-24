package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
)

// 类型、键名、默认值由客户端的同一份设置表提供，读写不需要跨进程调用。
func renderSettings() []byte {
	var w, writes bytes.Buffer
	w.WriteString("package com.muses.player.core.data.repository\n\nimport androidx.datastore.core.DataStore\nimport androidx.datastore.preferences.core.*\nimport kotlinx.coroutines.flow.map\nimport kotlinx.serialization.json.*\n\nabstract class SettingBindings(private val store: DataStore<Preferences>) {\n")
	for _, s := range contract.Settings {
		kind, key, access, initial := "String", "string", "content", fmt.Sprintf("%q", s.Default)
		switch v := s.Default.(type) {
		case bool:
			kind, key, access, initial = "Boolean", "boolean", "boolean", fmt.Sprint(v)
		case int:
			kind, key, access, initial = "Long", "long", "long", fmt.Sprint(v)+"L"
		case string:
		default:
			panic("不支持的设置类型")
		}
		name := s.Name
		if name == "" {
			name = s.Key
		}
		pref := fmt.Sprintf("%sPreferencesKey(%q)", key, s.Key)
		bound := ""
		if s.Max > s.Min {
			bound = fmt.Sprintf(".coerceIn(%dL, %dL)", s.Min, s.Max)
		}
		if s.Property != "" {
			fmt.Fprintf(&w, "    val %s = store.data.map { (it[%s] ?: %s)%s }\n", s.Property, pref, initial, bound)
		}
		if s.Setter != "" {
			fmt.Fprintf(&w, "    suspend fun %s(%s: %s) = saveSetting(%q, JsonPrimitive(%s))\n", s.Setter, s.Argument, kind, name, s.Argument)
		}
		fmt.Fprintf(&writes, "                %q -> prefs[%s] = value.%s%s\n", name, pref, access, bound)
	}
	fmt.Fprintf(&w, "\n    suspend fun saveSetting(name: String, value: JsonPrimitive) {\n        store.edit { prefs ->\n            when (name) {\n%s                else -> error(\"未知设置\")\n            }\n        }\n    }\n}\n", writes.String())
	return w.Bytes()
}

func renderQualities() []byte {
	var w bytes.Buffer
	w.WriteString("package com.muses.player.core.lxsdk\n\nenum class LxQuality(val key: String, val label: String, val rank: Int, val isHighTier: Boolean) {\n")
	fallback := ""
	for i, q := range contract.Qualities {
		fmt.Fprintf(&w, "    %s(%q, %q, %d, %t),\n", q.Name, q.Key, q.Label, i+1, q.High)
		if q.Key == contract.DefaultQuality {
			fallback = q.Name
		}
	}
	if fallback == "" {
		panic("默认音质未定义")
	}
	fmt.Fprintf(&w, "    ;\n    companion object {\n        val DEFAULT = %s\n        fun fromKey(key: String) = entries.firstOrNull { it.key == key }\n        fun ordered(): List<LxQuality> = entries\n    }\n}\n", fallback)
	return w.Bytes()
}
