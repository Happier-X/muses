package main

import (
	"bytes"
	"fmt"
	"strings"
)

// 单曲与批量页共享只读状态出口，只有宿主控制器可发布新值。
func renderReview(files map[string]*bytes.Buffer) {
	w := &bytes.Buffer{}
	files["ReviewBindings"] = w
	w.WriteString(`package com.muses.player.feature.scrape

import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.editmeta.*
import kotlinx.coroutines.flow.*
import kotlinx.serialization.json.*

`)
	signals := func(name string, rows ...string) {
		fmt.Fprintf(w, "abstract class %s {\n", name)
		for _, row := range rows {
			a := strings.Fields(row)
			fmt.Fprintf(w, "    protected val _%s = MutableStateFlow<%s>(%s)\n    val %s = _%s.asStateFlow()\n", a[0], a[1], a[2], a[0], a[0])
		}
	}
	signals("ReviewBindings", "state ScrapeReviewState ScrapeReviewState.Searching", "applyError String? null", "aiState ScrapeAiState ScrapeAiState.Idle", "keyword ReviewKeyword ReviewKeyword()", "searchSources ScrapeSearchSources ScrapeSearchSources()", "diagnostics SourceDiagnosticsState SourceDiagnosticsState()")
	w.WriteString(`    protected abstract fun edit(field: String, value: String, keyword: ReviewKeyword = _keyword.value)
    protected abstract fun select(command: String, index: Int = -1, field: String = "", input: String = "")
    fun updateMetadataSource(source: CloudPlatformId) = edit("metadata", source.name)
    fun updateLyricsSource(source: CloudLyricsPlatformId) = edit("lyrics", source.name)
    fun selectTextFieldCandidate(field: ReviewTextField, index: Int) = select("field", index, field.wire)
    fun toggleField(field: String) = select("toggle", field = field)
`)
	for _, field := range []string{"Title", "Artist", "Album"} {
		fmt.Fprintf(w, "    fun updateKeyword%s(v: String) = edit(%q, v)\n    fun updateEdit%s(v: String) = select(\"edit\", field = %q, input = v)\n", field, strings.ToLower(field), field, strings.ToLower(field))
	}
	for _, field := range []string{"TextCandidate", "Lyrics", "Cover"} {
		fmt.Fprintf(w, "    fun select%s(index: Int) = select(%q, index)\n", field, strings.ToLower(strings.TrimSuffix(field, "Candidate")))
	}
	w.WriteString("}\n\n")
	signals("BatchBindings", "queueSongIds List<String> emptyList()", "queueTitles Map<String,String> emptyMap()", "pageState ScrapePageState ScrapePageState.Queue", "throttleMessage String? null", "throttledIds List<String> emptyList()", "errorMessage String? null", "undoing Boolean false", "pendingUndo ScrapeUndoInfo? null")
	renderBatchActions(w)
	w.WriteString("    protected abstract fun applyPreviewCommand(body: JsonObject)\n")
	var extensions strings.Builder
	for _, spec := range []string{
		"toggleChecked songId:String:id", "setAllChecked checked:Boolean", "toggleField songId:String:id field:String",
		"setAllFields field:String checked:Boolean", "selectFields fields:Set<String>:selected", "updateItem songId:String:id title:String? artist:String? album:String? lyrics:String?",
	} {

		a := strings.Fields(spec)
		name, action := a[0], a[0]
		if name == "updateItem" {
			action = "edit"
			name = "updatePreviewItem"
		}
		args, puts := []string{}, []string{fmt.Sprintf("put(\"action\", %q)", action)}
		for _, arg := range a[1:] {
			f := strings.Split(arg, ":")
			key := f[0]
			if len(f) > 2 {
				key = f[2]
			}
			param := f[0] + ": " + f[1]
			if key == "lyrics" {
				param += " = null"
			}
			args = append(args, param)
			puts = append(puts, fmt.Sprintf("put(%q, payload(%s))", key, f[0]))
		}
		params := strings.Join(args, ", ")
		expr := "buildJsonObject { " + strings.Join(puts, "; ") + " }"
		fmt.Fprintf(w, "    fun %s(%s) = applyPreviewCommand(%s)\n", name, params, expr)
		fmt.Fprintf(&extensions, "fun List<PreviewCandidate>.%s(%s) = applyPreview(%s)\n", a[0], params, expr)
	}
	w.WriteString(`}

fun List<PreviewCandidate>.applyPreview(body: JsonObject) = chunked(64).flatMap { part ->
    HostApi.Batch.previewEdit(part, body).also {
        check(it.size == part.size) { "未能完整更新预览，请重试" }
    }
}

`)
	w.WriteString(extensions.String())
	w.WriteString("\nfun ScrapeReviewState.stage() = when(this) {\n")
	for _, v := range []string{"Searching", "Writing", "Empty", "Success", "Review"} {
		fmt.Fprintf(w, "    is ScrapeReviewState.%s -> %q\n", v, strings.ToLower(v))
	}
	w.WriteString("}\n")
}

func renderBatchActions(w *bytes.Buffer) {
	w.WriteString("    protected abstract fun dispatchBatch(operation: String, id: String? = null): String?\n")
	for _, e := range batchEffects {
		switch e.key {
		case "start", "stop", "queue", "retry", "retryThrottled", "startReviewQueue", "reviewWritebackFailure", "stopWriteback", "undoLast", "undoPending":
		default:
			continue
		}
		args, value := "", ""
		if e.args != "" {
			args = "songId: String"
			value = ", songId"
		}
		call := fmt.Sprintf("dispatchBatch(%q%s)", e.key, value)
		if e.key == "startReviewQueue" {
			call = "= " + call
		} else {
			call = "{ " + call + " }"
		}
		fmt.Fprintf(w, "    fun %s(%s) %s\n", e.method, args, call)
	}
}
