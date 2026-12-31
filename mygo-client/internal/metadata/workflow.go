package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"slices"
	"strconv"
	"strings"
)

func obj(v any, keys ...string) object { m, _ := get(v, keys...).(object); return m }
func val(v any, keys ...string) string { s, _ := scalar(get(v, keys...)); return s }
func integer(v any) int {
	if n, ok := v.(int); ok {
		return n
	}
	i, _ := strconv.Atoi(val(v))
	return i
}
func at(v any, i int, keys ...string) any {
	a := list(v, keys...)
	if i >= 0 && i < len(a) {
		return a[i]
	}
	return nil
}

func uniq(a []any, v any) []any {
	if !slices.Contains(a, v) {
		a = append(a, v)
	}
	return a
}
func include(a []any, v string, yes bool) []any {
	if yes {
		return uniq(a, v)
	}
	return slices.DeleteFunc(a, func(x any) bool { return x == v })
}
func as[T any](v any) T { var t T; b, _ := json.Marshal(v); json.Unmarshal(b, &t); return t }

// 宿主数组已解码为 []any。直接复用字符串，保留空数组和空值的区别。
func decodedStrings(v any) []string {
	switch a := v.(type) {
	case nil:
		return nil
	case []string:
		return slices.Clone(a)
	case []any:
		if a == nil {
			return nil
		}
		out := make([]string, len(a))
		for i, item := range a {
			out[i], _ = item.(string)
		}
		return out
	default:
		return as[[]string](v)
	}
}

func wire(v any) string {
	if v == "GD" {
		return "gdstudio"
	}
	return strings.ToLower(val(v))
}
func workflow(data []byte, stage string) any {
	var m object
	if !decode(data, &m) {
		return nil
	}
	if stage == "binding" {
		var ok bool
		stage, m, ok = contract.Bind(val(m, "binding"), obj(m, "arguments"), obj(m, "extra"))
		if !ok {
			return contract.BindingError
		}
	}
	switch stage {
	case "overlayControl":
		return overlayControl(m)
	case "reviewControl":
		return reviewControl(m)
	case "writeRun":
		return writeRun(m)
	case "tagTransaction":
		return tagTransaction(m)
	case "downloadWork":
		return downloadWork(m)
	case "lyricDisplay":
		return lyricDisplay(m)
	case "downloadAction":
		return downloadAction(m)
	case "sessionStore":
		return sessionStore(m)
	case "downloadControl":
		return downloadControl(m)
	case "reviewSession":
		return reviewSession(m)
	case "queueEdit":
		return planQueueEdit(m)
	case "providerPolicy":
		return providerPolicy(m)
	case "journalPlan":
		return journalPlan(m)
	case "httpPolicy":
		return httpPolicy(m)
	case "scanPlan":
		return scanPlan(m)
	case "storagePlan":
		return storagePlan(m)
	case "credentialPlan":
		return credentialPlan(m)
	case "searchPlan":
		return searchPlan(m)
	case "mediaPlan":
		return mediaPlan(m)
	case "coverStore":
		return coverStore(m)
	case "fileRevision":
		return fileRevision(m)
	case "tagPlan":
		return tagPlan(m)
	case "reviewLifecycle":
		return reviewLifecycle(m)
	case "scrapeCommand":
		return scrapeCommand(m)
	case "playerCommand":
		return playerCommand(m)
	case "downloadMeta":
		return downloadMeta(m)
	case "downloadAttempt":
		return downloadAttempt(m)
	case "lxRuntime":
		return lxRuntime(m)
	case "lxCodec":
		return lxCodec(m)
	case "pendingAudio":
		return pendingAudio(m)
	case "batchProgress":
		return batchProgress(m)
	case "hostRoute":
		return hostRoute(m)
	case "writePlan":
		return writePlan(m)
	case "syncPlan":
		return syncPlan(m)
	case "reviewSnapshot":
		return reviewSnapshot(m)
	case "scrapePage":
		return scrapePage(m)
	case "listeningFlow":
		return listeningFlow(m)
	case "taskFlow":
		return taskFlow(m)
	case "onlineSession":
		return playingOnline.call(m)
	case "sessionPlan":
		return sessionPlan(m)
	case "sourcePlan":
		return sourcePlan(m)
	case "requestPlan":
		return requestPlan(m)
	case "lyricPlan":
		return lyricPlan(m)
	case "negativeCache":
		return negativeCache(m)
	case "memo":
		return memo(m)
	case "canApply":
		return canApply(m)
	case "checkSelection":
		return checkSelection(m)
	case "reviewCommand":
		return reviewCommand(m)
	case "dav":
		return dav(m)
	case "discover":
		return discover(m)
	case "settings":
		return settings(m)
	case "routing":
		return routing(m)
	case "transport":
		return transport(m)
	case "queue":
		return queueFlow(m)
	case "destination":
		return destination(m)
	case "builtin":
		entries, err := ScriptManifest(val(m, "raw"))
		if err != nil {
			return nil
		}
		return entries
	case "audio":
		return audioFlow(m)
	case "mergeCandidate":
		return mergeCandidate(m)
	case "historyPreview":
		return historyPreview(m)
	case "duplicates":
		return duplicates(m)
	case "lrcUrl":
		return lrcURL(m)
	case "lrcHit":
		if text := str(m, "text"); lrcTime.MatchString(text) {
			return object{"text": text, "format": "lrc"}
		}
		return nil
	case "catalogBudget":
		return catalogPermit(val(m, "session"), longValue(m["now"]))
	case "chains":
		return hostChains(m["desktop"] == true)
	case "lx":
		return lx(m)
	case "records":
		return records(m)
	case "playback":
		return playback(m)
	case "draft":
		return draft(m)
	case "batch":
		return batch(m)
	case "sources":
		return searchPorts(m)
	case "candidate":
		return searchCandidate(m)
	case "reviewField":
		state := obj(m, "state")
		field := val(m, "field")
		switch m["cmd"] {
		case "hit":
			return at(state, fieldIndex(state, field), "text", "items")
		case "value":
			if field != "" {
				return resolved(state, field)
			}
		case "lyrics", "cover":
			return selected(state, val(m, "cmd"))
		}
		return nil
	case "review", "available", "changes", "default", "single", "aiInput":
		return reviewFlow(m, stage)
	}
	return nil
}

// 搜索顺序和原有数据目录属于宿主协议，两端共享同一套写回和恢复逻辑。
func hostChains(desktop bool) object {
	config := object{"temporary": "scrape-writeback", "snapshots": "scrape-cover-snapshots"}
	for _, dim := range []string{"text", "cover", "lyrics"} {
		config[dim] = contract.SearchSources(dim, desktop)
	}
	if desktop {
		config["preferences"] = "muses_scrape.preferences_pb"
	}
	return config
}
