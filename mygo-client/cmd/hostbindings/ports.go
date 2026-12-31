package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 可选能力的保守降级。只有没有版本约束时才允许普通写入。
var defaults = map[string]string{
	"SongRepository.commitDownload": ` {
        val song = HostApi.Download.downloadSong(track, target, receipt, lyrics) ?: return false
        upsert(song)
        return true
    }`,
	"SongRepository.commitUpload": ` {
        val current = getSong(id)?.takeIf { it.sourceId == sourceId } ?: return null
        upsert(HostApi.Storage.davComplete(song = current, changes = pending))
        return current.path
    }`,
	"SongRepository.commitWritten": ` {
        val current = getSong(id)?.takeIf { it.sourceId == sourceId && it.path == path } ?: return false
        val next = HostApi.Write.saveWritten(FileWriteResult(true), current, changes, written) ?: return false
        upsert(next)
        return true
    }`,
	"SongRepository.scrapeSongs":         " = getSongs(ids)",
	"SongRepository.getSongs":            " = ids.mapNotNull { id -> getSong(id)?.let { id to it } }.toMap()",
	"OnlinePlayableUrlProbe.canOpen/2":   " = canOpen(url)",
	"TagPort.readSnapshot":               " = readTags(file)?.let { AudioFileSnapshot(it, false) }",
	"TextMetaProvider.searchCandidates":  " = listOfNotNull(search(query))",
	"AudioTagFileWriter.captureSnapshot": " = null",
	"AudioTagFileWriter.writeReviewed":   ` = FileWriteResult(false, "review_check_unsupported", "当前写入方式无法核对审核时的文件版本，请重新读取后再审核。")`,
	"WebDavClient.newSession":            " = this",
	"WebDavClient.strongETag":            " = null",
	"WebDavClient.putIfMatch": ` {
        check(eTag == null) { "此 WebDAV 客户端不支持条件上传" }
        put(url, source)
    }`,
}

func renderPorts(files map[string]*bytes.Buffer) {
	imports := map[string]string{
		"data.repository":  "com.muses.player.core.model.* com.muses.player.core.model.scrape.* com.muses.player.core.scrape.HostApi com.muses.player.core.scrape.writeback.PendingScrapeMetadata com.muses.player.core.model.download.* com.muses.player.download.SavedDownload kotlinx.coroutines.flow.Flow",
		"scrape.ports":     "com.muses.player.core.model.scrape.* java.io.File",
		"scrape.text":      "com.muses.player.core.model.scrape.*",
		"scrape.writeback": "com.muses.player.core.model.Song com.muses.player.core.model.scrape.* com.muses.player.core.scrape.ports.AudioFileSnapshot",
		"webdav":           "java.io.File",
	}
	for _, p := range contract.Ports {
		key := "ports." + p.Package
		w := files[key]
		if w == nil {
			w = &bytes.Buffer{}
			files[key] = w
			fmt.Fprintf(w, "package %s\n\n", modelPackage(p.Package))
			for _, i := range strings.Fields(imports[p.Package]) {
				fmt.Fprintf(w, "import %s\n", i)
			}
		}
		name, fun := strings.CutPrefix(p.Name, "+")
		w.WriteString("\n")
		if fun {
			w.WriteString("fun ")
		}
		fmt.Fprintf(w, "interface %s {\n", name)
		for _, op := range p.Operations {
			f := strings.Fields(op)
			if strings.HasPrefix(f[0], "@") {
				fmt.Fprintf(w, "    val %s: %s\n", f[0][1:], f[1])
				continue
			}
			method, sync := strings.CutPrefix(f[0], "!")
			args := []string{}
			for _, arg := range f[2:] {
				k, v, ok := strings.Cut(arg, ":")
				if !ok {
					panic(arg)
				}
				args = append(args, k+": "+v)
			}
			k := name + "." + method
			fallback := defaults[k]
			if specific := defaults[fmt.Sprintf("%s/%d", k, len(args))]; specific != "" {
				fallback = specific
			}
			w.WriteString("    ")
			if !sync {
				w.WriteString("suspend ")
			}
			fmt.Fprintf(w, "fun %s(%s): %s%s\n", method, strings.Join(args, ", "), f[1], fallback)
		}
		w.WriteString("}\n")
	}
}
