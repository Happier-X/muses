package main

import (
	"fmt"
	"strings"
)

// 每种异步操作使用独立版本，只有启动时的页面仍为当前页面时才发布回调。
func renderController() string {
	var w strings.Builder
	w.WriteString(`package com.muses.player.feature.scrape

import com.muses.player.core.model.Song
import com.muses.player.core.scrape.*

internal fun selectableFields(state: ScrapeReviewState.Review) = HostApi.Review.available(payload(state))
internal fun ScrapeReviewState.Review.fieldHit(field: ReviewTextField) = HostApi.Review.reviewHit(this, field.wire)
internal fun ScrapeReviewState.Review.select(command: String, index: Int = -1, field: String = "",
    input: String = "", decision: AiScrapeDecision? = null) =
    HostApi.Review.review(this, command, index, field, input, decision) ?: this
internal fun ScrapeReviewState.Review.withTextFieldCandidate(field: ReviewTextField, index: Int) =
    select("field", index, field.wire)

`)
	for _, key := range []string{"Title", "Artist", "Album"} {
		fmt.Fprintf(&w, "internal fun ScrapeReviewState.Review.resolved%s() = HostApi.Review.reviewValue(this, %q)\n", key, strings.ToLower(key))
	}
	for _, kv := range []struct{ field, call string }{{"Lyrics", "reviewLyric"}, {"Cover", "reviewCover"}} {
		fmt.Fprintf(&w, "internal val ScrapeReviewState.Review.selected%s get() = HostApi.Review.%s(this)\n", kv.field, kv.call)
	}
	w.WriteString(`
abstract class ReviewController : ReviewBindings() {
    protected abstract fun changedInput()
    protected abstract fun publish(review: ScrapeReviewState.Review)
    private val page get() = state.value as? ScrapeReviewState.Review
    private var matching: ScrapeReviewState.Review? = null
    private var epoch = 0

    protected fun diagnosticQuery(song: Song) = HostApi.Review.reviewProbe(
        song.id, song.durationMs, song.durationSec, keyword.value, state.value.stage(), page?.retryingFailures)

    protected fun maySearch(retry: Boolean): Boolean {
        val failures = page?.run { `)
	var counts []string
	for _, key := range []string{"text", "cover", "lyrics"} {
		counts = append(counts, key+".failedSources.size")
	}
	w.WriteString(strings.Join(counts, " + "))
	w.WriteString(` }
        return HostApi.Review.reviewPermit(if (retry) "retry" else "search",
            state.value.stage(), keyword.value.title, page?.retryingFailures, failures)
    }

    override fun edit(field: String, value: String, keyword: ReviewKeyword) {
        val next = HostApi.Review.reviewInput(keyword, searchSources.value, field, value)
        cancelAiMatching()
        _keyword.value = next.keyword
        _searchSources.value = next.sources
        changedInput()
    }
    internal fun updateKeywords(next: ReviewKeyword) = edit("replace", "", next)

    override fun select(command: String, index: Int, field: String, input: String) {
        val before = page ?: return
        val after = before.select(command, index, field, input)
        if (after === before || (command == "field" && before == after)) return
        cancelAiMatching()
        publish(after)
    }
    internal fun acceptSelection(next: ScrapeReviewState.Review) {
        if (next != state.value) { cancelAiMatching(); publish(next) }
    }
    fun cancelAiMatching() {
        epoch++
        matching = null
        _aiState.value = ScrapeAiState.Idle
    }
    internal fun beginAiMatching(): Int? {
        val row = page ?: return null
        val plan = HostApi.Review.reviewBegin(aiState.value == ScrapeAiState.Matching,
            row.retryingFailures, row.text.items.size, row.lyrics.items.size, epoch) ?: return null
        plan.error?.let { _aiState.value = ScrapeAiState.Failed(it); return null }
        matching = row
        epoch = plan.sequence
        _aiState.value = ScrapeAiState.Matching
        return epoch
    }
    internal fun finishAiMatching(seq: Int, decision: AiScrapeDecision?, error: String?) {
        val row = matching ?: return
        val result = HostApi.Review.reviewComplete(seq, epoch, state.value === row, decision, error, row) ?: return
        matching = null
        result.review?.let(::publish)
        _aiState.value = when {
`)
	for _, p := range []struct{ field, mode string }{{"error", "Failed"}, {"decision", "Ready"}} {
		fmt.Fprintf(&w, "            result.%s != null -> ScrapeAiState.%s(requireNotNull(result.%s))\n", p.field, p.mode, p.field)
	}
	return w.String() + `            else -> ScrapeAiState.Idle
        }
    }
}
`
}
