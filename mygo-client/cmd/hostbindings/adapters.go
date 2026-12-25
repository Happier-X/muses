package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 操作表只记录服务、方法及参数来源。跨页面状态、权限和生命周期留在调用方。
type effect struct{ key, service, method, args string }

var batchEffects = []effect{
	{"remove", "store", "remove", "listOf(requireNotNull(id))"},
	{"clear", "store", "clear", ""},
	{"start", "vm", "startMatching", ""}, {"stop", "vm", "stopMatching", ""},
	{"queue", "vm", "backToQueue", ""}, {"retry", "vm", "retrySingle", "requireNotNull(id)"},
	{"reload", "vm", "reloadQueue", ""}, {"dismissError", "vm", "dismissError", ""},
	{"retryThrottled", "vm", "retryThrottled", ""}, {"edit", "vm", "editPreview", "body"},
	{"startReviewQueue", "vm", "startReviewQueue", ""}, {"advanceReview", "vm", "advanceReview", "requireNotNull(id)"},
	{"cancelReviewQueue", "vm", "cancelReviewQueue", ""}, {"reviewWritebackFailure", "vm", "reviewWritebackFailure", "requireNotNull(id)"},
	{"discardPendingUndo", "vm", "discardPendingUndoJob", ""}, {"stopWriteback", "vm", "cancelWriteback", ""},
	{"undoLast", "vm", "undoLastWriteback", ""}, {"undoPending", "vm", "undoPendingJournal", ""},
}
var reviewEffects = []effect{
	{"diagnose", "vm", "startSourceDiagnostics", ""}, {"stopDiagnostics", "vm", "stopSourceDiagnostics", ""},
	{"cancelAi", "vm", "cancelAiMatching", ""},
	{"metadataSource", "vm", "updateMetadataSource", "CloudPlatformId.entries[output.source]"},
	{"lyricsSource", "vm", "updateLyricsSource", "CloudLyricsPlatformId.entries[output.source]"},
	{"lrcApi", "settings", "setBaseUrl", "gate.value.orEmpty()"}, {"clearSavedDraft", "drafts", "clear", "requireNotNull(gate.id)"},
	{"search", "vm", "search", ""}, {"finishAi", "vm", "finishAiMatching", "gate.sequence, output.decision, gate.failure"},
	{"retrySources", "vm", "retryFailedSources", ""}, {"apply", "vm", "apply", ""},
}
var downloadEffects = []effect{
	{"startBatch", "manager", "start", "tasks.keys, manager.currentDefaultTarget(), tasks"},
	{"retryScrapeBatch", "manager", "retryScrapeUploads", "ids.toSet()"},
	{"pause", "manager", "pause", "requestedId"}, {"exportScrapeUpload", "manager", "exportScrapeUploadFile", "id"},
	{"respond", "manager", "respondToLibraryDuplicate", "id, proceed"}, {"remove", "manager", "remove", "id"},
	{"export", "manager", "exportDownloadFile", "id"},
}

func effects(rows []effect, otherwise string) string {
	var w strings.Builder
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.key] {
			panic(r.key)
		}
		seen[r.key] = true
		op := fmt.Sprintf("%s.%s(%s)", r.service, r.method, r.args)
		switch r.key {
		case "reload", "pause", "startBatch":
			op += ".join()"
		case "remove":
			if r.service == "manager" {
				op += ".join()"
			}
		case "discardPendingUndo":
			op += "?.join()"
		case "startReviewQueue", "advanceReview":
			op = "return " + op
		}
		fmt.Fprintf(&w, "        %q -> %s\n", r.key, op)
	}
	return w.String() + "        else -> " + otherwise + "\n    }\n"
}
func adapterFiles(scope string) map[string]string {
	files := map[string]string{}
	switch scope {
	case "engine":
		files["EngineProtocol"] = engineProtocol()
		files["EngineModules"] = moduleList(false)
	case "scripts":
		files["ScriptMetadata"] = scriptMetadata()
		files["ScriptActions"] = renderScripts()
	case "sources":
		files["ScriptStorage"] = repositoryBindings(true)
	case "services":
		files["ScrapeChains"] = renderChains()
		files["TagArtwork"] = renderArtwork()
		files["AudioProbe"] = renderAudioHeader()
	case "review":
		files["ReviewController"] = renderController()
		files["ReviewEffects"] = `package com.muses.player.feature.scrape

import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.queue.ScrapeQueueStore
import com.muses.player.core.scrape.editmeta.*
import com.muses.player.core.scrape.international.LrcApiSettingsStore
import kotlinx.serialization.json.JsonObject

internal suspend fun ScrapeAction.executeStep(step: String, vm: ScrapeViewModel, store: ScrapeQueueStore,
    body: JsonObject, previous: String?): String? {
    when (step) {
` + effects(batchEffects, "HostNotice.ScrapeAction.fail()") + `    return previous
}

internal suspend fun ScrapeReviewViewModel.executeAction(gate: ReviewGate, output: ReviewResponse,
    settings: LrcApiSettingsStore, drafts: ScrapeReviewDraftStore) {
    val vm = this
    when (gate.action) {
` + effects(reviewEffects, "Unit") + `}
`
	case "shell":
		files["SyncFields"] = syncBindings()
		files["DownloadTransitions"] = transitions()
		files["HostCommand"] = renderDispatch()
		files["DownloadEffects"] = `package com.muses.player.download

import com.muses.player.core.scrape.HostNotice

internal suspend fun DownloadAction.execute(manager: DownloadManager, requestedId: String?) {
    when (operation) {
` + effects(downloadEffects, "HostNotice.DownloadAction.fail()") + `}
`
	default:
		if _, ok := hostSources[scope]; !ok {
			panic(scope)
		}
	}
	renderServices(files, scope)
	for name, source := range hostSources[scope] {
		files[name] = source
	}
	return files
}
func writeAdapters(dir, scope string) {
	files := adapterFiles(scope)
	if err := os.MkdirAll(dir, 0755); err != nil {
		panic(err)
	}
	existing, err := os.ReadDir(dir)
	if err != nil {
		panic(err)
	}
	for _, f := range existing {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".kt") && files[strings.TrimSuffix(f.Name(), ".kt")] == "" {
			if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
				panic(err)
			}
		}
	}
	for name, s := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".kt"), []byte(s), 0644); err != nil {
			panic(err)
		}
	}
}
