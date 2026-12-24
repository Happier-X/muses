package metadata

import "strings"

type hostEndpoint struct{ name, postError string }

// 请求正文留在宿主，只提交路由和开关，避免脚本、密码和密钥跨桥往返。
var hostEndpoints = map[string]hostEndpoint{
	"/library/enqueue-untagged":         {"untagged", "请从音源扫描触发自动刮削"},
	"/library/playback-source":          {"playbackSource", ""},
	"/settings/playback":                {"playbackSettings", "请提交播放设置"},
	"/sources/webdav-credential":        {"credential", "请从客户端管理音源"},
	"/sources/lx-runtime":               {"runtime", ""},
	"/sources/lx-stage":                 {"stageScript", "请从在线音源页校验脚本"},
	"/sources/lx-rename":                {"rename", "请从在线音源页编辑名称"},
	"/sources/lx-delete":                {"delete", "请从在线音源页删除脚本"},
	"/sources/lx-import":                {"import", "请从在线音源页导入脚本"},
	"/sources/lx-enabled":               {"enabled", "请从在线音源页修改启用状态"},
	"/sources/lx-builtins":              {"builtins", ""},
	"/library/queue-track":              {"queueTrack", ""},
	"/player/online-tracks":             {"onlineTracks", "无效的在线队列请求"},
	"/explore/recommendations-store":    {"storeRecommendations", "请提交推荐配置"},
	"/explore/recommendations-editor":   {"editor", ""},
	"/explore/recommendations-settings": {"recommendations", ""},
	"/explore/favorite-candidates":      {"candidates", ""},
	"/settings/sync-storage":            {"sync", "请提交同步操作"},
	"/library/scrape":                   {"scrape", ""},
	"/library/scrape-review":            {"review", "缺少审核曲目"},
	"/library/downloads":                {"downloads", ""},
	"/library/download-enqueue":         {"enqueue", "请在曲目上添加下载"},
	"/settings/downloads":               {"downloadSettings", "请提交下载设置"},
	"/library/favorite-selection":       {"favorite", "请通过播放器操作喜欢标记"},
	"/lyrics":                           {"lyrics", ""},
}

func hostRoute(m object) any {
	if m["cmd"] == "lookup" {
		purpose := val(m, "purpose")
		android := m["android"] == true
		catalog := strings.HasPrefix(val(m, "id"), "online:")
		order := []string{}
		if purpose == "lyrics" {
			order = append(order, "session")
		}
		if !android || purpose != "download" {
			order = append(order, "library")
		}
		if purpose != "lyrics" {
			order = append(order, "session")
		}
		if android && catalog {
			order = append(order, "catalog")
		}
		order = append(order, "favorites", "history")
		if !android && catalog && (purpose == "selection" || purpose == "download") {
			order = append(order, "catalog")
		}
		return order
	}
	if m["cmd"] == "androidRoutes" {
		routes := []string{}
		for path, ep := range hostEndpoints {
			switch ep.name {
			case "untagged", "playbackSource", "queueTrack", "lyrics":
				continue
			}
			routes = append(routes, path)
		}
		return routes
	}
	ep, ok := hostEndpoints[val(m, "path")]
	if !ok {
		return object{"error": "未知操作"}
	}
	android := m["android"] == true
	post := android || m["verb"] == "POST"
	if !post && ep.postError != "" {
		return object{"error": ep.postError}
	}
	cmd := ep.name
	switch cmd {
	case "builtins":
		if android && m["enabled"] != true || !android && m["verb"] == "GET" {
			cmd = "readBuiltins"
		} else if !post {
			return object{"error": "请从设置页修改内置音源"}
		}
	case "recommendations":
		if !post || android && m["hasConfig"] != true {
			cmd = "readRecommendations"
		}
	case "downloads":
		if !post || android && str(m, "operation") == "" {
			cmd = "downloadSnapshot"
		}
	case "downloadSettings":
		if android && m["operation"] == "pickDirectory" {
			cmd = "pickDirectory"
		}
	case "scrape":
		if !post {
			cmd = "scrapeSnapshot"
		}
	case "delete":
		if !android && m["cleanup"] == true {
			cmd = "deleteWithSongs"
		}
	}
	return object{"command": cmd}
}
