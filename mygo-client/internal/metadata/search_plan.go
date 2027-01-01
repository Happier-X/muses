package metadata

import (
	"slices"
	"strconv"
	"strings"
)

func searchPorts(m object) []string {
	var ids []string
	for _, d := range list(m, "options", "dimensions") {
		key := "platform"
		if d == "LYRICS" {
			key = "lyricsPlatform"
		}
		id := wire(get(m, "options", key))
		for _, raw := range list(m, "ports", val(d)) {
			source := val(raw)
			if id == "all" || id == source && !(d == "TEXT" && id == "lrcapi") || d == "LYRICS" && (source == "amll" || id == "tx" && source == "qrc") {
				ids = append(ids, val(d)+":"+source)
			}
		}
	}
	return append([]string{}, ids...)
}
func searchCandidate(m object) any {
	hit := obj(m, "hit")
	if len(hit) == 0 {
		return nil
	}
	switch m["dimension"] {
	case "COVER":
		u := str(hit, "remoteUrl")
		if !strings.HasPrefix(strings.ToLower(u), "http://") && !strings.HasPrefix(strings.ToLower(u), "https://") {
			return nil
		}
		hit["remoteUrl"] = u
	case "LYRICS":
		if str(hit, "text") == "" {
			return nil
		}
		hit["text"] = str(hit, "text")
		t := str(hit, "translationText")
		if t == "" {
			hit["translationText"] = nil
		} else {
			hit["translationText"] = t
		}
	}
	return hit
}
func prepareTextHit(row object, provider any) bool {
	if str(row, "title") == "" && str(row, "artist") == "" && str(row, "album") == "" {
		return false
	}
	row["source"] = provider
	return true
}

func rankingItem(row object) textItem {
	return textItem{
		Title: val(row, "title"), Artist: val(row, "artist"), Album: val(row, "album"),
		Source: val(row, "source"), RecordingID: val(row, "recordingId"), ReleaseID: val(row, "releaseId"),
		CandidateID: val(row, "candidateId"), VersionInfo: val(row, "versionInfo"), DurationSec: num(str(row, "durationSec")),
	}
}

// 各来源按请求顺序汇总后统一去重、排序和截断，保留原始候选供审核。
func rankedTextRows(query object, batches []any, limit int) []any {
	var rows []any
	var hits []textItem
	for _, group := range batches {
		provider := get(group, "provider")
		for _, raw := range list(group, "hits") {
			row := obj(raw)
			if !prepareTextHit(row, provider) {
				continue
			}
			rows = append(rows, row)
			hits = append(hits, rankingItem(row))
		}
	}
	indices := rankTextIndices(rankingItem(query), hits, limit)
	out := make([]any, len(indices))
	for i, index := range indices {
		out[i] = rows[index]
	}
	return out
}

func searchPlan(m object) any {
	switch m["cmd"] {
	case "diagnostic":
		if m["error"] != nil {
			return object{"target": m["target"], "status": "FAILED", "failure": m["error"], "imageChecked": m["checked"], "elapsedMs": 0}
		}
		dim := obj(m, "result")
		count, failure := integer(dim["count"]), dim["failure"]
		if dim["count"] == nil {
			// 兼容仍发送完整搜索结果的宿主。
			dim = obj(dim, strings.ToLower(val(m, "target", "dimension")))
			count, failure = len(list(dim, "items")), at(dim, 0, "sourceFailures")
		}
		status := discover(object{"cmd": "diagnostic", "dimension": get(m, "target", "dimension"), "status": dim["status"], "count": strconv.Itoa(count), "checked": m["checked"]})
		return object{"target": m["target"], "status": status, "failure": failure, "imageChecked": m["checked"], "candidateCount": count, "elapsedMs": 0}
	case "hits":
		rows := []any{}
		for _, v := range list(m, "hits") {
			row := obj(v)
			if m["dimension"] == "TEXT" && !prepareTextHit(row, m["provider"]) {
				continue
			}
			if hit := searchCandidate(object{"dimension": m["dimension"], "hit": row}); hit != nil {
				rows = append(rows, hit)
			}
		}
		return rows
	case "ports", "diagnostics":
		targets := []object{}
		seen := map[string]bool{}
		// 诊断和重试已指定来源，沿用原来二次搜索的默认上限，直接返回原列表中的执行顺序。
		target, retry := m["target"], m["retry"]
		const defaultLimit = 50
		limit := defaultLimit
		if target == nil && retry == nil {
			for _, key := range searchPorts(m) {
				if !seen[key] {
					d, id, _ := strings.Cut(key, ":")
					targets = append(targets, object{"dimension": d, "source": id})
					seen[key] = true
				}
			}
			if n := get(m, "options", "maxCandidates"); n != nil {
				limit = max(1, integer(n))
			}
		}
		out := object{"targets": targets, "limit": limit}
		var bySource map[string][]int
		if m["cmd"] == "diagnostics" {
			bySource = make(map[string][]int, len(targets))
		}
		for _, dim := range []string{"TEXT", "COVER", "LYRICS"} {
			indices := []int{}
			amll := false
			for i, v := range list(m, "ports", dim) {
				id := val(v)
				var ok bool
				switch {
				case target != nil:
					ok = get(target, "dimension") == dim && get(target, "source") == id
				case retry != nil:
					ok = slices.Contains(list(retry, dim), v)
				default:
					ok = seen[dim+":"+id]
				}
				if !ok {
					continue
				}
				if dim == "LYRICS" && id == "amll" {
					if !amll {
						indices = append([]int{i}, indices...)
						amll = true
					}
				} else {
					indices = append(indices, i)
				}
			}
			out[strings.ToLower(dim)] = indices
			if bySource != nil {
				ports := list(m, "ports", dim)
				for _, i := range indices {
					key := dim + ":" + val(ports[i])
					bySource[key] = append(bySource[key], i)
				}
			}
		}
		if bySource != nil {
			// 保持目标的展示顺序，执行索引沿用普通搜索的过滤和 AMLL 去重规则。
			plans := make([]object, 0, len(targets))
			for _, t := range targets {
				dim := val(t, "dimension")
				plan := object{"targets": []object{t}, "limit": defaultLimit, "text": []int{}, "cover": []int{}, "lyrics": []int{}}
				plan[strings.ToLower(dim)] = bySource[dim+":"+val(t, "source")]
				plans = append(plans, plan)
			}
			return plans
		}
		return out
	}
	return nil
}
