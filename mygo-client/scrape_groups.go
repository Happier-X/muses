package main

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type releaseGroup struct{ Indices []int }
type recordingGroup struct {
	Indices  []int
	Releases []releaseGroup
}

type candidateKey struct {
	title, artist, album, recording, release string
	duration                                 float64
	hasTitle                                 bool
}

func candidateIdentity(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(norm.NFKC.String(text)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " ")
}

func candidateID(id string) string {
	id = strings.TrimSpace(id)
	platform, value, _ := strings.Cut(id, ":")
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(value) == "" {
		return ""
	}
	return id
}

func candidateIDConflict(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	left, _, _ := strings.Cut(a, ":")
	right, _, _ := strings.Cut(b, ":")
	return left == right
}

func candidateConflict(a, b string) bool { return a != "" && b != "" && a != b }

func sameRecording(a, b candidateKey) bool {
	if candidateIDConflict(a.recording, b.recording) || candidateConflict(a.title, b.title) || candidateConflict(a.artist, b.artist) {
		return false
	}
	timed := a.duration > 0 && b.duration > 0 && !math.IsInf(a.duration, 0) && !math.IsInf(b.duration, 0)
	if timed && math.Abs(a.duration-b.duration) > max(3.0, min(5.0, min(a.duration, b.duration)*0.02)) {
		return false
	}
	if a.recording != "" && a.recording == b.recording {
		return true
	}
	return timed && a.hasTitle && b.hasTitle && a.artist != "" && b.artist != ""
}

func sameRelease(a, b candidateKey) bool {
	if candidateIDConflict(a.release, b.release) || candidateConflict(a.album, b.album) {
		return false
	}
	return a.release != "" && a.release == b.release || a.album != "" && b.album != ""
}

// 与组内每条记录核对，防止中间候选把两个冲突的录音或发行版本连在一起。
// 全程保留原始索引，供手动选择、草稿和 AI 审核共用。
func groupTextCandidates(items []singleReviewText) []recordingGroup {
	keys := make([]candidateKey, len(items))
	for i, item := range items {
		keys[i] = candidateKey{
			title: candidateIdentity(item.Title + " " + item.VersionInfo), hasTitle: candidateIdentity(item.Title) != "",
			artist: candidateIdentity(item.Artist), album: candidateIdentity(item.Album),
			recording: candidateID(item.RecordingID), release: candidateID(item.ReleaseID), duration: item.DurationSec,
		}
	}
	matches := func(indices []int, index int, equal func(candidateKey, candidateKey) bool) bool {
		for _, other := range indices {
			if !equal(keys[other], keys[index]) {
				return false
			}
		}
		return true
	}
	var groups []recordingGroup
	for i := range keys {
		j := 0
		for j < len(groups) && !matches(groups[j].Indices, i, sameRecording) {
			j++
		}
		if j == len(groups) {
			groups = append(groups, recordingGroup{})
		}
		group := &groups[j]
		group.Indices = append(group.Indices, i)
		k := 0
		for k < len(group.Releases) && !matches(group.Releases[k].Indices, i, sameRelease) {
			k++
		}
		if k == len(group.Releases) {
			group.Releases = append(group.Releases, releaseGroup{})
		}
		release := &group.Releases[k]
		release.Indices = append(release.Indices, i)
	}
	return groups
}
