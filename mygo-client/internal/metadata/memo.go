package metadata

import (
	linked "container/list"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

// 所有实例共用内存预算，各自独立淘汰。按访问次序回收已废弃的实例。
type memoEntry struct {
	key string
	raw json.RawMessage
}
type memoBucket struct {
	entries map[string]*linked.Element
	order   linked.List
	bytes   int
}

var memos = struct {
	sync.Mutex
	buckets map[string]*memoBucket
	order   []string
	bytes   int
}{buckets: map[string]*memoBucket{}}

func (b *memoBucket) remove(e *linked.Element) {
	row := e.Value.(memoEntry)
	delete(b.entries, row.key)
	b.order.Remove(e)
	n := len(row.raw) + len(row.key)
	b.bytes -= n
	memos.bytes -= n
}
func memo(m object) any {
	cmd := val(m, "cmd")
	if cmd == "url" {
		u := strings.ToLower(val(m, "url"))
		return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
	}
	name := val(m, "scope")
	key := val(m, "id")
	if ref := obj(m, "ref"); ref != nil {
		key = fingerprint(val(ref, "platform") + "\x00" + val(ref, "musicInfoJson"))
	}
	memos.Lock()
	defer memos.Unlock()
	for i, k := range memos.order {
		if k == name {
			memos.order = append(memos.order[:i], memos.order[i+1:]...)
			break
		}
	}
	b := memos.buckets[name]
	if cmd == "clear" {
		if b != nil {
			memos.bytes -= b.bytes
			delete(memos.buckets, name)
		}
		return true
	}
	if b == nil {
		b = &memoBucket{entries: map[string]*linked.Element{}}
		memos.buckets[name] = b
	}
	memos.order = append(memos.order, name)
	defer func() {
		for len(memos.order) > 64 || memos.bytes > 32<<20 {
			k := memos.order[0]
			memos.order = memos.order[1:]
			memos.bytes -= memos.buckets[k].bytes
			delete(memos.buckets, k)
		}
	}()
	e := b.entries[key]
	switch cmd {
	case "size":
		return len(b.entries)
	case "get", "peek", "remove", "blocked":
		if e == nil {
			if cmd == "blocked" {
				return false
			}
			return nil
		}
		row := e.Value.(memoEntry)
		if cmd == "remove" {
			b.remove(e)
		} else if cmd != "peek" {
			b.order.MoveToBack(e)
		}
		if cmd == "blocked" {
			var entry object
			if !decode(row.raw, &entry) {
				return false
			}
			return entry["queryKey"] == m["query"] && longValue(entry["expiresAt"]) > longValue(m["now"])
		}
		return row.raw
	case "put", "miss":
		if e != nil {
			b.remove(e)
		}
		value := m["value"]
		if cmd == "miss" {
			now, _ := strconv.ParseInt(val(m, "now"), 10, 64)
			value = object{"queryKey": m["query"], "expiresAt": now + 45*60*1000}
		}
		data, err := json.Marshal(value)
		if err != nil || len(data) > 4<<20 {
			return false
		}
		b.entries[key] = b.order.PushBack(memoEntry{key, data})
		n := len(data) + len(key)
		b.bytes += n
		memos.bytes += n
		for len(b.entries) > max(0, min(integer(m["capacity"]), 4096)) {
			b.remove(b.order.Front())
		}
		return true
	}
	return nil
}

func longValue(v any) int64 { n, _ := strconv.ParseInt(val(v), 10, 64); return n }

// 未命中记录与在线曲目缓存共用淘汰机制，容量由 Go 统一限制。
func negativeCache(m object) any {
	m["capacity"] = 256
	switch m["cmd"] {
	case "remove":
		memo(m)
		return true
	case "blocked", "size", "miss":
		return memo(m)
	}
	return nil
}
