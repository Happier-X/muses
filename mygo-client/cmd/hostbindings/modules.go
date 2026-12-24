package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func writeModule(dir, name, content string) {
	if err := os.WriteFile(filepath.Join(dir, name+".kt"), []byte(content), 0644); err != nil {
		panic(err)
	}
}

// 按目标组合相同的业务模块，只有目录、音频服务与原生调用的来源随平台变化。
func moduleList(android bool) string {
	pkg, name, catalog := "engine", "engineModules", "catalogModule(CatalogClient::request)"
	if android {
		pkg, name, catalog = "di", "appModules", "catalogModule { data -> kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) { dev.mygo.MusesCatalog.request(data) } }"
	}
	var w strings.Builder
	fmt.Fprintf(&w, "package com.muses.player.%s\n\n", pkg)
	items := []string{}
	include := func(path, call string) {
		if path != "" {
			fmt.Fprintf(&w, "import com.muses.player.%s\n", path)
		}
		if call == "" {
			call = path[strings.LastIndex(path, ".")+1:]
		}
		items = append(items, call)
	}
	if android {
		for _, p := range []string{"data.di.databaseModule", "data.tag.tagModule", "data.repository.repositoryModule", "media.playback.playbackModule", "scrape.di.scrapeModule", "webdav.webdavModule"} {
			include("core."+p, "")
		}
	} else {
		include("", "engineModule")
		include("core.scrape.editmeta.scrapeServices", "scrapeServices(desktop = true) { com.muses.player.core.scrape.writeback.LocalAudioTagFileWriter(it) }")
	}
	include("core.lxsdk.di.lxSdkModule", "lxSdkModule()")
	include("feature.shell.di.catalogModule", catalog)
	for _, p := range []string{"core.webdav.webdavCoreModule", "core.lyrics.di.lyricsModule", "feature.scrape.scrapeFeatureModule", "feature.shell.di.shellModule"} {
		include(p, "")
	}
	fmt.Fprintf(&w, "\nval %s = listOf(\n    %s,\n)\n", name, strings.Join(items, ",\n    "))
	return w.String()
}
